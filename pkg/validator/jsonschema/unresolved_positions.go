// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"encoding/json"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/aggrega-ai/aggrega-cli/internal/jsonpointer"
)

// propertiesSegment is the pointer step from a schema node to one of its
// declared properties. It is written once and read by the pointer builder
// and the pointer reader alike, so a pointer this package composes and a
// pointer it takes apart cannot disagree about their shape.
const propertiesSegment = "properties"

// childPointer appends one declared-property step to a schema-document
// pointer.
func childPointer(pointer, property string) string {
	return memberPointer(pointer, propertiesSegment, property)
}

// keywordPointer appends one keyword step to a schema-document pointer, for a
// keyword whose value is a single sub-schema.
func keywordPointer(pointer, keyword string) string {
	return pointer + "/" + keyword
}

// memberPointer appends a keyword step and one member of the keyword's value
// beneath it — an entry's index in a list, or its name in a map — to a
// schema-document pointer.
//
// The member is escaped, because a name may carry either of the two characters
// that mean something inside a pointer segment; see [jsonpointer.Escape].
func memberPointer(pointer, keyword, member string) string {
	return keywordPointer(pointer, keyword) + "/" + jsonpointer.Escape(member)
}

// The walk checks every position on its own: it resolves the position's schema
// as though it were a whole document, with the definitions in scope carried onto
// it, and a reference resolves there only when it names one of those
// definitions. A reference written any other way names something the standalone
// position does not carry — a pointer into a declared property or into the
// inside of a definition, an anchor, the draft-07 definitions keyword, a
// reference read against an identifier a schema below the root declares — so
// such a position cannot be stood up as written.
//
// Handing such a position to the schema library whole would cost the one thing
// the walk exists for. The library stops at the first failure it meets and
// reaches it by iterating maps, so where a value fails in more than one place
// inside the position, which of them a report names changes between calls, and
// the place is named at the position rather than at the value at fault.
//
// So such a document is rewritten before anything is built: every schema a
// reference names is copied into the definitions at the document's root under a
// name of its own, and every reference is pointed at its copy. Each reference
// then names a definition the walk carries onto every position, so every
// position stands up on its own and is walked like any other — each failure
// named at the value at fault, every one of several named, the same ones on every
// call. What a reference named is found exactly as the schema library finds it
// (see referenceIndex), and the copy is of the schema as authored, so the
// rewritten document accepts and refuses exactly what the authored one does.

// carriedNameStem is how a definition a reference was carried to is named, before
// the stem is lengthened to differ from every definition the document declares.
const carriedNameStem = "carried-"

// dialect2020 is the meta-schema address naming JSON Schema 2020-12, the dialect
// the validator judges every position of a document by.
const dialect2020 = "https://json-schema.org/draft/2020-12/schema"

// refuseOtherDialect refuses a document whose root declares a dialect other than
// JSON Schema 2020-12. The walk stands every position up as a schema of its own
// and checks it as 2020-12, and keywords mean different things in other dialects
// — draft-07 ignores everything beside a reference, reads dependencies and an
// items list, and spells an anchor as an identifier — so a document written in
// one would be judged by rules it was not written to. A root declaring no
// dialect is read as 2020-12, as the schema library reads it.
func refuseOtherDialect(document *jsonschema.Schema) error {
	if document.Schema == "" || document.Schema == dialect2020 {
		return nil
	}
	return &AdapterError{
		Path:    "",
		Keyword: "$schema",
		Message: "the schema declares the dialect " + strconv.Quote(document.Schema) + ", and the validator checks a " +
			"document as JSON Schema 2020-12 only; declare " + strconv.Quote(dialect2020) + " or leave $schema out",
		Err: ErrSchemaResolve(),
	}
}

