// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lintops

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

const successLineCleanComponent = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/compute/api-server
  version: 1.0.0
  labels:
    component.aggrega.ai/category: compute
    component.aggrega.ai/type: server
spec:
  schema:
    values:
      type: object
`

const successLineAdvisoryComponent = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: BadName
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  schema:
    values:
      type: object
`

// runSuccessLine lints one entity written under a fresh workspace and returns
// what the run wrote to its standard output and its diagnostic stream, and its
// verdict.
func runSuccessLine(t *testing.T, rel, content string) (out, diag string, err error) {
	t.Helper()
	root := t.TempDir()
	for path, body := range map[string]string{
		filepath.Join(root, workspaceconfig.ConfigFilename): "workspace: {}\n",
		filepath.Join(root, rel):                            content,
	} {
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr != nil {
			t.Fatalf("mkdir: %v", mkErr)
		}
		if wErr := os.WriteFile(path, []byte(body), 0o644); wErr != nil {
			t.Fatalf("write: %v", wErr)
		}
	}
	rw, rErr := workspaceconfig.Resolve(root, root)
	if rErr != nil {
		t.Fatalf("resolve workspace: %v", rErr)
	}
	var stdout, stderr bytes.Buffer
	err = RunEntity(t.Context(), Config{
		EntityPath:     filepath.Join(root, rel),
		PolicyResolver: func(_ string, ws bool) bool { return ws },
		Workspace:      rw,
		Out:            &stdout,
		DiagOut:        &stderr,
	})
	return stdout.String(), stderr.String(), err
}

// TestLintPrintsNoSuccessLineBesideAnAdvisory lints an entity that draws one
// advisory finding and asserts the run prints the finding, prints no success
// line beside it, and still returns no error: the exit code stays clean over
// advice.
func TestLintPrintsNoSuccessLineBesideAnAdvisory(t *testing.T) {
	out, diag, err := runSuccessLine(t, "component.yaml", successLineAdvisoryComponent)
	if err != nil {
		t.Fatalf("an advisory finding failed the run: %v", err)
	}
	if !strings.Contains(diag, "warn:") {
		t.Fatalf("precondition: the fixture drew no advisory finding, so the assertion below is vacuous\nstdout: %q\nstderr: %q", out, diag)
	}
	if strings.Contains(out, "lint passed") || strings.Contains(diag, "lint passed") {
		t.Errorf("a success line printed beside a finding\nstdout: %q\nstderr: %q", out, diag)
	}
}

// TestLintPrintsTheSuccessLineWhenClean asserts a run that printed no finding
// still prints the success line naming the entity.
func TestLintPrintsTheSuccessLineWhenClean(t *testing.T) {
	out, diag, err := runSuccessLine(t, "example/compute/api-server.yaml", successLineCleanComponent)
	if err != nil {
		t.Fatalf("a clean entity failed the run: %v", err)
	}
	if diag != "" {
		t.Fatalf("precondition: the clean fixture drew output on the diagnostic stream: %q", diag)
	}
	if want := "lint passed: example/compute/api-server\n"; out != want {
		t.Errorf("stdout = %q; want %q", out, want)
	}
}
