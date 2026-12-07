// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validator

import (
	"errors"
	"fmt"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
)

// linkSpec is a chain over plain strings: link "n<i>" extends "n<i+1>" for as
// many links as the chain holds, and a reference past the last link names
// nothing.
func linkSpec(links int) ExtendsChainSpec[string] {
	index := func(link string) int {
		var i int
		_, _ = fmt.Sscanf(link, "n%d", &i)
		return i
	}
	return ExtendsChainSpec[string]{
		Key: func(s string) string { return s },
		ParentLink: func(s string) string {
			if next := index(s) + 1; next < links {
				return fmt.Sprintf("n%d", next)
			}
			return ""
		},
		Lookup: func(ref string) (string, bool) { return ref, index(ref) < links },
	}
}

// TestMissingExtendsParentRegistersItsOwnClass pins that the condition raised
// for an extends parent nothing provides is registered under a class code and
// sentence that say so, and that a chain longer than the bound stays a separate
// condition.
func TestMissingExtendsParentRegistersItsOwnClass(t *testing.T) {
	t.Parallel()
	missing := ExtendsChainSpec[string]{
		Key:        func(s string) string { return s },
		ParentLink: func(s string) string { return "absent" },
		Lookup:     func(string) (string, bool) { return "", false },
	}
	_, verr := ResolveExtendsChain(envelope.KindComponent, "child", missing)
	if verr == nil {
		t.Fatal("an unresolvable extends parent must halt the chain")
	}
	if !errors.Is(verr, ErrInheritanceMerge()) {
		t.Fatalf("the missing-parent failure must match the registered condition; got %v", verr)
	}
	if code, _ := cerrors.CodeOf(verr); code != "extends-parent-unresolved" {
		t.Errorf("class code = %q, want %q", code, "extends-parent-unresolved")
	}
	if message, _ := cerrors.MessageOf(verr); message != "extends parent not found" {
		t.Errorf("registered sentence = %q, want %q", message, "extends parent not found")
	}
	if short, _ := cerrors.ShortCodeOf(verr); short != "E0205" {
		t.Errorf("short code = %q, want E0205", short)
	}

	_, deep := ResolveExtendsChain(envelope.KindComponent, "n0", linkSpec(ExtendsChainBound()+1))
	if deep == nil {
		t.Fatal("a chain past the bound must be refused")
	}
	if !errors.Is(deep, ErrExtendsChainTooDeep()) {
		t.Errorf("a chain past the bound must match ErrExtendsChainTooDeep; got %v", deep)
	}
	if errors.Is(deep, ErrInheritanceMerge()) {
		t.Errorf("a chain past the bound must not match the missing-parent condition; got %v", deep)
	}
}
