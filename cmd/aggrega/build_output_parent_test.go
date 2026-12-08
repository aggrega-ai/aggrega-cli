// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/artifactout"
)

// dryRunReportedPaths runs a dry run of the dry-run fixture's Release with the
// flag state given and returns the host path of every artifact its report names,
// in report order.
func dryRunReportedPaths(t *testing.T, root string, flags *buildFlags) []string {
	t.Helper()
	releasePath, catalogDir := dryRunFixture(t, root, "")
	primeDryRunLockfile(t, root, releasePath, catalogDir)
	ws := resolveTempWorkspace(t, tempWorkspaceOptions{Root: root})

	flags.dryRun = true
	var out, diag bytes.Buffer
	if err := dispatchBuildWithDiag(context.Background(), ws, releasePath, []string{catalogDir}, false,
		buildDiagOptions{}, buildRunOptions(flags), &diag, &out); err != nil {
		t.Fatalf("the dry run must complete the render: %v\ndiagnostics:\n%s", err, diag.String())
	}
	var paths []string
	for _, line := range strings.Split(out.String(), "\n") {
		if p, ok := strings.CutPrefix(line, "==> "); ok {
			paths = append(paths, strings.TrimSuffix(p, " <=="))
		}
	}
	if len(paths) == 0 {
		t.Fatalf("the dry run reported no artifacts, so no path can be compared; got:\n%s", out.String())
	}
	return paths
}

// TestBuildDryRunOutputParentNamesThePathsBeneathIt pins what --output-parent
// changes: each would-be path sits beneath <parent>/<default directory name>, the
// directory the daemon composes for the same parent. The paired row, without the
// flag, keeps the paths beneath the workspace root's own default directory.
func TestBuildDryRunOutputParentNamesThePathsBeneathIt(t *testing.T) {
	t.Parallel()

	t.Run("with the flag", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		parent := filepath.Join(root, "sub")
		want := artifactout.DefaultOutputDirIn(parent) + string(filepath.Separator)
		for _, p := range dryRunReportedPaths(t, root, &buildFlags{outputParent: parent}) {
			if !strings.HasPrefix(p, want) {
				t.Errorf("the dry run named %s, outside %s", p, want)
			}
		}
	})

	t.Run("without the flag", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		want := artifactout.DefaultOutputDirIn(root) + string(filepath.Separator)
		for _, p := range dryRunReportedPaths(t, root, &buildFlags{}) {
			if !strings.HasPrefix(p, want) {
				t.Errorf("the dry run named %s, outside %s", p, want)
			}
		}
	})
}

// TestBuildRunOptionsResolvesARelativeOutputParentAgainstTheWorkingDirectory
// holds the rule the flag's help states: like --policy-input, a relative
// directory resolves against the directory the command runs in.
func TestBuildRunOptionsResolvesARelativeOutputParentAgainstTheWorkingDirectory(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	got := buildRunOptions(&buildFlags{dryRun: true, outputParent: "sub"}).OutDir
	if want := artifactout.DefaultOutputDirIn(filepath.Join(cwd, "sub")); got != want {
		t.Errorf("OutDir = %q, want %q", got, want)
	}
}

// TestBuildOutputParentWithoutDryRunIsRefused pins that --output-parent is
// accepted only beside --dry-run, and that a refused invocation writes nothing.
// The paired invocation with --dry-run gets past the check and fails later for a
// reason of its own, so a check that refused the flag unconditionally fails the
// row.
func TestBuildOutputParentWithoutDryRunIsRefused(t *testing.T) {
	t.Parallel()
	parent := filepath.Join(t.TempDir(), "sub")
	execute := func(args ...string) error {
		c := newBuildCmd()
		c.SetOut(io.Discard)
		c.SetErr(io.Discard)
		c.SetArgs(append([]string{"--release", "release.yaml", "--output-parent", parent}, args...))
		return c.Execute()
	}

	const refusal = "needs --dry-run"
	err := execute()
	if err == nil {
		t.Fatal("--output-parent without --dry-run was accepted; a writing build naming an output parent is not offered")
	}
	for _, want := range []string{"--output-parent", "--dry-run", refusal} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q: %v", want, err)
		}
	}
	if _, serr := os.Stat(parent); !os.IsNotExist(serr) {
		t.Errorf("the refused invocation touched %s (stat error: %v)", parent, serr)
	}

	err = execute("--dry-run")
	if err == nil {
		t.Fatal("the paired invocation succeeded with no release file, so it cannot show where the check sits")
	}
	if strings.Contains(err.Error(), refusal) {
		t.Errorf("the refusal fired with --dry-run given; it must gate only the unpaired flag: %v", err)
	}
}
