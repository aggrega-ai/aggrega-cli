// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The guard behind the verbatim rule: a failure of a lifted operation reaches the
// caller in the shared layer's own words. An operation the command line and this
// server both run decides its error text once; a handler that wraps that text in
// a sentence of its own makes the two surfaces say different things about one
// failure, and no per-tool parity test notices a handler no test calls with that
// failure.
//
// A site is checked when the argument of an envelope constructor (errorResult or
// structuredErrorResult) mentions an error variable whose nearest preceding
// assignment in the same function takes its value from a call into an operations
// package (an import named like "compilerops" or "publishops"). The mention
// passes when the error travels as a call argument or through its own Error
// method into one of the package's renderers, and fails when it sits under a
// string concatenation or a fmt formatting call, which is the message being
// composed over it.
//
// What this reads is syntax. A renderer that composes inside its own body is
// outside its reach; those renderers are the package's explain helpers, which
// carry the error's text whole.

// composingLiftedErrorSites is the ledger of sites that compose over a lifted
// operation's error on purpose, keyed "<file>:<function>" with the reason. It is
// meant to stay empty.
var composingLiftedErrorSites = map[string]string{}

// liftedErrorSite names one envelope construction site that composes over a
// lifted operation's error.
type liftedErrorSite struct {
	key  string
	line int
}

// composingLiftedSites returns the envelope construction sites of one parsed file
// that compose over an error returned by an operations package, and the number of
// sites it checked whose error passes through verbatim, so the caller can tell a
// clean corpus from one the walk did not reach.
func composingLiftedSites(fset *token.FileSet, file *ast.File, fileName string) (composing []liftedErrorSite, verbatim int) {
	opsImports := map[string]bool{}
	for _, imp := range file.Imports {
		path := strings.Trim(imp.Path.Value, `"`)
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if strings.HasSuffix(name, "ops") {
			opsImports[name] = true
		}
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Name.Name == "errorResult" || fn.Name.Name == "structuredErrorResult" {
			continue
		}
		assigns := liftedAssignments(fn.Body, opsImports)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isEnvelopeConstructor(call) || len(call.Args) == 0 {
				return true
			}
			for _, use := range liftedErrorUses(call.Args[0], call.Pos(), assigns) {
				if use.composed {
					composing = append(composing, liftedErrorSite{
						key:  fileName + ":" + fn.Name.Name,
						line: fset.Position(call.Pos()).Line,
					})
				} else {
					verbatim++
				}
			}
			return true
		})
	}
	return composing, verbatim
}

// isEnvelopeConstructor reports whether a call builds a failure result.
func isEnvelopeConstructor(call *ast.CallExpr) bool {
	ident, ok := call.Fun.(*ast.Ident)
	return ok && (ident.Name == "errorResult" || ident.Name == "structuredErrorResult")
}

// liftedAssignments maps each identifier assigned in body from a call into an
// operations package to the source positions of those assignments, ascending.
// Every other assignment of the same name is recorded too, under the key with a
// negative sense, so the nearest preceding one decides.
type liftedAssignment struct {
	pos    token.Pos
	lifted bool
}

func liftedAssignments(body *ast.BlockStmt, opsImports map[string]bool) map[string][]liftedAssignment {
	out := map[string][]liftedAssignment{}
	// The error is the last value a Go operation returns, so only the last name an
	// assignment binds is taken for the error; the values beside it are results.
	record := func(lhs []ast.Expr, rhs []ast.Expr, pos token.Pos) {
		lifted := false
		for _, r := range rhs {
			if intoOperationsPackage(r, opsImports) {
				lifted = true
			}
		}
		if len(lhs) == 0 {
			return
		}
		if id, ok := lhs[len(lhs)-1].(*ast.Ident); ok && id.Name != "_" {
			out[id.Name] = append(out[id.Name], liftedAssignment{pos: pos, lifted: lifted})
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			record(s.Lhs, s.Rhs, s.Pos())
		case *ast.ValueSpec:
			lhs := make([]ast.Expr, len(s.Names))
			for i, id := range s.Names {
				lhs[i] = id
			}
			record(lhs, s.Values, s.Pos())
		}
		return true
	})
	for name := range out {
		sort.Slice(out[name], func(i, j int) bool { return out[name][i].pos < out[name][j].pos })
	}
	return out
}

// intoOperationsPackage reports whether an expression is a call into an
// operations package, looking through an index or parentheses around the call.
func intoOperationsPackage(e ast.Expr, opsImports map[string]bool) bool {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
			continue
		case *ast.IndexExpr:
			e = x.X
			continue
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok {
				return false
			}
			pkg, ok := sel.X.(*ast.Ident)
			return ok && opsImports[pkg.Name]
		}
		return false
	}
}

// liftedErrorUse is one mention of a lifted operation's error inside an envelope
// argument.
type liftedErrorUse struct {
	composed bool
}

