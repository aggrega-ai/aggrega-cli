// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package entitysynth_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm/entitysynth"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The tests in this file drive the claim a provider makes that it sorts its
// render into components through the load gate and the entity generated from a
// guest's describe(), with real guests rather than hand-built descriptors.

// componentsGuest is a provider whose describe() claims components support.
func componentsGuest(t *testing.T) []byte {
	return guestBytes(t, "components-provider", "components-provider.wasm")
}

// componentsGuestClaim is the components guest's own contract as an entity
// authors it, with the components claim set as given.
func componentsGuestClaim(components bool) *wasm.ProviderContract {
	return &wasm.ProviderContract{
		InputKinds:       wasm.InputKinds{Sourced: true},
		BoundaryAssembly: wasm.BoundaryAssemblyNone,
		ReusableInstance: true,
		Components:       components,
	}
}

// TestAComponentsClaimLoadsAndTheGeneratedEntityCarriesIt loads the components
// guest against an entity making the same claim, then generates the Plugin entity
// from the guest's describe() and reads the claim back at
// spec.provider.contract.components.
func TestAComponentsClaimLoadsAndTheGeneratedEntityCarriesIt(t *testing.T) {
	const identity = "provider/components-example:1.0.0"
	desc, err := load(t, identity, componentsGuest(t), componentsGuestClaim(true))
	if err != nil {
		t.Fatalf("a guest whose entity makes the claim it declares must load: %v", err)
	}
	if desc.Contract == nil || !desc.Contract.Components {
		t.Fatalf("the loaded descriptor does not carry the components claim: %+v", desc.Contract)
	}

	overlay := types.Plugin{Metadata: types.PluginMetadata{Name: "components-example"}}
	entity, err := entitysynth.MergeForPublish(desc, "", nil, overlay, identity)
	if err != nil {
		t.Fatalf("generate the entity: %v", err)
	}
	raw, err := json.Marshal(entity.Spec.Provider.Contract)
	if err != nil {
		t.Fatalf("marshal the generated contract: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("read the generated contract back: %v", err)
	}
	if fields["components"] != true {
		t.Errorf("the serialized entity contract does not carry components: true: %s", raw)
	}
}

// TestTheLoadRefusesADisagreeingComponentsClaim drives both disagreeing cells
// through the load gate, each with the guest that makes the opposite claim.
func TestTheLoadRefusesADisagreeingComponentsClaim(t *testing.T) {
	declining := decliningGuestClaim(false)
	declining.Components = true
	cases := []struct {
		name     string
		identity string
		bytes    func(*testing.T) []byte
		claim    *wasm.ProviderContract
		claimed  bool
	}{
		{
			name:     "an entity not claiming support its guest declares",
			identity: "provider/components-example:1.0.0",
			bytes:    componentsGuest,
			claim:    componentsGuestClaim(false),
			claimed:  false,
		},
		{
			name:     "an entity claiming support its guest does not declare",
			identity: "provider/nonconforming:1.0.0",
			bytes:    decliningGuest,
			claim:    declining,
			claimed:  true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := load(t, c.identity, c.bytes(t), c.claim)
			if !errors.Is(err, wasm.ErrWasmContractMismatch()) {
				t.Fatalf("load = %v; want the contract-mismatch refusal", err)
			}
			var mismatch *wasm.ContractClaimMismatch
			if !errors.As(err, &mismatch) {
				t.Fatalf("the refusal carries no claim mismatch: %v", err)
			}
			// The guest reports the opposite of what each entity claims.
			want := wasm.ContractClaimMismatch{
				Entity: c.identity, Field: "components", Claimed: c.claimed, Reported: !c.claimed,
			}
			if *mismatch != want {
				t.Errorf("mismatch = %+v, want %+v", *mismatch, want)
			}
		})
	}
}

// TestAContractWithOnlyAComponentsClaimIsNotAnAbsentContract holds the
// describe() side's and the entity side's answer to "does this provider author a
// contract" to the components claim, and the generated entity keeps it.
func TestAContractWithOnlyAComponentsClaimIsNotAnAbsentContract(t *testing.T) {
	if entitysynth.IsZeroContract(wasm.ProviderContract{Components: true}) {
		t.Error("a describe() contract claiming only components support reads as absent")
	}
	if (types.ProviderContract{Components: true}).IsZero() {
		t.Error("an entity contract claiming only components support reads as absent")
	}

	desc := wasm.PluginDescriptor{
		AbiVersion: wasm.ABIVersion,
		PluginType: string(wasm.PluginTypeProvider),
		Exports:    []wasm.PluginExport{{Name: "render_node"}},
		Contract:   &wasm.ProviderContract{Components: true},
		Metadata:   &wasm.PluginDescriptorMeta{Version: "1.0.0"},
	}
	overlay := types.Plugin{Metadata: types.PluginMetadata{Name: "components-only"}}
	entity, err := entitysynth.MergeForPublish(desc, "", nil, overlay, "provider/components-only:1.0.0")
	if err != nil {
		t.Fatalf("generate the entity: %v", err)
	}
	if !entity.Spec.Provider.Contract.Components {
		t.Errorf("the generated entity dropped a contract whose only claim is components support: %+v", entity.Spec.Provider.Contract)
	}
}
