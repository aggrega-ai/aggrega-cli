// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// boundaryMarker is the spelling the compiler's own dispatch keys a boundary-scope
// attachment under; no author-facing text carries it.
const boundaryMarker = "<boundary-fr>"

const (
	ignoredKey     = "aggrega.ai/not-honoured-by-anything"
	wantAttachment = `attachment "bridge" at boundary "cluster"`
)

// TestBoundaryAttachmentDiagnosticsNeverPrintTheDispatchMarker renders a Feature
// attached to a boundary and reads every line its advisory and its input-kind
// refusal show an author: each names the attachment by the instance and boundary
// path the author wrote, and none carries the dispatch marker.
func TestBoundaryAttachmentDiagnosticsNeverPrintTheDispatchMarker(t *testing.T) {
	t.Parallel()

	t.Run("the ignored-annotation advisory", func(t *testing.T) {
		t.Parallel()
		input, lookup := boundaryScopeHelmBridgeRender(t, "")
		annotateBoundaryWithIgnoredKey(&input)

		result, err := renderer.RenderAll(context.Background(), input, lookup, helmOrComposeFactory(t))
		if err != nil {
			t.Fatalf("RenderAll: %v", err)
		}
		var lines []string
		for _, d := range result.Diagnostics {
			lines = append(lines, rendercore.RenderDiagnosticText(d))
		}
		var ignored []string
		for _, line := range lines {
			if strings.Contains(line, ignoredKey) {
				ignored = append(ignored, line)
			}
		}
		if len(ignored) != 1 {
			t.Fatalf("want one advisory about %s, got %d in %q", ignoredKey, len(ignored), lines)
		}
		if !strings.Contains(ignored[0], wantAttachment) {
			t.Errorf("the advisory does not name the attachment as %s\ngot: %s", wantAttachment, ignored[0])
		}
		for _, line := range lines {
			if strings.Contains(line, boundaryMarker) {
				t.Errorf("an advisory line carries the dispatch marker\ngot: %s", line)
			}
		}
	})

	t.Run("the input-kind refusal", func(t *testing.T) {
		t.Parallel()
		input, lookup := boundaryScopeHelmBridgeRender(t, "")
		inner := lookup.FeatureRecipe
		lookup.FeatureRecipe = func(scope, featureType string) (*types.FeatureRecipe, bool) {
			fr, ok := inner(scope, featureType)
			if !ok {
				return nil, false
			}
			refused := *fr
			// The helm-chart target renders a chart it is handed and claims no
			// artifacts-only input, so an attachment declaring only artifacts is
			// refused at the gate.
			refused.Spec.Capability = "helm-chart"
			refused.Spec.Source = ""
			refused.Spec.Artifacts.Set("policy.yaml", types.ArtifactEntry{})
			return &refused, true
		}

		_, err := renderer.RenderAll(context.Background(), input, lookup, helmOrComposeFactory(t))
		if err == nil {
			t.Fatal("the render completed; want the input-kind refusal for an artifacts-only attachment on a target that does not claim that kind")
		}
		if !errors.Is(err, renderer.ErrUnsupportedInputKind()) {
			t.Fatalf("want the input-kind refusal, got: %v", err)
		}
		chain := cerrors.CauseChain(err)
		if strings.Contains(chain, boundaryMarker) {
			t.Errorf("the refusal carries the dispatch marker\ngot: %s", chain)
		}
		if !strings.Contains(chain, wantAttachment) {
			t.Errorf("the refusal does not name the attachment as %s\ngot: %s", wantAttachment, chain)
		}
	})
}

// annotateBoundaryWithIgnoredKey authors one platform annotation on the boundary
// and gives every provider a support claim that covers a different key, so the advisory
// about an annotation no target acts on is raised for the attachment's render.
func annotateBoundaryWithIgnoredKey(input *renderer.RendererInput) {
	value := "x"
	var authored types.OrderedMap[string]
	authored.Set(ignoredKey, value)
	input.ResolveResult.BoundaryAnnotations = map[string]types.OrderedMap[string]{"cluster": authored}
	claim := types.WellKnownAnnotation{Key: "aggrega.ai/some-other-key", Scope: []string{types.WellKnownAnnotationScopeBoundary}}
	input.CatalogLookup.ProviderPlugin = func(string) (types.Plugin, bool, error) {
		return types.Plugin{Spec: types.PluginSpec{
			Provider: types.PluginProvider{WellKnownAnnotations: []types.WellKnownAnnotation{claim}},
		}}, true, nil
	}
}
