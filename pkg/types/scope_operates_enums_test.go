// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	schemas "github.com/aggrega-ai/aggrega-schemas"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestScopeAndOperatesEnumsAgreeAcrossSchemas holds the own/host scope and
// patch/emit operates vocabularies to one set of values across every schema
// that declares them. The Plugin entity schema and the describe() descriptor
// schema carry both on an export, and the feature-recipe pipeline-step schema
// carries scope on a patch operation and on a side effect. Each declares its
// own enum, while pkg/types generates its Scope and Operates consts from the
// Plugin schema alone, so a value added to or dropped from one declaration
// would otherwise leave the others, and the consts, behind. Every site is read
// from the embedded aggrega-schemas module, the bytes the binary ships.
//
// A schema that starts declaring either vocabulary at a site the list does
// not name fails here too. One subtest drops a value from a copy of the Plugin
// schema and another drops a site from the list; each proves the guard reports
// exactly that site.
func TestScopeAndOperatesEnumsAgreeAcrossSchemas(t *testing.T) {
	for _, v := range scopeAndOperatesVocabularies() {
		for _, d := range vocabularyDrift(t, v, schemas.SchemaByKind) {
			t.Errorf("%s vocabulary: %s declares %v; want %v, the values pkg/types generates from the "+
				"Plugin schema. Every schema declaring this vocabulary carries the same values: change "+
				"them together, then regenerate pkg/types", v.name, d.site, d.got, v.want)
		}
		for _, site := range unlistedDeclarations(t, v, schemas.SchemaByKind) {
			t.Errorf("%s vocabulary: %s declares it, but it is not one of the sites this test holds; "+
				"list it among the %s sites so its values are held with the rest", v.name, site, v.name)
		}
	}

	t.Run("a site that drops a value is reported", func(t *testing.T) {
		scope := scopeAndOperatesVocabularies()[0]
		planted := scope.sites[0]
		lookup := plantedLookup(t, planted, func(enum []any) []any {
			return slices.DeleteFunc(enum, func(v any) bool { return v == types.ScopeHost })
		})
		drift := vocabularyDrift(t, scope, lookup)
		if len(drift) != 1 || !drift[0].site.equal(planted) || !slices.Equal(drift[0].got, []string{types.ScopeOwn}) {
			t.Fatalf("drift = %v; want only %s declaring [%s]", drift, planted, types.ScopeOwn)
		}
	})

	t.Run("a declaration at an unlisted site is reported", func(t *testing.T) {
		scope := scopeAndOperatesVocabularies()[0]
		unlisted := scope.sites[len(scope.sites)-1]
		scope.sites = scope.sites[:len(scope.sites)-1]
		got := unlistedDeclarations(t, scope, schemas.SchemaByKind)
		if len(got) != 1 || !got[0].equal(unlisted) {
			t.Fatalf("unlisted declarations = %v; want only %s", got, unlisted)
		}
	})
}

// schemaEnumSite is one schema's declaration of a closed string vocabulary:
// the schema's kind token, as schemas.SchemaByKind resolves it, and the key
// path from the schema root to the enum array.
type schemaEnumSite struct {
	kind string
	path []string
}

// String renders the site as its kind token and a JSON Pointer to the enum.
func (s schemaEnumSite) String() string {
	return s.kind + " #/" + strings.Join(s.path, "/")
}

// equal reports whether two sites name the same enum in the same schema.
func (s schemaEnumSite) equal(o schemaEnumSite) bool {
	return s.kind == o.kind && slices.Equal(s.path, o.path)
}

// enumVocabulary is a closed vocabulary several schemas declare independently,
// with the values pkg/types generates for it, sorted.
type enumVocabulary struct {
	name  string
	want  []string
	sites []schemaEnumSite
}

// scopeAndOperatesVocabularies returns the scope and operates vocabularies
// with every schema site that declares each, the scope vocabulary first and
// the Plugin entity schema's site first within it.
func scopeAndOperatesVocabularies() []enumVocabulary {
	return []enumVocabulary{
		{
			name: "scope",
			want: sortedValues(types.ScopeOwn, types.ScopeHost),
			sites: []schemaEnumSite{
				{"plugin", []string{"properties", "spec", "properties", "exports", "items", "properties", "scope", "enum"}},
				{"wasm-describe", []string{"$defs", "PluginExport", "properties", "scope", "enum"}},
				{"wasm-frp-step", []string{"$defs", "JSONPatchOp", "properties", "scope", "enum"}},
				{"wasm-frp-step", []string{"$defs", "SideEffect", "properties", "scope", "enum"}},
			},
		},
		{
			name: "operates",
			want: sortedValues(types.OperatesPatch, types.OperatesEmit),
			sites: []schemaEnumSite{
				{"plugin", []string{"properties", "spec", "properties", "exports", "items", "properties", "operates", "enum"}},
				{"wasm-describe", []string{"$defs", "PluginExport", "properties", "operates", "enum"}},
			},
		},
	}
}

// enumSiteDrift is one site whose enum differs from its vocabulary's values.
type enumSiteDrift struct {
	site schemaEnumSite
	got  []string
}

