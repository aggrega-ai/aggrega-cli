// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package parsercore

import (
	"bytes"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
)

// This file states two properties of the five starter conversions. A source,
// whatever its bytes, never makes a conversion panic: it yields a tree or a halt
// diagnostic. And a value the format represents, printed by an independent
// printer (the encoder the format's own Go library ships, never this package),
// parses to a tree that is stable under one more print and parse.
//
// Each test runs the rapid default of 100 checks per format; every check is a
// pure in-process call, so a format finishes in well under a second.

// valueShape bounds what a drawn value tree may hold, so one generator serves
// every format and each format narrows it to what the format represents.
type valueShape struct {
	// null admits null leaves.
	null bool
	// homogeneousArrays makes every array hold elements of one kind (all
	// scalars of one type, all tables, or all arrays).
	homogeneousArrays bool
	// textKeysOnly draws strings from propgen.Key alone, never arbitrary text.
	textKeysOnly bool
	// modestFloats keeps float magnitudes within [1e-6, 1e6] or zero, so a
	// float prints without an exponent far from the decimal point.
	modestFloats bool
	// noLeadingBreak never draws arbitrary text opening with a line break.
	noLeadingBreak bool
	// nonEmptyKeys never draws the empty string as a table key.
	nonEmptyKeys bool
	// maxDepth bounds container nesting.
	maxDepth int
}

// drawString draws a string value: a Key, or arbitrary valid UTF-8 text unless
// the shape admits Key strings alone.
func (s valueShape) drawString(t *rapid.T, label string) string {
	if s.textKeysOnly {
		return propgen.Key().Draw(t, label)
	}
	text := rapid.String()
	if s.noLeadingBreak {
		text = text.Filter(func(x string) bool { return !strings.HasPrefix(x, "\n") })
	}
	return rapid.OneOf(propgen.Key(), text).Draw(t, label)
}

// drawFloat draws a finite float64 that is never negative zero.
func (s valueShape) drawFloat(t *rapid.T) float64 {
	var f float64
	if s.modestFloats {
		mag := rapid.Float64Range(1e-6, 1e6).Draw(t, "magnitude")
		f = mag
		if rapid.Bool().Draw(t, "negative") {
			f = -mag
		}
		if rapid.Bool().Draw(t, "zero") {
			f = 0
		}
		return f
	}
	f = rapid.Float64Range(-math.MaxFloat64, math.MaxFloat64).Draw(t, "float")
	if f == 0 {
		f = 0 // drops the sign of a negative zero
	}
	return f
}

// drawScalar draws one leaf of the given kind: 0 bool, 1 int64, 2 float64, 3
// string, 4 null.
func (s valueShape) drawScalar(t *rapid.T, kind int) any {
	switch kind {
	case 0:
		return rapid.Bool().Draw(t, "bool")
	case 1:
		return rapid.Int64().Draw(t, "int")
	case 2:
		return s.drawFloat(t)
	case 3:
		return s.drawString(t, "string")
	default:
		return nil
	}
}

// scalarKinds is how many scalar kinds the shape draws.
func (s valueShape) scalarKinds() int {
	if s.null {
		return 5
	}
	return 4
}

// drawMap draws a table: distinct Key keys, each with a value one level down.
func (s valueShape) drawMap(t *rapid.T, depth int) map[string]any {
	n := rapid.IntRange(0, 4).Draw(t, "members")
	out := make(map[string]any, n)
	for range n {
		keys := propgen.Key()
		if s.nonEmptyKeys {
			keys = keys.Filter(func(k string) bool { return k != "" })
		}
		key := keys.Draw(t, "key")
		out[key] = s.drawValue(t, depth-1)
	}
	return out
}

