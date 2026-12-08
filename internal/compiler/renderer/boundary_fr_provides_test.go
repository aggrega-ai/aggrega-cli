// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/irtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// boundaryScopeProvidesFR builds a sourceless boundary-scope FeatureRecipe whose
// provides reference the boundary attachment's .infra, so the resolved value
// discriminates which instance's infra drove it.
func boundaryScopeProvidesFR() *types.FeatureRecipe {
	fr := &types.FeatureRecipe{
		Metadata: types.FeatureRecipeMetadata{Name: "db-fr", Version: "1.0"},
		Spec: types.FeatureRecipeSpec{
			Capability:     "stub",
			Implements:     "core/db:1.0",
			ExecutionScope: "boundary",
		},
	}
	fr.Spec.Provides.Set("dsn", "{{ .infra.host }}:5432")
	return fr
}

func dbProvidesLookup(fr *types.FeatureRecipe) RecipeLookup {
	return RecipeLookup{
		FeatureRecipe: func(_, featureType string) (*types.FeatureRecipe, bool) {
			if featureType == "core/db:1.0" {
				return fr, true
			}
			return nil, false
		},
	}
}

func boundaryUsesEdge(t testing.TB, source, target, originFeature, originInstance, localKey, providesKey string) types.IREdge {
	t.Helper()
	env := types.OrderedMap[string]{}
	env.Set(localKey, providesKey)
	inj := types.OrderedMap[types.OrderedMap[string]]{}
	inj.Set("env", env)
	return irtest.ConformingEdge(t, irtest.ConformingEdge(t, types.IREdge{
		Source:                source,
		Target:                target,
		OriginFeature:         originFeature,
		OriginFeatureInstance: originInstance,
		Inject:                inj,
		SocketDeclaration:     types.SocketDeclarationDeclared,
	}))
}

// TestBoundaryScopeFRProvides_ResolvesThroughUsesEdge is the headline. A
// per-component consumer's uses edge, originating from a boundary-scope
// FeatureRecipe attachment, resolves that FR's provided value (non-empty) after
// the provides pre-pass populates BoundaryFRState. The negative control — the
// same edge WITHOUT the OriginFeatureInstance enrichment — resolves nothing
// (the prior silent-empty behavior), proving the wiring is what makes it work
// and the green is not vacuous.
func TestBoundaryScopeFRProvides_ResolvesThroughUsesEdge(t *testing.T) {
	t.Parallel()
	fr := boundaryScopeProvidesFR()
	lookup := dbProvidesLookup(fr)

	graph := &types.IRGraph{}
	graph.Spec.Nodes.Set("api", types.IRNode{Component: "core/api", BoundaryPath: "cluster"})
	infra := types.OrderedMap[any]{}
	infra.Set("host", "db.internal")
	inner := types.OrderedMap[types.IRBoundaryFeature]{}
	inner.Set("db", types.IRBoundaryFeature{Type: "core/db:1.0", Infra: infra})
	graph.Spec.BoundaryFeatures.Set("cluster", inner)

	release := &types.Release{}
	release.Spec.Boundaries.Set("cluster", types.Boundary{Description: "cluster"})

	state := NewBoundaryFRState()
	if err := PrepopulateBoundaryScopeProvides(graph, release, nil, lookup, resolver.CatalogLookup{}, nil, state, nil, nil); err != nil {
		t.Fatalf("PrepopulateBoundaryScopeProvides: %v", err)
	}
	// The pre-pass populated the boundary-scope FR's provides before any
	// node render.
	made, ok := state.Evaluations[boundaryFRKey{BoundaryPath: "cluster", FRInstance: "db"}]
	if dsn, _ := made.Provides.Get("dsn"); !ok || dsn != "db.internal:5432" {
		t.Fatalf("pre-pass provides = %v (ok=%v); want dsn=db.internal:5432", made.Provides, ok)
	}

	// Headline: the consumer's uses edge resolves the boundary-scope provided value.
	edges := irtest.RequireConformingEdges(t, []types.IREdge{boundaryUsesEdge(t, "api", "db", "core/db:1.0", "db", "DB_DSN", "dsn")}...)
	inject := &types.InjectPipe{}
	RehydrateInjectFromProvides(inject, edges, "api", NodeProvides{}, graph, lookup, state)
	if v, ok := inject.Env.Get("DB_DSN"); !ok || v != "db.internal:5432" {
		t.Errorf("DB_DSN = %q (ok=%v); want db.internal:5432 — boundary-scope FR provides not delivered", v, ok)
	}

	// Negative control: drop the enrichment (the prior edge shape) → silent-empty.
	edgesNoEnrich := irtest.RequireConformingEdges(t, []types.IREdge{boundaryUsesEdge(t, "api", "db", "core/db:1.0", "", "DB_DSN", "dsn")}...)
	injectNo := &types.InjectPipe{}
	RehydrateInjectFromProvides(injectNo, edgesNoEnrich, "api", NodeProvides{}, graph, lookup, state)
	if _, ok := injectNo.Env.Get("DB_DSN"); ok {
		t.Error("without OriginFeatureInstance the boundary-scope provides must NOT resolve (the test is not vacuously green)")
	}
}

