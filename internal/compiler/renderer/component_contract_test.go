// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestRecipeComponentsAreRefusedAtRecipeBinding covers the reading a build and a
// Release validation share: a bound Recipe leaving out a component its node's
// Component exports is refused before anything is asked of a provider.
func TestRecipeComponentsAreRefusedAtRecipeBinding(t *testing.T) {
	var component types.Component
	component.Metadata.Name = "Product"
	component.Spec.ExportedComponents.Set("api", types.ExportedComponent{})
	var recipe types.Recipe
	recipe.Metadata.Name = "product-chart"
	recipe.Spec.Components.Set("web", types.RecipeComponent{Selector: "component=web"})

	graph := &types.IRGraph{}
	graph.Spec.Nodes.Set("product", types.IRNode{Component: "Product"})

	err := renderer.EvaluateRecipeAssertionStage(context.Background(), graph,
		renderer.RecipeLookup{Recipe: func(string, string) (*types.Recipe, bool) { return &recipe, true }},
		resolver.CatalogLookup{Component: func(string) (types.Component, bool) { return component, true }},
		nil)
	if !errors.Is(err, resolver.ErrRecipeComponentsMismatch()) {
		t.Fatalf("want the components refusal, got %v", err)
	}
}
