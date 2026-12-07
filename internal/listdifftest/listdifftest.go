// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package listdifftest explains why two string lists are unequal, so a test that
// compares lists can name what each side holds and the other does not.
//
// A list that differs only in how many times a member occurs is unequal too, and
// an explanation that looks only at presence prints an empty "missing" beside an
// empty "unexpected" in exactly that case. Counting occurrences is the package's
// reason to exist.
package listdifftest

// Difference names what each list holds and the other does not, counting
// multiplicity: one wanted copy of a member present twice in got leaves the second
// copy unexpected, and two wanted copies present once leave the second missing.
// Each result keeps the order in which its members first occur in the list that
// holds them.
func Difference(want, got []string) (missing, unexpected []string) {
	index := func(ss []string) map[string]int {
		out := map[string]int{}
		for _, s := range ss {
			out[s]++
		}
		return out
	}
	wantIndex, gotIndex := index(want), index(got)
	for _, s := range want {
		if gotIndex[s] > 0 {
			gotIndex[s]--
		} else {
			missing = append(missing, s)
		}
	}
	for _, s := range got {
		if wantIndex[s] > 0 {
			wantIndex[s]--
		} else {
			unexpected = append(unexpected, s)
		}
	}
	return missing, unexpected
}
