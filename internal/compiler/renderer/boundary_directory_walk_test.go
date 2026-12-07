// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// directoryWalkBoundaries declares a directory on boundaries nested three deep,
// siblings out of lexical order at every level, each below its parent's
// directory.
func directoryWalkBoundaries(leafDirectory string) types.OrderedMap[types.Boundary] {
	below := "{{ .parent_boundary.directory }}/"
	leaf := types.Boundary{Directory: leafDirectory}
	alphaLeaf := types.Boundary{Directory: below + "alpha-leaf"}
	mid := types.Boundary{Directory: below + "mid"}
	mid.Boundaries.Set("leaf", leaf)
	mid.Boundaries.Set("alpha-leaf", alphaLeaf)
	beta := types.Boundary{Directory: below + "beta"}
	zeta := types.Boundary{Directory: "zeta-out"}
	zeta.Boundaries.Set("mid", mid)
	zeta.Boundaries.Set("beta", beta)
	alpha := types.Boundary{Directory: "alpha-out"}

	var out types.OrderedMap[types.Boundary]
	out.Set("zeta", zeta)
	out.Set("alpha", alpha)
	return out
}

func directoryWalkRelease(boundaries types.OrderedMap[types.Boundary]) *types.Release {
	rel := &types.Release{}
	rel.Spec.Boundaries = boundaries
	return rel
}

// TestEvaluateAllBoundaryDirectories_WalkPathsAndCascade pins the boundary paths
// the directories are keyed by and the cascade a nested boundary reads its
// parent's evaluated directory through. The walk descends through the shared
// instance-tree walk, so a parent is evaluated before its children and each child
// is named by the path the other readers of the boundary tree compose.
func TestEvaluateAllBoundaryDirectories_WalkPathsAndCascade(t *testing.T) {
	t.Parallel()
	got, err := evaluateAllBoundaryDirectories(directoryWalkRelease(directoryWalkBoundaries("{{ .parent_boundary.directory }}/leaf")), nil, nil)
	if err != nil {
		t.Fatalf("evaluate the boundary directories: %v", err)
	}
	var lines []string
	for _, path := range []string{"zeta", "zeta/mid", "zeta/mid/leaf", "zeta/mid/alpha-leaf", "zeta/beta", "alpha"} {
		lines = append(lines, fmt.Sprintf("%s=%q", path, got[path]))
	}
	want := `zeta="zeta-out"
zeta/mid="zeta-out/mid"
zeta/mid/leaf="zeta-out/mid/leaf"
zeta/mid/alpha-leaf="zeta-out/mid/alpha-leaf"
zeta/beta="zeta-out/beta"
alpha="alpha-out"`
	if g := strings.Join(lines, "\n"); g != want {
		t.Errorf("directories:\n got:\n%s\nwant:\n%s", g, want)
	}
	if len(got) != 6 {
		t.Errorf("the walk keyed %d boundaries, want the six that declare a directory", len(got))
	}
}

// TestEvaluateAllBoundaryDirectories_FirstFaultInWalkOrder holds the order the
// walk visits boundaries in: with two sibling directories that cannot be
// evaluated, the error is the one the walk reaches first, which is the one the
// document lists first, not the alphabetically first.
func TestEvaluateAllBoundaryDirectories_FirstFaultInWalkOrder(t *testing.T) {
	t.Parallel()
	boundaries := directoryWalkBoundaries("{{ .parent_boundary.directory }}/leaf")
	mid, _ := boundaries.Get("zeta")
	inner, _ := mid.Boundaries.Get("mid")
	broken, _ := inner.Boundaries.Get("leaf")
	broken.Directory = "{{ .unclosed"
	inner.Boundaries.Set("leaf", broken)
	alphaLeaf, _ := inner.Boundaries.Get("alpha-leaf")
	alphaLeaf.Directory = "{{ .also-unclosed"
	inner.Boundaries.Set("alpha-leaf", alphaLeaf)
	mid.Boundaries.Set("mid", inner)
	boundaries.Set("zeta", mid)

	_, err := evaluateAllBoundaryDirectories(directoryWalkRelease(boundaries), nil, nil)
	var ce *cerrors.CompilerError
	if !errors.As(err, &ce) {
		t.Fatalf("want a compiler error naming the boundary, got %v", err)
	}
	if file := ce.Source().File; file != "zeta/mid/leaf" {
		t.Errorf("the error is located at boundary %q, want the first in walk order, %q", file, "zeta/mid/leaf")
	}
}
