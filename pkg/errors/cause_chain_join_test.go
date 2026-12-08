// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package errors

import (
	stderrors "errors"
	"fmt"
	"strings"
	"testing"
)

// wrapsDeep is an error whose text does not interpolate the cause it wraps, so
// the cause is reachable only by unwrapping.
type wrapsDeep struct{ deep error }

func (wrapsDeep) Error() string   { return "first" }
func (w wrapsDeep) Unwrap() error { return w.deep }

// TestCauseChainDescendsEveryBranchOfAJoin reads the one-line form of a chain
// with a join in it and checks that the causes beneath each branch appear.
func TestCauseChainDescendsEveryBranchOfAJoin(t *testing.T) {
	first := wrapsDeep{deep: stderrors.New("deep-of-first")}
	err := fmt.Errorf("outer: %w", stderrors.Join(first, stderrors.New("second")))
	got := CauseChain(err)
	// "deep-of-first" holds "first", so the deep cause is counted and removed
	// before the shorter names are counted.
	if n := strings.Count(got, "deep-of-first"); n != 1 {
		t.Errorf("CauseChain = %q: deep-of-first appears %d times, want once", got, n)
	}
	rest := strings.ReplaceAll(got, "deep-of-first", "")
	for _, want := range []string{"first", "second"} {
		if n := strings.Count(rest, want); n != 1 {
			t.Errorf("CauseChain = %q: %q appears %d times, want once", got, want, n)
		}
	}
}

// TestCauseChainOfAJoinWhoseChildrenItsTextAlreadyHoldsIsUnchanged keeps the
// one-line form of a join over plain errors as the join's own text.
func TestCauseChainOfAJoinWhoseChildrenItsTextAlreadyHoldsIsUnchanged(t *testing.T) {
	got := CauseChain(stderrors.Join(stderrors.New("a"), stderrors.New("b")))
	if want := "a\nb"; got != want {
		t.Errorf("CauseChain = %q, want %q", got, want)
	}
}

// TestChainContainsFindsAFrameBeneathAJoin looks for text held only by a frame
// under a join branch.
func TestChainContainsFindsAFrameBeneathAJoin(t *testing.T) {
	first := wrapsDeep{deep: stderrors.New("deep-of-first")}
	err := fmt.Errorf("outer: %w", stderrors.Join(first, stderrors.New("second")))
	if !ChainContains(err, "deep-of-first") {
		t.Error("ChainContains did not find a frame beneath a join")
	}
	if ChainContains(err, "absent") {
		t.Error("ChainContains found text no frame holds")
	}
	if ChainContains(nil, "x") {
		t.Error("ChainContains found text in a nil error")
	}
}
