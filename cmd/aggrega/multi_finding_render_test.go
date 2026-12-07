// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
	"go.yaml.in/yaml/v3"
)

// TestSeveralPillarKeysAndScopesRenderEachOnce renders a refusal naming several
// unknown pillar keys, and one naming several unclaimed scopes, through the
// command line's diagnostic rendering and reads that each offender appears once.
func TestSeveralPillarKeysAndScopesRenderEachOnce(t *testing.T) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte("alpha: {}\nbeta: {}\ngamma: {}\n"), &doc); err != nil {
		t.Fatalf("parse the schema block: %v", err)
	}
	err := validator.ValidateSchemaPillars("Feature", "core/x", "x.yaml", "", doc.Content[0], nil)
	out := formatCompilerError(err)
	for _, key := range []string{"alpha", "beta", "gamma"} {
		if n := strings.Count(out, "rename \""+key+"\""); n != 1 {
			t.Errorf("pillar key %q is stated %d times, want once:\n%s", key, n, out)
		}
	}

	p := types.Plugin{
		Metadata: types.PluginMetadata{Name: "probe", PluginType: "provider"},
		Spec: types.PluginSpec{Provider: types.PluginProvider{
			WellKnownAnnotations: []types.WellKnownAnnotation{
				{Key: "aggrega.ai/one", Scope: []string{types.WellKnownAnnotationScopeSourced}},
				{Key: "aggrega.ai/two", Scope: []string{types.WellKnownAnnotationScopeSynthesized}},
			},
		}},
	}
	out = formatCompilerError(types.WellKnownAnnotationScopeRefusal(types.ValidateWellKnownAnnotationScopes(p), "plugin.yaml"))
	for _, key := range []string{"aggrega.ai/one", "aggrega.ai/two"} {
		if n := strings.Count(out, "annotation \""+key+"\""); n != 1 {
			t.Errorf("annotation %q is stated %d times, want once:\n%s", key, n, out)
		}
	}
}
