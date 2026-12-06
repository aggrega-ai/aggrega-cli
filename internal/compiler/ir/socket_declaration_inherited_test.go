// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// inheritedSocketSelector is the selector both the authored and the inherited
// declarations carry, so the two cells compare one entry.
const inheritedSocketSelector = "component.aggrega.ai/type=stateful-server"

const (
	inheritedBaseName    = "core/base-server"
	inheritedBaseVersion = "1.0.0"
	inheritedChildName   = "core/compute/api-server"
)

func inheritedServerLabels() types.OrderedMap[string] {
	labels := types.OrderedMap[string]{}
	labels.Set(types.ComponentTypeLabel, "server")
	return labels
}

func inheritedSocketUses() types.OrderedMap[types.UsesSchemaEntry] {
	uses := types.OrderedMap[types.UsesSchemaEntry]{}
	uses.Set("databases", types.UsesSchemaEntry{Selector: inheritedSocketSelector, Required: true})
	return uses
}

func inheritedPostgres() types.Component {
	labels := types.OrderedMap[string]{}
	labels.Set(types.ComponentTypeLabel, "stateful-server")
	return types.Component{
		Metadata: types.ComponentMetadata{Name: "core/datastore/postgres", Version: "2.0.0", Labels: labels},
	}
}

// authoredDeclarationCatalog serves core/compute/api-server declaring the
// `databases` socket itself.
func authoredDeclarationCatalog() resolver.CatalogLookup {
	return resolver.CatalogLookup{
		Component: func(typeURI string) (types.Component, bool) {
			switch typeURI {
			case inheritedChildName:
				return types.Component{
					Metadata: types.ComponentMetadata{Name: inheritedChildName, Version: "1.0.0", Labels: inheritedServerLabels()},
					Spec:     types.ComponentSpec{UsesSchema: inheritedSocketUses()},
				}, true
			case "core/datastore/postgres":
				return inheritedPostgres(), true
			}
			return types.Component{}, false
		},
	}
}

// inheritedBaseYAML and inheritedChildYAML are the catalog entities of an
// extending Component: the base declares the `databases` socket, the child
// declares none and names its base through extends.
const inheritedBaseYAML = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/base-server
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: server
spec:
  schema: {}
  usesSchema:
    databases:
      selector: component.aggrega.ai/type=stateful-server
      required: true
`

const inheritedChildYAMLFmt = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/compute/api-server
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: server
spec:
  extends: %s
  schema: inherited
`

// inheritedLoadKind names the production catalog path that serves the extending
// Component.
type inheritedLoadKind string

const (
	// inheritedLoadEager reads the catalog directory whole and resolves extends
	// over it.
	inheritedLoadEager inheritedLoadKind = "eager"
	// inheritedLoadLazy reads the entities a build asks for, as a build does.
	inheritedLoadLazy inheritedLoadKind = "lazy"
)

