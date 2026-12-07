// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pluginops

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
)

// TestInputKindsListIsFixedOrderAndKeepsTheShippedStandaloneValue pins the
// value `plugin list` reports for every combination of claims: the first two
// kinds read the shared words, the third keeps the value the JSON shipped with.
func TestInputKindsListIsFixedOrderAndKeepsTheShippedStandaloneValue(t *testing.T) {
	for _, tc := range []struct {
		kinds wasm.InputKinds
		want  []string
	}{
		{wasm.InputKinds{}, nil},
		{wasm.InputKinds{Sourced: true}, []string{"sourced"}},
		{wasm.InputKinds{Synthesized: true}, []string{"synthesized"}},
		{wasm.InputKinds{ArtifactsStandalone: true}, []string{"artifacts-standalone"}},
		{wasm.InputKinds{Sourced: true, Synthesized: true, ArtifactsStandalone: true},
			[]string{"sourced", "synthesized", "artifacts-standalone"}},
	} {
		if got := InputKindsList(tc.kinds); !slices.Equal(got, tc.want) {
			t.Errorf("InputKindsList(%+v) = %v, want %v", tc.kinds, got, tc.want)
		}
	}
}
