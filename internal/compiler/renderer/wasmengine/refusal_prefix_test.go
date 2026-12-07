// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasmengine_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// packagePrefix is the opening a refusal of this package must not carry. The
// package is internal to the compiler, so its name is nothing a reader of a
// diagnostic can look up or act on.
const packagePrefix = "wasmengine:"

// TestNoRefusalOpensWithThePackageName holds every production file of this
// package to refusals that open with what they are about rather than with the
// package's own name. It reads the files' syntax, so a literal wrapped onto the
// line after its call is read like one written beside it.
//
// The scan is run first over planted source carrying the prefix in both layouts,
// so a zero over the package is a zero from a scan that demonstrably finds the
// prefix, rather than from one that cannot.
func TestNoRefusalOpensWithThePackageName(t *testing.T) {
	const planted = `package planted

import (
	"errors"
	"fmt"
)

func sameLine() error { return fmt.Errorf("wasmengine: same line %d", 1) }

func wrapped() error {
	return fmt.Errorf(
		"wasmengine: wrapped onto the next line %d", 2)
}

func plain() error { return errors.New("wasmengine: through errors.New") }

func allowed() error { return fmt.Errorf("node %q: opens with its subject", "n") }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "planted.go", planted, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse planted source: %v", err)
	}
	if got, want := prefixedLiterals(fset, f), []string{"planted.go:8", "planted.go:12", "planted.go:15"}; !equal(got, want) {
		t.Fatalf("the scan over planted source found %v, want %v; a zero over the package would mean nothing", got, want)
	}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list package files: %v", err)
	}
	var found []string
	scanned := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		scanned++
		found = append(found, prefixedLiterals(fset, f)...)
	}
	if scanned == 0 {
		t.Fatal("no production file was scanned, so the zero below would hold over nothing")
	}
	for _, at := range found {
		t.Errorf("%s: a refusal opens with %q; open it with what it is about — the plugin, the node, the boundary or the source — or with \"internal error\"", at, packagePrefix)
	}
}

// prefixedLiterals returns the position, as file:line, of every string literal in
// f whose value opens with packagePrefix. Every literal is read rather than only
// the first argument of an error constructor, so a message built through any
// other call is held to the same opening.
func prefixedLiterals(fset *token.FileSet, f *ast.File) []string {
	var at []string
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil || !strings.HasPrefix(value, packagePrefix) {
			return true
		}
		pos := fset.Position(lit.Pos())
		at = append(at, pos.Filename+":"+strconv.Itoa(pos.Line))
		return true
	})
	return at
}

// equal reports whether got and want hold the same positions, in any order.
func equal(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	g := append([]string(nil), got...)
	w := append([]string(nil), want...)
	sort.Strings(g)
	sort.Strings(w)
	for i := range g {
		if g[i] != w[i] {
			return false
		}
	}
	return true
}