// carriedDocument is a schema document with every reference it holds pointed at
// a definition at its root, ready for the walk to stand each position up.
type carriedDocument struct {
	// schema is the document the index is built from: the caller's own where
	// nothing needed carrying or nothing could be, a rewritten copy otherwise.
	// The caller's document is never altered.
	schema *jsonschema.Schema

	// cited maps the name of each definition a reference was carried to onto the
	// name a diagnostic cites for it: the definition's own name where the copy is
	// of one of the document's root definitions, and empty where it is a copy of
	// any other schema, which has no name an author wrote. Nil when nothing was
	// carried.
	cited map[string]string
}

// carryReferences rewrites document so every position stands up on its own, and
// returns it with what a diagnostic cites for each definition it added.
//
// A document whose references all name one of its root definitions by name, and
// which declares no anchor, no identifier below its root, no draft-07
// definitions block and no dialect other than 2020-12 below its root, needs
// nothing carried and is returned as it is — every schema shipped with the
// compiler is one.
//
// A document that does need carrying is first resolved whole, because carrying
// reads its references the way the library resolved them, and a document the
// library cannot resolve has nothing to read; the error returned is the one the
// root's own resolution would raise.
//
// Three shapes cannot be carried faithfully, and a document carrying one is
// refused, naming where: checked any other way it would be judged against a
// reading that differs from the document's. A dynamic reference resolves against
// the resources the evaluation has entered, outermost first, so in a document
// that embeds a resource under an identifier of its own it may name a different
// schema depending on where the evaluation started, and the walk starts one at
// every position it checks; a schema carrying both a reference and a dynamic
// reference has no single reference the walk can stand in for what both name;
// and a reference naming an identifier or an anchor two different schemas
// declare names whichever of them the library happened to keep.
func carryReferences(document *jsonschema.Schema) (carriedDocument, error) {
	if !needsCarrying(document) {
		return carriedDocument{schema: document}, nil
	}
	if _, err := document.Resolve(nil); err != nil {
		return carriedDocument{}, rootResolveError(err)
	}
	index, refusal := indexReferences(document)
	if refusal != nil {
		return carriedDocument{}, refusal
	}

	c := &carrying{
		document:       document,
		index:          index,
		stem:           carriedStem(document),
		names:          map[*jsonschema.Schema]string{},
		cited:          map[string]string{},
		rootDefinition: map[*jsonschema.Schema]string{},
	}
	// Only the identity of each definition is read, so the order this map is
	// filled in does not reach anything.
	for name, definition := range document.Defs {
		c.rootDefinition[definition] = name
	}

	carried := c.copy(document, "", false)
	// Copying a schema a reference named can reach further references, each
	// appended in the order it was met, so the list grows while it is read.
	for i := 0; i < len(c.pending) && c.refused == ""; i++ {
		target := c.pending[i]
		if carried.Defs == nil {
			carried.Defs = map[string]*jsonschema.Schema{}
		}
		// Every reference was met, and refused if it had to be, as the document
		// itself was copied, so no refusal is first raised from here and the
		// copy needs no location of its own.
		carried.Defs[c.names[target]] = c.copy(target, "", true)
	}
	if c.refused != "" {
		// A reference naming an identifier or an anchor two schemas declare:
		// the library resolved it to one of them by an order of its own.
		return carriedDocument{}, &AdapterError{
			Path:    instancePathFromPointer(c.refusedAt),
			Keyword: c.refusedKeyword,
			Message: "the schema at #" + c.refusedAt + " cannot be checked as the document reads it: " + c.refused,
			Err:     ErrSchemaResolve(),
		}
	}
	return carriedDocument{schema: carried, cited: c.cited}, nil
}

// needsCarrying reports whether document holds anything a standalone position
// does not carry: a reference other than one naming a root definition by name, a
// dynamic reference, an anchor, an identifier below the root, or the draft-07
// definitions block, which the definitions carried onto a position do not
// include. A dialect declared below the root other than 2020-12 counts too: the
// schema library reads a document's dialect off its root alone, while a position
// standing up on its own would read one written there as its own.
func needsCarrying(document *jsonschema.Schema) bool {
	var visit func(s *jsonschema.Schema) bool
	visit = func(s *jsonschema.Schema) bool {
		if s.Ref != "" {
			if _, _, named := localDefsTarget(s.Ref, document.Defs); !named {
				return true
			}
		}
		if s.DynamicRef != "" || s.Anchor != "" || s.DynamicAnchor != "" || s.Definitions != nil ||
			(s != document && s.ID != "") || (s != document && s.Schema != "" && s.Schema != dialect2020) {
			return true
		}
		for _, child := range subSchemas(s) {
			if visit(child.schema) {
				return true
			}
		}
		return false
	}
	return visit(document)
}

