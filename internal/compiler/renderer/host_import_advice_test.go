// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestHostInLibraryImport_RemedyReachesEveryRendererRaiseSite proves each arm
// of the renderer that raises the host-bearing import condition tells the author
// to reference the library by bare-name identity, and that the registered
// sentence states only the condition.
func TestHostInLibraryImport_RemedyReachesEveryRendererRaiseSite(t *testing.T) {
	t.Parallel()
	const remedy = "reference the library by bare-name identity"
	if sentence := ErrHostInLibraryImport().Error(); strings.Contains(sentence, remedy) {
		t.Errorf("the registered sentence %q still carries the remedy", sentence)
	}

	_, mappingErr := resolveValuesMappingText(types.ValuesMapping{Import: "oci://hub/lib@1#/mappings/X"}, "n", "Recipe", nil)
	_, workloadErr := resolveWorkloadText(types.WorkloadTemplate{Import: "oci://hub/lib@1#/workloads/X"}, "n", nil)
	_, recursiveWorkloadErr := resolveWorkloadLibraryImport("oci://hub/lib@1#/workloads/X", nil, nil)
	tmplCtx, state, nodeCtx := newArtifactsCtx()
	resetArtifacts(state)
	state.Recipe.Spec.Artifacts.Set("slot", types.ArtifactEntry{Import: "oci://hub/SharedCRDs#/artifacts/WidgetCRD"})
	_, artifactErr := buildArtifactsProjection(nil, tmplCtx, state, nodeCtx, "{{", "}}")

	for name, err := range map[string]error{
		"valuesMapping $import":      mappingErr,
		"workload $import":           workloadErr,
		"workload library recursion": recursiveWorkloadErr,
		"artifacts $import":          artifactErr,
	} {
		if err == nil || !strings.Contains(err.Error(), remedy) {
			t.Errorf("%s raise = %v; want it to carry %q", name, err, remedy)
		}
	}
}
