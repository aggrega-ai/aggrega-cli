// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package composecore

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// serviceRestarts reads the restart value each service of a rendered fragment
// carries.
func serviceRestarts(t *testing.T, body []byte) map[string]string {
	t.Helper()
	var frag struct {
		Services map[string]struct {
			Restart string `yaml:"restart"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(body, &frag); err != nil {
		t.Fatalf("read the rendered fragment: %v\n%s", err, body)
	}
	out := make(map[string]string, len(frag.Services))
	for name, svc := range frag.Services {
		out[name] = svc.Restart
	}
	return out
}

// TestInitContainerRestartPolicyOverrideIsReported proves an init container
// authored with a restart policy compose cannot honor is announced once, at the
// init container's authored path, while the rendered service still carries
// restart "no". A policy compose already maps (Never) or an authored empty policy
// is silent. One fault per row.
func TestInitContainerRestartPolicyOverrideIsReported(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		policy     string
		wantReport bool
	}{
		{"Always is overridden and reported", "Always", true},
		{"OnFailure is overridden and reported", "OnFailure", true},
		{"Never is mapped and silent", "Never", false},
		{"an empty policy is silent", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := baseDegradeWorkload()
			w.InitContainers = []types.ContainerSpec{{Name: "prep", Image: "prep:1.0", RestartPolicy: tc.policy}}

			files, diags, err := SynthesizeWorkloadCore(w, nodeCtxFor("api"))
			if err != nil {
				t.Fatalf("synth: %v", err)
			}
			initRestart := ""
			for name, restart := range serviceRestarts(t, files[0].Body) {
				if strings.Contains(name, "prep") {
					initRestart = restart
				}
			}
			if initRestart != "no" {
				t.Fatalf("init service restart = %q, want %q (rendered bytes must not change)", initRestart, "no")
			}

			var reported []string
			for _, d := range diags {
				if d.Code == rendercore.UnsupportedFieldCode && d.SourceRef == "initContainers[0].restartPolicy" {
					reported = append(reported, d.Message)
				}
			}
			if !tc.wantReport {
				if len(reported) != 0 {
					t.Fatalf("restart policy %q reported %d time(s), want none: %v", tc.policy, len(reported), reported)
				}
				return
			}
			if len(reported) != 1 {
				t.Fatalf("restart policy %q reported %d time(s), want exactly 1; diagnostics: %+v", tc.policy, len(reported), diags)
			}
			if !strings.Contains(reported[0], "compose runs the init service once and ignores the policy") {
				t.Errorf("message = %q, want it to say compose runs the init service once and ignores the policy", reported[0])
			}
		})
	}
}
