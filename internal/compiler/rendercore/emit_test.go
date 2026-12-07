// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import "testing"

func TestEmitOriginIsArtifact(t *testing.T) {
	t.Parallel()
	for o := EmitOriginSource; o <= EmitOriginPipeline; o++ {
		want := o == EmitOriginArtifactsInline || o == EmitOriginArtifactsImport
		if got := o.IsArtifact(); got != want {
			t.Errorf("EmitOrigin(%s).IsArtifact() = %v, want %v", o, got, want)
		}
	}
}
