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
		raise := func(advice, at string, detail ...constraint.DetailValue) {
			out = append(out, s.RaiseAtWithAdvice(ErrRecipeComponentsMismatch(), advice, at, detail...))
		}
		for _, export := range v.HeldComponentExports(s.SourceFile()) {
			if !slices.Contains(names, export) {
				raise("declare the exported component under spec.components",
					"components",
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
					"components."+name+".uses",
					constraint.Captioned("names", use),
					constraint.Captioned("sockets", listedNames(sockets)),
					constraint.Captioned("components beside it", listedNames(others)))
			}
		}
		for _, socket := range sockets {
			if !used[socket] {
				raise("list the socket in the uses of the component that connects to it",
					"components",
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
				out = append(out, s.RaiseAtWithAdvice(ErrRecipeComponentsMismatch(),
					"declare the key under the Component's provides, or drop it from the list",
					"exportedComponents."+export+".provides",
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
// it extends already merged in. Each matches [ErrRecipeComponentsMismatch] and
// is positioned at the entry at fault. It returns none for a Recipe declaring no
// components.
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
		constraint.RunOnDocumentSpec(recipeFile, view, recipeComponentsMatchTheirComponent),
		"Recipe", recipe.Metadata.Name, recipe.Metadata.Version)
}

// ExportedComponentsRefusals returns the refusals of the Components among
// components one of whose exportedComponents lists a provides key the contract
// does not declare. Each arrives with what it extends merged in, and each
// refusal matches [ErrRecipeComponentsMismatch].
//
// An entry is judged once however many of the Components carry it, at the
// Component furthest up the extends chain that carries it as it stands and
// declares the same of the keys it lists: the one whose document to edit.
// catalog supplies the bases and the SchemaLibraries. document reports the file
// a Component was read from, empty where none is known, and may be nil.
func ExportedComponentsRefusals(
	components []types.Component,
	catalog CatalogLookup,
	document func(types.Component) string,
) []error {
	judged := map[string]bool{}
	var out []error
	for _, component := range components {
		for _, export := range component.Spec.ExportedComponents.Keys() {
			owner := exportDeclarer(component, export, catalog)
			key := owner.Metadata.Name + "\x00" + owner.Metadata.Version + "\x00" + export
			if judged[key] {
				continue
			}
			judged[key] = true
			file := ""
			if document != nil {
				file = document(owner)
			}
			var view constraint.CatalogView = componentContractView{
				component: owner, libraries: catalog.SchemaLibraries, export: export,
			}
			out = append(out, refusalsNaming(
				constraint.RunOnDocumentSpec(file, view, exportedProvidesAreDeclared),
				"Component", owner.Metadata.Name, owner.Metadata.Version)...)
		}
	}
	return out
}

// exportDeclarer walks up what component extends to the Component an exported
// entry is to be judged at: the last one along the chain that carries the same
// entry and declares the same of the keys it lists.
func exportDeclarer(component types.Component, export string, catalog CatalogLookup) types.Component {
	entry, _ := component.Spec.ExportedComponents.Get(export)
	declared := ComponentProvidesKeys(component, catalog.SchemaLibraries)
	owner := component
	seen := map[string]bool{}
	for owner.Spec.Extends != "" && catalog.Component != nil && !seen[owner.Spec.Extends] {
		seen[owner.Spec.Extends] = true
		base, found := catalog.Component(owner.Spec.Extends)
		if !found {
			break
		}
		inherited, has := base.Spec.ExportedComponents.Get(export)
		if !has || inherited.Description != entry.Description || !slices.Equal(inherited.Provides, entry.Provides) {
			break
		}
		baseKeys := ComponentProvidesKeys(base, catalog.SchemaLibraries)
		if slices.ContainsFunc(entry.Provides, func(k string) bool { return declared[k] != baseKeys[k] }) {
			break
		}
		owner = base
	}
	return owner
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
