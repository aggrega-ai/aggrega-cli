// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// authoredFaultyNodes is a graph whose nodes are authored zeta then alpha, an
// order that is not alphabetical, so a pass that walks the nodes in sorted order
// meets alpha first.
func authoredFaultyNodes() *types.IRGraph {
	nodes := types.OrderedMap[types.IRNode]{}
	nodes.Set("zeta", types.IRNode{Component: "core/server"})
	nodes.Set("alpha", types.IRNode{Component: "core/server"})
	return &types.IRGraph{Spec: types.IRSpec{Nodes: nodes}}
}

// TestComponentAssertionsHaltOnTheFirstAuthoredNode pins that, when two nodes
// both fail the Component's assertion, the halt names the node the Aggregate declares
// first.
func TestComponentAssertionsHaltOnTheFirstAuthoredNode(t *testing.T) {
	t.Parallel()
	comp := types.Component{Spec: types.ComponentSpec{
		Assertions: omString(t, "always-fails", `{{ fail "refused" }}`),
	}}
	cl := resolver.CatalogLookup{Component: func(string) (types.Component, bool) { return comp, true }}
	err := EvaluateComponentAndFeatureAssertions(authoredFaultyNodes(), cl)
	if err == nil || !strings.Contains(err.Error(), "zeta") || strings.Contains(err.Error(), "alpha") {
		t.Errorf("want the halt to name the first authored node zeta only; got %v", err)
	}
}

// TestRecipeAssertionsHaltOnTheFirstAuthoredNode is the Recipe-assertion pass's
// counterpart of the Component test above.
func TestRecipeAssertionsHaltOnTheFirstAuthoredNode(t *testing.T) {
	t.Parallel()
	recipe := &types.Recipe{
		Metadata: types.RecipeMetadata{Name: "r", Version: "1.0.0"},
		Spec:     types.RecipeSpec{Assertions: omString(t, "always-fails", `{{ fail "refused" }}`)},
	}
	err := EvaluateRecipeAndFeatureRecipeAssertions(
		authoredFaultyNodes(),
		map[string]*types.Recipe{"zeta": recipe, "alpha": recipe},
		RecipeLookup{}, NodeProvides{}, NodeLocals{}, refusalDeclarations{})
	if err == nil || !strings.Contains(err.Error(), "zeta") || strings.Contains(err.Error(), "alpha") {
		t.Errorf("want the halt to name the first authored node zeta only; got %v", err)
	}
}

// TestProvidesHaltOnTheFirstAuthoredNode pins that, when two nodes both carry a
// locals template that fails, the halt names the node the Aggregate declares first.
func TestProvidesHaltOnTheFirstAuthoredNode(t *testing.T) {
	t.Parallel()
	recipe := &types.Recipe{
		Metadata: types.RecipeMetadata{Name: "r", Version: "1.0.0"},
		Spec:     types.RecipeSpec{Locals: omString(t, "broken", `{{ fail "refused" }}`)},
	}
	_, _, err := EvaluateAllProvides(authoredFaultyNodes(),
		map[string]*types.Recipe{"zeta": recipe, "alpha": recipe}, nil, refusalDeclarations{})
	if err == nil || !strings.Contains(err.Error(), "zeta") || strings.Contains(err.Error(), "alpha") {
		t.Errorf("want the halt to name the first authored node zeta only; got %v", err)
	}
}
