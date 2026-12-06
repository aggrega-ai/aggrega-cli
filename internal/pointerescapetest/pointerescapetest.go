// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package pointerescapetest holds this repository's copy of the shared JSON
// Pointer token escape vector and the checks that hold every escape and unescape
// in the module to it. It is imported by tests only.
//
// The vector file is a deliberate byte-for-byte copy of aggrega-abi's
// testdata/pointer_escape.json: this repository's cheap CI checks out no
// aggrega-abi, so a test here cannot read the canonical file. The parity test in
// this package is the cross-check that the copy still equals it.
package pointerescapetest

import (
	"embed"
	"encoding/json"
	"testing"
)

//go:embed pointer_escape.json
var vectorFS embed.FS

// Case is one vector entry: a reference token and its RFC 6901 escaped form. Each
// case holds in both directions.
type Case struct {
	Name    string `json:"name"`
	Token   string `json:"token"`
	Escaped string `json:"escaped"`
}

// Bytes returns the vector file exactly as committed.
func Bytes() []byte {
	b, err := vectorFS.ReadFile("pointer_escape.json")
	if err != nil {
		panic("pointerescapetest: read the embedded vector: " + err.Error())
	}
	return b
}

// Cases returns the vector's cases. A vector that does not parse or holds no case
// fails the test, because a check over nothing proves nothing.
func Cases(t testing.TB) []Case {
	t.Helper()
	var doc struct {
		Cases []Case `json:"cases"`
	}
	if err := json.Unmarshal(Bytes(), &doc); err != nil {
		t.Fatalf("pointer escape vector does not parse: %v", err)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("pointer escape vector holds no case")
	}
	return doc.Cases
}

// CheckEscape asserts that escape maps every case's token to its escaped form.
func CheckEscape(t *testing.T, escape func(token string) string) {
	t.Helper()
	for _, c := range Cases(t) {
		if got := escape(c.Token); got != c.Escaped {
			t.Errorf("case %q: escape(%q) = %q, want %q", c.Name, c.Token, got, c.Escaped)
		}
	}
}

// CheckUnescape asserts that unescape maps every case's escaped form to its token.
func CheckUnescape(t *testing.T, unescape func(escaped string) string) {
	t.Helper()
	for _, c := range Cases(t) {
		if got := unescape(c.Escaped); got != c.Token {
			t.Errorf("case %q: unescape(%q) = %q, want %q", c.Name, c.Escaped, got, c.Token)
		}
	}
}
