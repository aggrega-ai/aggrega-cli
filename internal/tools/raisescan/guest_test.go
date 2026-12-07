// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package raisescan

import (
	"go/build/constraint"
	"testing"
)

func TestRequiresGuestTag_DecidesNecessityRatherThanOneAssignment(t *testing.T) {
	t.Parallel()
	// Each row is a constraint shape the module carries or plausibly will. The
	// two marked below are the reason this is decided by satisfiability: a
	// predicate evaluating the expression once, with every non-guest tag held
	// true, answers both of them wrongly and in opposite directions.
	for _, tc := range []struct {
		line string
		want bool
	}{
		{line: "//go:build wasip1", want: true},
		{line: "//go:build wasm", want: true},
		{line: "//go:build wasip1 && light", want: true},
		{line: "//go:build !wasip1", want: false},
		{line: "//go:build !wasip1 && !light", want: false},
		{line: "//go:build !wasip1 && light", want: false},
		{line: "//go:build unix", want: false},
		{line: "//go:build clidocs", want: false},
		{line: "//go:build !clidocs", want: false},
		// Held true by the one-assignment reading, which reports a host file as
		// guest-only because `!unix` is false exactly when `unix` is held true.
		{line: "//go:build !unix", want: false},
		// Held false by the one-assignment reading for the mirror-image reason:
		// the file does build for a target that is not a guest.
		{line: "//go:build linux || wasip1", want: false},
	} {
		t.Run(tc.line, func(t *testing.T) {
			t.Parallel()
			expr, err := constraint.Parse(tc.line)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.line, err)
			}
			got, err := requiresGuestTag(expr)
			if err != nil {
				t.Fatalf("requiresGuestTag(%q): %v", tc.line, err)
			}
			if got != tc.want {
				t.Errorf("requiresGuestTag(%q) = %v, want %v", tc.line, got, tc.want)
			}
		})
	}
}

func TestTargetSuffix_ReadsOnlyASuffixTheToolchainReads(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ path, want string }{
		{path: "a/b/source_resolution_wasip1.go", want: "wasip1"},
		{path: "a/b/shape_wasm.go", want: "wasm"},
		// No underscore, so the toolchain reads no suffix and neither does this:
		// a file called wasm.go is restricted by nothing.
		{path: "a/b/wasm.go", want: ""},
		{path: "a/b/errors.go", want: ""},
		// A segment that is no build target reads as itself and matches nothing
		// in the guest-tag set, which is what keeps an ordinary name inert.
		{path: "a/b/render_core.go", want: "core"},
	} {
		if got := targetSuffix(tc.path); got != tc.want {
			t.Errorf("targetSuffix(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}
