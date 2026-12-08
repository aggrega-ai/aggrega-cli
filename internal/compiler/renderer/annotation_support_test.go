// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// annotationLookup builds a provider-Plugin lookup over one provider name whose
// support claim is the given entries, so a test states a claim the way a provider
// entity states it rather than restating a support table.
func annotationLookup(provider string, entries ...types.WellKnownAnnotation) func(string) (types.Plugin, bool, error) {
	return func(ref string) (types.Plugin, bool, error) {
		if ref != provider {
			return types.Plugin{}, false, nil
		}
		return types.Plugin{Spec: types.PluginSpec{
			Provider: types.PluginProvider{WellKnownAnnotations: entries},
		}}, true, nil
	}
}

func annotations(t *testing.T, kv ...string) types.OrderedMap[string] {
	t.Helper()
	var m types.OrderedMap[string]
	for i := 0; i+1 < len(kv); i += 2 {
		m.Set(kv[i], kv[i+1])
	}
	return m
}

func collect() (func(Diagnostic), *[]Diagnostic) {
	var got []Diagnostic
	return func(d Diagnostic) { got = append(got, d) }, &got
}

// TestWarnUnhonorableAnnotations_AdvisesOnUncoveredKey proves the advisory fires
// for a platform annotation the target's support claim does not cover on the
// node's input kind, names the key, the target and the input kind, carries the
// shared class code so the existing suppression flag covers it, and is attributed
// to the node and target.
func TestWarnUnhonorableAnnotations_AdvisesOnUncoveredKey(t *testing.T) {
	t.Parallel()
	sink, got := collect()
	// The claim covers the key on synthesized input only; the node is sourced.
	lookup := annotationLookup("helm", types.WellKnownAnnotation{
		Key:   "aggrega.ai/image-registry",
		Scope: []string{types.WellKnownAnnotationScopeSynthesized},
	})
	kinds := declaredNodeInputKinds(true, false, false)
	if len(kinds) != 1 {
		t.Fatalf("declaredNodeInputKinds(hasSource) = %+v; want the sourced kind alone", kinds)
	}

	warnUnhonorableAnnotations(nodeSubject("api"), "helm", "helm", kinds,
		annotations(t, "aggrega.ai/image-registry", "registry.example.com"), lookup, sink)

	if len(*got) != 1 {
		t.Fatalf("advisory count = %d, want 1: %+v", len(*got), *got)
	}
	d := (*got)[0]
	if d.Code != UnsupportedFieldCode {
		t.Errorf("code = %q, want the shared class code %q so one suppression flag covers it", d.Code, UnsupportedFieldCode)
	}
	if d.SourceRef != "" {
		t.Errorf("SourceRef = %q, want none: the host names the key in the message only", d.SourceRef)
	}
	for _, want := range []string{"aggrega.ai/image-registry", `"helm"`, "sourced"} {
		if !strings.Contains(d.Message, want) {
			t.Errorf("message %q does not name %s", d.Message, want)
		}
	}
	if d.Location == nil || d.Location.Instance != "api" || d.Location.Kind != "helm" {
		t.Errorf("advisory not attributed to node/target: %+v", d.Location)
	}
}

// TestWarnUnhonorableAnnotations_SubPrefixKeyNeverAdvises proves a sub-prefixed
// key is never considered: it is authored vocabulary the compiler passes through
// by design. The same call is repeated with the sub-prefix stripped, so the
// silence is shown to be a decision about the key rather than an inert check —
// a negative that could not fire would prove nothing.
func TestWarnUnhonorableAnnotations_SubPrefixKeyNeverAdvises(t *testing.T) {
	t.Parallel()
	// A provider that HAS declared a claim, covering one unrelated key: the
	// comparison is live and every other key is uncovered, so the only thing that
	// can keep a key silent here is the prefix test. A provider declaring nothing
	// would make the whole comparison stand down and the silence prove nothing.
	lookup := annotationLookup("helm", types.WellKnownAnnotation{
		Key: "aggrega.ai/image-registry", Scope: []string{types.WellKnownAnnotationScopeSynthesized}})
	sourced := declaredNodeInputKinds(true, false, false)

	sink, got := collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "helm", "helm", sourced, annotations(t,
		"compliance.aggrega.ai/data-class", "restricted",
		"component.aggrega.ai/type", "service",
		"acme.aggrega.ai/team", "payments",
	), lookup, sink)
	if len(*got) != 0 {
		t.Fatalf("sub-prefixed keys produced %d advisories, want 0: %+v", len(*got), *got)
	}

	// Calibration: the instrument fires on the bare-prefix spelling of the same
	// concept, so the zero above is the prefix rule and not a dead check.
	calibrationSink, calibration := collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "helm", "helm", sourced,
		annotations(t, "aggrega.ai/data-class", "restricted"), lookup, calibrationSink)
	if len(*calibration) != 1 {
		t.Fatalf("calibration: bare-prefix key produced %d advisories, want 1 — the check is inert, so the zero above proves nothing", len(*calibration))
	}
}

