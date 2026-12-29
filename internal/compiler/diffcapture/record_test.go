// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package diffcapture_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/diffcapture"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestCaptureRecordRoundTripsEveryEncodedKey draws records over every section,
// with keys from the shared key alphabet — the empty key, "/", "~", "." and
// letters beyond ASCII among them — and each container drawn absent, empty or
// filled. Every record encodes, decodes and encodes again to the same bytes, so
// the encoding keeps every key, every order and every absence apart. It runs
// rapid's default of 100 checks.
func TestCaptureRecordRoundTripsEveryEncodedKey(t *testing.T) {
	// The keys a draw may miss, pinned: each stress key in one bag, and one
	// local key delivered under two mechanisms.
	stress := diffcapture.Bag{{Key: ""}, {Key: "/", Value: "/"}, {Key: "~", Value: "~1"}, {Key: ".", Value: ".."}, {Key: "日", Value: "é"}}
	pinned := diffcapture.PipeSnapshot{
		Env:        diffcapture.Bag{{Key: "K", Value: "from-env"}},
		File:       stress,
		Arg:        diffcapture.Bag{},
		Additional: diffcapture.Pairs[string, diffcapture.Bag]{{Key: "custom", Value: diffcapture.Bag{{Key: "K", Value: "from-custom"}}}},
		All:        diffcapture.Bag{{Key: "K", Value: "from-custom"}},
	}
	assertRoundTrip(t, diffcapture.Record{
		Format: diffcapture.Format, ID: "pinned",
		Provides: &diffcapture.Pairs[string, diffcapture.Bag]{{Key: "", Value: stress}},
		Pipes:    &diffcapture.Pairs[string, diffcapture.NodePipes]{{Key: "~", Value: diffcapture.NodePipes{Edges: &pinned}}},
	})

	// The composition's shapes a draw may miss, pinned: a tree holding a nested
	// mapping, an empty one, a null, and a list holding a mapping and a null;
	// every reading of a toggle; a composition whose flattening returned and one
	// whose flattening halted; and identities under the stress keys.
	written, invalid := diffcapture.Active{Written: true, Value: true}, "${parameters.on}"
	pinnedDocument := diffcapture.AggregateDocument{
		Prefix: ".", Type: "~", ImportedBy: "/", SourceFile: "日",
		Exports: diffcapture.Pairs[string, string]{{Key: "", Value: "."}},
		Subsystems: diffcapture.Pairs[string, diffcapture.Subsystem]{{Key: "default", Value: diffcapture.Subsystem{
			Synthesized: true,
			Features:    diffcapture.Pairs[string, diffcapture.Attachment]{},
			Components: diffcapture.Pairs[string, diffcapture.Component]{
				{Key: "", Value: diffcapture.Component{
					Type: "c", Active: diffcapture.Active{},
					Uses: diffcapture.UsesBlock{},
					Features: diffcapture.Pairs[string, diffcapture.Attachment]{{Key: "~", Value: diffcapture.Attachment{
						Type: "f", Values: pinnedTree(), Inject: pinnedInject(), Uses: diffcapture.UsesBlock{},
					}}},
					ConnectionAttachments: diffcapture.List[diffcapture.ConnectionAttachment]{
						{Socket: "/", Alias: ".", Slot: "", Type: "f", Values: diffcapture.Tree{}},
					},
				}},
				{Key: ".", Value: diffcapture.Component{Type: "c", Active: diffcapture.Active{Written: true, Invalid: &invalid}}},
				{Key: "/", Value: diffcapture.Component{Type: "c", Active: diffcapture.Active{Written: true}}},
			},
			Subsystems: diffcapture.Pairs[string, diffcapture.Subsystem]{},
		}}},
		Imports: diffcapture.Pairs[string, diffcapture.ModuleImport]{{Key: "m", Value: diffcapture.ModuleImport{Type: "t", Active: written}}},
	}
	assertRoundTrip(t, diffcapture.Record{
		Format: diffcapture.Format, ID: "flattened",
		Composition: &diffcapture.Composition{
			Documents: diffcapture.List[diffcapture.AggregateDocument]{pinnedDocument},
			Flattened: &diffcapture.FlattenResult{
				Nodes: diffcapture.List[diffcapture.FlattenedNode]{{ID: "", Scope: diffcapture.List[diffcapture.FeatureUses]{}}},
			},
		},
		Nodes: &diffcapture.Nodes{Identities: &diffcapture.Pairs[string, diffcapture.Identity]{{Key: "~", Value: diffcapture.Identity{SynthesizedSubsystem: true}}}},
	})
	assertRoundTrip(t, diffcapture.Record{
		Format: diffcapture.Format, ID: "halted",
		Composition: &diffcapture.Composition{Documents: diffcapture.List[diffcapture.AggregateDocument]{pinnedDocument}},
		Nodes:       &diffcapture.Nodes{Identities: &diffcapture.Pairs[string, diffcapture.Identity]{}},
	})

	// The cascade's shapes a draw may miss, pinned: a boundary attachment's
	// connections and a Release entry's own, one drawing an edge and one not, and a
	// socket holding none; a side-table key holding the empty name, a written and
	// an expanded contribution, a scope whose two axes differ, a leaf's provenance
	// with and without the expansion it replaced, a boundary tree two levels
	// deep, and a node whose cascade holds nothing.
	expanded := diffcapture.Provenance{Origin: "annotation", Side: "release", AnnotationKey: "a/k", AnnotationSource: "release.yaml:k"}
	assertRoundTrip(t, diffcapture.Record{
		Format: diffcapture.Format, ID: "cascade",
		BeforeExpansion: &diffcapture.Pairs[diffcapture.Couple, diffcapture.List[string]]{
			{Key: diffcapture.Couple{"b", "c"}, Value: diffcapture.List[string]{"~", ""}},
			{Key: diffcapture.Couple{"subsystems.s.components.c", ""}, Value: diffcapture.List[string]{}},
		},
		Placement: &diffcapture.Pairs[string, string]{{Key: "c", Value: "b/inner"}, {Key: "", Value: ""}},
		Release: &diffcapture.ReleaseTree{Boundaries: diffcapture.Pairs[string, diffcapture.Boundary]{{Key: "b", Value: diffcapture.Boundary{
			Features: diffcapture.Pairs[string, diffcapture.BoundaryAttachment]{{Key: ".", Value: diffcapture.BoundaryAttachment{
				Type: "f", Infra: pinnedTree(),
				Uses: diffcapture.UsesBlock{{Key: "databases", Value: diffcapture.Socket{Compact: &diffcapture.List[string]{"db", ""}}}},
			}}},
			Components: diffcapture.Pairs[string, diffcapture.BoundaryComponent]{{Key: "m.c", Value: diffcapture.BoundaryComponent{
				Features: diffcapture.Pairs[string, diffcapture.ReleaseAttachment]{{Key: "", Value: diffcapture.ReleaseAttachment{Infra: diffcapture.Tree{}, Uses: diffcapture.UsesBlock{}}}},
				ConnectionAttachments: diffcapture.List[diffcapture.ReleaseConnectionAttachment]{
					{Socket: "/", Alias: "~", Slot: "", Infra: diffcapture.Tree{}},
				},
				Uses: diffcapture.Pairs[string, diffcapture.Pairs[string, diffcapture.ReleaseEntry]]{
					{Key: "databases", Value: diffcapture.Pairs[string, diffcapture.ReleaseEntry]{
						{Key: "main", Value: diffcapture.ReleaseEntry{Target: "db", Creates: true}},
						{Key: "", Value: diffcapture.ReleaseEntry{}},
					}},
					{Key: "~", Value: diffcapture.Pairs[string, diffcapture.ReleaseEntry]{}},
				},
			}}},
			Boundaries: diffcapture.Pairs[string, diffcapture.Boundary]{{Key: "inner", Value: diffcapture.Boundary{Synthesized: true}}},
		}}}},
		SideTable: &diffcapture.Pairs[diffcapture.ProvenanceKey, diffcapture.ProvenanceRecord]{
			{Key: diffcapture.ProvenanceKey{"b", "c", "a/k"}, Value: diffcapture.ProvenanceRecord{AnnotationKey: "a/k", Site: diffcapture.Site{ComponentKeys: diffcapture.List[string]{"aggregates", "m"}}}},
			{Key: diffcapture.ProvenanceKey{"subsystems.s.components.c", "", ""}, Value: diffcapture.ProvenanceRecord{}},
		},
		Defaults: &diffcapture.Pairs[string, diffcapture.FeatureDefaults]{{Key: "", Value: diffcapture.FeatureDefaults{Values: pinnedTree(), Infra: diffcapture.Tree{}}}},
		Cascade: &diffcapture.Pairs[string, diffcapture.CascadeNode]{
			{Key: "c", Value: diffcapture.CascadeNode{
				BoundaryPath: "b/inner",
				Contributions: diffcapture.List[diffcapture.Contribution]{
					{Surface: "aggregate-component", Name: "a/k", Type: "f", Values: pinnedTree(), Infra: diffcapture.Tree{},
						Inject: diffcapture.Mapping{{Key: "env", Value: diffcapture.Bag{{Key: "K", Value: "p"}}}}, Scope: diffcapture.Scope{Authority: 1, Reach: 1}},
					{Surface: "release-component", Name: "a/k", Values: diffcapture.Tree{}, Infra: pinnedTree(), Inject: diffcapture.Mapping{},
						Source: diffcapture.ContributionSource{Expansion: &diffcapture.Expansion{Side: "release", Key: "a/k", Source: "release.yaml:k"}},
						Scope:  diffcapture.Scope{Authority: 0, Reach: 1}},
				},
				Attachments: diffcapture.Pairs[string, diffcapture.Entry]{{Key: "a/k", Value: diffcapture.Entry{
					Type: "f", Values: pinnedTree(), Infra: diffcapture.Tree{}, Inject: diffcapture.Mapping{},
					ValuesProvenance: diffcapture.Pairs[string, diffcapture.Provenance]{
						{Key: "n.x", Value: diffcapture.Provenance{Origin: "explicit", Overridden: &expanded}},
						{Key: "", Value: expanded},
					},
					InfraProvenance: diffcapture.Pairs[string, diffcapture.Provenance]{},
					Origin:          "mixed",
				}}},
				Order: diffcapture.List[string]{"a/k"},
			}},
			{Key: "", Value: diffcapture.CascadeNode{}},
		},
	})

	rapid.Check(t, func(t *rapid.T) {
		assertRoundTrip(t, drawRecord(t))
	})
}

