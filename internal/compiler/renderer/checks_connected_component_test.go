// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// connectedFacts answers what the rule reads of connections: the exported component each
// reaches, by its alias, all of the one target. Any other read of it panics.
type connectedFacts struct {
	constraint.DescribedView
	target   string
	exported map[string]string
}

func (f connectedFacts) PerEdgeExportedComponent(_, _, alias string) string  { return f.exported[alias] }
func (f connectedFacts) PerEdgeResolvedTarget(string, string, string) string { return f.target }
func (f connectedFacts) PerEdgeAuthoredTarget(_, _, alias string) string {
	return strings.TrimSuffix(f.target+"."+f.exported[alias], ".")
}
func (f connectedFacts) NodeMappedRecipeReference(node string) (string, bool) {
	return node + "-chart:1.0.0", true
}

// connectedRender evaluates one Recipe's components in the turn of the node named shop,
// and asks the rule over three connections to target: two to a component it exports, web
// and api, and one to the whole of it.
func connectedRender(t *testing.T, target string, components types.OrderedMap[types.RecipeComponent]) error {
	t.Helper()
	recipe := minimalRecipe("shop-chart")
	recipe.Spec.Components = components
	state := NewPhaseBState(recipe, "shop", "main", "catalog/recipe.yaml")
	state.Withheld = componentsWithheld()
	state.hydrated = newHydratedProjections(nil)
	state.hydratedFacts = newHydratedView(connectedFacts{
		target: target, exported: map[string]string{"site": "web", "calls": "api"},
	}, state.hydrated)
	if err := phaseB1(componentsContext(), state); err != nil {
		t.Fatalf("the values pass: %v", err)
	}
	return runConnectedComponentRule(nil, state, crossProviderLinkEdges{edges: []constraint.EdgeInstance{
		oneConnection("client", "apis", "site"), oneConnection("client", "apis", "calls"), oneConnection("client", "apis", "whole"),
	}})
}

// TestConnectedComponentRule_RefusesOnlyASwitchedOffTarget varies which component of the
// target is switched off, and by what. The when of the last refused row reads a value
// declared sensitive, which no part of the refusal quotes.
func TestConnectedComponentRule_RefusesOnlyASwitchedOffTarget(t *testing.T) {
	t.Parallel()
	const on, off = "true", "{{ .values.enabled }}"
	for _, tc := range []struct {
		name, target, web, api string
		want                   []string // the connections refused, by the component each names
	}{
		{name: "both on", target: "shop", web: on, api: on},
		{name: "one off", target: "shop", web: off, api: on, want: []string{"web"}},
		{name: "every one off", target: "shop", web: off, api: off, want: []string{"web", "api"}},
		{name: "off by a sensitive value", target: "shop", web: `{{ eq .values.secret "" }}`, api: on, want: []string{"web"}},
		{name: "a target whose turn has not come", target: "depot", web: off, api: off},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := connectedRender(t, tc.target, recipeComponents(
				"web", types.RecipeComponent{When: tc.web, Selector: "tier=web"},
				"api", types.RecipeComponent{When: tc.api, Selector: "tier=api"},
				"beside", types.RecipeComponent{Selector: "tier=beside", Uses: []string{"web"}},
			))
			if len(tc.want) == 0 {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if !errors.Is(err, topology.ErrUsesPrunedComponent()) {
				t.Fatalf("got %v, want the connections refused", err)
			}
			chain := cerrors.CauseChain(err)
			for _, name := range []string{"web", "api"} {
				refused, wanted := strings.Contains(chain, `exported component "`+name+`"`), strings.Contains(strings.Join(tc.want, " "), name)
				if refused != wanted {
					t.Errorf("a connection to %s: refused %v, want %v: %s", name, refused, wanted, chain)
				}
			}
			if !strings.Contains(chain, `switched off by Recipe "shop-chart:1.0.0"`) || strings.Contains(chain, "hunter2") {
				t.Errorf("the refusal reads %s", chain)
			}
			var finding *cerrors.CompilerError
			if !errors.As(err, &finding) || finding.Category() != cerrors.DeveloperError {
				t.Errorf("a connection the Aggregate draws is not filed under its author: %v", err)
			}
		})
	}
}
