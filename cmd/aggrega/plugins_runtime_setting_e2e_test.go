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
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// The test in this file drives the plugins.runtime workspace setting through the
// real pull and build, over the compose provider the compiler carries inside it:
// a plugin nobody in the workspace authors, whose limits only the setting can
// change.

// runtimeSettingWorkspace lays down an offline workspace rendering one Component
// through the compose provider, its configuration carrying runtimeBlock under
// plugins (empty for none).
func runtimeSettingWorkspace(t *testing.T, root, runtimeBlock string) (catalogDir, releasePath string) {
	t.Helper()
	config := "workspace: {}\noffline: true"
	if runtimeBlock != "" {
		config += "\nplugins:\n  runtime:\n" + runtimeBlock
	}
	writeWorkspaceConfig(t, root, config)
	catalogDir = filepath.Join(root, "catalog")
	writeFixture(t, filepath.Join(catalogDir, "component/acme/web/1.0.0/component.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: acme/web
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec: {}
`)
	writeFixture(t, filepath.Join(catalogDir, "recipe/compose/web/1.0.0/recipe.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: web
  version: 1.0.0
spec:
  capability: compose
  implements: acme/web:1.0.0
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      main:
        image: "web:1"
`)
	writeFixture(t, filepath.Join(root, "aggregate.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: runtime-app
  version: 1.0.0
spec:
  components:
    web:
      type: acme/web:1.0.0
`)
	writeFixture(t, filepath.Join(root, "manifest.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: runtime-manifest
  version: 1.0.0
spec:
  mappings:
    components:
      type:
        acme/web:1.0.0: compose/web:1.0.0
`)
	releasePath = filepath.Join(root, "release.yaml")
	writeFixture(t, releasePath, `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: runtime-release
  environment: local
  version: 1.0.0
spec:
  aggregate: runtime-app
  manifest: runtime-manifest
  boundaries:
    main:
      directory: out
      components:
        web: {}
`)
	return catalogDir, releasePath
}

// TestPluginsRuntimeSettingGovernsACorePluginsCeiling builds one workspace three
// ways: with no setting, which builds under the compose provider's own limits;
// with a plugins.runtime entry lowering its execution ceiling to 1 ms, which the
// guest's own start-up alone passes, so the build halts on the ceiling and the
// halt names the setting; and with an entry raising it to 300000 ms over an
// entry for the same plugin's memory, which builds. The halting row proves the
// setting reaches a plugin the compiler carries, whose entity the workspace
// cannot edit; the raising row proves an entry the build reads leaves a plugin
// that finishes within its limits building as before.
func TestPluginsRuntimeSettingGovernsACorePluginsCeiling(t *testing.T) {
	embeddedentities.Require(t)
	t.Parallel()
	run := func(t *testing.T, runtimeBlock string) error {
		t.Helper()
		root := t.TempDir()
		catalogDir, rel := runtimeSettingWorkspace(t, root, runtimeBlock)
		if err := pullRun(context.Background(), pullConfig{
			ws:          resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}),
			ReleasePath: rel,
			CatalogDirs: []string{catalogDir},
			DiagOut:     io.Discard,
			Out:         io.Discard,
			diag:        buildDiagOptions{quiet: true},
		}); err != nil {
			return err
		}
		return dispatchBuildInRoot(t, resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}),
			rel, []string{catalogDir}, false, io.Discard, io.Discard)
	}

	t.Run("no setting builds", func(t *testing.T) {
		t.Parallel()
		if err := run(t, ""); err != nil {
			t.Fatalf("the workspace must build under the provider's own limits:\n%s", formatCompilerError(err))
		}
	})
	t.Run("a 1 ms ceiling halts naming the setting", func(t *testing.T) {
		t.Parallel()
		err := run(t, "    - uri: provider/compose\n      timeoutMs: 1\n")
		if err == nil {
			t.Fatal("the build passed a 1 ms execution ceiling the setting set; the setting did not reach the provider")
		}
		// Which of the provider's calls first runs past 1 ms depends on the
		// machine, so the halt is matched on the ceiling, not on the call.
		const ceiling = "ran past its 1ms execution ceiling and was cancelled"
		if !cerrors.ChainContains(err, ceiling) || !cerrors.ChainContains(err, `plugin "provider/compose`) {
			t.Fatalf("the halt must be the setting's 1 ms ceiling on the compose provider (%q):\n%s", ceiling, formatCompilerError(err))
		}
		if printed := formatCompilerError(err); !strings.Contains(printed, "a plugins.runtime entry in .aggrega-config.yaml") {
			t.Errorf("the printed halt must name the workspace setting that raises the ceiling:\n%s", printed)
		}
	})
	t.Run("a raised ceiling builds", func(t *testing.T) {
		t.Parallel()
		if err := run(t, "    - uri: provider/compose\n      timeoutMs: 300000\n      maxMemoryPages: 8192\n"); err != nil {
			t.Fatalf("the workspace must build under the raised limits:\n%s", formatCompilerError(err))
		}
	})
}