// assertRoundTrip encodes r, decodes it and encodes it again, and fails unless
// both encodings are the same bytes.
func assertRoundTrip(t interface {
	Helper()
	Fatalf(string, ...any)
}, r diffcapture.Record) {
	t.Helper()
	first, err := r.Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := diffcapture.DecodeRecord(first)
	if err != nil {
		t.Fatalf("decode of %s: %v", first, err)
	}
	second, err := decoded.Encode()
	if err != nil {
		t.Fatalf("re-encode: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("the record changed through a decode:\nfirst:  %s\nsecond: %s", first, second)
	}
}

// TestDecodeRecordRefusesAKeyWrittenTwice plants one provides key twice in one
// node's bag, and the decode refuses it naming that key.
func TestDecodeRecordRefusesAKeyWrittenTwice(t *testing.T) {
	_, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r","provides":[["n",[["k","1"],["k","2"]]]]}`))
	var dup *diffcapture.DuplicateKeyError
	if !errors.As(err, &dup) {
		t.Fatalf("a bag naming one key twice decoded with %v; want a duplicate-key refusal", err)
	}
	if dup.Key != "k" {
		t.Errorf("the refusal names %#v; want the key written twice, %q", dup.Key, "k")
	}
}

// TestDecodeRecordRefusesAMemberWrittenTwice plants one object member twice,
// which a plain struct decoding would settle by keeping the last.
func TestDecodeRecordRefusesAMemberWrittenTwice(t *testing.T) {
	_, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"a","id":"b"}`))
	var dup *diffcapture.DuplicateKeyError
	if !errors.As(err, &dup) {
		t.Fatalf("an object naming one member twice decoded with %v; want a duplicate-key refusal", err)
	}
	if dup.Key != "id" {
		t.Errorf("the refusal names %#v; want the member written twice, %q", dup.Key, "id")
	}
}

// TestDecodeRecordRefusesAnotherFormat plants format 2.
func TestDecodeRecordRefusesAnotherFormat(t *testing.T) {
	_, err := diffcapture.DecodeRecord([]byte(`{"format":2,"id":"r"}`))
	var format *diffcapture.FormatError
	if !errors.As(err, &format) {
		t.Fatalf("a record in format 2 decoded with %v; want a format refusal", err)
	}
	if format.Format != 2 {
		t.Errorf("the refusal names format %d; want 2", format.Format)
	}
}

// TestDecodeRecordKeepsAnAbsentSectionApartFromAnEmptyOne decodes one record
// carrying an empty provides section and one carrying none.
func TestDecodeRecordKeepsAnAbsentSectionApartFromAnEmptyOne(t *testing.T) {
	empty, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r","provides":[],"pipes":[["n",{}]]}`))
	if err != nil {
		t.Fatal(err)
	}
	absent, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r"}`))
	if err != nil {
		t.Fatal(err)
	}
	if empty.Provides == nil || len(*empty.Provides) != 0 {
		t.Errorf("an empty provides section decoded as %v; want present and empty", empty.Provides)
	}
	if absent.Provides != nil {
		t.Errorf("an absent provides section decoded as %v; want absent", *absent.Provides)
	}
	pipes, ok := empty.Pipes.Get("n")
	if !ok || pipes.Self != nil || pipes.Edges != nil || pipes.Attachments != nil {
		t.Errorf("a node whose pipe reached no stage decoded as %+v; want every stage absent", pipes)
	}
}

