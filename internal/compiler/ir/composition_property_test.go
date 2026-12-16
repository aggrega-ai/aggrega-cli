// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir_test

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The properties here hold the graph a composition builds to against the graph
// its documents describe: the components it holds, the connections between
// them, and the order of both. Each drawn composition is built through the
// topology build and the graph assembly, from its documents, and compared with
// the expected graph the generator states independently of the build. A
// composition whose module's export list loops is held to the halt the
// topology build makes of it instead, since it draws no graph.

// compositionBuild is what one composition builds to.
type compositionBuild struct {
	topology *topology.TopologyResult
	graph    *types.IRGraph
}

// buildComposition builds a composition's documents through the topology build
// and the graph assembly, and reports whether the composition built. Every
// drawn composition is one both accept, but one whose expected graph records a
// module's export list that loops, which the topology build refuses as it
// merges that module. The property fails where either halts on a composition
// it accepts, and where the topology build ends otherwise than with
// reexport-cycle on one it refuses.
//
// The documents reach the build as a topology test hands them over, through
// propgen.DocumentInputs; the build is called here rather than through the
// topology tests' own builder, which an external package cannot reach. Each
// module the Aggregate imports is served from the composition by the reference
// the import names.
func buildComposition(t *rapid.T, c propgen.Composition) (compositionBuild, bool) {
	t.Helper()
	res, release := propgen.DocumentInputs(t, c.Aggregate, c.Release)
	lookup := resolver.CatalogLookup{Component: propgen.CompositionCatalog()}
	loader := func(ref string, _ map[string]any) (*types.Aggregate, string, map[string]any, error) {
		for _, m := range c.Modules {
			if m.Type == ref {
				return propgen.MustAggregate(t, m.Document), ref, nil, nil
			}
		}
		return nil, "", nil, errors.New("the composition imports no module " + ref)
	}
	topo, err := topology.Build(topology.BuildConfig{
		ResolveResult:    res,
		Release:          release,
		CatalogLookup:    lookup,
		LoadSubAggregate: loader,
	})
	if c.Expected.ExportsLoop {
		if !errors.Is(err, topology.ErrReexportCycle()) {
			t.Fatalf("the topology build ended with %v on a composition whose module's export list loops, want reexport-cycle\n%s", err, documents(c))
		}
		return compositionBuild{}, false
	}
	if err != nil {
		t.Fatalf("the topology build halted on a composition it accepts: %v\n%s", err, documents(c))
	}
	graph, _, _, err := ir.BuildIRContext(t.Context(), ir.BuildIRConfig{
		Topology:      topo,
		ResolveResult: res,
		CatalogLookup: lookup,
	})
	if err != nil {
		t.Fatalf("the graph assembly halted on a composition it accepts: %v\n%s", err, documents(c))
	}
	return compositionBuild{topology: topo, graph: graph}, true
}

// documents prints a composition's documents for a failure message.
func documents(c propgen.Composition) string {
	out := "Aggregate:\n" + c.Aggregate
	for _, m := range c.Modules {
		out += "module " + m.Type + ":\n" + m.Document
	}
	if c.Release != "" {
		out += "Release:\n" + c.Release
	}
	return out
}

func topologyEdges(edges []topology.NormalizedEdge) []propgen.ExpectedEdge {
	out := make([]propgen.ExpectedEdge, len(edges))
	for i, e := range edges {
		out[i] = propgen.ExpectedEdge{
			Source: e.Source, Target: e.Target, Socket: e.Socket, Alias: e.Alias,
			OriginFeatureInstance: e.OriginFeatureInstance, OriginRelease: e.OriginRelease,
		}
	}
	return out
}

func graphEdges(edges []types.IREdge) []propgen.ExpectedEdge {
	out := make([]propgen.ExpectedEdge, len(edges))
	for i, e := range edges {
		out[i] = propgen.ExpectedEdge{
			Source: e.Source, Target: e.Target, Socket: e.Socket, Alias: e.Alias,
			OriginFeatureInstance: e.OriginFeatureInstance, OriginRelease: e.OriginRelease,
		}
	}
	return out
}

// multiset counts each connection of edges.
func multiset(edges []propgen.ExpectedEdge) map[propgen.ExpectedEdge]int {
	out := map[propgen.ExpectedEdge]int{}
	for _, e := range edges {
		out[e]++
	}
	return out
}