// carriedStem returns the stem the carried definitions are named with: one no
// definition the document declares, at any depth, begins with, so a carried name
// can neither collide with an authored one nor be shadowed by one nearer a
// position.
func carriedStem(document *jsonschema.Schema) string {
	declared := map[string]bool{}
	var visit func(s *jsonschema.Schema)
	visit = func(s *jsonschema.Schema) {
		for name := range s.Defs {
			declared[name] = true
		}
		for name := range s.Definitions {
			declared[name] = true
		}
		for _, child := range subSchemas(s) {
			visit(child.schema)
		}
	}
	visit(document)
	stem := carriedNameStem
	for {
		clash := false
		for name := range declared {
			if strings.HasPrefix(name, stem) {
				clash = true
				break
			}
		}
		if !clash {
			return stem
		}
		stem = "_" + stem
	}
}

// carrying holds the state of one rewrite: which schema of the authored
// document each carried definition copies, and the ones still to be copied.
type carrying struct {
	document       *jsonschema.Schema
	index          *referenceIndex
	stem           string
	names          map[*jsonschema.Schema]string
	cited          map[string]string
	rootDefinition map[*jsonschema.Schema]string
	pending        []*jsonschema.Schema

	// refused is why the first reference that could not be carried was not,
	// refusedAt the location of the schema holding it, and refusedKeyword the
	// keyword it is written under; refused is empty while every reference met
	// has been carried.
	refused        string
	refusedAt      string
	refusedKeyword string
}

// copy returns a copy of n, a schema of the authored document, with every
// reference in it pointed at the carried definition copying what the reference
// names.
//
// What only located a schema for a reference is dropped from the copy: the
// identifier of every schema below the root, and every anchor. Once each
// reference names a root definition, an identifier would only move what such a
// reference is read against, and an anchor is named by nothing; a schema copied
// into the definitions also appears where it was written, and the two copies
// would otherwise declare one anchor twice. A dialect declared below the root is
// dropped too: the library judges the whole document by its root's, and a
// position standing up on its own would otherwise be judged by the one written
// there. The draft-07 definitions block is carried under the 2020-12 keyword,
// which is the one the walk carries onto a position. A carried definition drops the definitions it declares, which no
// rewritten reference names any more.
//
// The children are copied in the fixed order subSchemas lists them in, so the
// carried definitions are named in the same order on every run. pointer is n's
// location in the authored document, which names the schema holding a
// reference that cannot be carried.
func (c *carrying) copy(n *jsonschema.Schema, pointer string, carriedDefinition bool) *jsonschema.Schema {
	out := *n
	if n.Ref != "" {
		out.Ref = c.reference(n, n.Ref, pointer, "$ref")
	}
	if n.DynamicRef != "" {
		// A document reaching here embeds no resource, so the dynamic reference
		// resolves to the schema its own text names.
		out.Ref = c.reference(n, n.DynamicRef, pointer, "$dynamicRef")
		out.DynamicRef = ""
	}
	v := reflect.ValueOf(&out).Elem()
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		keyword := schemaKeyword(t.Field(i))
		switch field.Type() {
		case schemaPtrType:
			if child, _ := field.Interface().(*jsonschema.Schema); child != nil {
				field.Set(reflect.ValueOf(c.copy(child, keywordPointer(pointer, keyword), false)))
			}
		case schemaSliceType:
			if children := field.Interface().([]*jsonschema.Schema); children != nil {
				copied := make([]*jsonschema.Schema, len(children))
				for index, child := range children {
					if child != nil {
						copied[index] = c.copy(child, memberPointer(pointer, keyword, strconv.Itoa(index)), false)
					}
				}
				field.Set(reflect.ValueOf(copied))
			}
		case schemaMapType:
			if children := field.Interface().(map[string]*jsonschema.Schema); children != nil {
				copied := make(map[string]*jsonschema.Schema, len(children))
				for _, name := range sortedSchemaNames(children) {
					if children[name] != nil {
						copied[name] = c.copy(children[name], memberPointer(pointer, keyword, name), false)
					}
				}
				field.Set(reflect.ValueOf(copied))
			}
		}
	}
	if carriedDefinition || n != c.document {
		out.ID = ""
		out.Schema = ""
	}
	out.Anchor = ""
	out.DynamicAnchor = ""
	if out.Definitions != nil {
		out.Defs = out.Definitions
		out.Definitions = nil
	}
	if carriedDefinition {
		out.Defs = nil
	}
	return &out
}