// TestExportedComponentsOfKeepsAnAbsentListApartFromAnEmptyOne copies a
// Component's exported components, one writing no provides, one writing an empty
// list and one listing keys, and reads them back through a record: the three stay
// apart, in the order the Component declares them.
func TestExportedComponentsOfKeepsAnAbsentListApartFromAnEmptyOne(t *testing.T) {
	var declared types.OrderedMap[types.ExportedComponent]
	declared.Set("whole", types.ExportedComponent{Description: "every key"})
	declared.Set("none", types.ExportedComponent{Provides: types.ProvidesList{}})
	declared.Set("api", types.ExportedComponent{Provides: types.ProvidesList{"url", "port"}})

	encoded, err := diffcapture.Record{
		Format: diffcapture.Format, ID: "r",
		Connections: &diffcapture.Connections{ExportedComponents: diffcapture.Pairs[string, diffcapture.Pairs[string, diffcapture.ExportedComponent]]{
			{Key: "suite", Value: diffcapture.ExportedComponentsOf(declared)},
		}},
	}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	want := `"exportedComponents":[["suite",[["whole",{}],["none",{"provides":[]}],["api",{"provides":["url","port"]}]]]]`
	if !bytes.Contains(encoded, []byte(want)) {
		t.Errorf("the record holds %s; want it to hold %s", encoded, want)
	}
	record, err := diffcapture.DecodeRecord(encoded)
	if err != nil {
		t.Fatal(err)
	}
	suite, _ := record.Connections.ExportedComponents.Get("suite")
	if whole, _ := suite.Get("whole"); whole.Provides != nil {
		t.Errorf("a list left out decoded as %v; want it absent", *whole.Provides)
	}
	if none, _ := suite.Get("none"); none.Provides == nil || len(*none.Provides) != 0 {
		t.Errorf("a list written empty decoded as %v; want it present and empty", none.Provides)
	}
}

// TestRecordOmitsWhatNoExportedComponentNeeds encodes a record of a composition
// whose Components export nothing: no member speaks of exported components, so
// its bytes are those of a build that knows none.
func TestRecordOmitsWhatNoExportedComponentNeeds(t *testing.T) {
	encoded, err := diffcapture.Record{
		Format: diffcapture.Format, ID: "r",
		Connections:   &diffcapture.Connections{},
		TopologyEdges: &diffcapture.List[diffcapture.Edge]{{Source: "app", Target: "db"}},
		Uses: &diffcapture.Pairs[string, diffcapture.Pairs[string, diffcapture.UsesEntry]]{
			{Key: "app", Value: diffcapture.Pairs[string, diffcapture.UsesEntry]{{Key: "db", Value: diffcapture.UsesEntry{Target: "db"}}}},
		},
	}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte("xportedComponent")) {
		t.Errorf("the record of a composition without exported components names them: %s", encoded)
	}
}

// pinnedTree is a value tree holding each shape a document's values take: a
// nested mapping held by pointer and one held by value, an empty mapping, a
// null, a list holding a mapping and a null, a map of another type, and
// scalars.
func pinnedTree() diffcapture.Tree {
	inner := types.NewOrderedMap[any]()
	inner.Set("x", 1)
	byValue := types.OrderedMap[any]{}
	byValue.Set("日", "é")
	listed := types.NewOrderedMap[any]()
	listed.Set("b", true)
	listed.Set("a", json.Number("1.50"))
	values := types.OrderedMap[any]{}
	values.Set("n", inner)
	values.Set("v", byValue)
	values.Set("", types.NewOrderedMap[any]())
	values.Set("z", nil)
	values.Set("l", []any{listed, nil, "s"})
	values.Set("p", map[string]any{"b": 1, "a": 2})
	return diffcapture.TreeOf(values)
}

// TestTreeOfKeepsTheNestingTheDocumentHolds writes a document's values as a
// tree: a mapping stays nested, in the document's order, and an empty one is
// []; every other value, a list holding a mapping and a null among them, is a
// leaf holding the value as JSON writes it.
func TestTreeOfKeepsTheNestingTheDocumentHolds(t *testing.T) {
	got, err := json.Marshal(pinnedTree())
	if err != nil {
		t.Fatal(err)
	}
	want := `[["n",[["x",{"leaf":1}]]],["v",[["日",{"leaf":"é"}]]],["",[]],["z",{"leaf":null}],` +
		`["l",{"leaf":[{"b":true,"a":1.50},null,"s"]}],["p",{"leaf":{"a":2,"b":1}}]]`
	if string(got) != want {
		t.Errorf("the tree is written as\n%s\nwant\n%s", got, want)
	}
}

// pinnedInject is an inject block holding each shape a written block takes: an
// entry naming both a value and a provides key, a delivery key written twice, a
// value written as other than text, an entry with no delivery key and one that
// is no mapping, a mechanism with no entry, a payload that is no list, and a
// custom mechanism.
func pinnedInject() diffcapture.InjectBlock {
	custom := types.NewOrderedMap[any]()
	custom.Set("in", "C")
	custom.Set("value", "c")
	block := &types.InjectBlock{
		Env: []any{
			map[string]any{"in": "K", "value": "v", "from": "p"},
			map[string]any{"in": "K", "from": "q"},
			map[string]any{"in": "N", "value": 3},
			map[string]any{"value": "unread"},
			"unread",
		},
		File: []any{},
		Arg:  "unread",
	}
	block.Additional.Set("custom", []any{custom})
	return diffcapture.InjectBlockOf(block, resolver.InjectMechanismPayloads)
}

// TestInjectBlockOfKeepsTheBlockAsWritten writes an inject block as written:
// each mechanism in the order the build reads them, each entry the build can
// read in the order written with what it names as text, a delivery key written
// twice as two entries, and a mechanism with no entry, or whose payload is no
// list, as an empty one.
func TestInjectBlockOfKeepsTheBlockAsWritten(t *testing.T) {
	got, err := json.Marshal(pinnedInject())
	if err != nil {
		t.Fatal(err)
	}
	want := `[["env",[{"in":"K","value":"v","from":"p"},{"in":"K","from":"q"},{"in":"N"}]],` +
		`["file",[]],["arg",[]],["custom",[{"in":"C","value":"c"}]]]`
	if string(got) != want {
		t.Errorf("the inject block is written as\n%s\nwant\n%s", got, want)
	}
	if got, err := json.Marshal(diffcapture.InjectBlockOf(nil, resolver.InjectMechanismPayloads)); err != nil || string(got) != `[]` {
		t.Errorf("no inject block is written as %s (%v); want []", got, err)
	}
}

