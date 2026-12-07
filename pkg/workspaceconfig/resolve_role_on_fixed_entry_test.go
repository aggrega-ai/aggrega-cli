// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestRoleOnAFixedEntryAttachmentIsRefused proves that a `role` authored on an
// attachment of a list whose socket reads no role halts at load instead of loading and being ignored. The governance role is
// read on a `governance` entry only, so on a provider or importer entry it has no
// referent.
func TestRoleOnAFixedEntryAttachmentIsRefused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		list    string
		yaml    string
		refusal func() error
	}{
		{
			list:    "plugins.providers",
			yaml:    "workspace: {}\nplugins:\n  providers:\n    - capability: helm\n      uri: provider/helm:1\n      role: ir-verdict\n",
			refusal: workspaceconfig.ErrInertFieldOnProviderSocket,
		},
		{
			list:    "plugins.providers_append",
			yaml:    "workspace: {}\nplugins:\n  providers_append:\n    - capability: helm\n      uri: provider/helm:1\n      role: ir-verdict\n",
			refusal: workspaceconfig.ErrInertFieldOnProviderSocket,
		},
		{
			list:    "plugins.importer",
			yaml:    "workspace: {}\nplugins:\n  importer:\n    - uri: importer/compose:1\n      role: ir-verdict\n",
			refusal: workspaceconfig.ErrInertFieldOnImporterSocket,
		},
		{
			list:    "plugins.importer_append",
			yaml:    "workspace: {}\nplugins:\n  importer_append:\n    - uri: importer/compose:1\n      role: ir-verdict\n",
			refusal: workspaceconfig.ErrInertFieldOnImporterSocket,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.list, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write(t, filepath.Join(dir, ".aggrega-config.yaml"), tc.yaml)

			_, err := workspaceconfig.Resolve(dir, "")
			if err == nil {
				t.Fatalf("Resolve over a role on %s returned nil; expected a loud halt", tc.list)
			}
			if !errors.Is(err, tc.refusal()) {
				t.Fatalf("halt on %s must carry the inert-field condition of its socket; got: %v", tc.list, err)
			}
		})
	}
}

// TestRoleOnAGovernanceEntryStillLoads is the control for the table above: the
// role is read on a governance entry, so the same key there is not refused.
func TestRoleOnAGovernanceEntryStillLoads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, ".aggrega-config.yaml"),
		"workspace: {}\nplugins:\n  governance:\n    - uri: oci://h/gov:1\n      role: ir-verdict\n")
	if _, err := workspaceconfig.Resolve(dir, ""); err != nil {
		t.Fatalf("a governance entry carrying a role must load: %v", err)
	}
}

// TestCapabilityOnAnImporterEntryKeepsItsOwnRefusal pins that the importer list
// still refuses a capability binding through the cross-cutting condition, and a
// provider entry's capability stays read.
func TestCapabilityOnAnImporterEntryKeepsItsOwnRefusal(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, ".aggrega-config.yaml"),
		"workspace: {}\nplugins:\n  importer:\n    - capability: compose\n      uri: importer/compose:1\n")
	_, err := workspaceconfig.Resolve(dir, "")
	if !errors.Is(err, workspaceconfig.ErrCapabilityOnCrossCuttingSocket()) {
		t.Fatalf("a capability on an importer entry must halt as before; got: %v", err)
	}
	dir = t.TempDir()
	write(t, filepath.Join(dir, ".aggrega-config.yaml"),
		"workspace: {}\nplugins:\n  providers:\n    - capability: helm\n      uri: provider/helm:1\n")
	if _, err := workspaceconfig.Resolve(dir, ""); err != nil {
		t.Fatalf("a capability on a provider entry must load: %v", err)
	}
}
