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
			detail: []string{`"api"`, "spec.components", "product-chart"},
		},
		{
			name:   "use naming neither",
			recipe: func(t *testing.T) string { return edit(t, componentsRecipe, "worker]", "cache]") },
			detail: []string{"spec.components.api.uses", `"cache"`, "backend", "worker"},
		},
		{
			name:   "use naming itself",
			recipe: func(t *testing.T) string { return edit(t, componentsRecipe, "worker]", "api]") },
			detail: []string{"spec.components.api.uses", `"api"`, "backend", "worker"},
		},
		{
			name: "name that is both",
			recipe: func(t *testing.T) string {
				return edit(t, componentsRecipe, `    worker: {selector: "component=worker"}`,
					`    worker: {selector: "component=worker"}
    backend: {selector: "component=db"}`)
			},
			detail: []string{"spec.components.api.uses", `"backend"`, "both"},
		},
		{
			name:   "socket no component uses",
			recipe: func(t *testing.T) string { return edit(t, componentsRecipe, "[backend, worker]", "[worker]") },
			detail: []string{"spec.components", `"backend"`},
		},
		{
			name: "exported provides key not declared",
			component: func(t *testing.T) string {
				return edit(t, componentsContract, "[host, port]", "[host, url]")
			},
			onComponent: true,
			detail:      []string{"spec.exportedComponents.api.provides", `"url"`, "host", "port", "Product"},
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

			onComponent := resolver.ExportedComponentsRefusals("component.yaml", component, nil)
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
			for _, want := range tc.detail {
				if !strings.Contains(got[0].Error(), want) {
					t.Errorf("message lacks %q: %v", want, got[0])
				}
			}
		})
	}
}
