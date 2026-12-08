// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package errors

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// labelSentenceSites names the places that write "<Kind> " followed by more
// text as part of a sentence or a caption rather than as the label of a
// finding's entity. Each is keyed by file (slash-separated, relative to the
// module root) and enclosing function, never by line, so an edit elsewhere in
// the file cannot break the scan.
var labelSentenceSites = map[string]string{
	"pkg/workspaceconfig/catalog_passes.go#CatalogPassHeading": "the subject of a sentence that names several Releases, not an entity label",
	"pkg/catalog/instance_versions.go#mappingConstraintNotes":  "a caption on a held-back note, not an entity label",
}

// labelSites returns every place under the module's pkg/ and internal/ trees
// (non-test Go) that spells an entity label by hand: a string literal that is
// exactly "<Kind> %s", or a concatenation that opens with "<Kind> ". Each is
// reported as "file#function". The root is the module root the scan reads.
func labelSites(t *testing.T, root string) []string {
	t.Helper()
	var found []string
	for _, top := range []string{"pkg", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
			if err != nil {
				return err
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				if rel == "pkg/errors/classify.go" && fn.Name.Name == "EntityLabel" {
					continue
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.BinaryExpr:
						if x.Op == token.ADD && leadingKindLiteral(x, false) {
							found = append(found, rel+"#"+fn.Name.Name)
						}
						return false
					case *ast.BasicLit:
						if leadingKindLiteral(x, true) {
							found = append(found, rel+"#"+fn.Name.Name)
						}
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scanning %s: %v", top, err)
		}
	}
	sort.Strings(found)
	return found
}

// leadingKindLiteral reports whether the expression is a string literal
// "<Kind> %s" (exact, when format is true) or a concatenation whose leftmost
// operand is the literal "<Kind> ".
func leadingKindLiteral(e ast.Expr, format bool) bool {
	for {
		b, ok := e.(*ast.BinaryExpr)
		if !ok || b.Op != token.ADD {
			break
		}
		e = b.X
		format = false
	}
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return false
	}
	for _, kind := range entityLabelKinds {
		if format && s == kind+" %s" {
			return true
		}
		if !format && s == kind+" " {
			return true
		}
	}
	return false
}

// entityLabelKinds are the kinds ClassifyEntityKind maps; a hand-spelled label
// for any of them is the defect the scan looks for.
var entityLabelKinds = []string{"Aggregate", "Release", "Manifest", "Recipe", "Component", "Feature", "FeatureRecipe"}

// TestEntityLabelsAreBuiltByOneConstructor holds every finding's entity label
// to EntityLabel: no non-test Go under pkg/ or internal/ spells "<Kind> %s" or
// "<Kind> " + name by hand, except the sentence sites named above.
func TestEntityLabelsAreBuiltByOneConstructor(t *testing.T) {
	var offenders []string
	for _, site := range labelSites(t, "../..") {
		if _, ok := labelSentenceSites[site]; ok {
			continue
		}
		offenders = append(offenders, site)
	}
	if len(offenders) > 0 {
		t.Errorf("entity labels spelled by hand (build them with EntityLabel):\n  %s", strings.Join(offenders, "\n  "))
	}
}

// TestEntityLabelScanFindsAPlantedLabel proves the scan sees a hand-spelled
// label and a concatenated one, so a zero from it means something.
func TestEntityLabelScanFindsAPlantedLabel(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "pkg", "planted")
	for _, d := range []string{dir, filepath.Join(root, "internal")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src := "package planted\n\nimport \"fmt\"\n\nfunc A(n string) string { return fmt.Sprintf(\"Release %s\", n) }\n\nfunc B(n string) string { return \"Component \" + n }\n\nfunc C(n string) string { return \"Release \" + n + \" is fine\" }\n\nfunc D(n string) string { return fmt.Sprintf(\"Release %s has a problem\", n) }\n"
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(labelSites(t, root), ",")
	want := "pkg/planted/p.go#A,pkg/planted/p.go#B,pkg/planted/p.go#C"
	if got != want {
		t.Errorf("sites = %q, want %q", got, want)
	}
}
