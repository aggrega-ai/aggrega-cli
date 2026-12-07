// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import (
	"errors"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// TestGovernanceRoleRefusalNamesTheFileThatWroteTheAttachment pins the role
// check's attribution directly. The config schema enumerates the roles, so a file
// carrying an unknown one is refused by the schema first and this check, the
// layer behind it, is reached only through a list assembled in code.
func TestGovernanceRoleRefusalNamesTheFileThatWroteTheAttachment(t *testing.T) {
	t.Parallel()
	governance := []PluginRef{
		{URI: "governance/a:1", Role: "ir-verdict"},
		{URI: "governance/b:1", Role: "no-such-role"},
	}
	written := []attachmentEntry{
		{file: "/ws/.aggrega-config.yaml", key: "plugins.governance", index: 0, uri: "governance/a:1"},
		{file: "/ws/svc/.aggrega-config.yaml", key: "plugins.governance_append", index: 0, uri: "governance/b:1"},
	}
	err := checkGovernanceRoles(governance, written)
	if !errors.Is(err, ErrGovernanceRoleInvalid()) {
		t.Fatalf("the unknown role was not refused as invalid: %v", err)
	}
	at, located := cerrors.LocatedAt(err)
	if !located || at.File != "/ws/svc/.aggrega-config.yaml" {
		t.Errorf("the refusal names %q (located %v); want the file that wrote the second attachment", at.File, located)
	}
	if _, located := cerrors.LocatedAt(checkGovernanceRoles(governance, written[:1])); located {
		t.Errorf("a record that does not line up with the list must name no file")
	}
}