// TestActiveOfWritesEachReadingOfAToggle reads a toggle never written, one
// written as each boolean, and one a parameter left unrendered, through the
// reading flattening applies, and each is written in its own form.
func TestActiveOfWritesEachReadingOfAToggle(t *testing.T) {
	flag := func(literal string) *types.ActiveFlag {
		f := types.ActiveFlag(literal)
		return &f
	}
	for _, c := range []struct {
		name string
		flag *types.ActiveFlag
		want string
	}{
		{"never written", nil, `"absent"`},
		{"written true", flag(" true "), `true`},
		{"written false", flag("false"), `false`},
		{"written empty", flag(""), `{"invalid":""}`},
		{"left unrendered", flag("{{ .parameters.on }}"), `{"invalid":"{{ .parameters.on }}"}`},
	} {
		got, err := json.Marshal(diffcapture.ActiveOf(c.flag, topology.ActiveLiteral))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != c.want {
			t.Errorf("a toggle %s is written as %s; want %s", c.name, got, c.want)
		}
	}
}

// TestDecodeRecordRefusesAKeyWrittenTwiceInTheComposition plants one key twice
// in a document's subsystems, and in an attachment's values, and each decode
// refuses the record naming that key.
func TestDecodeRecordRefusesAKeyWrittenTwiceInTheComposition(t *testing.T) {
	subsystem := `{"synthesized":false,"features":[],"components":[],"subsystems":[]}`
	document := func(subsystems string) string {
		return `{"format":1,"id":"r","composition":{"documents":[{"prefix":"","type":"","importedBy":"","sourceFile":"",` +
			`"exports":[],"subsystems":` + subsystems + `,"imports":[]}]}}`
	}
	attachment := func(values string) string {
		return `[["s",{"synthesized":false,"features":[["f",{"type":"t","values":` + values +
			`,"inject":[],"uses":[]}]],"components":[],"subsystems":[]}]]`
	}
	for _, c := range []struct {
		name, record, key string
	}{
		{"subsystem", document(`[["s",` + subsystem + `],["s",` + subsystem + `]]`), "s"},
		{"tree", document(attachment(`[["k",{"leaf":1}],["k",[]]]`)), "k"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := diffcapture.DecodeRecord([]byte(c.record))
			var dup *diffcapture.DuplicateKeyError
			if !errors.As(err, &dup) {
				t.Fatalf("a %s key written twice decoded with %v; want a duplicate-key refusal", c.name, err)
			}
			if dup.Key != c.key {
				t.Errorf("the refusal names %#v; want the key written twice, %q", dup.Key, c.key)
			}
		})
	}
}

// TestDecodeRecordKeepsTheCompositionsAbsencesApart decodes a composition whose
// flattening halted beside one whose flattening returned nothing, and graph
// identities recorded empty beside identities not recorded.
func TestDecodeRecordKeepsTheCompositionsAbsencesApart(t *testing.T) {
	halted, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r","composition":{"documents":[]},"nodes":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	empty, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r","composition":{"documents":[],` +
		`"flattened":{"nodes":[],"pruned":[],"declaring":[],"exports":[],"modules":[]}},"nodes":{"identities":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if halted.Composition == nil || halted.Composition.Flattened != nil {
		t.Errorf("a halted flattening decoded as %+v; want documents and no flattened composition", halted.Composition)
	}
	if empty.Composition == nil || empty.Composition.Flattened == nil || len(empty.Composition.Flattened.Nodes) != 0 {
		t.Errorf("a flattening that returned no node decoded as %+v; want present and empty", empty.Composition)
	}
	if halted.Nodes == nil || halted.Nodes.Identities != nil {
		t.Errorf("identities not recorded decoded as %+v; want absent", halted.Nodes)
	}
	if empty.Nodes == nil || empty.Nodes.Identities == nil || len(*empty.Nodes.Identities) != 0 {
		t.Errorf("identities recorded empty decoded as %+v; want present and empty", empty.Nodes)
	}
}

// TestDecodeRecordRefusesAKeyWrittenTwiceInTheCascade plants one key twice in
// each of the cascade's ordered maps, and each decode refuses the record naming
// that key.
func TestDecodeRecordRefusesAKeyWrittenTwiceInTheCascade(t *testing.T) {
	node := func(attachments string) string {
		return `{"format":1,"id":"r","cascade":[["n",{"boundaryPath":"","contributions":[],"attachments":` + attachments + `,"order":[]}]]}`
	}
	entry := `{"type":"","values":[],"infra":[],"inject":[],"valuesProvenance":[],"infraProvenance":[],"origin":"","annotationKey":"","annotationSource":""}`
	record := `{"annotationKey":"k","annotationSource":"","site":{"document":"","scopePath":"","component":"","componentKeys":[],` +
		`"socket":"","alias":"","name":"","annotation":"","sourceFile":""}}`
	for _, c := range []struct {
		name, record string
		key          any
	}{
		{"coordinate", `{"format":1,"id":"r","beforeExpansion":[[["b","c"],[]],[["b","c"],["a"]]]}`, diffcapture.Couple{"b", "c"}},
		{"side-table key", `{"format":1,"id":"r","sideTable":[[["b","","k"],` + record + `],[["b","","k"],` + record + `]]}`, diffcapture.ProvenanceKey{"b", "", "k"}},
		{"defaults type", `{"format":1,"id":"r","defaults":[["f",{"values":[],"infra":[]}],["f",{"values":[],"infra":[]}]]}`, "f"},
		{"attachment", node(`[["a",` + entry + `],["a",` + entry + `]]`), "a"},
		{"boundary", `{"format":1,"id":"r","release":{"boundaries":[["b",{"synthesized":false,"features":[],"components":[],"boundaries":[]}],` +
			`["b",{"synthesized":false,"features":[],"components":[],"boundaries":[]}]]}}`, "b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := diffcapture.DecodeRecord([]byte(c.record))
			var dup *diffcapture.DuplicateKeyError
			if !errors.As(err, &dup) {
				t.Fatalf("a %s written twice decoded with %v; want a duplicate-key refusal", c.name, err)
			}
			if dup.Key != c.key {
				t.Errorf("the refusal names %#v; want the %s written twice, %#v", dup.Key, c.name, c.key)
			}
		})
	}
}

