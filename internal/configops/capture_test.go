// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package configops_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/configops"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// captureGlobalAt adds a catalog directory, a provider binding, a
// label-transform governance attachment, a linter attachment and an importer
// through the `_append` companions.
func captureGlobalAt(t *testing.T) string {
	t.Helper()
	return "workspace:\n  catalog_dirs_append: [" + t.TempDir() + "]\n" +
		"plugins:\n" +
		"  providers_append:\n    - capability: compose\n      uri: provider/compose\n" +
		"  governance_append:\n    - uri: oci://h/g-global:1\n      role: label-transform\n" +
		"  linter_append:\n    - uri: oci://h/l-global:1\n" +
		"  importer_append:\n    - uri: importer/alpha:1.0.0\n"
}

// listsOf returns the five composed lists.
func listsOf(cfg workspaceconfig.Config) [5]any {
	return [5]any{cfg.Plugins.Providers, cfg.Plugins.Governance, cfg.Plugins.Linter, cfg.Plugins.Importer, cfg.Workspace.CatalogDirs}
}

// TestCaptureOverAGlobalAppendCompanionResolvesWithoutDuplicates freezes a
// workspace over a global file that adds entries through the `_append`
// companions, then resolves again with the global file still present. The
// captured file writes each list as its base list, which replaces the global
// file's value for it, so the second resolution yields the first one's lists.
func TestCaptureOverAGlobalAppendCompanionResolvesWithoutDuplicates(t *testing.T) {
	rw, wsPath, globalPath := workspaceAt(t, "workspace:\n  catalog_dirs: []\n", captureGlobalAt(t))
	before := listsOf(rw.Config())

	if _, err := configops.Capture(rw, configops.CaptureOptions{AllPlugins: true}); err != nil {
		t.Fatalf("Capture: %v", err)
	}

	lookup := frozenLookup(map[string]string{workspaceconfig.EnvConfigOverride: globalPath})
	again, err := workspaceconfig.Resolve(filepath.Dir(wsPath), "", lookup)
	if err != nil {
		t.Fatalf("second resolve with the global layer present: %v", err)
	}
	if got := listsOf(again.Config()); !reflect.DeepEqual(got, before) {
		t.Errorf("lists after capture = %v; want the first resolve's %v", got, before)
	}
}

// TestCaptureWithAnEmptyGlobalFileYieldsTheSameLists pins the other half of what
// a capture promises: the captured file over a global file that adds nothing
// carries the entries the global file had supplied.
func TestCaptureWithAnEmptyGlobalFileYieldsTheSameLists(t *testing.T) {
	rw, wsPath, globalPath := workspaceAt(t, "workspace:\n  catalog_dirs: []\n", captureGlobalAt(t))
	before := listsOf(rw.Config())

	if _, err := configops.Capture(rw, configops.CaptureOptions{AllPlugins: true}); err != nil {
		t.Fatalf("Capture: %v", err)
	}
	// A global file named explicitly must exist, so it is emptied, not removed.
	if err := os.WriteFile(globalPath, nil, 0o644); err != nil {
		t.Fatalf("empty the global file: %v", err)
	}

	lookup := frozenLookup(map[string]string{workspaceconfig.EnvConfigOverride: globalPath})
	alone, err := workspaceconfig.Resolve(filepath.Dir(wsPath), "", lookup)
	if err != nil {
		t.Fatalf("resolve the captured file over an empty global file: %v", err)
	}
	if got := listsOf(alone.Config()); !reflect.DeepEqual(got, before) {
		t.Errorf("lists from the captured file alone = %v; want %v", got, before)
	}
}
