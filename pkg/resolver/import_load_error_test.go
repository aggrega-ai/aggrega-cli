// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestFileImportLoadErrorCarriesTheFragmentAdvice holds the constructor to what
// its callers rely on: the document-load condition, the file the load could not
// read as the diagnostic's source, and the fragment advice closing the message.
func TestFileImportLoadErrorCarriesTheFragmentAdvice(t *testing.T) {
	err := resolver.FileImportLoadError("/work/values.yaml", `Recipe "r" valuesMapping file import`, errors.New("no such file"))
	if !errors.Is(err, resolver.ErrYAMLLoad()) {
		t.Fatalf("error does not report the document-load condition: %v", err)
	}
	var ce *cerrors.CompilerError
	if !errors.As(err, &ce) {
		t.Fatalf("error is not the canonical envelope: %v", err)
	}
	if got := ce.Source().File; got != "/work/values.yaml" {
		t.Errorf("source file = %q; want the path that could not be read", got)
	}
	if !strings.HasSuffix(ce.Message(), types.ImportFragmentAdvice) {
		t.Errorf("message does not end with the fragment advice:\n got: %s", ce.Message())
	}
	if !strings.Contains(ce.Message(), "no such file") || !strings.Contains(ce.Message(), `Recipe "r" valuesMapping file import`) {
		t.Errorf("message drops the surface clause or the cause:\n got: %s", ce.Message())
	}
}

// handRaisedAdvice returns the positions of every ComposeMessage call in src
// whose third argument is types.ImportFragmentAdvice.
func handRaisedAdvice(t *testing.T, name string, src any) []token.Position {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	var found []token.Position
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 3 {
			return true
		}
		fn, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || fn.Sel.Name != "ComposeMessage" {
			return true
		}
		arg, ok := call.Args[2].(*ast.SelectorExpr)
		if !ok || arg.Sel.Name != "ImportFragmentAdvice" {
			return true
		}
		if pkg, ok := arg.X.(*ast.Ident); !ok || pkg.Name != "types" {
			return true
		}
		found = append(found, fset.Position(call.Pos()))
		return true
	})
	return found
}

// TestNoRaiseOfTheLoadConditionPassesAdviceByHand keeps the fragment advice
// attached in one place: a raise path that composes the load condition's message
// with the advice itself, instead of calling the constructor, is a path that can
// drop or reword it.
func TestNoRaiseOfTheLoadConditionPassesAdviceByHand(t *testing.T) {
	planted := "package p\n\nfunc f() {\n\t_ = cerrors.ComposeMessage(c, nil, types.ImportFragmentAdvice)\n}\n"
	if got := handRaisedAdvice(t, "planted.go", planted); len(got) != 1 {
		t.Fatalf("scan found %d hand-raised sites in a planted source; want 1", len(got))
	}
	clean := "package p\n\nfunc f() {\n\t_ = cerrors.ComposeMessage(c, nil, \"\")\n}\n"
	if got := handRaisedAdvice(t, "clean.go", clean); len(got) != 0 {
		t.Fatalf("scan flagged a call without the advice: %v", got)
	}

	home := "import_load_error.go"
	for _, root := range []string{"../../pkg", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if filepath.Base(path) == home && filepath.Base(filepath.Dir(path)) == "resolver" {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, pos := range handRaisedAdvice(t, path, src) {
				t.Errorf("%s passes the fragment advice to ComposeMessage by hand; call resolver.FileImportLoadError", pos)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
}
