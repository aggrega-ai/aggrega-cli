// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonpatch

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestParsePointerUnescapesEveryVectorToken holds the pointer reader to the
// shared escape vector.
func TestParsePointerUnescapesEveryVectorToken(t *testing.T) {
	pointerescapetest.CheckUnescape(t, func(escaped string) string {
		tokens, err := parsePointer("/" + escaped)
		if err != nil || len(tokens) != 1 {
			t.Fatalf("parsePointer(%q) = %q, %v; want one token", "/"+escaped, tokens, err)
		}
		return tokens[0]
	})
}
