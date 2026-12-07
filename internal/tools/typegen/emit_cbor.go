// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// This file is the Go CBOR emission fork, parallel to the JSON codec fork in
// main.go. It emits a reflect-free, dispatch-free canonical-CBOR codec
// (RFC 8949 §4.2.1 Core Deterministic Encoding; floats per CBOR CDE §4.2) for
// each def struct type: EncodeCBOR / DecodeCBOR plus the value-level
// appendCBOR / decodeCBOR they drive, and DecodeCBORStrict, a second decode
// entry point that refuses a top-level key the shape does not declare rather
// than skipping it, and a required key the map does not carry rather than
// defaulting it. In the plugin binding the decode itself also refuses a map, at
// any level, that leaves out a key its shape requires. It reuses the shared
// front-end (resolveCodecFields); only the emission half is new.
//
// The canonical rules, one rule-set across Go/Rust/TS:
//
//   - a struct is a definite-length CBOR map; its fields emit in canonical key
//     order fixed HERE at generation time (sort by encoded text-key bytes), so
//     no runtime sort is needed and the order matches a reference encoder that
//     sorts at runtime;
//   - a plain string-keyed map is a definite-length CBOR map whose keys sort at
//     runtime by their encoded text-key bytes (length-first, then bytewise) —
//     not by Go string comparison;
//   - an order-preserving map is a definite-length CBOR array of its entries in
//     the map's order, each entry a two-element array of the text-string key and
//     the value, so the order the map holds is the order the wire carries;
//   - a slice is a definite-length CBOR array in element order;
//   - integers use the shortest head; bools are fixed single bytes; text and
//     byte strings use the shortest length head;
//   - a float64 uses the shortest of float16/32/64 that round-trips to the
//     exact value, with NaN canonicalized to 0xf97e00, ±Inf to 0xf97c00 /
//     0xf9fc00, and ±0 preserved by sign — no numeric reduction (an
//     integer-valued float stays a float);
//   - an opaque json.RawMessage / any value carries as a CBOR byte-string of
//     its verbatim bytes (the json.RawMessage analog): the compiler never
//     interprets opaque content, and a float inside it rides untouched.
//
// The generated methods are named EncodeCBOR/DecodeCBOR rather than the
// cbor.Marshaler/Unmarshaler interface names (MarshalCBOR/UnmarshalCBOR) on
// purpose: a reference CBOR encoder used as a test oracle must reflect-encode
// the same value INDEPENDENTLY, which it cannot do if it dispatches to a codec
// method the type carries. Non-interface names keep the oracle independent.

// emitCBORCodec writes the canonical-CBOR codec — EncodeCBOR/appendCBOR,
// DecodeCBOR/decodeCBOR, and the strict entry point DecodeCBORStrict — for one
// def struct type. The encode side emits fields in canonical key order fixed at
// generation time; the decode side switches on the wire key, so it is
// order-independent. binding says the codec is the plugin binding's, whose
// decode refuses an absent required key; see emitCBORDecode.
func emitCBORCodec(b *strings.Builder, typeName string, n schemaNode, vocab map[string]string, defTypes map[string]bool, opaqueHostTypes map[string]string, binding bool) {
	fields := applyOpaqueHostTypes(resolveCodecFields(typeName, n, vocab), typeName, opaqueHostTypes)
	sorted := append([]codecField(nil), fields...)
	sort.SliceStable(sorted, func(i, j int) bool { return cborKeyLess(sorted[i].key, sorted[j].key) })
	emitCBOREncode(b, typeName, sorted, defTypes)
	emitCBORDecode(b, typeName, fields, defTypes, binding)
	emitCBORDecodeStrict(b, typeName, fields, binding)
}

// applyOpaqueHostTypes stamps each field the target declared a host type for with
// that type, keyed "<DefType>.<property>". A table entry naming a property this
// def does not carry is left unapplied here and reported by the generator's own
// registry gate, which reads the tables in the direction a lookup cannot.
//
// An entry whose host type IS the spelling the annotation already resolved to is
// deliberately NOT stamped. The table records a DIVERGENCE between what the schema
// states and what the destination package declares, and where there is none the
// field's own arm is already right: an opaque field declared as the opaque type
// carries its bytes verbatim, while the stamped path re-encodes them through the
// value's own JSON marshalling, which compacts. The counterpart carries them
// verbatim, so stamping such a field would put different bytes on the two ends of
// the wire for the same value. The entry is still required — generation refuses an
// unnamed opaque field, and answering "the declaration agrees" is how a target
// says so — but it selects no different arm.
func applyOpaqueHostTypes(fields []codecField, typeName string, opaqueHostTypes map[string]string) []codecField {
	if len(opaqueHostTypes) == 0 {
		return fields
	}
	out := append([]codecField(nil), fields...)
	for i := range out {
		if host, ok := opaqueHostTypes[typeName+"."+out[i].key]; ok && host != out[i].goType {
			out[i].hostOpaqueType = host
		}
	}
	return out
}

// cborOmitType returns the Go type the omission decision must be asked of. For a
// field carried opaquely against a hand-written declaration that is the declared
// type, not the opaque spelling the annotation resolved to: an order-preserving
// container's emptiness is not a byte slice's, and guarding on the wrong one
// either fails to compile or silently contradicts the field's own tag.
func cborOmitType(f codecField) string {
	if f.hostOpaqueType != "" {
		return f.hostOpaqueType
	}
	return f.goType
}

// cborKeyLess orders two text-string map keys by the bytewise order of their
// CBOR encodings (RFC 8949 §4.2.1). The length head dominates: a shorter
// encoded length sorts first; equal lengths compare by UTF-8 content. This is
// the generation-time twin of the runtime cborLessKey helper, so a struct's
// gen-time field order matches a plain map's runtime key order and a reference
// encoder's runtime struct-field sort.
func cborKeyLess(a, b string) bool {
	if len(a) != len(b) {
		ha := cborStrHead(len(a))
		hb := cborStrHead(len(b))
		for i := 0; i < len(ha) && i < len(hb); i++ {
			if ha[i] != hb[i] {
				return ha[i] < hb[i]
			}
		}
		return len(ha) < len(hb)
	}
	return a < b
}

// orderedMapValueType reports whether goType is an order-preserving ordered-map
// spelling and, when it is, returns its value type.
//
// Both the package-qualified spelling and the bare one are recognised, because
// which of the two a codec sees depends on where that codec is emitted: a codec
// emitted into the package that declares the ordered map sees the bare spelling,
// since a package cannot qualify its own types, while a codec emitted anywhere
// else sees the qualified one. Recognising both here is what keeps every call
// site from normalising the spelling itself, which is where the two forms would
// drift apart.
//
// Bracket matching is balanced, so a nested ordered map (an ordered map of
// ordered maps) yields the inner ordered map rather than a truncated prefix.
func orderedMapValueType(goType string) (string, bool) {
	prefix := "types.OrderedMap["
	if !strings.HasPrefix(goType, prefix) {
		prefix = "OrderedMap["
	}
	if !strings.HasPrefix(goType, prefix) || !strings.HasSuffix(goType, "]") {
		return "", false
	}
	depth := 0
	for i := len(prefix) - 1; i < len(goType); i++ {
		switch goType[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				if i != len(goType)-1 {
					return "", false
				}
				return goType[len(prefix):i], true
			}
		}
	}
	return "", false
}

// isOrderedMapSpelling reports whether goType spells an order-preserving
// container, through orderedMapValueType so every backend asks one question of
// one predicate.
func isOrderedMapSpelling(goType string) bool {
	_, ok := orderedMapValueType(goType)
	return ok
}

