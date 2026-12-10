// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
)

// deactivatedSentence is the sentence the component-deactivated fact's Doc and
// two hand-written pages each state in their own words around it. The first
// word is compared case-insensitively because the Doc and the page open it at
// different places in a sentence.
const deactivatedSentence = "switching a component off is an authoring act, and the Release that configures it is not expected to be rewritten in the same edit"

// factDocByName returns the Doc of the fact declaration named name in the
// factgen registry source, with its concatenated literals joined. The registry
// belongs to a generator program, so the test reads its syntax instead of
// importing it.
func factDocByName(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", "compiler", "constraint", "factgen", "registry.go")
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	var doc string
	var found bool
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		var gotName, gotDoc string
		var hasDoc bool
		for _, e := range lit.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				return true
			}
			switch key.Name {
			case "Name":
				if s, ok := joinedLiteral(kv.Value); ok {
					gotName = s
				}
			case "Doc":
				if s, ok := joinedLiteral(kv.Value); ok {
					gotDoc, hasDoc = s, true
				}
			}
		}
		if gotName == name && hasDoc {
			doc, found = gotDoc, true
		}
		return true
	})
	if !found {
		t.Fatalf("the registry declares no fact named %q with a Doc; the reader is broken, not the pages", name)
	}
	return doc
}

// joinedLiteral evaluates a string literal or a concatenation of them.
func joinedLiteral(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		l, ok := joinedLiteral(v.X)
		if !ok {
			return "", false
		}
		r, ok := joinedLiteral(v.Y)
		return l + r, ok
	}
	return "", false
}

// flatten collapses every whitespace run to one space and lowercases the text,
// so a wrapped Doc and a one-line page paragraph compare equal.
func flatten(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func TestRegistryDocSentenceMatchesTheEntityPage(t *testing.T) {
	t.Parallel()
	doc := flatten(factDocByName(t, "component-deactivated"))
	want := flatten(deactivatedSentence)
	if !strings.Contains(doc, want) {
		t.Fatalf("the component-deactivated Doc no longer carries the sentence %q", want)
	}
	// This is a pin: the copies agree today, so it passes at once and fails
	// only when one of them is reworded alone.
	for _, page := range []string{
		wasmtest.SiblingPath(t, "aggrega-docs", "language-reference", "entities", "aggregate.md"),
		wasmtest.SiblingPath(t, "aggrega-docs", "language-reference", "errors", "fatal-halts.md"),
	} {
		b, err := os.ReadFile(page)
		if err != nil {
			t.Fatalf("read %s: %v", page, err)
		}
		if !strings.Contains(flatten(string(b)), want) {
			t.Errorf("%s does not carry the sentence the registry Doc states: %q", page, want)
		}
	}
}

func TestRegistryDocSentenceGateFailsOnAChangedWord(t *testing.T) {
	t.Parallel()
	page := "A component switched off stays nameable. Switching a component off is an authoring art, and the Release that configures it is not expected to be rewritten in the same edit."
	if strings.Contains(flatten(page), flatten(deactivatedSentence)) {
		t.Fatal("the planted page differs in one word and must not match")
	}
	good := strings.Replace(page, "authoring art", "authoring act", 1)
	if !strings.Contains(flatten(good), flatten(deactivatedSentence)) {
		t.Fatal("the unplanted page must match; the comparison is broken")
	}
}
