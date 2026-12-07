// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// inertOmitemptyFields parses one Go source and returns "Type.Field" for every
// named struct field whose type is an OrderedMap instantiation and whose json
// tag carries omitempty. encoding/json treats omitempty as a no-op on a struct
// value, and an OrderedMap is a struct, so the tag only states something once
// it says omitzero; a pointer to an OrderedMap is not a struct value and is not
// considered here.
func inertOmitemptyFields(t *testing.T, filename string, src any) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", filename, err)
	}
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			return true
		}
		for _, f := range st.Fields.List {
			if f.Tag == nil || !isOrderedMapExpr(f.Type) {
				continue
			}
			tag, err := strconv.Unquote(f.Tag.Value)
			if err != nil {
				t.Fatalf("%s: unquote tag of %s: %v", filename, ts.Name.Name, err)
			}
			if !jsonTagHasOmitempty(reflect.StructTag(tag).Get("json")) {
				continue
			}
			for _, name := range f.Names {
				out = append(out, ts.Name.Name+"."+name.Name)
			}
		}
		return true
	})
	return out
}

// isOrderedMapExpr reports whether a field's type expression is OrderedMap[...]
// written bare or qualified, and not a pointer to one.
func isOrderedMapExpr(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.IndexExpr:
		return isOrderedMapName(x.X)
	case *ast.IndexListExpr:
		return isOrderedMapName(x.X)
	}
	return false
}

func isOrderedMapName(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name == "OrderedMap"
	case *ast.SelectorExpr:
		return x.Sel.Name == "OrderedMap"
	}
	return false
}

func jsonTagHasOmitempty(tag string) bool {
	parts := strings.Split(tag, ",")
	for _, p := range parts[1:] {
		if p == "omitempty" {
			return true
		}
	}
	return false
}

// TestOrderedMapFieldsCarryNoInertOmitempty holds every OrderedMap-typed field of
// this package to the one tag that acts on it. The planted source is checked
// first, so the scanner is shown to report the fault and to pass the correct
// spelling before the real tree is read.
func TestOrderedMapFieldsCarryNoInertOmitempty(t *testing.T) {
	const planted = `package p

type T struct {
	Inert   OrderedMap[string] ` + "`json:\"inert,omitempty,omitzero\"`" + `
	Correct OrderedMap[string] ` + "`json:\"correct,omitzero\"`" + `
	Pointer *OrderedMap[string] ` + "`json:\"pointer,omitempty\"`" + `
	Slice   []string ` + "`json:\"slice,omitempty\"`" + `
}
`
	got := inertOmitemptyFields(t, "planted.go", planted)
	if want := []string{"T.Inert"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("planted source: got %v, want %v", got, want)
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}
	var violations []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, f := range inertOmitemptyFields(t, name, src) {
			violations = append(violations, name+": "+f)
		}
	}
	if len(violations) > 0 {
		t.Errorf("OrderedMap fields carry omitempty, which does nothing on a struct value; "+
			"use `json:\"name,omitzero\"` instead:\n  %s", strings.Join(violations, "\n  "))
	}
}
