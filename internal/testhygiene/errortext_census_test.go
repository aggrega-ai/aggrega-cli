// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package testhygiene holds repository-wide checks over the test sources
// themselves.
package testhygiene

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// moduleRoot is the aggrega-cli module root, relative to this package.
const moduleRoot = "../.."

// censusRoots are the module directories whose test files the census reads.
var censusRoots = []string{"internal", "pkg", "cmd"}

// textMatchers are the strings-package functions whose first argument, when
// it is `x.Error()`, matches an error by its rendered text.
var textMatchers = map[string]bool{
	"Contains": true, "HasPrefix": true, "HasSuffix": true,
	"EqualFold": true, "Index": true,
}

// sentinelMatchers are the errors-package functions that match an error by
// identity or type.
var sentinelMatchers = map[string]bool{"Is": true, "As": true}

// TestNoTestAssertsErrorTextBesideASentinelAssertion fails when a test
// function matches an error by its rendered text and also matches the same
// error value by sentinel or type. A condition already reachable through an
// accessor is asserted through it; the text assertion beside it is the
// copy that goes stale. Existing offenders are listed in
// errortext_baseline.txt, which can only shrink: an entry whose function no
// longer offends fails the test.
func TestNoTestAssertsErrorTextBesideASentinelAssertion(t *testing.T) {
	found, err := offendingTestFunctions(moduleRoot, censusRoots)
	if err != nil {
		t.Fatalf("census: %v", err)
	}
	baseline := readBaseline(t)

	var fresh, stale []string
	for _, f := range found {
		if !baseline[f] {
			fresh = append(fresh, f)
		}
	}
	foundSet := map[string]bool{}
	for _, f := range found {
		foundSet[f] = true
	}
	for b := range baseline {
		if !foundSet[b] {
			stale = append(stale, b)
		}
	}
	sort.Strings(stale)

	if len(fresh) > 0 {
		t.Errorf("test functions assert error text beside a sentinel assertion on the same error; "+
			"assert the condition through its accessor (or the finding's own detail) and drop the text match. "+
			"Offenders (<file>:<function>):\n%s", strings.Join(fresh, "\n"))
	}
	if len(stale) > 0 {
		t.Errorf("baseline entries no longer offend; remove them from errortext_baseline.txt:\n%s",
			strings.Join(stale, "\n"))
	}
}

// TestErrorTextCensusReportsOnlyTheOffendingFunction plants one offending and
// one clean function and requires the census to name exactly the offender.
func TestErrorTextCensusReportsOnlyTheOffendingFunction(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "internal", "planted")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package planted

import (
	"errors"
	"strings"
	"testing"
)

var errSentinel = errors.New("x")

func TestOffends(t *testing.T) {
	err := errSentinel
	if !errors.Is(err, errSentinel) {
		t.Fatal("sentinel")
	}
	if !strings.Contains(err.Error(), "x") {
		t.Fatal("text")
	}
}

func TestTextOnly(t *testing.T) {
	err := errSentinel
	if err.Error() != "x" {
		t.Fatal("text")
	}
}

func TestSentinelOnly(t *testing.T) {
	err := errSentinel
	if !errors.Is(err, errSentinel) {
		t.Fatal("sentinel")
	}
}

func TestTwoErrors(t *testing.T) {
	a, b := errSentinel, errSentinel
	if !errors.Is(a, errSentinel) || b.Error() != "x" {
		t.Fatal("different values")
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "planted_test.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := offendingTestFunctions(root, []string{"internal"})
	if err != nil {
		t.Fatal(err)
	}
	want := "internal/planted/planted_test.go:TestOffends"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("census reported %v, want exactly [%s]", got, want)
	}
}

// readBaseline returns the baseline entries as a set.
func readBaseline(t *testing.T) map[string]bool {
	t.Helper()
	data, err := os.ReadFile("errortext_baseline.txt")
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	set := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			set[line] = true
		}
	}
	return set
}

// offendingTestFunctions walks the _test.go files under each dir of roots
// (testdata excluded) and returns, sorted, one "<file>:<function>" entry per
// top-level function in which a single expression is matched both by error
// text and by errors.Is/As. Paths are slash-separated and relative to root.
func offendingTestFunctions(root string, dirs []string) ([]string, error) {
	var out []string
	for _, d := range dirs {
		base := filepath.Join(root, d)
		if _, err := os.Stat(base); err != nil {
			continue
		}
		err := filepath.WalkDir(base, func(path string, de fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if de.IsDir() {
				if de.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			node, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				return perr
			}
			rel, rerr := filepath.Rel(root, path)
			if rerr != nil {
				return rerr
			}
			rel = filepath.ToSlash(rel)
			for _, decl := range node.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				if functionMatchesErrorBothWays(fn.Body) {
					out = append(out, rel+":"+fn.Name.Name)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}

// functionMatchesErrorBothWays reports whether the body holds an expression x
// that is matched by text (`strings.<matcher>(x.Error(), ...)`, `x.Error() ==`
// or `!=`) and is also the first argument of errors.Is or errors.As.
func functionMatchesErrorBothWays(body *ast.BlockStmt) bool {
	text := map[string]bool{}
	sentinel := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CallExpr:
			pkg, name, ok := qualifiedCall(v)
			if !ok || len(v.Args) == 0 {
				return true
			}
			switch {
			case pkg == "strings" && textMatchers[name]:
				if x, ok := errorReceiver(v.Args[0]); ok {
					text[x] = true
				}
			case pkg == "errors" && sentinelMatchers[name]:
				sentinel[exprText(v.Args[0])] = true
			}
		case *ast.BinaryExpr:
			if v.Op == token.EQL || v.Op == token.NEQ {
				if x, ok := errorReceiver(v.X); ok {
					text[x] = true
				}
				if x, ok := errorReceiver(v.Y); ok {
					text[x] = true
				}
			}
		}
		return true
	})
	for x := range text {
		if sentinel[x] {
			return true
		}
	}
	return false
}

// qualifiedCall returns the package identifier and function name of a
// `pkg.Name(...)` call.
func qualifiedCall(c *ast.CallExpr) (pkg, name string, ok bool) {
	sel, isSel := c.Fun.(*ast.SelectorExpr)
	if !isSel {
		return "", "", false
	}
	id, isID := sel.X.(*ast.Ident)
	if !isID {
		return "", "", false
	}
	return id.Name, sel.Sel.Name, true
}

// errorReceiver returns the text of x when e is the call `x.Error()`.
func errorReceiver(e ast.Expr) (string, bool) {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 0 {
		return "", false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Error" {
		return "", false
	}
	return exprText(sel.X), true
}

// exprText renders an identifier or selector chain; any other expression
// renders as the empty string, which never matches.
func exprText(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		if x := exprText(v.X); x != "" {
			return x + "." + v.Sel.Name
		}
	}
	return ""
}
