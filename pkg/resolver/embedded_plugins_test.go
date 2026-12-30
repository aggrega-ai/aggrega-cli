// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/embeddedentities"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestLoadedPluginClaim_CarriedModuleIsHeldToTheBinarysEntity proves which entity a
// module is held to at load. A module the binary carries serves its identity at any
// version, so an entity of another version — here one recording none of the claims
// the carried module reports — contributes nothing: the claim is that of the entity
// the binary carries. A module the binary does not carry is held to the entity
// given, where the binary carries an entity of its identity too.
func TestLoadedPluginClaim_CarriedModuleIsHeldToTheBinarysEntity(t *testing.T) {
	t.Parallel()
	embeddedentities.Require(t)

	embeds, _ := EmbeddedPluginEntities()
	compared := 0
	for _, own := range embeds {
		want := PluginContractClaim(own)
		if _, carried := embedded.Lookup(own.ArtifactReference()); !carried {
			other := own
			other.Metadata.Version = "0.0.1"
			other.Spec.Exports = []types.PluginExport{{Name: "another-version", Operates: "emit", Scope: "own"}}
			if got, want := LoadedPluginClaim(other), PluginContractClaim(other); !reflect.DeepEqual(got, want) {
				t.Errorf("%s, whose module the binary does not carry: claim = %+v; want the given entity's %+v", own.Coordinate(), got, want)
			}
			continue
		}
		if want == nil || want.Contract == nil {
			continue
		}
		compared++
		older := own
		older.Metadata.Version = "0.0.1"
		older.Spec.Provider.Contract = types.ProviderContract{BoundaryAssembly: own.Spec.Provider.Contract.BoundaryAssembly}
		if reflect.DeepEqual(PluginContractClaim(older), want) {
			t.Fatalf("%s: the older entity makes the claim the binary's own makes, so the comparison below decides nothing", own.Coordinate())
		}
		if got := LoadedPluginClaim(older); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: an older entity's claim = %+v; want the binary's own %+v", own.Coordinate(), got, want)
		}

		elsewhere := older
		elsewhere.Metadata.Name = "not-carried-" + own.Metadata.Name
		if got, want := LoadedPluginClaim(elsewhere), PluginContractClaim(elsewhere); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: claim = %+v; want its own %+v", elsewhere.Coordinate(), got, want)
		}
	}
	if compared == 0 {
		t.Fatal("no provider entity the binary carries makes a contract claim, so nothing was compared")
	}
}
