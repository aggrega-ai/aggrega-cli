// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package gotmpl

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// wantOrderSentence is the sentence a refused ordering reference states about
// how a locals block resolves.
const wantOrderSentence = "entries resolve in author order and an entry reads only a sibling defined above it"

// filesWithStringLiteral returns the non-test Go files under roots whose string
// literals contain needle, in walk order.
func filesWithStringLiteral(t *testing.T, needle string, roots ...string) []string {
	t.Helper()
	var found []string
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if perr != nil {
				t.Fatalf("parse %s: %v", path, perr)
			}
			hit := false
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if s, uerr := strconv.Unquote(lit.Value); uerr == nil && strings.Contains(s, needle) {
					hit = true
				}
				return !hit
			})
			if hit {
				found = append(found, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	return found
}

// TestLocalsReferenceFaultSentenceIsComposedInOnePlace holds the sentence a locals
// ordering fault states to one file, so the render's hand path and source
// resolution cannot come to say different things about one mistake.
func TestLocalsReferenceFaultSentenceIsComposedInOnePlace(t *testing.T) {
	got := filesWithStringLiteral(t, wantOrderSentence, "..", filepath.Join("..", "..", "pkg"))
	if len(got) != 1 || filepath.Base(got[0]) != "localsfault.go" || filepath.Base(filepath.Dir(got[0])) != "gotmpl" {
		t.Fatalf("the ordering sentence must appear in internal/gotmpl/localsfault.go alone; found in %v", got)
	}
}

// TestLocalsSentenceCensusSeesAPlantedCopy shows the census above can fail: a
// copy of the sentence in an unrelated file is counted.
func TestLocalsSentenceCensusSeesAPlantedCopy(t *testing.T) {
	dir := t.TempDir()
	src := "package planted\n\nvar s = \"" + wantOrderSentence + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, "planted.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := filesWithStringLiteral(t, wantOrderSentence, dir); len(got) != 1 {
		t.Fatalf("the census missed a planted copy; found %v", got)
	}
}
