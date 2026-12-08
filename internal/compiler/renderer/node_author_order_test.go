// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestDeferredPatchReplayFollowsAuthorOrder renders two nodes through an
// assembling provider, each carrying a Recipe pipeline that defers to the
// post-assembly replay, with the nodes authored in an order that is not
// alphabetical. With no plugin resolver the replay reports one notice per record,
// in replay order, so the notices name the nodes in the order the Release listed
// them.
func TestDeferredPatchReplayFollowsAuthorOrder(t *testing.T) {
	t.Parallel()
	authored := []string{"zeta", "alpha", "mid"}
	nodes := types.OrderedMap[types.IRNode]{}
	for _, id := range authored {
		nodes.Set(id, types.IRNode{Component: "core/api", BoundaryPath: "default"})
	}
	input := renderer.RendererInput{
		Graph: &types.IRGraph{
			Metadata: types.IRMetadata{AggregateName: "order-app"},
			Spec: types.IRSpec{
				Nodes:      nodes,
				Provenance: types.IRProvenance{CompilerVersion: "test"},
			},
		},
		GraphView:     collisionGraphFacts{},
		FeatureOrder:  ir.FeatureOrder{},
		ResolveResult: &resolver.ResolveResult{Aggregate: &types.Aggregate{}},
	}
	lookup := renderer.RecipeLookup{
		Recipe: func(_, _ string) (*types.Recipe, bool) {
			return &types.Recipe{
				Metadata: types.RecipeMetadata{Name: "order-recipe", Version: "1.0.0"},
				Spec: types.RecipeSpec{
					Capability: "collide",
					Source:     "./chart",
					Pipeline:   []types.PipelineStep{{ID: "tag", Plugin: "pipeline-step/tag", Function: "run"}},
				},
			}, true
		},
		FeatureRecipe: func(_, _ string) (*types.FeatureRecipe, bool) { return nil, false },
	}
	provider := &collisionAssemblerProvider{
		collisionProvider: collisionProvider{emit: []renderer.RenderedFile{{Path: "f.yaml", Content: []byte("a: 1\n")}}},
		merged:            map[string]renderer.AssembledFile{"merged.yaml": {Content: []byte("a: 1\n")}},
		nest:              false,
	}
	factory := func(_ string) (renderer.Provider, error) { return provider, nil }
	res, err := renderer.RenderAll(context.Background(), renderer.WithGraphEnumerationForTest(input), lookup, factory)
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	var got []string
	for _, w := range res.Warnings {
		text := renderer.RenderDiagnosticText(w)
		if !strings.Contains(text, "deferred pipeline (") {
			continue
		}
		for _, id := range authored {
			if strings.Contains(text, "node "+`"`+id+`"`) {
				got = append(got, id)
			}
		}
	}
	if strings.Join(got, ",") != strings.Join(authored, ",") {
		t.Errorf("deferred pipelines replayed for %v, want authored order %v; warnings: %v", got, authored, res.Warnings)
	}
}
