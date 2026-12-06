// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end proof that a fault in a Recipe several components bind is reported
// once. Every row compiles a real workspace through the build entry point, writes
// one faulty workload import in a Recipe, and reads the refusal the way a surface
// reads it: one diagnostic per finding, each matched by its condition's identity
// and positioned by the file and authoring key it carries.

package pipeline_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// onceEntities are the catalog entities the rows place, added beside the committed
// connection-attachment catalog: two component types, a Recipe for each whose
// workload imports an entry the library does not declare, and that library.
var onceEntities = map[string]string{
	"components/once-app.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: once/app
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "server"
spec:
  schema:
    provides:
      host: { type: string, required: true }
`,
	"components/once-tool.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: once/tool
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "server"
spec:
  schema:
    provides:
      host: { type: string, required: true }
`,
	"recipes/once-app-recipe.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: once-app-recipe
  version: "1.0.0"
spec:
  capability: compose
  implements: once/app
  provides:
    host: "{{ .context.instance_id }}"
  workload:
    $import: "OnceWorkloads#/workloads/Missing"
`,
	"recipes/once-tool-recipe.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: once-tool-recipe
  version: "1.0.0"
spec:
  capability: compose
  implements: once/tool
  provides:
    host: "{{ .context.instance_id }}"
  workload:
    $import: "OnceWorkloads#/workloads/Missing"
`,
	"libraries/once-workloads.yaml": `apiVersion: aggrega.ai/v1beta1
kind: WorkloadLibrary
metadata:
  name: OnceWorkloads
  version: "1.0.0"
spec:
  workloads:
    Stateless: |
      apiVersion: aggrega.ai/v1beta1
      kind: Workload
      containers:
        main:
          image: once:1.0
`,
}

// onceManifest maps each component type to its own Recipe.
const onceManifest = `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: once-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        once/app: once-app-recipe:1.0.0
        once/tool: once-tool-recipe:1.0.0
`

// onceWorkspace writes one row's workspace: the committed catalog with the
// entities above beside it, the Manifest above, and an Aggregate declaring the
// two components "first" and "second" of the given types, both placed in the
// Release's boundary "cluster".
func onceWorkspace(t *testing.T, firstType, secondType string) pipelinetest.Input {
	t.Helper()
	dir := t.TempDir()
	catalog := filepath.Join(dir, "catalog")
	if err := os.CopyFS(catalog, os.DirFS(connectionAttachmentDir+"catalog/base")); err != nil {
		t.Fatalf("copy the catalog: %v", err)
	}
	for name, body := range onceEntities {
		path := filepath.Join(catalog, name)
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("the committed catalog already holds %s; this row would overwrite an entity other proofs read", name)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create the directory of %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	documents := map[string]string{
		filepath.Join(dir, "manifest.yaml"): onceManifest,
		filepath.Join(dir, "aggregate.yaml"): "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\n" +
			"metadata:\n  name: once\n  version: \"1.0.0\"\nspec:\n  components:\n" +
			"    first:\n      type: " + firstType + "\n" +
			"    second:\n      type: " + secondType + "\n",
		filepath.Join(dir, "release.yaml"): "apiVersion: aggrega.ai/v1beta1\nkind: Release\n" +
			"metadata:\n  name: once-release\n  environment: local\n  version: \"1.0.0\"\n" +
			"spec:\n  aggregate: ./aggregate.yaml\n  manifest: ./manifest.yaml\n  boundaries:\n" +
			"    cluster:\n      directory: ./dist/cluster\n      components:\n" +
			"        first: {}\n        second: {}\n",
	}
	for path, body := range documents {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return pipelinetest.Input{
		ReleasePath:  filepath.Join(dir, "release.yaml"),
		CatalogPaths: []string{catalog},
	}
}

// innermostFindings is every diagnostic a refusal carries for condition, in the
// order the build joined them.
//
// A refusal reporting several findings joins one diagnostic per finding under an
// envelope that matches the condition through its chain, so the tree is walked to
// its innermost diagnostics: a diagnostic counts only where nothing beneath it is
// itself a matching diagnostic, so the envelope is not counted as a finding and a
// refusal carrying two is not read as one.
func innermostFindings(err, condition error) []*cerrors.CompilerError {
	var out []*cerrors.CompilerError
	var walk func(error) bool
	walk = func(e error) bool {
		if e == nil {
			return false
		}
		if joined, ok := e.(interface{ Unwrap() []error }); ok {
			found := false
			for _, member := range joined.Unwrap() {
				if walk(member) {
					found = true
				}
			}
			return found
		}
		if walk(errors.Unwrap(e)) {
			return true
		}
		if finding, ok := e.(*cerrors.CompilerError); ok && errors.Is(finding, condition) {
			out = append(out, finding)
			return true
		}
		return false
	}
	walk(err)
	return out
}

// TestRecipeRootedFaultBoundToTwoNodesIsReportedOnce proves one fault in a Recipe
// two components bind is one finding, positioned in that Recipe, and that a fault
// written in each component's own Recipe is still one finding per Recipe. The two
// rows differ in one variable: whether the two components share a type, and with
// it a Recipe.
func TestRecipeRootedFaultBoundToTwoNodesIsReportedOnce(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name       string
		secondType string
		wantFiles  []string
	}{
		{
			name:       "both components bind the faulty Recipe",
			secondType: "once/app",
			wantFiles:  []string{"once-app-recipe"},
		},
		{
			name:       "each component binds a faulty Recipe of its own",
			secondType: "once/tool",
			wantFiles:  []string{"once-app-recipe", "once-tool-recipe"},
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			var err error
			func() {
				defer func() {
					if recovered := recover(); recovered != nil {
						t.Fatalf("the build panicked instead of returning: %v", recovered)
					}
				}()
				_, err = pipelinetest.BuildE(t, onceWorkspace(t, "once/app", row.secondType))
			}()
			if !errors.Is(err, renderer.ErrWorkloadEntryNotFound()) {
				t.Fatalf("the build must refuse the workload import naming an entry the library does not "+
					"declare; got %s", cerrors.CauseChain(err))
			}
			got := innermostFindings(err, renderer.ErrWorkloadEntryNotFound())
			files := make([]string, 0, len(got))
			for i, finding := range got {
				t.Logf("finding %d: %s %s: %s", i+1, finding.Source().File, finding.Source().Locator, finding.Message())
				files = append(files, finding.Source().File)
				if finding.Source().Locator != ".spec.workload" {
					t.Errorf("finding %d is positioned at %q; want the import's own key .spec.workload",
						i+1, finding.Source().Locator)
				}
			}
			if strings.Join(files, ",") != strings.Join(row.wantFiles, ",") {
				t.Errorf("the refusal carries %d finding(s) in %v; want one per faulty Recipe, in %v",
					len(got), files, row.wantFiles)
			}
		})
	}
}
