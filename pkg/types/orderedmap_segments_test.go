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
