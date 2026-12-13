// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"go.yaml.in/yaml/v3"
)

// buildOneNodeIR builds the graph of one node "app" carrying the given values and
// infra, against a catalog whose one Component is the given document ("" for the
// shared test catalog's).
func buildOneNodeIR(t *testing.T, values, infra types.OrderedMap[any], componentYAML string) error {
	t.Helper()
	catalog := testCatalog()
	componentType := "core/compute/api-server"
	if componentYAML != "" {
		var comp types.Component
		if err := yaml.Unmarshal([]byte(componentYAML), &comp); err != nil {
			t.Fatalf("unmarshal component: %v", err)
		}
		componentType = comp.Metadata.Name
		catalog.Component = func(typeURI string) (types.Component, bool) {
			if typeURI == componentType {
				return comp, true
			}
			return types.Component{}, false
		}
	}
	nodes := types.OrderedMap[*topology.TopologyNode]{}
	nodes.Set("app", &topology.TopologyNode{InstanceID: "app", ComponentType: componentType, Values: values})
	_, _, _, err := buildIR(BuildIRConfig{
		Topology: &topology.TopologyResult{Nodes: nodes, FeatureAttachments: map[string][]topology.FeatureAttachment{}},
		ResolveResult: &resolver.ResolveResult{
			Aggregate:     &types.Aggregate{Metadata: types.AggregateMetadata{Name: "test"}},
			BoundaryInfra: map[string]*resolver.BoundaryInfra{"app": {Infra: infra}},
		},
		CatalogLookup: catalog,
	})
	return err
}

// assertHaltNames checks one halt: the condition through its accessor and its
// short code, the category, and the node, pillar and key path in the diagnostic's
// own detail.
func assertHaltNames(t *testing.T, err error, condition error, category cerrors.Category, detail ...string) {
	t.Helper()
	if !errors.Is(err, condition) {
		t.Fatalf("got %v, want the condition", err)
	}
	var halt *cerrors.CompilerError
	if !errors.As(err, &halt) {
		t.Fatalf("the halt carries no diagnostic envelope: %v", err)
	}
	want, _ := cerrors.ShortCodeOf(condition)
	if got, _ := cerrors.ShortCodeOf(err); got != want || want == "" {
		t.Errorf("short code = %q, want %q", got, want)
	}
	if halt.Category() != category {
		t.Errorf("category = %s, want %s", halt.Category(), category)
	}
	for _, w := range append([]string{`node "app"`}, detail...) {
		if !strings.Contains(halt.Message(), w) {
			t.Errorf("the detail does not carry %q: %s", w, halt.Message())
		}
	}
}

func orderedOf(pairs ...any) types.OrderedMap[any] {
	m := types.OrderedMap[any]{}
	for i := 0; i < len(pairs); i += 2 {
		m.Set(pairs[i].(string), pairs[i+1])
	}
	return m
}

// TestAValuesPillarHoldingANonFiniteNumberHalts: a number JSON cannot carry would
// leave the node with no values at all, so the build halts naming the node, the
// pillar and the key.
func TestAValuesPillarHoldingANonFiniteNumberHalts(t *testing.T) {
	t.Parallel()
	for _, n := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		values := orderedOf("keep", 1, "outer", orderedOf("probe", n))
		err := buildOneNodeIR(t, values, types.OrderedMap[any]{}, "")
		assertHaltNames(t, err, ErrPillarValueHasNoEncoding(), cerrors.DeveloperError, "values", "outer.probe")
	}
}

// TestAnInfraPillarHoldingANonFiniteNumberHalts is the same fault in the infra
// pillar, which the Release writes.
func TestAnInfraPillarHoldingANonFiniteNumberHalts(t *testing.T) {
	t.Parallel()
	err := buildOneNodeIR(t, types.OrderedMap[any]{}, orderedOf("iprobe", math.NaN()), "")
	assertHaltNames(t, err, ErrPillarValueHasNoEncoding(), cerrors.OpsError, "infra", "iprobe")
}

// TestAValuesPillarHoldingAMapWithANonTextKeyHalts: a map whose key is not text
// (a number key read through an alias) has no JSON form either.
func TestAValuesPillarHoldingAMapWithANonTextKeyHalts(t *testing.T) {
	t.Parallel()
	values := orderedOf("probe", []any{map[any]any{1: "a"}})
	err := buildOneNodeIR(t, values, types.OrderedMap[any]{}, "")
	assertHaltNames(t, err, ErrPillarValueHasNoEncoding(), cerrors.DeveloperError, "values", "probe[0]")
}

// deepDefaultComponent declares a values default nested depth maps deep.
func deepDefaultComponent(depth int) string {
	def := "1"
	for i := 0; i < depth; i++ {
		def = "{a: " + def + "}"
	}
	return `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/deep
  version: "1.0.0"
spec:
  schema:
    values:
      probe:
        type: object
        default: ` + def + `
`
}

// TestAPillarWhoseSchemaDefaultNestsTooDeepHalts: a Component's schema default
// nested past what the build reads back would leave the node with a pillar cut
// off at the deep key, so the build halts naming the node, the pillar and the key.
func TestAPillarWhoseSchemaDefaultNestsTooDeepHalts(t *testing.T) {
	t.Parallel()
	err := buildOneNodeIR(t, orderedOf("keep", 1), types.OrderedMap[any]{}, deepDefaultComponent(120))
	assertHaltNames(t, err, ErrPillarValueNestsTooDeep(), cerrors.CatalogError, "values", "probe")
}

// TestAPillarNestedWithinTheBoundBuilds is the control for both conditions: a
// shallow default and finite numbers build.
func TestAPillarNestedWithinTheBoundBuilds(t *testing.T) {
	t.Parallel()
	if err := buildOneNodeIR(t, orderedOf("n", 1.5), types.OrderedMap[any]{}, deepDefaultComponent(20)); err != nil {
		t.Fatalf("a pillar within the bound must build: %v", err)
	}
}
