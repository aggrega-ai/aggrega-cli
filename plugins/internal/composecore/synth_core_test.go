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

// TestHyphenatedVolumeKeyDerivesItsNamedVolume builds a Workload whose volume
// key carries a hyphen through the compose synthesis and asserts the named
// volume the fragment declares and the source the mount reads. The derived
// name is written out: the node, the doubled-hyphen separator, then the key as
// authored. The key's single hyphen is kept because a letter follows it, and
// the separator is never a single hyphen.
func TestHyphenatedVolumeKeyDerivesItsNamedVolume(t *testing.T) {
	t.Parallel()
	w := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload"}
	c := types.ContainerSpec{Image: "app:1.0"}
	c.Ports.Set("web", types.PortSpec{Port: 8080})
	c.VolumeMounts = []types.VolumeMount{{Name: "model-cache", Path: "/data"}}
	w.Containers.Set("main", c)
	w.Volumes.Set("model-cache", types.VolumeSpec{Persistent: &types.PersistentVolume{Size: "1Gi"}})
	svc := types.ServiceSpec{Type: "ClusterIP"}
	svc.Ports.Set("web", 8080)
	w.Services.Set("api", svc)

	files, _, err := SynthesizeWorkloadCore(w, nodeCtxFor("tgi"))
	if err != nil {
		t.Fatalf("synth: %v", err)
	}
	var frag ComposeFile
	if err := yaml.Unmarshal(files[0].Body, &frag); err != nil {
		t.Fatalf("parse fragment: %v", err)
	}
	const want = "tgi--model-cache"
	if _, ok := frag.Volumes[want]; !ok || len(frag.Volumes) != 1 {
		t.Errorf("declared volumes = %v, want exactly %q", frag.Volumes, want)
	}
	mounts := frag.Services["tgi"].Volumes
	if len(mounts) != 1 || mounts[0].Source != want || mounts[0].Target != "/data" {
		t.Errorf("main service mounts = %+v, want one from %q to /data", mounts, want)
	}
}
