// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// docOfFunc returns the doc comment of the top-level function name in file, as
// plain text with the comment markers removed.
func docOfFunc(t *testing.T, file, name string) string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != name {
			continue
		}
		if fn.Doc == nil {
			t.Fatalf("%s: %s has no doc comment", file, name)
		}
		return fn.Doc.Text()
	}
	t.Fatalf("%s: no function %s", file, name)
	return ""
}

// TestSchemaCompileBoolFormsNameTheirClassifyingForm pins the doc comments of the
// bool-returning schema-compile functions: each names the classifying form that
// keeps the outcomes apart, and names the catalog-load pass that reports a body
// that does not compile, so the reliance on that pass is visible at both ends.
func TestSchemaCompileBoolFormsNameTheirClassifyingForm(t *testing.T) {
	const reporter = "validateSchemaPillarsPass"
	cases := []struct {
		label, file, fn string
		mustName        []string
	}{
		{
			label:    "resolver CompileComponentSchema",
			file:     "guard_schema.go",
			fn:       "CompileComponentSchema",
			mustName: []string{"CompileComponentContract", reporter},
		},
		{
			label:    "resolver CompileFeatureSchema",
			file:     "guard_schema.go",
			fn:       "CompileFeatureSchema",
			mustName: []string{"compileFeatureSchema", reporter},
		},
		{
			label:    "ir CompileFeatureSchema",
			file:     "../../internal/compiler/ir/schema_defaults.go",
			fn:       "CompileFeatureSchema",
			mustName: []string{"compileFeatureSchema", reporter},
		},
	}
	for _, c := range cases {
		doc := docOfFunc(t, c.file, c.fn)
		for _, want := range c.mustName {
			if !strings.Contains(doc, want) {
				t.Errorf("%s: doc comment does not name %q:\n%s", c.label, want, doc)
			}
		}
	}
}
