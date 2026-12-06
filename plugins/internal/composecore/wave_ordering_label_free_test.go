// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package composecore

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
)

// TestWaveOrderingNeedsNoProvenanceLabel assembles two contributors of different
// waves whose services carry no aggrega.ai/* label and proves the later wave
// still waits on the earlier one. Ordering reads the wave the render payload
// carries; a label-driven read would find nothing here and emit no depends_on.
func TestWaveOrderingNeedsNoProvenanceLabel(t *testing.T) {
	t.Parallel()
	fragment := func(node string) renderer.EmittedFile {
		return renderer.EmittedFile{
			Name:         node + ".compose-fragment.yaml",
			Origin:       renderer.EmitOriginArtifactsInline,
			Body:         []byte("services:\n  " + node + ":\n    image: app:1.0\n"),
			Intermediate: true,
		}
	}
	files, _, err := AssembleBoundaryCore(
		map[string][]renderer.EmittedFile{
			"early": {fragment("early")},
			"late":  {fragment("late")},
		},
		map[string]map[string]string{"early": {}, "late": {}},
		map[string]int{"early": 0, "late": 1},
		nil, "default", 2,
	)
	if err != nil {
		t.Fatalf("AssembleBoundaryCore: %v", err)
	}
	body := string(files[AssembledOutputFile])
	if strings.Contains(body, "aggrega.ai/") {
		t.Fatalf("the fixture must carry no provenance label; assembled file:\n%s", body)
	}
	late := serviceBlock(t, body, "late")
	if !strings.Contains(late, "depends_on:") || !strings.Contains(late, "early:") {
		t.Errorf("service late does not wait on early without a provenance label:\n%s", body)
	}
	if strings.Contains(serviceBlock(t, body, "early"), "depends_on:") {
		t.Errorf("service early, the first wave, waits on something:\n%s", body)
	}
}

// waveLabelReads returns one finding per way the function named fn in src reads
// the sync-wave label: a string literal naming the label key, or a selector
// reaching a service's Labels.
func waveLabelReads(t *testing.T, filename, src, fn string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filename, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", filename, err)
	}
	var found []string
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Name.Name != fn || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if x.Kind == token.STRING && strings.Contains(x.Value, "sync-wave") {
					found = append(found, "string literal "+x.Value)
				}
			case *ast.SelectorExpr:
				if x.Sel.Name == "Labels" {
					found = append(found, "selector .Labels")
				}
			}
			return true
		})
	}
	return found
}

// TestWaveOrderingNeverDecodesTheLabel holds applyWaveOrdering to the typed
// wave it is handed: its body names neither the sync-wave label key nor a
// service's Labels. The detector is proven first on source that does both.
func TestWaveOrderingNeverDecodesTheLabel(t *testing.T) {
	t.Parallel()

	planted := `package p
func applyWaveOrdering(merged *ComposeFile) {
	for _, svc := range merged.Services {
		_ = svc.Labels["aggrega.ai/sync-wave"]
	}
}`
	if got := waveLabelReads(t, "planted.go", planted, "applyWaveOrdering"); len(got) != 2 {
		t.Fatalf("the detector found %v in planted source; want a literal and a selector", got)
	}

	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), "func applyWaveOrdering(") {
			continue
		}
		seen = true
		if got := waveLabelReads(t, path, string(src), "applyWaveOrdering"); len(got) != 0 {
			t.Errorf("%s: applyWaveOrdering reads the sync-wave label: %v", path, got)
		}
	}
	if !seen {
		t.Fatal("applyWaveOrdering was not found in any non-test source file")
	}
}
