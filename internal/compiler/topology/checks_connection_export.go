// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The rule in this file is about a connection reaching a component by a name its
// owner publishes. Two owners publish names: a sub-module, under its own
// `exportedComponents`, for the components it contributes, and a component's type,
// under its, for the components it is realized as. The rule is declared here
// because the condition it reports is registered here.
//
// It reads the finalised graph because the question it answers is about a
// connection that names a component the composition holds, and whether it does is
// settled once the target is RESOLVED — the fact the two rules beside it in this
// package read for the same reason. A connection whose target names no component
// is theirs to report, so this one ends silent there and one mistyped name is
// reported once.
//
// Which module boundaries a connection crosses is read from where its consumer
// sits. A module's own components are its own to wire, so a target inside the
// module holding the consumer is reached freely; a target inside a module nested
// below the consumer's is reached only through that nested module's export list.
// For a connection a document drew this is exactly the document's own scope,
// because a document's connections are drawn from its own components. For one the
// Release wired, it is what lets the Release wire two components of one module to
// each other while still holding it to a module's export list from outside. What
// a component's type exports is one list wherever the consumer sits.

// ConnectionTargetIsExported reports each dependency connection that reaches a
// component inside a sub-module by a name the module does not list under
// `exportedComponents`, and each that names a component of another by a name that
// component's type does not list under its own.
//
// The name the connection's target was looked up by is read relative to the
// module holding the consumer. A name of one segment there is a component of that
// module and crosses no module. A dotted name passes into the nested module its
// first segment names, and is accepted only when what follows is one of that
// module's exported aliases — so a component's id inside the module, and a path
// reaching through the module into one nested inside it, are both refused. An
// alias the module re-exports from a nested module is accepted like any other,
// and what it stands for is not compared with the nested module's own list.
//
// An alias may carry the id of a component of its module and stand for less than
// that component: `dify: dify.api`. The id wins over the alias, so a target
// naming `dify` in the module reaches the component whole, or any other it
// exports, and the module published neither. Such a target is refused, and what
// frees the name is an alias none of the module's components has. The same holds
// where the component the alias names exports nothing by that name
// (`dify: dify.apii`), and where a false toggle removed it, since the alias
// published no more than it says.
//
// A target past both lists is one finding, against the module: the author who
// names the component by an exported alias meets the component's list next. Where
// the alias and the target both name something not exported, the one finding is
// against the component the target names, whose list shows what it can name.
//
// It is invoked once per connection whichever surface drew it, so a connection a
// component's own dependency block wrote, one an attachment projected and one the
// Release wired are all asked.
var ConnectionTargetIsExported = constraint.Check[
	constraint.GraphView,
	constraint.EdgeSubject,
]{
	Sentinel: ErrUsesTargetNotExported(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.GraphView, s constraint.EdgeSubject) []constraint.Objection {
		node, socket, alias := s.NodeID(), s.SocketName(), s.AliasName()
		resolved, exported := v.PerEdgeResolvedTarget(node, socket, alias), v.PerEdgeExportedComponent(node, socket, alias)
		component := resolved
		if owner := v.PerEdgeUnreachedOwner(node, socket, alias); owner != "" {
			component = owner
			_, exported, _ = types.CutExportedComponent(resolved)
		}
		componentType, held := v.FlattenedNodeComponentType(component)
		if !held {
			return nil
		}
		addressed := v.PerEdgeAddressedTarget(node, socket, alias)
		written := v.PerEdgeAuthoredTarget(node, socket, alias)

		module, inside, crosses := nestedModule(node, addressed)
		exports, imported := v.ModuleExportedAliases(module)
		if crosses && imported && !slices.Contains(exports, inside) {
			return []constraint.Objection{s.RaiseWithAdvice(
				ErrUsesTargetNotExported(),
				"Name the component through one of the module's exported aliases, or list it under the module's `exportedComponents`.",
				constraint.Uncaptioned(written),
				constraint.Captioned("module", moduleAsWritten(written, inside, exported)),
				constraint.Captioned("which exports", publishedNames(exports)),
				constraint.Captioned("wired into socket", socket),
			)}
		}
		if standsFor := v.ModuleAliasExportedComponent(module, inside); crosses && component == addressed && standsFor != "" {
			owner, name, _ := types.CutExportedComponent(standsFor)
			ownerType, _ := v.FlattenedNodeComponentType(owner)
			if component == resolved || slices.Contains(v.DeclaredExportedComponentNames(ownerType), name) {
				return []constraint.Objection{s.RaiseWithAdvice(
					ErrUsesTargetNotExported(),
					"Give the alias a name none of the module's components has, and check that what it stands for is exported: "+
						"under its present name the target reaches the component itself.",
					constraint.Uncaptioned(written),
					constraint.Captioned("module", moduleAsWritten(written, inside, exported)),
					constraint.Captioned("which lists the alias", inside),
					constraint.Captioned("standing for", strings.TrimPrefix(standsFor, module+".")),
					constraint.Captioned("wired into socket", socket),
				)}
			}
		}
		if component == resolved {
			return nil
		}
		// The component is named as the author wrote it where the target itself
		// carries the name. Where a module's alias led there, the author wrote
		// neither, so the finding shows what the alias stands for and names the
		// component by its id.
		detail := []constraint.DetailValue{constraint.Uncaptioned(written)}
		if resolved == types.JoinExportedComponent(addressed, exported) {
			component, _, _ = types.CutExportedComponent(written)
		} else {
			detail = append(detail, constraint.Captioned("an alias of", resolved))
		}
		return []constraint.Objection{s.RaiseWithAdvice(
			ErrUsesTargetNotExported(),
			"Name one of the components it exports, or the component alone to reach the whole of it.",
			append(detail,
				constraint.Captioned("component", component),
				constraint.Captioned("which exports", publishedNames(v.DeclaredExportedComponentNames(componentType))),
				constraint.Captioned("wired into socket", socket),
			)...,
		)}
	},
}

