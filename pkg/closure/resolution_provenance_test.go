// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package closure_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
)

// TestResolutionSourcesListsEveryDeclaredConstant holds ResolutionSources()
// against the constants of type ResolutionSource that the source file declares,
// in both directions, so a new constant cannot be left out of the list.
func TestResolutionSourcesListsEveryDeclaredConstant(t *testing.T) {
	t.Parallel()
	file, err := parser.ParseFile(token.NewFileSet(), "resolution_provenance.go", nil, 0)
	if err != nil {
		t.Fatalf("parse resolution_provenance.go: %v", err)
	}
	var declared []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			id, ok := vs.Type.(*ast.Ident)
			if !ok || id.Name != "ResolutionSource" {
				continue
			}
			for _, v := range vs.Values {
				lit, ok := v.(*ast.BasicLit)
				if !ok {
					t.Fatalf("a ResolutionSource constant is not a string literal: %T", v)
				}
				word, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				declared = append(declared, word)
			}
		}
	}
	if len(declared) == 0 {
		t.Fatal("found no ResolutionSource constant in the source file; the parse is not reading them")
	}
	var listed []string
	for _, s := range closure.ResolutionSources() {
		listed = append(listed, string(s))
	}
	for _, w := range declared {
		if !slices.Contains(listed, w) {
			t.Errorf("constant %q is declared but missing from ResolutionSources()", w)
		}
	}
	for _, w := range listed {
		if !slices.Contains(declared, w) {
			t.Errorf("ResolutionSources() lists %q, which no constant declares", w)
		}
	}
}
