package renderer

import (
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

// TestSelfReportCensusRejectsAReversedOrder proves the census can fail: a
// runner returning the halt before the refusal, and one returning its halt
// alone, are both named.
func TestSelfReportCensusRejectsAReversedOrder(t *testing.T) {
	const reversed = `package p
func runA(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	return cmp.Or(halt(raised), selfReportRefusalOf(view))
}
func runB(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	return halt(raised)
}
func runC(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, nil)
	if err != nil {
		return err
	}
	return cmp.Or(selfReportRefusalOf(view), halt(raised))
}
`
	got := selfReportCensusOffenders(t, "planted.go", []byte(reversed))
	if len(got) != 2 || !strings.Contains(got[0], "runA") || !strings.Contains(got[1], "runB") {
		t.Fatalf("census named %q, want runA and runB only", got)
	}
}

// selfReportCensusOffenders names each return statement, after a function's first
// constraint.RunOn* call, that returns something other than a traversal error,
// cmp.Or with the refusal first, or the bare refusal.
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
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "constraint" &&
				strings.HasPrefix(sel.Sel.Name, "RunOn") &&
				(first == token.NoPos || call.Pos() < first) {
				first = call.Pos()
			}
			return true
		})
		if first == token.NoPos {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if _, nested := n.(*ast.FuncLit); nested {
				return false
			}
			ret, ok := n.(*ast.ReturnStmt)
			if !ok || ret.Pos() < first || len(ret.Results) == 0 {
				return true
			}
			if !returnsRefusalFirst(ret.Results[len(ret.Results)-1]) {
				out = append(out, fmt.Sprintf("%s: %s returns a halt without reading the self-report record first (%s)",
					fset.Position(ret.Pos()), fn.Name.Name, fset.Position(ret.Pos())))
			}
			return true
		})
	}
	return out
}

// returnsRefusalFirst reports whether expr is a traversal error, the bare
// refusal, cmp.Or whose first argument is the refusal, or the compiler's own
// internal-error halt for a render that reached the rule with no identity to ask
// it under (no rule ran, so no rule raised anything for a refusal to outrank).
func returnsRefusalFirst(expr ast.Expr) bool {
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name == "err"
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if isRefusalCall(call) || isInternalErrorCall(call) {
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

func isInternalErrorCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "cerrors" && sel.Sel.Name == "Unidentified"
}
