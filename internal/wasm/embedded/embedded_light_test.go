// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build !wasip1 && light

package embedded

import "testing"

// TestLightLookupDescriptorYieldsACopy proves a caller that mutates a returned
// descriptor leaves the seeded bytes, and so every later lookup, unchanged.
func TestLightLookupDescriptorYieldsACopy(t *testing.T) {
	restore := SeedDescriptorForTest("provider/copytest", []byte(`{"a":1}`))
	defer restore()

	first, ok := LookupDescriptor("provider/copytest")
	if !ok {
		t.Fatal("seeded descriptor not found")
	}
	first[0] = 'X'
	second, _ := LookupDescriptor("provider/copytest")
	if string(second) != `{"a":1}` {
		t.Fatalf("a caller's write reached the stored descriptor: %q", second)
	}
}
