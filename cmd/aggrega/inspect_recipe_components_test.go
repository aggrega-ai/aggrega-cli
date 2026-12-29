// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const inspectRecipeWithComponents = `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: acme/suite-chart
  version: 1.0.0
spec:
  implements: acme/suite
  capability: helm
  components:
    worker:
      selector: app=worker
      uses: [api, database]
    api:
      selector: 'app={{ index .values "part" }}'
    sandbox:
      selector: app=sandbox
      uses: [api]
      when: "{{ .values.sandbox }}"
  source: oci://charts.example.com/suite:1.0.0
  valuesMapping: |
    a: b
`

const inspectRecipeComponentsBlock = `Components:
  worker
    selector: "app=worker"
    uses: api, database
  api
    selector: "app={{ index .values \"part\" }}"
  sandbox
    selector: "app=sandbox"
    uses: api
    when: "{{ .values.sandbox }}"
`

// TestInspectRecipeShowsItsComponents requires the components a Recipe names to
// be listed in the order it declares them, each with the keys it authors, whether
// the Recipe is given as a file or named from the catalog, and requires no such
// section where a Recipe names none.
func TestInspectRecipeShowsItsComponents(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	catalogDir := filepath.Join(root, "catalog")
	path := filepath.Join(catalogDir, "recipe", "helm", "suite-chart", "1.0.0", "recipe.yaml")
	writeFixture(t, path, inspectRecipeWithComponents)
	writeFixture(t, filepath.Join(catalogDir, "component", "acme", "suite", "1.0.0", "component.yaml"), inspectExportedComponent)
	for name, subject := range map[string]string{"by file": path, "by name": "acme/suite-chart:1.0.0"} {
		t.Run(name, func(t *testing.T) {
			if out := inspectText(t, root, subject, []string{catalogDir}); !strings.Contains(out, inspectRecipeComponentsBlock) {
				t.Errorf("output lacks\n%s\ngot\n%s", inspectRecipeComponentsBlock, out)
			}
		})
	}

	t.Run("none declared", func(t *testing.T) {
		before, _, _ := strings.Cut(inspectRecipeWithComponents, "  components:\n")
		_, after, _ := strings.Cut(inspectRecipeWithComponents, "  source:")
		none := filepath.Join(root, "none.yaml")
		writeFixture(t, none, before+"  source:"+after)
		if out := inspectText(t, root, none, nil); strings.Contains(out, "Components:") {
			t.Errorf("a Recipe naming no components shows the section:\n%s", out)
		}
	})
}
