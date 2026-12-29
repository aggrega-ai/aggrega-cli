// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasm

import (
	"errors"
	"strings"
	"testing"
)

// TestCrossCheckContract exercises the single contract check the load gate
// and the publish path share: an entity's authored capability claim against a
// plugin's self-reported describe() descriptor.
func TestCrossCheckContract(t *testing.T) {
	t.Parallel()

	desc := PluginDescriptor{
		AbiVersion: ABIVersion,
		PluginType: string(PluginTypePipelineStep),
		Exports: []PluginExport{
			{Name: "step", Operates: operatesPatch, Scope: ScopeOwn, Selector: "the plugin's own description"},
			{Name: "extra", Operates: operatesEmit, Scope: ScopeHost},
		},
	}

	cases := []struct {
		name      string
		claim     EntityContractClaim
		wantErr   bool
		wantField string // substring expected in the error message
	}{
		{
			name: "agreeing claim returns nil",
			claim: EntityContractClaim{Exports: []EntityExportClaim{
				{Name: "step", Operates: operatesPatch, Scope: ScopeOwn},
			}},
		},
		{
			name: "claim omitting an export the descriptor declares returns nil (entity-claim subset of describe)",
			claim: EntityContractClaim{Exports: []EntityExportClaim{
				{Name: "step", Operates: operatesPatch, Scope: ScopeOwn},
			}},
		},
		{
			name: "selector-only difference does not halt",
			claim: EntityContractClaim{Exports: []EntityExportClaim{
				// No selector field on the claim at all; the descriptor carries
				// one. Selector is excluded from the cross-check.
				{Name: "step", Operates: operatesPatch, Scope: ScopeOwn},
			}},
		},
		{
			name: "operates disagrees halts",
			claim: EntityContractClaim{Exports: []EntityExportClaim{
				{Name: "step", Operates: operatesEmit, Scope: ScopeOwn},
			}},
			wantErr:   true,
			wantField: "operates",
		},
		{
			name: "scope disagrees halts",
			claim: EntityContractClaim{Exports: []EntityExportClaim{
				{Name: "step", Operates: operatesPatch, Scope: ScopeHost},
			}},
			wantErr:   true,
			wantField: "scope",
		},
		{
			name: "claimed export absent from describe halts",
			claim: EntityContractClaim{Exports: []EntityExportClaim{
				{Name: "does_not_exist", Operates: operatesPatch, Scope: ScopeOwn},
			}},
			wantErr:   true,
			wantField: "does not declare",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := CrossCheckContract("frp/patch:1.0.0", tc.claim, desc)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("expected nil, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !errors.Is(err, ErrWasmContractMismatch()) {
				t.Fatalf("error does not wrap ErrWasmContractMismatch: %v", err)
			}
			if !strings.Contains(err.Error(), "frp/patch:1.0.0") {
				t.Errorf("error should name the entity identity; got: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantField) {
				t.Errorf("error should mention %q; got: %v", tc.wantField, err)
			}
		})
	}
}

