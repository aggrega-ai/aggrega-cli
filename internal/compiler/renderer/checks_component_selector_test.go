// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// componentSelectorRender resolves one component of the given selector the way the
// node walk does and asks the rule over it at the seam a build asks it at.
func componentSelectorRender(t *testing.T, component types.RecipeComponent) error {
	t.Helper()
	recipe := minimalRecipe("shop-chart")
	recipe.Spec.Components = recipeComponents("web", component)
	state := NewPhaseBState(recipe, "shop", "main", "catalog/recipe.yaml")
	state.Withheld = componentsWithheld()
	state.hydrated = newHydratedProjections(nil)
	state.hydratedFacts = newHydratedView(envPairDescribedFacts{}, state.hydrated)
	data := componentsContext()
	data.Values.Set("empty", "")
	if err := phaseB1(data, state); err != nil {
		t.Fatalf("the values pass: %v", err)
	}
	return runComponentSelectorRule(nil, state)
}

// TestRecipeComponents_ASelectorThatSelectsNothingIsRefused covers a selector that
// resolves to no requirement and one that resolves to text the grammar does not
// define, quoted only where no sensitive value was read for it. The same component
// with a selector, and the same fault on a component switched off, are not refused.
func TestRecipeComponents_ASelectorThatSelectsNothingIsRefused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, when, selector string
		says                 []string
	}{
		{name: "a label selector", selector: "tier={{ .values.tier }}"},
		{name: "switched off", when: "false", selector: "{{ .values.empty }}"},
		{name: "empty", selector: "{{ .values.empty }}", says: []string{`resolved to ""`}},
		{name: "blank", selector: " {{ .values.empty }} ", says: []string{`resolved to "  "`}},
		{name: "malformed", selector: "tier in {{ .values.tier }}", says: []string{`resolved to "tier in web"`, "requirement 1 is not a label requirement: "}},
		{name: "malformed and sensitive", selector: "a=b,tier in {{ .values.secret }}", says: []string{redact.Placeholder(), "requirement 2 is not a label requirement; "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := componentSelectorRender(t, types.RecipeComponent{When: tc.when, Selector: tc.selector})
			if tc.says == nil {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if !errors.Is(err, resolver.ErrRecipeComponentsMismatch()) {
				t.Fatalf("want the components refused, got %v", err)
			}
			chain := cerrors.CauseChain(err)
			for _, want := range append(tc.says, `component "web"`) {
				if !strings.Contains(chain, want) {
					t.Errorf("the refusal does not carry %q: %s", want, chain)
				}
			}
			if strings.Contains(chain, "hunter2") {
				t.Errorf("the refusal quotes the sensitive value: %s", chain)
			}
			var finding *cerrors.CompilerError
			if !errors.As(err, &finding) {
				t.Fatalf("the refusal carries no position: %v", err)
			}
			if at := finding.Source(); at.File != "catalog/recipe.yaml" || at.Locator != ".spec.components.web.selector" {
				t.Errorf("positioned at %+v", at)
			}
		})
	}
}
