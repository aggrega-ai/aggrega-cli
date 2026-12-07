// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderctx"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// UnmountedVolumeNames returns the names of the volumes w declares that no
// container of w mounts, in the order the Workload declares them. Init
// containers count as mounting: their mounts are translated alongside the
// long-running containers', so a volume mounted only by an init container is
// wired and is not listed.
//
// It is the one answer to "which declared volumes does nothing mount" for every
// provider that synthesizes a Workload, so two targets reporting the same
// Workload report the same volumes.
func UnmountedVolumeNames(w *types.Workload) []string {
	// Read for membership only and never iterated: the result follows the
	// declared volumes' own order.
	mounted := make(map[string]struct{})
	for _, c := range w.Containers.All() {
		for _, vm := range c.VolumeMounts {
			mounted[vm.Name] = struct{}{}
		}
	}
	for _, c := range w.InitContainers {
		for _, vm := range c.VolumeMounts {
			mounted[vm.Name] = struct{}{}
		}
	}

	var unmounted []string
	for name := range w.Volumes.All() {
		if _, ok := mounted[name]; !ok {
			unmounted = append(unmounted, name)
		}
	}
	return unmounted
}

// UnmountedVolumeDiagnostic builds the warning for a volume the Workload
// declares that no container mounts, named at its authored volumes.<name>
// coordinate. consequence is the clause saying what the target's output then
// carries for the volume, which differs by target and by variant (for example
// "so the named volume is created and nothing uses it"); the sentence around it
// — that no container mounts the volume, and to mount it or remove it — is the
// same on every target.
func UnmountedVolumeDiagnostic(name, consequence string) renderctx.Diagnostic {
	return AuthoredButUnusedDiagnostic("volumes."+name,
		"no container in this workload mounts it, "+consequence+"; mount it from a container, or remove it")
}