// nestedModule returns the module nested below the consumer's own that a target,
// looked up as addressed, passes into, by its id in the composition, and the part
// of the target inside it. It reports false, naming no module, for a target that
// crosses none.
func nestedModule(consumer, addressed string) (module, inside string, crosses bool) {
	scope := enclosingModule(types.QualifiedIDModule(consumer), addressed)
	relative := addressed
	if scope != "" {
		relative = strings.TrimPrefix(addressed, scope+".")
	}
	nested, inside, crosses := types.CutQualifiedID(relative)
	if !crosses {
		return "", "", false
	}
	return types.JoinQualifiedID(scope, nested), inside, true
}

// moduleAsWritten returns the name the author gave the module a target passes
// into: the authored target with the part inside the module removed, which is the
// module's local name in a document and its id in the composition where the
// Release wrote it. exported is the name of the exported component the target
// names, which an author may have written after the part inside the module.
func moduleAsWritten(written, inside, exported string) string {
	if module, cut := strings.CutSuffix(written, "."+types.JoinExportedComponent(inside, exported)); cut {
		return module
	}
	return strings.TrimSuffix(written, "."+inside)
}

// publishedNames spells an export list for a finding, one listing nothing
// included.
func publishedNames(exports []string) string {
	if len(exports) == 0 {
		return "nothing"
	}
	return strings.Join(exports, ", ")
}

// enclosingModule returns the innermost module, among the consumer's own module
// and the modules enclosing it, that the addressed target sits inside — the scope
// the target is read relative to. It is the empty prefix, the root, where the
// target sits inside none of them.
func enclosingModule(consumerModule, addressed string) string {
	for scope := consumerModule; scope != ""; scope = types.QualifiedIDModule(scope) {
		if addressed != scope && types.IsUnderModulePrefix(addressed, scope) {
			return scope
		}
	}
	return ""
}
