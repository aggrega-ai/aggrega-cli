// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compilerops"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// joinedRefusalFiles is a Release whose Manifest holds one annotation binding
// routing two paths its Feature does not declare, and a second binding naming a
// Feature the catalog does not hold: three objections the resolver joins into one
// refusal.
var joinedRefusalFiles = map[string]string{
	"aggregate.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: joined
  version: "1.0.0"
spec:
  components:
    api:
      type: core/server
      values:
        port: 8080
`,
	"manifest.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: m
  version: 1.0.0
spec:
  mappings:
    components:
      type:
        core/server: server-recipe:1.0.0
    features:
      annotations:
        feature.myco/pool:
          feature: core/db-pool:1.0.0
          maps:
            values:
              - no_such_one
            infra:
              - no_such_two
        feature.myco/ghost:
          feature: core/nonexistent:1.0.0
          maps:
            values:
              - something
`,
	"release.yaml": `apiVersion: aggrega.ai/v1beta1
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
`,
	"catalog/components/server.yaml": `apiVersion: aggrega.ai/v1beta1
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
`,
	"catalog/features/db-pool.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: core/db-pool
  version: "1.0.0"
spec:
  schema:
    values:
      db_name: { type: string, default: "d" }
    infra:
      pool_size: { type: integer, default: 1 }
`,
	"catalog/recipes/server.yaml": `apiVersion: aggrega.ai/v1beta1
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
`,
}

// TestJoinedRefusalPrintsEveryObjection validates the Release above and counts
// the heads the report prints for the refusal's condition. Two routes of one
// binding and a second unresolvable binding are three objections, so three heads
// print, one per objection, and the concise summary counts all three.
//
// 🔴 PLANTED DEFECT: collapse the resolver diagnostics a joined refusal publishes
// to its first element and the detailed report prints one head.
func TestJoinedRefusalPrintsEveryObjection(t *testing.T) {
	root := t.TempDir()
	for name, body := range joinedRefusalFiles {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("make %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	code, ok := cerrors.ShortCodeOf(resolver.ErrAnnotationBindingTargetUnresolved())
	if !ok {
		t.Fatal("the annotation-binding refusal carries no short code, so no head can name it")
	}
	rw, err := workspaceconfig.Resolve(root, root, func(string) string { return "" })
	if err != nil {
		t.Fatalf("resolve the workspace: %v", err)
	}
	catalog := []string{filepath.Join(root, "catalog")}
	release := filepath.Join(root, "release.yaml")

	var diag, out bytes.Buffer
	err = validateRelease(t.Context(), rw, release, catalog, compilerops.VerbosityDetailed, false, false, &diag, &out)
	if err == nil {
		t.Fatalf("a Release with three refused routes validated clean\n%s", diag.String())
	}
	got := diag.String()
	if n := strings.Count(got, code); n != 3 {
		t.Errorf("the report names %s %d time(s), want 3, one per objection\nfull report:\n%s", code, n, got)
	}
	for _, want := range []string{"no_such_one", "no_such_two", "core/nonexistent"} {
		if !strings.Contains(got, want) {
			t.Errorf("the report does not name %q\nfull report:\n%s", want, got)
		}
	}
}
