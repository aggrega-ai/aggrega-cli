// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAValueKeyHoldingADotKeepsItsPlaceAcrossTiers proves a key an author wrote
// with a dot in it is one key through every tier, not a path: it is neither
// split into nested keys when a later tier writes beside it nor confused with
// the nested path of the same spelling, and the provenance and owner of the leaf
// carry the key as written.
//
// INVARIANT: a leaf is addressed by its key segments, and the dotted spelling is
// only how the provenance names it.
// CONSEQUENCE: were this to fail, a Feature's `"a.b"` setting would reach the
// rendered output as `a: {b: ...}`, a key the author never wrote.
func TestAValueKeyHoldingADotKeepsItsPlaceAcrossTiers(t *testing.T) {
	t.Parallel()
	dotted := func(key string, v any) types.OrderedMap[any] {
		m := types.OrderedMap[any]{}
		m.Set(key, v)
		return m
	}
	plain := types.OrderedMap[any]{}

	t.Run("a later tier's dotted key lands beside an earlier key, whole", func(t *testing.T) {
		t.Parallel()
		result := newFeatureResult()
		if err := mergeContribution(result, "c2", "core/monitoring", dotted("x", "comp"), plain, nil, featureCatalog(), "api", explicitProvenance, leafOwner{scope: scopeComponent}); err != nil {
			t.Fatal(err)
		}
		if err := mergeContribution(result, "c2", "core/monitoring", dotted("a.b", "sub"), plain, nil, featureCatalog(), "api", explicitProvenance, leafOwner{scope: scopeShared}); err != nil {
			t.Fatal(err)
		}
		entry, _ := result.Features.Get("c2")
		keys := entry.Values.Keys()
		if want := []string{"x", "a.b"}; !slices.Equal(keys, want) {
			t.Errorf("values keys %q; want %q", keys, want)
		}
		if got := entry.ValuesProvenance.Keys(); !slices.Equal(got, []string{"x", "a.b"}) {
			t.Errorf("provenance keys %q; want [x a.b]", got)
		}
	})

	t.Run("a dotted infra key keeps its place when a narrower tier writes the same key", func(t *testing.T) {
		t.Parallel()
		result := newFeatureResult()
		for i, scope := range []attachmentScope{scopeShared, scopeComponent} {
			v := []string{"bnd", "entry"}[i]
			if err := mergeContribution(result, "c3", "core/monitoring", plain, dotted("a.b", v), nil, featureCatalog(), "api", explicitProvenance, leafOwner{scope: scope}); err != nil {
				t.Fatal(err)
			}
		}
		entry, _ := result.Features.Get("c3")
		got, ok := entry.Infra.Get("a.b")
		if !ok || got != "entry" {
			t.Errorf(`infra["a.b"] = %v (held %v); want the narrower tier's "entry" under the key as written`, got, ok)
		}
		if _, nested := entry.Infra.Get("a"); nested {
			t.Errorf("infra gained a nested key a that nobody wrote: %v", entry.Infra.Keys())
		}
	})
}
