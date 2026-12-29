// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validateops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestRecipeComponentsAreRefusedByValidate drives both validation scopes over a
// Component and a Recipe disagreeing about the components one render produces:
// an exported component the Recipe leaves out, and an exported component's
// provides key the inherited contract does not declare.
func TestRecipeComponentsAreRefusedByValidate(t *testing.T) {
	const base = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/base
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  schema:
    provides:
      host: {type: string}
  exportedComponents:
    api:
      provides: [%s]
`
	const derived = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/product
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  extends: example/base
  schema: inherited
`
	const recipe = `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: example/product-chart
  version: 1.0.0
spec:
  implements: example/product
  capability: helm
  source: ./chart
  components:
    %s: {selector: "component=api"}
`
	for _, tc := range []struct{ name, key, component, at string }{
		{name: "exported component left out", key: "host", component: "web", at: "recipe.yaml"},
		{name: "exported provides key not declared", key: "url", component: "api", at: "base.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range map[string]string{
				"base.yaml":    fmt.Sprintf(base, tc.key),
				"product.yaml": derived,
				"recipe.yaml":  fmt.Sprintf(recipe, tc.component),
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			res, err := ValidateCatalog(context.Background(), dir, "", []string{dir}, []string{dir}, nil)
			if err != nil {
				t.Fatalf("catalog: %v", err)
			}
			if len(res.ContractErrs) == 0 {
				t.Fatalf("catalog: want a contract refusal, got %+v", res)
			}
			for _, refusal := range res.ContractErrs {
				if !errors.Is(refusal, resolver.ErrRecipeComponentsMismatch()) {
					t.Errorf("catalog: condition: %v", refusal)
				}
			}

			_, err = ValidateEntity(context.Background(), dir, "", []string{dir}, []string{dir},
				filepath.Join(dir, tc.at), false)
			if !errors.Is(err, resolver.ErrRecipeComponentsMismatch()) {
				t.Errorf("entity: want the components refusal, got %v", err)
			}
		})
	}
}