// TestWarnUnhonorableAnnotations_CoveringClaimsStaySilent proves the three shapes
// of claim that cover a key: the node's own input kind, the boundary scope (a key
// resolved once per boundary is honoured for every node beneath it, whatever each
// renders), and an entry with no scope (which makes no per-path claim to
// contradict).
func TestWarnUnhonorableAnnotations_CoveringClaimsStaySilent(t *testing.T) {
	t.Parallel()
	sourced := declaredNodeInputKinds(true, false, false)
	for _, tc := range []struct {
		name  string
		entry types.WellKnownAnnotation
	}{
		{"the node's own input kind", types.WellKnownAnnotation{
			Key: "aggrega.ai/namespace", Scope: []string{types.WellKnownAnnotationScopeSourced}}},
		{"the boundary scope", types.WellKnownAnnotation{
			Key: "aggrega.ai/chart-name", Scope: []string{types.WellKnownAnnotationScopeBoundary}}},
		{"no scope at all", types.WellKnownAnnotation{Key: "aggrega.ai/namespace"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sink, got := collect()
			warnUnhonorableAnnotations(nodeSubject("api"), "helm-chart", "helm-chart", sourced,
				annotations(t, tc.entry.Key, "value"), annotationLookup("helm-chart", tc.entry), sink)
			if len(*got) != 0 {
				t.Fatalf("a claim covering the key produced %d advisories, want 0: %+v", len(*got), *got)
			}
		})
	}
}

// TestWarnUnhonorableAnnotations_PerNodeAndAuthorOrdered proves one authored key
// set produces one advisory per uncovered key, in the order the Release
// authored them, so the stream is byte-stable across runs of identical input.
func TestWarnUnhonorableAnnotations_PerNodeAndAuthorOrdered(t *testing.T) {
	t.Parallel()
	lookup := annotationLookup("helm-chart", types.WellKnownAnnotation{
		Key: "aggrega.ai/chart-name", Scope: []string{types.WellKnownAnnotationScopeBoundary}})
	sourced := declaredNodeInputKinds(true, false, false)

	sink, got := collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "helm-chart", "helm-chart", sourced, annotations(t,
		"aggrega.ai/service-account", "api-runner",
		"aggrega.ai/chart-name", "platform",
		"aggrega.ai/namespace", "prod",
		"aggrega.ai/image-registry", "registry.example.com",
	), lookup, sink)

	want := []string{"aggrega.ai/service-account", "aggrega.ai/namespace", "aggrega.ai/image-registry"}
	if len(*got) != len(want) {
		t.Fatalf("advisory count = %d, want %d: %+v", len(*got), len(want), *got)
	}
	for i, key := range want {
		if !strings.Contains((*got)[i].Message, "annotation "+key+" ") {
			t.Errorf("advisory %d = %q, want it to name %q — author order is not preserved", i, (*got)[i].Message, key)
		}
		if (*got)[i].SourceRef != "" {
			t.Errorf("advisory %d SourceRef = %q, want none", i, (*got)[i].SourceRef)
		}
	}
}