// reference returns the reference n carries as ref under keyword, rewritten to
// name the carried definition copying the schema it names, and queues that
// schema to be copied the first time it is named. pointer is n's location.
func (c *carrying) reference(n *jsonschema.Schema, ref, pointer, keyword string) string {
	target, reason := c.index.target(n, ref)
	if target == nil {
		if c.refused == "" {
			c.refused, c.refusedAt, c.refusedKeyword = reason, pointer, keyword
		}
		return ref
	}
	name, named := c.names[target]
	if !named {
		name = c.stem + strconv.Itoa(len(c.names)+1)
		c.names[target] = name
		c.cited[name] = c.rootDefinition[target]
		c.pending = append(c.pending, target)
	}
	return localDefsPrefix + name
}

// referenceIndex records, for one schema document, what every reference in it
// is read against: the resource each schema belongs to, the address of each
// resource, and the anchors each declares.
//
// It is a deliberate second reading of a document's references beside the
// schema library's own, which keeps that reading to itself: carrying has to know
// which schema each reference names, and the library offers no way to ask. It
// follows the library's rules step for step — a resource is the root or a schema
// declaring an identifier, an identifier is read against the enclosing resource,
// a reference is read against its own schema's resource, and its fragment is a
// pointer into the resource it names or an anchor declared there — and the
// rewritten document is held to accepting and refusing exactly what the authored
// one does by a test that validates both (TestCarryingKeepsTheLibraryVerdict).
type referenceIndex struct {
	resources map[string]*jsonschema.Schema
	address   map[*jsonschema.Schema]*url.URL
	resource  map[*jsonschema.Schema]*jsonschema.Schema
	anchors   map[*jsonschema.Schema]map[string]*jsonschema.Schema

	// declaredTwice names the resource addresses and the anchors, keyed by
	// address and name, that two different schemas declare. The library keeps
	// one of each by an order of its own, so a reference naming one is not
	// carried: which schema it names is the library's choice, not the
	// document's. Two declarations of one schema written out twice — as a
	// pillar's own definitions are, once where the pillar declares them and
	// once where they are carried to the document root — name the same thing
	// whichever is kept, and are not recorded.
	declaredTwice map[string]bool
}

