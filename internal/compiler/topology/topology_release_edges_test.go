// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// rootLevelReleaseConfiguringAnEdge writes a component's per-edge infra at the
// root of the Release's spec, with no boundary around it, which is the shape a
// loader folds into a synthesized boundary at birth.
const rootLevelReleaseConfiguringAnEdge = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: root-level
spec:
  components:
    api:
      uses:
        databases:
          main:
            infra:
              storage_class: fast
    db: {}
`

// TestTopologyBuildSeesReleaseEdgesFromARootLevelAuthoredRelease proves that a
// Release authored with its components at the root reaches the build's Release
// edge pass: the entry configures the Aggregate's edge, so the edge carries the
// infra the Release wrote. The build's Release input is the normalized type, so
// the document that the pass would read as declaring no components cannot be
// handed to it.
func TestTopologyBuildSeesReleaseEdgesFromARootLevelAuthoredRelease(t *testing.T) {
	t.Parallel()

	raw := propgen.MustRelease(t, rootLevelReleaseConfiguringAnEdge)
	if raw.Spec.Components.Len() == 0 || raw.Spec.Boundaries.Len() != 0 {
		t.Fatalf("the fixture must author its components at the root; got %d root components, %d boundaries",
			raw.Spec.Components.Len(), raw.Spec.Boundaries.Len())
	}
	normalized := types.NormalizeRelease(raw)
	boundaryInfra, _, routedInfra := resolver.WireBoundaryContexts(normalized)

	result, err := Build(BuildConfig{
		ResolveResult: &resolver.ResolveResult{
			Aggregate:            propgen.MustAggregate(t, flatAggregate),
			ReleasePath:          "release.yaml",
			BoundaryInfra:        boundaryInfra,
			RoutedAggregateInfra: routedInfra,
		},
		Release:       normalized,
		CatalogLookup: bindingCatalog(t),
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	e := findEdge(result.Edges, "api", "databases", "main")
	if e == nil {
		t.Fatalf("the Aggregate's edge is missing; got %+v", result.Edges)
	}
	if got, ok := e.Infra.Get("storage_class"); !ok || got != "fast" {
		t.Fatalf("the Release's root-level entry must configure the edge; infra = %+v", e.Infra)
	}
}
