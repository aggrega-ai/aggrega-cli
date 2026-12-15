// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// nestedOf is a tree holding one leaf at the nested path segments.
func nestedOf(value any, segments ...string) types.OrderedMap[any] {
	if len(segments) == 1 {
		return orderedOf(segments[0], value)
	}
	return orderedOf(segments[0], nestedOf(value, segments[1:]...))
}

// foldValuesFromTwoBlocks folds one attachment named "mon" whose values the
// component's own block writes as component and a scope block the component sits
// under writes as scoped, through the real cascade. The component is read first.
func foldValuesFromTwoBlocks(component, scoped types.OrderedMap[any]) error {
	apiNode := &topology.TopologyNode{InstanceID: "app", SubsystemPath: "data"}
	nodes := types.OrderedMap[*topology.TopologyNode]{}
	nodes.Set("app", apiNode)
	topoResult := &topology.TopologyResult{
		Nodes: nodes,
		FeatureAttachments: map[string][]topology.FeatureAttachment{
			"app": {{InstanceName: "mon", Feature: types.FeatureInstance{Type: "core/monitoring", Values: component}}},
		},
	}
	subsystem := types.Subsystem{}
	subsystem.Features.Set("mon", types.FeatureInstance{Type: "core/monitoring", Values: scoped})
	agg := &types.Aggregate{Metadata: types.AggregateMetadata{Name: "test"}}
	agg.Spec.Subsystems.Set("data", subsystem)
	_, err := collectNodeFeatures("app", apiNode, topoResult, &resolver.ResolveResult{Aggregate: agg}, featureCatalog())
	return err
}

// foldInfraFromTwoBlocks folds one attachment named "mon" whose infra the
// Release's boundary block writes as boundary and the Release's entry for the
// component writes as entry. The boundary is read first.
func foldInfraFromTwoBlocks(boundary, entry types.OrderedMap[any]) error {
	apiNode := &topology.TopologyNode{InstanceID: "app", BoundaryPath: "prod"}
	nodes := types.OrderedMap[*topology.TopologyNode]{}
	nodes.Set("app", apiNode)
	prod := types.Boundary{}
	prod.Features.Set("mon", types.BoundaryFeature{Type: "core/monitoring", Infra: boundary})
	comp := types.BoundaryComponent{}
	comp.Features.Set("mon", types.BoundaryFeature{Type: "core/monitoring", Infra: entry})
	prod.Components.Set("app", comp)
	release := &types.Release{}
	release.Spec.Boundaries.Set("prod", prod)
	_, err := collectNodeFeatures("app", apiNode, &topology.TopologyResult{Nodes: nodes},
		&resolver.ResolveResult{Aggregate: &types.Aggregate{Metadata: types.AggregateMetadata{Name: "test"}}, Release: release},
		featureCatalog())
	return err
}

// TestAnAttachmentWritingOneLeafTwoWaysHalts proves an attachment whose blocks
// write one leaf as a key holding a dot in one and as a nested path in the other
// halts, in either order and in either pillar, where it used to drop one write.
//
// INVARIANT: each leaf of an attachment's pillar is spelled one way.
// CONSEQUENCE: were this to fail, both spellings would be carried under the one
// provenance key the dotted spelling names, and a block's write would be
// reported as another block's.
func TestAnAttachmentWritingOneLeafTwoWaysHalts(t *testing.T) {
	t.Parallel()
	t.Run("values, the component's key holding a dot against a scope's nested path", func(t *testing.T) {
		t.Parallel()
		err := foldValuesFromTwoBlocks(orderedOf("a.b", "comp-flat"), orderedOf("a", orderedOf("b", "sub-nested", "c", "sub-c")))
		assertHaltNames(t, err, ErrAttachmentLeafSpelledTwoWays(), cerrors.DeveloperError, `attachment "mon"`, "values")
	})
	t.Run("values, the nested path first", func(t *testing.T) {
		t.Parallel()
		err := foldValuesFromTwoBlocks(nestedOf("comp", "a", "b"), orderedOf("a.b", "sub-flat"))
		assertHaltNames(t, err, ErrAttachmentLeafSpelledTwoWays(), cerrors.DeveloperError, `attachment "mon"`, "values")
	})
	t.Run("infra, the boundary's key holding a dot against an entry's nested path", func(t *testing.T) {
		t.Parallel()
		err := foldInfraFromTwoBlocks(orderedOf("a.b", "bnd"), nestedOf("entry", "a", "b"))
		assertHaltNames(t, err, ErrAttachmentLeafSpelledTwoWays(), cerrors.OpsError, `attachment "mon"`, "infra")
	})
	t.Run("a leaf deeper than the dot, spelled three ways between two blocks", func(t *testing.T) {
		t.Parallel()
		err := foldValuesFromTwoBlocks(orderedOf("a.b", orderedOf("c", 1)), nestedOf(2, "a", "b.c"))
		assertHaltNames(t, err, ErrAttachmentLeafSpelledTwoWays(), cerrors.DeveloperError, "values")
	})
	t.Run("the empty key beside the key that spells it", func(t *testing.T) {
		t.Parallel()
		err := foldValuesFromTwoBlocks(orderedOf("", orderedOf("x", 1)), orderedOf(".x", 2))
		assertHaltNames(t, err, ErrAttachmentLeafSpelledTwoWays(), cerrors.DeveloperError, "values")
	})
}

