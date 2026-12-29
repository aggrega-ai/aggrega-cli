// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/irtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// spellBag renders a provides bag as its keys in the order it holds them.
func spellBag(bag types.OrderedMap[string]) string {
	return strings.Join(bag.Keys(), " ")
}

// TestExportedComponentConnectionViews holds every view the render gives of a
// connection, for one reaching the whole component, one reaching a component it
// exports and one reaching an exported component that lists keys the target never
// produced. The bag's order is the target's own in each.
func TestExportedComponentConnectionViews(t *testing.T) {
	t.Parallel()

	provides := NodeProvides{
		"dify":     inboundProvides("protocol", "http", "port", "5001", "host", "dify", "undeclared", "x"),
		"frontend": inboundProvides("selector", "app=frontend"),
	}
	declared := NodeDeclaredProvides{
		"dify":     {"protocol": true, "host": true, "port": true, "console_host": true},
		"frontend": {"selector": true},
	}

	for _, tc := range []struct {
		name     string
		exported string
		lists    []string
		uses     string
		boundary string
	}{
		{name: "the whole component", uses: "protocol port host", boundary: "protocol port host undeclared"},
		{name: "one it exports", exported: "api", lists: []string{"host", "port"}, uses: "port host", boundary: "port host"},
		{name: "one whose keys the target did not produce", exported: "console", lists: []string{"console_host"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			edge := irtest.ConformingEdge(t, types.IREdge{
				Source: "frontend", Target: "dify", Socket: "apis", Alias: "main",
				ExportedComponent: tc.exported, ExportedProvides: tc.lists,
				SocketDeclaration: types.SocketDeclarationDeclared,
			})
			graph := inboundGraph([]string{"dify", "frontend"}, edge)

			uses := AssembleEnrichedUses("frontend", graph, provides, declared)
			out, held := uses.Get("main")
			if !held {
				t.Fatal("the consumer has no connection main")
			}
			if out.ExportedComponent != tc.exported || spellBag(out.Provides) != tc.uses {
				t.Errorf("uses: got %q reading [%s]; want %q reading [%s]",
					out.ExportedComponent, spellBag(out.Provides), tc.exported, tc.uses)
			}

			inbound := AssembleInboundEdges("dify", graph, provides, declared)
			if len(inbound) != 1 {
				t.Fatalf("the target has %d callers; want 1", len(inbound))
			}
			if inbound[0].ExportedComponent != tc.exported || spellBag(inbound[0].Provides) != "selector" {
				t.Errorf("used_by: got %q with the caller's [%s]; want %q with [selector]",
					inbound[0].ExportedComponent, spellBag(inbound[0].Provides), tc.exported)
			}

			view := EnrichedEdgeViewFromIREdge(edge, provides)
			if view.ExportedComponent != tc.exported || spellBag(view.Provides) != tc.boundary {
				t.Errorf("boundary view: got %q reading [%s]; want %q reading [%s]",
					view.ExportedComponent, spellBag(view.Provides), tc.exported, tc.boundary)
			}
		})
	}
}

// TestExportedComponentConnectionWithoutItsKeysPanics tells an exported
// connection that may read nothing from one whose keys were never filled in. The
// list is no part of the serialized graph, so a graph decoded from its bytes
// holds none, and reading it as empty would hand every consumer nothing.
func TestExportedComponentConnectionWithoutItsKeysPanics(t *testing.T) {
	t.Parallel()

	provides := NodeProvides{"dify": inboundProvides("host", "dify")}
	edge := types.IREdge{Source: "frontend", Target: "dify", Socket: "apis", Alias: "main", ExportedComponent: "worker"}

	edge.ExportedProvides = []string{}
	if got := EnrichedEdgeViewFromIREdge(edge, provides); got.Provides.Len() != 0 {
		t.Errorf("a connection that may read no key reads [%s]", spellBag(got.Provides))
	}

	edge.ExportedProvides = nil
	defer func() {
		if said := fmt.Sprint(recover()); !strings.Contains(said, `"frontend"`) || !strings.Contains(said, `"dify.worker"`) {
			t.Errorf("a connection whose keys were never filled in must panic naming its two ends; got: %s", said)
		}
	}()
	EnrichedEdgeViewFromIREdge(edge, provides)
}

// TestExportedComponentLinkReads records reads of two connections that share
// their two nodes and their socket, and asks each edge which keys it linked: each
// answers for the keys it may read, and an edge reaching the whole component for
// all of them.
func TestExportedComponentLinkReads(t *testing.T) {
	t.Parallel()

	provides := NodeProvides{"dify": inboundProvides("host", "h", "console_host", "c", "port", "5001")}
	edge := func(exported string, lists ...string) types.IREdge {
		return irtest.ConformingEdge(t, types.IREdge{
			Source: "frontend", Target: "dify", Socket: "apis", Alias: "main",
			ExportedComponent: exported, ExportedProvides: lists,
			SocketDeclaration: types.SocketDeclarationDeclared,
		})
	}
	links := newCrossBoundaryLinks()
	links.read[linkTripleOf(edge(""))] = map[string]bool{"host": true, "console_host": true}

	for _, tc := range []struct {
		name string
		edge types.IREdge
		want []string
	}{
		{name: "the whole component", edge: edge(""), want: []string{"host", "console_host"}},
		{name: "api", edge: edge("api", "host", "port"), want: []string{"host"}},
		{name: "console", edge: edge("console", "console_host"), want: []string{"console_host"}},
	} {
		if got := links.readKeys(tc.edge, provides); !slices.Equal(got, tc.want) {
			t.Errorf("%s: linked keys %v; want %v", tc.name, got, tc.want)
		}
	}
}
