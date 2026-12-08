// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package errors

import "testing"

// TestHeadJoinsTheTokensItIsGiven pins the head's shape for each combination of
// its two tokens: both joined by a space inside one pair of brackets, either
// alone in its own, and nothing at all, brackets included, when neither is
// given.
func TestHeadJoinsTheTokensItIsGiven(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name      string
		category  Category
		shortCode string
		want      string
	}{
		{"category and short code", CatalogError, "E0215", "[CATALOG_ERROR E0215]"},
		{"a plugin-qualified short code", TranslationError, "provider/compose/E0241", "[TRANSLATION_ERROR provider/compose/E0241]"},
		{"category alone", OpsError, "", "[OPS_ERROR]"},
		{"short code alone", "", "E0123", "[E0123]"},
		{"neither", "", "", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if got := Head(row.category, row.shortCode); got != row.want {
				t.Errorf("Head(%q, %q) = %q, want %q", row.category, row.shortCode, got, row.want)
			}
		})
	}
}
