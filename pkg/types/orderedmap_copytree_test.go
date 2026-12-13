// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"encoding/json"
	"testing"
)

// copyTreeFixture is a tree holding a pointer-form and a value-form mapping, a
// list with a mapping inside it, and an empty mapping, each one the copy must
// rebuild.
func copyTreeFixture() OrderedMap[any] {
	pointer := NewOrderedMap[any]()
	pointer.Set("x", "pointer")
	value := OrderedMap[any]{}
	value.Set("y", "value")
	listed := NewOrderedMap[any]()
	listed.Set("z", "listed")
	tree := OrderedMap[any]{}
	tree.Set("p", pointer)
	tree.Set("v", value)
	tree.Set("l", []any{listed, "scalar"})
	tree.Set("e", NewOrderedMap[any]())
	tree.Set("s", "top")
	return tree
}

func encodeTree(t *testing.T, tree OrderedMap[any]) string {
	t.Helper()
	out, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestCopyTreeKeepsEveryMappingsForm holds that a copied mapping is held as its
// original is, by pointer or by value, that a nil pointer stays nil, and that
// the copy encodes to the original's bytes.
func TestCopyTreeKeepsEveryMappingsForm(t *testing.T) {
	t.Parallel()
	tree := copyTreeFixture()
	copied := CopyTree(tree)
	for _, key := range []string{"p", "e"} {
		v, _ := copied.Get(key)
		if _, isPointer := v.(*OrderedMap[any]); !isPointer {
			t.Errorf("copied %q is %T, want the pointer form it was held in", key, v)
		}
	}
	v, _ := copied.Get("v")
	if _, isValue := v.(OrderedMap[any]); !isValue {
		t.Errorf("copied %q is %T, want the value form it was held in", "v", v)
	}
	if got, want := encodeTree(t, copied), encodeTree(t, tree); got != want {
		t.Errorf("the copy encodes to %s, want the original's %s", got, want)
	}
	var none *OrderedMap[any]
	if got := CopyTree(none); got != nil {
		t.Errorf("a copied nil mapping is %v, want nil", got)
	}
	if got := CopyTree[any](nil); got != nil {
		t.Errorf("a copied nil value is %v, want nil", got)
	}
}

// TestCopyTreeSharesNoMapping holds that a write into the copy, at any depth and
// inside a list, leaves the original as it was, and that a write into the
// original leaves the copy as it was.
func TestCopyTreeSharesNoMapping(t *testing.T) {
	t.Parallel()
	tree := copyTreeFixture()
	before := encodeTree(t, tree)
	copied := CopyTree(tree)
	SetLeafAtPath(&copied, "p.x", "written")
	SetLeafAtPath(&copied, "v.y", "written")
	SetLeafAtPath(&copied, "e.new", "written")
	list, _ := copied.Get("l")
	elements, isList := list.([]any)
	if !isList || len(elements) != 2 {
		t.Fatalf("the copied list is %#v, want the two elements the original holds", list)
	}
	listed, isMapping := elements[0].(*OrderedMap[any])
	if !isMapping {
		t.Fatalf("the copied list's first element is %T, want the pointer form it was held in", elements[0])
	}
	listed.Set("z", "written")
	elements[1] = "written"
	if got := encodeTree(t, tree); got != before {
		t.Errorf("writing into the copy changed the original to %s, want %s", got, before)
	}

	copied = CopyTree(tree)
	snapshot := encodeTree(t, copied)
	SetLeafAtPath(&tree, "p.x", "original")
	SetLeafAtPath(&tree, "e.new", "original")
	if got := encodeTree(t, copied); got != snapshot {
		t.Errorf("writing into the original changed the copy to %s, want %s", got, snapshot)
	}
}
