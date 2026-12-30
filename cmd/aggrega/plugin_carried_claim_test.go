// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/embeddedentities"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestResolvePluginURI_CarriedModuleOverAnOlderCatalogEntity proves that a catalog
// entity older than the plugin the binary carries makes no claim about it: the
// listing resolves the reference to the carried module, held to the claim the
// binary's own entity makes, and so loads it instead of reporting a disagreement
// between two versions.
func TestResolvePluginURI_CarriedModuleOverAnOlderCatalogEntity(t *testing.T) {
	embeddedentities.Require(t)
	const uri = "provider/helm"

	var own types.Plugin
	embeds, _ := resolver.EmbeddedPluginEntities()
	for _, p := range embeds {
		if p.Coordinate() == uri {
			own = p
		}
	}
	if !own.Spec.Provider.Contract.Components {
		t.Fatalf("the entity the binary carries for %s does not claim components, so an entity leaving the claim out differs in nothing", uri)
	}
	older := own
	older.Metadata.Version = "0.0.1"
	older.Spec.Provider.Contract.Components = false

	resolved, err := resolvePluginURI(uri, pluginResolutionInputs{
		pluginByURI: func(string) (types.Plugin, bool) { return older, true },
	})
	if err != nil {
		t.Fatalf("resolvePluginURI: %v", err)
	}
	if resolved.Tier != pluginpath.TierEmbed {
		t.Fatalf("tier = %q; want the module the binary carries", resolved.Tier)
	}
	if resolved.Contract == nil || resolved.Contract.Contract == nil || !resolved.Contract.Contract.Components {
		t.Errorf("claim = %+v; want the one the binary's own entity makes, which claims components", resolved.Contract)
	}
}
