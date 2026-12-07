// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

func walkFeatures(names ...string) types.OrderedMap[types.BoundaryFeature] {
	var out types.OrderedMap[types.BoundaryFeature]
	for _, n := range names {
		out.Set(n, types.BoundaryFeature{Type: "feature.core/" + n})
	}
	return out
}

func walkComponentWith(featureNames ...string) types.BoundaryComponent {
	return types.BoundaryComponent{Features: walkFeatures(featureNames...)}
}

func walkBoundary(features types.OrderedMap[types.BoundaryFeature], components map[string]types.BoundaryComponent, children ...types.OrderedMap[types.Boundary]) types.Boundary {
	b := types.Boundary{Features: features}
	for id, c := range components {
		b.Components.Set(id, c)
	}
	for _, ch := range children {
		for name, c := range ch.All() {
			b.Boundaries.Set(name, c)
		}
	}
	return b
}

func walkBoundaries(pairs ...any) types.OrderedMap[types.Boundary] {
	var out types.OrderedMap[types.Boundary]
	for i := 0; i < len(pairs); i += 2 {
		out.Set(pairs[i].(string), pairs[i+1].(types.Boundary))
	}
	return out
}

// walkReleaseBoundaries nests boundaries three deep and lists siblings out of
// lexical order at every level, so a walk that sorted its children, or visited
// them in another order, shows in the rows below. Every boundary also holds the
// component "svc", so the per-component walk reaches it at each scope.
func walkReleaseBoundaries() types.OrderedMap[types.Boundary] {
	svc := func(feature string) map[string]types.BoundaryComponent {
		return map[string]types.BoundaryComponent{"svc": walkComponentWith(feature)}
	}
	leaf := walkBoundaries(
		"leaf", walkBoundary(walkFeatures("f-leaf"), svc("c-leaf"), types.OrderedMap[types.Boundary]{}),
		"alpha-leaf", walkBoundary(walkFeatures("f-alpha-leaf"), svc("c-alpha-leaf")),
	)
	mid := walkBoundaries(
		"mid", walkBoundary(walkFeatures("f-mid"), svc("c-mid"), leaf),
		"beta", walkBoundary(walkFeatures("f-beta"), svc("c-beta")),
	)
	// A synthesized top-level boundary contributes no scope level. It holds the
	// components a Release wrote at its top level and no attachments of its own.
	synth := walkBoundary(types.OrderedMap[types.BoundaryFeature]{}, svc("c-synth"))
	synth.Synthesized = true
	return walkBoundaries(
		"zeta", walkBoundary(walkFeatures("f-zeta"), svc("c-zeta"), mid),
		"alpha", walkBoundary(walkFeatures("f-alpha"), svc("c-alpha")),
		"default", synth,
	)
}

// TestReleaseBoundaryWalksInTheIR pins what the walks over a Release's boundary
// tree visit, in what order and under what path: the per-component collection
// and the boundary-feature projection. Both descend through the shared
// instance-tree walk, so a change to the order that walk visits children in
// moves every row.
func TestReleaseBoundaryWalksInTheIR(t *testing.T) {
	t.Parallel()
	boundaries := walkReleaseBoundaries()

	var collected []string
	for _, nf := range collectReleaseComponentFeatures(boundaries, "svc") {
		collected = append(collected, fmt.Sprintf("scope=%q feature=%q", nf.scopePath, nf.name))
	}
	wantCollected := `scope="zeta" feature="c-zeta"
scope="zeta/mid" feature="c-mid"
scope="zeta/mid/leaf" feature="c-leaf"
scope="zeta/mid/alpha-leaf" feature="c-alpha-leaf"
scope="zeta/beta" feature="c-beta"
scope="alpha" feature="c-alpha"
scope="" feature="c-synth"`
	if got := strings.Join(collected, "\n"); got != wantCollected {
		t.Errorf("collectReleaseComponentFeatures:\n got:\n%s\nwant:\n%s", got, wantCollected)
	}

	projection := buildBoundaryFeaturesProjection(boundaries, resolver.CatalogLookup{}, nil)
	var projected []string
	for path, inner := range projection.All() {
		projected = append(projected, fmt.Sprintf("scope=%q features=%v", path, inner.Keys()))
	}
	wantProjected := `scope="zeta" features=[f-zeta]
scope="zeta/mid" features=[f-mid]
scope="zeta/mid/leaf" features=[f-leaf]
scope="zeta/mid/alpha-leaf" features=[f-alpha-leaf]
scope="zeta/beta" features=[f-beta]
scope="alpha" features=[f-alpha]`
	if got := strings.Join(projected, "\n"); got != wantProjected {
		t.Errorf("buildBoundaryFeaturesProjection:\n got:\n%s\nwant:\n%s", got, wantProjected)
	}
}
