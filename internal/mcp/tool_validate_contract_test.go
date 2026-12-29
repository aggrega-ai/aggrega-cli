// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/validateops"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestCatalogDiagnosticsContractErrors checks that each contract disagreement
// reaches the tool's diagnostics under its short code.
func TestCatalogDiagnosticsContractErrors(t *testing.T) {
	var recipe types.Recipe
	recipe.Metadata.Name = "product-chart"
	recipe.Spec.Components.Set("web", types.RecipeComponent{Selector: "component=web"})
	var component types.Component
	component.Spec.ExportedComponents.Set("api", types.ExportedComponent{})

	got := catalogDiagnostics(validateops.CatalogResult{
		ContractErrs: resolver.RecipeComponentsRefusals("recipe.yaml", &recipe, component, nil),
	})
	if len(got) != 1 || !strings.HasPrefix(got[0], "contract: ") ||
		!strings.Contains(got[0], "[E0398]") || !strings.Contains(got[0], "product-chart") {
		t.Errorf("diagnostics: %q", got)
	}
}