// TestCrossCheckContract_PluginLevel exercises the plugin-level
// capabilities comparison: an authored capabilities claim is checked
// field-by-field against the descriptor's self-report, and a nil claim skips
// the plugin-level comparison entirely.
func TestCrossCheckContract_PluginLevel(t *testing.T) {
	t.Parallel()

	desc := PluginDescriptor{
		AbiVersion: ABIVersion,
		PluginType: string(PluginTypeProvider),
		Exports:    []PluginExport{{Name: "render_node"}},
		Contract: &ProviderContract{
			InputKinds:         InputKinds{Sourced: true, Synthesized: false, ArtifactsStandalone: false},
			BoundaryAssembly:   BoundaryAssemblyNest,
			ArtifactDelimiters: &ArtifactDelimiters{Left: "[[", Right: "]]"},
		},
	}

	cases := []struct {
		name      string
		caps      *ProviderContract
		wantErr   bool
		wantField string
	}{
		{
			name: "agreeing plugin-level claim returns nil",
			caps: &ProviderContract{
				InputKinds:         InputKinds{Sourced: true},
				BoundaryAssembly:   BoundaryAssemblyNest,
				ArtifactDelimiters: &ArtifactDelimiters{Left: "[[", Right: "]]"},
			},
		},
		{
			name: "nil plugin-level claim skips the comparison",
			caps: nil,
		},
		{
			name: "input_kinds.synthesized disagrees halts",
			caps: &ProviderContract{
				InputKinds:         InputKinds{Sourced: true, Synthesized: true},
				BoundaryAssembly:   BoundaryAssemblyNest,
				ArtifactDelimiters: &ArtifactDelimiters{Left: "[[", Right: "]]"},
			},
			wantErr:   true,
			wantField: "input_kinds.synthesized",
		},
		{
			name: "boundary_assembly disagrees halts",
			caps: &ProviderContract{
				InputKinds:         InputKinds{Sourced: true},
				BoundaryAssembly:   BoundaryAssemblyMerge,
				ArtifactDelimiters: &ArtifactDelimiters{Left: "[[", Right: "]]"},
			},
			wantErr:   true,
			wantField: "boundary_assembly",
		},
		{
			name: "artifact_delimiters value disagrees halts",
			caps: &ProviderContract{
				InputKinds:         InputKinds{Sourced: true},
				BoundaryAssembly:   BoundaryAssemblyNest,
				ArtifactDelimiters: &ArtifactDelimiters{Left: "{{", Right: "}}"},
			},
			wantErr:   true,
			wantField: "artifact_delimiters",
		},
		{
			name: "artifact_delimiters presence disagrees halts",
			caps: &ProviderContract{
				InputKinds:       InputKinds{Sourced: true},
				BoundaryAssembly: BoundaryAssemblyNest,
			},
			wantErr:   true,
			wantField: "artifact_delimiters",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := CrossCheckContract("provider/helm-chart:1.0.0", EntityContractClaim{Contract: tc.caps}, desc)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("expected nil, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !errors.Is(err, ErrWasmContractMismatch()) {
				t.Fatalf("error does not wrap ErrWasmContractMismatch: %v", err)
			}
			if !strings.Contains(err.Error(), "provider/helm-chart:1.0.0") {
				t.Errorf("error should name the entity identity; got: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantField) {
				t.Errorf("error should mention %q; got: %v", tc.wantField, err)
			}
		})
	}
}

// TestCrossCheckContract_CrossBoundaryLinking exercises the cross-boundary
// linking arm of the plugin-level comparison: the entity's authored
// crossBoundaryLinking claim is checked against the descriptor's self-reported
// cross_boundary_linking flag, and a disagreement in either direction halts.
func TestCrossCheckContract_CrossBoundaryLinking(t *testing.T) {
	t.Parallel()

	// A descriptor that advertises cross-boundary linking exports both link
	// exports and reports the flag; the crosscheck compares the flag directly.
	linkingDesc := PluginDescriptor{
		AbiVersion: ABIVersion,
		PluginType: string(PluginTypeProvider),
		Exports: []PluginExport{
			{Name: "render_node"},
			{Name: LinkPublishExport.Name()},
			{Name: LinkResolveExport.Name()},
		},
		Contract: &ProviderContract{
			InputKinds:           InputKinds{Sourced: true},
			BoundaryAssembly:     BoundaryAssemblyMerge,
			CrossBoundaryLinking: true,
		},
	}
	// A descriptor that wires no cross-boundary edges reports the flag false.
	nonLinkingDesc := PluginDescriptor{
		AbiVersion: ABIVersion,
		PluginType: string(PluginTypeProvider),
		Exports:    []PluginExport{{Name: "render_node"}},
		Contract: &ProviderContract{
			InputKinds:       InputKinds{Sourced: true},
			BoundaryAssembly: BoundaryAssemblyMerge,
		},
	}

	cases := []struct {
		name      string
		desc      PluginDescriptor
		caps      *ProviderContract
		wantErr   bool
		wantField string
	}{
		{
			name: "entity claims linking, descriptor advertises it: match",
			desc: linkingDesc,
			caps: &ProviderContract{
				InputKinds:           InputKinds{Sourced: true},
				BoundaryAssembly:     BoundaryAssemblyMerge,
				CrossBoundaryLinking: true,
			},
		},
		{
			name: "entity claims linking, descriptor does not advertise it: halt",
			desc: nonLinkingDesc,
			caps: &ProviderContract{
				InputKinds:           InputKinds{Sourced: true},
				BoundaryAssembly:     BoundaryAssemblyMerge,
				CrossBoundaryLinking: true,
			},
			wantErr:   true,
			wantField: "cross_boundary_linking",
		},
		{
			name: "descriptor advertises linking, entity does not claim it: halt",
			desc: linkingDesc,
			caps: &ProviderContract{
				InputKinds:       InputKinds{Sourced: true},
				BoundaryAssembly: BoundaryAssemblyMerge,
			},
			wantErr:   true,
			wantField: "cross_boundary_linking",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := CrossCheckContract("provider/cfn-renderer:1.0.0", EntityContractClaim{Contract: tc.caps}, tc.desc)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("expected nil, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !errors.Is(err, ErrWasmContractMismatch()) {
				t.Fatalf("error does not wrap ErrWasmContractMismatch: %v", err)
			}
			if !strings.Contains(err.Error(), "provider/cfn-renderer:1.0.0") {
				t.Errorf("error should name the entity identity; got: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantField) {
				t.Errorf("error should mention %q; got: %v", tc.wantField, err)
			}
		})
	}
}

