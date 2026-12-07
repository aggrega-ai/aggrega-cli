// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestWorkspaceAnchorFaultSeesTheCwdFallback pins that the helper's anchor check
// tells a root anchored by a `workspace:` block from the start-directory
// fallback, which carries the same root.
func TestWorkspaceAnchorFaultSeesTheCwdFallback(t *testing.T) {
	bare, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rw, err := workspaceconfig.Resolve(bare, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if rw.Marker() != workspaceconfig.MarkerCWD || rw.Root() != bare {
		t.Fatalf("premise: want the cwd fallback at %s, got marker %v root %s", bare, rw.Marker(), rw.Root())
	}
	if fault := workspaceAnchorFault(rw, bare); !strings.Contains(fault, "`workspace:` block") {
		t.Fatalf("fault for the cwd fallback = %q, want one naming the missing `workspace:` block", fault)
	}

	anchored, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(anchored, workspaceconfig.ConfigFilename)
	if err := os.WriteFile(cfg, []byte("workspace: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rw, err = workspaceconfig.Resolve(anchored, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if fault := workspaceAnchorFault(rw, anchored); fault != "" {
		t.Fatalf("fault for an anchored root = %q, want none", fault)
	}
}

// TestWorkspaceAnchorFaultAcceptsAHeuristicMarker pins that a root anchored by
// an Aggregate, Release or Manifest file is anchored, not the start-directory
// fallback, so a test authoring such a root with a config lacking a `workspace:`
// block is not refused.
func TestWorkspaceAnchorFaultAcceptsAHeuristicMarker(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "release.yaml"), []byte("kind: Release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rw, err := workspaceconfig.Resolve(root, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if fault := workspaceAnchorFault(rw, root); fault != "" {
		t.Fatalf("fault for a root anchored by release.yaml = %q, want none", fault)
	}
}
