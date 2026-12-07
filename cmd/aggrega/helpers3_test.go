// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/buildops"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestRunBuild_AnnotationBindingValidationError pins the annotation-
// binding validation error path: a Manifest that binds an annotation
// to a Feature the build's catalog does not hold halts the build with the
// binding-target condition, categorised OPS_ERROR.
func TestRunBuild_AnnotationBindingValidationError(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	writeFixture(t, filepath.Join(root, "aggregate.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: ann-test
  version: "1.0.0"
spec:
  components:
    api:
      type: core/server
      values:
        port: 8080
`)
	writeFixture(t, filepath.Join(root, "release.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: rel
  environment: testing
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    main:
      directory: ./dist/main
      components:
        api:
          infra:
            replicas: 1
`)
	// Manifest annotations binding to a non-existent Feature target.
	writeFixture(t, filepath.Join(root, "manifest.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: m
  version: 1.0.0
spec:
  mappings:
    features:
      annotations:
        "feature.myco/example":
          feature: core/nonexistent:1.0.0
          maps:
            values:
              - something
    components:
      type:
        core/server: server-recipe:1.0.0
`)
	catalogRoot := filepath.Join(root, "catalog")
	writeFixture(t, filepath.Join(catalogRoot, "components", "server.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/server
  labels:
    component.aggrega.ai/type: "server"
  version: 1.0.0
spec:
  schema:
    values:
      port: { type: integer }
`)
	writeHelmRendererPlugin(t, filepath.Join(catalogRoot, "providers"))
	writeFixture(t, filepath.Join(catalogRoot, "recipes", "server.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: server-recipe
  version: "1.0.0"
spec:
  capability: helm
  implements: core/server
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      c:
        image: x:latest
        ports:
          web: {{ .values.port }}
`)

	releasePath := filepath.Join(root, "release.yaml")
	catalogDirs := []string{catalogRoot}
	traceEnabled := false

	// The build pulls its own lockfile, so the binding rule is the first halt it
	// meets; a separate pull would halt on the same rule before the build began.
	err := dispatchBuildWithDiag(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}), releasePath, catalogDirs, traceEnabled,
		buildDiagOptions{}, rootedBuildOptions(t, root, buildops.RunOptions{AutoPull: true}), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("an annotation binding routed to a Feature the catalog does not hold must halt the build")
	}
	if !errors.Is(err, resolver.ErrAnnotationBindingTargetUnresolved()) {
		t.Fatalf("the halt must carry the binding-target condition; got %v", err)
	}
	// The halt reaches the caller as the resolver's own error; the category the
	// terminal prints is the one it converts to.
	var resolverErr *resolver.ResolverError
	if !errors.As(err, &resolverErr) {
		t.Fatalf("the halt must be the resolver's error; got %T", err)
	}
	if got := resolverErr.ToCompilerError().Category(); got != cerrors.OpsError {
		t.Errorf("category = %v, want %v", got, cerrors.OpsError)
	}
}

// TestRunBuild_MalformedAggregate pins the resolver-error path: a
// malformed Aggregate halts at Step 1 resolve.
func TestRunBuild_MalformedAggregate(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	writeFixture(t, filepath.Join(root, "aggregate.yaml"), `::: not yaml :::`)
	writeFixture(t, filepath.Join(root, "release.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: rel
  environment: testing
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries: {}
`)
	writeFixture(t, filepath.Join(root, "manifest.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: m
  version: 1.0.0
spec:
  mappings:
    components:
      type: {}
`)
	catalogRoot := filepath.Join(root, "catalog")
	writeHelmRendererPlugin(t, filepath.Join(catalogRoot, "providers"))

	releasePath := filepath.Join(root, "release.yaml")
	catalogDirs := []string{catalogRoot}
	traceEnabled := false

	err := dispatchBuild(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}), releasePath, catalogDirs, traceEnabled, os.Stderr, os.Stdout)
	if err == nil {
		t.Errorf("malformed aggregate should error at resolve")
	}
}

// TestRunBuild_CatalogExtendsError pins the extends-resolution error
// path: a Component declaring extends to a non-existent parent fails.
func TestRunBuild_CatalogExtendsError(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	catalogRoot := filepath.Join(root, "catalog")
	writeFixture(t, filepath.Join(catalogRoot, "components", "child.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: child
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  extends: nonexistent-parent
  schema: inherited
`)
	writeHelmRendererPlugin(t, filepath.Join(catalogRoot, "providers"))
	// Minimal release pointing to nothing — we expect failure earlier
	// at catalog extends resolution.
	writeFixture(t, filepath.Join(root, "release.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: rel
  environment: testing
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries: {}
`)

	releasePath := filepath.Join(root, "release.yaml")
	catalogDirs := []string{catalogRoot}
	traceEnabled := false

	err := dispatchBuild(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}), releasePath, catalogDirs, traceEnabled, os.Stderr, os.Stdout)
	if err == nil {
		t.Errorf("extends to nonexistent parent should error")
	}
}

// TestInspectReleaseFile_MissingFile pins the release-load error
// in inspectReleaseFile.
func TestInspectReleaseFile_MissingFile(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	// Catalog without the release.
	err := renderReleaseFile(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), "/nonexistent/release.yaml", nil, []string{tmp}, testInspectOptions(io.Discard))
	if err == nil {
		t.Errorf("missing release should error")
	}
}

// TestInspectReleaseFile_MalformedRelease pins the release-parse
// error path.
func TestInspectReleaseFile_MalformedRelease(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, "release.yaml"), "::: not yaml :::")
	catalogRoot := filepath.Join(root, "catalog")
	writeHelmRendererPlugin(t, filepath.Join(catalogRoot, "providers"))
	err := renderReleaseFile(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}), filepath.Join(root, "release.yaml"), nil, []string{catalogRoot}, testInspectOptions(io.Discard))
	if err == nil {
		t.Errorf("malformed release should error")
	}
}

// TestInspectReleaseFile_HappyPath pins the inspect happy path —
// release loads + pipeline runs to IR + feature listing prints.
func TestInspectReleaseFile_HappyPath(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	writeFixture(t, filepath.Join(root, "aggregate.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: insp-smoke
  version: "1.0.0"
spec:
  components:
    api:
      type: core/server
      values:
        port: 8080
`)
	writeFixture(t, filepath.Join(root, "release.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: rel
  environment: testing
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    main:
      directory: ./dist/main
      components:
        api:
          infra:
            replicas: 1
`)
	writeFixture(t, filepath.Join(root, "manifest.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: m
  version: 1.0.0
spec:
  mappings:
    components:
      type:
        core/server: server-recipe:1.0.0
`)
	catalogRoot := filepath.Join(root, "catalog")
	writeFixture(t, filepath.Join(catalogRoot, "components", "server.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/server
  labels:
    component.aggrega.ai/type: "server"
  version: 1.0.0
spec:
  schema:
    values:
      port: { type: integer }
`)
	writeHelmRendererPlugin(t, filepath.Join(catalogRoot, "providers"))
	writeFixture(t, filepath.Join(catalogRoot, "recipes", "server.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: server-recipe
  version: "1.0.0"
spec:
  capability: helm
  implements: core/server
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      c:
        image: x:latest
        ports:
          web: {{ .values.port }}
`)
	err := renderReleaseFile(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}), filepath.Join(root, "release.yaml"), nil, []string{catalogRoot}, testInspectOptions(io.Discard))
	if err != nil {
		t.Errorf("happy path: %v", err)
	}
}
