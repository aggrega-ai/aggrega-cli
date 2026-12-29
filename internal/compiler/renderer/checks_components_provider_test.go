// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// componentsFactStub answers the facts the components rule reads. The embedded view is
// nil, so a rule reaching for any other fact panics.
type componentsFactStub struct {
	constraint.DescribedView

	declares, claims, resolved bool
	claimReads                 *int
}

func (s componentsFactStub) NodeDeclaresComponents(string) bool { return s.declares }

func (s componentsFactStub) ProviderSortsComponents(string) (bool, bool) {
	*s.claimReads++
	return s.claims, s.resolved
}

func (s componentsFactStub) NodeRenderingProvider(string) string { return "compose" }

// TestRecipeComponents_AProviderThatDoesNotSortIsRefused is the grid of a Recipe
// declaring components or not against a provider claiming to sort its render, one that
// does not, and a binding that resolves to none. Only the second is refused, and only
// for a declaring Recipe; a Recipe declaring none never has the claim read.
func TestRecipeComponents_AProviderThatDoesNotSortIsRefused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		view componentsFactStub
		want bool
	}{
		{name: "declared, claimed", view: componentsFactStub{declares: true, claims: true, resolved: true}},
		{name: "declared, not claimed", view: componentsFactStub{declares: true, resolved: true}, want: true},
		{name: "declared, no provider resolves", view: componentsFactStub{declares: true}},
		{name: "not declared, not claimed", view: componentsFactStub{resolved: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reads := 0
			tc.view.claimReads = &reads
			err := runComponentsProviderRule(context.Background(), tc.view, providerSiteFixture{nodes: []constraint.NodeInstance{omitsNode}})
			if got := reads > 0; got != tc.view.declares {
				t.Errorf("the claim was read: %v, want %v", got, tc.view.declares)
			}
			if !tc.want {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			var finding *cerrors.CompilerError
			if !errors.Is(err, ErrUnsupportedComponents()) || !errors.As(err, &finding) {
				t.Fatalf("want the provider refused, got %v", err)
			}
			if at := finding.Source(); at.File != "aggregate.yaml" || at.Locator != ".spec.components.app" {
				t.Errorf("positioned at %+v", at)
			}
		})
	}
}

// TestRecipeComponents_TheClaimIsTheEnginesOwn covers the two facts as the
// presentation answers them.
func TestRecipeComponents_TheClaimIsTheEnginesOwn(t *testing.T) {
	t.Parallel()
	recipe := &types.Recipe{}
	recipe.Spec.Components = recipeComponents("web", types.RecipeComponent{When: "false", Selector: "tier=web"})
	view := &describedView{recipes: map[string]*types.Recipe{"app": recipe, "plain": {}}}
	if !view.NodeDeclaresComponents("app") || view.NodeDeclaresComponents("plain") || view.NodeDeclaresComponents("unbound") {
		t.Error("only a Recipe that writes a component declares components")
	}
	if !sortsComponents(componentsEngine{claims: true}) || sortsComponents(componentsEngine{}) || sortsComponents(claimlessEngine{}) {
		t.Error("the claim read is not the engine's own")
	}
}

type componentsEngine struct {
	claimlessEngine
	claims bool
}

func (e componentsEngine) SortsComponents() bool { return e.claims }
