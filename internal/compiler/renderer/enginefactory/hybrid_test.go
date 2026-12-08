// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package enginefactory_test

import (
	"strings"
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
	_, versionResolver, _ := enginefactory.NewHybrid(t.Context(), lookup, pluginpath.Lookup(nil), &wasm.Loader{})

	if got := versionResolver("stamptest"); got != guestReported {
		t.Fatalf("versionResolver(\"stamptest\") = %q, want %q (the guest's own describe() version, not the entity's 0.0.1)", got, guestReported)
	}
}

// stampLookup is a catalog lookup that serves one provider plugin whose entity
// version is entityVersion.
func stampLookup(entityVersion string) resolver.CatalogLookup {
	return resolver.CatalogLookup{
		ProviderPlugin: func(string) (types.Plugin, bool, error) {
			return types.Plugin{
				APIVersion: "aggrega.ai/v1beta1",
				Kind:       "Plugin",
				Metadata:   types.PluginMetadata{Name: "stamptest", Version: entityVersion, PluginType: "provider"},
				Spec: types.PluginSpec{
					AbiVersion: "v1beta1",
					Provider:   types.PluginProvider{Capabilities: []string{"stamptest"}},
					Exports:    []types.PluginExport{{Name: "render_node"}},
				},
			}, true, nil
		},
	}
}

// TestProviderVersionFallsBackToTheEntityOnlyWithoutADescriptor holds the one
// case the entity's version stands: no descriptor is embedded for the plugin.
func TestProviderVersionFallsBackToTheEntityOnlyWithoutADescriptor(t *testing.T) {
	_, versionResolver, _ := enginefactory.NewHybrid(t.Context(), stampLookup("0.0.7"), pluginpath.Lookup(nil), &wasm.Loader{})
	if got := versionResolver("stamptest"); got != "0.0.7" {
		t.Fatalf("versionResolver with no descriptor = %q, want the entity's 0.0.7", got)
	}
}

// TestProviderVersionPanicsOnAnInconsistentEmbeddedDescriptor holds that a
// malformed descriptor, and one without a version, never fall back to the
// entity's version: each panics with a message naming the plugin coordinate.
func TestProviderVersionPanicsOnAnInconsistentEmbeddedDescriptor(t *testing.T) {
	cases := map[string]struct{ descriptor, want string }{
		"malformed":       {`{"abi_version":`, "does not parse"},
		"empty version":   {`{"abi_version":"v1beta1","plugin_type":"provider","exports":[],"metadata":{"version":""}}`, "has no version"},
		"absent metadata": {`{"abi_version":"v1beta1","plugin_type":"provider","exports":[]}`, "has no version"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			restore := embedded.SeedDescriptorForTest("provider/stamptest", []byte(tc.descriptor))
			defer restore()
			_, versionResolver, _ := enginefactory.NewHybrid(t.Context(), stampLookup("0.0.7"), pluginpath.Lookup(nil), &wasm.Loader{})
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("resolver returned instead of panicking on an inconsistent embedded descriptor")
				}
				msg, _ := r.(string)
				if !strings.Contains(msg, "provider/stamptest") || !strings.Contains(msg, tc.want) {
					t.Fatalf("panic %q does not name provider/stamptest and %q", msg, tc.want)
				}
			}()
			versionResolver("stamptest")
		})
	}
}
