// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestExportedComponentConnectionProvidesKeys reads what a connection may read
// off one Component: the whole of its contract, the keys one exported component
// lists, none where its list is empty, or every key again where it has no list.
func TestExportedComponentConnectionProvidesKeys(t *testing.T) {
	t.Parallel()

	var suite types.Component
	if err := yaml.Unmarshal([]byte(`
spec:
  exportedComponents:
    api: { provides: [port, host] }
    everything: {}
    worker: { provides: [] }
  schema:
    provides:
      protocol: { type: string }
      host: { type: string }
      port: { type: string }
`), &suite); err != nil {
		t.Fatalf("decode the Component: %v", err)
	}

	for _, tc := range []struct {
		exported string
		want     []string
	}{
		{exported: "", want: []string{"host", "port", "protocol"}},
		{exported: "api", want: []string{"host", "port"}},
		{exported: "everything", want: []string{"host", "port", "protocol"}},
		{exported: "worker"},
	} {
		if got := sortedKeysOf(ConnectionProvidesKeys(suite, tc.exported, nil)); !slices.Equal(got, tc.want) {
			t.Errorf("a connection to exported component %q reads %v; want %v", tc.exported, got, tc.want)
		}
	}
}
