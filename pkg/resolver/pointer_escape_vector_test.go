// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestResolvePointerReachesEveryVectorToken holds the schema-reference reader to
// the shared escape vector: a pointer carrying an escaped token must reach the
// node stored under the unescaped key.
func TestResolvePointerReachesEveryVectorToken(t *testing.T) {
	for _, c := range pointerescapetest.Cases(t) {
		scopes := []map[string]any{{c.Token: map[string]any{"type": "string"}}}
		node, ok := resolvePointer("#/"+c.Escaped, scopes)
		if !ok || node["type"] != "string" {
			t.Errorf("case %q: #/%s reached %v (found=%v), want the node under %q", c.Name, c.Escaped, node, ok, c.Token)
		}
	}
}
