// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types_test

import (
	"encoding/json"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestExportedComponentKeepsAnEmptyProvidesList decodes an exported component
// written with no list of keys, an empty one and one key, and re-encodes each in
// both encodings: an empty list means no keys and an absent one every key, so a
// document written back must keep the two apart.
func TestExportedComponentKeepsAnEmptyProvidesList(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		authored string
		asJSON   string
		absent   bool
	}{
		{authored: "{}\n", asJSON: `{}`, absent: true},
		{authored: "provides: []\n", asJSON: `{"provides":[]}`},
		{authored: "provides:\n    - host\n", asJSON: `{"provides":["host"]}`},
	} {
		t.Run(tc.asJSON, func(t *testing.T) {
			t.Parallel()
			var fromYAML, fromJSON types.ExportedComponent
			if err := yaml.Unmarshal([]byte(tc.authored), &fromYAML); err != nil {
				t.Fatalf("decode YAML: %v", err)
			}
			if err := json.Unmarshal([]byte(tc.asJSON), &fromJSON); err != nil {
				t.Fatalf("decode JSON: %v", err)
			}
			for encoding, decoded := range map[string]types.ExportedComponent{"YAML": fromYAML, "JSON": fromJSON} {
				if got := decoded.Provides == nil; got != tc.absent {
					t.Errorf("read from %s, the list is absent: %t; want %t", encoding, got, tc.absent)
				}
				if out, err := yaml.Marshal(decoded); err != nil || string(out) != tc.authored {
					t.Errorf("read from %s, written back as YAML: %q, %v; want %q", encoding, out, err, tc.authored)
				}
				if out, err := json.Marshal(decoded); err != nil || string(out) != tc.asJSON {
					t.Errorf("read from %s, written back as JSON: %s, %v; want %s", encoding, out, err, tc.asJSON)
				}
			}
		})
	}
}
