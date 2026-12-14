// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package oci_test

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/digest"
	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
)

// TestAMissingSignatureBundleIsNamedMissing holds that a recorded signature whose
// bundle is not in the cache is refused as the bundle-digest condition and also as
// a missing file, and so is distinct from a bundle that is present and does not hash to its digest.
func TestAMissingSignatureBundleIsNamedMissing(t *testing.T) {
	t.Parallel()
	_, err := oci.HoldRecordedSignature(t.TempDir(), ".aggrega/cache",
		oci.RecordedBundle{Digest: digest.ContentDigest([]byte("never cached"))}, oci.NoManifestRead())
	if !errors.Is(err, oci.ErrSignatureBundleDigestMismatch()) {
		t.Errorf("a missing bundle must still be the bundle-digest condition; got %v", err)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing bundle must wrap fs.ErrNotExist; got %v", err)
	}
}
