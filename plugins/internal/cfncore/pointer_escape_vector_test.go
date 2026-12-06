// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cfncore

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestRFC6901EscapeMatchesTheVector holds the token escape to the shared vector.
func TestRFC6901EscapeMatchesTheVector(t *testing.T) {
	pointerescapetest.CheckEscape(t, rfc6901Escape)
}
