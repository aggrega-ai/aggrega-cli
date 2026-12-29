// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestRecipeComponentsAreRefusedAtRecipeBinding covers the reading a build and a
// Release validation share: a bound Recipe leaving out a component its node's
// Component exports is refused before anything is asked of a provider, and two
// nodes sharing a Component and a Recipe are told of each fault once, though the
// lookups answer each with its own copy.
func TestRecipeComponentsAreRefusedAtRecipeBinding(t *testing.T) {
	component := func() types.Component {
		var c types.Component
		c.Metadata.Name = "Product"
		c.Spec.ExportedComponents.Set("api", types.ExportedComponent{Provides: []string{"url"}})
		return c
	}
	recipe := func() *types.Recipe {
		var r types.Recipe
		r.Metadata.Name = "product-chart"
		r.Spec.Components.Set("web", types.RecipeComponent{Selector: "component=web"})
		return &r
	}

	graph := &types.IRGraph{}
	graph.Spec.Nodes.Set("product", types.IRNode{Component: "Product"})
	graph.Spec.Nodes.Set("second", types.IRNode{Component: "Product"})

	err := renderer.EvaluateRecipeAssertionStage(context.Background(), graph,
		renderer.RecipeLookup{Recipe: func(string, string) (*types.Recipe, bool) { return recipe(), true }},
		resolver.CatalogLookup{Component: func(string) (types.Component, bool) { return component(), true }},
		nil)
	var joined interface{ Unwrap() []error }
	if !errors.As(err, &joined) {
		t.Fatalf("want the components refusals, got %v", err)
	}
	var got []string
	for _, refusal := range joined.Unwrap() {
		var finding *resolver.ResolverError
		if !errors.Is(refusal, resolver.ErrRecipeComponentsMismatch()) || !errors.As(refusal, &finding) {
			t.Fatalf("condition: %v", refusal)
		}
		got = append(got, finding.Entity)
	}
	want := []string{"Component Product", "Recipe product-chart"}
	if !slices.Equal(got, want) {
		t.Fatalf("want one refusal each of %v, got %v: %v", want, got, err)
	}
}
