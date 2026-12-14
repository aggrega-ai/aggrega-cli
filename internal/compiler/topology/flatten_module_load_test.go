// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"errors"
	"fmt"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAModuleThatCannotBeLoadedHaltsAsNotLoadable proves a module whose load
// fails halts with the not-loadable condition, and that the condition the
// loader gave still answers through the same error.
func TestAModuleThatCannotBeLoadedHaltsAsNotLoadable(t *testing.T) {
	t.Parallel()

	loader := func(string, map[string]any) (*types.Aggregate, string, map[string]any, error) {
		return nil, "", nil, fmt.Errorf("module %q: %w", "data-layer", resolver.ErrParameterMissing())
	}
	aggregates := types.OrderedMap[types.SubAggregate]{}
	aggregates.Set("data", types.SubAggregate{Type: "data-layer"})
	agg := &types.Aggregate{
		Metadata: types.AggregateMetadata{Name: "root"},
		Spec:     types.AggregateSpec{Aggregates: aggregates},
	}

	_, err := flattenAggregate(types.Normalize(agg), "", "", loader, map[string]bool{}, 0, nil)
	if err == nil {
		t.Fatal("a module whose load fails did not halt")
	}
	if !errors.Is(err, ErrSubAggregateLoad()) {
		t.Errorf("the halt is not the not-loadable condition: %v", err)
	}
	if !errors.Is(err, resolver.ErrParameterMissing()) {
		t.Errorf("the loader's own condition no longer answers: %v", err)
	}
}