// TestCrossCheckContract_Omits exercises the omit-entries arm of the
// plugin-level comparison over all four cells of its two axes — whether the
// entity claims support and whether the descriptor reports it. The two agreeing
// cells load; each disagreeing cell halts naming the field, so an entity can
// neither promise support its plugin lacks nor hide support its plugin declares.
func TestCrossCheckContract_Omits(t *testing.T) {
	t.Parallel()

	descriptor := func(omits bool) PluginDescriptor {
		return PluginDescriptor{
			AbiVersion: ABIVersion,
			PluginType: string(PluginTypeProvider),
			Exports:    []PluginExport{{Name: "render_node"}},
			Contract: &ProviderContract{
				InputKinds:       InputKinds{Sourced: true},
				BoundaryAssembly: BoundaryAssemblyNone,
				Omits:            omits,
			},
		}
	}
	claim := func(omits bool) *ProviderContract {
		return &ProviderContract{
			InputKinds:       InputKinds{Sourced: true},
			BoundaryAssembly: BoundaryAssemblyNone,
			Omits:            omits,
		}
	}

	cases := []struct {
		name    string
		entity  bool
		guest   bool
		wantErr bool
	}{
		{name: "both claim support: match", entity: true, guest: true},
		{name: "neither claims support: match", entity: false, guest: false},
		{name: "entity claims support the descriptor does not report: halt", entity: true, guest: false, wantErr: true},
		{name: "descriptor reports support the entity does not claim: halt", entity: false, guest: true, wantErr: true},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := CrossCheckContract("provider/omits-renderer:1.0.0", EntityContractClaim{Contract: claim(tc.entity)}, descriptor(tc.guest))
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("expected nil, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !errors.Is(err, ErrWasmContractMismatch()) {
				t.Fatalf("error does not wrap ErrWasmContractMismatch: %v", err)
			}
			if !strings.Contains(err.Error(), "provider/omits-renderer:1.0.0") {
				t.Errorf("error should name the entity identity; got: %v", err)
			}
			if !strings.Contains(err.Error(), "declares omits") {
				t.Errorf("error should name the omits field; got: %v", err)
			}
		})
	}
}

