// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import (
	"slices"
	"strings"
	"testing"

	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestUnmountedVolumeNamesFollowAuthorOrder proves the shared predicate lists
// exactly the declared volumes no container mounts, in the order the Workload
// declares them. The volumes are declared out of alphabetical order, so a sorted
// answer fails; the volume between them is mounted only by an init container, so
// a predicate that counted the long-running containers alone would list it.
func TestUnmountedVolumeNamesFollowAuthorOrder(t *testing.T) {
	t.Parallel()
	w := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload"}
	w.Containers.Set("main", types.ContainerSpec{Image: "app:1.0"}) // mounts nothing
	seed := types.ContainerSpec{Name: "seed", Image: "seeder:1.0"}
	seed.VolumeMounts = []types.VolumeMount{{Name: "seeded", Path: "/seed"}}
	w.InitContainers = []types.ContainerSpec{seed}
	w.Volumes.Set("zeta", types.VolumeSpec{Persistent: &types.PersistentVolume{Size: "1Gi"}})
	w.Volumes.Set("seeded", types.VolumeSpec{Ephemeral: &types.EphemeralVolume{}})
	w.Volumes.Set("alpha", types.VolumeSpec{ConfigMap: &types.ConfigMapVolume{Source: "app-config"}})

	got := UnmountedVolumeNames(w)
	want := []string{"zeta", "alpha"}
	if !slices.Equal(got, want) {
		t.Fatalf("UnmountedVolumeNames = %q, want %q", got, want)
	}
}

// TestAuthoredButUnusedDiagnosticDoesNotBlameTheTarget proves the constructor
// for an authored-but-unused field states the observation about the authored
// document — the field and why nothing uses it — and not a limitation of the
// target, while carrying the class code so the one suppress filter still covers
// it. The sentence names no target at all: the location the host reports it at
// already names the provider, so a target clause would name it twice on one line.
func TestAuthoredButUnusedDiagnosticDoesNotBlameTheTarget(t *testing.T) {
	t.Parallel()
	const field = "volumes.data"
	const reason = "no container in this workload mounts it"

	d := AuthoredButUnusedDiagnostic(field, reason)

	if !strings.Contains(d.Message, field) {
		t.Errorf("message does not name the field: %q", d.Message)
	}
	if !strings.Contains(d.Message, reason) {
		t.Errorf("message does not carry the reason clause: %q", d.Message)
	}
	if strings.Contains(d.Message, "does not fully support") {
		t.Errorf("message frames the observation as a target limitation: %q", d.Message)
	}
	if strings.Contains(d.Message, `target "`) {
		t.Errorf("message names a target the reported location already names: %q", d.Message)
	}
	if d.Code != UnsupportedFieldCode {
		t.Errorf("code = %q, want %q", d.Code, UnsupportedFieldCode)
	}
	if d.Severity != abi.SeverityWarn {
		t.Errorf("severity = %q, want warn", d.Severity)
	}
	if d.SourceRef != "" {
		t.Errorf("source ref = %q, want none: the host names the field in the message only", d.SourceRef)
	}
}
