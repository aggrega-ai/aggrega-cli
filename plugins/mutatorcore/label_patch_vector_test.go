// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mutatorcore

import (
	"encoding/json"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestLabelPatchAddressesEveryVectorToken holds the patch path to the shared
// vector: a node ID and a label key carrying "~" or "/" each stay one reference
// token.
func TestLabelPatchAddressesEveryVectorToken(t *testing.T) {
	for _, c := range pointerescapetest.Cases(t) {
		raw, err := labelPatch(c.Token, c.Token, "v")
		if err != nil {
			t.Fatalf("case %q: %v", c.Name, err)
		}
		var ops []patchOp
		if err := json.Unmarshal(raw, &ops); err != nil || len(ops) != 1 {
			t.Fatalf("case %q: patch %s does not hold one operation: %v", c.Name, raw, err)
		}
		want := "/nodes/" + c.Escaped + "/labels/" + c.Escaped
		if ops[0].Path != want {
			t.Errorf("case %q: path = %q, want %q", c.Name, ops[0].Path, want)
		}
	}
}
