// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/embeddedentities"
)

// TestNodeWalksFollowTheAggregatesDeclarationOrder pins, through the real pull
// and build, that the renderer's node walks visit nodes in the order the
// Aggregate declares its components, not in the order a Release's boundary lists
// them nor alphabetically. Both components fail the Component's assertion; the
// Aggregate declares `zeta` then `alpha` and the Release's boundary lists
// `alpha` first, so the halt must name `zeta` only. (The compose provider
// sorts its own service keys, so an assembled file cannot show the walk order.)
// It is a pinning test of existing behaviour, green by design.
func TestNodeWalksFollowTheAggregatesDeclarationOrder(t *testing.T) {
	embeddedentities.Require(t)
	t.Parallel()
	root := t.TempDir()
	catalogDir := filepath.Join(root, "catalog")
	writeFixture(t, filepath.Join(catalogDir, "component/example/compute/web/1.0.0/component.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/compute/web
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
    component.aggrega.ai/category: compute
spec:
  assertions:
    always-fails: '{{ fail "refused" }}'
  schema:
    infra:
      image:
        type: string
        default: "nginx:1.27"
`)
	writeFixture(t, filepath.Join(catalogDir, "recipe/compose/web/1.0.0/recipe.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: web
  version: 1.0.0
spec:
  capability: compose
  implements: example/compute/web:1.0.0
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      main:
        image: "{{ optional .infra `+"`image` `nginx:1.27`"+` }}"
`)
	writeFixture(t, filepath.Join(root, "aggregate.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: site
  version: "1.0.0"
spec:
  components:
    zeta:
      type: example/compute/web
    alpha:
      type: example/compute/web
`)
	writeFixture(t, filepath.Join(root, "manifest.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: site-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        example/compute/web:1.0.0: compose/web:1.0.0
`)
	rel := filepath.Join(root, "release.yaml")
	writeFixture(t, rel, `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: site-release
  environment: testing
  version: "1.0.0"
spec:
  aggregate: site
  manifest: site-manifest
  boundaries:
    app:
      directory: app
      components:
        alpha: {}
        zeta: {}
`)
	if err := pullRun(context.Background(), pullConfig{
		ws:          resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}),
		ReleasePath: rel,
		CatalogDirs: []string{catalogDir},
		DiagOut:     io.Discard,
		Out:         io.Discard,
		diag:        buildDiagOptions{quiet: true},
	}); err != nil {
		t.Fatalf("pull: %v", err)
	}
	err := dispatchBuildInRoot(t, resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}),
		rel, []string{catalogDir}, false, io.Discard, io.Discard)
	if err == nil {
		t.Fatal("a build whose Component assertion always fails succeeded")
	}
	printed := formatCompilerError(err)
	if !strings.Contains(printed, "zeta") || strings.Contains(printed, "alpha") {
		t.Errorf("want the halt to name the first declared component zeta only, got:\n%s", printed)
	}
}
