// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package completion

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// compareGolden asserts got matches the committed golden at testdata/<name>.
// Regenerate with AGGREGA_UPDATE_GOLDEN=1.
//
// This is a deliberate near-duplicate of compareGoldenKind in cmd/aggrega: that
// helper lives in package main's tests, which another package cannot import, and
// it keeps the same environment variable so one switch regenerates every golden.
func compareGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if os.Getenv("AGGREGA_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatalf("mkdir golden dir: %v", err)
		}
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden %s (regenerate with AGGREGA_UPDATE_GOLDEN=1): %v", golden, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s drifted from golden (regenerate with AGGREGA_UPDATE_GOLDEN=1).\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

// TestCompletionCandidatesGolden pins the candidate list, order and sortText
// included, of each closed set in closed_sets.go. The component category set is
// empty, so its golden is the empty list.
func TestCompletionCandidatesGolden(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		items []CompletionItem
	}{
		{"entity-kinds", Kind()},
		{"api-versions", APIVersion()},
		{"component-categories", LabelValue("component.aggrega.ai/category")},
		{"schema-type-primitives", SchemaTypeValue()},
		{"schema-keywords", SchemaKeyword()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items := tc.items
			if items == nil {
				items = []CompletionItem{}
			}
			got, err := json.MarshalIndent(items, "", "  ")
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			compareGolden(t, tc.name+".golden.json", append(got, '\n'))
		})
	}
}
