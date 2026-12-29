// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"slices"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// componentContractView presents one catalog document beside the Component it is
// held to: a Recipe beside the Component it realizes, or a Component, with no
// Recipe, beside itself. The Component arrives with what it extends merged in.
//
// A view presents the one document it was built for, which its subject names, so
// the accessors' document argument selects nothing here.
type componentContractView struct {
	constraint.CatalogViewBase
	noMappingFacts

	recipe    *types.Recipe
	component types.Component
	libraries map[string]types.SchemaLibrary

	// export, where set, is the one exported name the view presents.
	export string
}

// RecipeComponentNames returns the names the Recipe declares, in author order.
func (v componentContractView) RecipeComponentNames(string) []string {
	return v.recipe.Spec.Components.Keys()
}

// RecipeComponentUses returns the uses list one component declares.
func (v componentContractView) RecipeComponentUses(_ string, component string) []string {
	entry, _ := v.recipe.Spec.Components.Get(component)
	return entry.Uses
}

// HeldComponentExports returns the Component's exported names, inherited first.
func (v componentContractView) HeldComponentExports(string) []string {
	if v.export != "" {
		return []string{v.export}
	}
	return v.component.Spec.ExportedComponents.Keys()
}

// HeldComponentSockets returns the Component's sockets in author order.
func (v componentContractView) HeldComponentSockets(string) []string {
	return v.component.Spec.UsesSchema.Keys()
}

// HeldComponentExportProvides returns the provides list one exported component
// declares.
func (v componentContractView) HeldComponentExportProvides(_ string, export string) []string {
	entry, _ := v.component.Spec.ExportedComponents.Get(export)
	return entry.Provides
}

// HeldComponentProvidesKeys returns the keys the Component's contract declares
// under provides, sorted: a resolved contract holds no authoring order.
func (v componentContractView) HeldComponentProvidesKeys(string) []string {
	declared := ComponentProvidesKeys(v.component, v.libraries)
	keys := make([]string, 0, len(declared))
	for key := range declared {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// noMappingFacts refuses the catalog-stage facts read through a Manifest mapping
// or an attachment, for a view that presents neither. It panics rather than
// answering empty, which a rule could not tell from a document declaring none.
type noMappingFacts struct{}

func (noMappingFacts) MappedRecipeImplements(string, string) (string, bool) {
	panic("this view presents no Manifest and carries no mapped-recipe-implements")
}

func (noMappingFacts) MappedTypeExtendsAncestry(string) ([]string, bool) {
	panic("this view presents no Manifest and carries no mapped-type-extends-ancestry")
}

func (noMappingFacts) CatalogFeaturePresent(string) bool {
	panic("this view presents no attachment and carries no catalog-feature-present")
}

func (noMappingFacts) CompiledFeatureSchema(string) (map[string]any, bool) {
	panic("this view presents no annotation binding and carries no compiled-feature-schema")
}

// noComponentContractFacts refuses the facts componentContractView carries, for
// the Manifest's view of the catalog stage, which holds no document to a
// Component's contract.
type noComponentContractFacts struct{}

func (noComponentContractFacts) RecipeComponentNames(string) []string {
	panic("this view presents no Recipe and carries no recipe-component-names")
}

func (noComponentContractFacts) RecipeComponentUses(string, string) []string {
	panic("this view presents no Recipe and carries no recipe-component-uses")
}

func (noComponentContractFacts) HeldComponentExports(string) []string {
	panic("this view holds no document to a Component and carries no held-component-exports")
}

func (noComponentContractFacts) HeldComponentSockets(string) []string {
	panic("this view holds no document to a Component and carries no held-component-sockets")
}

func (noComponentContractFacts) HeldComponentExportProvides(string, string) []string {
	panic("this view holds no document to a Component and carries no held-component-export-provides")
}

func (noComponentContractFacts) HeldComponentProvidesKeys(string) []string {
	panic("this view holds no document to a Component and carries no held-component-provides-keys")
}
