// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pluginops"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
)

// TestPluginListCarriesTheSharedInputKindsValue pins that the command-line
// listing reports a descriptor's input kinds as the value the MCP listing's twin
// test pins for the same descriptor.
func TestPluginListCarriesTheSharedInputKindsValue(t *testing.T) {
	doc := pluginEntryToDoc(pluginops.ListedPlugin{
		Descriptor: wasm.PluginDescriptor{
			Contract: &wasm.ProviderContract{InputKinds: wasm.InputKinds{
				Sourced: true, Synthesized: true, ArtifactsStandalone: true,
			}},
		},
	})
	want := []string{"sourced", "synthesized", "artifacts-only", "artifacts-standalone"}
	if !slices.Equal(doc.InputKinds, want) {
		t.Errorf("inputKinds = %v, want %v", doc.InputKinds, want)
	}
}