// TestBoundaryScopeFRProvides_SameTypeTwiceDisambiguates pins that the enriched
// OriginFeatureInstance selects the RIGHT instance when one boundary carries two
// attachments of the same FeatureRecipe type with different infra.
func TestBoundaryScopeFRProvides_SameTypeTwiceDisambiguates(t *testing.T) {
	t.Parallel()
	fr := boundaryScopeProvidesFR()
	lookup := dbProvidesLookup(fr)

	graph := &types.IRGraph{}
	graph.Spec.Nodes.Set("api", types.IRNode{Component: "core/api", BoundaryPath: "cluster"})
	infraA := types.OrderedMap[any]{}
	infraA.Set("host", "a.internal")
	infraB := types.OrderedMap[any]{}
	infraB.Set("host", "b.internal")
	inner := types.OrderedMap[types.IRBoundaryFeature]{}
	inner.Set("db-a", types.IRBoundaryFeature{Type: "core/db:1.0", Infra: infraA})
	inner.Set("db-b", types.IRBoundaryFeature{Type: "core/db:1.0", Infra: infraB})
	graph.Spec.BoundaryFeatures.Set("cluster", inner)

	release := &types.Release{}
	release.Spec.Boundaries.Set("cluster", types.Boundary{Description: "cluster"})

	state := NewBoundaryFRState()
	if err := PrepopulateBoundaryScopeProvides(graph, release, nil, lookup, resolver.CatalogLookup{}, nil, state, nil, nil); err != nil {
		t.Fatalf("PrepopulateBoundaryScopeProvides: %v", err)
	}

	// Edge pointing at instance db-b must resolve b.internal, not a.internal.
	edges := irtest.RequireConformingEdges(t, []types.IREdge{boundaryUsesEdge(t, "api", "db-b", "core/db:1.0", "db-b", "DB_DSN", "dsn")}...)
	inject := &types.InjectPipe{}
	RehydrateInjectFromProvides(inject, edges, "api", NodeProvides{}, graph, lookup, state)
	if v, _ := inject.Env.Get("DB_DSN"); v != "b.internal:5432" {
		t.Errorf("DB_DSN = %q; want b.internal:5432 — the enriched instance must pick db-b, not the other same-type attachment", v)
	}
}

// TestBoundaryScopeFRProvides_PrepassIdempotentWithDispatch proves the Phase B.6
// dispatch reads the pre-pass's evaluation of a boundary-scope FR's provides back
// rather than making a second one, so the two cannot diverge.
func TestBoundaryScopeFRProvides_PrepassIdempotentWithDispatch(t *testing.T) {
	t.Parallel()
	fr := boundaryScopeProvidesFR()
	lookup := dbProvidesLookup(fr)

	graph := &types.IRGraph{Metadata: types.IRMetadata{AggregateName: "app"}}
	graph.Spec.Nodes.Set("api", types.IRNode{Component: "core/api", BoundaryPath: "cluster"})
	infra := types.OrderedMap[any]{}
	infra.Set("host", "db.internal")
	inner := types.OrderedMap[types.IRBoundaryFeature]{}
	inner.Set("db", types.IRBoundaryFeature{Type: "core/db:1.0", Infra: infra})
	graph.Spec.BoundaryFeatures.Set("cluster", inner)

	release := &types.Release{}
	release.Spec.Boundaries.Set("cluster", types.Boundary{Description: "cluster"})

	state := NewBoundaryFRState()
	if err := PrepopulateBoundaryScopeProvides(graph, release, nil, lookup, resolver.CatalogLookup{}, nil, state, nil, nil); err != nil {
		t.Fatalf("pre-pass: %v", err)
	}
	key := boundaryFRKey{BoundaryPath: "cluster", FRInstance: "db"}
	preMade := state.Evaluations[key]
	prePass, _ := preMade.Provides.Get("dsn")

	// Run the Phase B.6 dispatch for the same FR; it reads the provides back.
	var captured any
	factory := func(string) (Provider, error) { return sourceCaptureEngine{captured: &captured}, nil }
	if err := dispatchBoundaryScopeFR(
		context.Background(), fr, "db", key, &PhaseBState{}, state,
		NodeRenderContext{}, factory, RecipeLookup{}, graph, release, nil, nil, RendererInput{},
	); err != nil {
		t.Fatalf("dispatchBoundaryScopeFR: %v", err)
	}
	afterDispatch := state.Evaluations[key]
	if dispatched, _ := afterDispatch.Provides.Get("dsn"); dispatched != prePass {
		t.Errorf("provides diverged: pre-pass=%q dispatch=%q", prePass, dispatched)
	}
	if made := state.evaluationsMade[key]; made != 1 {
		t.Errorf("the pre-pass and the dispatch made %d evaluations; want the one the pre-pass made", made)
	}
	if prePass != "db.internal:5432" {
		t.Errorf("provides = %q; want db.internal:5432", prePass)
	}
}

