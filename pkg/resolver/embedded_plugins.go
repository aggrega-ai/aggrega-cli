// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// embeddedPluginCache holds the parsed embedded Plugin entities, assembled once
// from the binary's embedded entity set. The embedded set is process-global (it
// is baked into the binary), so it is parsed a single time and shared across
// every Catalog view rather than re-parsed per resolution.
var embeddedPluginCache struct {
	once    sync.Once
	plugins []types.Plugin
	coords  map[string]struct{}
}

// EmbeddedPluginEntities returns the parsed embedded Plugin entities and the set
// of coordinates they occupy. The entities are the complete generated catalog
// entities (machine-derived describe() contract merged with the authored
// overlay, runtime block included) embedded beside each guest. The slice is in
// sorted-URI order (embedded.EntityURIs is sorted), so any consumer that folds
// it into a resolution set stays deterministic.
//
// A light binary embeds no entities, so both returns are empty and every caller
// degrades to the catalog/registry tiers with no behavior change. A malformed
// embedded entity — a build-of-binary defect — is skipped rather than aborting:
// the missing coordinate then surfaces loudly at the point of use (a provider
// that cannot be routed halts with the unknown-provider diagnostic) rather than
// panicking deep in resolution.
func EmbeddedPluginEntities() ([]types.Plugin, map[string]struct{}) {
	embeddedPluginCache.once.Do(func() {
		embeddedPluginCache.coords = map[string]struct{}{}
		for _, uri := range embedded.EntityURIs() {
			raw, ok := embedded.LookupEntity(uri)
			if !ok {
				continue
			}
			var p types.Plugin
			if err := yaml.Unmarshal(raw, &p); err != nil {
				continue
			}
			embeddedPluginCache.plugins = append(embeddedPluginCache.plugins, p)
			embeddedPluginCache.coords[p.Coordinate()] = struct{}{}
		}
	})
	return embeddedPluginCache.plugins, embeddedPluginCache.coords
}

// LoadedPluginClaim returns the claim the module that serves entity is held to when
// it is loaded: the claim of the entity describing that module.
//
// A module the binary carries serves every reference to its identity, whatever
// version of the entity a catalog directory or the content cache holds, and the
// binary carries the entity describing it. That one's claim is returned: an entity
// of another version describes the module published with it, and says nothing of
// this one. For any other module, one the binary carries the entity of and not the
// module included, it is entity's own claim.
//
// A surface that compares a module against the entity it is given for it, such as
// a publication, reads PluginContractClaim instead.
func LoadedPluginClaim(entity types.Plugin) *pluginpath.PluginContractClaim {
	if _, carried := embedded.Lookup(entity.ArtifactReference()); !carried {
		return PluginContractClaim(entity)
	}
	embeds, _ := EmbeddedPluginEntities()
	for _, own := range embeds {
		if own.Coordinate() == entity.Coordinate() {
			return PluginContractClaim(own)
		}
	}
	return PluginContractClaim(entity)
}
