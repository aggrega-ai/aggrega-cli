// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"pgregory.net/rapid"
)

// resolvePlacements places the given placements in order and resolves them.
func resolvePlacements(ps []propgen.Placement) (map[string]AssembledFile, map[string][]string) {
	var set assembledFileSet
	for _, p := range ps {
		set.put(p.Path, AssembledFile{Content: p.Content, Format: p.Format}, p.Producer)
	}
	return set.resolve()
}

// TestAssembledFileSetResolveIgnoresPlacementOrder checks that the retained
// file and the producers named at each path do not depend on the order the
// placements arrive in, for placements in which no two agree in path, producer
// and format yet differ in content. The generator draws 1 to 12 placements per
// input over a few shared paths, and rapid's default of 100 inputs runs.
func TestAssembledFileSetResolveIgnoresPlacementOrder(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		ps := propgen.Placements().Draw(t, "placements")
		permuted := rapid.Permutation(ps).Draw(t, "permuted")

		wantFiles, wantProducers := resolvePlacements(ps)
		gotFiles, gotProducers := resolvePlacements(permuted)
		if !reflect.DeepEqual(gotFiles, wantFiles) {
			t.Fatalf("retained files depend on placement order\noriginal %+v -> %v\npermuted %+v -> %v", ps, wantFiles, permuted, gotFiles)
		}
		if !reflect.DeepEqual(gotProducers, wantProducers) {
			t.Fatalf("producers depend on placement order\noriginal %+v -> %v\npermuted %+v -> %v", ps, wantProducers, permuted, gotProducers)
		}
	})
}

// TestAssembledFileSetResolveDependsOnOrderOnlyOutsideTheProviso fixes the one
// kind of input the order property excludes: two placements equal in path,
// producer and format with different content. Resolve keeps the first of them
// in arrival order, so the two orders retain different content.
//
// A build is kept out of this input by two things. A file a contributor's Recipe
// declares for the boundary's shared output carries a producer label of its own,
// so that file and the contributor's own file at one path are two producers and
// the group is refused with assembled-output-collision (E0032). And every other
// contributor's label is distinct, because it is built from coordinates unique
// to that contributor. The one input this test builds, with one label for both
// placements, is therefore not reachable through a build; no check refuses it at
// this level, so the retained bytes here are whichever placement came first.
func TestAssembledFileSetResolveDependsOnOrderOnlyOutsideTheProviso(t *testing.T) {
	t.Parallel()
	first := AssembledFile{Content: []byte("one"), Format: "yaml"}
	second := AssembledFile{Content: []byte("two"), Format: "yaml"}

	var forward assembledFileSet
	forward.put("a.yaml", first, "component api")
	forward.put("a.yaml", second, "component api")
	var backward assembledFileSet
	backward.put("a.yaml", second, "component api")
	backward.put("a.yaml", first, "component api")

	forwardFiles, _ := forward.resolve()
	backwardFiles, _ := backward.resolve()
	if reflect.DeepEqual(forwardFiles, backwardFiles) {
		t.Fatalf("both orders retained %v; the proviso would not be needed", forwardFiles)
	}
	if got := string(forwardFiles["a.yaml"].Content); got != "one" {
		t.Errorf("forward order retained %q, want %q", got, "one")
	}
	if got := string(backwardFiles["a.yaml"].Content); got != "two" {
		t.Errorf("backward order retained %q, want %q", got, "two")
	}
}
