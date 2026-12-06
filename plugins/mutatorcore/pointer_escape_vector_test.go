// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mutatorcore

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestEscapePointerTokenMatchesTheVector holds the token escape to the shared
// vector.
func TestEscapePointerTokenMatchesTheVector(t *testing.T) {
	pointerescapetest.CheckEscape(t, escapePointerToken)
}
