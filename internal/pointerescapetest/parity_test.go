// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pointerescapetest

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/siblingrepo"
)

// TestCopyEqualsTheCanonicalVector holds the embedded vector to aggrega-abi's
// testdata/pointer_escape.json, byte for byte. The copy is deliberate: this
// repository's CI checks out no aggrega-abi, so the tests here read the copy and
// this test is the cross-check. It skips, naming the canonical path, when
// aggrega-abi is not checked out beside this repository.
func TestCopyEqualsTheCanonicalVector(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := siblingrepo.Dir(root, "aggrega-abi")
	if siblingrepo.IsAbsent(err) {
		t.Skipf("aggrega-abi is not checked out beside this repository; canonical vector is %s", filepath.Join(dir, "testdata", "pointer_escape.json"))
	}
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := os.ReadFile(filepath.Join(dir, "testdata", "pointer_escape.json"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("pointer_escape.json is absent from the aggrega-abi checkout (looked for %s); it ships from the next aggrega-abi release", filepath.Join(dir, "testdata", "pointer_escape.json"))
	}
	if err != nil {
		t.Fatalf("aggrega-abi is checked out but its vector cannot be read: %v", err)
	}
	if !bytes.Equal(Bytes(), canonical) {
		t.Fatal("internal/pointerescapetest/pointer_escape.json differs from aggrega-abi/testdata/pointer_escape.json; copy the canonical file over it")
	}
}

// TestVectorCoversTheEdgeShapes pins that the vector keeps the shapes a swapped
// replacement order or a missing step cannot get past: a literal "~1", a literal
// "~0", an empty token, a token of only separators and a non-ASCII token.
func TestVectorCoversTheEdgeShapes(t *testing.T) {
	want := map[string]bool{"~1": false, "~0": false, "": false, "///": false}
	nonASCII := false
	for _, c := range Cases(t) {
		if _, ok := want[c.Token]; ok {
			want[c.Token] = true
		}
		for _, r := range c.Token {
			if r > 127 {
				nonASCII = true
			}
		}
	}
	for tok, seen := range want {
		if !seen {
			t.Errorf("vector has no case for token %q", tok)
		}
	}
	if !nonASCII {
		t.Error("vector has no non-ASCII token")
	}
}
