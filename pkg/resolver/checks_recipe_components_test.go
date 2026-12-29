// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver_test

import (
	"errors"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

const componentsContract = `
metadata: {name: Product, version: 1.0.0}
spec:
  schema:
    provides:
      host: {type: string}
      port: {type: integer}
  usesSchema:
    backend: {type: Database}
  exportedComponents:
    api:
      provides: [host, port]
`

const componentsRecipe = `
metadata: {name: product-chart, version: 1.0.0}
spec:
  implements: Product
  components:
    api: {selector: "component=api", uses: [backend, worker]}
    worker: {selector: "component=worker"}
`

func decodeContract[T any](t *testing.T, doc string) T {
	t.Helper()
	var out T
	if err := yaml.Unmarshal([]byte(doc), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

// edit replaces one passage of a fixture, failing where it is not there to
// replace, so a fixture cannot silently carry no fault.
func edit(t *testing.T, doc, old, replacement string) string {
	t.Helper()
	if !strings.Contains(doc, old) {
		t.Fatalf("fixture does not hold %q", old)
	}
	return strings.Replace(doc, old, replacement, 1)
}

func TestRecipeComponentsMatchTheirComponent(t *testing.T) {
	cases := []struct {
		name        string
		component   func(t *testing.T) string
		recipe      func(t *testing.T) string
		onComponent bool
		at          string
		detail      []string
	}{
		{name: "matching"},
		{
			name: "a use listed twice",
			recipe: func(t *testing.T) string {
				return edit(t, componentsRecipe, "[backend, worker]", "[backend, worker, backend]")
			},
		},
		{
			name: "no components",
			recipe: func(t *testing.T) string {
				head, _, _ := strings.Cut(componentsRecipe, "  components:")
				return head
			},
		},
		{
			name: "exported component left out",
			recipe: func(t *testing.T) string {
				return edit(t, componentsRecipe, `    api: {selector: "component=api", uses: [backend, worker]}`,
					`    web: {selector: "component=api", uses: [backend, worker]}`)
			},
			at:     ".spec.components",
			detail: []string{`"api"`, "product-chart"},
		},
		{
			name:   "use naming neither",
			recipe: func(t *testing.T) string { return edit(t, componentsRecipe, "worker]", "cache]") },
			at:     ".spec.components.api.uses",
			detail: []string{`"cache"`, "backend", "worker"},
		},
		{
			name:   "use naming itself",
			recipe: func(t *testing.T) string { return edit(t, componentsRecipe, "worker]", "api]") },
			at:     ".spec.components.api.uses",
			detail: []string{`"api"`, "backend", "worker"},
		},
		{
			name: "name that is both",
			recipe: func(t *testing.T) string {
				return edit(t, componentsRecipe, `    worker: {selector: "component=worker"}`,
					`    worker: {selector: "component=worker"}
    backend: {selector: "component=db"}`)
			},
			at:     ".spec.components.api.uses",
			detail: []string{`"backend"`, "both"},
		},
		{
			name:   "socket no component uses",
			recipe: func(t *testing.T) string { return edit(t, componentsRecipe, "[backend, worker]", "[worker]") },
			at:     ".spec.components",
			detail: []string{`"backend"`},
		},
		{
			name: "exported provides key not declared",
			component: func(t *testing.T) string {
				return edit(t, componentsContract, "[host, port]", "[host, url]")
			},
			onComponent: true,
			at:          ".spec.exportedComponents.api.provides",
			detail:      []string{`"url"`, "host", "port", "Product"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			componentDoc, recipeDoc := componentsContract, componentsRecipe
			if tc.component != nil {
				componentDoc = tc.component(t)
			}
			if tc.recipe != nil {
				recipeDoc = tc.recipe(t)
			}
			component := decodeContract[types.Component](t, componentDoc)
			recipe := decodeContract[types.Recipe](t, recipeDoc)

			onComponent := resolver.ExportedComponentsRefusals([]types.Component{component},
				resolver.CatalogLookup{}, func(types.Component) string { return "component.yaml" })
			onRecipe := resolver.RecipeComponentsRefusals("recipe.yaml", &recipe, component, nil)
			got, other := onRecipe, onComponent
			if tc.onComponent {
				got, other = onComponent, onRecipe
			}
			if len(other) != 0 {
				t.Fatalf("raised on the other document: %v", other)
			}
			if tc.detail == nil {
				if len(got) != 0 {
					t.Fatalf("want no refusal, got %v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("want one refusal, got %d: %v", len(got), got)
			}
			if !errors.Is(got[0], resolver.ErrRecipeComponentsMismatch()) {
				t.Fatalf("condition: %v", got[0])
			}
			file := "recipe.yaml"
			if tc.onComponent {
				file = "component.yaml"
			}
			var finding *resolver.ResolverError
			if !errors.As(got[0], &finding) {
				t.Fatalf("want a positioned finding, got %T", got[0])
			}
			if finding.File != file || finding.Field != tc.at {
				t.Errorf("positioned at %q %q, want %q %q", finding.File, finding.Field, file, tc.at)
			}
			said := strings.Join([]string{finding.Entity, finding.Message, finding.Advice}, "\n")
			for _, want := range tc.detail {
				if !strings.Contains(said, want) {
					t.Errorf("finding lacks %q: %q", want, said)
				}
			}
		})
	}
}

// TestAnInheritedExportIsReportedWhereItIsDeclared gives the judge a base and
// the Components extending it, already merged, as a catalog holds them.
func TestAnInheritedExportIsReportedWhereItIsDeclared(t *testing.T) {
	broken := edit(t, componentsContract, "[host, port]", "[host, url]")
	base := decodeContract[types.Component](t, broken)
	heir := edit(t, broken, "name: Product,", "name: Heir,")
	heir = edit(t, heir, "spec:\n", "spec:\n  extends: Product\n")
	inheriting := decodeContract[types.Component](t, heir)
	adding := decodeContract[types.Component](t, edit(t, heir, "  exportedComponents:\n",
		"  exportedComponents:\n    jobs:\n      provides: [queue]\n"))
	lookup := resolver.CatalogLookup{Component: func(string) (types.Component, bool) { return base, true }}

	for _, tc := range []struct {
		name       string
		components []types.Component
		want       []string
	}{
		{name: "base and heir", components: []types.Component{inheriting, base}, want: []string{"Product:1.0.0"}},
		{name: "heir alone", components: []types.Component{inheriting}, want: []string{"Product:1.0.0"}},
		{
			name:       "the heir's own entry",
			components: []types.Component{adding, base},
			want:       []string{"Heir:1.0.0", "Product:1.0.0"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := resolver.ExportedComponentsRefusals(tc.components, lookup, nil)
			if len(got) != len(tc.want) {
				t.Fatalf("want %d refusals, got %v", len(tc.want), got)
			}
			for i, refusal := range got {
				var finding *resolver.ResolverError
				if !errors.As(refusal, &finding) || finding.Entity != "Component "+tc.want[i] {
					t.Errorf("refusal %d: want Component %s, got %v", i, tc.want[i], refusal)
				}
			}
		})
	}
}
