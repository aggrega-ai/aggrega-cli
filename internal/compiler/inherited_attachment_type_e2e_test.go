// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compiler_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/analyzer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	aerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// A Release entry for one component may leave an attachment's type out to
// configure the attachment of the same name the Aggregate declares on that
// component, and the attachment then carries the Aggregate's type. When that
// entry carries a dependency block, the connection it draws is one the attached
// Feature's socket wires, exactly as when the Aggregate's own entry carries the
// block, so the graph records it with the attachment's type and every reader of
// the connection answers as it does for the typed entry.
//
// Each fixture below is written twice, with the Release entry naming the type
// and leaving it out. The two must build alike, and each fixture's one fault is
// the property its test reads.

// inheritedDeclared is the Aggregate's declaration of the attachment on api: its
// type, and no dependency block of its own.
var inheritedDeclared = "      features:\n        shared_backend:\n" + typeLine("core/shared-backend", 10)

// inheritedReleaseEntry is the Release's entry for the attachment on api,
// carrying the dependency block, with its type written when typed is true.
func inheritedReleaseEntry(typed bool) string {
	body := ""
	if typed {
		body = typeLine("core/shared-backend", 14)
	}
	return noTypeRelease("          features:\n            shared_backend:\n" + body + indent(sharedBackendUses, 14))
}

// inheritedEntries names the two ways the Release entry is written.
var inheritedEntries = []struct {
	name  string
	typed bool
}{
	{"the Release entry names the type", true},
	{"the Release entry inherits the type", false},
}

// inheritedCatalog copies the shared-backend fixture catalog into a fresh
// directory and writes each override over it, keyed by the path inside the
// catalog.
func inheritedCatalog(t *testing.T, overrides map[string]string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(noTypeCatalog, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(noTypeCatalog, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o600)
	})
	if err != nil {
		t.Fatalf("copy the fixture catalog: %v", err)
	}
	for rel, body := range overrides {
		if err := os.WriteFile(filepath.Join(dst, rel), []byte(body), 0o600); err != nil {
			t.Fatalf("write the catalog override %s: %v", rel, err)
		}
	}
	return dst
}

// inheritedWorkspace writes one fixture: the Aggregate with apiBody spliced
// under api, the Release entry, the type-mapped Manifest and the catalog with
// the overrides written over it.
func inheritedWorkspace(t *testing.T, apiBody string, typed bool, overrides map[string]string) pipelinetest.Input {
	t.Helper()
	in := writeNoTypeWorkspace(t, noTypeWorkspace{
		noTypeAggregate(inheritedDeclared + apiBody), inheritedReleaseEntry(typed), noTypeTypeMappedManifest, noTypeCatalog,
	})
	in.CatalogPaths = []string{inheritedCatalog(t, overrides)}
	return in
}

// edgeOf returns the graph's edge from api through backend under alias.
func edgeOf(t *testing.T, graph *types.IRGraph, alias string) types.IREdge {
	t.Helper()
	for _, e := range graph.Spec.Edges {
		if e.Source == "api" && e.Socket == "backend" && e.Alias == alias {
			return e
		}
	}
	t.Fatalf("the graph holds no edge api -backend/%s->; edges: %+v", alias, graph.Spec.Edges)
	return types.IREdge{}
}

// apiComponent is core/api with usesBlock spliced in as its usesSchema, or no
// usesSchema at all when usesBlock is empty.
func apiComponent(usesBlock string) string {
	uses := ""
	if usesBlock != "" {
		uses = "  usesSchema:\n" + usesBlock
	}
	return `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/api
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "server"
spec:
  inject: ["env"]
` + uses + `  schema:
    infra:
      port: { type: integer, default: 8080 }
    provides:
      host: { type: string, required: true }
      port: { type: integer, required: true }
`
}