// drawArray draws an array one level down. Under homogeneousArrays its elements
// share one kind, a scalar kind or a table or an array.
func (s valueShape) drawArray(t *rapid.T, depth int) []any {
	n := rapid.IntRange(0, 4).Draw(t, "elements")
	out := make([]any, 0, n)
	if !s.homogeneousArrays {
		for range n {
			out = append(out, s.drawValue(t, depth-1))
		}
		return out
	}
	kind := rapid.IntRange(0, s.scalarKinds()+1).Draw(t, "element kind")
	for range n {
		switch {
		case kind < s.scalarKinds():
			out = append(out, s.drawScalar(t, kind))
		case kind == s.scalarKinds():
			out = append(out, s.drawMap(t, depth-1))
		default:
			out = append(out, s.drawArray(t, depth-1))
		}
	}
	return out
}

// drawValue draws a value tree of at most depth container levels.
func (s valueShape) drawValue(t *rapid.T, depth int) any {
	choices := s.scalarKinds()
	if depth > 0 {
		choices += 2
	}
	kind := rapid.IntRange(0, choices-1).Draw(t, "kind")
	switch {
	case kind < s.scalarKinds():
		return s.drawScalar(t, kind)
	case kind == s.scalarKinds():
		return s.drawMap(t, depth)
	default:
		return s.drawArray(t, depth)
	}
}

// canonical returns v as the conversions emit a tree: encoding/json with sorted
// keys, no HTML escaping and no trailing newline.
func canonical(t *rapid.T, v any) string {
	raw, err := marshalDeterministic(v)
	if err != nil {
		t.Fatalf("encode %#v: %v", v, err)
	}
	return string(raw)
}

// decodeTree reads a tree back into plain Go values: tables, slices, strings,
// bools, and numbers as int64 where the digits are an integer in range and as
// float64 otherwise, so a test-side printer prints a number as a number.
func decodeTree(t *rapid.T, tree []byte) any {
	dec := json.NewDecoder(bytes.NewReader(tree))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("tree %s is not JSON: %v", tree, err)
	}
	return plainNumbers(t, v)
}

// plainNumbers rewrites every json.Number under v into an int64 or a float64.
func plainNumbers(t *rapid.T, v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return i
		}
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			t.Fatalf("number %q is neither an int64 nor a float64: %v", x, err)
		}
		return f
	case map[string]any:
		for k, e := range x {
			x[k] = plainNumbers(t, e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = plainNumbers(t, e)
		}
		return x
	default:
		return v
	}
}

// printJSON prints v as JSON with the standard library encoder.
func printJSON(t *rapid.T, v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json encode %#v: %v", v, err)
	}
	return raw
}

// printYAML prints v as YAML with the yaml library's encoder.
func printYAML(t *rapid.T, v any) []byte {
	raw, err := yaml.Marshal(v)
	if err != nil {
		t.Fatalf("yaml encode %#v: %v", v, err)
	}
	return raw
}

// printTOML prints a table as TOML with the toml library's encoder.
func printTOML(t *rapid.T, v any) []byte {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(v); err != nil {
		t.Fatalf("toml encode %#v: %v", v, err)
	}
	return buf.Bytes()
}

// toCty converts a plain value into the cty value hclwrite prints as a literal.
func toCty(t *rapid.T, v any) cty.Value {
	switch x := v.(type) {
	case string:
		return cty.StringVal(x)
	case bool:
		return cty.BoolVal(x)
	case int64:
		return cty.NumberIntVal(x)
	case float64:
		return cty.NumberFloatVal(x)
	case []any:
		if len(x) == 0 {
			return cty.EmptyTupleVal
		}
		elems := make([]cty.Value, len(x))
		for i, e := range x {
			elems[i] = toCty(t, e)
		}
		return cty.TupleVal(elems)
	case map[string]any:
		if len(x) == 0 {
			return cty.EmptyObjectVal
		}
		attrs := make(map[string]cty.Value, len(x))
		for k, e := range x {
			attrs[k] = toCty(t, e)
		}
		return cty.ObjectVal(attrs)
	default:
		t.Fatalf("no HCL literal for %#v", v)
		return cty.NilVal
	}
}

