// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"fmt"
	"testing"
)

func TestGroupViolationsReadsEveryGroupInOrder(t *testing.T) {
	t.Parallel()
	a := &ResolverError{Entity: "a"}
	b := &ResolverError{Entity: "b"}
	c := &ResolverError{Entity: "c"}
	joined := fmt.Errorf("wrapped: %w", errors.Join(
		&MultiResolverError{Violations: []*ResolverError{a, b}},
		&MultiResolverError{Violations: []*ResolverError{c}},
	))
	got := GroupViolations(joined)
	if len(got) != 3 || got[0] != a || got[1] != b || got[2] != c {
		t.Fatalf("want the findings of both groups in group order; got %v", got)
	}
	if GroupViolations(errors.New("no group")) != nil || GroupViolations(nil) != nil {
		t.Fatal("a chain holding no group yields nil")
	}
}
