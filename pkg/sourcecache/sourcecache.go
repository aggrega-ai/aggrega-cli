// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package sourcecache owns the build-time read-and-extract pipeline
// for source artifacts pinned in the lockfile. The package looks up
// a `source_artifacts:` entry by its location terms
// {kind, url, chart, module_subdir} (url is the authored
// identity URL; chart names the chart within a repo-root helm source and
// module_subdir the directory within a git-sourced repository, each empty
// for the kinds it does not apply to) together with what the author wrote to
// select a version — the declared `ref:` where there is one, the declared
// `version:` otherwise, so a source declared at a git tag is found in a record
// that pins the commit that tag resolved to —
// verifies the full SHA-256 of the cached archive against both the
// lockfile entry's digest and the cache slot's metadata.yaml
// digest, rebuilds the archive's tree under the `extracted/`
// subdirectory from the archive, and returns the absolute path of
// that tree for engines to consume.
//
// The package is the build-time complement to pkg/sourceresolver
// (the lock-time pull pipeline). The orchestrator at render time
// calls LookupAndExtract before dispatching to the engine. The
// returned path is the raw extracted-archive root; the consumer
// locates its own artifact within it — a Helm chart, for instance,
// untars under a single <chartname>/ directory, so the helm engine
// descends to the directory holding Chart.yaml before loader.Load.
//
// Two properties of that gate are easy to misread from the cache
// layout. The digest fragment embedded in a slot's path is
// namespacing only and is never what the gate compares: it keeps the
// same {kind, url, version} re-tagged at different content in
// distinct slots, and a full SHA-256 over the archive bytes is what
// actually decides. And because the extracted tree is rebuilt from the
// archive on every read, a hand-edit made in it is silently discarded
// on the next build, while a hand-edit to the archive itself is caught
// and refuses the build — so a local change that appears to work is a
// change that will not survive, and the two cases fail in opposite
// ways.
//
// A source of an OCI module kind is laid out by the row its kind carries
// ([sourcekind.OCIArtifactOf]): a compiled template as a directory holding only its
// one document, a module package as the tree of its files, rooted at `module_subdir`
// where the row takes one.
//
// The package re-exports the four fetch-error sentinels from pkg/oci
// so consumers can errors.Is against either name without importing
// pkg/oci directly.
package sourcecache

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/aggrega-ai/aggrega-cli/pkg/digest"
	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
	"github.com/aggrega-ai/aggrega-cli/pkg/readscope"
	"github.com/aggrega-ai/aggrega-cli/pkg/sourcekind"
	"github.com/aggrega-ai/aggrega-cli/pkg/sourceresolver/cacheslot"
	"github.com/aggrega-ai/aggrega-cli/pkg/sourceresolver/metadata"
	"github.com/aggrega-ai/aggrega-cli/pkg/writescope"
)

// kindExpectsManifest reports whether a source kind is OCI-distributed
// ([sourcekind.OCIDistributed]) and therefore persists an OCI manifest beside
// its cached artifact. Only such a kind's slot is held to manifest authority: a
// manifest-less slot for an OCI kind is an incomplete cache entry and reads as a
// miss. A non-OCI source (an HTTPS chart, a git module) has no manifest by
// construction and stays on content-pin authority.
func kindExpectsManifest(kind string) bool {
	return sourcekind.OCIDistributed(kind)
}

// ErrFetchNotFound re-exports the canonical fetch-error identity declared in
// pkg/oci. It yields that identity itself rather than a second one carrying the
// same text, so errors.Is against either name matches the same wrapped chain,
// and it registers no message of its own: the message is declared once, beside
// the canonical declaration.
func ErrFetchNotFound() error { return oci.ErrFetchNotFound() }

// ErrFetchIntegrity re-exports the canonical fetch-error identity declared in
// pkg/oci, on the same terms as ErrFetchNotFound above.
func ErrFetchIntegrity() error { return oci.ErrFetchIntegrity() }

// LookupVerified finds the lockfile row for the artifact the caller names and
// verifies the cached archive against it exactly as [LookupAndExtract] does, but
// extracts nothing: it returns the row when the cache holds an archive that
// agrees with it. The errors are LookupAndExtract's: ErrFetchNotFound where the
// lockfile has no row or the cache holds no complete slot, ErrFetchIntegrity where
// the archive disagrees with its pins.
func LookupVerified(lf *lockfile.Lockfile, kind, url, chart, moduleSubdir, version, ref, workspaceRoot, cacheDir string) (*lockfile.SourceArtifact, error) {
	entry, _, _, err := verifiedSlot(lf, kind, url, chart, moduleSubdir, version, ref, workspaceRoot, cacheDir)
	return entry, err
}

