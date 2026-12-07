// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package composecore_test

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderctx"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/composecore"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/helmcore"
)

// TestUnmountedVolumeParity_ComposeMatchesHelm is the cross-provider guard for
// a declared volume no container mounts: one Workload run through both
// synthesizers reports the same volumes, at the same authored coordinates, in
// the same order, under the same class code. The two targets emit different
// things for such a volume, so only the consequence clause may differ between
// them; which volumes are reported is the one shared answer.
//
// The volumes are declared out of alphabetical order, and their variants emit
// nothing else on either target that a volumes.<name> coordinate would catch.
func TestUnmountedVolumeParity_ComposeMatchesHelm(t *testing.T) {
	t.Parallel()
	w := func() *types.Workload {
		w := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload"}
		w.Containers.Set("main", types.ContainerSpec{Image: "app:1.0"}) // mounts nothing
		w.Volumes.Set("settings", types.VolumeSpec{ConfigMap: &types.ConfigMapVolume{Source: "app-config"}})
		w.Volumes.Set("cache", types.VolumeSpec{Ephemeral: &types.EphemeralVolume{}})
		return w
	}
	nodeCtx := renderer.NodeRenderContext{
		NodeID:       "app",
		BoundaryPath: "default",
		Provenance: renderer.ProvenanceContext{
			CompilerVersion: "test", AggregateName: "test-agg", ReleaseName: "test-rel",
			Environment: "test-env", AggregateVersion: "1.0.0",
		},
	}

	_, composeDiags, err := composecore.SynthesizeWorkloadCore(w(), nodeCtx)
	if err != nil {
		t.Fatalf("compose SynthesizeWorkloadCore: %v", err)
	}
	_, helmDiags, err := helmcore.SynthesizeWorkloadCore(w(), renderer.AttachmentProvidesFromContext(nil), nodeCtx)
	if err != nil {
		t.Fatalf("helm SynthesizeWorkloadCore: %v", err)
	}

	want := []string{"volumes.settings", "volumes.cache"}
	for _, side := range []struct {
		target string
		diags  []renderctx.Diagnostic
	}{{"compose", composeDiags}, {"helm", helmDiags}} {
		if len(side.diags) != len(want) {
			t.Fatalf("%s reported %d diagnostics, want %d: %+v", side.target, len(side.diags), len(want), side.diags)
		}
		for i, d := range side.diags {
			if d.SourceRef != want[i] || d.Code != rendercore.UnsupportedFieldCode {
				t.Errorf("%s diagnostic %d = (%q, %q), want (%q, %q)",
					side.target, i, d.SourceRef, d.Code, want[i], rendercore.UnsupportedFieldCode)
			}
		}
	}
}