// vocabularyDrift reads every site of v through lookup and returns, in site
// order, each one whose enum, compared sorted, differs from v.want. A site
// whose schema is missing or whose path does not reach an array of strings
// fails the test, so a schema restructure surfaces here rather than as an
// empty comparison.
func vocabularyDrift(t *testing.T, v enumVocabulary, lookup func(string) (string, bool)) []enumSiteDrift {
	t.Helper()
	var drift []enumSiteDrift
	for _, site := range v.sites {
		node := walkSchema(t, parseSchema(t, lookup, site.kind), site)
		enum, ok := node.([]any)
		if !ok {
			t.Fatalf("%s does not resolve to an array", site)
		}
		got := make([]string, 0, len(enum))
		for _, e := range enum {
			s, ok := e.(string)
			if !ok {
				t.Fatalf("%s: enum element %v is not a string", site, e)
			}
			got = append(got, s)
		}
		slices.Sort(got)
		if !slices.Equal(got, v.want) {
			drift = append(drift, enumSiteDrift{site: site, got: got})
		}
	}
	return drift
}

// unlistedDeclarations walks every schema aggrega-schemas ships, read through
// lookup, and returns each enum array holding every value of v.want that is
// not one of v.sites, in kind and key order. A schema that starts declaring
// the vocabulary is therefore found whether or not anyone lists it.
func unlistedDeclarations(t *testing.T, v enumVocabulary, lookup func(string) (string, bool)) []schemaEnumSite {
	t.Helper()
	var found []schemaEnumSite
	for _, kind := range schemas.Kinds() {
		collectDeclarations(parseSchema(t, lookup, kind), kind, nil, v.want, &found)
	}
	return slices.DeleteFunc(found, func(s schemaEnumSite) bool {
		return slices.ContainsFunc(v.sites, s.equal)
	})
}

// collectDeclarations appends to found every "enum" array under node whose
// string members include each value of want, recording its path from the
// schema root.
func collectDeclarations(node any, kind string, path []string, want []string, found *[]schemaEnumSite) {
	switch n := node.(type) {
	case map[string]any:
		keys := make([]string, 0, len(n))
		for k := range n {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			child := append(slices.Clone(path), k)
			if arr, ok := n[k].([]any); ok && k == "enum" && holdsEvery(arr, want) {
				*found = append(*found, schemaEnumSite{kind: kind, path: child})
				continue
			}
			collectDeclarations(n[k], kind, child, want, found)
		}
	case []any:
		for i, e := range n {
			collectDeclarations(e, kind, append(slices.Clone(path), strconv.Itoa(i)), want, found)
		}
	}
}

// holdsEvery reports whether arr has every value of want among its members.
func holdsEvery(arr []any, want []string) bool {
	for _, w := range want {
		if !slices.Contains(arr, any(w)) {
			return false
		}
	}
	return true
}

// plantedLookup returns a schema lookup that serves every shipped schema
// unchanged except site's, whose enum is replaced by edit applied to a copy.
func plantedLookup(t *testing.T, site schemaEnumSite, edit func([]any) []any) func(string) (string, bool) {
	t.Helper()
	doc := parseSchema(t, schemas.SchemaByKind, site.kind)
	parent, ok := walkSchema(t, doc, schemaEnumSite{kind: site.kind, path: site.path[:len(site.path)-1]}).(map[string]any)
	if !ok {
		t.Fatalf("%s: the enum's parent is not an object", site)
	}
	enum, ok := parent["enum"].([]any)
	if !ok {
		t.Fatalf("%s does not resolve to an array", site)
	}
	parent["enum"] = edit(slices.Clone(enum))
	planted, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("%s: re-encode the planted schema: %v", site, err)
	}
	return func(kind string) (string, bool) {
		if kind == site.kind {
			return string(planted), true
		}
		return schemas.SchemaByKind(kind)
	}
}

// parseSchema resolves kind through lookup and decodes it, failing the test
// when the kind is not shipped or does not parse.
func parseSchema(t *testing.T, lookup func(string) (string, bool), kind string) any {
	t.Helper()
	raw, ok := lookup(kind)
	if !ok {
		t.Fatalf("schema kind %q is not shipped by aggrega-schemas", kind)
	}
	var doc any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("schema kind %q: parse JSON: %v", kind, err)
	}
	return doc
}

// walkSchema follows site's key path from doc and returns the node it reaches,
// failing the test at the first key that is absent or sits under a non-object.
func walkSchema(t *testing.T, doc any, site schemaEnumSite) any {
	t.Helper()
	cur := doc
	for _, key := range site.path {
		obj, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("%s: the node holding key %q is not an object", site, key)
		}
		next, ok := obj[key]
		if !ok {
			t.Fatalf("%s: key %q not found", site, key)
		}
		cur = next
	}
	return cur
}

// sortedValues returns vals sorted, for an order-independent comparison with
// a schema enum.
func sortedValues(vals ...string) []string {
	out := slices.Clone(vals)
	slices.Sort(out)
	return out
}