// TestAnAttachmentSpellingEachLeafOneWayBuilds is the control of the halt above:
// a key holding a dot that every block writes the same way, and a nested path
// every block writes the same way, are both carried as written.
func TestAnAttachmentSpellingEachLeafOneWayBuilds(t *testing.T) {
	t.Parallel()
	if err := foldValuesFromTwoBlocks(orderedOf("a.b", "comp"), orderedOf("a.b", "sub")); err != nil {
		t.Errorf("a key holding a dot written the same way in two blocks halted: %v", err)
	}
	if err := foldValuesFromTwoBlocks(nestedOf("comp", "a", "b"), nestedOf("sub", "a", "b")); err != nil {
		t.Errorf("a nested path written the same way in two blocks halted: %v", err)
	}
	if err := foldValuesFromTwoBlocks(orderedOf("a.b", "comp"), orderedOf("a", orderedOf("c", "sub"))); err != nil {
		t.Errorf("a key holding a dot beside a nested path it does not spell halted: %v", err)
	}
	if err := foldInfraFromTwoBlocks(orderedOf("a.b", "bnd"), orderedOf("a.b", "entry")); err != nil {
		t.Errorf("a key holding a dot written the same way in infra halted: %v", err)
	}
}

// TestAnAttachmentWritingOneLeafTwoWaysInOneBlockHalts: the two spellings need
// not be in different blocks.
func TestAnAttachmentWritingOneLeafTwoWaysInOneBlockHalts(t *testing.T) {
	t.Parallel()
	both := orderedOf("a.b", 1, "a", orderedOf("b", 2))
	err := foldValuesFromTwoBlocks(both, types.OrderedMap[any]{})
	assertHaltNames(t, err, ErrAttachmentLeafSpelledTwoWays(), cerrors.DeveloperError, `attachment "mon"`, "values")
}

// TestAnAttachmentLeafSpelledTwoWaysAgainstADefaultHalts proves a leaf a block
// writes as a key holding a dot halts where the attachment's Feature declares a
// default at the nested path that key spells, and builds where it writes the
// nested path.
func TestAnAttachmentLeafSpelledTwoWaysAgainstADefaultHalts(t *testing.T) {
	t.Parallel()
	collect := func(componentInfra types.OrderedMap[any]) error {
		node := defaultsNode()
		node.InstanceID = "app"
		nodes := types.OrderedMap[*topology.TopologyNode]{}
		nodes.Set("app", node)
		comp := types.BoundaryComponent{}
		comp.Features.Set("settings", types.BoundaryFeature{Type: "core/settings", Infra: componentInfra})
		prod := types.Boundary{}
		prod.Components.Set("app", comp)
		release := &types.Release{}
		release.Spec.Boundaries.Set("prod", prod)
		_, err := collectNodeFeatures("app", node, &topology.TopologyResult{Nodes: nodes},
			&resolver.ResolveResult{Aggregate: &types.Aggregate{Metadata: types.AggregateMetadata{Name: "test"}}, Release: release},
			defaultsFeatureCatalog(t))
		return err
	}
	t.Run("a key holding a dot against the nested default it spells", func(t *testing.T) {
		t.Parallel()
		err := collect(orderedOf("limits.cpu", "500m"))
		assertHaltNames(t, err, ErrAttachmentLeafSpelledTwoWays(), cerrors.OpsError, `attachment "settings"`, "infra")
	})
	t.Run("the nested path the default sits at builds", func(t *testing.T) {
		t.Parallel()
		if err := collect(nestedOf("500m", "limits", "cpu")); err != nil {
			t.Errorf("the nested path halted: %v", err)
		}
	})
	t.Run("a key holding a dot that no default spells builds", func(t *testing.T) {
		t.Parallel()
		if err := collect(orderedOf("limits.gpu", "1")); err != nil {
			t.Errorf("a key no default spells halted: %v", err)
		}
	})
}

// TestFoldingKeysThatSpellOneAnotherDoesNotPanic: keys made of separators and
// empty names, spelled against one another across blocks, halt or build and never
// panic.
func TestFoldingKeysThatSpellOneAnotherDoesNotPanic(t *testing.T) {
	t.Parallel()
	keys := []string{"", ".", "..", "a", "a.", ".a", "a.b", "a..b"}
	for _, first := range keys {
		for _, second := range keys {
			_ = foldValuesFromTwoBlocks(orderedOf(first, 1), nestedOf(2, "a", second))
			_ = foldValuesFromTwoBlocks(nestedOf(1, first, second), orderedOf(second, 2))
			_ = foldInfraFromTwoBlocks(orderedOf(first, orderedOf(second, 1)), orderedOf(first+"."+second, 2))
		}
	}
}
