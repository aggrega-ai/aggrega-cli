// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	stderrors "errors"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// checkComponentContracts holds each bound node's Component and Recipe to the
// Component's exported components (resolver.ExportedComponentsRefusals and
// resolver.RecipeComponentsRefusals). Each Component type, and each Recipe under
// one type, is judged once however many nodes share it, in node order.
//
// It reads documents alone, so it runs as soon as the Recipes are bound and
// ahead of anything a provider is asked.
func (s *recipeAssertionStage) checkComponentContracts(catalog resolver.CatalogLookup, recipes RecipeLookup) error {
	if catalog.Component == nil {
		return nil
	}
	type binding struct {
		componentType string
		recipe        *types.Recipe
	}
	judgedTypes := map[string]bool{}
	judgedBindings := map[binding]bool{}
	var refusals []error
	for _, nodeID := range s.nodeIDs {
		node, _ := s.graph.Spec.Nodes.Get(nodeID)
		component, found := catalog.Component(node.Component)
		if !found {
			continue
		}
		if !judgedTypes[node.Component] {
			judgedTypes[node.Component] = true
			refusals = append(refusals,
				resolver.ExportedComponentsRefusals("", component, catalog.SchemaLibraries)...)
		}
		recipe := s.recipes[nodeID]
		if recipe == nil || judgedBindings[binding{node.Component, recipe}] {
			continue
		}
		judgedBindings[binding{node.Component, recipe}] = true
		refusals = append(refusals, resolver.RecipeComponentsRefusals(
			recipes.recipeDocument(recipe), recipe, component, catalog.SchemaLibraries)...)
	}
	return stderrors.Join(refusals...)
}
