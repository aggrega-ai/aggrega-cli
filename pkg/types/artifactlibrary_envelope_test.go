// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types_test

import (
	"testing"

	schemas "github.com/aggrega-ai/aggrega-schemas"
)

// artifactLibraryWithBundleKey returns an ArtifactLibrary whose single bundle
// is keyed key and carries one valid file, so the key is the only fault.
func artifactLibraryWithBundleKey(key string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: ArtifactLibrary
metadata:
  name: BundleKeys
  version: 1.0.0
spec:
  artifacts:
    ` + key + `:
      widget.yaml: "kind: ConfigMap"
`
}

// TestArtifactLibraryEnvelopeKeyPattern verifies the propertyNames pattern on
// spec.artifacts (^[A-Z][A-Za-z0-9]*$). Each case carries one key, so a
// rejection or acceptance is attributable to that key alone.
func TestArtifactLibraryEnvelopeKeyPattern(t *testing.T) {
	t.Parallel()
	v := compileEnvelopeValidator(t, schemas.ArtifactLibraryV1beta1)

	cases := []struct {
		key     string
		wantErr bool
	}{
		{key: "lower", wantErr: true},
		{key: "1Bad", wantErr: true},
		{key: "Web2", wantErr: false},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			t.Parallel()
			rpt, err := v.Validate(yamlToInstance(t, artifactLibraryWithBundleKey(tc.key)), nil)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if tc.wantErr && len(rpt.Findings) == 0 {
				t.Fatalf("key %q: expected envelope rejection; got no findings", tc.key)
			}
			if !tc.wantErr && len(rpt.Findings) != 0 {
				t.Fatalf("key %q: expected envelope acceptance; got %d findings", tc.key, len(rpt.Findings))
			}
		})
	}
}