// orderedContainerLevels describes the containers a type spelling nests along its
// value path — the container itself, then what it holds, and so on down to the
// first value that is not a container — reporting at each level whether that
// container is order-preserving. A pointer is looked through, because it changes
// no container the wire carries. `map[string]OrderedMap[string]` is a plain map
// holding order-preserving ones, so it reads [false, true].
func orderedContainerLevels(goType string) []bool {
	var levels []bool
	for {
		goType = strings.TrimLeft(goType, "*")
		if val, ok := orderedMapValueType(goType); ok {
			levels = append(levels, true)
			goType = val
			continue
		}
		switch {
		case strings.HasPrefix(goType, "map["):
			levels = append(levels, false)
			goType = goType[strings.IndexByte(goType, ']')+1:]
		case strings.HasPrefix(goType, "[]") && goType != "[]byte":
			levels = append(levels, false)
			goType = goType[2:]
		default:
			return levels
		}
	}
}

// checkVocabularyKeepsOrderedContainers refuses a target whose vocabulary would
// turn an order-preserving container into something else at any level it nests.
//
// A vocabulary exists to rewrite spellings a destination package cannot name,
// and an order-preserving container's VALUES are often such a spelling. The
// container is not: the schema marks it because its order is part of what it
// carries, and the codec writes that order on both encodings. An entry rewriting
// the container to a plain map would silently opt that one field, in that one
// target, out of the order the schema marks — a per-target encoding switch, which
// is exactly what keying the form on the marking rules out. So the refusal names
// the target, the entry and the level, and generation stops.
func checkVocabularyKeepsOrderedContainers(t codecTarget, label string) error {
	keys := make([]string, 0, len(t.vocabulary))
	for k := range t.vocabulary {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, from := range keys {
		to := t.vocabulary[from]
		fromLevels, toLevels := orderedContainerLevels(from), orderedContainerLevels(to)
		for level, ordered := range fromLevels {
			if !ordered {
				continue
			}
			if level >= len(toLevels) || !toLevels[level] {
				return fmt.Errorf("%s: the vocabulary entry %q -> %q spells an order-preserving container "+
					"at nesting level %d of the key but not of the value, so the field it rewrites would lose the "+
					"order its schema marks. A vocabulary entry may rewrite what an order-preserving container holds, "+
					"never the container itself: map it to the destination package's own order-preserving container",
					label, from, to, level)
			}
		}
	}
	return nil
}

// cborStrHead returns the CBOR major-type-3 (text string) length head for a
// string of the given byte length, so the key comparator can order by encoded
// head bytes.
func cborStrHead(n int) []byte {
	switch {
	case n < 24:
		return []byte{0x60 | byte(n)}
	case n < 0x100:
		return []byte{0x78, byte(n)}
	case n < 0x10000:
		return []byte{0x79, byte(n >> 8), byte(n)}
	default:
		return []byte{0x7a, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	}
}

// emitCBOREncode writes EncodeCBOR (the []byte-returning entry point) and the
// appendCBOR worker that builds the definite-length CBOR map: it counts the
// present fields for the map head, then appends each present field's key and
// encoded value in canonical order.
func emitCBOREncode(b *strings.Builder, typeName string, sorted []codecField, defTypes map[string]bool) {
	fmt.Fprintf(b, "// EncodeCBOR encodes %s as canonical CBOR (RFC 8949 §4.2.1; floats per\n", typeName)
	fmt.Fprintf(b, "// CBOR CDE §4.2), dispatch-free.\n")
	fmt.Fprintf(b, "func (t %s) EncodeCBOR() ([]byte, error) {\n\treturn t.appendCBOR(nil)\n}\n\n", typeName)

	fmt.Fprintf(b, "// appendCBOR appends %s's canonical CBOR encoding to dst. Fields emit in\n", typeName)
	fmt.Fprintf(b, "// canonical key order (fixed at generation time), omitting empty\n")
	fmt.Fprintf(b, "// non-required fields so the map head's pair count matches.\n")
	fmt.Fprintf(b, "func (t %s) appendCBOR(dst []byte) ([]byte, error) {\n", typeName)

	nRequired := 0
	for _, f := range sorted {
		if f.required || omitGuard("t."+f.field, cborOmitType(f), f.schemaType) == "" {
			nRequired++
		}
	}
	fmt.Fprintf(b, "\tn := %d\n", nRequired)
	for _, f := range sorted {
		guard := omitGuard("t."+f.field, cborOmitType(f), f.schemaType)
		if !f.required && guard != "" {
			fmt.Fprintf(b, "\tif %s {\n\t\tn++\n\t}\n", guard)
		}
	}
	b.WriteString("\tdst = appendCBORHead(dst, 5, uint64(n))\n")

	needErr := false
	for _, f := range sorted {
		if cborFieldUsesErr(f.goType, defTypes) {
			needErr = true
			break
		}
	}
	if needErr {
		b.WriteString("\tvar err error\n")
	}
	for _, f := range sorted {
		guard := omitGuard("t."+f.field, cborOmitType(f), f.schemaType)
		if !f.required && guard != "" {
			fmt.Fprintf(b, "\tif %s {\n", guard)
			emitCBOREncodeKV(b, f, "\t\t", defTypes)
			b.WriteString("\t}\n")
		} else {
			emitCBOREncodeKV(b, f, "\t", defTypes)
		}
	}
	b.WriteString("\treturn dst, nil\n}\n\n")
}

// emitCBOREncodeKV appends one field's canonical key text-string followed by
// its encoded value.
func emitCBOREncodeKV(b *strings.Builder, f codecField, indent string, defTypes map[string]bool) {
	fmt.Fprintf(b, "%sdst = appendCBORTextString(dst, %q)\n", indent, f.key)
	if f.hostOpaqueType != "" {
		// Carried opaquely against a hand-written declaration: the value's own JSON
		// encoding is the verbatim payload, so it goes through the opaque arm rather
		// than the arm the annotation's spelling would select. For an order-preserving
		// container that encoding is author-ordered, which is how the order survives a
		// wire whose counterpart never looks inside these bytes.
		emitCBOREncodeOpaqueAny(b, "t."+f.field, indent)
		return
	}
	emitCBOREncodeValue(b, "t."+f.field, f.goType, f.schemaType, indent, defTypes)
}

// emitCBOREncodeValue appends the canonical CBOR encoding of the lvalue src of
// the given resolved Go type to dst.
//
// schemaType is the JSON Schema `type` the field declared, and it is what lets a
// named type over a scalar be encoded as that scalar; it is empty for a value
// reached inside a composite, where the element's own declared type is not
// carried this far. See cborNamedScalar.
func emitCBOREncodeValue(b *strings.Builder, src, goType, schemaType, indent string, defTypes map[string]bool) {
	omVal, isOrderedMap := orderedMapValueType(goType)
	named := cborNamedScalar(goType, schemaType, defTypes)
	switch {
	case goType == "string":
		fmt.Fprintf(b, "%sdst = appendCBORTextString(dst, %s)\n", indent, src)
	case goType == "int" || goType == "int64":
		fmt.Fprintf(b, "%sdst = appendCBORInt(dst, int64(%s))\n", indent, src)
	case goType == "float64":
		fmt.Fprintf(b, "%sdst = appendCBORFloat(dst, %s)\n", indent, src)
	case goType == "bool":
		fmt.Fprintf(b, "%sdst = appendCBORBool(dst, %s)\n", indent, src)
	case goType == "[]byte":
		fmt.Fprintf(b, "%sdst = appendCBORByteString(dst, %s)\n", indent, src)
	case goType == "json.RawMessage":
		// R10: opaque passthrough carries as a byte-string of the verbatim bytes.
		fmt.Fprintf(b, "%sdst = appendCBORByteString(dst, %s)\n", indent, src)
	case strings.HasPrefix(goType, "*"):
		elem := goType[1:]
		if defTypes[elem] {
			// In-package only, and stated because the bound is not visible from the
			// emitted line: a pointer to a QUALIFIED generated type emits this same
			// unexported call and fails to compile on it. That is the intended
			// outcome rather than an oversight — no schema declares such a field, so
			// teaching this arm the cross-package form would add a path nothing
			// exercises, and routing both arms through one emitter would change the
			// shape of every pointer-to-def codec already committed.
			fmt.Fprintf(b, "%sif %s == nil {\n%s\tdst = append(dst, 0xf6)\n%s} else if dst, err = %s.appendCBOR(dst); err != nil {\n%s\treturn nil, err\n%s}\n", indent, src, indent, indent, src, indent, indent)
		} else {
			// Pointer to a scalar: a present pointer encodes as the scalar (the
			// caller's omit guard drops a nil pointer).
			switch elem {
			case "string", "bool", "int", "int64", "float64", "[]byte":
				emitCBOREncodeValue(b, "(*"+src+")", elem, "", indent, defTypes)
			default:
				emitCBOREncodeOpaqueAny(b, src, indent)
			}
		}
	case defTypes[goType] && crossPackageDefType(goType):
		// A generated type declared in another package: its codec is generated
		// there, so the dispatch goes through the exported entry point — the
		// package-local worker and the streaming reader it takes are both
		// unexported, and the reader is a distinct type per package besides. The
		// nested encoding is a single complete CBOR item, so appending it is the
		// same wire as encoding it in place.
		fmt.Fprintf(b, "%sif enc, encErr := %s.EncodeCBOR(); encErr != nil {\n%s\treturn nil, encErr\n%s} else {\n%s\tdst = append(dst, enc...)\n%s}\n",
			indent, src, indent, indent, indent, indent)
	case defTypes[goType]:
		fmt.Fprintf(b, "%sif dst, err = %s.appendCBOR(dst); err != nil {\n%s\treturn nil, err\n%s}\n", indent, src, indent, indent)
	case isOrderedMap:
		emitCBOREncodeOrderedMap(b, src, omVal, indent, defTypes)
	case strings.HasPrefix(goType, "map["):
		valType := goType[strings.IndexByte(goType, ']')+1:]
		emitCBOREncodeMap(b, src, valType, indent, defTypes)
	case strings.HasPrefix(goType, "[]"):
		emitCBOREncodeSlice(b, src, goType[2:], indent, defTypes)
	case named != "":
		// A named type over a scalar: encode the scalar it stands for, converting
		// at the boundary. Without this the name matches no case above and the
		// value falls to the opaque arm below, which would put a byte-string of
		// JSON bytes on the wire where the other end reads a plain scalar.
		emitCBOREncodeValue(b, named+"("+src+")", named, "", indent, defTypes)
	default:
		// Bare any / interface{}: an opaque value (R10). Marshal it to its JSON
		// bytes and carry them as a byte-string, the json.RawMessage analog — the
		// one residual stdlib encode, reached only for a value the guest authors.
		emitCBOREncodeOpaqueAny(b, src, indent)
	}
}

// cborNamedScalar returns the builtin scalar spelling a named type stands for, or
// "" when goType is not such a type.
//
// The codec classifies a value by the SPELLING of its Go type, and a distinct
// named type over a string (or an integer, a float, a bool) is a spelling it
// cannot place — so it reaches the opaque arm and carries a JSON fragment where
// the counterpart reads a scalar. The schema still says plainly what kind the
// value is, so the kind is read from there and the encode/decode converts at the
// boundary. This is the same fallback the omit decision already makes for the
// same reason: the Go type is a name, and a name alone does not reveal the kind
// underneath it.
//
// The alternative — rewriting the named type to its builtin through the target's
// vocabulary — works only where the same target also emits the field's
// declaration. Where the declaration is hand-written, rewriting the codec's view
// of the type does not change the field, and the emitted conversion-free code
// would not compile.
//
// Two guards keep this narrow. A composite spelling is excluded by construction
// (a bracket, a star, a brace or a space marks one), and so is every spelling the
// switch above already places, so no classification this function makes can
// displace one made there.
func cborNamedScalar(goType, schemaType string, defTypes map[string]bool) string {
	if goType == "" || schemaType == "" || defTypes[goType] {
		return ""
	}
	if strings.ContainsAny(goType, "[]*{} ") {
		return ""
	}
	switch goType {
	case "string", "int", "int64", "float64", "bool", "any", "interface{}", "json.RawMessage":
		return ""
	}
	switch schemaType {
	case "string":
		return "string"
	case "integer":
		return "int64"
	case "number":
		return "float64"
	case "boolean":
		return "bool"
	}
	return ""
}

// emitCBOREncodeOpaqueAny appends a bare opaque value as a CBOR byte-string of
// its JSON bytes (R10).
func emitCBOREncodeOpaqueAny(b *strings.Builder, src, indent string) {
	fmt.Fprintf(b, "%sif raw, mErr := json.Marshal(%s); mErr != nil {\n%s\treturn nil, mErr\n%s} else {\n%s\tdst = appendCBORByteString(dst, raw)\n%s}\n", indent, src, indent, indent, indent, indent)
}

// emitCBOREncodeMap appends a plain string-keyed map as a canonical CBOR map:
// keys sort at runtime by their encoded text-key bytes, then each value encodes
// through emitCBOREncodeValue.
func emitCBOREncodeMap(b *strings.Builder, src, valType, indent string, defTypes map[string]bool) {
	fmt.Fprintf(b, "%s{\n", indent)
	fmt.Fprintf(b, "%s\tkeys := make([]string, 0, len(%s))\n", indent, src)
	fmt.Fprintf(b, "%s\tfor k := range %s {\n%s\t\tkeys = append(keys, k)\n%s\t}\n", indent, src, indent, indent)
	fmt.Fprintf(b, "%s\tsortCBORKeys(keys)\n", indent)
	fmt.Fprintf(b, "%s\tdst = appendCBORHead(dst, 5, uint64(len(keys)))\n", indent)
	fmt.Fprintf(b, "%s\tfor _, k := range keys {\n", indent)
	fmt.Fprintf(b, "%s\t\tdst = appendCBORTextString(dst, k)\n", indent)
	fmt.Fprintf(b, "%s\t\tmv := %s[k]\n", indent, src)
	emitCBOREncodeValue(b, "mv", valType, "", indent+"\t\t", defTypes)
	fmt.Fprintf(b, "%s\t}\n", indent)
	fmt.Fprintf(b, "%s}\n", indent)
}

// emitCBOREncodeOrderedMap appends an order-preserving map in its array form: a
// definite-length CBOR array holding one two-element array per entry, the
// text-string key then the value, in the map's own order.
//
// The form is chosen by the field's resolved type and by nothing else: any field
// whose schema node marks the container order-preserving reaches this arm, in
// every codec target, so no socket and no target chooses an encoding of its own.
// The form is still canonical. A map keeps its keys sorted because a map carries
// no order of its own, while this container's order is part of its content; the
// array writes that order as the content it is, so identical input still yields
// identical bytes. A plain string-keyed map keeps the sorted map form, which is
// why a type can carry both forms side by side.
//
// Each value is encoded by the ordinary value rule, so a nested order-preserving
// container is itself an array of entries, and a value carried opaquely stays a
// byte string of its verbatim JSON.
func emitCBOREncodeOrderedMap(b *strings.Builder, src, valType, indent string, defTypes map[string]bool) {
	fmt.Fprintf(b, "%sdst = appendCBORHead(dst, 4, uint64(%s.Len()))\n", indent, src)
	fmt.Fprintf(b, "%sfor k, mv := range %s.All() {\n", indent, src)
	fmt.Fprintf(b, "%s\tdst = appendCBORHead(dst, 4, 2)\n", indent)
	fmt.Fprintf(b, "%s\tdst = appendCBORTextString(dst, k)\n", indent)
	emitCBOREncodeValue(b, "mv", valType, "", indent+"\t", defTypes)
	fmt.Fprintf(b, "%s}\n", indent)
}

// emitCBOREncodeSlice appends a slice as a canonical CBOR array in element
// order.
func emitCBOREncodeSlice(b *strings.Builder, src, elemType, indent string, defTypes map[string]bool) {
	fmt.Fprintf(b, "%sdst = appendCBORHead(dst, 4, uint64(len(%s)))\n", indent, src)
	fmt.Fprintf(b, "%sfor i := range %s {\n", indent, src)
	fmt.Fprintf(b, "%s\tev := %s[i]\n", indent, src)
	emitCBOREncodeValue(b, "ev", elemType, "", indent+"\t", defTypes)
	fmt.Fprintf(b, "%s}\n", indent)
}

// crossPackageDefType reports whether a generated def type's spelling names
// another package's type, which decides whether the dispatch may use the
// package-local unexported worker or must go through the exported entry point.
//
// The test is the package selector, and it is exact rather than a heuristic: a
// def name comes from a schema's $defs and is a bare Go identifier, and the
// in-package cross-codec surface is same-package by its own contract, so every
// spelling reaching the def-type arm from either of those is dotless. A dotted
// one can only have come from a target naming a qualified type deliberately.
//
// It is consulted only inside that arm. A spelling like json.RawMessage carries a
// selector too, but it is placed by an earlier arm and never reaches this one.
func crossPackageDefType(goType string) bool {
	return strings.Contains(goType, ".")
}

// cborFieldUsesErr reports whether the encode of the given type references the
// shared `err` variable in appendCBOR (so it is declared only when used). Only a
// nested def type or a pointer to one — encoded via `dst, err = v.appendCBOR(dst)`
// — uses it, directly or through a map/slice. A bare opaque `any` can also fail,
// but it uses its own locally-scoped error variable, so it does NOT require the
// shared `err`.
//
// A cross-package def type is the same case as the bare opaque one: its dispatch
// goes through the exported entry point and carries its own scoped error, so it
// must NOT be reported as using the shared one — a field that were would declare
// `err` for a body that never assigns it, and the emitted codec would not compile.
func cborFieldUsesErr(goType string, defTypes map[string]bool) bool {
	if valType, ok := orderedMapValueType(goType); ok {
		return cborFieldUsesErr(valType, defTypes)
	}
	switch {
	case strings.HasPrefix(goType, "*"):
		// Left as the in-package answer on purpose: the pointer-to-def ENCODE arm is
		// not taught the cross-package form (see emitCBOREncodeValue), so a qualified
		// pointer field emits the unexported call and fails to compile on it. Reporting
		// no shared `err` here would add a second, misleading "undefined: err" to that
		// failure and bury the one that names the cause.
		return defTypes[goType[1:]]
	case defTypes[goType]:
		return !crossPackageDefType(goType)
	case strings.HasPrefix(goType, "map["):
		return cborFieldUsesErr(goType[strings.IndexByte(goType, ']')+1:], defTypes)
	case goType == "[]byte":
		return false
	case strings.HasPrefix(goType, "[]"):
		return cborFieldUsesErr(goType[2:], defTypes)
	default:
		return false
	}
}

// emitCBORDecode writes DecodeCBOR (the []byte entry point) and the decodeCBOR
// worker that reads a definite-length CBOR map, dispatching each key to its
// field decode and skipping unknown keys.
//
// In the plugin binding (binding true) the worker also refuses a map that leaves
// out a key the shape requires, naming the first such key in declared order. The
// refusal sits in the worker, so it holds at every level a payload nests: each
// nested value decodes through its own type's worker. It is the contract the
// Rust and TypeScript bindings keep — a guest decodes an input the host wrote
// with a generated encoder, which writes every required key whatever its value,
// so an absent one is a fault in transit or on the far side, and defaulting it
// would hand the guest an empty value it cannot tell from a real one. A required
// key counts as carried whatever its value, an empty list included.
//
// A compiler codec keeps the lenient worker: the host reads a guest's output
// through the strict entry point, whose key check covers the top level.
func emitCBORDecode(b *strings.Builder, typeName string, fields []codecField, defTypes map[string]bool, binding bool) {
	var required []string
	if binding {
		for _, f := range fields {
			if f.required {
				required = append(required, f.key)
			}
		}
	}
	fmt.Fprintf(b, "// DecodeCBOR decodes %s from canonical CBOR, dispatch-free. Unknown keys\n", typeName)
	if binding {
		fmt.Fprintf(b, "// are skipped; a map that leaves out a key its shape requires is refused,\n")
		fmt.Fprintf(b, "// naming the key, at this level and at every level the value nests.\n")
	} else {
		fmt.Fprintf(b, "// are skipped.\n")
	}
	fmt.Fprintf(b, "func (t *%s) DecodeCBOR(data []byte) error {\n\tdec := &cborDec{data: data}\n\treturn t.decodeCBOR(dec)\n}\n\n", typeName)

	fmt.Fprintf(b, "func (t *%s) decodeCBOR(dec *cborDec) error {\n", typeName)
	b.WriteString("\tn, err := dec.readMapHeader()\n\tif err != nil {\n\t\treturn err\n\t}\n")
	if len(required) > 0 {
		fmt.Fprintf(b, "\tvar carried [%d]bool\n", len(required))
	}
	b.WriteString("\tfor i := 0; i < n; i++ {\n")
	b.WriteString("\t\tkey, err := dec.readTextString()\n\t\tif err != nil {\n\t\t\treturn err\n\t\t}\n")
	b.WriteString("\t\tswitch key {\n")
	for _, f := range fields {
		fmt.Fprintf(b, "\t\tcase %q:\n", f.key)
		if i := slices.Index(required, f.key); i >= 0 {
			fmt.Fprintf(b, "\t\t\tcarried[%d] = true\n", i)
		}
		emitCBORDecodeField(b, f, "\t\t\t", defTypes)
	}
	b.WriteString("\t\tdefault:\n\t\t\tif err := dec.skip(); err != nil {\n\t\t\t\treturn err\n\t\t\t}\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t}\n")
	if len(required) > 0 {
		quoted := make([]string, len(required))
		for i, k := range required {
			quoted[i] = fmt.Sprintf("%q", k)
		}
		fmt.Fprintf(b, "\tfor i, k := range [...]string{%s} {\n", strings.Join(quoted, ", "))
		fmt.Fprintf(b, "\t\tif !carried[i] {\n\t\t\treturn fmt.Errorf(%q, k)\n\t\t}\n\t}\n", missingRequiredFieldFormat)
	}
	b.WriteString("\treturn nil\n}\n\n")
}

// emitCBORDecodeStrict writes T.DecodeCBORStrict: the same decode as DecodeCBOR,
// preceded by a pass that refuses a top-level key the type's shape does not
// declare instead of skipping it, and a key the shape requires that the map does
// not carry. The declared and required key sets are written from the same
// resolved field slice that drives DecodeCBOR's case arms, through the one
// renderer the text encoding's strict entry point also writes its call with, so
// neither can disagree about what the shape declares — adding a schema field
// moves both at once.
//
// Two entry points rather than one strict decoder: DecodeCBOR is what every
// round-trip, golden vector and cross-language parity fixture reads, and a
// payload carrying a field the reader does not know is a normal
// forward-compatible read there. The strict entry point exists for the narrower
// case where the payload's identity is carried by its keys — a plugin's output
// read at a socket — and where skipping an unknown key produces an empty result
// that no consumer can tell from a real one.
//
// A pre-pass rather than a flag threaded through the reader, and the reason is
// not economy. Keeping the refusal outside the decode body leaves one decode
// implementation per type: the strict entry point checks the keys and then
// delegates, so a nested value decodes through exactly the code the lenient path
// uses. It also makes the top-level bound structural rather than conventional —
// the pass reads the outer map's own keys and skips each value whole, so it
// cannot reach a nested key even by accident.
//
// The Go backend only. The case it serves is a socket OUTPUT read at a boundary
// whose entry function is configurable per attachment, and only the host reads
// one: a guest decodes an input the host itself produced, which no configuration
// can misdirect. So the Rust and TypeScript backends carry no equivalent. Their
// decoders refuse an absent required key on their own, as the plugin binding's
// worker does (see emitCBORDecode), so in the binding the entry point's own
// addition is the refusal of an undeclared key, and its doc says so.
func emitCBORDecodeStrict(b *strings.Builder, typeName string, fields []codecField, binding bool) {
	fmt.Fprintf(b, "// DecodeCBORStrict decodes %s exactly as DecodeCBOR does, except\n", typeName)
	if binding {
		fmt.Fprintf(b, "// that a top-level key this shape does not declare is refused rather than\n")
		fmt.Fprintf(b, "// skipped, naming the key. It is the entry point for a payload whose identity\n")
		fmt.Fprintf(b, "// is carried by the keys it holds, where skipping an unknown key would yield\n")
		fmt.Fprintf(b, "// an empty value indistinguishable from a real one. The check reads the map's\n")
		fmt.Fprintf(b, "// own keys and does not descend; a key the shape requires is refused at every\n")
		fmt.Fprintf(b, "// level by the decode itself, in the same words.\n")
	} else {
		fmt.Fprintf(b, "// that a top-level key this shape does not declare is refused rather than\n")
		fmt.Fprintf(b, "// skipped, and so is a map missing a key the shape requires, each naming the\n")
		fmt.Fprintf(b, "// key. It is the entry point for a payload whose identity is carried by the\n")
		fmt.Fprintf(b, "// keys it holds, where skipping an unknown key or defaulting an absent one\n")
		fmt.Fprintf(b, "// would yield an empty value indistinguishable from a real one. The check\n")
		fmt.Fprintf(b, "// reads the map's own keys and does not descend.\n")
	}
	fmt.Fprintf(b, "func (t *%s) DecodeCBORStrict(data []byte) error {\n", typeName)
	fmt.Fprintf(b, "\tif err := checkCBORKeySet(data, %s); err != nil {\n\t\treturn err\n\t}\n", keySetArgs(fields))
	b.WriteString("\treturn t.DecodeCBOR(data)\n")
	b.WriteString("}\n\n")
}

// emitCBORDecodeField decodes one field into t.<field>. Every shape — including
// a nested map or slice in value position — descends through emitCBORDecodeValue.
func emitCBORDecodeField(b *strings.Builder, f codecField, indent string, defTypes map[string]bool) {
	if f.hostOpaqueType != "" {
		// The mirror of the encode side: read the byte-string and let the declared
		// type decode its own JSON, so an order-preserving container is rebuilt in the
		// order the bytes carry.
		emitCBORDecodeOpaqueAny(b, "t."+f.field, indent)
		return
	}
	emitCBORDecodeValue(b, "t."+f.field, f.goType, f.schemaType, indent, defTypes)
}

// emitCBORDecodeValue decodes the next CBOR item into the lvalue dst of the given
// resolved Go type. Maps and slices generate a block-scoped loop that builds the
// collection and assigns it to dst, so a nested composite (a map of maps, a slice
// of maps) decodes correctly rather than falling through to the opaque path.
//
// schemaType carries the field's declared JSON Schema type, so a named type over
// a scalar decodes as that scalar and converts on assignment; it is empty for a
// value reached inside a composite. See cborNamedScalar.
func emitCBORDecodeValue(b *strings.Builder, dst, goType, schemaType, indent string, defTypes map[string]bool) {
	omVal, isOrderedMap := orderedMapValueType(goType)
	named := cborNamedScalar(goType, schemaType, defTypes)
	switch {
	case goType == "string":
		fmt.Fprintf(b, "%sif s, err := dec.readTextString(); err != nil {\n%s\treturn err\n%s} else {\n%s\t%s = s\n%s}\n", indent, indent, indent, indent, dst, indent)
	case goType == "int" || goType == "int64":
		fmt.Fprintf(b, "%sif v, err := dec.readInt(); err != nil {\n%s\treturn err\n%s} else {\n%s\t%s = %s(v)\n%s}\n", indent, indent, indent, indent, dst, goType, indent)
	case goType == "float64":
		fmt.Fprintf(b, "%sif v, err := dec.readFloat(); err != nil {\n%s\treturn err\n%s} else {\n%s\t%s = v\n%s}\n", indent, indent, indent, indent, dst, indent)
	case goType == "bool":
		fmt.Fprintf(b, "%sif v, err := dec.readBool(); err != nil {\n%s\treturn err\n%s} else {\n%s\t%s = v\n%s}\n", indent, indent, indent, indent, dst, indent)
	case goType == "[]byte":
		fmt.Fprintf(b, "%sif v, err := dec.readByteString(); err != nil {\n%s\treturn err\n%s} else {\n%s\t%s = v\n%s}\n", indent, indent, indent, indent, dst, indent)
	case goType == "json.RawMessage":
		fmt.Fprintf(b, "%sif v, err := dec.readByteString(); err != nil {\n%s\treturn err\n%s} else {\n%s\t%s = json.RawMessage(v)\n%s}\n", indent, indent, indent, indent, dst, indent)
	case strings.HasPrefix(goType, "*"):
		elem := goType[1:]
		if defTypes[elem] {
			fmt.Fprintf(b, "%s{\n%s\tv := new(%s)\n%s\tif err := v.decodeCBOR(dec); err != nil {\n%s\t\treturn err\n%s\t}\n%s\t%s = v\n%s}\n", indent, indent, elem, indent, indent, indent, indent, dst, indent)
		} else {
			switch elem {
			case "string", "bool", "int", "int64", "float64", "[]byte":
				fmt.Fprintf(b, "%s{\n%s\tvar sv %s\n", indent, indent, elem)
				emitCBORDecodeValue(b, "sv", elem, "", indent+"\t", defTypes)
				fmt.Fprintf(b, "%s\t%s = &sv\n%s}\n", indent, dst, indent)
			default:
				emitCBORDecodeOpaqueAny(b, dst, indent)
			}
		}
	case defTypes[goType] && crossPackageDefType(goType):
		// The mirror of the encode side. The other package's streaming worker is
		// unexported and takes that package's own reader type, so the only reachable
		// entry point takes a complete document: capture exactly one item off this
		// reader and hand its bytes over. skip advances past one complete item
		// whatever its shape, so the captured slice is that item and nothing else.
		fmt.Fprintf(b, "%s{\n", indent)
		fmt.Fprintf(b, "%s\tstart := dec.pos\n", indent)
		fmt.Fprintf(b, "%s\tif err := dec.skip(); err != nil {\n%s\t\treturn err\n%s\t}\n", indent, indent, indent)
		fmt.Fprintf(b, "%s\tif err := (&%s).DecodeCBOR(dec.data[start:dec.pos]); err != nil {\n%s\t\treturn err\n%s\t}\n", indent, dst, indent, indent)
		fmt.Fprintf(b, "%s}\n", indent)
	case defTypes[goType]:
		fmt.Fprintf(b, "%sif err := (&%s).decodeCBOR(dec); err != nil {\n%s\treturn err\n%s}\n", indent, dst, indent, indent)
	case isOrderedMap:
		// The mirror of the array form: entries are read in wire order and set in
		// that order, so the container is rebuilt in the order the bytes carry. An
		// entry that repeats a key is refused rather than merged, because an encoder
		// of this form never writes one: a repeat is malformed input, and keeping
		// either value would silently decide which of the two the sender meant.
		fmt.Fprintf(b, "%s{\n", indent)
		fmt.Fprintf(b, "%s\tmn, err := dec.readArrayHeader()\n%s\tif err != nil {\n%s\t\treturn err\n%s\t}\n", indent, indent, indent, indent)
		fmt.Fprintf(b, "%s\tvar om %s\n", indent, goType)
		fmt.Fprintf(b, "%s\tfor mi := 0; mi < mn; mi++ {\n", indent)
		fmt.Fprintf(b, "%s\t\tmk, err := dec.readEntryKey()\n%s\t\tif err != nil {\n%s\t\t\treturn err\n%s\t\t}\n", indent, indent, indent, indent)
		fmt.Fprintf(b, "%s\t\tif _, dup := om.Get(mk); dup {\n%s\t\t\treturn duplicateKeyError(mk)\n%s\t\t}\n", indent, indent, indent)
		fmt.Fprintf(b, "%s\t\tvar mv %s\n", indent, omVal)
		if hostOrderedAnyValue(goType, omVal) {
			emitCBORDecodeOrderedAny(b, "mv", indent+"\t\t")
		} else {
			emitCBORDecodeValue(b, "mv", omVal, "", indent+"\t\t", defTypes)
		}
		fmt.Fprintf(b, "%s\t\tom.Set(mk, mv)\n", indent)
		fmt.Fprintf(b, "%s\t}\n", indent)
		fmt.Fprintf(b, "%s\t%s = om\n", indent, dst)
		fmt.Fprintf(b, "%s}\n", indent)
	case strings.HasPrefix(goType, "map["):
		valType := goType[strings.IndexByte(goType, ']')+1:]
		fmt.Fprintf(b, "%s{\n", indent)
		fmt.Fprintf(b, "%s\tmn, err := dec.readMapHeader()\n%s\tif err != nil {\n%s\t\treturn err\n%s\t}\n", indent, indent, indent, indent)
		fmt.Fprintf(b, "%s\tm := make(%s, mn)\n", indent, goType)
		fmt.Fprintf(b, "%s\tfor mi := 0; mi < mn; mi++ {\n", indent)
		fmt.Fprintf(b, "%s\t\tmk, err := dec.readTextString()\n%s\t\tif err != nil {\n%s\t\t\treturn err\n%s\t\t}\n", indent, indent, indent, indent)
		fmt.Fprintf(b, "%s\t\tvar mv %s\n", indent, valType)
		emitCBORDecodeValue(b, "mv", valType, "", indent+"\t\t", defTypes)
		fmt.Fprintf(b, "%s\t\tm[mk] = mv\n", indent)
		fmt.Fprintf(b, "%s\t}\n", indent)
		fmt.Fprintf(b, "%s\t%s = m\n", indent, dst)
		fmt.Fprintf(b, "%s}\n", indent)
	case strings.HasPrefix(goType, "[]"):
		elemType := goType[2:]
		fmt.Fprintf(b, "%s{\n", indent)
		fmt.Fprintf(b, "%s\tsn, err := dec.readArrayHeader()\n%s\tif err != nil {\n%s\t\treturn err\n%s\t}\n", indent, indent, indent, indent)
		fmt.Fprintf(b, "%s\ts := make(%s, 0, sn)\n", indent, goType)
		fmt.Fprintf(b, "%s\tfor si := 0; si < sn; si++ {\n", indent)
		fmt.Fprintf(b, "%s\t\tvar ev %s\n", indent, elemType)
		emitCBORDecodeValue(b, "ev", elemType, "", indent+"\t\t", defTypes)
		fmt.Fprintf(b, "%s\t\ts = append(s, ev)\n", indent)
		fmt.Fprintf(b, "%s\t}\n", indent)
		fmt.Fprintf(b, "%s\t%s = s\n", indent, dst)
		fmt.Fprintf(b, "%s}\n", indent)
	case named != "":
		// A named type over a scalar: decode the scalar it stands for into a local
		// and convert on assignment. The mirror of the encode side's conversion —
		// without it the name reaches the opaque arm below and the decode expects a
		// byte-string where the wire carries a scalar.
		fmt.Fprintf(b, "%s{\n", indent)
		fmt.Fprintf(b, "%s\tvar nv %s\n", indent, named)
		emitCBORDecodeValue(b, "nv", named, "", indent+"\t", defTypes)
		fmt.Fprintf(b, "%s\t%s = %s(nv)\n", indent, dst, goType)
		fmt.Fprintf(b, "%s}\n", indent)
	default:
		// bare any / interface{}: read the opaque byte-string and decode its JSON
		// bytes with a number-preserving decoder, mirroring the JSON codec's
		// residual opaque decode.
		emitCBORDecodeOpaqueAny(b, dst, indent)
	}
}

// hostOrderedAnyValue reports whether an order-keeping container of the given Go
// type holds untyped values in the host vocabulary — types.OrderedMap[any], whose
// own text decode builds each value through the ordered-map value decoder.
func hostOrderedAnyValue(goType, omVal string) bool {
	return strings.HasPrefix(goType, "types.OrderedMap[") && (omVal == "any" || omVal == "interface{}")
}

// emitCBORDecodeOrderedAny decodes one untyped value of a host order-keeping
// container: read the byte-string carrying the value's JSON bytes and decode them
// through types.DecodeJSONValue, the decode the container's own text leg applies to
// each value it holds.
//
// The binary leg has to reach the same Go value the text leg does, and a bare
// opaque decode does not: it turns a nested object into a plain map, losing the
// key order its bytes carry, and leaves the numbers inside it as json.Number
// where the text leg's ordered map hands its reader nested ordered maps. A reader
// of the decoded value — a guest flattening a node's values into what it renders
// from — would then see a different value depending on which encoding crossed,
// so the decode is delegated to the one home of it rather than restated here.
func emitCBORDecodeOrderedAny(b *strings.Builder, dst, indent string) {
	fmt.Fprintf(b, "%sif raw, err := dec.readByteString(); err != nil {\n%s\treturn err\n", indent, indent)
	fmt.Fprintf(b, "%s} else if v, err := types.DecodeJSONValue(raw); err != nil {\n%s\treturn err\n", indent, indent)
	fmt.Fprintf(b, "%s} else {\n%s\t%s = v\n%s}\n", indent, indent, dst, indent)
}

// emitCBORDecodeOpaqueAny decodes a bare opaque any: read the byte-string (R10)
// and json.Unmarshal its bytes with UseNumber so nested integers stay integers.
func emitCBORDecodeOpaqueAny(b *strings.Builder, dst, indent string) {
	fmt.Fprintf(b, "%sif raw, err := dec.readByteString(); err != nil {\n%s\treturn err\n%s} else {\n", indent, indent, indent)
	fmt.Fprintf(b, "%s\td2 := json.NewDecoder(bytes.NewReader(raw))\n", indent)
	fmt.Fprintf(b, "%s\td2.UseNumber()\n", indent)
	fmt.Fprintf(b, "%s\tif err := d2.Decode(&%s); err != nil {\n%s\t\treturn err\n%s\t}\n%s}\n", indent, dst, indent, indent, indent)
}

// missingRequiredFieldFormat is the refusal of a payload that leaves out a key its
// shape requires, formatted with the key. Every Go emission of that refusal writes
// it from here — the binary and text strict entry points' key checks and the
// plugin binding's decode — so the three refuse one payload in one sentence.
const missingRequiredFieldFormat = "abi: missing required field %q"

// emitCBORHelpers writes the shared CBOR read/write helpers, the float16
// conversions, and the top-level key check the strict decode entry point calls.
// Emitted once per package (the helpers-bearing file), like the JSON helpers.
func emitCBORHelpers(b *strings.Builder) {
	b.WriteString(cborHelpersSrc)
}

// cborHelpersSrc is the shared CBOR machinery: the append-side head/scalar/
// float writers, the runtime key sort, the cborDec reader with its entry reader
// for an order-preserving map's array form, the refusal of a repeated key, and
// the top-level key check the strict decode entry point runs ahead of the lenient
// body. No runtime CBOR library is used — the canonical rules are inline here.
//
// The repeated-key refusal is the one sentence the package's order-keeping
// container also refuses with on its JSON leg, where the package declares one.
const cborHelpersSrc = `// appendCBORHead appends a CBOR head: the major type in the top three bits and
// the shortest length/argument encoding.
func appendCBORHead(dst []byte, major byte, arg uint64) []byte {
	mb := major << 5
	switch {
	case arg < 24:
		return append(dst, mb|byte(arg))
	case arg < 0x100:
		return append(dst, mb|24, byte(arg))
	case arg < 0x10000:
		return append(dst, mb|25, byte(arg>>8), byte(arg))
	case arg < 0x100000000:
		return append(dst, mb|26, byte(arg>>24), byte(arg>>16), byte(arg>>8), byte(arg))
	default:
		return append(dst, mb|27,
			byte(arg>>56), byte(arg>>48), byte(arg>>40), byte(arg>>32),
			byte(arg>>24), byte(arg>>16), byte(arg>>8), byte(arg))
	}
}

// appendCBORInt appends a signed integer as CBOR major type 0 (non-negative) or
// 1 (negative), shortest head.
func appendCBORInt(dst []byte, i int64) []byte {
	if i < 0 {
		return appendCBORHead(dst, 1, uint64(-1-i))
	}
	return appendCBORHead(dst, 0, uint64(i))
}

// appendCBORTextString appends s as a CBOR text string (major 3): shortest
// length head then the UTF-8 bytes verbatim.
func appendCBORTextString(dst []byte, s string) []byte {
	dst = appendCBORHead(dst, 3, uint64(len(s)))
	return append(dst, s...)
}

// appendCBORByteString appends b as a CBOR byte string (major 2): shortest
// length head then the bytes verbatim.
func appendCBORByteString(dst, b []byte) []byte {
	dst = appendCBORHead(dst, 2, uint64(len(b)))
	return append(dst, b...)
}

// appendCBORBool appends the fixed single-byte CBOR bool.
func appendCBORBool(dst []byte, v bool) []byte {
	if v {
		return append(dst, 0xf5)
	}
	return append(dst, 0xf4)
}

// appendCBORFloat appends f as a canonical CBOR float per CBOR CDE §4.2: the
// shortest of float16/float32/float64 that round-trips to the exact value, with
// NaN canonicalized to 0xf97e00, ±Inf to the float16 infinities, and ±0
// preserved by sign. No numeric reduction: an integer-valued float stays a
// float.
func appendCBORFloat(dst []byte, f float64) []byte {
	switch {
	case math.IsNaN(f):
		return append(dst, 0xf9, 0x7e, 0x00)
	case math.IsInf(f, 1):
		return append(dst, 0xf9, 0x7c, 0x00)
	case math.IsInf(f, -1):
		return append(dst, 0xf9, 0xfc, 0x00)
	}
	f32 := float32(f)
	if float64(f32) == f {
		if h, ok := f32ToF16Exact(math.Float32bits(f32)); ok {
			return append(dst, 0xf9, byte(h>>8), byte(h))
		}
		bits := math.Float32bits(f32)
		return append(dst, 0xfa, byte(bits>>24), byte(bits>>16), byte(bits>>8), byte(bits))
	}
	bits := math.Float64bits(f)
	return append(dst, 0xfb,
		byte(bits>>56), byte(bits>>48), byte(bits>>40), byte(bits>>32),
		byte(bits>>24), byte(bits>>16), byte(bits>>8), byte(bits))
}

// f32ToF16Exact converts float32 bits to a float16 if the value is EXACTLY
// representable (no rounding), returning the 16-bit encoding and true. It is
// used only to select the shortest float that round-trips, so a lossy
// conversion returns false and the caller keeps the wider width. ±0 preserves
// its sign; Inf/NaN are handled by the caller.
func f32ToF16Exact(b uint32) (uint16, bool) {
	sign := uint16((b >> 16) & 0x8000)
	exp := int32((b >> 23) & 0xff)
	mant := b & 0x7fffff
	if exp == 0 {
		if mant == 0 {
			return sign, true // ±0
		}
		return 0, false // float32 subnormal: not float16-exact
	}
	if exp == 0xff {
		return 0, false // Inf/NaN: handled by the caller
	}
	e := exp - 127
	switch {
	case e >= -14 && e <= 15:
		if mant&0x1fff != 0 {
			return 0, false // low mantissa bits would be lost
		}
		return sign | uint16((e+15)<<10) | uint16(mant>>13), true
	case e >= -24 && e <= -15:
		full := mant | 0x800000 // add the implicit leading 1
		shift := uint32(-(e + 1))
		if full&((1<<shift)-1) != 0 {
			return 0, false // low bits would be lost
		}
		hm := full >> shift
		if hm == 0 || hm > 0x3ff {
			return 0, false
		}
		return sign | uint16(hm), true
	default:
		return 0, false
	}
}

// float16ToFloat64 expands a CBOR half-precision float to float64.
func float16ToFloat64(h uint16) float64 {
	sign := uint32(h&0x8000) << 16
	exp := uint32(h>>10) & 0x1f
	mant := uint32(h & 0x3ff)
	switch exp {
	case 0:
		if mant == 0 {
			return float64(math.Float32frombits(sign)) // ±0
		}
		e := uint32(0)
		for mant&0x400 == 0 {
			mant <<= 1
			e++
		}
		mant &= 0x3ff
		exp32 := uint32(127 - 15 - e + 1)
		return float64(math.Float32frombits(sign | (exp32 << 23) | (mant << 13)))
	case 0x1f:
		if mant == 0 {
			return float64(math.Float32frombits(sign | 0x7f800000)) // ±Inf
		}
		return float64(math.Float32frombits(sign | 0x7f800000 | (mant << 13))) // NaN
	default:
		exp32 := exp - 15 + 127
		return float64(math.Float32frombits(sign | (exp32 << 23) | (mant << 13)))
	}
}

// sortCBORKeys sorts map keys into canonical CBOR order: by the bytewise order
// of their encoded text-key bytes (length head first, then UTF-8 content).
func sortCBORKeys(keys []string) {
	sort.Slice(keys, func(i, j int) bool { return cborLessKey(keys[i], keys[j]) })
}

// cborLessKey is the runtime twin of the generator's key comparator.
func cborLessKey(a, b string) bool {
	if len(a) != len(b) {
		ha := cborStrHeadBytes(len(a))
		hb := cborStrHeadBytes(len(b))
		return bytes.Compare(ha, hb) < 0
	}
	return a < b
}

// cborStrHeadBytes returns the CBOR text-string length head for a string of the
// given byte length.
func cborStrHeadBytes(n int) []byte {
	switch {
	case n < 24:
		return []byte{0x60 | byte(n)}
	case n < 0x100:
		return []byte{0x78, byte(n)}
	case n < 0x10000:
		return []byte{0x79, byte(n >> 8), byte(n)}
	default:
		return []byte{0x7a, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	}
}

// cborDec is a minimal canonical-CBOR reader over a byte slice. It reads only
// the definite-length items the codec produces; indefinite lengths and
// unsupported majors are rejected loudly.
type cborDec struct {
	data []byte
	pos  int
}

// readHead reads one item head, returning the major type, the additional-info
// nibble, and the decoded argument (the immediate for ai < 24, else the
// big-endian follow bytes).
func (d *cborDec) readHead() (byte, byte, uint64, error) {
	if d.pos >= len(d.data) {
		return 0, 0, 0, fmt.Errorf("abi: cbor: unexpected end of input")
	}
	ib := d.data[d.pos]
	d.pos++
	major := ib >> 5
	ai := ib & 0x1f
	switch {
	case ai < 24:
		return major, ai, uint64(ai), nil
	case ai == 24:
		if d.pos+1 > len(d.data) {
			return 0, 0, 0, fmt.Errorf("abi: cbor: truncated 1-byte argument")
		}
		v := uint64(d.data[d.pos])
		d.pos++
		return major, ai, v, nil
	case ai == 25:
		if d.pos+2 > len(d.data) {
			return 0, 0, 0, fmt.Errorf("abi: cbor: truncated 2-byte argument")
		}
		v := uint64(d.data[d.pos])<<8 | uint64(d.data[d.pos+1])
		d.pos += 2
		return major, ai, v, nil
	case ai == 26:
		if d.pos+4 > len(d.data) {
			return 0, 0, 0, fmt.Errorf("abi: cbor: truncated 4-byte argument")
		}
		v := uint64(d.data[d.pos])<<24 | uint64(d.data[d.pos+1])<<16 | uint64(d.data[d.pos+2])<<8 | uint64(d.data[d.pos+3])
		d.pos += 4
		return major, ai, v, nil
	case ai == 27:
		if d.pos+8 > len(d.data) {
			return 0, 0, 0, fmt.Errorf("abi: cbor: truncated 8-byte argument")
		}
		var v uint64
		for k := 0; k < 8; k++ {
			v = v<<8 | uint64(d.data[d.pos+k])
		}
		d.pos += 8
		return major, ai, v, nil
	default:
		return 0, 0, 0, fmt.Errorf("abi: cbor: reserved additional info %d", ai)
	}
}

func (d *cborDec) readMapHeader() (int, error) {
	major, _, arg, err := d.readHead()
	if err != nil {
		return 0, err
	}
	if major != 5 {
		return 0, fmt.Errorf("abi: cbor: expected map, got major %d", major)
	}
	return int(arg), nil
}

func (d *cborDec) readArrayHeader() (int, error) {
	major, _, arg, err := d.readHead()
	if err != nil {
		return 0, err
	}
	if major != 4 {
		return 0, fmt.Errorf("abi: cbor: expected array, got major %d", major)
	}
	return int(arg), nil
}

// readEntryKey reads the start of one entry of an order-preserving map's array
// form — a two-element array whose first element is the text-string key — and
// returns the key, leaving the value as the next item. An entry of any other
// shape is refused.
func (d *cborDec) readEntryKey() (string, error) {
	n, err := d.readArrayHeader()
	if err != nil {
		return "", err
	}
	if n != 2 {
		return "", fmt.Errorf("abi: cbor: an order-preserving map entry holds %d items, want 2", n)
	}
	return d.readTextString()
}

// duplicateKeyError is the refusal of an encoded order-preserving map that
// repeats a key, naming the key.
func duplicateKeyError(k string) error {
	return fmt.Errorf("abi: duplicate key %q", k)
}

func (d *cborDec) readTextString() (string, error) {
	major, _, arg, err := d.readHead()
	if err != nil {
		return "", err
	}
	if major != 3 {
		return "", fmt.Errorf("abi: cbor: expected text string, got major %d", major)
	}
	if d.pos+int(arg) > len(d.data) {
		return "", fmt.Errorf("abi: cbor: truncated text string")
	}
	s := string(d.data[d.pos : d.pos+int(arg)])
	d.pos += int(arg)
	return s, nil
}

func (d *cborDec) readByteString() ([]byte, error) {
	major, _, arg, err := d.readHead()
	if err != nil {
		return nil, err
	}
	if major != 2 {
		return nil, fmt.Errorf("abi: cbor: expected byte string, got major %d", major)
	}
	if d.pos+int(arg) > len(d.data) {
		return nil, fmt.Errorf("abi: cbor: truncated byte string")
	}
	out := make([]byte, arg)
	copy(out, d.data[d.pos:d.pos+int(arg)])
	d.pos += int(arg)
	return out, nil
}

func (d *cborDec) readInt() (int64, error) {
	major, _, arg, err := d.readHead()
	if err != nil {
		return 0, err
	}
	switch major {
	case 0:
		return int64(arg), nil
	case 1:
		return -1 - int64(arg), nil
	default:
		return 0, fmt.Errorf("abi: cbor: expected integer, got major %d", major)
	}
}

func (d *cborDec) readFloat() (float64, error) {
	major, ai, arg, err := d.readHead()
	if err != nil {
		return 0, err
	}
	if major != 7 {
		return 0, fmt.Errorf("abi: cbor: expected float, got major %d", major)
	}
	switch ai {
	case 25:
		return float16ToFloat64(uint16(arg)), nil
	case 26:
		return float64(math.Float32frombits(uint32(arg))), nil
	case 27:
		return math.Float64frombits(arg), nil
	default:
		return 0, fmt.Errorf("abi: cbor: expected float, got additional info %d", ai)
	}
}

func (d *cborDec) readBool() (bool, error) {
	major, ai, _, err := d.readHead()
	if err != nil {
		return false, err
	}
	if major != 7 || (ai != 20 && ai != 21) {
		return false, fmt.Errorf("abi: cbor: expected bool")
	}
	return ai == 21, nil
}

// skip consumes exactly one CBOR item (recursively for arrays and maps),
// discarding it — used for an unknown map key's value.
func (d *cborDec) skip() error {
	major, ai, arg, err := d.readHead()
	if err != nil {
		return err
	}
	switch major {
	case 0, 1, 7:
		return nil // argument already consumed by readHead
	case 2, 3:
		if d.pos+int(arg) > len(d.data) {
			return fmt.Errorf("abi: cbor: truncated string")
		}
		d.pos += int(arg)
		return nil
	case 4:
		for k := 0; k < int(arg); k++ {
			if err := d.skip(); err != nil {
				return err
			}
		}
		return nil
	case 5:
		for k := 0; k < int(arg)*2; k++ {
			if err := d.skip(); err != nil {
				return err
			}
		}
		return nil
	default:
		_ = ai
		return fmt.Errorf("abi: cbor: cannot skip major %d", major)
	}
}

// checkCBORKeySet walks the top-level keys of a CBOR map and reports the first
// one the declared key set does not contain; once every key is declared, it
// reports the first required key, in declared order, the map does not carry. A
// required key counts as carried whatever its value. It reads only the map's own
// keys — each value is skipped whole rather than descended into — so it is the
// shape check for a payload whose identity is carried by which keys it holds.
func checkCBORKeySet(data []byte, declared, required []string) error {
	dec := &cborDec{data: data}
	n, err := dec.readMapHeader()
	if err != nil {
		return err
	}
	carried := make([]bool, len(required))
	for i := 0; i < n; i++ {
		key, err := dec.readTextString()
		if err != nil {
			return err
		}
		found := false
		for _, d := range declared {
			if key == d {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("abi: unexpected field %q", key)
		}
		for j, r := range required {
			if key == r {
				carried[j] = true
			}
		}
		if err := dec.skip(); err != nil {
			return err
		}
	}
	for j, r := range required {
		if !carried[j] {
			return fmt.Errorf("` + missingRequiredFieldFormat + `", r)
		}
	}
	return nil
}
`