// indexReferences reads document's resources and anchors, or returns the
// refusal of a document that cannot be carried (see carryReferences). document
// has been resolved whole by the library, so every identifier in it is well
// formed and no anchor is declared twice.
func indexReferences(document *jsonschema.Schema) (*referenceIndex, *AdapterError) {
	index := &referenceIndex{
		resources: map[string]*jsonschema.Schema{"": document},
		address:   map[*jsonschema.Schema]*url.URL{document: {}},
		resource:  map[*jsonschema.Schema]*jsonschema.Schema{},
		anchors:   map[*jsonschema.Schema]map[string]*jsonschema.Schema{},

		declaredTwice: map[string]bool{},
	}
	var embeddedAt, dynamicAt string
	var refusal *AdapterError
	var visit func(s, resource *jsonschema.Schema, pointer string)
	visit = func(s, resource *jsonschema.Schema, pointer string) {
		// The document resolved whole, so an identifier parses and holds no
		// fragment, which 2020-12 refuses.
		if s.ID != "" {
			if id, err := url.Parse(s.ID); err == nil {
				address := index.address[resource].ResolveReference(id)
				if previous, taken := index.resources[address.String()]; taken && !sameSchema(previous, s) {
					index.declaredTwice[address.String()] = true
				}
				index.resources[address.String()] = s
				index.address[s] = address
				resource = s
				if s != document && embeddedAt == "" {
					embeddedAt = pointer
				}
			}
		}
		index.resource[s] = resource
		index.anchor(resource, s.Anchor, s)
		index.anchor(resource, s.DynamicAnchor, s)
		if s.DynamicRef != "" {
			if dynamicAt == "" {
				dynamicAt = pointer
			}
			if s.Ref != "" && refusal == nil {
				refusal = &AdapterError{
					Path:    instancePathFromPointer(pointer),
					Keyword: "$dynamicRef",
					Message: "the schema at #" + pointer + " carries both a reference and a dynamic reference, " +
						"and the validator checks each position by standing one schema in for the reference " +
						"there; write the dynamic reference in a schema of its own beside the reference, " +
						"under allOf",
					Err: ErrSchemaResolve(),
				}
			}
		}
		for _, child := range subSchemas(s) {
			visit(child.schema, resource, pointer+"/"+child.segment)
		}
	}
	visit(document, document, "")
	if refusal == nil && dynamicAt != "" && embeddedAt != "" {
		refusal = &AdapterError{
			Path:    instancePathFromPointer(dynamicAt),
			Keyword: "$dynamicRef",
			Message: "the dynamic reference at #" + dynamicAt + " may name a different schema depending on " +
				"where its evaluation starts, because the document embeds a resource under an identifier of its " +
				"own at #" + embeddedAt + ", and the validator starts an evaluation at every position it checks",
			Err: ErrSchemaResolve(),
		}
	}
	if refusal != nil {
		return nil, refusal
	}
	return index, nil
}

// anchor records that resource declares name at s.
func (index *referenceIndex) anchor(resource *jsonschema.Schema, name string, s *jsonschema.Schema) {
	if name == "" {
		return
	}
	if index.anchors[resource] == nil {
		index.anchors[resource] = map[string]*jsonschema.Schema{}
	}
	if previous, taken := index.anchors[resource][name]; taken && !sameSchema(previous, s) {
		index.declaredTwice[anchorKey(index.address[resource], name)] = true
	}
	index.anchors[resource][name] = s
}

// sameSchema reports whether two schemas are one schema, or two copies of one
// that encode identically.
func sameSchema(a, b *jsonschema.Schema) bool {
	if a == b {
		return true
	}
	encodedA, errA := json.Marshal(a)
	encodedB, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(encodedA) == string(encodedB)
}

// anchorKey is how an anchor declared in the resource at address is recorded
// among the names declared twice: the address with the anchor as its fragment.
func anchorKey(address *url.URL, name string) string {
	key := *address
	key.Fragment = name
	return key.String()
}

// target returns the schema of the authored document the reference ref, held by
// s, names, or nil with the reason it names none.
func (index *referenceIndex) target(s *jsonschema.Schema, ref string) (*jsonschema.Schema, string) {
	parsed, err := url.Parse(ref)
	if err != nil {
		return nil, "the reference " + strconv.Quote(ref) + " does not read as an address"
	}
	full := index.address[index.resource[s]].ResolveReference(parsed)
	fragment := full.Fragment
	resourceAddress := *full
	resourceAddress.Fragment = ""
	resource := index.resources[resourceAddress.String()]
	if resource == nil {
		return nil, "the reference " + strconv.Quote(ref) + " names a schema outside the document"
	}
	if index.declaredTwice[resourceAddress.String()] {
		return nil, "the reference " + strconv.Quote(ref) + " names the identifier " +
			strconv.Quote(resourceAddress.String()) + ", which more than one schema in the document declares"
	}
	var target *jsonschema.Schema
	if fragment != "" && !strings.HasPrefix(fragment, "/") {
		if index.declaredTwice[anchorKey(index.address[resource], fragment)] {
			return nil, "the reference " + strconv.Quote(ref) + " names the anchor " + strconv.Quote(fragment) +
				", which more than one schema in its resource declares"
		}
		target = index.anchors[resource][fragment]
	} else {
		target = schemaAtPointer(resource, fragment)
	}
	if target == nil {
		return nil, "the reference " + strconv.Quote(ref) + " names nothing in the document"
	}
	return target, ""
}

