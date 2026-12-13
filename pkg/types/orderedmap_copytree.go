// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

// CopyTree returns a copy of a document tree in which every mapping and every
// list is rebuilt, at any depth, so a write into the copy cannot reach the
// original and a write into the original cannot reach the copy.
//
// A tree holds OrderedMap[any] mappings, []any lists and scalars. A mapping
// keeps the form it is held in: one held by value is copied as a value, one held
// by pointer as a pointer, and a nil pointer stays nil, so a reader that tells
// the two forms apart reads the copy as it reads the original. A list is copied
// element by element. A scalar, and any value of another type, is shared as it
// is, because nothing writes into one in place.
//
// A tree is copied before it is kept where something will write into it: a
// mapping two holders share takes a write meant for one of them into both, and
// [SetLeafAtPath] writes into the mappings already on its path.
func CopyTree[T any](tree T) T {
	copied, _ := copyTreeValue(any(tree)).(T)
	return copied
}

func copyTreeValue(v any) any {
	switch n := v.(type) {
	case OrderedMap[any]:
		return copyMapping(n)
	case *OrderedMap[any]:
		if n == nil {
			return n
		}
		copied := copyMapping(*n)
		return &copied
	case []any:
		if n == nil {
			return n
		}
		copied := make([]any, len(n))
		for i, element := range n {
			copied[i] = copyTreeValue(element)
		}
		return copied
	}
	return v
}

func copyMapping(m OrderedMap[any]) OrderedMap[any] {
	copied := OrderedMap[any]{}
	for k, v := range m.All() {
		copied.Set(k, copyTreeValue(v))
	}
	return copied
}
