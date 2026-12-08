// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
)

// declaredAtRenderedStage returns the accessor names the framework declares at
// the rendered stage, derived from the generated views rather than listed here.
//
// The derivation is the difference between the stage's own view and the view it
// extends: a stage's view embeds the one before it, so every name present in the
// first and absent from the second is declared AT this stage. A name added at an
// earlier stage therefore does not perturb this, and a name added at this stage
// appears here with no edit.
func declaredAtRenderedStage(t *testing.T) []string {
	t.Helper()
	rendered := reflect.TypeOf((*constraint.RenderedView)(nil)).Elem()
	dispatched := reflect.TypeOf((*constraint.DispatchedView)(nil)).Elem()

	inherited := map[string]bool{}
	for i := 0; i < dispatched.NumMethod(); i++ {
		inherited[dispatched.Method(i).Name] = true
	}
	var own []string
	for i := 0; i < rendered.NumMethod(); i++ {
		if name := rendered.Method(i).Name; !inherited[name] {
			own = append(own, name)
		}
	}
	sort.Strings(own)
	return own
}

// delegatedAtRenderedStage returns the accessor names the presentation answers
// through the seam it delegates them to, derived from the seam rather than from a
// list: a hand-written note of which facts they are would go stale exactly when a
// further fact is declared here.
func delegatedAtRenderedStage(t *testing.T) []string {
	t.Helper()
	seam := reflect.TypeOf((*assembledOutputFacts)(nil)).Elem()
	names := make([]string, 0, seam.NumMethod())
	for i := 0; i < seam.NumMethod(); i++ {
		names = append(names, seam.Method(i).Name)
	}
	sort.Strings(names)
	return names
}

// TestTheDelegationSeamCoversEveryDeclaredRenderedFact holds this stage's
// answering source to the framework's declarations instead of to a list somebody
// maintains.
//
// Every fact declared here is answered through the seam, so the comparison is
// against the seam alone and runs in both directions: a name declared here that
// the seam does not carry would leave the presentation silently behind, and a seam
// method left behind by a withdrawn fact answers a question no declaration asks.
func TestTheDelegationSeamCoversEveryDeclaredRenderedFact(t *testing.T) {
	t.Parallel()

	declared := declaredAtRenderedStage(t)
	delegated := delegatedAtRenderedStage(t)

	// A comparison of empty sets would pass while proving nothing.
	if len(declared) == 0 {
		t.Fatalf("no accessor is declared at this stage; the derivation from the generated views is broken, not the seam")
	}
	if len(delegated) == 0 {
		t.Fatalf("the delegation seam declares no method; this stage's answering source is not derivable")
	}

	if !slices.Equal(declared, delegated) {
		t.Errorf("the accessors declared at this stage and the delegation seam differ: declared %v, seam %v", declared, delegated)
	}
}

// TestRenderedPresentationRefusesAPartialConstruction asserts the presentation is
// absent rather than partial when a source it reads is missing. An accessor
// returning a plausible zero value is silent where an absent presentation is
// loud, so the constructor refuses instead of answering a whole class of facts
// from nothing.
func TestRenderedPresentationRefusesAPartialConstruction(t *testing.T) {
	t.Parallel()

	result := &RenderResult{}
	earlier := newHydratedView(nil, nil)

	for _, tc := range []struct {
		name      string
		earlier   constraint.DispatchedView
		assembled assembledOutputFacts
	}{
		{"no earlier view", nil, assembledOutput{result: result}},
		{"no assembled-output seam", stubDispatchedView{}, nil},
	} {
		if got := newRenderedView(tc.earlier, tc.assembled); got != nil {
			t.Errorf("%s: a view was built anyway", tc.name)
		}
	}
	if earlier != nil {
		t.Fatal("the earlier view refuses its own partial construction; this fixture assumes it does")
	}
}

// stubDispatchedView stands in for the earlier presentation where only this
// stage's own accessors are under test. It answers nothing, so reading an earlier
// fact through it is a nil dereference rather than a wrong answer — which is the
// point: a test that reached for one would be reaching past what this package can
// build.
type stubDispatchedView struct {
	constraint.DispatchedView

	// groups answers the one embedded fact the rules over assembled output read
	// through this stand-in: which boundaries fed the group a finding is about.
	// It is the production presentation of that fact rather than a second answer,
	// so a test reading it reads what a build reads.
	groups assemblyGroups
}

// AssemblyGroupBoundarySet answers from the render's own attribution, overriding
// the embedded nil presentation.
//
// The collision rule over assembled output reports the boundaries that fed the
// group it objects about, because the group itself is not a site anyone can edit
// — so a stand-in that answered nothing here would make every such finding
// nameless, and one that answered from its own list would be a second producer
// of a fact the render already holds.
func (s stubDispatchedView) AssemblyGroupBoundarySet(assemblyPath, provider string) []string {
	if s.groups.result == nil {
		return nil
	}
	return s.groups.AssemblyGroupBoundarySet(assemblyPath, provider)
}

// presentationOverTheRender builds this stage's presentation over the attribution
// a real render recorded, with the earlier presentation stood in for.
//
// The stand-in is structural rather than a convenience. This stage's presentation
// embeds the presentation of how the render grouped its nodes for assembly, which
// in turn descends from the finalised graph's own presentation — and that
// chain is constructible only by a whole compilation, because the stage below the
// graph exposes no constructor outside its own package. This package renders a
// graph rather than compiling one, so the presentation a render publishes is
// nil here by construction.
//
// What that costs and what it does not: the accessors this stage adds read the
// attribution a real render recorded, so they are exercised against real values
// here. The presentation the render itself publishes — every accessor answering,
// the earlier stage delegated to, a rule invoked through it — is exercised where a
// compilation is available.
func presentationOverTheRender(t *testing.T, res *RenderResult) constraint.RenderedView {
	t.Helper()
	view := newRenderedView(
		newDispatchedView(stubEmittedView{}, assemblyGroups{result: res}),
		assembledOutput{result: res},
	)
	if view == nil {
		t.Fatal("the view refused to build over a completed render")
	}
	return view
}
