// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"fmt"
	"slices"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// componentRenderFacts is one component a node's Recipe declares, with what the
// node's own render reported about it.
type componentRenderFacts struct {
	name string

	// sockets are the entries of the component's uses that name a socket of the node.
	// The others name a component beside this one.
	sockets []string

	// facts are the facts reported about the component, in the order they arrived.
	// There are none for a component whose when is false, which no provider was asked
	// about.
	facts []RenderFact
}

// componentFactsAsTheyStand copies what the node's own render has reported about each
// component its Recipe declares, in the order the Recipe declares them, a component
// whose when is false included. It is nil for a node whose Recipe declares none.
//
// An entry of uses naming another component of the Recipe is read as that component,
// even where a connection of the node adds a socket of the same name: no component is
// then said to use the socket.
func (s *PhaseBState) componentFactsAsTheyStand() []componentRenderFacts {
	if s.Recipe == nil {
		return nil
	}
	declared := s.Recipe.Spec.Components
	var out []componentRenderFacts
	for name, component := range declared.All() {
		facts, _ := s.RenderFactsOfComponent(name)
		out = append(out, componentRenderFacts{
			name: name,
			sockets: slices.DeleteFunc(slices.Clone(component.Uses), func(use string) bool {
				_, beside := declared.Get(use)
				return beside && use != name
			}),
			facts: slices.Clone(facts),
		})
	}
	return out
}

// hostComponentsOnContext is what an attached Feature's templates read of the
// components the node's Recipe declares, at .context.components: every one, in the
// order the Recipe declares them. It is empty where the Recipe declares none.
//
// A component whose when is false carries a set of facts with no key in it, while one
// that was rendered keeps every name its provider reported, empty lists included:
// that is how a template tells them apart. Which of the names a connection may target
// is read from the exportedComponents of the Component the node realizes.
func (s *PhaseBState) hostComponentsOnContext(graph *types.IRGraph, catalog resolver.CatalogLookup) (types.OrderedMap[types.TemplateComponent], error) {
	var out types.OrderedMap[types.TemplateComponent]
	if s.Recipe == nil || s.Recipe.Spec.Components.Len() == 0 {
		return out, nil
	}
	var host types.Component
	if graph != nil && catalog.Component != nil {
		if node, held := graph.Spec.Nodes.Get(s.NodeID); held {
			host, _ = catalog.Component(node.Component)
		}
	}
	for name, component := range s.Recipe.Spec.Components.All() {
		reported, _ := s.RenderFactsOfComponent(name)
		facts, err := renderFactsOnContext(reported)
		if err != nil {
			return types.OrderedMap[types.TemplateComponent]{}, fmt.Errorf("component %q: %w", name, err)
		}
		_, exported := host.Spec.ExportedComponents.Get(name)
		out.Set(name, types.TemplateComponent{
			Exported:    exported,
			Uses:        append([]string{}, component.Uses...),
			RenderFacts: *facts,
		})
	}
	return out, nil
}

// ownFactsBehind returns the facts of the node's own render that stand behind one
// connection it makes: those of the components whose uses names the connection's
// socket, joined in the order the Recipe declares them.
//
// Every fact of its own render stands behind a connection no component is said to
// make: any of a node whose Recipe declares no components, one through a socket no
// uses names, and one an attachment drew, whatever its socket is called, because the
// workloads making that one are the attachment's.
func (r renderFactsRecord) ownFactsBehind(connection types.IREdge) []RenderFact {
	if types.EdgeDrawnByAttachment(connection.OriginFeature, connection.OriginFeatureInstance) {
		return r.own
	}
	var facts []RenderFact
	claimed := false
	for _, component := range r.components {
		if slices.Contains(component.sockets, connection.Socket) {
			claimed = true
			facts = append(facts, component.facts...)
		}
	}
	if !claimed {
		return r.own
	}
	return facts
}

// reachedBy returns what one connection made to the node carries of its record: all of
// it for a connection to the whole component, and the facts of the exported component
// alone for a connection naming one, where no attachment of the node adds its own.
//
// It is an error for a connection naming an exported component the node's Recipe does
// not declare. An empty set there would read as a component this build switches off.
func (r renderFactsRecord) reachedBy(connection types.EnrichedEdge) (renderFactsRecord, error) {
	if connection.ExportedComponent == "" {
		return r, nil
	}
	for _, component := range r.components {
		if component.name == connection.ExportedComponent {
			return renderFactsRecord{own: component.facts}, nil
		}
	}
	return renderFactsRecord{}, fmt.Errorf(
		"which of the workloads of %q the exported component %q is cannot be told, because the Recipe rendering it "+
			"declares no such component; render %q with a Recipe that declares its components, or connect to the whole of it",
		connection.Target, connection.ExportedComponent, connection.Target)
}
