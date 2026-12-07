// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// The proofs below park a catalog walk inside a read of a named pipe, so they are
// built only where the standard library can create one.

//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package compilerops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestResolveClosureEndsTheCatalogWalkWhenTheContextIsCancelled pins that a stop
// reaches the walks of the catalog directories a closure resolution starts with:
// the one the link check runs, and the one the mapping-table check runs after it.
// Each is parked on a named pipe in the catalog directory, and each withdrawn
// resolution returns the withdrawal, at the closure-walk stage, rather than
// waiting on the pipe.
func TestResolveClosureEndsTheCatalogWalkWhenTheContextIsCancelled(t *testing.T) {
	t.Run("withdrawn before the link check walks the catalog", func(t *testing.T) {
		in, pipe := parkingClosureInputs(t)
		plantClosurePipe(t, pipe)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		requireClosureStopped(t, resolveWithin(t, ctx, in))
	})

	t.Run("withdrawn while the mapping-table check's walk is parked in a read", func(t *testing.T) {
		in, pipe := parkingClosureInputs(t)
		// The link check's walk has already run over a directory that parks
		// nothing, so the pipe planted after it is met by the mapping-table check's
		// own walk.
		if err := in.View.CheckLinks(); err != nil {
			t.Fatalf("walk the catalog for the link check: %v", err)
		}
		plantClosurePipe(t, pipe)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(100*time.Millisecond, cancel)
		requireClosureStopped(t, resolveWithin(t, ctx, in))
	})
}

// parkingClosureInputs writes a Release, its Aggregate and its Manifest into a
// fresh workspace beside an empty catalog directory, and returns the resolution's
// inputs over them with the path a pipe planted in that directory takes.
func parkingClosureInputs(t *testing.T) (ClosureInputs, string) {
	t.Helper()
	root := t.TempDir()
	releasePath := filepath.Join(root, "release.yaml")
	writeCancelFixture(t, filepath.Join(root, "aggregate.yaml"), cancelBackendAggregate)
	writeCancelFixture(t, filepath.Join(root, "manifest.yaml"), cancelInputKindManifest)
	writeCancelFixture(t, releasePath, cancelDefaultRelease)
	dir := filepath.Join(root, "catalog")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	return ClosureInputs{
		View:            catalog.NewLazyLookup(root, "", []string{dir}, nil),
		ReleasePath:     releasePath,
		WorkspaceRoot:   root,
		WorkspaceConfig: workspaceconfig.Default(),
	}, filepath.Join(dir, "parks.yaml")
}

// plantClosurePipe creates a named pipe at path, whose read parks until something
// writes to it, and ends any read still parked on it when the test ends: opening
// the write end without blocking succeeds only while a reader holds the pipe
// open, and closing it hands that reader an end of file.
func plantClosurePipe(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatalf("could not create the named pipe this proof parks on (%v); without a read that genuinely blocks there is nothing to stop", err)
	}
	t.Cleanup(func() {
		if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
	})
}

// resolveWithin resolves the closure of in under ctx and returns its failure,
// failing the test when the resolution has not returned within two seconds.
func resolveWithin(t *testing.T, ctx context.Context, in ClosureInputs) *ClosureError {
	t.Helper()
	const bound = 2 * time.Second
	done := make(chan *ClosureError, 1)
	go func() {
		_, cerr := ResolveClosure(ctx, in)
		done <- cerr
	}()
	select {
	case cerr := <-done:
		return cerr
	case <-time.After(bound):
		t.Fatalf("the resolution was still running %s after it was called with its context withdrawn: the catalog walk is parked on the named pipe", bound)
		return nil
	}
}

// requireClosureStopped fails the test unless cerr is the withdrawal of the
// resolution's context, reported at the closure-walk stage.
func requireClosureStopped(t *testing.T, cerr *ClosureError) {
	t.Helper()
	if cerr == nil {
		t.Fatal("the withdrawn resolution succeeded; want its context's withdrawal")
	}
	if !errors.Is(cerr, context.Canceled) {
		t.Fatalf("the withdrawn resolution failed with %v; want its context's withdrawal", cerr)
	}
	if cerr.Stage != ClosureStageComputeClosure {
		t.Errorf("the withdrawal was reported at stage %d; want the closure-walk stage %d", cerr.Stage, ClosureStageComputeClosure)
	}
}
