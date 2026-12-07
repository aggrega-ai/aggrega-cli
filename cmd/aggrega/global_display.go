// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

// displayState is the process-global accessibility decision, resolved once from
// the global --no-color / --plain flags and the NO_COLOR environment variable in
// the root command's PersistentPreRunE, then read by every command's color and
// progress surfaces so a single decision governs the whole invocation.
//
// colorOff is the single-sourced "suppress ANSI color" signal: it is true when
// any of --no-color, --plain, or NO_COLOR is set. It is the only place the
// NO_COLOR environment variable is read, so color-off cannot drift between the
// inspect colorizer and the build-progress surface.
//
// plain is the accessible mode: it additionally forces the progress surface to
// plain static lines with no spinner animation and no cursor repaint, even on an
// interactive terminal, so screen readers receive stable line-oriented output.
type displayState struct {
	colorOff bool
	plain    bool
}

// resolvedDisplay holds the resolved process-global display decision. It is
// private to setProcessDisplay and processDisplay: the root PersistentPreRunE
// sets it once before any command's RunE runs, and every command reads it
// through processDisplay or withProcessDisplay.
var resolvedDisplay displayState

// setProcessDisplay records the process-global display decision. The root
// command's PersistentPreRunE is its only production caller.
func setProcessDisplay(d displayState) { resolvedDisplay = d }

// processDisplay returns the process-global display decision.
func processDisplay() displayState { return resolvedDisplay }

// withProcessDisplay returns o carrying the process-global display decision in
// its color and plain fields, so a command builds its diagnostic options from
// the one decision instead of copying the two fields itself.
func withProcessDisplay(o buildDiagOptions) buildDiagOptions {
	d := processDisplay()
	o.noColor = d.colorOff
	o.plain = d.plain
	return o
}

// resolveGlobalDisplay computes the process-global display decision from the two
// global flags and the environment lookup. Color is off when any of --no-color,
// --plain, or the NO_COLOR environment variable (set to any value, per the
// no-color.org convention) is present. Plain (accessible) mode is on when
// --plain is set.
//
// lookupEnv is os.LookupEnv in production; tests pass a stub so the decision is
// exercised without mutating the process environment.
func resolveGlobalDisplay(noColorFlag, plainFlag bool, lookupEnv func(string) (string, bool)) displayState {
	_, noColorEnv := lookupEnv("NO_COLOR")
	return displayState{
		colorOff: noColorFlag || plainFlag || noColorEnv,
		plain:    plainFlag,
	}
}