// printHCL prints a table as an attributes-only HCL body with hclwrite.
func printHCL(t *rapid.T, v any) []byte {
	file := hclwrite.NewEmptyFile()
	table := v.(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(table)) {
		file.Body().SetAttributeValue(name, toCty(t, table[name]))
	}
	return file.Bytes()
}

// jsoncGap draws what may sit between two tokens of a JSON document: nothing,
// white space, a line comment or a block comment. A comment's text draws from
// characters a comment may hold and a string or a value could be confused by.
func jsoncGap(t *rapid.T) string {
	text := rapid.StringOf(rapid.SampledFrom([]rune{' ', 'a', '1', '"', '\'', '/', '*', ',', ':', '{', '}', '[', ']', 'é'}))
	switch rapid.IntRange(0, 5).Draw(t, "gap") {
	case 0:
		return " "
	case 1:
		return "\n\t"
	case 2:
		return "// " + text.Draw(t, "line comment") + "\n"
	case 3:
		body := strings.ReplaceAll(text.Draw(t, "block comment"), "*/", "* /")
		return "/*" + body + "*/"
	default:
		return ""
	}
}

// printJSONC prints v as JSON with a gap drawn at every position between
// tokens and an optional trailing comma in each non-empty container.
func printJSONC(t *rapid.T, v any) []byte {
	var b strings.Builder
	var emit func(v any)
	emit = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			b.WriteString("{")
			keys := slices.Sorted(maps.Keys(x))
			for i, k := range keys {
				b.WriteString(jsoncGap(t))
				b.Write(printJSON(t, k))
				b.WriteString(jsoncGap(t))
				b.WriteString(":")
				b.WriteString(jsoncGap(t))
				emit(x[k])
				b.WriteString(jsoncGap(t))
				if i < len(keys)-1 || rapid.Bool().Draw(t, "trailing comma") {
					b.WriteString(",")
				}
			}
			b.WriteString(jsoncGap(t))
			b.WriteString("}")
		case []any:
			b.WriteString("[")
			for i, e := range x {
				b.WriteString(jsoncGap(t))
				emit(e)
				b.WriteString(jsoncGap(t))
				if i < len(x)-1 || rapid.Bool().Draw(t, "trailing comma") {
					b.WriteString(",")
				}
			}
			b.WriteString(jsoncGap(t))
			b.WriteString("]")
		default:
			b.Write(printJSON(t, v))
		}
	}
	b.WriteString(jsoncGap(t))
	emit(v)
	b.WriteString(jsoncGap(t))
	return []byte(b.String())
}

// format is one conversion with the value space it represents and the
// independent printer that writes a value of that space.
type format struct {
	name  string
	parse func([]byte) abi.ParseOutput
	// shape bounds the values drawn for the format.
	shape valueShape
	// tableRoot draws a table at the root; otherwise any value.
	tableRoot bool
	// rootNames draws the root's member names as HCL identifiers.
	rootNames bool
	// recoversOnHalt says a halting source may still yield the structure the
	// parser recovered; otherwise a halt yields the null tree.
	recoversOnHalt bool
	// malformed holds sources the format refuses, for the never-panic test to
	// reach their classes at any check count; the test also mutates them.
	malformed []string
	// print writes a value of the format's value space as source text.
	print func(t *rapid.T, v any) []byte
}

