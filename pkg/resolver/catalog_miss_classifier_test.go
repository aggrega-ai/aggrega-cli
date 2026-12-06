// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// declaredCheck is one check declaration read from source: the check literal's
// sentinel accessor, and whether its body reads the catalog-presence fact.
type declaredCheck struct {
	sentinel         string
	readsCatalogFact bool
	declaredInFileAt string
}

// checkLiteralsIn returns every `constraint.Check[...]{...}` composite literal
// declared in the files, with the sentinel accessor it names and whether its
// body reads CatalogComponentPresent.
func checkLiteralsIn(files map[string]*ast.File, fset *token.FileSet) []declaredCheck {
	var out []declaredCheck
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok || !isConstraintCheckType(lit.Type) {
				return true
			}
			check := declaredCheck{declaredInFileAt: fset.Position(lit.Pos()).String()}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if ok && key.Name == "Sentinel" {
					if call, ok := kv.Value.(*ast.CallExpr); ok {
						if id, ok := call.Fun.(*ast.Ident); ok {
							check.sentinel = id.Name
						}
					}
				}
			}
			ast.Inspect(lit, func(inner ast.Node) bool {
				if sel, ok := inner.(*ast.SelectorExpr); ok && sel.Sel.Name == "CatalogComponentPresent" {
					check.readsCatalogFact = true
				}
				return true
			})
			out = append(out, check)
			return false
		})
	}
	return out
}

func isConstraintCheckType(expr ast.Expr) bool {
	var base ast.Expr
	switch t := expr.(type) {
	case *ast.IndexListExpr:
		base = t.X
	case *ast.IndexExpr:
		base = t.X
	default:
		return false
	}
	sel, ok := base.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "constraint" && sel.Sel.Name == "Check"
}

// classifiersAndReaders counts the checks declaring the catalog-miss sentinel
// and the other checks that read the catalog-presence fact. The census covers
// the resolver package's own source only: a check declared in another package
// that raises the same sentinel through the shared halt is not counted here,
// and the run-time test below is what holds the classifier reached.
func classifiersAndReaders(checks []declaredCheck) (classifiers, readers int) {
	for _, c := range checks {
		if c.sentinel == "ErrGuardEntityViewInconsistency" {
			classifiers++
			continue
		}
		if c.readsCatalogFact {
			readers++
		}
	}
	return classifiers, readers
}

// assertCatalogMissClassifiedOnce is the assertion the census test makes, kept
// apart so a planted population can prove it fails in both directions.
func assertCatalogMissClassifiedOnce(checks []declaredCheck) (classifiers int, problem string) {
	classifiers, readers := classifiersAndReaders(checks)
	switch {
	case classifiers != 1:
		return classifiers, "the checks declaring the catalog-miss sentinel must be exactly one"
	case readers < 1:
		return classifiers, "no other check reads the catalog-presence fact, so the census read nothing it is meant to guard"
	}
	return classifiers, ""
}

func parseSource(t *testing.T, name, src string) (map[string]*ast.File, *token.FileSet) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatalf("parse planted source: %v", err)
	}
	return map[string]*ast.File{name: file}, fset
}

// TestCatalogMissReachesTheClassifierWhenTheRulesRun drives the declared rules
// over a view whose component type no catalog entry answers, and asserts the
// classifier raised exactly one finding. The census above counts declarations;
// only a run proves the classifier is still invoked, so a rule suite that
// stopped asking it would leave a missing entry unreported.
func TestCatalogMissReachesTheClassifierWhenTheRulesRun(t *testing.T) {
	t.Parallel()

	view := newNormalizedView(normalized(t, oneBareComponent("core/absent:1.0.0", nil)), nil, notFoundCatalog(), nil)
	errs, err := runDeclaredRules(nil, view, "", "Aggregate demo", "")
	if err != nil {
		t.Fatalf("running the declared rules returned an error: %v", err)
	}
	classified := 0
	for _, e := range errs {
		if errors.Is(e, ErrGuardEntityViewInconsistency()) {
			classified++
		}
	}
	if classified != 1 {
		t.Fatalf("the declared rules raised %d findings of the catalog-miss sentinel over one missing entry; want exactly 1 (all findings: %v)",
			classified, errs)
	}
}

func TestCatalogMissIsClassifiedByExactlyOneCheck(t *testing.T) {
	t.Parallel()

	const reader = `
var reads = constraint.Check[constraint.NormalizedView, constraint.NodeSubject]{
	Sentinel: ErrSchemaConformance(),
	Run: func(v constraint.NormalizedView, s constraint.NodeSubject) []constraint.Objection {
		_ = v.CatalogComponentPresent("x")
		return nil
	},
}
`
	const classifier = `
var classifies = constraint.Check[constraint.NormalizedView, constraint.NodeSubject]{
	Sentinel: ErrGuardEntityViewInconsistency(),
	Run: func(v constraint.NormalizedView, s constraint.NodeSubject) []constraint.Objection {
		_ = v.CatalogComponentPresent("x")
		return nil
	},
}
`
	census := func(t *testing.T, body string) []declaredCheck {
		files, fset := parseSource(t, "planted.go", "package p\n"+body)
		return checkLiteralsIn(files, fset)
	}

	t.Run("the assertion fails on a population with no classifier", func(t *testing.T) {
		if _, problem := assertCatalogMissClassifiedOnce(census(t, reader)); problem == "" {
			t.Fatal("a population with zero classifying checks passed the assertion")
		}
	})
	t.Run("the assertion fails on a population with two classifiers", func(t *testing.T) {
		second := strings.Replace(classifier, "classifies", "classifiesAgain", 1)
		if _, problem := assertCatalogMissClassifiedOnce(census(t, reader+classifier+second)); problem == "" {
			t.Fatal("a population with two classifying checks passed the assertion")
		}
	})
	t.Run("the assertion passes on one classifier beside a reader", func(t *testing.T) {
		if _, problem := assertCatalogMissClassifiedOnce(census(t, reader+classifier)); problem != "" {
			t.Fatalf("one classifier beside a reader failed the assertion: %s", problem)
		}
	})

	t.Run("the resolver's own declared checks", func(t *testing.T) {
		fset := token.NewFileSet()
		matches, err := filepath.Glob("*.go")
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]*ast.File{}
		for _, path := range matches {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			file, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				t.Fatalf("parse %s: %v", path, perr)
			}
			files[path] = file
		}
		classifiers, problem := assertCatalogMissClassifiedOnce(checkLiteralsIn(files, fset))
		if problem != "" {
			t.Fatalf("%s; found %d", problem, classifiers)
		}
	})
}
