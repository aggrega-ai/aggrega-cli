// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import (
	"strings"
	"testing"
)

// TestRequireResolvedRefusesNil holds the one refusal sentence: a nil workspace
// is reported, and a resolved one passes through as the same pointer.
func TestRequireResolvedRefusesNil(t *testing.T) {
	got, err := RequireResolved(nil)
	if err == nil {
		t.Fatal("RequireResolved(nil): got nil error, want a refusal")
	}
	if got != nil {
		t.Errorf("RequireResolved(nil) returned %v, want nil", got)
	}
	const want = "no resolved workspace supplied"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("refusal = %q; want it to contain %q", err, want)
	}

	rw := &ResolvedWorkspace{}
	got, err = RequireResolved(rw)
	if err != nil {
		t.Fatalf("RequireResolved(non-nil): %v", err)
	}
	if got != rw {
		t.Errorf("RequireResolved(non-nil) returned a different workspace")
	}
}
