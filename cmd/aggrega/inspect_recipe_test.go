// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestInspectShowsTheAuthoredImportPath loads a catalog whose Recipe and
// FeatureRecipe import files by a relative path, renders each entity as the
// bare-identifier branch does, and requires the printed lines to carry the path
// as written. A catalog load resolves the path to an absolute one on this
// machine; the reader is shown what the author wrote.
func TestInspectShowsTheAuthoredImportPath(t *testing.T) {
	// Not parallel: the withdrawal lookup is a package variable.
	saved := lookupEntityDeprecation
	lookupEntityDeprecation = func(*workspaceconfig.ResolvedWorkspace, string, string, string) (deprecationView, bool) {
		return deprecationView{}, false
	}
	t.Cleanup(func() { lookupEntityDeprecation = saved })

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"files/workload.yaml": "body\n",
		"files/x.yaml":        "body\n",
		"recipe.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: shows-import
  version: "1.0.0"
spec:
  capability: helm
  implements: "core/compute/api-server"
  workload:
    $import: files/workload.yaml
  artifacts:
    x.yaml:
      $import: files/x.yaml
`,
		"featurerecipe.yaml": `apiVersion: aggrega.ai/v1beta1
kind: FeatureRecipe
metadata:
  name: shows-import-fr
  version: "1.0.0"
spec:
  capability: helm
  implements: "core/monitoring"
  workload:
    $import: files/workload.yaml
  artifacts:
    x.yaml:
      $import: files/x.yaml
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := catalog.LoadAll("", dir)
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}

	render := func(kind string, entity any) string {
		var buf bytes.Buffer
		opts := testInspectOptions(&buf)
		opts.level = levelDetail
		if err := renderCatalogMatch(context.Background(), nil, entityIdentity{kind: kind}, "x", entity, nil, opts); err != nil {
			t.Fatalf("rendering the %s: %v", kind, err)
		}
		return buf.String()
	}
	var outputs = map[string]string{}
	for _, r := range c.Recipes {
		outputs["Recipe"] = render("Recipe", r)
	}
	for _, fr := range c.FeatureRecipes {
		outputs["FeatureRecipe"] = render("FeatureRecipe", fr)
	}
	if len(outputs) != 2 {
		t.Fatalf("expected one Recipe and one FeatureRecipe; got %d outputs", len(outputs))
	}
	for kind, out := range outputs {
		if strings.Contains(out, dir) {
			t.Errorf("%s: the output names this machine's path %q:\n%s", kind, dir, out)
		}
		if want := "$import files/workload.yaml"; !strings.Contains(out, want) {
			t.Errorf("%s: the output lacks %q:\n%s", kind, want, out)
		}
	}
	// A ValuesMapping is read from a document that also declares a source, which
	// a catalog fixture would have to supply; the summary is asked directly of
	// one a catalog load has rewritten.
	var vm types.ValuesMapping
	if err := yaml.Unmarshal([]byte("$import: files/mapping.yaml\n"), &vm); err != nil {
		t.Fatal(err)
	}
	vm.Import = filepath.Join(dir, "files", "mapping.yaml")
	if got, want := valuesMappingSummary(vm), "$import files/mapping.yaml"; got != want {
		t.Errorf("valuesMappingSummary = %q, want %q", got, want)
	}
	if want := "x.yaml: $import files/x.yaml"; !strings.Contains(outputs["FeatureRecipe"], want) {
		t.Errorf("FeatureRecipe: the output lacks %q:\n%s", want, outputs["FeatureRecipe"])
	}
}