// TestWarnUnhonorableAnnotations_AbsentClaimStaysSilent proves the shape most
// easily got backwards: a provider that declares NO support claim is not the same
// as one whose claim omits the key. It has said nothing, so reporting a refusal
// would state a claim its author never made. The positive control is the same
// call against a provider that HAS declared a claim omitting the same key, which
// does advise — so this silence is the absent-claim rule and not an inert check.
func TestWarnUnhonorableAnnotations_AbsentClaimStaysSilent(t *testing.T) {
	t.Parallel()
	sourced := declaredNodeInputKinds(true, false, false)
	authored := annotations(t, "aggrega.ai/namespace", "prod")

	sink, got := collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "quiet", "quiet", sourced, authored,
		annotationLookup("quiet"), sink)
	if len(*got) != 0 {
		t.Errorf("a provider declaring no support claim advised %d times, want 0: %+v", len(*got), *got)
	}

	// Control: a declared claim that omits the same key does advise.
	controlSink, control := collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "declares", "declares", sourced, authored,
		annotationLookup("declares", types.WellKnownAnnotation{
			Key: "aggrega.ai/chart-name", Scope: []string{types.WellKnownAnnotationScopeBoundary}}), controlSink)
	if len(*control) != 1 {
		t.Fatalf("control: a declared claim omitting the key advised %d times, want 1 — the check is inert, so the silence above proves nothing", len(*control))
	}
}

// TestWarnUnhonorableAnnotations_DeclaresNoneAdvisesEveryKey proves a provider
// declaring that it reads no well-known annotation draws one advisory per
// authored bare-prefix key, in author order, naming every input kind the render
// declares — while a sub-prefixed key stays silent, because the prefix rule is
// unchanged by the declaration. The control renders the same node through a
// provider declaring nothing, which must stay silent: the declaration, not the
// node, is what makes the advisory fire.
func TestWarnUnhonorableAnnotations_DeclaresNoneAdvisesEveryKey(t *testing.T) {
	t.Parallel()
	declaresNone := func(ref string) (types.Plugin, bool, error) {
		if ref != "terraform" {
			return types.Plugin{}, false, nil
		}
		return types.Plugin{Spec: types.PluginSpec{
			Provider: types.PluginProvider{ReadsNoWellKnownAnnotations: true},
		}}, true, nil
	}
	kinds := declaredNodeInputKinds(true, false, true)
	authored := annotations(t,
		"aggrega.ai/namespace", "prod",
		"acme.aggrega.ai/team", "payments",
		"aggrega.ai/image-registry", "registry.example.com",
	)

	sink, got := collect()
	warnUnhonorableAnnotations(nodeSubject("db"), "terraform", "terraform", kinds, authored, declaresNone, sink)
	if len(*got) != 2 {
		t.Fatalf("advisory count = %d, want one per bare-prefix key (2): %+v", len(*got), *got)
	}
	for i, key := range []string{"aggrega.ai/namespace", "aggrega.ai/image-registry"} {
		d := (*got)[i]
		if !strings.Contains(d.Message, "annotation "+key+" ") {
			t.Errorf("advisory %d = %q, want it to name %q in author order", i, d.Message, key)
		}
		if d.SourceRef != "" {
			t.Errorf("advisory %d SourceRef = %q, want none", i, d.SourceRef)
		}
		if d.Code != UnsupportedFieldCode {
			t.Errorf("advisory %d code = %q, want %q", i, d.Code, UnsupportedFieldCode)
		}
		if !strings.Contains(d.Message, `"terraform"`) || !strings.Contains(d.Message, "sourced") {
			t.Errorf("advisory %d message %q does not name the target and the declared input kind", i, d.Message)
		}
	}

	// Control: the same node through a provider declaring nothing stays silent.
	controlSink, control := collect()
	warnUnhonorableAnnotations(nodeSubject("db"), "quiet", "quiet", kinds, authored, annotationLookup("quiet"), controlSink)
	if len(*control) != 0 {
		t.Fatalf("control: a provider declaring nothing advised %d times, want 0: %+v", len(*control), *control)
	}
}

