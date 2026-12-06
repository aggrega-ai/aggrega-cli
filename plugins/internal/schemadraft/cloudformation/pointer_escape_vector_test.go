// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cloudformation

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestUnescapePointerMatchesTheVector holds the segment reader to the shared
// vector.
func TestUnescapePointerMatchesTheVector(t *testing.T) {
	pointerescapetest.CheckUnescape(t, unescapePointer)
}