// verifiedSlot is the find-and-verify half both readers share: it returns the
// row, the slot directory and the archive bytes once every pin agrees.
func verifiedSlot(lf *lockfile.Lockfile, kind, url, chart, moduleSubdir, version, ref, workspaceRoot, cacheDir string) (*lockfile.SourceArtifact, string, []byte, error) {
	if lf == nil {
		return nil, "", nil, fmt.Errorf("sourcecache: lockfile is nil: %w", ErrFetchNotFound())
	}
	entry, found := lf.FindSourceArtifact(kind, url, chart, moduleSubdir, version, ref)
	if !found {
		// The reference is named only where the source declares one, so the line
		// reports the terms the lookup actually used rather than an empty field the
		// reader would have to know to ignore.
		refPart := ""
		if ref != "" {
			refPart = fmt.Sprintf(" ref=%s", ref)
		}
		return nil, "", nil, fmt.Errorf("no lockfile entry for kind=%s url=%s chart=%s module_subdir=%s version=%s%s: %w",
			kind, url, chart, moduleSubdir, version, refPart, ErrFetchNotFound())
	}
	// The slot is addressed by the version the row PINS, never by the one the
	// document authored. Acquisition wrote the slot under whatever it resolved to,
	// so the resolved value is the only one that addresses it — the two are the
	// same string for a kind that pins the authored version verbatim, which is why
	// reading the authored one worked for as long as those were the only sources a
	// build could reach.
	slot, err := SlotPath(workspaceRoot, cacheDir, kind, url, chart, moduleSubdir, entry.PinnedVersion, entry.Digest)
	if err != nil {
		return nil, "", nil, err
	}
	blobPath := filepath.Join(slot, cacheslot.BlobFile)
	// Every file the slot holds is judged before any is read, against the root the
	// slot's write was held to: one leading through a link out of it is refused with
	// the read hold's condition, naming the link, and nothing is read at all.
	heldTo := writescope.RootForCache(workspaceRoot, cacheDir)
	for _, name := range []string{cacheslot.BlobFile, "metadata.yaml", cacheslot.ManifestFile} {
		if err := readscope.CheckCacheRead(heldTo, filepath.Join(slot, name)); err != nil {
			return nil, "", nil, err
		}
	}
	blobBytes, err := os.ReadFile(blobPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", nil, fmt.Errorf("sourcecache: cache blob missing at %s: %w", blobPath, ErrFetchNotFound())
		}
		return nil, "", nil, fmt.Errorf("sourcecache: read blob %s: %w", blobPath, err)
	}

	gotDigest := digest.ContentDigest(blobBytes)
	if gotDigest != entry.Digest {
		return nil, "", nil, fmt.Errorf("sourcecache: blob digest %s mismatches lockfile digest %s: %w",
			gotDigest, entry.Digest, ErrFetchIntegrity())
	}
	meta, err := metadata.Read(filepath.Join(slot, "metadata.yaml"))
	if err != nil {
		return nil, "", nil, fmt.Errorf("sourcecache: read metadata: %w", err)
	}
	if meta.Digest != entry.Digest {
		return nil, "", nil, fmt.Errorf("sourcecache: metadata digest %s mismatches lockfile digest %s: %w",
			meta.Digest, entry.Digest, ErrFetchIntegrity())
	}

	// Manifest authority. An OCI-distributed source (see kindExpectsManifest)
	// persists its OCI manifest beside the artifact; it is the root the archive is verified
	// against — the manifest is an independent record of the expected content, so
	// a forged archive is caught even when every recorded content pin (this slot's
	// metadata.yaml and the lockfile entry) has been forged to match it. When the
	// lockfile entry records a manifest_digest, the manifest itself is first
	// anchored to that independent pin (a fully-forged manifest is caught before it
	// becomes the authority a content check would trust), then the content is
	// verified against the manifest's layer digest — the same order the catalog
	// entity and plugin reads use. An empty pin (a pre-existing lockfile written
	// before source manifest pinning) keeps the content-vs-manifest check only.
	// Because an OCI source always persists its manifest, a manifest-less slot for
	// an OCI kind is an incomplete cache entry and reads as a miss so the caller
	// re-pulls, mirroring the entity and plugin reads. A non-OCI source (an HTTPS
	// chart, a git module) has no manifest by construction and keeps the
	// git-tracked lockfile content pin verified above as its root of trust.
	manifestBytes, mrerr := os.ReadFile(filepath.Join(slot, cacheslot.ManifestFile))
	switch {
	case mrerr == nil:
		if entry.ManifestDigest != "" {
			if verr := oci.VerifyManifestDigest(manifestBytes, entry.ManifestDigest); verr != nil {
				return nil, "", nil, fmt.Errorf("sourcecache: cached manifest for %s: %w", blobPath, verr)
			}
		}
		if verr := oci.VerifyContentAgainstManifest(manifestBytes, blobBytes, meta.Mediatype); verr != nil {
			return nil, "", nil, fmt.Errorf("sourcecache: %s: %w", blobPath, verr)
		}
	case os.IsNotExist(mrerr):
		if kindExpectsManifest(kind) {
			return nil, "", nil, fmt.Errorf("sourcecache: %s cached without its OCI manifest; run `aggrega pull --release <release>` first: %w", blobPath, ErrFetchNotFound())
		}
	default:
		return nil, "", nil, fmt.Errorf("sourcecache: read manifest for %s: %w", blobPath, mrerr)
	}
	return entry, slot, blobBytes, nil
}