// sharedBackendFeature is core/shared-backend declaring its backend socket
// with selector.
func sharedBackendFeature(selector string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: core/shared-backend
  version: "1.0.0"
spec:
  interoperability:
    conflictsWith: []
  usesSchema:
    backend:
      selector: "` + selector + `"
      inject: [env]
`
}

// TestAReleaseEntryInheritingItsTypeDrawsAConnectionOfThatFeature proves the
// graph's record of the connection: its origin is the attachment's Feature type
// and its socket is declared by that Feature, whether the Release entry names
// the type or inherits it. The component's own connection, drawn beside it
// through the same socket, keeps no origin.
//
// The socket declaration has a fixture of its own: core/api declares no backend
// socket, so the connection's socket is declared only if it is read on the
// Feature.
func TestAReleaseEntryInheritingItsTypeDrawsAConnectionOfThatFeature(t *testing.T) {
	t.Parallel()

	own := indent("uses:\n  backend:\n    own:\n      target: db\n", 6)
	for _, entry := range inheritedEntries {
		entry := entry
		t.Run(entry.name+"/origin", func(t *testing.T) {
			t.Parallel()
			res := pipelinetest.Build(t, inheritedWorkspace(t, own, entry.typed, nil))
			drawn := edgeOf(t, res.IRGraph, "primary")
			if drawn.OriginFeature != "core/shared-backend" || drawn.OriginFeatureInstance != "shared_backend" {
				t.Errorf("the attachment's connection records origin %q from %q, want core/shared-backend from shared_backend",
					drawn.OriginFeature, drawn.OriginFeatureInstance)
			}
			if mine := edgeOf(t, res.IRGraph, "own"); mine.OriginFeature != "" || mine.OriginFeatureInstance != "" {
				t.Errorf("the component's own connection records origin %q from %q, want none",
					mine.OriginFeature, mine.OriginFeatureInstance)
			}
		})
		t.Run(entry.name+"/socket declaration", func(t *testing.T) {
			t.Parallel()
			res := pipelinetest.Build(t, inheritedWorkspace(t, "", entry.typed, map[string]string{
				"components/api.yaml": apiComponent(""),
			}))
			if got := edgeOf(t, res.IRGraph, "primary").SocketDeclaration; got != types.SocketDeclarationDeclared {
				t.Errorf("socket declaration = %q, want %q: the attached Feature declares backend",
					got, types.SocketDeclarationDeclared)
			}
		})
	}
}

// originReadingRecipe is api-recipe with one more variable, which renders the
// origin the render context gives api's connection primary.
const originReadingRecipe = `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: api-recipe
  version: "1.0.0"
spec:
  capability: compose
  implements: core/api
  provides:
    host: "{{ .context.instance_id }}"
    port: 8080
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      main:
        image: api:1.0
        variables:
          DB_HOST: "{{ .context.inject.env.DB_HOST }}"
          DB_ORIGIN: '{{ index .context.uses.primary "origin_feature" }}'
        ports:
          p: 8080
    services:
      api:
        type: ClusterIP
        ports:
          p: 8080
`

// TestAReleaseEntryInheritingItsTypeRendersTheConnectionsOrigin proves the
// render context names the attachment's Feature as the origin of the connection
// it draws, which is what a template telling one Feature's connections from
// another's compares.
func TestAReleaseEntryInheritingItsTypeRendersTheConnectionsOrigin(t *testing.T) {
	t.Parallel()

	for _, entry := range inheritedEntries {
		entry := entry
		t.Run(entry.name, func(t *testing.T) {
			t.Parallel()
			res := pipelinetest.Build(t, inheritedWorkspace(t, "", entry.typed, map[string]string{
				"recipes/api-recipe.yaml": originReadingRecipe,
			}))
			const path = "dist/cluster/compose/docker-compose.yaml"
			if body := string(res.Artifacts[path]); !strings.Contains(body, "DB_ORIGIN: core/shared-backend") {
				t.Errorf("%s does not render the connection's origin as core/shared-backend:\n%s", path, body)
			}
		})
	}
}

// TestAReleaseEntryInheritingItsTypeIsHeldToItsFeaturesSocket proves the rules
// over the finished graph read the connection on the attached Feature's socket:
// the Feature's selector is what its target must satisfy, and the slots core/api
// declares on its own backend socket are not the connection's to fill.
func TestAReleaseEntryInheritingItsTypeIsHeldToItsFeaturesSocket(t *testing.T) {
	t.Parallel()

	for _, entry := range inheritedEntries {
		entry := entry
		t.Run(entry.name+"/the Feature's selector", func(t *testing.T) {
			t.Parallel()
			// core/api declares no backend socket; the Feature's selector names a
			// label db does not carry.
			_, err := pipelinetest.BuildE(t, inheritedWorkspace(t, "", entry.typed, map[string]string{
				"components/api.yaml":          apiComponent(""),
				"features/shared-backend.yaml": sharedBackendFeature("component.aggrega.ai/type=queue"),
			}))
			if !errors.Is(err, analyzer.ErrSelectorViolation()) {
				t.Fatalf("want the selector violation the Feature's socket declares; got: %s", aerrors.CauseChain(err))
			}
		})
		t.Run(entry.name+"/the component's slots", func(t *testing.T) {
			t.Parallel()
			pipelinetest.Build(t, inheritedWorkspace(t, "", entry.typed, map[string]string{
				"components/api.yaml": apiComponent(`    backend:
      selector: "component.aggrega.ai/type=stateful-server"
      inject: ["env"]
      featuresSchema:
        credential:
          required: true
`),
			}))
		})
	}
}
