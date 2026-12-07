// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// admit partitions the declared identities into the ones the published reference
// carries and the ones it does not.
//
// The rule is [Identity.admitted] and it is applied here, once, so that every
// page rendered from the declared set carries the same corpus. A renderer
// applying the rule for itself would be a second copy of it, and two copies of
// an admission rule disagree the day one of them gains a case.
//
// Both halves are returned. The excluded half is not a remainder to be
// discarded: it is the report, and a caller that took only the published set
// would have nothing left to name the exclusions with — which is the silent
// exclusion this whole mechanism exists to prevent.
//
// Order is preserved from the input, which [scan] has already sorted by package
// then name, so both halves are a function of the tree alone.
func admit(ids []Identity) (published, excluded []Identity) {
	for _, id := range ids {
		if id.admitted() {
			published = append(published, id)
			continue
		}
		excluded = append(excluded, id)
	}
	return published, excluded
}

// declaredAheadIn returns every identity carrying a declared-ahead note, in the
// order given.
//
// Re-exports are dropped. A re-export reports the note of the identity it
// forwards to, so keeping it would name one condition twice under a population
// that never grew — the same reason the gap tier counts origins only.
func declaredAheadIn(ids []Identity) []Identity {
	var out []Identity
	for _, id := range ids {
		if id.AliasOf != "" || id.DeclaredAhead == "" {
			continue
		}
		out = append(out, id)
	}
	return out
}

// reportUnpublished writes the admission tier to w: every declared condition the
// published reference does not carry, and every condition it carries only
// because the registration names the work that will raise it.
//
// # Both lists are named in full, on every run
//
// Not counted, and not behind a flag. The defect this tier exists to repair is
// that a condition could be registered, raised by nothing and documented by
// nothing, and be invisible in all three places at once — so an exclusion that
// reported only a number would move the invisibility rather than remove it.
// Naming them is affordable because the rule keeps the list short by
// construction: a condition leaves it by acquiring a raise site or a note, and
// both are things somebody writes.
//
// The declared-ahead list is printed for the same reason and is not a
// suppression list. A condition on it IS published, carrying its note; naming it
// here is what keeps the set of deliberately-unraised conditions countable
// instead of letting a note become a way to stop being counted.
//
// # A documented condition that is not published is called out separately
//
// The halting-conditions page declares which conditions it documents, and that
// corpus is the page's own rather than the declared set. So a condition can be
// excluded from the reference while an entry on that page still teaches its
// authoring fix — an entry describing a check the build cannot perform. It is
// reported rather than refused: refusing would take the page's entry down with
// it, and an author who hit the behaviour the entry describes needs that entry
// more than the reference needs to be tidy. The repair is to raise the
// condition, note it, or remove it and its entry together, and naming it here is
// what makes the choice visible.
//
// # Why this never fails the run
//
// It reports and does not change the exit code, for the reason the gap and claim
// tiers do not: a check that is red on the day it ships stays red and gets
// switched off. The admission rule itself is not advisory — an excluded
// condition is off the page whatever anyone does about this report — so the
// enforcement is structural and this is the enumeration beside it.
func reportUnpublished(w io.Writer, ids []Identity, covered map[string]bool) {
	_, excluded := admit(ids)
	origins := make([]Identity, 0, len(excluded))
	for _, id := range excluded {
		// A re-export is the same condition under a second name and is admitted
		// or excluded with its origin, so naming it here would report one
		// condition as two exclusions.
		if id.AliasOf != "" {
			continue
		}
		origins = append(origins, id)
	}

	if len(origins) == 0 {
		fmt.Fprintf(w, "WARN: none — every declared halting condition is raised, or names the work that will raise it\n")
	} else {
		fmt.Fprintf(w, "WARN: %d declared halting %s raised by nothing and %s no work that will, "+
			"so the published reference does not carry %s:\n",
			len(origins),
			plural(len(origins), "condition is", "conditions are"),
			plural(len(origins), "names", "name"),
			plural(len(origins), "it", "them"))
		for _, id := range origins {
			fmt.Fprintf(w, "WARN:   %s (%s): %s\n", id.Handle(), id.ShortCode, id.Message)
		}
	}

	// Sorted by handle rather than left in package order, because this list is
	// read against itself between runs and an order that moves for an unrelated
	// reason makes two runs incomparable.
	var documented []string
	for _, id := range origins {
		if covered[id.Handle()] {
			documented = append(documented, id.Handle())
		}
	}
	if len(documented) > 0 {
		sort.Strings(documented)
		fmt.Fprintf(w, "WARN:   of those, %d %s documented by an entry on %s that teaches an authoring fix for a "+
			"check the build cannot perform: %s\n",
			len(documented), plural(len(documented), "is", "are"), haltsRelPath, strings.Join(documented, ", "))
	}

	ahead := declaredAheadIn(ids)
	if len(ahead) == 0 {
		return
	}
	fmt.Fprintf(w, "WARN: %d declared halting %s published as declared-ahead, "+
		"carrying the work that will raise %s:\n",
		len(ahead),
		plural(len(ahead), "condition is", "conditions are"),
		plural(len(ahead), "it", "them"))
	for _, id := range ahead {
		fmt.Fprintf(w, "WARN:   %s (%s): %s\n", id.Handle(), id.ShortCode, id.DeclaredAhead)
	}
}

// plural picks the verb form for n, so a report line reads as English for a
// single item as well as for several. A report nobody can read comfortably is a
// report that stops being read.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
