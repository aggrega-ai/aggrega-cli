// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import "testing"

// TestInitContainerNameFallsBackToIndex proves an authored init container name is
// kept as written and an unnamed positional entry takes init-<index>, where the
// index is its position in the list.
func TestInitContainerNameFallsBackToIndex(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		index int
		want  string
	}{
		{"", 2, "init-2"},
		{"wait", 2, "wait"},
	}
	for _, tc := range cases {
		if got := InitContainerName(tc.name, tc.index); got != tc.want {
			t.Errorf("InitContainerName(%q, %d) = %q, want %q", tc.name, tc.index, got, tc.want)
		}
	}
}
