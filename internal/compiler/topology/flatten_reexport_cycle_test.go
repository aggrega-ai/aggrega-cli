// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"errors"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAnImportedModuleWhoseExportsNameEachOtherHaltsWhenReExported proves a
// chain that loops is reachable from what an author writes: a module exports
// `a` as `b` and `b` as `a`, naming aliases of its own list rather than a
// component, and a module importing it re-publishes `a`. The halt is the
// re-exported-alias cycle, matched through its accessor, raised as the looping
// module is merged into the one importing it, so it names the chain walked from
// the reference of the looping module's first alias, as the same list halts
// when a document connects to it directly.
func TestAnImportedModuleWhoseExportsNameEachOtherHaltsWhenReExported(t *testing.T) {
	t.Parallel()

	exports := func(pairs ...string) types.OrderedMap[string] {
		m := types.OrderedMap[string]{}
		for i := 0; i < len(pairs); i += 2 {
			m.Set(pairs[i], pairs[i+1])
		}
		return m
	}
	imports := func(name, typeName string) types.OrderedMap[types.SubAggregate] {
		m := types.OrderedMap[types.SubAggregate]{}
		m.Set(name, types.SubAggregate{Type: typeName})
		return m
	}
	documents := map[string]*types.Aggregate{
		"looping": {
			Metadata: types.AggregateMetadata{Name: "looping"},
			Spec:     types.AggregateSpec{ExportedComponents: exports("a", "b", "b", "a")},
		},
		"republisher": {
			Metadata: types.AggregateMetadata{Name: "republisher"},
			Spec: types.AggregateSpec{
				Aggregates:         imports("g", "looping"),
				ExportedComponents: exports("y", "g.a"),
			},
		},
	}
	loader := func(typeName string, _ map[string]any) (*types.Aggregate, string, map[string]any, error) {
		return documents[typeName], "", nil, nil
	}
	root := &types.Aggregate{
		Metadata: types.AggregateMetadata{Name: "root"},
		Spec:     types.AggregateSpec{Aggregates: imports("c", "republisher")},
	}

	_, err := flattenAggregate(types.Normalize(root), "", "", loader, map[string]bool{}, 0, nil)
	if err == nil {
		t.Fatal("a re-published alias that loops did not halt")
	}
	if !errors.Is(err, ErrReexportCycle()) {
		t.Fatalf("the halt is not the re-exported-alias cycle: %v", err)
	}
	var halt *cerrors.CompilerError
	if !errors.As(err, &halt) {
		t.Fatalf("the halt carries no located finding: %v", err)
	}
	if got := halt.Source().Instance; got != "c.g.b" {
		t.Errorf("the halt is located at %q, want the reference c.g.b", got)
	}
	want := cerrors.ComposeMessage(ErrReexportCycle(), []string{"alias chain c.g.b -> c.g.a -> c.g.b"}, "")
	if got := halt.Message(); got != want {
		t.Errorf("the finding reads %q, want %q", got, want)
	}
}

// ownListComposition is an Aggregate whose component `api` connects to the
// module it imports as `m` through the alias `a`, with m's components and its
// export list as given, and a loader serving that module.
func ownListComposition(t *testing.T, exports types.OrderedMap[string]) BuildConfig {
	t.Helper()
	moduleComponents := types.OrderedMap[types.ComponentInstance]{}
	moduleComponents.Set("x", types.ComponentInstance{Type: "core/datastore/postgres"})
	module := &types.Aggregate{
		Metadata: types.AggregateMetadata{Name: "own-list"},
		Spec:     types.AggregateSpec{Components: moduleComponents, ExportedComponents: exports},
	}
	uses := types.OrderedMap[types.UsesSocketValue]{}
	uses.Set("databases", types.UsesSocketValue{Compact: []string{"m.a"}})
	components := types.OrderedMap[types.ComponentInstance]{}
	components.Set("api", types.ComponentInstance{Type: "core/compute/api-server", Uses: uses})
	imports := types.OrderedMap[types.SubAggregate]{}
	imports.Set("m", types.SubAggregate{Type: "modules/own-list"})
	return BuildConfig{
		ResolveResult: &resolver.ResolveResult{
			Aggregate: &types.Aggregate{
				Metadata: types.AggregateMetadata{Name: "root"},
				Spec:     types.AggregateSpec{Components: components, Aggregates: imports},
			},
			BoundaryInfra: map[string]*resolver.BoundaryInfra{},
		},
		LoadSubAggregate: func(typeName string, _ map[string]any) (*types.Aggregate, string, map[string]any, error) {
			if typeName != "modules/own-list" {
				t.Fatalf("the loader was asked for %q", typeName)
			}
			return module, "", nil, nil
		},
	}
}

// TestAModuleExportNamingAnotherAliasOfItsListResolvesWhenUsedDirectly proves a
// module's export list is followed through its own aliases: the module exports
// `a` as `b` and `b` as its component `x`, and a connection the importing
// Aggregate draws to `m.a` lands on `m.x`, as it does when a module importing
// this one re-publishes `a`.
func TestAModuleExportNamingAnotherAliasOfItsListResolvesWhenUsedDirectly(t *testing.T) {
	t.Parallel()
	exports := types.OrderedMap[string]{}
	exports.Set("a", "b")
	exports.Set("b", "x")

	result, err := Build(ownListComposition(t, exports))
	if err != nil {
		t.Fatalf("the composition must build: %v", err)
	}
	if got, _ := result.ExportedComponents.Get("m.a"); got != "m.x" {
		t.Errorf("the export table holds m.a -> %q, want m.x", got)
	}
	if len(result.Edges) != 1 {
		t.Fatalf("edge count = %d, want exactly 1; got %+v", len(result.Edges), result.Edges)
	}
	if e := result.Edges[0]; e.Source != "api" || e.Target != "m.x" || e.AddressedTarget != "m.a" {
		t.Errorf("the connection is %s -> %q addressed as %q, want api -> \"m.x\" addressed as \"m.a\"", e.Source, e.Target, e.AddressedTarget)
	}
}

// TestAModuleExportListThatLoopsHaltsWhenUsedDirectly proves that a module whose
// export list names its own aliases in a loop, `a` as `b` and `b` as `a`, halts
// the build with the re-exported-alias cycle as the module is merged, though
// nothing re-publishes either alias. The halt names the chain it walked from the
// reference of the first alias.
func TestAModuleExportListThatLoopsHaltsWhenUsedDirectly(t *testing.T) {
	t.Parallel()
	exports := types.OrderedMap[string]{}
	exports.Set("a", "b")
	exports.Set("b", "a")

	_, err := Build(ownListComposition(t, exports))
	if !errors.Is(err, ErrReexportCycle()) {
		t.Fatalf("the halt is not the re-exported-alias cycle: %v", err)
	}
	var halt *cerrors.CompilerError
	if !errors.As(err, &halt) {
		t.Fatalf("the halt carries no located finding: %v", err)
	}
	if got := halt.Source().Instance; got != "m.b" {
		t.Errorf("the halt is located at %q, want the reference m.b", got)
	}
	want := cerrors.ComposeMessage(ErrReexportCycle(), []string{"alias chain m.b -> m.a -> m.b"}, "")
	if got := halt.Message(); got != want {
		t.Errorf("the finding reads %q, want %q", got, want)
	}
}
