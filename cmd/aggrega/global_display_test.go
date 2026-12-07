// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"io"
	"testing"
)

// stubLookup returns a LookupEnv-shaped function reporting present only for the
// keys in set (value is irrelevant to the color-off decision, which keys on
// presence per the no-color.org convention).
func stubLookup(set map[string]bool) func(string) (string, bool) {
	return func(k string) (string, bool) {
		if set[k] {
			return "", true
		}
		return "", false
	}
}

// TestResolveGlobalDisplay pins the single-sourced color-off / plain decision:
// color is off when any of --no-color, --plain, or NO_COLOR is set; plain mode
// tracks the --plain flag alone.
func TestResolveGlobalDisplay(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		noColorFlag  bool
		plainFlag    bool
		noColorEnv   bool
		wantColorOff bool
		wantPlain    bool
	}{
		{"default", false, false, false, false, false},
		{"no-color flag", true, false, false, true, false},
		{"NO_COLOR env", false, false, true, true, false},
		{"plain implies color off", false, true, false, true, true},
		{"plain plus env", false, true, true, true, true},
		{"all set", true, true, true, true, true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := map[string]bool{}
			if tc.noColorEnv {
				env["NO_COLOR"] = true
			}
			got := resolveGlobalDisplay(tc.noColorFlag, tc.plainFlag, stubLookup(env))
			if got.colorOff != tc.wantColorOff {
				t.Errorf("colorOff = %v, want %v", got.colorOff, tc.wantColorOff)
			}
			if got.plain != tc.wantPlain {
				t.Errorf("plain = %v, want %v", got.plain, tc.wantPlain)
			}
		})
	}
}

// TestRootFlags_SetGlobalDisplay pins that the global --plain / --no-color flags
// are registered on the root and that the root's PersistentPreRunE resolves them
// into resolvedDisplay before a command's RunE runs.
func TestRootFlags_SetGlobalDisplay(t *testing.T) {
	// Not parallel: exercises the process-global resolvedDisplay via a real command
	// dispatch.
	orig := processDisplay()
	t.Cleanup(func() { setProcessDisplay(orig) })

	root := newRootCmd()
	if root.PersistentFlags().Lookup("plain") == nil {
		t.Fatalf("root must register a persistent --plain flag")
	}
	if root.PersistentFlags().Lookup("no-color") == nil {
		t.Fatalf("root must register a persistent --no-color flag")
	}

	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"--plain", "version"})
	if err := root.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !processDisplay().plain {
		t.Errorf("--plain must set the process display decision's plain")
	}
	if !processDisplay().colorOff {
		t.Errorf("--plain must imply the process display decision's colorOff")
	}
}

// TestDisplayAccessorReadsTheResolvedDecision pins that the accessor and the
// diagnostic-options helper return exactly what resolveGlobalDisplay computed,
// for every combination of --no-color, --plain and NO_COLOR.
func TestDisplayAccessorReadsTheResolvedDecision(t *testing.T) {
	// Not parallel: sets the process-global display decision.
	orig := processDisplay()
	t.Cleanup(func() { setProcessDisplay(orig) })

	for _, noColorFlag := range []bool{false, true} {
		for _, plainFlag := range []bool{false, true} {
			for _, noColorEnv := range []bool{false, true} {
				env := map[string]bool{"NO_COLOR": noColorEnv}
				want := resolveGlobalDisplay(noColorFlag, plainFlag, stubLookup(env))
				setProcessDisplay(want)
				if got := processDisplay(); got != want {
					t.Errorf("flags noColor=%v plain=%v env=%v: accessor = %+v, want %+v",
						noColorFlag, plainFlag, noColorEnv, got, want)
				}
				opts := withProcessDisplay(buildDiagOptions{quiet: true})
				if opts.noColor != want.colorOff || opts.plain != want.plain || !opts.quiet {
					t.Errorf("flags noColor=%v plain=%v env=%v: options = %+v, want noColor=%v plain=%v quiet kept",
						noColorFlag, plainFlag, noColorEnv, opts, want.colorOff, want.plain)
				}
			}
		}
	}
}
