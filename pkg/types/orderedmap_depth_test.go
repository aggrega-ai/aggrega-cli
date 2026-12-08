// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"errors"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// depthHolder is a struct value that holds another ordered map of itself, so a
// document alternates ordered map and struct all the way down.
type depthHolder struct {
	Inner *OrderedMap[depthHolder] `yaml:"inner"`
}

// nestedMappings returns a document of n mappings nested in one another, each
// keyed by keys[i%len(keys)], whose innermost mapping holds one scalar.
func nestedMappings(n int, keys ...string) string {
	var b strings.Builder
	for i := 0; i < n-1; i++ {
		b.WriteString(strings.Repeat("  ", i))
		b.WriteString(keys[i%len(keys)])
		b.WriteString(":\n")
	}
	b.WriteString(strings.Repeat("  ", n-1))
	b.WriteString("leaf: 1\n")
	return b.String()
}

// TestOrderedMapYAMLDepthCountsThroughStructValues holds the nesting bound as a
// sum across ordered maps and the struct values between them.
func TestOrderedMapYAMLDepthCountsThroughStructValues(t *testing.T) {
	t.Parallel()

	decode := func(doc string) error {
		var m OrderedMap[depthHolder]
		return yaml.Unmarshal([]byte(doc), &m)
	}

	// Mappings alternate: ordered map, struct, ordered map, struct, ...
	// The innermost mapping is a struct, so its scalar is an ignored field.
	structDoc := func(n int) string { return nestedMappings(n, "k", "inner") }

	t.Run("inside the bound decodes", func(t *testing.T) {
		t.Parallel()
		if err := decode(structDoc(orderedMapDecodeMaxDepth)); err != nil {
			t.Fatalf("a document %d levels deep through structs: %v", orderedMapDecodeMaxDepth, err)
		}
	})
	t.Run("past the bound by one halts", func(t *testing.T) {
		t.Parallel()
		err := decode(structDoc(orderedMapDecodeMaxDepth + 2))
		if !errors.Is(err, ErrOrderedMapDecodeDepthExceeded()) {
			t.Fatalf("one level past the bound through structs: want the depth condition, got %v", err)
		}
	})
	t.Run("far past the bound halts", func(t *testing.T) {
		t.Parallel()
		err := decode(structDoc(120))
		if !errors.Is(err, ErrOrderedMapDecodeDepthExceeded()) {
			t.Fatalf("120 levels through structs: want the depth condition, got %v", err)
		}
	})
	t.Run("a plain map past the bound still halts", func(t *testing.T) {
		t.Parallel()
		var m OrderedMap[any]
		err := yaml.Unmarshal([]byte(nestedMappings(orderedMapDecodeMaxDepth+1, "k")), &m)
		if !errors.Is(err, ErrOrderedMapDecodeDepthExceeded()) {
			t.Fatalf("101 plain levels: want the depth condition, got %v", err)
		}
	})
	t.Run("an aliased subtree counts at its use", func(t *testing.T) {
		t.Parallel()
		doc := "base: &b\n  inner:\n    k:\n      inner:\n        k:\n          leaf: 1\n"
		var m OrderedMap[depthHolder]
		if err := yaml.Unmarshal([]byte(doc+"use: *b\n"), &m); err != nil {
			t.Fatalf("a shallow alias: %v", err)
		}
	})
}