// TestWarnUnhonorableAnnotations_NothingToCompareStaysSilent proves each shape
// that leaves nothing to compare emits nothing rather than guessing: no sink, no
// lookup, no resolving entity, no annotations, and a node declaring no input kind
// at all.
func TestWarnUnhonorableAnnotations_NothingToCompareStaysSilent(t *testing.T) {
	t.Parallel()
	// A provider with a real claim, so each silence below is the named condition
	// rather than the absent-claim rule covered by its own test.
	lookup := annotationLookup("helm", types.WellKnownAnnotation{
		Key: "aggrega.ai/chart-name", Scope: []string{types.WellKnownAnnotationScopeBoundary}})
	sourced := declaredNodeInputKinds(true, false, false)
	authored := annotations(t, "aggrega.ai/namespace", "prod")

	// No sink: the call must not panic.
	warnUnhonorableAnnotations(nodeSubject("api"), "helm", "helm", sourced, authored, lookup, nil)

	sink, got := collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "helm", "helm", sourced, authored, nil, sink)
	if len(*got) != 0 {
		t.Errorf("nil lookup emitted %d advisories, want 0", len(*got))
	}

	sink, got = collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "no-such-provider", "no-such-provider", sourced, authored, lookup, sink)
	if len(*got) != 0 {
		t.Errorf("unresolving provider emitted %d advisories, want 0", len(*got))
	}

	sink, got = collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "helm", "helm", sourced, types.OrderedMap[string]{}, lookup, sink)
	if len(*got) != 0 {
		t.Errorf("no annotations emitted %d advisories, want 0", len(*got))
	}

	noKinds := declaredNodeInputKinds(false, false, false)
	if len(noKinds) != 0 {
		t.Fatalf("declaredNodeInputKinds(none) = %+v; a node declaring no input declares no kind", noKinds)
	}
	sink, got = collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "helm", "helm", noKinds, authored, lookup, sink)
	if len(*got) != 0 {
		t.Errorf("node declaring no input kind emitted %d advisories, want 0", len(*got))
	}
}

// TestWarnUnhonorableAnnotations_MultiKindNodeAsksAboutEveryDeclaredKind is the
// acceptance for the whole shape of this advisory on a node that declares more
// than one input kind, and its two halves are asserted together on purpose.
//
// The ABSENCE half: the target's claim covers the key on the synthesized path
// only, and the node declares a source AND a workload — so the target does act on
// the key, through the synthesized half, and reporting it as ignored would
// contradict the node's own rendered output. Nothing may be raised.
//
// The PRESENCE half, on the SAME node and the same call: a key the claim names at
// no scope at all is still raised, and the sentence names BOTH declared kinds
// rather than one of them. Without this half the test would pass on a change that
// deleted the advisory outright; without the first half it would pass on the
// defect. Neither alone is the contract.
func TestWarnUnhonorableAnnotations_MultiKindNodeAsksAboutEveryDeclaredKind(t *testing.T) {
	t.Parallel()
	kinds := declaredNodeInputKinds(true, true, false)
	if len(kinds) != 2 {
		t.Fatalf("a node declaring a source and a workload declares two kinds; got %+v", kinds)
	}
	// The shape the shipped helm claim has: read where this provider builds the
	// pod itself, and nowhere else.
	lookup := annotationLookup("helm", types.WellKnownAnnotation{
		Key:   "aggrega.ai/service-account",
		Scope: []string{types.WellKnownAnnotationScopeSynthesized},
	})

	sink, got := collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "helm", "helm", kinds, annotations(t,
		"aggrega.ai/service-account", "api-runner",
		"aggrega.ai/cluster-domain", "cluster.local",
	), lookup, sink)

	if len(*got) != 1 {
		t.Fatalf("advisory count = %d, want exactly 1 — the synthesized-scoped key is honoured "+
			"through the workload half and the unnamed key is honoured by nothing: %+v", len(*got), *got)
	}
	d := (*got)[0]
	if !strings.Contains(d.Message, "annotation aggrega.ai/cluster-domain ") {
		t.Fatalf("the advisory says %q; the only key no declared kind honours is aggrega.ai/cluster-domain",
			d.Message)
	}
	if d.SourceRef != "" {
		t.Errorf("SourceRef = %q, want none", d.SourceRef)
	}
	for _, want := range []string{"sourced", "synthesized"} {
		if !strings.Contains(d.Message, want) {
			t.Errorf("message %q does not name the %s kind; a node declaring two kinds must not be "+
				"described by one of them", d.Message, want)
		}
	}
}

