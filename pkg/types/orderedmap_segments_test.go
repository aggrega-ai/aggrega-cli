// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"slices"
	"testing"
)

// TestSetLeafAtSegmentsKeepsAKeyHoldingADotWhole proves a segment that holds a
// dot is one key in the tree, and that FlattenLeafSegments reads it back as the
// segment it was written as, distinct from the nested path of the same spelling.
func TestSetLeafAtSegmentsKeepsAKeyHoldingADotWhole(t *testing.T) {
	t.Parallel()
	tree := OrderedMap[any]{}
	SetLeafAtSegments(&tree, []string{"a.b"}, "flat")
	SetLeafAtSegments(&tree, []string{"a", "b"}, "nested")

	if got := tree.Keys(); !slices.Equal(got, []string{"a.b", "a"}) {
		t.Fatalf("top-level keys %q; want [a.b a]", got)
	}
	leaves := FlattenLeafSegments(tree)
	if len(leaves) != 2 || !slices.Equal(leaves[0].Segments, []string{"a.b"}) || !slices.Equal(leaves[1].Segments, []string{"a", "b"}) {
		t.Fatalf("leaf segments %+v; want [a.b] then [a b]", leaves)
	}
	// FlattenLeaves is the same walk with the segments joined, so the two
	// spellings of one leaf agree.
	joined := FlattenLeaves(tree)
	if len(joined) != 2 || joined[0].Path != "a.b" || joined[1].Path != "a.b" {
		t.Errorf("joined paths %+v; want both a.b", joined)
	}
}

// TestAnEmptyTopLevelKeyWithAChildKeepsItsPlaceInTheFlatPath proves a mapping
// under the empty key flattens to the path ".x", not to "x", so it no longer
// shares a path with a top-level key x, and that writing the leaf back at that
// path rebuilds the same tree.
func TestAnEmptyTopLevelKeyWithAChildKeepsItsPlaceInTheFlatPath(t *testing.T) {
	t.Parallel()
	child := OrderedMap[any]{}
	child.Set("x", "v")
	tree := OrderedMap[any]{}
	tree.Set("", &child)
	tree.Set("x", "top")

	flat := FlattenLeaves(tree)
	if len(flat) != 2 || flat[0].Path != ".x" || flat[1].Path != "x" {
		t.Fatalf("flat paths %+v; want .x then x", flat)
	}
	segs := FlattenLeafSegments(tree)
	if len(segs) != 2 || !slices.Equal(segs[0].Segments, []string{"", "x"}) || !slices.Equal(segs[1].Segments, []string{"x"}) {
		t.Fatalf("segments %+v; want [\"\" x] then [x]", segs)
	}

	rebuilt := OrderedMap[any]{}
	for _, leaf := range flat {
		SetLeafAtPath(&rebuilt, leaf.Path, leaf.Value)
	}
	if got := rebuilt.Keys(); !slices.Equal(got, []string{"", "x"}) {
		t.Errorf("rebuilt top-level keys %q; want [\"\" x]", got)
	}
	inner, _ := rebuilt.Get("")
	if m, ok := inner.(*OrderedMap[any]); !ok || !slices.Equal(m.Keys(), []string{"x"}) {
		t.Errorf("rebuilt value under the empty key %v; want a mapping holding x", inner)
	}
}
