// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package signing

import (
	"fmt"

	"github.com/sigstore/sigstore-go/pkg/root"

	"github.com/aggrega-ai/aggrega-cli/pkg/egress/livetrust"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TrustedMaterialFromRootPath loads a pinned Sigstore trust-root bundle
// from a filesystem path and returns it as a TrustedMaterial usable as a
// keyless verification anchor — fully offline, no network. This is the
// air-gapped seam: an operator distributes the public-good (or an
// enterprise) trust root as a file, pins it per-registry or via
// --trusted-root, and verification anchors in it without ever contacting
// a TUF repository.
//
// Returns a wrapped ErrTrustRootLoad when the file is missing, malformed,
// or rejected by the trust-root parser.
func TrustedMaterialFromRootPath(path string) (root.TrustedMaterial, error) {
	tr, err := root.NewTrustedRootFromPath(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrTrustRootLoad(), path, err)
	}
	return tr, nil
}

// VerifyKeylessLive verifies a keyless bundle against the real public-good
// Sigstore trust root, fetched and cached via TUF from the embedded anchor.
// It is the entry the live end-to-end test (cmd/aggrega, build tag live_e2e)
// uses to reach that root from another package.
//
// Pull-time verification does not call it: it runs VerifyKeylessBundle
// through pkg/pullverify against the root it resolves for the registry, and
// a build never verifies signatures. The verification logic is the same as
// VerifyKeylessBundle; only the trust anchor differs, here the live root
// instead of a pinned file or an in-memory test root. Because the TUF fetch is
// a network operation, no offline unit test exercises this path; its
// correctness against the real Sigstore is provable only against live
// TUF, Fulcio and Rekor. Offline callers pin a trust root via
// TrustedMaterialFromRootPath and use VerifyKeylessBundle instead.
//
// The live root is fetched through the network-egress gate, so an offline
// resolved configuration refuses with ErrOfflineEgress before any dial rather
// than attempting a live TUF fetch.
func VerifyKeylessLive(cfg workspaceconfig.Config, bundleBytes []byte, identities []TrustedIdentity, artifactDigest string) (KeylessIdentity, error) {
	live, err := livetrust.TrustedRoot(cfg)
	if err != nil {
		return KeylessIdentity{}, err
	}
	return VerifyKeylessBundle(bundleBytes, live, identities, artifactDigest)
}