// TestCrossCheckContract_BoundaryArtifacts exercises the shared-files arm of the
// plugin-level comparison over all four cells of its two axes — whether the
// entity claims the plugin accepts the files a Recipe contributes to its
// boundary's shared output, and whether the descriptor reports it. The two
// agreeing cells load; each disagreeing cell halts naming the field. The guest's
// omit-entries claim is set opposite to the shared-files claim in every cell and
// the entity always agrees with it, so an arm comparing the omit-entries field in
// place of this one would load both disagreeing cells.
func TestCrossCheckContract_BoundaryArtifacts(t *testing.T) {
	t.Parallel()

	descriptor := func(shared bool) PluginDescriptor {
		return PluginDescriptor{
			AbiVersion: ABIVersion,
			PluginType: string(PluginTypeProvider),
			Exports:    []PluginExport{{Name: "render_node"}},
			Contract: &ProviderContract{
				InputKinds:        InputKinds{ArtifactsStandalone: true},
				BoundaryAssembly:  BoundaryAssemblyNest,
				Omits:             !shared,
				BoundaryArtifacts: shared,
			},
		}
	}
	claim := func(shared, omits bool) *ProviderContract {
		return &ProviderContract{
			InputKinds:        InputKinds{ArtifactsStandalone: true},
			BoundaryAssembly:  BoundaryAssemblyNest,
			Omits:             omits,
			BoundaryArtifacts: shared,
		}
	}

	cases := []struct {
		name    string
		entity  bool
		guest   bool
		wantErr bool
	}{
		{name: "both claim the files: match", entity: true, guest: true},
		{name: "neither claims the files: match", entity: false, guest: false},
		{name: "entity claims the files the descriptor does not report: halt", entity: true, guest: false, wantErr: true},
		{name: "descriptor reports the files the entity does not claim: halt", entity: false, guest: true, wantErr: true},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// The omits claim always agrees with the guest's, so the only field that
			// can disagree is the one under test.
			err := CrossCheckContract("provider/shared-files-renderer:1.0.0",
				EntityContractClaim{Contract: claim(tc.entity, !tc.guest)}, descriptor(tc.guest))
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("expected nil, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !errors.Is(err, ErrWasmContractMismatch()) {
				t.Fatalf("error does not wrap ErrWasmContractMismatch: %v", err)
			}
			if !strings.Contains(err.Error(), "provider/shared-files-renderer:1.0.0") {
				t.Errorf("error should name the entity identity; got: %v", err)
			}
			if !strings.Contains(err.Error(), "declares boundary_artifacts") {
				t.Errorf("error should name the boundary_artifacts field; got: %v", err)
			}
		})
	}
}

// TestCrossCheckContract_ComponentsClaim exercises the components arm of the
// plugin-level comparison over all four cells of its two axes. The omit-entries
// and shared-files claims are set opposite to the components claim on the guest
// and the entity agrees with both, so an arm comparing either of them in place of
// this one would load both disagreeing cells.
func TestCrossCheckContract_ComponentsClaim(t *testing.T) {
	t.Parallel()

	contract := func(components, others bool) *ProviderContract {
		return &ProviderContract{
			InputKinds:        InputKinds{Sourced: true},
			BoundaryAssembly:  BoundaryAssemblyNone,
			Omits:             others,
			Components:        components,
			BoundaryArtifacts: others,
		}
	}

	cases := []struct {
		name    string
		entity  bool
		guest   bool
		wantErr bool
	}{
		{name: "both claim components: match", entity: true, guest: true},
		{name: "neither claims components: match", entity: false, guest: false},
		{name: "entity claims components the descriptor does not report: halt", entity: true, guest: false, wantErr: true},
		{name: "descriptor reports components the entity does not claim: halt", entity: false, guest: true, wantErr: true},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			desc := PluginDescriptor{
				AbiVersion: ABIVersion,
				PluginType: string(PluginTypeProvider),
				Exports:    []PluginExport{{Name: "render_node"}},
				Contract:   contract(tc.guest, !tc.guest),
			}
			err := CrossCheckContract("provider/sorting-renderer:1.0.0",
				EntityContractClaim{Contract: contract(tc.entity, !tc.guest)}, desc)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("expected nil, got %v", err)
				}
				return
			}
			if !errors.Is(err, ErrWasmContractMismatch()) {
				t.Fatalf("error does not wrap ErrWasmContractMismatch: %v", err)
			}
			var mismatch *ContractClaimMismatch
			if !errors.As(err, &mismatch) {
				t.Fatalf("error carries no claim mismatch: %v", err)
			}
			want := ContractClaimMismatch{
				Entity: "provider/sorting-renderer:1.0.0", Field: "components",
				Claimed: tc.entity, Reported: tc.guest,
			}
			if *mismatch != want {
				t.Errorf("mismatch = %+v, want %+v", *mismatch, want)
			}
		})
	}
}

