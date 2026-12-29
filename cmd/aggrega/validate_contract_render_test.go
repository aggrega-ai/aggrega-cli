// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/validateops"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestRenderCatalogWideContractErrors checks that each contract disagreement is
// printed under its short code and that the run fails counting them.
func TestRenderCatalogWideContractErrors(t *testing.T) {
	var recipe types.Recipe
	recipe.Metadata.Name = "product-chart"
	recipe.Spec.Components.Set("web", types.RecipeComponent{Selector: "component=web"})
	var component types.Component
	component.Spec.ExportedComponents.Set("api", types.ExportedComponent{})
	res := validateops.CatalogResult{
		ContractErrs: resolver.RecipeComponentsRefusals("recipe.yaml", &recipe, component, nil),
	}

	var diagOut, out bytes.Buffer
	err := renderCatalogWide(res, nil, &diagOut, &out)
	if err == nil || err.Error() != "catalog validation failed: 1 component contract error(s)" {
		t.Fatalf("outcome: %v", err)
	}
	got := diagOut.String()
	if !strings.HasPrefix(got, "  contract: ") || !strings.Contains(got, "[E0398]") ||
		!strings.Contains(got, "product-chart") {
		t.Errorf("finding: %q", got)
	}
	if out.Len() != 0 {
		t.Errorf("a failed run reported success: %q", out.String())
	}
}
