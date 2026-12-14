// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAReleaseAttachmentStaysExplicitBesideAnInjectedAnnotationOfItsName builds
// the Release component's feature tier for an attachment the author wrote under
// the name `k`, beside the provenance entry an annotation-transform plugin's
// injection of an annotation named `k` leaves: the plugin's URI and no
// annotation key, because the expansion has not written one for it.
//
// INVARIANT: an attachment is read as annotation-driven only where the
// expansion recorded the annotation that drove it; an injection's entry alone
// leaves an authored attachment explicit.
// CONSEQUENCE: were this to fail, a plugin injecting an annotation that shares
// an authored attachment's name would relabel what the author wrote as derived
// from an annotation, in the node's origin and on every leaf.
func TestAReleaseAttachmentStaysExplicitBesideAnInjectedAnnotationOfItsName(t *testing.T) {
	t.Parallel()
	const plugin = "oci://example/plugin/governance/tagger:1.0.0"
	scalar := "v"
	cases := []struct {
		name        string
		bound       bool
		record      resolver.AnnotationProvenance
		wantOrigin  types.AttachmentOrigin
		wantKey     string
		wantLeafSid string
	}{
		{name: "injection alone, no binding for the name", record: resolver.AnnotationProvenance{InjectedByPlugin: plugin},
			wantOrigin: types.OriginExplicit},
		{name: "injection alone, with a binding for the name", bound: true, record: resolver.AnnotationProvenance{InjectedByPlugin: plugin},
			wantOrigin: types.OriginExplicit},
		{name: "control: the expansion recorded the key", bound: true,
			record:     resolver.AnnotationProvenance{InjectedByPlugin: plugin, AnnotationKey: "k", AnnotationSource: "release.yaml:annotations.k"},
			wantOrigin: types.OriginAnnotation, wantKey: "k", wantLeafSid: "release"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			apiNode := &topology.TopologyNode{InstanceID: "api", BoundaryPath: "prod"}
			nodes := types.OrderedMap[*topology.TopologyNode]{}
			nodes.Set("api", apiNode)
			topoResult := &topology.TopologyResult{Nodes: nodes}

			comp := types.BoundaryComponent{}
			if tc.bound {
				comp.Annotations.Set("k", &types.AnnotationValue{Scalar: &scalar})
			}
			comp.Features.Set("k", types.BoundaryFeature{Type: "core/rewrite-host:1.0.0", Infra: valuesMap("x", "y")})
			prod := types.Boundary{}
			prod.Components.Set("api", comp)
			release := &types.Release{}
			release.Spec.Boundaries.Set("prod", prod)

			resolveResult := &resolver.ResolveResult{
				Aggregate: &types.Aggregate{Metadata: types.AggregateMetadata{Name: "test"}},
				Release:   release,
				AnnotationProvenance: map[string]resolver.AnnotationProvenance{
					resolver.AnnotationProvenanceKey("prod", "api", "k"): tc.record,
				},
			}
			result, err := collectNodeFeatures("api", apiNode, topoResult, resolveResult, featureCatalog())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			f, ok := result.Features.Get("k")
			if !ok {
				t.Fatalf("the attachment is missing from the IR features")
			}
			if f.Origin != tc.wantOrigin || f.AnnotationKey != tc.wantKey {
				t.Errorf("origin %q, annotation key %q; want %q, %q", f.Origin, f.AnnotationKey, tc.wantOrigin, tc.wantKey)
			}
			leaf, ok := f.InfraProvenance.Get("x")
			if !ok {
				t.Fatalf("the infra leaf carries no provenance")
			}
			if leaf.Origin != tc.wantOrigin || leaf.Side != tc.wantLeafSid || leaf.AnnotationKey != tc.wantKey {
				t.Errorf("leaf {%q, %q, key %q}; want {%q, %q, key %q}", leaf.Origin, leaf.Side, leaf.AnnotationKey, tc.wantOrigin, tc.wantLeafSid, tc.wantKey)
			}
		})
	}
}
