// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validateops

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestPlaceholderReaderFollowsEveryVectorReference holds the reference reader to
// the shared escape vector: a local reference whose pointer carries an escaped
// token must reach the definition stored under the unescaped key.
func TestPlaceholderReaderFollowsEveryVectorReference(t *testing.T) {
	for _, c := range pointerescapetest.Cases(t) {
		r := placeholderReader{root: map[string]any{c.Token: map[string]any{"type": "string"}}}
		next, followed := r.follow(map[string]any{"$ref": "#/" + c.Escaped})
		if !followed || next["type"] != "string" {
			t.Errorf("case %q: reference #/%s reached %v (followed=%v), want the definition under %q", c.Name, c.Escaped, next, followed, c.Token)
		}
	}
}
