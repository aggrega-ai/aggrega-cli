// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package helmcore

import (
	"strings"
	"testing"

	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestHelmReportsAVolumeNoContainerMounts proves the helm synthesis reports each
// declared volume no container mounts, at its authored volumes.<name>
// coordinate, in the order the Workload declares the volumes, under the class
// code the one suppress filter matches — and reports nothing once a container
// mounts them. The volumes are declared out of alphabetical order, so a sorted
// report fails.
func TestHelmReportsAVolumeNoContainerMounts(t *testing.T) {
	t.Parallel()
	declare := func(w *types.Workload) {
		w.Volumes.Set("settings", types.VolumeSpec{ConfigMap: &types.ConfigMapVolume{Source: "app-config"}})
		w.Volumes.Set("data", types.VolumeSpec{Persistent: &types.PersistentVolume{Size: "1Gi"}})
	}

	t.Run("nothing mounts either volume", func(t *testing.T) {
		t.Parallel()
		w := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload"}
		w.Containers.Set("main", types.ContainerSpec{Image: "app:1.0"}) // mounts neither
		declare(w)

		_, diags, err := SynthesizeWorkloadCore(w, renderer.AttachmentProvidesFromContext(nil), nodeCtxFor("api"))
		if err != nil {
			t.Fatalf("SynthesizeWorkloadCore: %v", err)
		}
		want := []string{"volumes.settings", "volumes.data"}
		if len(diags) != len(want) {
			t.Fatalf("got %d diagnostics, want %d: %+v", len(diags), len(want), diags)
		}
		for i, d := range diags {
			if d.SourceRef != want[i] {
				t.Errorf("diagnostic %d source ref = %q, want %q", i, d.SourceRef, want[i])
			}
			if d.Code != rendercore.UnsupportedFieldCode {
				t.Errorf("diagnostic %d code = %q, want %q", i, d.Code, rendercore.UnsupportedFieldCode)
			}
			if d.Severity != abi.SeverityWarn {
				t.Errorf("diagnostic %d severity = %q, want warn", i, d.Severity)
			}
			if !strings.Contains(d.Message, want[i]) {
				t.Errorf("diagnostic %d does not name the volume: %q", i, d.Message)
			}
		}
	})

	t.Run("a container mounts both volumes", func(t *testing.T) {
		t.Parallel()
		w := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload"}
		c := types.ContainerSpec{Image: "app:1.0"}
		c.VolumeMounts = []types.VolumeMount{
			{Name: "settings", Path: "/etc/app"},
			{Name: "data", Path: "/var/data"},
		}
		w.Containers.Set("main", c)
		declare(w)

		_, diags, err := SynthesizeWorkloadCore(w, renderer.AttachmentProvidesFromContext(nil), nodeCtxFor("api"))
		if err != nil {
			t.Fatalf("SynthesizeWorkloadCore: %v", err)
		}
		if len(diags) != 0 {
			t.Fatalf("mounted volumes produced %d diagnostics: %+v", len(diags), diags)
		}
	})
}