// liftedErrorUses finds, in the first argument of an envelope constructor at
// callPos, every mention of an identifier whose nearest preceding assignment is a
// call into an operations package, and decides for each whether the error is
// composed over.
func liftedErrorUses(arg ast.Expr, callPos token.Pos, assigns map[string][]liftedAssignment) []liftedErrorUse {
	var uses []liftedErrorUse
	var walk func(n ast.Node, composing bool)
	walk = func(n ast.Node, composing bool) {
		switch x := n.(type) {
		case *ast.Ident:
			if isLiftedAt(x.Name, callPos, assigns) {
				uses = append(uses, liftedErrorUse{composed: composing})
			}
		case *ast.BinaryExpr:
			walk(x.X, composing || x.Op == token.ADD)
			walk(x.Y, composing || x.Op == token.ADD)
		case *ast.CallExpr:
			inner := composing || isFormattingCall(x)
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
				walk(sel.X, inner)
			}
			for _, a := range x.Args {
				walk(a, inner)
			}
		case *ast.SelectorExpr:
			walk(x.X, composing)
		case *ast.ParenExpr:
			walk(x.X, composing)
		}
	}
	walk(arg, false)
	return uses
}

// isLiftedAt reports whether the nearest assignment of name before pos takes its
// value from a call into an operations package.
func isLiftedAt(name string, pos token.Pos, assigns map[string][]liftedAssignment) bool {
	nearest := liftedAssignment{}
	found := false
	for _, a := range assigns[name] {
		if a.pos < pos {
			nearest, found = a, true
		}
	}
	return found && nearest.lifted
}

// isFormattingCall reports whether a call builds text out of its arguments: a
// fmt print or error constructor, or a strings join or replace.
func isFormattingCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	switch pkg.Name {
	case "fmt":
		return strings.HasPrefix(sel.Sel.Name, "Sprint") || sel.Sel.Name == "Errorf"
	case "strings":
		return sel.Sel.Name == "Join" || strings.HasPrefix(sel.Sel.Name, "Replace")
	}
	return false
}

// TestLiftedOperationsCarryTheSharedLayersErrorVerbatim is the guard.
func TestLiftedOperationsCarryTheSharedLayersErrorVerbatim(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	fset := token.NewFileSet()
	found := map[string][]int{}
	files, verbatim := 0, 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		files++
		composing, ok := composingLiftedSites(fset, file, name)
		verbatim += ok
		for _, site := range composing {
			found[site.key] = append(found[site.key], site.line)
		}
	}

	// Self-calibration: a walk that reached no verbatim site has measured nothing,
	// and its empty set of composing sites would read as a pass.
	if files < 10 || verbatim < 10 {
		t.Fatalf("the walk parsed %d file(s) and found %d envelope site(s) carrying a lifted operation's error "+
			"verbatim; it cannot have reached the package's handlers, so an empty set of composing sites "+
			"would be a property of the walk", files, verbatim)
	}

	keys := make([]string, 0, len(found)+len(composingLiftedErrorSites))
	seen := map[string]bool{}
	for k := range found {
		keys = append(keys, k)
		seen[k] = true
	}
	for k := range composingLiftedErrorSites {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		lines, composes := found[k]
		reason, ledgered := composingLiftedErrorSites[k]
		switch {
		case composes && !ledgered:
			t.Errorf("%s composes a message over the error a lifted operation returned (line(s) %v). "+
				"Pass the error to the explain helper whole so the caller reads the shared layer's own text; "+
				"if this site runs before any operation and the composition is the whole answer, add it to "+
				"composingLiftedErrorSites with the reason", k, lines)
		case !composes && ledgered:
			t.Errorf("%s has a ledger entry (%q) and no longer composes over a lifted operation's error. "+
				"Remove the entry", k, reason)
		}
	}
}

// TestVerbatimGuardNamesAComposingSite proves the guard's walk against a planted
// handler: one that builds its message as "build failed: " + err.Error() over an
// operation's error is named, and the verbatim spellings beside it are not.
func TestVerbatimGuardNamesAComposingSite(t *testing.T) {
	const src = `package mcp

import "example.invalid/compilerops"

func composing() {
	res, err := compilerops.Run()
	_ = res
	if err != nil {
		return errorResult("build failed: " + err.Error())
	}
}

func formatted() {
	_, err := compilerops.Run()
	if err != nil {
		return errorResult(fmt.Sprintf("failed: %v", err))
	}
}

func verbatimThroughHelper() {
	_, err := compilerops.Run()
	if err != nil {
		return errorResult(explainToolError("Could not run.", err, ""))
	}
}

func verbatimDirect() {
	_, err := compilerops.Run()
	if err != nil {
		return errorResult(err.Error())
	}
}

func notAnOperation() {
	err := somethingLocal()
	if err != nil {
		return errorResult("refused: " + err.Error())
	}
}

func aResultIsNotTheError() {
	res, err := compilerops.Run()
	if err != nil {
		return errorResult("refused " + res.Name)
	}
}

func reassigned() {
	_, err := compilerops.Run()
	_ = err
	err = somethingLocal()
	if err != nil {
		return errorResult("refused: " + err.Error())
	}
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "planted.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse planted source: %v", err)
	}
	composing, verbatim := composingLiftedSites(fset, file, "planted.go")
	var got []string
	for _, s := range composing {
		got = append(got, s.key)
	}
	want := []string{"planted.go:composing", "planted.go:formatted"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("composing sites = %v, want %v", got, want)
	}
	if verbatim != 2 {
		t.Errorf("verbatim sites = %d, want 2 (the helper and the direct spelling)", verbatim)
	}
}
