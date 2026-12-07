// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package armcore

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestDefinitionRefsUnescapesEveryVectorToken holds the definition-reference
// reader to the shared vector.
func TestDefinitionRefsUnescapesEveryVectorToken(t *testing.T) {
	pointerescapetest.CheckUnescape(t, func(escaped string) string {
		got := definitionRefs(map[string]any{"$ref": definitionRefPrefix + escaped})
		if len(got) != 1 {
			t.Fatalf("definitionRefs for %q = %q, want one name", escaped, got)
		}
		return got[0]
	})
}