func set(ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// TestGraphNodesAreTheAuthoredActiveComponents holds that the graph's nodes
// are exactly the components the documents declare whose `active` keeps them,
// the Aggregate's own and every imported module's, and that the components
// declared `active: false` are exactly the ones the topology records as
// removed, in the order the documents declare them.
func TestGraphNodesAreTheAuthoredActiveComponents(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		c := propgen.Compositions().Draw(t, "composition")
		b, built := buildComposition(t, c)
		if !built {
			return
		}
		want := set(c.Expected.Nodes)
		if got := b.graph.Spec.Nodes.Keys(); !maps.Equal(set(got), want) {
			t.Fatalf("graph nodes %q, want the active components %q\n%s", got, c.Expected.Nodes, documents(c))
		}
		if got := b.topology.Nodes.Keys(); !maps.Equal(set(got), want) {
			t.Fatalf("topology nodes %q, want the active components %q\n%s", got, c.Expected.Nodes, documents(c))
		}
		if got := b.topology.Pruned.Keys(); !slices.Equal(got, c.Expected.Pruned) {
			t.Fatalf("removed components %q, want the components declared inactive %q\n%s", got, c.Expected.Pruned, documents(c))
		}
	})
}

// TestGraphEdgesAreTheAuthoredConnections holds that the topology's edges and
// the graph's are, connection for connection, the ones the documents' blocks
// and the Release's entries draw: no connection is lost, added or redirected.
// A Release entry naming a target other than the one the connection it
// configures was written with leaves that connection as written.
func TestGraphEdgesAreTheAuthoredConnections(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		c := propgen.Compositions().Draw(t, "composition")
		b, built := buildComposition(t, c)
		if !built {
			return
		}
		want := multiset(c.Expected.Edges)
		topo, graph := topologyEdges(b.topology.Edges), graphEdges(b.graph.Spec.Edges)
		if !maps.Equal(multiset(topo), want) {
			t.Fatalf("topology edges %+v, want %+v\n%s", topo, c.Expected.Edges, documents(c))
		}
		if !maps.Equal(multiset(graph), want) {
			t.Fatalf("graph edges %+v, want %+v\n%s", graph, c.Expected.Edges, documents(c))
		}
		for _, conflict := range c.Expected.Conflicting {
			at := func(edges []propgen.ExpectedEdge) []propgen.ExpectedEdge {
				var out []propgen.ExpectedEdge
				for _, e := range edges {
					if e.Source == conflict.Source && e.Socket == conflict.Socket && e.Alias == conflict.Alias {
						out = append(out, e)
					}
				}
				return out
			}
			declared := at(c.Expected.Edges)
			if len(declared) == 0 {
				t.Fatalf("the expected graph lists a conflicting Release entry %+v that configures no connection", conflict)
			}
			for _, built := range []struct {
				stage string
				edges []propgen.ExpectedEdge
			}{{"topology", topo}, {"graph", graph}} {
				if got := at(built.edges); !slices.Equal(got, declared) {
					t.Fatalf("a Release entry naming %q moved the %s's connection %s/%s/%s: got %+v, want %+v\n%s",
						conflict.Target, built.stage, conflict.Source, conflict.Socket, conflict.Alias, got, declared, documents(c))
				}
			}
		}
	})
}

// TestGraphEdgesFollowAuthorOrder holds that the graph's nodes come in author
// order and its edges in the order the documents write them: component by
// component, each component's own block, then its attachments' blocks, then
// those of the attachments its subsystems apply, then those of the attachments
// the Release's boundaries apply, each block socket by socket and entry by
// entry; then the connections the Release's entries create, component by
// component.
func TestGraphEdgesFollowAuthorOrder(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		c := propgen.Compositions().Draw(t, "composition")
		b, built := buildComposition(t, c)
		if !built {
			return
		}
		if got := b.graph.Spec.Nodes.Keys(); !slices.Equal(got, c.Expected.Nodes) {
			t.Fatalf("graph nodes in the order %q, want %q\n%s", got, c.Expected.Nodes, documents(c))
		}
		if got := topologyEdges(b.topology.Edges); !slices.Equal(got, c.Expected.Edges) {
			t.Fatalf("topology edges in the order %+v, want %+v\n%s", got, c.Expected.Edges, documents(c))
		}
		if got := graphEdges(b.graph.Spec.Edges); !slices.Equal(got, c.Expected.Edges) {
			t.Fatalf("graph edges in the order %+v, want %+v\n%s", got, c.Expected.Edges, documents(c))
		}
	})
}