// TestWarnUnhonorableAnnotations_SingleKindSentenceIsUnchanged pins the sentence a
// single-kind node produces as a literal. The overwhelming majority of nodes
// declare one input kind, the published reference quotes this exact line, and the
// plural handling must leave it alone rather than rendering a one-element list in
// some new shape.
func TestWarnUnhonorableAnnotations_SingleKindSentenceIsUnchanged(t *testing.T) {
	t.Parallel()
	lookup := annotationLookup("helm-chart", types.WellKnownAnnotation{
		Key: "aggrega.ai/chart-name", Scope: []string{types.WellKnownAnnotationScopeBoundary}})

	sink, got := collect()
	warnUnhonorableAnnotations(nodeSubject("frontend"), "helm-chart", "helm-chart",
		declaredNodeInputKinds(true, false, false),
		annotations(t, "aggrega.ai/namespace", "app-zone"), lookup, sink)

	if len(*got) != 1 {
		t.Fatalf("advisory count = %d, want 1: %+v", len(*got), *got)
	}
	const want = `target "helm-chart" does not support annotation aggrega.ai/namespace on sourced input and ignored it`
	if (*got)[0].Message != want {
		t.Errorf("single-kind message drifted\n got: %s\nwant: %s", (*got)[0].Message, want)
	}
}

// TestInputKindForScope_PairsScopeAndWord pins the scope/word pairing every
// reader of an input kind's name derives from, so no reader can drift into a
// second vocabulary.
func TestInputKindForScope_PairsScopeAndWord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ scope, wantDisplay string }{
		{types.WellKnownAnnotationScopeSourced, "sourced"},
		{types.WellKnownAnnotationScopeSynthesized, "synthesized"},
		{types.WellKnownAnnotationScopeArtifactsStandalone, "artifacts-only"},
	} {
		kind := inputKindForScope(tc.scope)
		if kind.Scope != tc.scope || kind.Display != tc.wantDisplay {
			t.Errorf("inputKindForScope(%q) = {Scope:%q Display:%q}, want Display %q",
				tc.scope, kind.Scope, kind.Display, tc.wantDisplay)
		}
	}
}

// TestInputKindWordsHaveOneHome holds every producer of an input kind's word to
// the one table: the unsupported-kind list, the enumeration the gate reads, and
// the word types spells for the scope must be the same string for each kind.
func TestInputKindWordsHaveOneHome(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		scope string
		caps  ProviderInputKinds
		alone [3]bool
	}{
		{types.WellKnownAnnotationScopeSourced, ProviderInputKinds{Sourced: true}, [3]bool{true, false, false}},
		{types.WellKnownAnnotationScopeSynthesized, ProviderInputKinds{Synthesized: true}, [3]bool{false, true, false}},
		{types.WellKnownAnnotationScopeArtifactsStandalone, ProviderInputKinds{ArtifactsStandalone: true}, [3]bool{false, false, true}},
	} {
		word, ok := types.InputKindWord(tc.scope)
		if !ok || word == "" {
			t.Fatalf("types.InputKindWord(%q) = %q, %v; want a word", tc.scope, word, ok)
		}
		if got := supportedKindsList(tc.caps); got != word {
			t.Errorf("supportedKindsList for %q spells %q, want %q", tc.scope, got, word)
		}
		declared := declaredNodeInputKinds(tc.alone[0], tc.alone[1], tc.alone[2])
		if len(declared) != 1 || declared[0].Display != word {
			t.Errorf("declaredNodeInputKinds for %q = %+v, want one kind spelled %q", tc.scope, declared, word)
		}
	}
}

// TestNodeInputKind_ClaimedBy pins that each classification reads its own field
// of the provider contract, which is what keeps the capability gate's verdict
// derived from the same classification the annotation advisory takes its scope
// from.
func TestNodeInputKind_ClaimedBy(t *testing.T) {
	t.Parallel()
	sourced := inputKindForScope(types.WellKnownAnnotationScopeSourced)
	synthesized := inputKindForScope(types.WellKnownAnnotationScopeSynthesized)
	artifacts := inputKindForScope(types.WellKnownAnnotationScopeArtifactsStandalone)

	only := ProviderInputKinds{Sourced: true}
	if !sourced.claimedBy(only) {
		t.Error("sourced.claimedBy({Sourced:true}) = false, want true")
	}
	if synthesized.claimedBy(only) || artifacts.claimedBy(only) {
		t.Error("a contract claiming only sourced must not claim the other kinds")
	}
	if !synthesized.claimedBy(ProviderInputKinds{Synthesized: true}) {
		t.Error("synthesized.claimedBy({Synthesized:true}) = false, want true")
	}
	if !artifacts.claimedBy(ProviderInputKinds{ArtifactsStandalone: true}) {
		t.Error("artifacts-only.claimedBy({ArtifactsStandalone:true}) = false, want true")
	}
}

