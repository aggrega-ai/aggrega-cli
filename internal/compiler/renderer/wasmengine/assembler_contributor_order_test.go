// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasmengine

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
)

// TestBoundaryContributorsFollowTheOrderTheGroupReceivedThem pins that the
// contributor list handed to an assembler follows the order the group carries,
// which the orchestrator fills in the order the Aggregate declares its components, and
// is not alphabetical. A contributor named only by its output directory is
// listed too, and one the order does not name follows the rest in sorted order.
func TestBoundaryContributorsFollowTheOrderTheGroupReceivedThem(t *testing.T) {
	t.Parallel()
	info := renderer.BoundaryInfo{
		ContributorOrder: []string{"zeta", "mid", "alpha", "dir-only"},
		IntermediatesByNode: map[string][]renderer.EmittedFile{
			"alpha": {{Name: "a"}},
			"zeta":  {{Name: "z"}},
		},
		PlacedByNode:        map[string][]renderer.EmittedFile{"mid": {{Name: "m"}}},
		NodeOutputDirectory: map[string]string{"dir-only": "d", "straggler-b": "b", "straggler-a": "a"},
	}
	want := []string{"zeta", "mid", "alpha", "dir-only", "straggler-a", "straggler-b"}
	if got := contributorIDs(info); !slices.Equal(got, want) {
		t.Errorf("contributors %v, want %v", got, want)
	}
}