// inheritedDeclarationCatalog serves core/compute/api-server as a production
// catalog serves an extending Component: base and child are written as catalog
// files, the catalog resolves the child's extends link itself, and the lookup
// is the catalog's. extends is spelled as authored, version suffix included.
func inheritedDeclarationCatalog(t *testing.T, extends string, kind inheritedLoadKind) resolver.CatalogLookup {
	t.Helper()
	ws := t.TempDir()
	dir := filepath.Join(ws, "catalog")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for name, body := range map[string]string{
		"base.yaml":  inheritedBaseYAML,
		"child.yaml": fmt.Sprintf(inheritedChildYAMLFmt, extends),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	var served resolver.CatalogLookup
	switch kind {
	case inheritedLoadEager:
		cat, err := catalog.LoadAll(ws, dir)
		if err != nil {
			t.Fatalf("catalog.LoadAll: %v", err)
		}
		if errs := cat.ResolveAllExtends(); len(errs) != 0 {
			t.Fatalf("ResolveAllExtends(extends %q): %v", extends, errs)
		}
		served = cat.CatalogLookup()
	case inheritedLoadLazy:
		lazy := catalog.NewLazyLookup(ws, ".aggrega/cache", []string{dir}, nil)
		cl := closure.Closure{Entities: []closure.ResolvedRef{{URI: inheritedChildName + ":1.0.0"}}}
		if errs := lazy.ResolveClosureExtends(t.Context(), cl, lazy.DefaultLibraries().Schemas); len(errs) != 0 {
			t.Fatalf("ResolveClosureExtends(extends %q): %v", extends, errs)
		}
		served = lazy.AsCatalogLookup()
	default:
		t.Fatalf("unknown load kind %q", kind)
	}

	return resolver.CatalogLookup{
		Component: func(typeURI string) (types.Component, bool) {
			if typeURI == "core/datastore/postgres" {
				return inheritedPostgres(), true
			}
			return served.Component(typeURI)
		},
	}
}

// socketDeclarationOfAuthoredEdge builds one Aggregate-authored `databases`
// edge from the api server to the database node and returns the declaration
// marker the IR carries for it.
func socketDeclarationOfAuthoredEdge(t *testing.T, lookup resolver.CatalogLookup) string {
	t.Helper()
	nodes := types.OrderedMap[*topology.TopologyNode]{}
	nodes.Set("api", &topology.TopologyNode{InstanceID: "api", ComponentType: inheritedChildName, Labels: inheritedServerLabels()})
	nodes.Set("main-db", &topology.TopologyNode{InstanceID: "main-db", ComponentType: "core/datastore/postgres"})

	graph, _, _, err := ir.BuildIRContext(t.Context(), ir.BuildIRConfig{
		Topology: &topology.TopologyResult{
			Nodes:              nodes,
			Edges:              []topology.NormalizedEdge{{Source: "api", Target: "main-db", Socket: "databases", Alias: "edge"}},
			FeatureAttachments: map[string][]topology.FeatureAttachment{},
		},
		ResolveResult: &resolver.ResolveResult{
			Aggregate:     &types.Aggregate{Metadata: types.AggregateMetadata{Name: "test-app", Version: "1.0.0"}},
			Manifest:      &types.Manifest{Metadata: types.ManifestMetadata{Version: "1.0.0"}},
			BoundaryInfra: map[string]*resolver.BoundaryInfra{"api": {BoundaryPath: "local/default"}},
		},
		CatalogLookup:   lookup,
		CompilerVersion: "0.1.0",
	})
	if err != nil {
		t.Fatalf("buildIR: %v", err)
	}
	if len(graph.Spec.Edges) != 1 {
		t.Fatalf("edge count = %d, want 1", len(graph.Spec.Edges))
	}
	return graph.Spec.Edges[0].SocketDeclaration
}

// assertInheritedSocketMatchesAuthored checks that a socket a Component inherits
// through extends carries the same declaration marker on a drawn edge as the
// socket would if the Component authored it itself.
func assertInheritedSocketMatchesAuthored(t *testing.T, extends string, kind inheritedLoadKind) {
	t.Helper()
	authored := authoredDeclarationCatalog()
	inherited := inheritedDeclarationCatalog(t, extends, kind)

	wantMarker := socketDeclarationOfAuthoredEdge(t, authored)
	gotMarker := socketDeclarationOfAuthoredEdge(t, inherited)
	if wantMarker != types.SocketDeclarationDeclared {
		t.Fatalf("authored edge marker = %q, want %q", wantMarker, types.SocketDeclarationDeclared)
	}
	if gotMarker != wantMarker {
		t.Errorf("inherited edge marker = %q, authored = %q", gotMarker, wantMarker)
	}
}

// TestBuildIR_InheritedSocketResolvesLikeAnAuthoredOne pins that a socket
// inherited through a plain extends resolves like one the entity authored, on
// both catalog paths.
func TestBuildIR_InheritedSocketResolvesLikeAnAuthoredOne(t *testing.T) {
	t.Parallel()
	for _, kind := range []inheritedLoadKind{inheritedLoadEager, inheritedLoadLazy} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			assertInheritedSocketMatchesAuthored(t, inheritedBaseName, kind)
		})
	}
}

// TestBuildIR_InheritedSocketThroughAVersionSuffixedExtends pins the same
// equivalence when the extends reference carries a version suffix, spelled
// <name>:<version> as an author writes it.
func TestBuildIR_InheritedSocketThroughAVersionSuffixedExtends(t *testing.T) {
	t.Parallel()
	for _, kind := range []inheritedLoadKind{inheritedLoadEager, inheritedLoadLazy} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			assertInheritedSocketMatchesAuthored(t, inheritedBaseName+":"+inheritedBaseVersion, kind)
		})
	}
}