// TestBoundaryScopeFRProvides_GracefulNotFound pins that an enriched edge whose
// instance has no entry in BoundaryFRState falls through to the per-component
// path without panicking and resolves nothing.
func TestBoundaryScopeFRProvides_GracefulNotFound(t *testing.T) {
	t.Parallel()
	fr := boundaryScopeProvidesFR()
	lookup := dbProvidesLookup(fr)

	graph := &types.IRGraph{}
	graph.Spec.Nodes.Set("api", types.IRNode{Component: "core/api", BoundaryPath: "cluster"})

	state := NewBoundaryFRState() // empty: no provides populated

	edges := irtest.RequireConformingEdges(t, []types.IREdge{boundaryUsesEdge(t, "api", "db", "core/db:1.0", "db-missing", "DB_DSN", "dsn")}...)
	inject := &types.InjectPipe{}
	RehydrateInjectFromProvides(inject, edges, "api", NodeProvides{}, graph, lookup, state)
	if _, ok := inject.Env.Get("DB_DSN"); ok {
		t.Error("a not-found boundary-scope instance must resolve nothing, not panic or mis-resolve")
	}
}

// boundaryProvidesFor runs the boundary-scope provides pre-pass for a
// FeatureRecipe whose single provides key carries tmpl, over one attachment with
// infra host "db.internal".
func boundaryProvidesFor(t *testing.T, tmpl string) (string, error) {
	t.Helper()
	fr := boundaryScopeProvidesFR()
	fr.Spec.Provides = types.OrderedMap[string]{}
	fr.Spec.Provides.Set("dsn", tmpl)
	graph := &types.IRGraph{}
	graph.Spec.Nodes.Set("api", types.IRNode{Component: "core/api", BoundaryPath: "cluster"})
	infra := types.OrderedMap[any]{}
	infra.Set("host", "db.internal")
	inner := types.OrderedMap[types.IRBoundaryFeature]{}
	inner.Set("db", types.IRBoundaryFeature{Type: "core/db:1.0", Infra: infra})
	graph.Spec.BoundaryFeatures.Set("cluster", inner)
	release := &types.Release{}
	release.Spec.Boundaries.Set("cluster", types.Boundary{Description: "cluster"})
	state := NewBoundaryFRState()
	if err := PrepopulateBoundaryScopeProvides(graph, release, nil, dbProvidesLookup(fr), resolver.CatalogLookup{}, nil, state, nil, nil); err != nil {
		return "", err
	}
	made := state.Evaluations[boundaryFRKey{BoundaryPath: "cluster", FRInstance: "db"}]
	v, _ := made.Provides.Get("dsn")
	return v, nil
}

// TestBoundaryScopeProvidesMatchComponentPathOverTheSameTemplate pins that a
// boundary-scope provides is read on the terms a component-path provides is: the
// piped string is trimmed, and a template that fails halts with the provides
// evaluation condition.
func TestBoundaryScopeProvidesMatchComponentPathOverTheSameTemplate(t *testing.T) {
	t.Parallel()
	t.Run("value is trimmed", func(t *testing.T) {
		t.Parallel()
		got, err := boundaryProvidesFor(t, "{{ .infra.host }}:5432\n")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "db.internal:5432" {
			t.Errorf("provides = %q; want %q", got, "db.internal:5432")
		}
	})
	t.Run("failure carries the provides evaluation condition", func(t *testing.T) {
		t.Parallel()
		_, err := boundaryProvidesFor(t, `{{ fail "boom" }}`)
		if err == nil {
			t.Fatal("want a halt, got none")
		}
		if !errors.Is(err, ErrProvidesEvaluation()) {
			t.Errorf("error does not carry ErrProvidesEvaluation: %v", err)
		}
	})
}

// TestBoundaryScopeFRProvidesEvaluationExcludesScopeRoots pins that a boundary-scope
// provides is evaluated against the scope its locals read: a template reading a
// pillar that is zero at boundary scope halts, naming the root, with the provides
// evaluation condition.
func TestBoundaryScopeFRProvidesEvaluationExcludesScopeRoots(t *testing.T) {
	t.Parallel()
	for _, root := range []string{"workload", "context", "attachment_name"} {
		t.Run(root, func(t *testing.T) {
			t.Parallel()
			_, err := boundaryProvidesFor(t, "{{ ."+root+".x }}")
			if err == nil {
				t.Fatalf("a provides reading .%s must halt, got none", root)
			}
			if !errors.Is(err, ErrProvidesEvaluation()) {
				t.Errorf("error does not carry ErrProvidesEvaluation: %v", err)
			}
			if !errors.Is(err, ErrTemplateUnknownRoot()) {
				t.Errorf("error does not carry ErrTemplateUnknownRoot: %v", err)
			}
		})
	}
}
