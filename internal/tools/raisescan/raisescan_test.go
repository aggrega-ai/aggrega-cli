// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package raisescan

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// raisedFixture reads the fixture module the generator's tests share, so the
// reader is held to the same tree the generator's own expectations are written
// against.
func raisedFixture(t *testing.T) map[string]bool {
	t.Helper()
	got, err := Raised("../errindex/testdata/raised", "example.test/raised")
	if err != nil {
		t.Fatalf("Raised: %v", err)
	}
	return got
}

func TestRaised_AnswersPerPackageHandleAndReadsAMatchAsNoRaise(t *testing.T) {
	t.Parallel()
	got := raisedFixture(t)

	for handle, want := range map[string]bool{
		// Raised through the accessor, inside a package-level table.
		"pkg/thing.ErrStructLiteral": true,
		// Only ever matched, which asks whether something else raised it.
		"pkg/thing.ErrMatchedOnly": false,
		// One name in two packages, raised in exactly one: keyed on the bare
		// name the raised one would vouch for its twin.
		"pkg/dupa.ErrSameName": true,
		"pkg/dupb.ErrSameName": false,
		// An accessor returning the registered identity type rather than error,
		// raised through the accessor.
		"pkg/thing.ErrIdentityTyped": true,
	} {
		raised, tracked := got[handle]
		if !tracked {
			t.Fatalf("%s has no entry; the walk missed the accessor, so a false would read as a missing key", handle)
		}
		if raised != want {
			t.Errorf("Raised[%s] = %v, want %v", handle, raised, want)
		}
	}
}

// TestYieldsConditionAlone_ReadsErrorAndTheRegisteredIdentityTypeOnly holds the
// accessor signature to its two spellings, and to nothing else that shares a name
// with one of them.
//
// The identity type is recognised by the package it is imported from rather than
// by its name, because a type called Identity in any other package names no
// condition, and an accessor read as publishing one would put a handle on the
// reference that no caller can match.
func TestYieldsConditionAlone_ReadsErrorAndTheRegisteredIdentityTypeOnly(t *testing.T) {
	t.Parallel()

	const src = `package thing

import (
	cerrors "example.test/m/pkg/errors"
	"example.test/m/pkg/other"
)

func ErrPlain() error { return nil }
func ErrIdentity() cerrors.Identity { return nil }
func ErrForeignIdentity() other.Identity { return nil }
func ErrBareIdentity() Identity { return nil }
func ErrNamed() (err error) { return nil }
func ErrTakesOne(string) cerrors.Identity { return nil }
func ErrTwo() (cerrors.Identity, error) { return nil, nil }
`
	file, err := parser.ParseFile(token.NewFileSet(), "thing.go", src, 0)
	if err != nil {
		t.Fatalf("parse the signatures: %v", err)
	}
	imports := ImportMap(file, "example.test/m")
	want := map[string]bool{
		"ErrPlain":           true,
		"ErrIdentity":        true,
		"ErrForeignIdentity": false,
		"ErrBareIdentity":    false,
		"ErrNamed":           false,
		"ErrTakesOne":        false,
		"ErrTwo":             false,
	}
	seen := 0
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		seen++
		if got := YieldsConditionAlone(fd.Type, imports); got != want[fd.Name.Name] {
			t.Errorf("YieldsConditionAlone(%s) = %v, want %v", fd.Name.Name, got, want[fd.Name.Name])
		}
	}
	if seen != len(want) {
		t.Fatalf("read %d declarations of the %d written; the parse dropped some", seen, len(want))
	}
}