// TestCrossCheckContract_EmptyClaim proves an entity with no authored
// exports declares no claim and never halts, regardless of what the plugin
// reports.
func TestCrossCheckContract_EmptyClaim(t *testing.T) {
	t.Parallel()
	desc := PluginDescriptor{
		AbiVersion: ABIVersion,
		PluginType: string(PluginTypePipelineStep),
		Exports:    []PluginExport{{Name: "step", Operates: operatesPatch, Scope: ScopeOwn}},
	}
	if err := CrossCheckContract("frp/patch:1.0.0", EntityContractClaim{}, desc); err != nil {
		t.Fatalf("empty claim should not halt; got %v", err)
	}
}

// TestInputKindsCrossCheckCoversEveryField holds the input-kind comparison to
// every bool field of the struct it is given, so a kind added later is compared
// without an edit to the cross-check.
func TestInputKindsCrossCheckCoversEveryField(t *testing.T) {
	type fourKinds struct {
		A bool `json:"a"`
		B bool `json:"b"`
		C bool `json:"c"`
		D bool `json:"fourth_kind"`
	}
	err := crossCheckInputKinds("catalog/p", fourKinds{A: true, D: false}, fourKinds{A: true, D: true})
	if err == nil {
		t.Fatal("a disagreement on the fourth field passed the cross-check")
	}
	if !errors.Is(err, ErrWasmContractMismatch()) {
		t.Errorf("error does not wrap ErrWasmContractMismatch: %v", err)
	}
	if !strings.Contains(err.Error(), "input_kinds.fourth_kind") {
		t.Errorf("error does not name the fourth field: %v", err)
	}
	if err := crossCheckInputKinds("catalog/p", fourKinds{A: true, D: true}, fourKinds{A: true, D: true}); err != nil {
		t.Errorf("agreeing kinds were refused: %v", err)
	}
}

// TestInputKindsCrossCheckRefusesAFieldItCannotRead holds a struct whose field is
// not a bool, is embedded, or is omitted from the json encoding to a refusal, so
// a later input kind of another shape cannot pass the comparison unchecked.
func TestInputKindsCrossCheckRefusesAFieldItCannotRead(t *testing.T) {
	type inner struct {
		X bool `json:"x"`
	}
	cases := map[string]any{
		"non-bool field": struct {
			A bool   `json:"a"`
			N string `json:"n"`
		}{},
		"embedded struct": struct {
			A bool `json:"a"`
			inner
		}{},
		"json dash": struct {
			A bool `json:"a"`
			H bool `json:"-"`
		}{},
	}
	for name, v := range cases {
		t.Run(name, func(t *testing.T) {
			err := crossCheckInputKinds("catalog/p", v, v)
			if err == nil {
				t.Fatal("an unreadable field passed the cross-check")
			}
			if !errors.Is(err, ErrWasmContractMismatch()) {
				t.Errorf("error does not wrap ErrWasmContractMismatch: %v", err)
			}
		})
	}
}

// TestCrossCheckNamesTheDisagreeingInputKind keeps the load-time diagnostic for
// each declared input kind in its json-name form.
func TestCrossCheckNamesTheDisagreeingInputKind(t *testing.T) {
	cases := []struct {
		field string
		want  InputKinds
	}{
		{"input_kinds.sourced", InputKinds{Sourced: true}},
		{"input_kinds.synthesized", InputKinds{Synthesized: true}},
		{"input_kinds.artifacts_standalone", InputKinds{ArtifactsStandalone: true}},
	}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			err := crossCheckProviderContract("catalog/p", ProviderContract{InputKinds: tc.want}, ProviderContract{})
			if err == nil {
				t.Fatal("disagreement passed")
			}
			if !errors.Is(err, ErrWasmContractMismatch()) {
				t.Errorf("error does not wrap ErrWasmContractMismatch: %v", err)
			}
			wantMsg := "entity \"catalog/p\" declares " + tc.field + " true but the plugin's describe() reports false"
			if !strings.Contains(err.Error(), wantMsg) {
				t.Errorf("message = %q, want it to contain %q", err.Error(), wantMsg)
			}
		})
	}
}