// rootResolveError is the refusal of a schema whose root the library cannot
// resolve, which is a schema nothing can be validated against.
func rootResolveError(err error) *AdapterError {
	return &AdapterError{
		Path:    "",
		Message: "schema.Resolve: " + err.Error(),
		Err:     ErrSchemaResolve(),
	}
}

// refuseStandingUp records, as the reason construction fails, the first
// position whose schema does not resolve on its own.
//
// A position that cannot be stood up is not checked by the walk at all, and
// neither is anything beneath it, so accepting the schema would leave every
// value there accepted whatever it holds. Every reference has been carried to a
// root definition by the time positions are built, so what reaches here is a
// schema the library refuses for a reason of its own, which is quoted. The
// first refusal stands: the construction sweep visits positions in a fixed
// order, so the same schema is refused for the same position on every run.
func (a *googleAdapter) refuseStandingUp(pointer string, err error) {
	if a.refusal != nil {
		return
	}
	a.refusal = &AdapterError{
		Path:    instancePathFromPointer(pointer),
		Message: "the schema at #" + pointer + " cannot be checked on its own: " + err.Error(),
		Err:     ErrSchemaResolve(),
	}
}

// citation returns the definition name a diagnostic cites for a position built
// from the definition named name, where otherwise is what the position would
// cite had the definition not been substituted for a reference there.
//
// A definition a reference was carried to cites the root definition it copies,
// or, where it copies any other schema, what the position would cite had the
// author written that schema in the reference's place: a carried name is one no
// author wrote.
func (a *googleAdapter) citation(name, otherwise string) string {
	cited, carried := a.carried[name]
	switch {
	case !carried:
		return name
	case cited != "":
		return cited
	default:
		return otherwise
	}
}

// schemaLocations returns the locations a schema library's failure names,
// outermost first, as the pointers they are written as.
//
// The chain is the library's account of how it reached the failing
// constraint. Reading the whole chain rather than its last segment is what
// makes it usable here: a reference moves the chain to the referenced
// location, so the last segment names where the constraint is *declared*
// while the segment before the move names where the value being checked
// actually sits. Only the whole chain carries both.
//
// A segment is recognised on the same terms the message shaper recognises
// one — an opening word followed by a location carrying no space — so the
// two read the same chain, and text that merely contains the opening word
// stops the walk in both.
func schemaLocations(err error) []string {
	if err == nil {
		return nil
	}
	message := err.Error()
	var locations []string
	for strings.HasPrefix(message, validatingPrefix) {
		rest := message[len(validatingPrefix):]
		separator := strings.Index(rest, ": ")
		if separator < 0 {
			break
		}
		location := rest[:separator]
		if strings.ContainsRune(location, ' ') {
			break
		}
		locations = append(locations, location)
		message = rest[separator+2:]
	}
	return locations
}

// instancePathFromPointer maps a location in the schema document to the
// position in the instance whose value the constraint there applies to.
//
// Only a declared-property step moves the instance position. Every other
// step — a combinator branch, an element position, a definition, a
// conditional arm — narrows which schema applies without changing which
// value is being checked, so those steps are passed over.
func instancePathFromPointer(pointer string) string {
	segments := strings.Split(pointer, "/")
	out := make([]string, 0, len(segments)/2)
	for i := 0; i < len(segments); i++ {
		if segments[i] == propertiesSegment && i+1 < len(segments) {
			out = append(out, segments[i+1])
			i++
		}
	}
	return strings.Join(out, ".")
}
