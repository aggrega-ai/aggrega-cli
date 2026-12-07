// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package catalog

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// tierWording matches the numbered-tier vocabulary a refusal must not print: a
// reader meets the places that were consulted (the local catalog, the registry),
// never a numbered step of the lookup.
var tierWording = regexp.MustCompile(`tier-[0-9]|resolution tier`)

// tierLiteralsIn returns every string literal of src, comments excluded, that
// carries numbered-tier wording. A literal is scanned wherever it sits, so one
// handed to a helper that builds the refusal is found as well as one passed to
// fmt.Errorf.
func tierLiteralsIn(t *testing.T, name string, src any) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	var found []string
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		text, err := strconv.Unquote(lit.Value)
		if err == nil && tierWording.MatchString(text) {
			found = append(found, text)
		}
		return true
	})
	return found
}

// TestNoRefusalTextCarriesTierNumbers holds the non-test sources of the catalog
// and pull packages to refusal text that names where the registry and the cache
// were consulted in plain words. It first proves the scan finds a planted literal
// handed to a helper and one passed to fmt.Errorf, so an empty result on the real
// tree is not a scan that sees nothing.
func TestNoRefusalTextCarriesTierNumbers(t *testing.T) {
	t.Parallel()
	planted := `package p
import "fmt"
func f(u string) error { return g("tier-3 pull " + u) }
func h(u string) error { return fmt.Errorf("x: tier-3 pull %s", u) }
func k() string { return "the resolution tier did not record one" }
// "tier-2 in a comment is not scanned"
`
	if got := tierLiteralsIn(t, "planted.go", planted); len(got) != 3 {
		t.Fatalf("the scan must report the three planted literals and not the comment; got %q", got)
	}

	var files []string
	for _, dir := range []string{".", filepath.Join("..", "..", "internal", "pullops")} {
		matches, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(matches) == 0 {
			t.Fatalf("no sources under %s (err %v)", dir, err)
		}
		for _, m := range matches {
			if !strings.HasSuffix(m, "_test.go") {
				files = append(files, m)
			}
		}
	}
	for _, f := range files {
		for _, text := range tierLiteralsIn(t, f, nil) {
			t.Errorf("%s carries numbered-tier wording in a string literal: %q", f, text)
		}
	}
}