// TestDecodeRecordKeepsTheCascadesAbsencesApart decodes a record whose graph
// build started and built no node's cascade beside one that never reached it,
// and a leaf's provenance replacing no expansion beside one that replaced one.
func TestDecodeRecordKeepsTheCascadesAbsencesApart(t *testing.T) {
	started, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r","placement":[],"release":{"boundaries":[]},"sideTable":[],"defaults":[],"cascade":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	absent, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r","beforeExpansion":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if started.Cascade == nil || len(*started.Cascade) != 0 || started.Defaults == nil || started.Placement == nil || started.SideTable == nil || started.Release == nil {
		t.Errorf("a graph build that built no cascade decoded as %+v; want each section present and empty", started)
	}
	if absent.Cascade != nil || absent.Defaults != nil || absent.Placement != nil || absent.SideTable != nil || absent.Release != nil {
		t.Errorf("a build that never reached the graph decoded as %+v; want every cascade section absent", absent)
	}
	if absent.BeforeExpansion == nil || len(*absent.BeforeExpansion) != 0 {
		t.Errorf("an expansion over no component decoded as %v; want present and empty", absent.BeforeExpansion)
	}
	provenance := func(overridden string) string {
		return `{"format":1,"id":"r","cascade":[["n",{"boundaryPath":"","contributions":[],"attachments":[["a",{"type":"",` +
			`"values":[],"infra":[],"inject":[],"valuesProvenance":[["x",{"origin":"explicit","side":"","annotationKey":"",` +
			`"annotationSource":""` + overridden + `}]],"infraProvenance":[],"origin":"","annotationKey":"","annotationSource":""}]],"order":["a"]}]]}`
	}
	plain, err := diffcapture.DecodeRecord([]byte(provenance("")))
	if err != nil {
		t.Fatal(err)
	}
	replaced, err := diffcapture.DecodeRecord([]byte(provenance(`,"overridden":{"origin":"annotation","side":"release","annotationKey":"k","annotationSource":"s"}`)))
	if err != nil {
		t.Fatal(err)
	}
	leaf := func(r diffcapture.Record) diffcapture.Provenance {
		node, _ := r.Cascade.Get("n")
		entry, _ := node.Attachments.Get("a")
		p, _ := entry.ValuesProvenance.Get("x")
		return p
	}
	if got := leaf(plain); got.Overridden != nil {
		t.Errorf("a leaf replacing no expansion decoded with %+v replaced", *got.Overridden)
	}
	if got := leaf(replaced); got.Overridden == nil || got.Overridden.AnnotationKey != "k" {
		t.Errorf("a leaf replacing an expansion decoded as %+v; want the expansion it replaced", got)
	}
}

func drawRecord(t *rapid.T) diffcapture.Record {
	r := diffcapture.Record{Format: diffcapture.Format, ID: propgen.Key().Draw(t, "id")}
	if present(t, "nodes") {
		r.Nodes = &diffcapture.Nodes{
			Authored: optional(t, "authored", func(t *rapid.T, label string) diffcapture.List[diffcapture.AuthoredNode] {
				return listOf(t, label, func(t *rapid.T, label string) diffcapture.AuthoredNode {
					return diffcapture.AuthoredNode{ID: propgen.Key().Draw(t, label+".id"), Active: rapid.Bool().Draw(t, label+".active")}
				})
			}),
			IR: optional(t, "ir", keyList),
			Identities: optional(t, "identities", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.Identity] {
				return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.Identity {
					return diffcapture.Identity{
						Type:                 propgen.Key().Draw(t, label+".type"),
						SubsystemPath:        propgen.Key().Draw(t, label+".subsystemPath"),
						SynthesizedSubsystem: rapid.Bool().Draw(t, label+".synthesizedSubsystem"),
						SourceFile:           propgen.Key().Draw(t, label+".sourceFile"),
					}
				})
			}),
		}
	}
	r.Composition = optional(t, "composition", func(t *rapid.T, label string) diffcapture.Composition {
		return diffcapture.Composition{
			Documents: listOf(t, label+".documents", document),
			Flattened: optional(t, label+".flattened", flattened),
		}
	})
	r.Connections = optional(t, "connections", drawConnections)
	r.BeforeExpansion = optional(t, "beforeExpansion", func(t *rapid.T, label string) diffcapture.Pairs[diffcapture.Couple, diffcapture.List[string]] {
		out := diffcapture.Pairs[diffcapture.Couple, diffcapture.List[string]]{}
		for i, at := range distinct(t, label, 2) {
			out.Set(diffcapture.Couple{at[0], at[1]}, keyList(t, label+"."+string(rune('a'+i))))
		}
		return out
	})
	r.Placement = optional(t, "placement", func(t *rapid.T, label string) diffcapture.Pairs[string, string] {
		out := diffcapture.Pairs[string, string]{}
		for i, at := range distinct(t, label, 1) {
			out.Set(at[0], propgen.Key().Draw(t, label+"."+string(rune('a'+i))))
		}
		return out
	})
	r.Release = optional(t, "release", func(t *rapid.T, label string) diffcapture.ReleaseTree {
		return diffcapture.ReleaseTree{Boundaries: pairsOf(t, label+".boundaries", func(t *rapid.T, label string) diffcapture.Boundary {
			return boundary(t, label, 1)
		})}
	})
	r.SideTable = optional(t, "sideTable", func(t *rapid.T, label string) diffcapture.Pairs[diffcapture.ProvenanceKey, diffcapture.ProvenanceRecord] {
		out := diffcapture.Pairs[diffcapture.ProvenanceKey, diffcapture.ProvenanceRecord]{}
		for i, at := range distinct(t, label, 3) {
			entry := label + "." + string(rune('a'+i))
			key := func(field string) string { return propgen.Key().Draw(t, entry+"."+field) }
			out.Set(diffcapture.ProvenanceKey{at[0], at[1], at[2]}, diffcapture.ProvenanceRecord{
				AnnotationKey: key("annotationKey"), AnnotationSource: key("annotationSource"),
				Site: diffcapture.Site{
					Document: key("document"), ScopePath: key("scopePath"), Component: key("component"),
					ComponentKeys: keyList(t, entry+".componentKeys"), Socket: key("socket"), Alias: key("alias"),
					Name: key("name"), Annotation: key("annotation"), SourceFile: key("sourceFile"),
				},
			})
		}
		return out
	})
	r.Defaults = optional(t, "defaults", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.FeatureDefaults] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.FeatureDefaults {
			return diffcapture.FeatureDefaults{Values: tree(t, label+".values"), Infra: tree(t, label+".infra")}
		})
	})
	r.Cascade = optional(t, "cascade", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.CascadeNode] {
		return pairsOf(t, label, cascadeNode)
	})
	r.TopologyEdges = optional(t, "topologyEdges", edges)
	r.IREdges = optional(t, "irEdges", edges)
	r.Provides = optional(t, "provides", bags)
	r.Declared = optional(t, "declared", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.List[string]] {
		return pairsOf(t, label, keyList)
	})
	r.Augment = optional(t, "augment", func(t *rapid.T, label string) diffcapture.Pairs[int, diffcapture.Bag] {
		positions := rapid.SliceOfNDistinct(rapid.IntRange(0, 50), 0, 4, rapid.ID[int]).Draw(t, label+".positions")
		out := diffcapture.Pairs[int, diffcapture.Bag]{}
		for i, at := range positions {
			out.Set(at, bag(t, label+"."+string(rune('a'+i))))
		}
		return out
	})
	r.SelfInject = optional(t, "selfInject", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.SelfEntries] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.SelfEntries {
			return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.SelfEntry] {
				return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.SelfEntry {
					text := propgen.Key().Draw(t, label+".text")
					if rapid.Bool().Draw(t, label+".from") {
						return diffcapture.SelfFrom(text)
					}
					return diffcapture.SelfValue(text)
				})
			})
		})
	})
	r.AttachmentInject = optional(t, "attachmentInject", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.List[diffcapture.AttachmentInjectBlock]] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.List[diffcapture.AttachmentInjectBlock] {
			return listOf(t, label, func(t *rapid.T, label string) diffcapture.AttachmentInjectBlock {
				return diffcapture.AttachmentInjectBlock{
					Attachment: propgen.Key().Draw(t, label+".attachment"),
					Mapping:    mapping(t, label+".mapping"),
					Provides:   optional(t, label+".provides", bag),
				}
			})
		})
	})
	r.Pipes = optional(t, "pipes", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.NodePipes] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.NodePipes {
			return diffcapture.NodePipes{
				Self:        optional(t, label+".self", pipe),
				Edges:       optional(t, label+".edges", pipe),
				Attachments: optional(t, label+".attachments", pipe),
			}
		})
	})
	r.Uses = optional(t, "uses", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.Pairs[string, diffcapture.UsesEntry]] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.UsesEntry] {
			return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.UsesEntry {
				return diffcapture.UsesEntry{
					Target:            propgen.Key().Draw(t, label+".target"),
					Socket:            propgen.Key().Draw(t, label+".socket"),
					ExportedComponent: propgen.Key().Draw(t, label+".exportedComponent"),
					Provides:          bag(t, label+".provides"),
				}
			})
		})
	})
	r.Stamp = optional(t, "stamp", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.StampSnapshot] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.StampSnapshot {
			placeholders := diffcapture.Pairs[diffcapture.LinkKey, string]{}
			for i := range rapid.IntRange(0, 3).Draw(t, label+".placeholders") {
				at := label + ".placeholder" + string(rune('a'+i))
				placeholders.Set(diffcapture.LinkKey{
					Source:      propgen.Key().Draw(t, at+".source"),
					Target:      propgen.Key().Draw(t, at+".target"),
					Socket:      propgen.Key().Draw(t, at+".socket"),
					ProvidesKey: propgen.Key().Draw(t, at+".key"),
				}, propgen.Key().Draw(t, at+".text"))
			}
			return diffcapture.StampSnapshot{
				Before:       pipe(t, label+".before"),
				After:        pipe(t, label+".after"),
				Firing:       listOf(t, label+".firing", func(t *rapid.T, label string) int { return rapid.IntRange(0, 50).Draw(t, label) }),
				Placeholders: placeholders,
			}
		})
	})
	if present(t, "outputs") {
		r.Outputs = &diffcapture.OutputRecord{
			Paths: optional(t, "paths", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.List[diffcapture.Producer]] {
				return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.List[diffcapture.Producer] {
					return listOf(t, label, func(t *rapid.T, label string) diffcapture.Producer { return producer(t, label, 1) })
				})
			}),
			BeforeLink: optional(t, "beforeLink", keyList),
			Universe: optional(t, "universe", func(t *rapid.T, label string) diffcapture.ProducerUniverse {
				return diffcapture.ProducerUniverse{
					Recipes:          keyList(t, label+".recipes"),
					FeatureRecipes:   listOf(t, label+".featureRecipes", couple),
					BoundaryFeatures: listOf(t, label+".boundaryFeatures", couple),
					Assemblies:       pairsOf(t, label+".assemblies", keyList),
				}
			}),
		}
	}
	return r
}

