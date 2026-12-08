// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// stopDuringQuery is a provider the run's stop reaches while its first
// capability query runs: the query stops the run and answers with no claim,
// which is the answer an engine gives when the stop interrupts the describe
// behind the query.
type stopDuringQuery struct {
	renderer.RenderOnlyForTest
	stop  context.CancelFunc
	asked int
}

func (p *stopDuringQuery) Render(context.Context, map[string]any, renderer.NodeRenderContext) ([]renderer.RenderedFile, error) {
	return nil, errors.New("a stopped run rendered through the provider its stop reached")
}

func (p *stopDuringQuery) Contract() renderer.ProviderInputKinds {
	p.asked++
	p.stop()
	return renderer.ProviderInputKinds{}
}

// TestAStopDuringACapabilityQueryIsReportedAsTheStop renders a component with a
// FeatureRecipe attached whose provider no Recipe binds, so a capability query
// is the first thing to reach that provider, and the run is stopped while the
// query runs. The query's no-claim answer is not the provider's claim: the
// render reports the run's stop, never an input-kind refusal of a provider that
// was not heard.
//
// A planted defect makes this fail: return the render's error unchanged whatever
// the run's state, and the stopped run reports that the provider renders no
// artifacts-only FeatureRecipe.
func TestAStopDuringACapabilityQueryIsReportedAsTheStop(t *testing.T) {
	t.Parallel()

	run, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	attached := &stopDuringQuery{stop: stop}

	input := testInput()
	input.Graph.Spec.FeatureValuesMapping = func() types.OrderedMap[types.OrderedMap[types.IRFeatureEntry]] {
		inner := types.OrderedMap[types.IRFeatureEntry]{}
		inner.Set("policy", types.IRFeatureEntry{Type: "core/policy"})
		outer := types.OrderedMap[types.OrderedMap[types.IRFeatureEntry]]{}
		outer.Set("api", inner)
		return outer
	}()
	input.FeatureOrder = ir.FeatureOrder{"api": []string{"policy"}}

	lookup := renderer.RecipeLookup{
		Recipe: func(_, componentType string) (*types.Recipe, bool) {
			if componentType != "core/compute/api-server" {
				return nil, false
			}
			return &types.Recipe{
				Metadata: types.RecipeMetadata{Name: "api-recipe"},
				Spec: types.RecipeSpec{
					Capability:    "helm-chart",
					Implements:    "core/compute/api-server",
					ValuesMapping: types.ValuesMapping{Inline: `{"image": "myapp:latest"}`},
				},
			}, true
		},
		FeatureRecipe: func(_, featureType string) (*types.FeatureRecipe, bool) {
			if featureType != "core/policy" {
				return nil, false
			}
			art := types.OrderedMap[types.ArtifactEntry]{}
			art.Set("policy.yaml", types.ArtifactEntry{Inline: "kind: Policy\n"})
			return &types.FeatureRecipe{
				Metadata: types.FeatureRecipeMetadata{Name: "policy"},
				Spec: types.FeatureRecipeSpec{
					Capability: "attached-only",
					Implements: "core/policy",
					Artifacts:  art,
				},
			}, true
		},
	}

	host := testHelmFactory(t)
	factory := func(ref string) (renderer.Provider, error) {
		if renderer.ProviderEngineKind(ref) == "attached-only" {
			return attached, nil
		}
		return host(ref)
	}

	_, err := renderer.RenderAll(run, input, lookup, factory)
	if attached.asked == 0 {
		t.Fatalf("the attached provider was never asked what it renders (err=%v), so no stop "+
			"arrived during a capability query and the assertions below measure nothing", err)
	}
	if err == nil {
		t.Fatal("a run stopped during a capability query completed")
	}
	if errors.Is(err, renderer.ErrUnsupportedInputKind()) {
		t.Errorf("the stopped run reports an input-kind refusal of a provider whose claim was never "+
			"heard: %v", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the stopped run does not report its stop: %v", err)
	}
}
