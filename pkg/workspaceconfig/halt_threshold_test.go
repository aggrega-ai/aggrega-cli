// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/deprecation"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// resolveHaltThreshold resolves a global layer that sets the halt threshold
// beneath a workspace layer carrying workspaceBuild, and returns the resolution.
func resolveHaltThreshold(t *testing.T, workspaceBuild string) (*workspaceconfig.ResolvedWorkspace, error) {
	t.Helper()
	global := filepath.Join(t.TempDir(), "global.yaml")
	write(t, global, "build:\n  halt_on_deprecated_severity: error\n")
	root := t.TempDir()
	write(t, filepath.Join(root, ".aggrega-config.yaml"), "workspace: {}\n"+workspaceBuild)
	return workspaceconfig.Resolve(root, "", frozenLookup(map[string]string{"AGGREGA_CONFIG": global}))
}

// TestInheritedHaltThresholdCanBeSwitchedOffByAWorkspace holds that a workspace
// layer can write an explicit "no halt" over a threshold the global layer set.
func TestInheritedHaltThresholdCanBeSwitchedOffByAWorkspace(t *testing.T) {
	t.Parallel()
	rw, err := resolveHaltThreshold(t, "build:\n  halt_on_deprecated_severity: none\n")
	if errors.Is(err, workspaceconfig.ErrConfigInvalid()) {
		t.Fatalf("the switched-off value must be accepted by the configuration schema; got: %v", err)
	}
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	got := deprecation.Severity(rw.Config().Build.HaltOnDeprecatedSeverity)
	if got != deprecation.HaltThresholdNone {
		t.Errorf("effective threshold: got %q; want %q (the workspace layer wins over the global one)", got, deprecation.HaltThresholdNone)
	}
	for _, recorded := range []deprecation.Severity{
		deprecation.SeverityWarning, deprecation.SeverityError, deprecation.SeverityRetracted,
	} {
		if herr := deprecation.HaltFor("api is deprecated", recorded, got); herr != nil {
			t.Errorf("a switched-off threshold must halt on nothing; %s produced: %v", recorded, herr)
		}
	}
}

// TestOmittedThresholdStillInherits holds that a workspace layer that leaves the
// threshold out keeps the global layer's value.
func TestOmittedThresholdStillInherits(t *testing.T) {
	t.Parallel()
	rw, err := resolveHaltThreshold(t, "build: {}\n")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got := rw.Config().Build.HaltOnDeprecatedSeverity; got != "error" {
		t.Errorf("effective threshold: got %q; want %q inherited from the global layer", got, "error")
	}
}
