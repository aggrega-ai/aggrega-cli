// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestALowerRankedLeafNeverDisplacesAHigherRankedLeafOfAnotherShape proves the
// rank that decides a contested leaf also decides a leaf of another shape: a
// scalar against a mapping that holds a leaf beneath the same name. A
// contribution arriving later never takes the place of one that outranks it, by
// explicit authoring over annotation first and by scope after, whichever shape
// each wrote; and a contribution that outranks what it overlaps takes it whole.
//
// INVARIANT: the value a pillar holds at a name is the one the highest-ranked
// contribution wrote, not the one that arrived last.
// CONSEQUENCE: were this to fail, a subsystem-wide default would replace a
// component's own setting merely by having a different shape.
func TestALowerRankedLeafNeverDisplacesAHigherRankedLeafOfAnotherShape(t *testing.T) {
	t.Parallel()
	annotation := featureProvenance{Origin: types.OriginAnnotation, Side: "release", AnnotationKey: "k", AnnotationSource: "s"}
	empty := func() any { return &types.OrderedMap[any]{} }

	type write struct {
		leaf  string
		value any
		prov  featureProvenance
		scope attachmentScope
	}
	cases := []struct {
		name       string
		writes     []write
		wantLeaves []string
		wantOrigin types.AttachmentOrigin
		wantOver   bool
	}{
		{
			name:       "a component's scalar keeps its place against a subsystem's mapping",
			writes:     []write{{"n", "comp", explicitProvenance, scopeComponent}, {"n.x", 1, explicitProvenance, scopeShared}},
			wantLeaves: []string{"n"}, wantOrigin: types.OriginExplicit,
		},
		{
			name:       "a component's mapping keeps its place against a subsystem's scalar",
			writes:     []write{{"n.x", 1, explicitProvenance, scopeComponent}, {"n", "sub", explicitProvenance, scopeShared}},
			wantLeaves: []string{"n.x"}, wantOrigin: types.OriginExplicit,
		},
		{
			name:       "a component's mapping keeps its place against a subsystem's empty mapping",
			writes:     []write{{"n.x", 1, explicitProvenance, scopeComponent}, {"n", empty(), explicitProvenance, scopeShared}},
			wantLeaves: []string{"n.x"}, wantOrigin: types.OriginExplicit,
		},
		{
			name:       "an explicit mapping keeps its place against an annotation's scalar",
			writes:     []write{{"n.x", 1, explicitProvenance, scopeShared}, {"n", "ann", annotation, scopeComponent}},
			wantLeaves: []string{"n.x"}, wantOrigin: types.OriginExplicit,
		},
		{
			name:       "an entry's scalar takes the place of a boundary's mapping",
			writes:     []write{{"n.x", 1, explicitProvenance, scopeShared}, {"n", "entry", explicitProvenance, scopeComponent}},
			wantLeaves: []string{"n"}, wantOrigin: types.OriginExplicit,
		},
		{
			name:       "an entry's mapping takes the place of a boundary's scalar",
			writes:     []write{{"n", "bnd", explicitProvenance, scopeShared}, {"n.x", 1, explicitProvenance, scopeComponent}},
			wantLeaves: []string{"n.x"}, wantOrigin: types.OriginExplicit,
		},
		{
			name:       "an explicit scalar over an annotation's mapping keeps the replaced annotation",
			writes:     []write{{"n.x", 1, annotation, scopeComponent}, {"n", "own", explicitProvenance, scopeShared}},
			wantLeaves: []string{"n"}, wantOrigin: types.OriginExplicit, wantOver: true,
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
					w.value, w.prov, leafOwner{scope: w.scope})
			}
			if got := prov.Keys(); !slices.Equal(got, tc.wantLeaves) {
				t.Fatalf("provenance keys %v; want %v", got, tc.wantLeaves)
			}
			var treeLeaves []string
			for _, l := range types.FlattenLeaves(tree) {
				treeLeaves = append(treeLeaves, l.Path)
			}
			if !slices.Equal(treeLeaves, tc.wantLeaves) {
				t.Errorf("tree leaves %v; want %v", treeLeaves, tc.wantLeaves)
			}
			if len(owners) != len(tc.wantLeaves) {
				t.Errorf("owner entries %v; want one per leaf %v", owners, tc.wantLeaves)
			}
			held, _ := prov.Get(tc.wantLeaves[0])
			if held.Origin != tc.wantOrigin {
				t.Errorf("origin of %s = %q; want %q", tc.wantLeaves[0], held.Origin, tc.wantOrigin)
			}
			if (held.OverriddenAnnotation != nil) != tc.wantOver {
				t.Errorf("overridden annotation held = %v; want %v", held.OverriddenAnnotation != nil, tc.wantOver)
			}
		})
	}
}