// distinct draws up to three distinct coordinate tuples of n keys each.
func distinct(t *rapid.T, label string, n int) [][]string {
	var out [][]string
	for i := range rapid.IntRange(0, 3).Draw(t, label+".length") {
		at := make([]string, n)
		for j := range at {
			at[j] = propgen.Key().Draw(t, label+"."+string(rune('a'+i))+"."+string(rune('0'+j)))
		}
		if !slices.ContainsFunc(out, func(seen []string) bool { return slices.Equal(seen, at) }) {
			out = append(out, at)
		}
	}
	return out
}

// boundary draws a Release boundary holding nested ones down to depth further
// levels.
func boundary(t *rapid.T, label string, depth int) diffcapture.Boundary {
	b := diffcapture.Boundary{
		Synthesized: rapid.Bool().Draw(t, label+".synthesized"),
		Features: pairsOf(t, label+".features", func(t *rapid.T, label string) diffcapture.BoundaryAttachment {
			return diffcapture.BoundaryAttachment{
				Type: propgen.Key().Draw(t, label+".type"), Infra: tree(t, label+".infra"), Uses: uses(t, label+".uses"),
			}
		}),
		Components: pairsOf(t, label+".components", func(t *rapid.T, label string) diffcapture.BoundaryComponent {
			return diffcapture.BoundaryComponent{
				Features: pairsOf(t, label+".features", func(t *rapid.T, label string) diffcapture.ReleaseAttachment {
					return diffcapture.ReleaseAttachment{
						Type: propgen.Key().Draw(t, label+".type"), Infra: tree(t, label+".infra"), Uses: uses(t, label+".uses"),
					}
				}),
				ConnectionAttachments: listOf(t, label+".connectionAttachments", func(t *rapid.T, label string) diffcapture.ReleaseConnectionAttachment {
					key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
					return diffcapture.ReleaseConnectionAttachment{
						Socket: key("socket"), Alias: key("alias"), Slot: key("slot"), Type: key("type"), Infra: tree(t, label+".infra"),
					}
				}),
				Uses: pairsOf(t, label+".uses", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.ReleaseEntry] {
					return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.ReleaseEntry {
						return diffcapture.ReleaseEntry{Target: propgen.Key().Draw(t, label+".target"), Creates: rapid.Bool().Draw(t, label+".creates")}
					})
				}),
			}
		}),
		Boundaries: diffcapture.Pairs[string, diffcapture.Boundary]{},
	}
	if depth > 0 {
		b.Boundaries = pairsOf(t, label+".boundaries", func(t *rapid.T, label string) diffcapture.Boundary {
			return boundary(t, label, depth-1)
		})
	}
	return b
}

