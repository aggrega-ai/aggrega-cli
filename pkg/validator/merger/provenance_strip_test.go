// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package merger

import (
	"reflect"
	"testing"
)

// TestWithoutProvenanceDropsTheReservedKeyAtEveryDepth proves the copy carries
// no provenance entry in nested maps or lists, keeps every other keyword, and
// leaves its input untouched.
func TestWithoutProvenanceDropsTheReservedKeyAtEveryDepth(t *testing.T) {
	t.Parallel()
	in := map[string]any{
		"type":        "object",
		provenanceKey: map[string]string{"type": "a"},
		"properties": map[string]any{
			"k": map[string]any{"type": "string", provenanceKey: map[string]string{"type": "b"}},
		},
		"allOf": []any{map[string]any{"minLength": 1, provenanceKey: map[string]string{"minLength": "c"}}},
	}
	got := WithoutProvenance(in)
	want := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"k": map[string]any{"type": "string"},
		},
		"allOf": []any{map[string]any{"minLength": 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("WithoutProvenance = %#v, want %#v", got, want)
	}
	if _, ok := in[provenanceKey]; !ok {
		t.Errorf("the input lost its provenance entry; the copy must not modify it")
	}
	if WithoutProvenance(nil) != nil {
		t.Errorf("a nil schema must stay nil")
	}
}
