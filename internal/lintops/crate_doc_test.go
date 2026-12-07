// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lintops

import (
	"os"
	"strings"
	"testing"
)

// TestPublishingLinterCrateDocNamesNoVersionAnchorOrFuturePlan reads the
// publishing-linter crate's leading module doc and asserts it carries no plugin
// version anchor and no sentence about rules to come: the doc describes the
// crate as it is, and the rule set lives in the dispatch table.
func TestPublishingLinterCrateDocNamesNoVersionAnchorOrFuturePlan(t *testing.T) {
	src, err := os.ReadFile(guestDispatchSource)
	if err != nil {
		t.Fatalf("read the crate root: %v", err)
	}
	var doc []string
	for _, line := range strings.Split(string(src), "\n") {
		if strings.HasPrefix(line, "//!") {
			doc = append(doc, strings.TrimSpace(strings.TrimPrefix(line, "//!")))
		} else if len(doc) > 0 {
			break
		}
	}
	if len(doc) == 0 {
		t.Fatal("the crate root carries no leading //! module doc")
	}
	block := strings.Join(doc, " ")
	for _, banned := range []string{"At plugin v", "Subsequent rule work"} {
		if strings.Contains(block, banned) {
			t.Errorf("the crate's module doc contains %q", banned)
		}
	}
}
