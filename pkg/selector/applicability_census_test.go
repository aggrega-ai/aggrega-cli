// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package selector

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// selectorImportPath is the import path of this package. A file outside the
// package reaches MatchAnyOf only through an import of it.
const selectorImportPath = "github.com/aggrega-ai/aggrega-cli/pkg/selector"

// applicabilityHome is the one file that composes the list form of a
// Feature's applicability with the string form. Every composition of the two
// surfaces belongs there, behind MatchApplicability.
const applicabilityHome = "pkg/selector/applicability.go"

// applicabilityCompositionAllowlist names each non-test file, other than the
// home, that may reference MatchAnyOf directly, with the reason it may. It is
// empty: no caller outside the home composes the surfaces today. MatchString
// is the primitive callers use alone for the string form, and is deliberately
// not counted here. A new entry must state why the composition cannot route
// through MatchApplicability.
var applicabilityCompositionAllowlist = map[string]string{}

// censusSite is one reference to MatchAnyOf: the file it sits in, relative to
// the module root in slash form, and its line.
type censusSite struct {
	rel  string
	line int
}

// censusSites returns every reference to MatchAnyOf in one parsed file. A
// reference is a qualified selector through an import of this package, or,
// inside this package, a bare identifier. The declaration of MatchAnyOf is
// not a reference, and neither is the name of a selector's field, so a
// method that happens to share the name is not counted.
//
// A dot import of this package makes every bare MatchAnyOf in the file a
// reference, so it is counted the same way as the same-package form.
func censusSites(fset *token.FileSet, rel string, file *ast.File) []censusSite {
	inPackage := filepath.ToSlash(filepath.Dir(rel)) == "pkg/selector" && file.Name.Name == "selector"
	dotImport := false
	qualifiers := map[string]bool{}
	for _, spec := range file.Imports {
		if strings.Trim(spec.Path.Value, `"`) != selectorImportPath {
			continue
		}
		name := "selector"
		if spec.Name != nil {
			name = spec.Name.Name
		}
		switch name {
		case "_":
		case ".":
			dotImport = true
		default:
			qualifiers[name] = true
		}
	}

	var sites []censusSite
	skip := map[*ast.Ident]bool{}
	record := func(id *ast.Ident) {
		sites = append(sites, censusSite{rel: rel, line: fset.Position(id.Pos()).Line})
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Recv == nil && x.Name != nil {
				skip[x.Name] = true
			}
		case *ast.SelectorExpr:
			skip[x.Sel] = true
			if id, ok := x.X.(*ast.Ident); ok && qualifiers[id.Name] && x.Sel.Name == "MatchAnyOf" {
				record(x.Sel)
			}
		case *ast.Ident:
			if skip[x] || x.Name != "MatchAnyOf" {
				return true
			}
			if inPackage || dotImport {
				record(x)
			}
		}
		return true
	})
	return sites
}

// censusFindings returns one message per reference that falls outside the
// home and outside the allowlist, and one per allowlisted file that no longer
// references MatchAnyOf, since a stale entry would hide a later bypass. The
// message names the file and line and the two ways to resolve it.
func censusFindings(sites []censusSite, allowed map[string]string) []string {
	var findings []string
	referenced := map[string]bool{}
	for _, s := range sites {
		referenced[s.rel] = true
		if s.rel == applicabilityHome {
			continue
		}
		if _, ok := allowed[s.rel]; ok {
			continue
		}
		findings = append(findings, fmt.Sprintf(
			"%s:%d calls selector.MatchAnyOf outside the applicability home %s. Route the check through "+
				"selector.MatchApplicability, or add %s to applicabilityCompositionAllowlist in "+
				"applicability_census_test.go with the reason it cannot.",
			s.rel, s.line, applicabilityHome, s.rel))
	}
	for file := range allowed {
		if !referenced[file] {
			findings = append(findings, fmt.Sprintf(
				"%s is in applicabilityCompositionAllowlist but no longer references MatchAnyOf; remove the entry.",
				file))
		}
	}
	return findings
}

// TestApplicabilityIsComposedOnlyInItsHome walks every non-test Go file of the
// module and fails when MatchAnyOf is referenced outside the applicability
// home and the allowlist. It also fails when the home itself is not seen
// referencing MatchAnyOf, so a walk that silently reads nothing cannot pass.
func TestApplicabilityIsComposedOnlyInItsHome(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	var sites []censusSite
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "testdata", "node_modules":
				if path != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		files++
		sites = append(sites, censusSites(fset, filepath.ToSlash(rel), file)...)
		return nil
	})
	if err != nil {
		t.Fatalf("walk module source: %v", err)
	}
	if files < 100 {
		t.Fatalf("walked %d non-test Go files; the module source moved, so this guard would see nothing", files)
	}
	homeSeen := false
	for _, s := range sites {
		if s.rel == applicabilityHome {
			homeSeen = true
		}
	}
	if !homeSeen {
		t.Fatalf("%s no longer references MatchAnyOf; the census has lost its home, so it cannot tell a bypass from the home",
			applicabilityHome)
	}
	for _, finding := range censusFindings(sites, applicabilityCompositionAllowlist) {
		t.Error(finding)
	}
}

// TestApplicabilityCensusNamesAPlantedCall plants a direct composition of
// MatchAnyOf in a file of another package and asserts the census names that
// file and line, through the same parse and findings the real walk uses.
func TestApplicabilityCensusNamesAPlantedCall(t *testing.T) {
	const src = `package planted

import "github.com/aggrega-ai/aggrega-cli/pkg/selector"

var composed = selector.MatchAnyOf
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "internal/planted/planted.go", src, 0)
	if err != nil {
		t.Fatalf("parse planted source: %v", err)
	}
	findings := censusFindings(censusSites(fset, "internal/planted/planted.go", file), applicabilityCompositionAllowlist)
	if len(findings) != 1 {
		t.Fatalf("planted call produced %d findings, want 1: %v", len(findings), findings)
	}
	if !strings.HasPrefix(findings[0], "internal/planted/planted.go:5 ") {
		t.Fatalf("finding does not name the planted file and line: %s", findings[0])
	}
}

// TestApplicabilityCensusAllowsTheHomeAndTheMatchStringPrimitive confirms the
// two references the guard must not count: the home's own composition, and a
// direct use of MatchString, which callers legitimately make alone.
func TestApplicabilityCensusAllowsTheHomeAndTheMatchStringPrimitive(t *testing.T) {
	const src = `package selector

func direct(labels int) {
	_, _ = MatchString("", labels)
	_, _ = MatchAnyOf(nil, labels)
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, applicabilityHome, src, 0)
	if err != nil {
		t.Fatalf("parse source: %v", err)
	}
	sites := censusSites(fset, applicabilityHome, file)
	if len(sites) != 1 {
		t.Fatalf("home produced %d sites, want 1 (the MatchAnyOf call only)", len(sites))
	}
	if findings := censusFindings(sites, applicabilityCompositionAllowlist); len(findings) != 0 {
		t.Fatalf("the home must produce no findings, got %v", findings)
	}
}
