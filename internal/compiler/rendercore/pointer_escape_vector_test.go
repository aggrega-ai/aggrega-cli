// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/pointerescapetest"
)

// TestParseJSONPointerUnescapesEveryVectorToken holds the pointer reader to the
// shared escape vector.
func TestParseJSONPointerUnescapesEveryVectorToken(t *testing.T) {
	pointerescapetest.CheckUnescape(t, func(escaped string) string {
		tokens, err := parseJSONPointer("/" + escaped)
		if err != nil || len(tokens) != 1 {
			t.Fatalf("parseJSONPointer(%q) = %q, %v; want one token", "/"+escaped, tokens, err)
		}
		return tokens[0]
	})
}

// TestSetTopLevelScalarAddressesEveryVectorKey holds the key escape in
// SetTopLevelScalar to the shared vector: a key of every vector shape must be
// found and its value replaced.
func TestSetTopLevelScalarAddressesEveryVectorKey(t *testing.T) {
	for _, c := range pointerescapetest.Cases(t) {
		key, err := json.Marshal(c.Token)
		if err != nil {
			t.Fatal(err)
		}
		out, err := SetTopLevelScalar([]byte("{"+string(key)+": old}"), c.Token, "new", 2)
		if err != nil {
			t.Errorf("case %q: SetTopLevelScalar for key %q: %v", c.Name, c.Token, err)
			continue
		}
		if !strings.Contains(string(out), "new") || strings.Contains(string(out), "old") {
			t.Errorf("case %q: key %q was not replaced: %s", c.Name, c.Token, out)
		}
	}
}
