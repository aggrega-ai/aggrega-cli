// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pluginops"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
)

// TestPluginListCarriesTheSharedInputKindsValue pins that the MCP listing
// reports a descriptor's input kinds as the value the command-line listing's
// twin test pins for the same descriptor.
func TestPluginListCarriesTheSharedInputKindsValue(t *testing.T) {
	entry := pluginEntry("embedded", pluginops.ListedPlugin{
		Descriptor: wasm.PluginDescriptor{
			Contract: &wasm.ProviderContract{InputKinds: wasm.InputKinds{
				Sourced: true, Synthesized: true, ArtifactsStandalone: true,
			}},
		},
	}, false)
	want := []string{"sourced", "synthesized", "artifacts-only", "artifacts-standalone"}
	if !slices.Equal(entry.InputKinds, want) {
		t.Errorf("inputKinds = %v, want %v", entry.InputKinds, want)
	}
}
