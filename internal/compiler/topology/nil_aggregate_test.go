// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// buildNoPanic runs Build and fails the test, rather than crashing it, if Build
// panics: an absent document must come back as an error.
func buildNoPanic(t *testing.T, cfg BuildConfig) (result *TopologyResult, err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Build panicked: %v", r)
		}
	}()
	return Build(cfg)
}

// importingAggregate is an Aggregate whose only content is one sub-aggregate
// import, so a build of it reaches the loader and nothing else.
func importingAggregate() *types.Aggregate {
	var modules types.OrderedMap[types.SubAggregate]
	modules.Set("store", types.SubAggregate{Type: "store-module"})
	return &types.Aggregate{Spec: types.AggregateSpec{Aggregates: modules}}
}

func loaderReturning(agg *types.Aggregate) SubAggregateLoader {
	return func(string, map[string]any) (*types.Aggregate, string, map[string]any, error) {
		return agg, "", nil, nil
	}
}

// TestBuildHaltsOnANilAggregate pins the halt for a topology build that is handed
// no Aggregate: no ResolveResult at all, a ResolveResult carrying no Aggregate,
// or a sub-aggregate loader that returns no Aggregate and no error. Each breaks
// the contract of the topology entry rather than anything an author wrote, so
// each halts with the internal-invariant condition instead of reading through
// the absent document.
func TestBuildHaltsOnANilAggregate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		cfg  BuildConfig
	}{
		{"no ResolveResult", BuildConfig{LoadSubAggregate: loaderReturning(&types.Aggregate{})}},
		{"ResolveResult without an Aggregate", BuildConfig{
			ResolveResult:    &resolver.ResolveResult{},
			LoadSubAggregate: loaderReturning(&types.Aggregate{}),
		}},
		{"loader returning no Aggregate", BuildConfig{
			ResolveResult:    &resolver.ResolveResult{Aggregate: importingAggregate()},
			LoadSubAggregate: loaderReturning(nil),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := buildNoPanic(t, tc.cfg); !errors.Is(err, ErrUnnormalizedAggregate()) {
				t.Fatalf("an absent Aggregate must halt with ErrUnnormalizedAggregate; got %v", err)
			}
		})
	}
}

// TestBuildAcceptsAnEmptyAggregate is the control for the halt above: an
// Aggregate that is present but empty builds, and so does an import whose loader
// returns one. Only an absent document halts.
func TestBuildAcceptsAnEmptyAggregate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		cfg  BuildConfig
	}{
		{"empty Aggregate", BuildConfig{ResolveResult: &resolver.ResolveResult{Aggregate: &types.Aggregate{}}}},
		{"loader returning an empty Aggregate", BuildConfig{
			ResolveResult:    &resolver.ResolveResult{Aggregate: importingAggregate()},
			LoadSubAggregate: loaderReturning(&types.Aggregate{}),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := buildNoPanic(t, tc.cfg); err != nil {
				t.Fatalf("a present Aggregate must build; got %v", err)
			}
		})
	}
}
