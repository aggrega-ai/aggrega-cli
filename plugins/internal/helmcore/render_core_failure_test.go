// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package helmcore_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/helmcore"
)

// TestHelmRenderFailureLeadsWithItsCondition proves that a chart that cannot
// render, either because its values are refused or because a template fails,
// halts under the condition a plugin raises for a failure no declared kind
// names, locates the failure at the node, and still carries the chart's own
// error text in the message.
func TestHelmRenderFailureLeadsWithItsCondition(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		values    map[string]any
		wantStep  string
		wantChart string
	}{
		{
			name:      "a template that fails",
			values:    map[string]any{},
			wantStep:  "the chart's templates",
			wantChart: "chart-says-no",
		},
		{
			name:      "values the chart's schema refuses",
			values:    map[string]any{"replicas": 0},
			wantStep:  "the chart's values",
			wantChart: "replicas",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{
				"Chart.yaml":  "apiVersion: v2\nname: failing\nversion: 0.1.0\n",
				"values.yaml": "replicas: 1\n",
			}
			if tc.wantChart == "replicas" {
				files["values.schema.json"] = `{"type":"object","properties":{"replicas":{"type":"integer","minimum":1}}}`
				files["templates/cm.yaml"] = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\n"
			} else {
				files["templates/cm.yaml"] = `{{ fail "chart-says-no" }}`
			}
			_, err := helmcore.RenderLoadedChart(context.Background(), chartFromFiles(t, files), tc.values,
				nodeCtx("store", "testdata/none"), helmcore.NewHermeticValuesValidator(forbidFetch(t)))
			if err == nil {
				t.Fatal("a failing chart rendered without error")
			}
			if !errors.Is(err, plugincondition.ErrPluginFailureUnclassified()) {
				t.Fatalf("failure does not carry the unclassified-failure condition: %T", err)
			}
			var ce *cerrors.CompilerError
			if !errors.As(err, &ce) {
				t.Fatalf("failure is not a compiler error: %T", err)
			}
			if got := ce.Source().Instance; got != "store" {
				t.Errorf("failure located at instance %q, want the node %q", got, "store")
			}
			msg := ce.Message()
			if !strings.Contains(msg, tc.wantStep) {
				t.Errorf("message does not name the failing step %q: %q", tc.wantStep, msg)
			}
			if !strings.Contains(msg, tc.wantChart) {
				t.Errorf("message does not carry the chart's own error %q: %q", tc.wantChart, msg)
			}
		})
	}
}
