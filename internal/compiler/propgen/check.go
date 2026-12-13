// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package propgen

import (
	"flag"
	"strconv"
	"testing"

	"pgregory.net/rapid"
)

// CheckAtMost runs prop through rapid.Check over at most n drawn inputs, for a
// property whose every input drives a Wasm guest. rapid reads its iteration
// count from its command-line setting alone, so the setting is lowered for this
// one check and restored after it; a lower setting given on the command line
// stands.
func CheckAtMost(t *testing.T, n int, prop func(*rapid.T)) {
	t.Helper()
	setting := flag.Lookup("rapid.checks")
	if setting == nil {
		t.Fatal("rapid registers no rapid.checks setting, so the iteration bound cannot be applied")
	}
	was := setting.Value.String()
	current, err := strconv.Atoi(was)
	if err != nil {
		t.Fatalf("rapid.checks is %q, not a count: %v", was, err)
	}
	if current > n {
		if err := setting.Value.Set(strconv.Itoa(n)); err != nil {
			t.Fatalf("lower rapid.checks to %d: %v", n, err)
		}
		defer func() { _ = setting.Value.Set(was) }()
	}
	rapid.Check(t, prop)
}
