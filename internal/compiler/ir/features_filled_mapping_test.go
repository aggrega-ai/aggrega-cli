// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAFilledEmptyMappingLeavesProvenanceOnlyOnLeaves merges two contributions
// to one attachment pillar and reads back the tree and its per-leaf
// provenance and owners.
//
// A broad scope writes an empty mapping `n`, which is a leaf of its own; a
// narrower scope then writes `n.x` beneath it. The tree keeps only `n.x`, so
// the provenance and the owner record keep only `n.x` too: an entry for `n`
// would name a leaf the pillar no longer holds. The other direction (`n.x`
// first, then an empty `n`) replaces the subtree in the tree, so the entries
// beneath it go with it. A sibling whose name only begins with `n` stays.
//
// INVARIANT: every provenance and owner entry pairs with a leaf of the tree.
// CONSEQUENCE: were this to fail, a rule enumerating an attachment's leaves
// from its provenance would be handed a coordinate no value stands at.
func TestAFilledEmptyMappingLeavesProvenanceOnlyOnLeaves(t *testing.T) {
	t.Parallel()
	broad := leafOwner{scope: scopeComposedComponent}
	narrow := leafOwner{scope: attachmentScope{authority: authorityComposing, reach: reachComponent}}
	empty := func() any { return &types.OrderedMap[any]{} }

	type write struct {
		leaf  string
		value any
		owner leafOwner
	}
	cases := []struct {
		name       string
		writes     []write
		wantLeaves []string
		wantOwners map[string]leafOwner
	}{
		{
			name:       "a narrower scope fills an empty mapping",
			writes:     []write{{"n", empty(), broad}, {"n.x", 1, narrow}},
			wantLeaves: []string{"n.x"},
			wantOwners: map[string]leafOwner{"n.x": narrow},
		},
		{
			name:       "a deeper leaf fills it, and a sibling sharing the prefix stays",
			writes:     []write{{"n", empty(), broad}, {"nx", 2, broad}, {"n.a.b", 1, narrow}},
			wantLeaves: []string{"nx", "n.a.b"},
			wantOwners: map[string]leafOwner{"nx": broad, "n.a.b": narrow},
		},
		{
			name:       "an empty mapping arrives over a leaf beneath it",
			writes:     []write{{"n.x", 1, broad}, {"n.y", 2, broad}, {"n", empty(), narrow}},
			wantLeaves: []string{"n"},
			wantOwners: map[string]leafOwner{"n": narrow},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var tree types.OrderedMap[any]
			var prov types.OrderedMap[types.FieldProvenance]
			owners := map[scopeKey]leafOwner{}
			for _, w := range tc.writes {
				mergeLeaf(&tree, &prov, owners, scopeKey{instance: "a", pillar: types.PillarValues, leaf: w.leaf},
					w.value, explicitProvenance, w.owner)
			}
			if got := slices.Sorted(slices.Values(prov.Keys())); !slices.Equal(got, slices.Sorted(slices.Values(tc.wantLeaves))) {
				t.Errorf("provenance keys %v; want %v", got, tc.wantLeaves)
			}
			var treeLeaves []string
			for _, l := range types.FlattenLeaves(tree) {
				treeLeaves = append(treeLeaves, l.Path)
			}
			if !slices.Equal(slices.Sorted(slices.Values(treeLeaves)), slices.Sorted(slices.Values(tc.wantLeaves))) {
				t.Errorf("tree leaves %v; want the provenance's %v", treeLeaves, tc.wantLeaves)
			}
			if len(owners) != len(tc.wantOwners) {
				t.Errorf("owner entries %v; want %v", owners, tc.wantOwners)
			}
			for leaf, want := range tc.wantOwners {
				if got, ok := owners[scopeKey{instance: "a", pillar: types.PillarValues, leaf: leaf}]; !ok || got != want {
					t.Errorf("owner of %s = %+v (held %v); want %+v", leaf, got, ok, want)
				}
			}
		})
	}
}