func cascadeNode(t *rapid.T, label string) diffcapture.CascadeNode {
	return diffcapture.CascadeNode{
		BoundaryPath: propgen.Key().Draw(t, label+".boundaryPath"),
		Contributions: listOf(t, label+".contributions", func(t *rapid.T, label string) diffcapture.Contribution {
			key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
			var source diffcapture.ContributionSource
			if rapid.Bool().Draw(t, label+".expanded") {
				source.Expansion = &diffcapture.Expansion{Side: key("side"), Key: key("key"), Source: key("source")}
			}
			return diffcapture.Contribution{
				Surface: key("surface"), Name: key("name"), Type: key("type"),
				Values: tree(t, label+".values"), Infra: tree(t, label+".infra"), Inject: mapping(t, label+".inject"),
				Source: source,
				Scope:  diffcapture.Scope{Authority: rapid.IntRange(0, 1).Draw(t, label+".authority"), Reach: rapid.IntRange(0, 1).Draw(t, label+".reach")},
			}
		}),
		Attachments: pairsOf(t, label+".attachments", func(t *rapid.T, label string) diffcapture.Entry {
			key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
			return diffcapture.Entry{
				Type: key("type"), Values: tree(t, label+".values"), Infra: tree(t, label+".infra"), Inject: mapping(t, label+".inject"),
				ValuesProvenance: pairsOf(t, label+".valuesProvenance", func(t *rapid.T, label string) diffcapture.Provenance { return provenance(t, label, 1) }),
				InfraProvenance:  pairsOf(t, label+".infraProvenance", func(t *rapid.T, label string) diffcapture.Provenance { return provenance(t, label, 1) }),
				Origin:           key("origin"), AnnotationKey: key("annotationKey"), AnnotationSource: key("annotationSource"),
			}
		}),
		Order: keyList(t, label+".order"),
	}
}

// provenance draws a leaf's provenance, replacing another down to depth
// further levels.
func provenance(t *rapid.T, label string, depth int) diffcapture.Provenance {
	key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
	p := diffcapture.Provenance{Origin: key("origin"), Side: key("side"), AnnotationKey: key("annotationKey"), AnnotationSource: key("annotationSource")}
	if depth > 0 {
		p.Overridden = optional(t, label+".overridden", func(t *rapid.T, label string) diffcapture.Provenance { return provenance(t, label, depth-1) })
	}
	return p
}

func drawConnections(t *rapid.T, label string) diffcapture.Connections {
	return diffcapture.Connections{
		Nodes: listOf(t, label+".nodes", func(t *rapid.T, label string) diffcapture.ConnectionNode {
			return diffcapture.ConnectionNode{
				ID:          propgen.Key().Draw(t, label+".id"),
				Prefix:      propgen.Key().Draw(t, label+".prefix"),
				Component:   uses(t, label+".component"),
				Attachments: listOf(t, label+".attachments", featureUses),
				Scope:       listOf(t, label+".scope", featureUses),
				Boundary:    listOf(t, label+".boundary", featureUses),
				Release: pairsOf(t, label+".release", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.ReleaseEntry] {
					return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.ReleaseEntry {
						return diffcapture.ReleaseEntry{Target: propgen.Key().Draw(t, label+".target"), Creates: rapid.Bool().Draw(t, label+".creates")}
					})
				}),
			}
		}),
		Exports: pairsOf(t, label+".exports", func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) }),
		Pruned:  keyList(t, label+".pruned"),
		ExportedComponents: pairsOf(t, label+".exportedComponents", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.ExportedComponent] {
			return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.ExportedComponent {
				return diffcapture.ExportedComponent{Provides: optional(t, label+".provides", keyList)}
			})
		}),
	}
}

func document(t *rapid.T, label string) diffcapture.AggregateDocument {
	key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
	return diffcapture.AggregateDocument{
		Prefix: key("prefix"), Type: key("type"), ImportedBy: key("importedBy"), SourceFile: key("sourceFile"),
		Exports:    pairsOf(t, label+".exports", func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) }),
		Subsystems: pairsOf(t, label+".subsystems", func(t *rapid.T, label string) diffcapture.Subsystem { return subsystem(t, label, 1) }),
		Imports: pairsOf(t, label+".imports", func(t *rapid.T, label string) diffcapture.ModuleImport {
			return diffcapture.ModuleImport{Type: propgen.Key().Draw(t, label+".type"), Active: active(t, label+".active")}
		}),
	}
}

// subsystem draws a subsystem holding nested ones down to depth further levels.
func subsystem(t *rapid.T, label string, depth int) diffcapture.Subsystem {
	s := diffcapture.Subsystem{
		Synthesized: rapid.Bool().Draw(t, label+".synthesized"),
		Features:    pairsOf(t, label+".features", attachment),
		Components: pairsOf(t, label+".components", func(t *rapid.T, label string) diffcapture.Component {
			return diffcapture.Component{
				Type:     propgen.Key().Draw(t, label+".type"),
				Active:   active(t, label+".active"),
				Uses:     uses(t, label+".uses"),
				Features: pairsOf(t, label+".features", attachment),
				ConnectionAttachments: listOf(t, label+".connectionAttachments", func(t *rapid.T, label string) diffcapture.ConnectionAttachment {
					key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
					return diffcapture.ConnectionAttachment{
						Socket: key("socket"), Alias: key("alias"), Slot: key("slot"), Type: key("type"),
						Values: tree(t, label+".values"),
					}
				}),
			}
		}),
		Subsystems: diffcapture.Pairs[string, diffcapture.Subsystem]{},
	}
	if depth > 0 {
		s.Subsystems = pairsOf(t, label+".subsystems", func(t *rapid.T, label string) diffcapture.Subsystem {
			return subsystem(t, label, depth-1)
		})
	}
	return s
}

func attachment(t *rapid.T, label string) diffcapture.Attachment {
	return diffcapture.Attachment{
		Type:   propgen.Key().Draw(t, label+".type"),
		Values: tree(t, label+".values"),
		Inject: injectBlock(t, label+".inject"),
		Uses:   uses(t, label+".uses"),
	}
}

func injectBlock(t *rapid.T, label string) diffcapture.InjectBlock {
	return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.List[diffcapture.InjectEntry] {
		return listOf(t, label, func(t *rapid.T, label string) diffcapture.InjectEntry {
			return diffcapture.InjectEntry{
				In:    propgen.Key().Draw(t, label+".in"),
				Value: optional(t, label+".value", func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) }),
				From:  optional(t, label+".from", func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) }),
			}
		})
	})
}

// active draws a toggle in each of its readings.
func active(t *rapid.T, label string) diffcapture.Active {
	switch rapid.IntRange(0, 2).Draw(t, label+".reading") {
	case 0:
		return diffcapture.Active{}
	case 1:
		return diffcapture.Active{Written: true, Value: rapid.Bool().Draw(t, label+".value")}
	}
	invalid := propgen.Key().Draw(t, label+".invalid")
	return diffcapture.Active{Written: true, Invalid: &invalid}
}

// tree draws a document's values, two levels deep, through the constructor the
// build's values are copied with.
func tree(t *rapid.T, label string) diffcapture.Tree {
	return diffcapture.TreeOf(values(t, label, 2))
}

// values draws a mapping whose values are scalars, a null, lists and, down to
// depth further levels, mappings held by pointer or by value.
func values(t *rapid.T, label string, depth int) types.OrderedMap[any] {
	keys := rapid.SliceOfNDistinct(propgen.Key(), 0, 3, rapid.ID[string]).Draw(t, label+".keys")
	out := types.OrderedMap[any]{}
	for i, k := range keys {
		out.Set(k, value(t, label+"."+string(rune('a'+i)), depth))
	}
	return out
}