// contractProvider is a Provider whose only interesting behaviour is the contract it
// reports and how many times it was asked for one. The read count is what makes the
// gate's early return observable: reading a contract calls the guest's describe() in
// production, so whether the gate consulted it is a behaviour worth asserting rather
// than an implementation detail.
type contractProvider struct {
	noopEngine
	caps  ProviderInputKinds
	reads int
}

func (e *contractProvider) Contract() ProviderInputKinds {
	e.reads++
	return e.caps
}

// TestDeclaredNodeInputKinds_EveryCell enumerates the whole grid rather than a
// selection of it. The enumeration is gated on three independent booleans, so its
// behaviours form eight cells, and stating them one axis at a time would specify
// the margins and leave the interior — where the artifacts-only bound lives —
// unstated.
//
// Two properties are pinned per cell: WHICH kinds are enumerated, and in WHAT
// order. The order is what decides which fault a multi-fault node reports, so it
// is part of the contract rather than an incidental of the loop.
func TestDeclaredNodeInputKinds_EveryCell(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		hasSource, hasWorkload, hasArtifs bool
		want                              []string
	}{
		{"no input kind at all", false, false, false, nil},
		{"source alone", true, false, false, []string{"sourced"}},
		{"workload alone", false, true, false, []string{"synthesized"}},
		{"artifacts alone is the only artifacts-only node", false, false, true, []string{"artifacts-only"}},
		{"source and workload", true, true, false, []string{"sourced", "synthesized"}},
		{"source and artifacts: the artifacts ride through", true, false, true, []string{"sourced"}},
		{"workload and artifacts: the artifacts ride through", false, true, true, []string{"synthesized"}},
		{"all three: the artifacts ride through", true, true, true, []string{"sourced", "synthesized"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := declaredNodeInputKinds(tc.hasSource, tc.hasWorkload, tc.hasArtifs)
			names := make([]string, 0, len(got))
			for _, k := range got {
				names = append(names, k.Display)
			}
			if len(names) != len(tc.want) {
				t.Fatalf("enumerated %v; want %v", names, tc.want)
			}
			for i := range names {
				if names[i] != tc.want[i] {
					t.Fatalf("enumerated %v; want %v (order is part of the contract)", names, tc.want)
				}
			}
		})
	}
}

// TestGateInputKind_RefusesEveryDeclaredKind is the gate's own unit-level grid: a
// provider claiming ONLY sourced is offered each combination, and every one
// carrying a kind it does not claim is refused while every one whose kinds it does
// claim passes. It is the cheap counterpart of the end-to-end proof, and it is what
// makes the artifacts-ride-through cell observable at the gate rather than only in
// the enumeration.
func TestGateInputKind_RefusesEveryDeclaredKind(t *testing.T) {
	sourcedOnly := ProviderInputKinds{Sourced: true}

	for _, tc := range []struct {
		name                              string
		hasSource, hasWorkload, hasArtifs bool
		wantRefusedKind                   string // empty means the gate must pass it
	}{
		{"nothing declared", false, false, false, ""},
		{"sourced, which it claims", true, false, false, ""},
		{"workload, which it does not", false, true, false, "synthesized"},
		{"artifacts alone, which it does not", false, false, true, "artifacts-only"},
		{"source and workload: refused for the workload", true, true, false, "synthesized"},
		{"source and artifacts: the artifacts ride through", true, false, true, ""},
		{"workload and artifacts: refused for the workload", false, true, true, "synthesized"},
		{"all three: refused for the workload, reported before artifacts", true, true, true, "synthesized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := gateInputKind(nodeSubject("node-1"), "only-sourced", &contractProvider{caps: sourcedOnly},
				tc.hasSource, tc.hasWorkload, tc.hasArtifs)

			if tc.wantRefusedKind == "" {
				if err != nil {
					t.Fatalf("the gate must pass a node whose declared kinds the provider claims; got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("the gate must refuse a node declaring %s against a provider that does not claim it", tc.wantRefusedKind)
			}
			if !errors.Is(err, ErrUnsupportedInputKind()) {
				t.Fatalf("the refusal must carry the gate's own condition; got: %v", err)
			}
			if !strings.Contains(err.Error(), "does not support "+tc.wantRefusedKind+" recipes") {
				t.Errorf("the refusal must name the %s kind; got: %v", tc.wantRefusedKind, err)
			}
		})
	}
}