// formats lists the five conversions. Where a format represents less than
// JSON's value space, its shape says what the drawn values are:
//
//   - JSON and JSONC: any value; null, numbers as int64 and finite float64.
//   - YAML: any value built of string-keyed maps, sequences and scalars. Text
//     opening with a line break is not drawn: go.yaml.in/yaml/v3 v3.0.5 prints
//     such a string inside a sequence as a block scalar its own reader refuses
//     (`- |4-` followed by a blank line).
//   - TOML: a table at the root, no null, arrays whose elements share one
//     kind (a TOML array of tables is homogeneous), keys any non-empty Key
//     (the encoder quotes a key that is not a bare key). The empty key is not
//     drawn: the toml library's decoder reads a table with an empty key inside
//     an array of arrays, as in `a = [[], [{"" = 1}]]`, as `[{"":1}]`, losing
//     the array around it.
//   - HCL: an attributes-only body whose member names are identifiers and
//     whose values are literal strings, numbers, bools, lists and objects; no
//     null, strings from Key alone (cty normalizes text to NFC, which would
//     rewrite arbitrary text), floats within [1e-6, 1e6] (hclwrite prints a
//     number in positional decimal), object keys any Key.
var formats = []format{
	{name: "json", parse: ParseJSON, shape: valueShape{null: true, maxDepth: 3}, print: printJSON,
		malformed: []string{"01", "1.5.5", "1e", "-", "{\"a\":}", "[1,]", "\"\\x\"", "{} {}"}},
	{name: "jsonc", parse: ParseJSONC, shape: valueShape{null: true, maxDepth: 3}, print: printJSONC,
		malformed: []string{"1.5.5", "/* open", "{\"a\": 1,,}", "// only", "[1,/* x */]"}},
	{name: "yaml", parse: ParseYAML, shape: valueShape{null: true, noLeadingBreak: true, maxDepth: 3}, print: printYAML,
		malformed: []string{"a: [1", "- |4-\n\n  A\n- b", "a: b: c", "\t- a", "&x a\n*y", "{a: 1, a: 2}"}},
	{name: "toml", parse: ParseTOML, shape: valueShape{homogeneousArrays: true, nonEmptyKeys: true, maxDepth: 3}, tableRoot: true, print: printTOML,
		malformed: []string{"a = 1.5.5", "a = ", "[a", "a = [1, \"x\"", "a = 1\na = 2", "a = 0x", "a = 1979-05-27T07:32:00Z\u0000"}},
	{name: "hcl", parse: ParseHCL, shape: valueShape{textKeysOnly: true, modestFloats: true, maxDepth: 3}, tableRoot: true, rootNames: true, recoversOnHalt: true, print: printHCL,
		malformed: []string{"a = 1.5.5\n", "a = 1..5\n", "a = 1.5.5.5\n", "a = 1e5.5\n", "a = [1, 2", "a = {b = }", "a = \"${x\"", "b {"}},
}

// identifier draws an HCL identifier.
func identifier() *rapid.Generator[string] {
	return rapid.StringMatching(`[a-zA-Z_][a-zA-Z0-9_]{0,6}`)
}

// drawValueOf draws a value of the format's value space.
func (f format) drawValueOf(t *rapid.T) any {
	if !f.tableRoot {
		return f.shape.drawValue(t, f.shape.maxDepth)
	}
	if !f.rootNames {
		return f.shape.drawMap(t, f.shape.maxDepth)
	}
	n := rapid.IntRange(0, 4).Draw(t, "attributes")
	out := make(map[string]any, n)
	for range n {
		out[identifier().Draw(t, "attribute")] = f.shape.drawValue(t, f.shape.maxDepth-1)
	}
	return out
}

// TestEveryParserParsePrintParseIsStable draws a value, prints it with the
// format's own encoder, parses it to the tree T1, prints the value T1 decodes
// to and parses that to T2, and requires T1 and T2 byte-equal. For every
// format T1 is also the canonical JSON of the drawn value: each shape above
// holds only values its format carries exactly, so the mapping the test
// asserts is identity on the shape: a table is an object, an array an array, a
// string a string, a bool a bool, an integer its digits, a float its shortest
// decimal, and (JSON, JSONC, YAML) null is null. Comments and trailing commas
// (JSONC) change nothing.
func TestEveryParserParsePrintParseIsStable(t *testing.T) {
	for _, f := range formats {
		t.Run(f.name, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) {
				v := f.drawValueOf(t)
				src := f.print(t, v)

				first := f.parse(src)
				if len(first.Diagnostics) != 0 {
					t.Fatalf("source %q printed from %#v is refused: %+v", src, v, first.Diagnostics)
				}
				if want := canonical(t, v); string(first.Tree) != want {
					t.Fatalf("source %q: tree %s is not the canonical JSON of the drawn value %s", src, first.Tree, want)
				}

				again := f.print(t, decodeTree(t, first.Tree))
				second := f.parse(again)
				if len(second.Diagnostics) != 0 {
					t.Fatalf("reprint %q is refused: %+v", again, second.Diagnostics)
				}
				if !bytes.Equal(first.Tree, second.Tree) {
					t.Fatalf("source %q reprinted as %q\n T1: %s\n T2: %s", src, again, first.Tree, second.Tree)
				}
			})
		})
	}
}

