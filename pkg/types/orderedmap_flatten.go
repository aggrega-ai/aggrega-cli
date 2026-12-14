// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"slices"
	"strings"
)

// FlatLeaf pairs a flat-dotted-leaf path with the primitive value
// stored at that path inside a nested OrderedMap[any] tree.
// FlattenLeaves emits these in author order through the tree.
type FlatLeaf struct {
	Path  string
	Value any
}

// SegmentLeaf pairs the key segments leading to a primitive leaf with the value
// stored there. Unlike FlatLeaf's dotted Path it keeps a key that itself holds a
// dot as one segment, so the leaf `{"a.b": v}` and the leaf `{a: {b: v}}` are
// different leaves here, as they are in the tree.
type SegmentLeaf struct {
	Segments []string
	Value    any
}

// FlattenLeaves walks a nested OrderedMap[any] tree and emits one
// FlatLeaf per primitive leaf, joining segments with "." at every
// nesting level. Author order through OrderedMap.All() recursion
// preserves deterministic ordering across runs of identical input.
//
// Nested intermediates stored as *OrderedMap[any] (the shape leaf
// writers like setLeafAtPath produce) and OrderedMap[any] (the shape
// YAML-unmarshalled nested objects may produce) both descend through
// the same recursive walk. Empty OrderedMaps at any level yield a
// single FlatLeaf at the current accumulated path so consumers can
// still attribute the empty container.
//
// Non-OrderedMap values at any level — scalars, slices, plain maps
// without OrderedMap typing — yield a single FlatLeaf at the current
// path; the consumer treats the value as a primitive leaf.
//
// Callers requiring parallel sequences (e.g., the IR builder
// recording per-leaf provenance and the inspect renderer reading it
// back) consume this single helper so the two sequences align by
// construction. Divergence between near-identical walkers silently
// breaks provenance lookup discipline; the shared helper consolidates
// the invariant in one place.
func FlattenLeaves(om OrderedMap[any]) []FlatLeaf {
	segmented := FlattenLeafSegments(om)
	out := make([]FlatLeaf, 0, len(segmented))
	for _, leaf := range segmented {
		out = append(out, FlatLeaf{Path: strings.Join(leaf.Segments, "."), Value: leaf.Value})
	}
	return out
}

// FlattenLeafSegments walks the tree exactly as FlattenLeaves does and emits
// each leaf with its key segments instead of their dotted join, in the same
// order. FlattenLeaves is this walk with the segments joined on ".", so the two
// cannot disagree about which leaves a tree has.
func FlattenLeafSegments(om OrderedMap[any]) []SegmentLeaf {
	var out []SegmentLeaf
	flattenLeavesWalk(nil, om, &out)
	return out
}

func flattenLeavesWalk(prefix []string, om OrderedMap[any], out *[]SegmentLeaf) {
	for k, v := range om.All() {
		path := append(slices.Clone(prefix), k)
		switch n := v.(type) {
		case *OrderedMap[any]:
			if n == nil || n.Len() == 0 {
				*out = append(*out, SegmentLeaf{Segments: path, Value: v})
				continue
			}
			flattenLeavesWalk(path, *n, out)
		case OrderedMap[any]:
			if n.Len() == 0 {
				*out = append(*out, SegmentLeaf{Segments: path, Value: v})
				continue
			}
			flattenLeavesWalk(path, n, out)
		default:
			*out = append(*out, SegmentLeaf{Segments: path, Value: v})
		}
	}
}
