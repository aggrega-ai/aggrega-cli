// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package difyimport

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestPointerTokensUnescapesEveryVectorToken holds the pointer reader to the
// shared vector.
func TestPointerTokensUnescapesEveryVectorToken(t *testing.T) {
	pointerescapetest.CheckUnescape(t, func(escaped string) string {
		tokens, err := pointerTokens("/" + escaped)
		if err != nil || len(tokens) != 1 {
			t.Fatalf("pointerTokens(%q) = %q, %v; want one token", "/"+escaped, tokens, err)
		}
		return tokens[0]
	})
}
