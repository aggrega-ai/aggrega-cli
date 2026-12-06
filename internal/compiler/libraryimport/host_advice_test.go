// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package libraryimport

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// hostImportRemedy is the remedy every raise site of the host-bearing import
// condition offers; the registered sentence states the condition only.
const hostImportRemedy = "reference the library by bare-name identity"

// TestHostInLibraryImport_RemedyIsAtTheRaiseSite proves the remedy reaches the
// author from the arm that raises the condition, and that the registered
// sentence no longer carries it.
func TestHostInLibraryImport_RemedyIsAtTheRaiseSite(t *testing.T) {
	t.Parallel()
	if sentence := ErrHostInLibraryImport().Error(); strings.Contains(sentence, hostImportRemedy) {
		t.Errorf("the registered sentence %q still carries the remedy", sentence)
	}
	_, mappingErr := Mapping("oci://hub/Helpers:1.0.0#/mappings/Core", nil, nil)
	_, artifactErr := Artifact("oci://hub/SharedCRDs:1.0.0#/artifacts/WidgetCRD", map[string]types.ArtifactLibrary{})
	for name, err := range map[string]error{"mapping": mappingErr, "artifact": artifactErr} {
		if err == nil || !strings.Contains(err.Error(), hostImportRemedy) {
			t.Errorf("%s raise = %v; want it to carry %q", name, err, hostImportRemedy)
		}
	}
}
