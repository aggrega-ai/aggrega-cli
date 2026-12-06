// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestEscapePointerSegmentMatchesTheVector holds the segment escape to the shared
// vector.
func TestEscapePointerSegmentMatchesTheVector(t *testing.T) {
	pointerescapetest.CheckEscape(t, escapePointerSegment)
}
