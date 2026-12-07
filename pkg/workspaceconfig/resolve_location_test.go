// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig_test

import (
	"errors"
	"path/filepath"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestWorkspaceConfigRefusalNamesContributingLayer pins that a workspace
// configuration refusal over a composed list names the configuration file that
// wrote the offending entry. Each row lays the offender in the nearer file and a
// clean entry in the farther one, so a refusal naming the farther file, or
// naming none, fails; the control rows lay the offender in the farther file with
// a clean entry appended by the nearer one, so a refusal naming the file that
// contributed last fails too.
func TestWorkspaceConfigRefusalNamesContributingLayer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		files    map[string]string
		refusal  func() error
		wantFile string
	}{
		{
			name: "a capability bound twice, the second binding in the nearer file",
			files: map[string]string{
				"root":   "plugins:\n  providers:\n    - capability: helm\n      uri: provider/helm:1\n",
				"nearer": "plugins:\n  providers_append:\n    - capability: helm\n      uri: provider/helm-alt:1\n",
			},
			refusal:  workspaceconfig.ErrDuplicateProviderCapability,
			wantFile: "nearer",
		},
		{
			name: "a capability bound twice, both bindings in the farther file",
			files: map[string]string{
				"root":   "plugins:\n  providers:\n    - capability: helm\n      uri: provider/helm:1\n    - capability: helm\n      uri: provider/helm-alt:1\n",
				"nearer": "plugins:\n  providers_append:\n    - capability: compose\n      uri: provider/compose:1\n",
			},
			refusal:  workspaceconfig.ErrDuplicateProviderCapability,
			wantFile: "root",
		},
		{
			name: "a capability on the linter socket, in the nearer file",
			files: map[string]string{
				"root":   "plugins:\n  linter:\n    - uri: linter/a:1\n",
				"nearer": "plugins:\n  linter_append:\n    - capability: lint-it\n",
			},
			refusal:  workspaceconfig.ErrCapabilityOnCrossCuttingSocket,
			wantFile: "nearer",
		},
		{
			name: "a capability on the linter socket, in the farther file",
			files: map[string]string{
				"root":   "plugins:\n  linter:\n    - capability: lint-it\n",
				"nearer": "plugins:\n  linter_append:\n    - uri: linter/a:1\n",
			},
			refusal:  workspaceconfig.ErrCapabilityOnCrossCuttingSocket,
			wantFile: "root",
		},
		{
			name: "a with on a provider binding, in the nearer file",
			files: map[string]string{
				"root":   "plugins:\n  providers:\n    - capability: helm\n      uri: provider/helm:1\n",
				"nearer": "plugins:\n  providers_append:\n    - capability: compose\n      uri: provider/compose:1\n      with:\n        settings:\n          k: v\n",
			},
			refusal:  workspaceconfig.ErrInertFieldOnProviderSocket,
			wantFile: "nearer",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l, _, err := layImporterDuplicateWorkspace(t, tc.files)
			if err == nil {
				t.Fatalf("the layers resolved; want the refusal %v", tc.refusal())
			}
			if !errors.Is(err, tc.refusal()) {
				t.Fatalf("refused for another reason than the planted one: %v", err)
			}
			at, located := cerrors.LocatedAt(err)
			if !located {
				t.Fatalf("the refusal names no file; want %s", l.file(tc.wantFile))
			}
			if want := l.file(tc.wantFile); at.File != want {
				t.Errorf("the refusal names %q; want the file that wrote the offending entry, %q", at.File, want)
			}
		})
	}
}

// TestRegistryAliasRefusalsNameTheirFileWhereTheyHoldOne pins the two registry
// alias refusals that do not arise over a composed list. Registering an alias
// another host holds is refused while editing one document, which is where that
// other entry is written, so the refusal names it. A token matching two entries
// is read over the composed registries, whose entries carry no record of the
// layer that wrote them, so that refusal names no file.
func TestRegistryAliasRefusalsNameTheirFileWhereTheyHoldOne(t *testing.T) {
	t.Parallel()
	t.Run("registering an alias another host holds names the edited file", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), workspaceconfig.ConfigFilename)
		if err := workspaceconfig.UpsertRegistry(path, workspaceconfig.RegistryConfig{Host: "a.example.com", Name: "shared"}); err != nil {
			t.Fatalf("seed the first alias: %v", err)
		}
		err := workspaceconfig.UpsertRegistry(path, workspaceconfig.RegistryConfig{Host: "b.example.com", Name: "shared"})
		if !errors.Is(err, workspaceconfig.ErrDuplicateRegistryAlias()) {
			t.Fatalf("the second alias was not refused as a duplicate: %v", err)
		}
		at, located := cerrors.LocatedAt(err)
		if !located || at.File != path {
			t.Errorf("the refusal names %q (located %v); want %q", at.File, located, path)
		}
	})
	t.Run("a token matching two entries names no file", func(t *testing.T) {
		t.Parallel()
		cfg := workspaceconfig.Config{Registries: []workspaceconfig.RegistryConfig{
			{Host: "a.example.com", Name: "shared"},
			{Host: "b.example.com", Name: "shared"},
		}}
		_, err := cfg.ResolveRegistry("shared")
		if !errors.Is(err, workspaceconfig.ErrAmbiguousRegistryAlias()) {
			t.Fatalf("the token was not refused as ambiguous: %v", err)
		}
		if at, located := cerrors.LocatedAt(err); located {
			t.Errorf("the refusal names %q; the composed registries carry no layer to name", at.File)
		}
	})
}
