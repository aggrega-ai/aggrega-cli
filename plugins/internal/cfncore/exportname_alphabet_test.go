// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cfncore

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/alphanumeric"
)

// TestExportNameAlphabetIsTheSharedAlphanumericAlphabet asserts the export and
// stack name encoding carries a character through as itself exactly when
// [alphanumeric.IsRune] admits it, so the two cannot disagree about the alphabet.
// The hyphen is the encoding's own reserved character and is checked apart.
func TestExportNameAlphabetIsTheSharedAlphanumericAlphabet(t *testing.T) {
	for r := rune(0); r <= 0x2FF; r++ {
		if r == '-' {
			continue
		}
		carried := exportNameEncoding.Segment(string(r)) == string(r)
		if want := alphanumeric.IsRune(r); carried != want {
			t.Fatalf("rune %q (U+%04X): encoding carries it as itself = %v, alphanumeric.IsRune = %v", r, r, carried, want)
		}
	}
}