func value(t *rapid.T, label string, depth int) any {
	shapes := 5
	if depth > 0 {
		shapes = 7
	}
	switch rapid.IntRange(0, shapes-1).Draw(t, label+".shape") {
	case 0:
		return propgen.Key().Draw(t, label+".text")
	case 1:
		return rapid.IntRange(-3, 3).Draw(t, label+".number")
	case 2:
		return rapid.Bool().Draw(t, label+".bool")
	case 3:
		return nil
	case 4:
		list := []any{}
		for i := range rapid.IntRange(0, 2).Draw(t, label+".length") {
			list = append(list, value(t, label+"."+string(rune('a'+i)), 0))
		}
		return list
	case 5:
		nested := values(t, label+".mapping", depth-1)
		return &nested
	}
	return values(t, label+".mapping", depth-1)
}

func flattened(t *rapid.T, label string) diffcapture.FlattenResult {
	return diffcapture.FlattenResult{
		Nodes: listOf(t, label+".nodes", func(t *rapid.T, label string) diffcapture.FlattenedNode {
			key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
			return diffcapture.FlattenedNode{
				ID: key("id"), Type: key("type"), SubsystemPath: key("subsystemPath"),
				SynthesizedSubsystem: rapid.Bool().Draw(t, label+".synthesizedSubsystem"),
				Source:               key("source"), SourceFile: key("sourceFile"),
				Scope: listOf(t, label+".scope", featureUses),
			}
		}),
		Pruned:    keyList(t, label+".pruned"),
		Declaring: pairsOf(t, label+".declaring", keyList),
		Exports:   pairsOf(t, label+".exports", func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) }),
		Modules:   pairsOf(t, label+".modules", func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) }),
	}
}

func featureUses(t *rapid.T, label string) diffcapture.FeatureUses {
	return diffcapture.FeatureUses{
		Type:     propgen.Key().Draw(t, label+".type"),
		Instance: propgen.Key().Draw(t, label+".instance"),
		Surface:  propgen.Key().Draw(t, label+".surface"),
		Uses:     uses(t, label+".uses"),
	}
}

func uses(t *rapid.T, label string) diffcapture.UsesBlock {
	return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.Socket {
		if rapid.Bool().Draw(t, label+".compact") {
			compact := keyList(t, label+".targets")
			return diffcapture.Socket{Compact: &compact}
		}
		verbose := pairsOf(t, label+".verbose", func(t *rapid.T, label string) diffcapture.VerboseEntry {
			return diffcapture.VerboseEntry{Target: propgen.Key().Draw(t, label+".target"), Inject: optional(t, label+".inject", mapping)}
		})
		return diffcapture.Socket{Verbose: &verbose}
	})
}

func edges(t *rapid.T, label string) diffcapture.List[diffcapture.Edge] {
	return listOf(t, label, func(t *rapid.T, label string) diffcapture.Edge {
		key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
		return diffcapture.Edge{
			Source: key("source"), Target: key("target"), AuthoredTarget: key("authoredTarget"),
			AddressedTarget: key("addressedTarget"), ExportedComponent: key("exportedComponent"),
			Socket: key("socket"), Alias: key("alias"),
			OriginFeature: key("originFeature"), OriginFeatureInstance: key("originFeatureInstance"),
			OriginSurface: key("originSurface"), OriginRelease: rapid.Bool().Draw(t, label+".originRelease"),
			Inject: optional(t, label+".inject", mapping),
		}
	})
}

func producer(t *rapid.T, label string, depth int) diffcapture.Producer {
	kinds := []string{diffcapture.ProducerComponent, diffcapture.ProducerFeature, diffcapture.ProducerAssembly}
	if depth > 0 {
		kinds = append(kinds, diffcapture.ProducerBoundaryFile)
	}
	switch kind := rapid.SampledFrom(kinds).Draw(t, label+".kind"); kind {
	case diffcapture.ProducerAssembly:
		return diffcapture.Producer{Kind: kind, Provider: propgen.Key().Draw(t, label+".provider"), Boundaries: keyList(t, label+".boundaries")}
	case diffcapture.ProducerBoundaryFile:
		return diffcapture.Producer{Kind: kind, Contributors: listOf(t, label+".contributors", func(t *rapid.T, label string) diffcapture.Producer {
			return producer(t, label, depth-1)
		})}
	default:
		return diffcapture.Producer{Kind: kind, Name: propgen.Key().Draw(t, label+".name"), Scope: propgen.Key().Draw(t, label+".scope")}
	}
}

func couple(t *rapid.T, label string) diffcapture.Couple {
	return diffcapture.Couple{propgen.Key().Draw(t, label+".first"), propgen.Key().Draw(t, label+".second")}
}

func pipe(t *rapid.T, label string) diffcapture.PipeSnapshot {
	return diffcapture.PipeSnapshot{
		Env:        bag(t, label+".env"),
		File:       bag(t, label+".file"),
		Arg:        bag(t, label+".arg"),
		Additional: bags(t, label+".additional"),
		All:        bag(t, label+".all"),
	}
}

func mapping(t *rapid.T, label string) diffcapture.Mapping {
	return pairsOf(t, label, bag)
}

func bags(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.Bag] {
	return pairsOf(t, label, bag)
}

func bag(t *rapid.T, label string) diffcapture.Bag {
	return pairsOf(t, label, func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) })
}

func keyList(t *rapid.T, label string) diffcapture.List[string] {
	return listOf(t, label, func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) })
}

// pairsOf draws an ordered map of up to three entries over distinct keys.
func pairsOf[V any](t *rapid.T, label string, value func(*rapid.T, string) V) diffcapture.Pairs[string, V] {
	keys := rapid.SliceOfNDistinct(propgen.Key(), 0, 3, rapid.ID[string]).Draw(t, label+".keys")
	out := diffcapture.Pairs[string, V]{}
	for i, k := range keys {
		out.Set(k, value(t, label+"."+string(rune('a'+i))))
	}
	return out
}

// listOf draws a list of up to three elements.
func listOf[V any](t *rapid.T, label string, value func(*rapid.T, string) V) diffcapture.List[V] {
	out := diffcapture.List[V]{}
	for i := range rapid.IntRange(0, 3).Draw(t, label+".length") {
		out = append(out, value(t, label+"."+string(rune('a'+i))))
	}
	return out
}

// optional draws a section absent or present, a present one empty or filled as
// value draws it.
func optional[V any](t *rapid.T, label string, value func(*rapid.T, string) V) *V {
	if !present(t, label) {
		return nil
	}
	v := value(t, label)
	return &v
}

func present(t *rapid.T, label string) bool {
	return rapid.Bool().Draw(t, label+".present")
}
