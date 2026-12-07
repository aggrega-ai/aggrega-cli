// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package testhygiene holds repository-wide checks over the test sources
// themselves.
package testhygiene

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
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
// errortext_baseline.txt. An entry whose function no longer offends fails the
// test, but a line added for a new offender passes: keeping the list from
// growing is a convention enforced by review, not by this check.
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
				if functionMatchesErrorBothWays(fn.Body, importPaths(node)) {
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
// or `!=`) and is also the first argument of errors.Is or errors.As. The
// package of each call is resolved through imports, so an aliased import of
// "errors" or "strings" counts the same as the unaliased one.
func functionMatchesErrorBothWays(body *ast.BlockStmt, imports map[string]string) bool {
	text := map[string]bool{}
	sentinel := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CallExpr:
			pkg, name, ok := qualifiedCall(v, imports)
			if !ok || len(v.Args) == 0 {
				return true
			}
			switch {
			case pkg == "strings" && textMatchers[name]:
				if x, ok := errorReceiver(v.Args[0]); ok {
					text[x] = true
				}
			case pkg == "errors" && sentinelMatchers[name]:
				if x := exprText(v.Args[0]); x != "" {
					sentinel[x] = true
				}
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

// importPaths maps each name a file's imports bind (the alias, or the last
// element of the path) to the import path. Blank and dot imports bind no name.
func importPaths(f *ast.File) map[string]string {
	out := map[string]string{}
	for _, spec := range f.Imports {
		path := strings.Trim(spec.Path.Value, "`\"")
		name := path[strings.LastIndex(path, "/")+1:]
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "_" || name == "." {
			continue
		}
		out[name] = path
	}
	return out
}

// qualifiedCall returns the import path of the package and the function name
// of a `pkg.Name(...)` call, resolving pkg through imports; ok is false when
// the qualifier is not an imported package.
func qualifiedCall(c *ast.CallExpr, imports map[string]string) (pkg, name string, ok bool) {
	sel, isSel := c.Fun.(*ast.SelectorExpr)
	if !isSel {
		return "", "", false
	}
	id, isID := sel.X.(*ast.Ident)
	if !isID {
		return "", "", false
	}
	path, imported := imports[id.Name]
	if !imported {
		return "", "", false
	}
	return path, sel.Sel.Name, true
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
	x := exprText(sel.X)
	return x, x != ""
}

// exprText keys an expression by its printed form together with the variable
// its leftmost identifier resolves to, so two different expressions never share
// a key and two variables that happen to share a name (an `err` declared in
// separate scopes) are told apart. An identifier the file does not declare
// keys by its printed form alone.
func exprText(e ast.Expr) string {
	text := types.ExprString(e)
	if root := rootIdent(e); root != nil && root.Obj != nil {
		return fmt.Sprintf("%s@%p", text, root.Obj)
	}
	return text
}

// rootIdent returns the leftmost identifier of a selector, index, call, paren
// or star chain, or nil when the expression does not start from one.
func rootIdent(e ast.Expr) *ast.Ident {
	for {
		switch v := e.(type) {
		case *ast.Ident:
			return v
		case *ast.SelectorExpr:
			e = v.X
		case *ast.IndexExpr:
			e = v.X
		case *ast.CallExpr:
			e = v.Fun
		case *ast.ParenExpr:
			e = v.X
		case *ast.StarExpr:
			e = v.X
		default:
			return nil
		}
	}
}

// TestErrorTextCensusKeysEveryExpressionByItsPrintedForm plants functions whose
// error is an index or call expression: two different indexes never count as
// the same error, and the same index on both sides does. Aliased imports of
// errors and strings are read as those packages.
func TestErrorTextCensusKeysEveryExpressionByItsPrintedForm(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "internal", "planted")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package planted

import (
	"errors"
	stderrors "errors"
	str "strings"
	"strings"
	"testing"
)

var errSentinel = errors.New("x")

func TestDifferentIndexes(t *testing.T) {
	errs := []error{errSentinel, errSentinel}
	if !errors.Is(errs[0], errSentinel) || errs[1].Error() != "x" {
		t.Fatal("different errors")
	}
}

func TestSameIndex(t *testing.T) {
	errs := []error{errSentinel}
	if !errors.Is(errs[0], errSentinel) || !strings.Contains(errs[0].Error(), "x") {
		t.Fatal("same error")
	}
}

func TestDifferentCalls(t *testing.T) {
	if !errors.Is(first(), errSentinel) || second().Error() != "x" {
		t.Fatal("different errors")
	}
}

func TestShadowedErrors(t *testing.T) {
	if err := errSentinel; err.Error() != "x" {
		t.Fatal("text")
	}
	if _, err := first(), second(); !errors.Is(err, errSentinel) {
		t.Fatal("a different err")
	}
}

func TestAliasedImports(t *testing.T) {
	err := errSentinel
	if !stderrors.Is(err, errSentinel) || err.Error() != "x" {
		t.Fatal("aliased errors package")
	}
}

func TestAliasedStrings(t *testing.T) {
	err := errSentinel
	if !errors.Is(err, errSentinel) || !str.Contains(err.Error(), "x") {
		t.Fatal("aliased strings package")
	}
}

func first() error  { return errSentinel }
func second() error { return errSentinel }
`
	if err := os.WriteFile(filepath.Join(dir, "planted_test.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := offendingTestFunctions(root, []string{"internal"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"internal/planted/planted_test.go:TestAliasedImports",
		"internal/planted/planted_test.go:TestAliasedStrings",
		"internal/planted/planted_test.go:TestSameIndex",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("census reported %v, want exactly %v", got, want)
	}
}
