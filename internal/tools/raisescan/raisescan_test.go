// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package raisescan

import "testing"

// raisedFixture reads the fixture module the generator's tests share, so the
// reader is held to the same tree the generator's own expectations are written
// against.
func raisedFixture(t *testing.T) map[string]bool {
	t.Helper()
	got, err := Raised("../errindex/testdata/raised", "example.test/raised")
	if err != nil {
		t.Fatalf("Raised: %v", err)
	}
	return got
}

func TestRaised_AnswersPerPackageHandleAndReadsAMatchAsNoRaise(t *testing.T) {
	t.Parallel()
	got := raisedFixture(t)

	for handle, want := range map[string]bool{
		// Raised through the accessor, inside a package-level table.
		"pkg/thing.ErrStructLiteral": true,
		// Only ever matched, which asks whether something else raised it.
		"pkg/thing.ErrMatchedOnly": false,
		// One name in two packages, raised in exactly one: keyed on the bare
		// name the raised one would vouch for its twin.
		"pkg/dupa.ErrSameName": true,
		"pkg/dupb.ErrSameName": false,
	} {
		raised, tracked := got[handle]
		if !tracked {
			t.Fatalf("%s has no entry; the walk missed the accessor, so a false would read as a missing key", handle)
		}
		if raised != want {
			t.Errorf("Raised[%s] = %v, want %v", handle, raised, want)
		}
	}
}
