// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestInspectBoundaryHeader_NestedBoundaryShowsDirectoryAndSyncWave pins that a
// boundary nested inside another prints the Directory and Sync Wave its Release
// declares, under the slash-joined path its components are routed by, as a
// top-level boundary does.
func TestInspectBoundaryHeader_NestedBoundaryShowsDirectoryAndSyncWave(t *testing.T) {
	t.Parallel()
	inner := types.NewOrderedMap[types.Boundary]()
	inner.Set("b", types.Boundary{Directory: "./x", SyncWave: 3})
	rel := &types.Release{}
	rel.Spec.Boundaries.Set("a", types.Boundary{Boundaries: *inner})

	for _, row := range []struct {
		name, path string
		want       []string
	}{
		{name: "nested", path: "a/b", want: []string{"Boundary: a/b", "  Directory: ./x\n", "  Sync Wave: 3\n"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			var buf bytes.Buffer
			renderReleaseBoundaryHeader(testInspectOptions(&buf), row.path, rel, &resolver.ResolveResult{})
			for _, want := range row.want {
				if !strings.Contains(buf.String(), want) {
					t.Errorf("header of %q lacks %q; got:\n%s", row.path, want, buf.String())
				}
			}
		})
	}
}
