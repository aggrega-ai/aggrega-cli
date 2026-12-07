// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package buildops

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compilerops"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// runWithPull runs a build whose automatic fill is the supplied one.
func runWithPull(t *testing.T, pull Pull) error {
	t.Helper()
	root := t.TempDir()
	releasePath := filepath.Join(root, "release.yaml")
	writeFixture(t, releasePath, "kind: Release\n")
	rw, err := workspaceconfig.ResolveWithoutGlobal(root, root, func(string) string { return "" })
	if err != nil {
		t.Fatalf("resolving the probe workspace: %v", err)
	}
	_, runErr := Run(context.Background(), Config{
		Workspace:   rw,
		ReleasePath: releasePath,
		CatalogDirs: []string{root},
		Options:     RunOptions{AutoPull: true},
		Pull:        pull,
		DiagOut:     io.Discard,
		Out:         io.Discard,
	})
	return runErr
}

// TestBuildInterruptedDuringAutoPullMatchesCancellation holds a build withdrawn
// while its automatic fill is in flight and requires the cancellation to stay
// matchable as the cause. The sentence the build reports is pinned apart from
// this check, in TestBuildInterruptedDuringAutoPullNamesTheStop.
func TestBuildInterruptedDuringAutoPullMatchesCancellation(t *testing.T) {
	err := runWithPull(t, func(context.Context, bool, bool, pipeline.Options, io.Writer, io.Writer) (*compilerops.PreviewResult, error) {
		return nil, context.Canceled
	})
	if err == nil {
		t.Fatal("a build whose fill was withdrawn reported success")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the cancellation is no longer matchable as the cause: %v", err)
	}
}

// TestBuildInterruptedDuringAutoPullNamesTheStop holds a build withdrawn while its
// automatic fill is in flight to a sentence saying the build stopped before the
// lockfile was written. It asserts the rendered text only; the cancellation's
// identity is pinned in TestBuildInterruptedDuringAutoPullMatchesCancellation.
func TestBuildInterruptedDuringAutoPullNamesTheStop(t *testing.T) {
	err := runWithPull(t, func(context.Context, bool, bool, pipeline.Options, io.Writer, io.Writer) (*compilerops.PreviewResult, error) {
		return nil, context.Canceled
	})
	if err == nil {
		t.Fatal("a build whose fill was withdrawn reported success")
	}
	if got := err.Error(); got == context.Canceled.Error() || strings.HasPrefix(got, "auto-pull:") {
		t.Errorf("the build ended with the bare cancellation or the fill's prefix: %q", got)
	}
	if !strings.Contains(err.Error(), "stopped before the lockfile was written") {
		t.Errorf("the build does not say it stopped before the lockfile was written: %v", err)
	}
}

// TestBuildFailedDuringAutoPullMatchesCause requires a fill that failed for a
// reason other than cancellation to stay matchable as its cause.
func TestBuildFailedDuringAutoPullMatchesCause(t *testing.T) {
	cause := errors.New("registry refused the pull")
	err := runWithPull(t, func(context.Context, bool, bool, pipeline.Options, io.Writer, io.Writer) (*compilerops.PreviewResult, error) {
		return nil, cause
	})
	if !errors.Is(err, cause) {
		t.Fatalf("the failure is not matchable as the cause: %v", err)
	}
}

// TestBuildFailedDuringAutoPullKeepsItsWrap pins the wrap a non-cancellation fill
// failure has always carried. It asserts the rendered text only.
func TestBuildFailedDuringAutoPullKeepsItsWrap(t *testing.T) {
	cause := errors.New("registry refused the pull")
	err := runWithPull(t, func(context.Context, bool, bool, pipeline.Options, io.Writer, io.Writer) (*compilerops.PreviewResult, error) {
		return nil, cause
	})
	if err == nil {
		t.Fatal("a failed fill reported success")
	}
	if got, want := err.Error(), "auto-pull: registry refused the pull"; got != want {
		t.Errorf("a non-cancellation failure changed its wrap: %q, want %q", got, want)
	}
}
