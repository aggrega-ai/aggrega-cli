// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestEveryRuleInvocationReadsThePluginSelfReportRecordFirst holds the census
// the record's one reading rests on: every function of this package that runs
// rules through a constraint.RunOn* walk returns what it raised only as
// cmp.Or(selfReportRefusalOf(..), ..), the refusal first, or as the bare
// refusal where the rules raise advisories rather than halts. A failure of the
// traversal itself (a plain `err`) is returned before either. A runner that
// returned its halt alone would let a read the presentation could not answer
// be outranked by what a rule raised from the zero value it was handed.
func TestEveryRuleInvocationReadsThePluginSelfReportRecordFirst(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var offenders []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		offenders = append(offenders, selfReportCensusOffenders(t, name, src)...)
	}
	sort.Strings(offenders)
	for _, o := range offenders {
		t.Errorf("%s", o)
	}
}

// TestSelfReportCensusRejectsEveryEscape proves the census can fail. Each row is a
// runner that returns what its rules raised without reading the self-report record
// first, by one of the ways a returned expression could look acceptable: the halt
// before the refusal, the halt alone, a halt laundered through a variable named
// err, an internal-error halt in a function the census does not list, and a halt
// returned from inside a function literal. The last two rows are accepted and must
// raise nothing: the accepted shape, and an internal-error halt at a listed site.
func TestSelfReportCensusRejectsEveryEscape(t *testing.T) {
	const head = "package p\n"
	rows := []struct {
		name string
		file string
		src  string
		want []string
	}{
		{"the halt before the refusal", "", head + `
func runA(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	return cmp.Or(halt(raised), selfReportRefusalOf(view))
}`, []string{"runA"}},
		{"the halt alone", "", head + `
func runB(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	return halt(raised)
}`, []string{"runB"}},
		{"a halt laundered through err", "", head + `
func runD(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	err = halt(raised)
	return err
}`, []string{"runD"}},
		{"an internal error in an unlisted function", "", head + `
func runE(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	_ = raised
	return compilerFaultHalt(loc, "x")
}`, []string{"runE"}},
		{"a halt returned from a function literal", "", head + `
func runF(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	finish := func() error { return halt(raised) }
	return cmp.Or(selfReportRefusalOf(view), finish())
}`, []string{"runF"}},
		{"the accepted shape", "", head + `
func runC(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	return cmp.Or(selfReportRefusalOf(view), halt(raised))
}`, nil},
		{"an internal error at a listed site", "emitted_stage_rules.go", head + `
func runAttachmentEmissionCollisionRule(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	_ = raised
	return compilerFaultHalt(loc, "x")
}`, nil},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			file := cmp.Or(row.file, "planted.go")
			got := selfReportCensusOffenders(t, file, []byte(row.src))
			var names []string
			for _, g := range got {
				for _, fn := range []string{"runA", "runB", "runC", "runD", "runE", "runF"} {
					if strings.Contains(g, " "+fn+" ") {
						names = append(names, fn)
					}
				}
			}
			if strings.Join(names, ",") != strings.Join(row.want, ",") {
				t.Fatalf("census named %v from %q, want %v", names, got, row.want)
			}
		})
	}
}

// internalErrorSites lists, by file and function, the runners whose final return is
// the compiler's own internal-error halt, compilerFaultHalt, for a render that reached the rule with
// no identity to ask it under. No rule ran on that path, so no rule raised
// anything for a refusal to outrank. A function absent from this list returning
// such an error is named by the census.
var internalErrorSites = map[string]bool{
	"hydrated_stage_rules.go:runAttachmentArtifactPillarRule":            true,
	"hydrated_stage_rules.go:runAttachmentArtifactContentPinRule":        true,
	"emitted_stage_rules.go:runAttachmentEmissionCollisionRule":          true,
	"workload_environment_rules.go:runAttachmentWorkloadEnvironmentRule": true,
}

// selfReportCensusOffenders names each return statement, after a function's first
// constraint.RunOn* call, that returns something other than a traversal error (an
// err last assigned from a RunOn call), cmp.Or with the refusal first, the bare
// refusal, or an internal-error halt at a listed site. Returns inside function
// literals are held to the same rule.
func selfReportCensusOffenders(t *testing.T, name string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		first := token.NoPos
		var assigns []*ast.AssignStmt
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if isRunOnCall(n) && (first == token.NoPos || n.Pos() < first) {
					first = n.Pos()
				}
			case *ast.AssignStmt:
				assigns = append(assigns, n)
			}
			return true
		})
		if first == token.NoPos {
			continue
		}
		site := filepath.Base(name) + ":" + fn.Name.Name
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			ret, ok := n.(*ast.ReturnStmt)
			if !ok || ret.Pos() < first || len(ret.Results) == 0 {
				return true
			}
			if !returnsRefusalFirst(ret.Results[len(ret.Results)-1], ret.Pos(), assigns, internalErrorSites[site]) {
				out = append(out, fmt.Sprintf("%s: %s returns a halt without reading the self-report record first",
					fset.Position(ret.Pos()), fn.Name.Name))
			}
			return true
		})
	}
	return out
}

// isRunOnCall reports whether call is a constraint.RunOn* traversal.
func isRunOnCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "constraint" && strings.HasPrefix(sel.Sel.Name, "RunOn")
}

// lastErrAssignedFromRunOn reports whether the nearest assignment to err before
// pos takes its value from a constraint.RunOn* call, so a returned err is a failure
// of the traversal itself rather than a halt carried in a variable.
func lastErrAssignedFromRunOn(pos token.Pos, assigns []*ast.AssignStmt) bool {
	var last *ast.AssignStmt
	for _, a := range assigns {
		if a.Pos() >= pos {
			continue
		}
		for _, l := range a.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name == "err" && (last == nil || a.Pos() > last.Pos()) {
				last = a
			}
		}
	}
	if last == nil || len(last.Rhs) != 1 {
		return false
	}
	call, ok := last.Rhs[0].(*ast.CallExpr)
	return ok && isRunOnCall(call)
}

// returnsRefusalFirst reports whether expr is a traversal error, the bare
// refusal, cmp.Or whose first argument is the refusal, or, at a listed site, the
// compiler's own internal-error halt.
func returnsRefusalFirst(expr ast.Expr, pos token.Pos, assigns []*ast.AssignStmt, internalErrorSite bool) bool {
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name == "err" && lastErrAssignedFromRunOn(pos, assigns)
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if isRefusalCall(call) || (internalErrorSite && isInternalErrorCall(call)) {
		return true
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 {
		return false
	}
	if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "cmp" || sel.Sel.Name != "Or" {
		return false
	}
	first, ok := call.Args[0].(*ast.CallExpr)
	return ok && isRefusalCall(first)
}

func isRefusalCall(call *ast.CallExpr) bool {
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "selfReportRefusalOf"
}

// isInternalErrorCall reports whether call is compilerFaultHalt, the package's one
// home for the compiler's own internal-error halt.
func isInternalErrorCall(call *ast.CallExpr) bool {
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "compilerFaultHalt"
}
