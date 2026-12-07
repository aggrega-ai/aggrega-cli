// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// The proofs below park a catalog walk inside a read of a named pipe, so they are
// built only where the standard library can create one.

//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package catalog

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// stopBound is how long a call may take to return. A walk that consults its
// context returns within milliseconds of a withdrawal; one that does not stays
// parked on the pipe for as long as nobody writes to it.
const stopBound = 2 * time.Second

// stopProbeRecipe is the URI of the Recipe stopProbeCatalog writes.
const stopProbeRecipe = "probe/stop-probe:1.0.0"

// TestARecipeIndexWalkEndsWhenTheContextIsCancelled pins that the mapping-table
// check, the first question a closure resolution asks the lazy view that walks
// the catalog directories, ends that walk when its caller withdraws: before the
// walk starts, while a read inside either of the two walks the check runs is
// parked, and over a directory that parks nothing, where the withdrawal is met
// before the first document is read. A walk the withdrawal cut short is never
// taken for a complete one: the next call walks again, and indexes each document
// once.
func TestARecipeIndexWalkEndsWhenTheContextIsCancelled(t *testing.T) {
	t.Run("withdrawn before the call", func(t *testing.T) {
		dir, lookup := stopProbeCatalog(t)
		plantPipe(t, filepath.Join(dir, "b-parks.yaml"))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		requireStopped(t, verifyWithin(t, lookup, ctx))
	})

	t.Run("withdrawn while the recipe index walk is parked in a read", func(t *testing.T) {
		dir, lookup := stopProbeCatalog(t)
		pipe := filepath.Join(dir, "b-parks.yaml")
		plantPipe(t, pipe)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(100*time.Millisecond, cancel)
		requireStopped(t, verifyWithin(t, lookup, ctx))

		// The walk had placed the Recipe ahead of the pipe when it stopped. A next
		// call that took that walk as complete would index nothing more, and one
		// that walked again over what the stopped walk had placed would meet the
		// Recipe as a duplicate of itself and refuse it.
		releasePipe(pipe)
		if err := os.Remove(pipe); err != nil {
			t.Fatalf("remove the pipe: %v", err)
		}
		if err := verifyWithin(t, lookup, context.Background()); err != nil {
			t.Fatalf("a live call after the stop returned %v; want no stop", err)
		}
		if _, ok := lookup.RecipeByURI(stopProbeRecipe); !ok {
			t.Fatalf("%s is not indexed after the stop: the stopped walk was served as the complete one", stopProbeRecipe)
		}
		recipePath := filepath.Join(dir, "a-recipe.yaml")
		if reason, refused := lookup.Skips()[recipePath]; refused {
			t.Fatalf("the walk after the stop refused %s (%v): it met the Recipe the stopped walk had placed as a duplicate of itself", recipePath, reason)
		}
	})

	t.Run("withdrawn while the schema library walk is parked in a read", func(t *testing.T) {
		dir, lookup := stopProbeCatalog(t)
		// The recipe index is built over a directory that parks nothing, so the
		// pipe planted after it is met first by the schema library walk.
		if err := lookup.CheckLinks(); err != nil {
			t.Fatalf("build the recipe index: %v", err)
		}
		plantPipe(t, filepath.Join(dir, "b-parks.yaml"))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(100*time.Millisecond, cancel)
		requireStopped(t, verifyWithin(t, lookup, ctx))
	})

	t.Run("withdrawn before the first read of a directory that parks nothing", func(t *testing.T) {
		ws := t.TempDir()
		dir := filepath.Join(ws, "catalog")
		// A Recipe writing a list where its implemented type goes is refused, and
		// the walk that reads it writes one notice naming it: the trace of a read.
		writeCatalogEntity(t, dir, "refused-recipe.yaml", "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n"+
			"  name: refused\n  version: 1.0.0\nspec:\n  capability: probe\n  implements: [test/stop]\n"+
			"  artifacts:\n    probe.txt: \"probe\"\n")
		lookup := NewLazyLookup(ws, "", []string{dir}, nil)
		var notices bytes.Buffer
		lookup.WriteNoticesTo(&notices)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		requireStopped(t, verifyWithin(t, lookup, ctx))
		if notices.Len() != 0 {
			t.Fatalf("the withdrawn call read the catalog: it wrote %q", notices.String())
		}
		if err := verifyWithin(t, lookup, context.Background()); err != nil {
			t.Fatalf("a live call after the stop returned %v; want no stop", err)
		}
		if !strings.Contains(notices.String(), "refused-recipe.yaml") {
			t.Fatalf("calibration: a live walk over the refused Recipe wrote no notice naming it (%q), so its absence above proves nothing", notices.String())
		}
	})
}

// stopProbeCatalog writes a catalog directory holding one loadable Recipe,
// a-recipe.yaml, inside a fresh workspace and returns it with a lazy lookup over
// it. A pipe planted under a later name is read after the Recipe.
func stopProbeCatalog(t *testing.T) (string, *LazyLookup) {
	t.Helper()
	ws := t.TempDir()
	dir := filepath.Join(ws, "catalog")
	writeCatalogEntity(t, dir, "a-recipe.yaml", recipeYAML("stop-probe", "test/stop"))
	return dir, NewLazyLookup(ws, "", []string{dir}, nil)
}

// plantPipe creates a named pipe at path, whose read parks until something writes
// to it, and releases any read still parked on it when the test ends, so a read
// the stop left behind does not outlive the test.
func plantPipe(t *testing.T, path string) {
	t.Helper()
	// Fatal rather than skipped: the pipe is the only thing here that parks a read
	// inside the production walk, so a run without one proves nothing.
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatalf("could not create the named pipe this proof parks on (%v); without a read that genuinely blocks there is nothing to stop", err)
	}
	t.Cleanup(func() { releasePipe(path) })
}

// releasePipe ends a read parked on the pipe at path: opening the write end
// without blocking succeeds only while a reader holds the pipe open, and closing
// it hands that reader an end of file. A pipe nobody reads is left as it is.
func releasePipe(path string) {
	if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
		_ = w.Close()
	}
}

// verifyWithin runs the mapping-table check on lookup under ctx and returns the
// stop it reports, failing the test when the call has not returned within
// stopBound.
func verifyWithin(t *testing.T, lookup *LazyLookup, ctx context.Context) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := lookup.VerifyManifestImplementsConsistency(ctx, &types.Manifest{}, "manifest.yaml")
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(stopBound):
		t.Fatalf("the mapping-table check was still running %s after it was called (context withdrawn: %v): the catalog walk is parked on the named pipe", stopBound, ctx.Err() != nil)
		return nil
	}
}

// requireStopped fails the test unless err is the withdrawal of the call's context.
func requireStopped(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the withdrawn call returned %v; want its context's withdrawal", err)
	}
}
