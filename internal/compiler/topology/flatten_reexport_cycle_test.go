// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAnImportedModuleWhoseExportsNameEachOtherHaltsWhenReExported proves a
// chain that loops is reachable from what an author writes: a module exports
// `a` as `b` and `b` as `a`, naming aliases of its own list rather than a
// component, and a module importing it re-publishes `a`. The halt is the
// re-exported-alias cycle, matched through its accessor.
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
		t.Errorf("the halt is not the re-exported-alias cycle: %v", err)
	}
}
