// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package enginefactory_test

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer/enginefactory"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestProviderVersionMatchesGuestSelfReport proves the provider-version stamp is
// the version the embedded guest reports for itself: the Plugin entity fronting
// the guest carries a different metadata.version than the guest's describe()
// descriptor, and the resolver reports the descriptor's.
func TestProviderVersionMatchesGuestSelfReport(t *testing.T) {
	const guestReported = "9.9.9-guest"
	restore := embedded.SeedDescriptorForTest("provider/stamptest",
		[]byte(`{"abi_version":"v1beta1","plugin_type":"provider","exports":[],"metadata":{"version":"`+guestReported+`"}}`))
	defer restore()

	lookup := resolver.CatalogLookup{
		ProviderPlugin: func(string) (types.Plugin, bool, error) {
			return types.Plugin{
				APIVersion: "aggrega.ai/v1beta1",
				Kind:       "Plugin",
				Metadata:   types.PluginMetadata{Name: "stamptest", Version: "0.0.1", PluginType: "provider"},
				Spec: types.PluginSpec{
					AbiVersion: "v1beta1",
					Provider:   types.PluginProvider{Capabilities: []string{"stamptest"}},
					Exports:    []types.PluginExport{{Name: "render_node"}},
				},
			}, true, nil
		},
	}
	_, versionResolver, _ := enginefactory.NewHybrid(lookup, pluginpath.Lookup(nil), &wasm.Loader{})

	if got := versionResolver("stamptest"); got != guestReported {
		t.Fatalf("versionResolver(\"stamptest\") = %q, want %q (the guest's own describe() version, not the entity's 0.0.1)", got, guestReported)
	}
}