// TestGateInputKind_NoInputKindNeverReadsTheContract pins the early return as the
// behaviour it is. Reading a provider's contract calls the guest's describe(), so a
// node declaring no input kind — a pure-wiring or inject-only FeatureRecipe — must
// be passed without the contract being consulted at all, or the gate would load a
// guest for a node that renders nothing.
func TestGateInputKind_NoInputKindNeverReadsTheContract(t *testing.T) {
	engine := &contractProvider{caps: ProviderInputKinds{Sourced: true}}

	if err := gateInputKind(nodeSubject("node-1"), "p", engine, false, false, false); err != nil {
		t.Fatalf("a node declaring no input kind must pass: %v", err)
	}
	if engine.reads != 0 {
		t.Errorf("the gate read the provider contract %d time(s) for a node declaring no input kind; want 0", engine.reads)
	}

	// Positive control: a declared kind DOES read the contract, so the zero above
	// is the early return rather than a counter that never increments.
	if err := gateInputKind(nodeSubject("node-1"), "p", engine, true, false, false); err != nil {
		t.Fatalf("a sourced node against a sourced-claiming provider must pass: %v", err)
	}
	if engine.reads != 1 {
		t.Errorf("positive control: a declared kind must read the contract once; got %d", engine.reads)
	}
}

// TestIgnoredAnnotationAdvisoryNamesTheAttachment renders two attachments of one
// node that both ignore the same annotation key. The two advisories differ in their
// message by the attachment instance, so a reader can tell which one raised each;
// the node's own render, which names no attachment, keeps the sentence it always
// had.
func TestIgnoredAnnotationAdvisoryNamesTheAttachment(t *testing.T) {
	t.Parallel()
	lookup := annotationLookup("helm-chart", types.WellKnownAnnotation{
		Key: "aggrega.ai/chart-name", Scope: []string{types.WellKnownAnnotationScopeBoundary}})
	kinds := declaredNodeInputKinds(false, false, true)
	authored := annotations(t, "aggrega.ai/namespace", "app-zone")

	var messages []string
	for _, instance := range []string{"first", "second"} {
		sink, got := collect()
		warnUnhonorableAnnotations(componentAttachmentSubject("api", instance), "helm-chart", "helm-chart",
			kinds, authored, lookup, sink)
		if len(*got) != 1 {
			t.Fatalf("attachment %q: advisory count = %d, want 1", instance, len(*got))
		}
		d := (*got)[0]
		if !strings.Contains(d.Message, `attachment "`+instance+`"`) {
			t.Errorf("the advisory does not name attachment %q\ngot: %s", instance, d.Message)
		}
		if d.Location == nil || d.Location.Instance != "api" {
			t.Errorf("the advisory is not located at the node the attachment is on: %+v", d.Location)
		}
		messages = append(messages, d.Message)
	}
	if messages[0] == messages[1] {
		t.Errorf("two attachments ignoring one key read as one line: %q", messages[0])
	}

	sink, got := collect()
	warnUnhonorableAnnotations(nodeSubject("api"), "helm-chart", "helm-chart", kinds, authored, lookup, sink)
	const want = `target "helm-chart" does not support annotation aggrega.ai/namespace on artifacts-only input and ignored it`
	if len(*got) != 1 || (*got)[0].Message != want {
		t.Errorf("the node's own advisory drifted\n got: %+v\nwant: %s", *got, want)
	}

	// Two attachments of one instance name at two boundaries differ by the path.
	var atBoundaries []string
	for _, path := range []string{"east", "west"} {
		sink, got := collect()
		warnUnhonorableAnnotations(boundaryAttachmentSubject(boundaryFRKey{BoundaryPath: path, FRInstance: "bridge"}),
			"helm-chart", "helm-chart", kinds, authored, lookup, sink)
		if len(*got) != 1 {
			t.Fatalf("boundary %q: advisory count = %d, want 1", path, len(*got))
		}
		atBoundaries = append(atBoundaries, (*got)[0].Message)
	}
	if atBoundaries[0] == atBoundaries[1] || strings.Contains(atBoundaries[0]+atBoundaries[1], "<boundary-fr>") {
		t.Errorf("boundary-scope advisories are not told apart by their coordinates: %q", atBoundaries)
	}
}
