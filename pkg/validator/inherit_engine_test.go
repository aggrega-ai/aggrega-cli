// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validator

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// ResolveFeatureSchemaChain composes the schemas of the chain it walks and
// refuses nothing: the extends pass that precedes it in every build refuses a
// cycle, a chain past the depth bound and an unresolvable parent. The tests
// below pin what it composes for each of those chains, so the composition a
// caller handed one by mistake would read is stated rather than incidental.

// valueKeys returns the sorted keys of the values pillar the result composed,
// which name the chain entries that contributed.
func valueKeys(t *testing.T, result InheritanceResult) string {
	t.Helper()
	if result.MergedJSONSchema == nil {
		t.Fatal("the walk composed no schema")
	}
	values := result.MergedJSONSchema.Schema.Properties["values"]
	if values == nil {
		t.Fatal("the composed schema carries no values pillar")
	}
	keys := make([]string, 0, len(values.Properties))
	for k := range values.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}

// schemaOf gives an entry a schema contributing one values key named after it.
func schemaOf(name string) string {
	return fmt.Sprintf("values:\n  %s: { type: string }\n", name)
}

// TestResolveFeatureSchemaChain_CycleComposesTheChainReached pins that a chain
// returning to an entity already in it composes the entities up to the one whose
// link closes the loop, and returns without refusing.
func TestResolveFeatureSchemaChain_CycleComposesTheChainReached(t *testing.T) {
	entries := map[string]CatalogEntry{
		"a:1.0.0": chainEntry(t, "a:1.0.0", "b:1.0.0", schemaOf("ka")),
		"b:1.0.0": chainEntry(t, "b:1.0.0", "a:1.0.0", schemaOf("kb")),
	}
	lookup := func(uri string) (CatalogEntry, bool) {
		e, ok := entries[uri]
		return e, ok
	}

	result := ResolveFeatureSchemaChain(entries["a:1.0.0"], lookup)
	if got := valueKeys(t, result); got != "ka,kb" {
		t.Errorf("a cycle composes each entity once; composed values keys %q, want %q", got, "ka,kb")
	}
}

// TestResolveFeatureSchemaChain_PastTheDepthBoundComposesTheWholeChain pins that
// a chain of distinct entities longer than maxInheritanceDepth is composed whole:
// the bound is the extends pass's refusal, not a limit of this walk. The URIs are
// distinct on purpose, since a repeated one would make the chain a cycle.
func TestResolveFeatureSchemaChain_PastTheDepthBoundComposesTheWholeChain(t *testing.T) {
	const chainLen = maxInheritanceDepth + 5
	uri := func(i int) string { return fmt.Sprintf("e%02d:1.0.0", i) }
	at := func(i int) CatalogEntry {
		extends := ""
		if i < chainLen-1 {
			extends = uri(i + 1)
		}
		return chainEntry(t, uri(i), extends, schemaOf(fmt.Sprintf("k%02d", i)))
	}
	lookup := func(want string) (CatalogEntry, bool) {
		for i := range chainLen {
			if uri(i) == want {
				return at(i), true
			}
		}
		return CatalogEntry{}, false
	}

	result := ResolveFeatureSchemaChain(at(0), lookup)
	if got := len(strings.Split(valueKeys(t, result), ",")); got != chainLen {
		t.Errorf("a chain past the bound composes every entity; composed %d values keys, want %d", got, chainLen)
	}
}

// TestResolveFeatureSchemaChain_ParentNotFoundComposesTheEntityReached pins that
// an entity naming a parent the lookup cannot resolve composes the chain up to
// itself.
func TestResolveFeatureSchemaChain_ParentNotFoundComposesTheEntityReached(t *testing.T) {
	entry := chainEntry(t, "child:1.0.0", "nonexistent:1.0.0", schemaOf("kc"))
	lookup := func(string) (CatalogEntry, bool) { return CatalogEntry{}, false }

	result := ResolveFeatureSchemaChain(entry, lookup)
	if got := valueKeys(t, result); got != "kc" {
		t.Errorf("a missing parent composes the entities reached; composed values keys %q, want %q", got, "kc")
	}
}

// TestResolveFeatureSchemaChain_NoExtends pins the walk's behaviour on an entity
// that extends nothing: the lookup is never consulted — passing nil proves it,
// since calling it would panic — and an entry carrying no schema payload composes
// nothing.
func TestResolveFeatureSchemaChain_NoExtends(t *testing.T) {
	entry := CatalogEntry{
		URI: "standalone:1.0.0",
	}

	result := ResolveFeatureSchemaChain(entry, nil)
	if result.MergedJSONSchema != nil {
		t.Errorf("an entry carrying no schema payload composes nothing, got %+v", result.MergedJSONSchema)
	}
}
