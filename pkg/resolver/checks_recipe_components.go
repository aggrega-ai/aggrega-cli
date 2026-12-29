// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The rules holding a Component's exportedComponents and a Recipe's components to
// the Component's contract, expressed as constraint declarations. See checks.go
// for what a declaration here is.
//
// Both read documents alone, so a `when` on a component exempts it from nothing:
// they are about what is written, not about one build.

// recipeComponentsMatchTheirComponent reports each way the components a Recipe
// declares disagree with the Component it realizes: an exported component it
// leaves out, a uses entry naming neither a socket of the Component nor a
// component declared beside its own, or naming both, and a socket no component
// uses. A Recipe declaring no components is asked nothing.
//
// A component naming itself in uses names neither: itself is not beside it. A
// name listed twice in one uses is judged once.
var recipeComponentsMatchTheirComponent = constraint.Check[
	constraint.CatalogView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrRecipeComponentsMismatch(),
	Severity: constraint.SeverityFatal,
	Run: func(
		v constraint.CatalogView,
		s constraint.DocumentSubject,
	) []constraint.Objection {
		names := v.RecipeComponentNames(s.SourceFile())
		if len(names) == 0 {
			return nil
		}
		var out []constraint.Objection
		raise := func(advice string, detail ...constraint.DetailValue) {
			out = append(out, s.RaiseWithAdvice(ErrRecipeComponentsMismatch(), advice, detail...))
		}
		for _, export := range v.HeldComponentExports(s.SourceFile()) {
			if !slices.Contains(names, export) {
				raise("declare the exported component under spec.components",
					constraint.Uncaptioned("spec.components"),
					constraint.Captioned("leaves out the exported component", export),
					constraint.Captioned("components declared", listedNames(names)))
			}
		}
		sockets := v.HeldComponentSockets(s.SourceFile())
		used := map[string]bool{}
		for _, name := range names {
			judged := map[string]bool{}
			for _, use := range v.RecipeComponentUses(s.SourceFile(), name) {
				if judged[use] {
					continue
				}
				judged[use] = true
				socket := slices.Contains(sockets, use)
				sibling := use != name && slices.Contains(names, use)
				if socket {
					used[use] = true
				}
				if socket != sibling {
					continue
				}
				advice := "name a socket of the Component or another component declared under spec.components"
				if socket {
					advice = "rename the component: the entry is both a socket of the Component and a component beside this one"
				}
				others := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == name })
				raise(advice,
					constraint.Uncaptioned("spec.components."+name+".uses"),
					constraint.Captioned("names", use),
					constraint.Captioned("sockets", listedNames(sockets)),
					constraint.Captioned("components beside it", listedNames(others)))
			}
		}
		for _, socket := range sockets {
			if !used[socket] {
				raise("list the socket in the uses of the component that connects to it",
					constraint.Uncaptioned("spec.components"),
					constraint.Captioned("has no uses naming the socket", socket),
					constraint.Captioned("components declared", listedNames(names)))
			}
		}
		return out
	},
}

// exportedProvidesAreDeclared reports each key an exported component's provides
// lists that the Component's own contract does not declare under provides.
var exportedProvidesAreDeclared = constraint.Check[
	constraint.CatalogView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrRecipeComponentsMismatch(),
	Severity: constraint.SeverityFatal,
	Run: func(
		v constraint.CatalogView,
		s constraint.DocumentSubject,
	) []constraint.Objection {
		var out []constraint.Objection
		for _, export := range v.HeldComponentExports(s.SourceFile()) {
			for _, key := range v.HeldComponentExportProvides(s.SourceFile(), export) {
				declared := v.HeldComponentProvidesKeys(s.SourceFile())
				if slices.Contains(declared, key) {
					continue
				}
				out = append(out, s.RaiseWithAdvice(ErrRecipeComponentsMismatch(),
					"declare the key under the Component's provides, or drop it from the list",
					constraint.Uncaptioned("spec.exportedComponents."+export+".provides"),
					constraint.Captioned("lists the key", key),
					constraint.Captioned("keys the Component declares", listedNames(declared))))
			}
		}
		return out
	},
}

// listedNames renders names as one detail value, in their own order.
func listedNames(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// RecipeComponentsRefusals returns the refusals of a Recipe whose spec.components
// disagrees with the contract of component, the Component it realizes with what
// it extends already merged in. Each matches [ErrRecipeComponentsMismatch]. It
// returns none for a Recipe declaring no components.
//
// recipeFile is the file the Recipe was read from, empty where none is known.
func RecipeComponentsRefusals(
	recipeFile string,
	recipe *types.Recipe,
	component types.Component,
	libraries map[string]types.SchemaLibrary,
) []error {
	if recipe == nil || recipe.Spec.Components.Len() == 0 {
		return nil
	}
	var view constraint.CatalogView = componentContractView{
		recipe: recipe, component: component, libraries: libraries,
	}
	return refusalsNaming(
		constraint.RunOnDocument(recipeFile, view, recipeComponentsMatchTheirComponent),
		"Recipe", recipe.Metadata.Name, recipe.Metadata.Version)
}

// ExportedComponentsRefusals returns the refusals of a Component one of whose
// exportedComponents lists a provides key its contract does not declare.
// component has what it extends already merged in. Each matches
// [ErrRecipeComponentsMismatch].
//
// componentFile is the file the Component was read from, empty where none is
// known.
func ExportedComponentsRefusals(
	componentFile string,
	component types.Component,
	libraries map[string]types.SchemaLibrary,
) []error {
	if component.Spec.ExportedComponents.Len() == 0 {
		return nil
	}
	var view constraint.CatalogView = componentContractView{component: component, libraries: libraries}
	return refusalsNaming(
		constraint.RunOnDocument(componentFile, view, exportedProvidesAreDeclared),
		"Component", component.Metadata.Name, component.Metadata.Version)
}

// refusalsNaming renders objections as findings attributed to the catalog entry
// at fault.
func refusalsNaming(objections []constraint.Objection, kind, name, version string) []error {
	if version != "" {
		name += ":" + version
	}
	var out []error
	for _, finding := range FindingsFromObjections(objections, kind+" "+name) {
		out = append(out, finding)
	}
	return out
}
