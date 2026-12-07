// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// repeatsGlobal adds one entry to each of the five lists through the append
// companions.
const repeatsGlobal = "workspace:\n  catalog_dirs_append: [./gcat]\n" +
	"plugins:\n" +
	"  providers_append:\n    - capability: compose\n      uri: provider/compose\n" +
	"  governance_append:\n    - uri: oci://h/g:1\n      role: label-transform\n" +
	"  linter_append:\n    - uri: oci://h/l:1\n" +
	"  importer_append:\n    - uri: importer/alpha:1.0.0\n"

// repeatsRoot writes the same five entries as base lists.
const repeatsRoot = "workspace:\n  catalog_dirs: [./gcat]\n" +
	"plugins:\n" +
	"  providers:\n    - capability: compose\n      uri: provider/compose\n" +
	"  governance:\n    - uri: oci://h/g:1\n      role: label-transform\n" +
	"  linter:\n    - uri: oci://h/l:1\n" +
	"  importer:\n    - uri: importer/alpha:1.0.0\n"

// resolveRepeats lays the global file at <scratch>/gcat/../global.yaml so that
// ./gcat names the same directory from both files, then resolves.
func resolveRepeats(t *testing.T, global, root string) (*workspaceconfig.ResolvedWorkspace, error) {
	t.Helper()
	scratch, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	globalPath := filepath.Join(scratch, "config.yaml")
	write(t, filepath.Join(scratch, "gcat", ".keep"), "")
	write(t, globalPath, global)
	// The root file sits in the scratch directory too, so ./gcat is one path.
	write(t, filepath.Join(scratch, workspaceconfig.ConfigFilename), root)
	return workspaceconfig.Resolve(scratch, "", frozenLookup(map[string]string{workspaceconfig.EnvConfigOverride: globalPath}))
}

// TestAnEntryListedAgainWithTheSameContentCountsOnce pins that an entry the
// cascade writes twice with exactly the same content, here a base list repeating
// what a farther file appended, is one entry at its first position in each of the
// five composed lists.
func TestAnEntryListedAgainWithTheSameContentCountsOnce(t *testing.T) {
	t.Parallel()
	rw, err := resolveRepeats(t, repeatsGlobal, repeatsRoot)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	cfg := rw.Config()
	if n := len(cfg.Workspace.CatalogDirs); n != 1 {
		t.Errorf("catalog_dirs = %v; want one entry", cfg.Workspace.CatalogDirs)
	}
	if n := len(cfg.Plugins.Providers); n != 1 {
		t.Errorf("providers = %+v; want one entry", cfg.Plugins.Providers)
	}
	if n := len(cfg.Plugins.Governance); n != 1 {
		t.Errorf("governance = %+v; want one entry", cfg.Plugins.Governance)
	}
	if n := len(cfg.Plugins.Linter); n != 1 {
		t.Errorf("linter = %+v; want one entry", cfg.Plugins.Linter)
	}
	if n := len(cfg.Plugins.Importer); n != 1 {
		t.Errorf("importer = %+v; want one entry", cfg.Plugins.Importer)
	}
}

// TestAnExactRepeatKeepsItsFirstPosition pins that the repeat is dropped and the
// first occurrence stays where it was, with the other entries' order unchanged.
func TestAnExactRepeatKeepsItsFirstPosition(t *testing.T) {
	t.Parallel()
	gov, _, _ := resolveLists(t,
		"plugins:\n  governance_append:\n    - uri: oci://h/a:1\n      role: label-transform\n    - uri: oci://h/b:1\n      role: label-transform\n",
		"plugins:\n  governance_append:\n    - uri: oci://h/c:1\n      role: label-transform\n    - uri: oci://h/a:1\n      role: label-transform\n",
		"")
	if want := []string{"oci://h/a:1", "oci://h/b:1", "oci://h/c:1"}; !reflect.DeepEqual(gov, want) {
		t.Errorf("governance = %v; want %v", gov, want)
	}
}

// TestTheSamePluginWithDifferentContentIsNotARepeat holds the controls: a
// capability bound twice with different content still halts, an importer named
// twice with different content still halts, and a governance plugin attached
// twice with different content keeps both attachments.
func TestTheSamePluginWithDifferentContentIsNotARepeat(t *testing.T) {
	t.Parallel()
	_, err := resolveRepeats(t,
		"plugins:\n  providers_append:\n    - capability: compose\n      uri: provider/compose\n",
		"plugins:\n  providers:\n    - capability: compose\n      uri: provider/compose-other\n")
	if !errors.Is(err, workspaceconfig.ErrDuplicateProviderCapability()) {
		t.Errorf("a capability bound to two providers: err = %v; want ErrDuplicateProviderCapability", err)
	}
	_, err = resolveRepeats(t,
		"plugins:\n  importer_append:\n    - uri: importer/alpha:1.0.0\n",
		"plugins:\n  importer:\n    - uri: importer/alpha:2.0.0\n")
	if !errors.Is(err, workspaceconfig.ErrDuplicateImporterAttachment()) {
		t.Errorf("an importer attached twice: err = %v; want ErrDuplicateImporterAttachment", err)
	}
	gov, _, _ := resolveLists(t,
		"plugins:\n  governance_append:\n    - uri: oci://h/a:1\n      role: label-transform\n",
		"plugins:\n  governance_append:\n    - uri: oci://h/a:1\n      role: label-transform\n      with:\n        settings:\n          k: v\n",
		"")
	if len(gov) != 2 {
		t.Errorf("governance = %v; want both attachments", gov)
	}
}

// resolveLists resolves a workspace whose root file, an optional nearer file and
// an optional global file carry the given content, and returns the composed
// governance, linter, importer, provider and catalog lists as uri/capability
// strings.
func resolveLists(t *testing.T, global, root, nearer string) (gov, lint, prov []string) {
	t.Helper()
	scratch, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rootDir := filepath.Join(scratch, "ws")
	nearDir := filepath.Join(rootDir, "svc")
	globalPath := filepath.Join(scratch, "machine", "config.yaml")
	write(t, filepath.Join(rootDir, workspaceconfig.ConfigFilename), "workspace: {}\n"+root)
	if nearer != "" {
		write(t, filepath.Join(nearDir, workspaceconfig.ConfigFilename), nearer)
	} else {
		write(t, filepath.Join(nearDir, ".keep"), "")
	}
	env := map[string]string{}
	if global != "" {
		write(t, globalPath, global)
		env[workspaceconfig.EnvConfigOverride] = globalPath
	}
	rw, err := workspaceconfig.Resolve(nearDir, "", frozenLookup(env))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	cfg := rw.Config()
	for _, r := range cfg.Plugins.Governance {
		gov = append(gov, r.URI)
	}
	for _, r := range cfg.Plugins.Linter {
		lint = append(lint, r.URI)
	}
	for _, r := range cfg.Plugins.Providers {
		prov = append(prov, r.Capability+"="+r.URI)
	}
	return gov, lint, prov
}
