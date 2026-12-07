// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonpointer_test

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/jsonpointer"
	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

func TestEscapeMatchesTheVector(t *testing.T) {
	pointerescapetest.CheckEscape(t, jsonpointer.Escape)
}

func TestUnescapeMatchesTheVector(t *testing.T) {
	pointerescapetest.CheckUnescape(t, jsonpointer.Unescape)
}

func TestUnescapeReadsBackEveryEscapedVectorToken(t *testing.T) {
	for _, c := range pointerescapetest.Cases(t) {
		if got := jsonpointer.Unescape(jsonpointer.Escape(c.Token)); got != c.Token {
			t.Errorf("%s: Unescape(Escape(%q)) = %q", c.Name, c.Token, got)
		}
	}
}
