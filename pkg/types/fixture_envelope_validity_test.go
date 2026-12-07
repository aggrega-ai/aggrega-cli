// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
)

// negativeFixtureMarker, written as a comment on the line above a
// yaml.Unmarshal call, declares that the document the call decodes is
// deliberately refused by the envelope schema.
const negativeFixtureMarker = "negative fixture:"

// envelopeFixtureRefusals returns one report per yaml.Unmarshal call in src
// whose document names an apiVersion and a kind and is refused by the envelope
// schema, unless the line above the call carries the negative-fixture marker,
// and one report per marked call whose document the schema accepts, since a
// marker outliving its fault would hide a later regression.
// The call's argument is a string literal, a []byte of one, or an identifier
// bound to one earlier in the enclosing function or at package level.
func envelopeFixtureRefusals(t *testing.T, filename string, src any) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", filename, err)
	}
	markerLines := map[int]bool{}
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			if strings.Contains(c.Text, negativeFixtureMarker) {
				markerLines[fset.Position(c.End()).Line] = true
			}
		}
	}
	pkgLits := map[string]string{}
	for _, d := range file.Decls {
		if gd, ok := d.(*ast.GenDecl); ok {
			collectBindings(gd, pkgLits)
		}
	}
	var out []string
	check := func(call *ast.CallExpr, lits map[string]string) {
		if len(call.Args) < 1 {
			return
		}
		doc, ok := literalString(call.Args[0], lits)
		if !ok {
			return
		}
		var head map[string]any
		if yaml.Unmarshal([]byte(doc), &head) != nil || head["apiVersion"] == nil || head["kind"] == nil {
			return
		}
		kind, _ := head["kind"].(string)
		line := fset.Position(call.Pos()).Line
		marked := markerLines[line-1] || markerLines[line]
		_, err := envelope.ValidateBytes(envelope.Kind(kind), []byte(doc), filename)
		switch {
		case err != nil && !marked:
			first, _, _ := strings.Cut(err.Error(), "\n")
			out = append(out, filename+":"+strconv.Itoa(line)+": "+first)
		case err == nil && marked:
			out = append(out, filename+":"+strconv.Itoa(line)+": the envelope accepts this document, so the marker's fault is gone: drop the marker")
		}
	}
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		lits := map[string]string{}
		for k, v := range pkgLits {
			lits[k] = v
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.DeclStmt:
				if gd, ok := n.Decl.(*ast.GenDecl); ok {
					collectBindings(gd, lits)
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					id, ok := lhs.(*ast.Ident)
					if !ok || len(n.Lhs) != len(n.Rhs) {
						continue
					}
					if s, ok := literalString(n.Rhs[i], lits); ok {
						lits[id.Name] = s
					} else {
						delete(lits, id.Name)
					}
				}
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Unmarshal" {
					if x, ok := sel.X.(*ast.Ident); ok && x.Name == "yaml" {
						check(n, lits)
					}
				}
			}
			return true
		})
	}
	return out
}

func collectBindings(gd *ast.GenDecl, into map[string]string) {
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok || len(vs.Names) != len(vs.Values) {
			continue
		}
		for i, name := range vs.Names {
			if s, ok := literalString(vs.Values[i], into); ok {
				into[name.Name] = s
			}
		}
	}
}

// literalString evaluates a string literal, a []byte or string conversion of
// one, a concatenation of those, or an identifier bound in lits.
func literalString(e ast.Expr, lits map[string]string) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.Ident:
		s, ok := lits[e.Name]
		return s, ok
	case *ast.ParenExpr:
		return literalString(e.X, lits)
	case *ast.CallExpr:
		if len(e.Args) != 1 {
			return "", false
		}
		switch f := e.Fun.(type) {
		case *ast.ArrayType:
			if id, ok := f.Elt.(*ast.Ident); ok && id.Name == "byte" {
				return literalString(e.Args[0], lits)
			}
		case *ast.Ident:
			if f.Name == "string" {
				return literalString(e.Args[0], lits)
			}
		}
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		l, ok1 := literalString(e.X, lits)
		r, ok2 := literalString(e.Y, lits)
		return l + r, ok1 && ok2
	}
	return "", false
}

// TestEnvelopeFixtureCheckerReportsRefusedLiteral proves the checker before it
// is trusted over the package's tests: a schema-valid literal is not reported,
// a Workload carrying the forbidden metadata.name is, and the marker silences
// only the call it sits above.
func TestEnvelopeFixtureCheckerReportsRefusedLiteral(t *testing.T) {
	const prelude = "package p\nimport \"go.yaml.in/yaml/v3\"\nfunc f() {\nvar v any\n"
	valid := prelude + "src := `\napiVersion: aggrega.ai/v1beta1\nkind: Workload\ncontainers: {main: {image: app}}\n`\n_ = yaml.Unmarshal([]byte(src), &v)\n}\n"
	invalid := prelude + "src := `\napiVersion: aggrega.ai/v1beta1\nkind: Workload\nmetadata: {name: forbidden}\ncontainers: {main: {image: app}}\n`\n_ = yaml.Unmarshal([]byte(src), &v)\n}\n"
	marked := prelude + "src := `\napiVersion: aggrega.ai/v1beta1\nkind: Workload\nmetadata: {name: forbidden}\ncontainers: {main: {image: app}}\n`\n// negative fixture: planted\n_ = yaml.Unmarshal([]byte(src), &v)\n}\n"

	if got := envelopeFixtureRefusals(t, "valid.go", valid); len(got) != 0 {
		t.Fatalf("schema-valid literal reported: %v", got)
	}
	if got := envelopeFixtureRefusals(t, "invalid.go", invalid); len(got) != 1 || !strings.Contains(got[0], "invalid.go:") {
		t.Fatalf("schema-invalid literal reports = %v; want exactly one, naming the file", got)
	}
	if got := envelopeFixtureRefusals(t, "marked.go", marked); len(got) != 0 {
		t.Fatalf("marked negative fixture reported: %v", got)
	}
	staleMarker := prelude + "src := `\napiVersion: aggrega.ai/v1beta1\nkind: Workload\ncontainers: {main: {image: app}}\n`\n// negative fixture: planted\n_ = yaml.Unmarshal([]byte(src), &v)\n}\n"
	if got := envelopeFixtureRefusals(t, "stale.go", staleMarker); len(got) != 1 || !strings.Contains(got[0], "stale.go:") || !strings.Contains(got[0], "drop the marker") {
		t.Fatalf("marker on a schema-valid literal reports = %v; want exactly one, naming the file and asking to drop the marker", got)
	}
}

// TestEnvelopeFixturesAreSchemaValid holds every YAML document a pkg/types test
// decodes with a bare yaml.Unmarshal, and that names an apiVersion and a kind,
// to the envelope schema, so a fixture cannot drift into an invalid shape that
// the bare decode accepts. A deliberately invalid document says so with a
// "negative fixture: <reason>" comment on the line above the call.
func TestEnvelopeFixturesAreSchemaValid(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob pkg/types tests: %v (%d files)", err, len(files))
	}
	for _, f := range files {
		for _, report := range envelopeFixtureRefusals(t, f, nil) {
			t.Error(report)
		}
	}
}
