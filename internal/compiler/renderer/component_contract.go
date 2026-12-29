// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	stderrors "errors"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// checkComponentContracts holds each bound node's Component and Recipe to the
// Component's exported components (resolver.ExportedComponentsRefusals and
// resolver.RecipeComponentsRefusals). Each Component, and each Recipe under one
// Component, is judged once however many nodes share it, in node order.
// Identity is name and version (with a Recipe's capability), since a lookup may
// answer each node with its own copy.
//
// It reads documents alone, so it runs as soon as the Recipes are bound and
// ahead of anything a provider is asked.
func (s *recipeAssertionStage) checkComponentContracts(catalog resolver.CatalogLookup, recipes RecipeLookup) error {
	if catalog.Component == nil {
		return nil
	}
	type identity struct{ capability, name, version string }
	type binding struct{ component, recipe identity }
	judgedComponents := map[identity]bool{}
	judgedBindings := map[binding]bool{}
	var components []types.Component
	var recipeRefusals []error
	for _, nodeID := range s.nodeIDs {
		node, _ := s.graph.Spec.Nodes.Get(nodeID)
		component, found := catalog.Component(node.Component)
		if !found {
			continue
		}
		// A chain that did not resolve leaves the inherited contract unknown, so
		// there is nothing to judge an entry against; the chain itself is
		// reported where references are resolved.
		if component.Spec.Extends != "" {
			if _, errs := validator.ResolveComponentExtends(component, catalog.Component); len(errs) > 0 {
				continue
			}
		}
		held := identity{name: component.Metadata.Name, version: component.Metadata.Version}
		if !judgedComponents[held] {
			judgedComponents[held] = true
			components = append(components, component)
		}
		recipe := s.recipes[nodeID]
		if recipe == nil {
			continue
		}
		bound := binding{held, identity{recipe.Spec.Capability, recipe.Metadata.Name, recipe.Metadata.Version}}
		if judgedBindings[bound] {
			continue
		}
		judgedBindings[bound] = true
		recipeRefusals = append(recipeRefusals, resolver.RecipeComponentsRefusals(
			recipes.recipeDocument(recipe), recipe, component, catalog.SchemaLibraries)...)
	}
	componentDocument := func(c types.Component) string {
		if recipes.ComponentDocument == nil {
			return ""
		}
		file, _ := recipes.ComponentDocument(c)
		return file
	}
	refusals := resolver.ExportedComponentsRefusals(components, catalog, componentDocument)
	return stderrors.Join(append(refusals, recipeRefusals...)...)
}
