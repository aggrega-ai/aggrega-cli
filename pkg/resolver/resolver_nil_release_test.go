// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestResolveWithNilReleaseDoesNotPanic pins the halt at the resolve entry for
// inputs that carry no Release. The Release is the one document every resolve
// reads, so its absence breaks the entry's contract rather than anything an
// author wrote: the resolve halts with the internal-invariant condition and
// never reaches the callback, instead of reading through the absent document.
func TestResolveWithNilReleaseDoesNotPanic(t *testing.T) {
	t.Parallel()
	called := false
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("ResolveAndUse panicked on inputs without a Release: %v", r)
			}
		}()
		err = resolver.ResolveAndUse(context.Background(), resolver.ResolveInputs{Manifest: &types.Manifest{}},
			func(*resolver.ResolveResult) error { called = true; return nil })
	}()
	if !errors.Is(err, resolver.ErrUnnormalizedRelease()) {
		t.Fatalf("inputs without a Release must halt with ErrUnnormalizedRelease; got %v", err)
	}
	if called {
		t.Fatal("the callback ran for inputs without a Release")
	}
}