// mutate returns src altered at a drawn position: a byte range deleted,
// duplicated or replaced, bytes inserted, or the source cut short.
func mutate(t *rapid.T, src []byte) []byte {
	if len(src) == 0 {
		return rapid.SliceOfN(rapid.Byte(), 1, 4).Draw(t, "inserted")
	}
	at := rapid.IntRange(0, len(src)-1).Draw(t, "at")
	end := rapid.IntRange(at, min(len(src), at+8)).Draw(t, "end")
	out := slices.Clone(src[:at])
	switch rapid.IntRange(0, 4).Draw(t, "mutation") {
	case 0: // delete
		out = append(out, src[end:]...)
	case 1: // duplicate
		out = append(out, src[at:end]...)
		out = append(out, src[at:]...)
	case 2: // replace
		out = append(out, rapid.SliceOfN(rapid.Byte(), 1, 4).Draw(t, "replacement")...)
		out = append(out, src[end:]...)
	case 3: // insert
		out = append(out, rapid.SliceOfN(rapid.Byte(), 1, 4).Draw(t, "inserted")...)
		out = append(out, src[at:]...)
	default: // cut short
	}
	return out
}

// punctuation draws text of the characters every format's grammar turns on, so
// short sources reach the parsers' error paths as well as random bytes do.
func punctuation() *rapid.Generator[[]byte] {
	return rapid.Map(rapid.StringOf(rapid.SampledFrom([]rune(
		"{}[]()<>:=,.\"'`/*#-+\\$%!&|?@~\n\t 0123456789aeEtruflsn_"))),
		func(s string) []byte { return []byte(s) })
}

// TestEveryParserNeverPanics gives each conversion arbitrary bytes, runs of
// grammar punctuation, and printed valid sources altered at a drawn position.
// It requires a tree that is JSON and, where no diagnostic halts, nothing
// more; where a diagnostic halts, JSON, JSONC, YAML and TOML give the null
// tree, while HCL may give the structure it recovered, which its package
// documentation states (format.recoversOnHalt). Every format's malformed
// sources are drawn directly, so the refusal paths are reached at the default
// check count. A panic is not caught: rapid reports it with the seed.
func TestEveryParserNeverPanics(t *testing.T) {
	for _, f := range formats {
		t.Run(f.name, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) {
				var src []byte
				switch rapid.IntRange(0, 3).Draw(t, "source kind") {
				case 0:
					src = rapid.SliceOf(rapid.Byte()).Draw(t, "bytes")
				case 1:
					src = punctuation().Draw(t, "punctuation")
				case 2:
					src = mutate(t, f.print(t, f.drawValueOf(t)))
				default:
					src = []byte(rapid.SampledFrom(f.malformed).Draw(t, "malformed"))
					if rapid.Bool().Draw(t, "mutated") {
						src = mutate(t, src)
					}
				}

				out := f.parse(src)
				if !json.Valid(out.Tree) {
					t.Fatalf("source %q: tree %q is not JSON", src, out.Tree)
				}
				halted := false
				for _, d := range out.Diagnostics {
					halted = halted || d.Severity == abi.SeverityHalt
				}
				if halted && !f.recoversOnHalt && string(out.Tree) != "null" {
					t.Fatalf("source %q halts with a tree that is not null: %s", src, out.Tree)
				}
				if !halted && len(out.Diagnostics) != 0 && !f.recoversOnHalt {
					t.Fatalf("source %q yields non-halt diagnostics: %+v", src, out.Diagnostics)
				}
			})
		})
	}
}