// LookupAndExtract looks up the lockfile entry for the artifact the caller
// resolved, verifies the full SHA-256 of the cached `.tgz`
// against the entry's digest AND the cache slot's metadata.yaml
// digest, rebuilds the archive's tree under the `extracted/`
// subdirectory from the archive ([RegenerateExtracted]), and returns
// the absolute path of that tree. The archive is extracted verbatim,
// so the returned path is the archive root — not necessarily a
// directly-loadable artifact root: a Helm chart untars under a
// <chartname>/ subdirectory, and the consumer resolves its artifact
// within.
//
// A source of an OCI module kind is laid out by its kind's row instead: a compiled
// template as a directory holding only its document, a module package as its tree,
// and for a kind that takes `module_subdir` and a source that names one, the returned
// path is that directory of the tree; a value the package lacks returns a wrapped
// ErrFetchNotFound naming it.
//
// The row is found by what the author wrote — ref where the source declares one,
// version otherwise — which is what lets a source declared at a git tag or branch
// be found in a record that pins the commit it resolved to. The lookup itself is
// the lockfile's, so this read and the pin comparison beside it cannot come to
// disagree about which row describes the artifact.
//
// Returns ErrFetchNotFound when no lockfile entry matches, or — for an OCI source kind — when the
// cache slot carries the archive but no persisted OCI manifest (an incomplete
// cache entry; the caller re-pulls). Returns ErrFetchIntegrity on digest
// mismatch (either content pin, or the manifest layer digest for an OCI slot)
// or on archive corruption. Returns wrapped fs errors on read/write/extract
// failures. A non-OCI source kind (HTTPS chart, git module) carries no manifest
// by construction and stays on content-pin authority.
//
// The slot's files are read only from inside the root the cache's writes are held
// to (writescope.RootForCache): a cache directory, a directory on the way to the
// slot, or a file of it, that leads through a link out of that root is not read,
// and the read hold's refusal (readscope.ErrReadLeadsOutOfWorkspace) is returned
// naming the link.
func LookupAndExtract(lf *lockfile.Lockfile, kind, url, chart, moduleSubdir, version, ref, workspaceRoot, cacheDir string) (string, error) {
	_, slot, blobBytes, err := verifiedSlot(lf, kind, url, chart, moduleSubdir, version, ref, workspaceRoot, cacheDir)
	if err != nil {
		return "", err
	}
	row, hasRow := sourcekind.OCIArtifactOf(kind)
	if !hasRow {
		return RegenerateExtracted(workspaceRoot, cacheDir, slot, blobBytes)
	}
	if row.Layout == sourcekind.LayoutDocument {
		return RegenerateExtractedDocument(workspaceRoot, cacheDir, slot, row.DocumentName, blobBytes)
	}
	var tree string
	switch row.Layout {
	case sourcekind.LayoutZip:
		tree, err = RegenerateExtractedZip(workspaceRoot, cacheDir, slot, blobBytes)
	default:
		tree, err = RegenerateExtracted(workspaceRoot, cacheDir, slot, blobBytes)
	}
	if err != nil || !row.TakesModuleSubdir || moduleSubdir == "" {
		return tree, err
	}
	return moduleTreeRoot(kind, url, tree, moduleSubdir)
}

// moduleTreeRoot returns the directory of the laid-out tree that module_subdir
// names, refusing a value that climbs ([cacheslot.CheckModuleSubdir]) and one that
// is not a directory of the tree with a wrapped ErrFetchNotFound naming it as
// written.
func moduleTreeRoot(kind, url, tree, moduleSubdir string) (string, error) {
	if err := cacheslot.CheckModuleSubdir(kind, url, moduleSubdir); err != nil {
		return "", err
	}
	rel := moduleSubdirPlace(moduleSubdir)
	if rel == "" {
		return tree, nil
	}
	host, err := placeIn(tree, rel)
	if err != nil {
		return "", err
	}
	if fi, serr := os.Lstat(host); serr != nil || !fi.IsDir() {
		return "", absentSubdir(moduleSubdir)
	}
	return host, nil
}

// SlotPath returns the cache-slot directory for the given lockfile
// entry's identity. It is cacheslot.Slot — the digest taken from the
// lockfile entry, the slot path computed directly (no directory walk) —
// and it returns Slot's refusal unchanged: a value that would leave its
// place in the cache, or an empty workspace root, yields no slot, so an
// empty path never stands for one.
func SlotPath(workspaceRoot, cacheDir, kind, url, chart, moduleSubdir, version, digest string) (string, error) {
	return cacheslot.Slot(workspaceRoot, cacheDir, kind, url, chart, moduleSubdir, version, digest)
}
