// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/digest"
	"github.com/aggrega-ai/aggrega-cli/pkg/egress"
	"github.com/aggrega-ai/aggrega-cli/pkg/sourcecache"
	"github.com/aggrega-ai/aggrega-cli/pkg/sourceresolver/cacheslot"
)

// What this file proves: an offline pull reads a remote source the lockfile pins
// and the content cache holds from the cache, and still refuses one the cache
// lacks or holds altered.
//
// The online pull runs through a resolver that behaves as the production git
// resolver does: it acquires the archive into the slot the build reads and
// answers with the pin. The offline pull then runs against a resolver that
// refuses every request as the production transport does once the workspace is
// offline, so a pull that succeeds has read the cache.

const (
	offlineSourceCommit = "cccccccccccccccccccccccccccccccccccccccc"
	offlineSourceKind   = "git-repository"
)

var offlineSourceArchive = []byte("an archive standing in for the cached module tree")

// slotWritingResolver acquires each source into the cache as a production
// resolver does and records how many times it was asked.
type slotWritingResolver struct {
	calls int
}

func (r *slotWritingResolver) Resolve(spec closure.SourceSpec) (*closure.ResolvedSource, error) {
	r.calls++
	d := digest.ContentDigest(offlineSourceArchive)
	slot, err := cacheslot.Slot(spec.WorkspaceRoot, spec.CacheDir, spec.Kind, spec.URL, spec.Chart,
		spec.ModuleSubdir, offlineSourceCommit, d)
	if err != nil {
		return nil, err
	}
	if err := cacheslot.WriteBlobAndMetadata(spec.WorkspaceRoot, spec.CacheDir, slot, offlineSourceArchive,
		spec.Kind, spec.URL, offlineSourceCommit, d, "application/gzip", "", nil); err != nil {
		return nil, err
	}
	return &closure.ResolvedSource{
		Kind:           spec.Kind,
		URL:            spec.URL,
		Chart:          spec.Chart,
		ModuleSubdir:   spec.ModuleSubdir,
		PinnedVersion:  offlineSourceCommit,
		Digest:         d,
		Mediatype:      "application/gzip",
		OriginalSource: spec.OriginalSource,
	}, nil
}

// refusingResolver answers as the production resolver does offline.
type refusingResolver struct {
	calls int
}

func (r *refusingResolver) Resolve(spec closure.SourceSpec) (*closure.ResolvedSource, error) {
	r.calls++
	return nil, errors.Join(egress.ErrOfflineEgress(), errors.New("source "+spec.URL))
}

// offlinePinnedPull runs the pull against the fixture with the given resolver; an
// offline run declares the workspace offline through its configuration file.
func offlinePinnedPull(t *testing.T, root, releasePath, catalogRoot string, res closure.SourceResolver, offline bool) error {
	t.Helper()
	body := "workspace: {}\n"
	if offline {
		body += "offline: true\n"
	}
	ws := resolveWorkspaceWithConfig(t, root, body)
	if ws.Config().Offline != offline {
		t.Fatalf("workspace offline = %v; want %v", ws.Config().Offline, offline)
	}
	pin := true
	return pullRun(context.Background(), pullConfig{
		ws:             ws,
		ReleasePath:    releasePath,
		CatalogDirs:    []string{catalogRoot},
		PinSources:     &pin,
		sourceResolver: res,
		DiagOut:        io.Discard,
		Out:            io.Discard,
	})
}

// onlinePullSeedingTheCache pulls online and returns the lockfile it wrote and the
// slot holding the archive.
func onlinePullSeedingTheCache(t *testing.T, root string) (releasePath, catalogRoot, lockBytes, blob string) {
	t.Helper()
	releasePath, catalogRoot = writeGitRefWorkspace(t, root)
	online := &slotWritingResolver{}
	if err := offlinePinnedPull(t, root, releasePath, catalogRoot, online, false); err != nil {
		t.Fatalf("the online pull must establish the pin and the cache: %v", err)
	}
	if online.calls == 0 {
		t.Fatal("the online pull never asked the resolver, so the fixture reaches no remote source")
	}
	lockBytes = readFileForTest(t, filepath.Join(root, "release.lock"))
	ws := resolveWorkspaceWithConfig(t, root, "workspace: {}\n")
	slot, err := cacheslot.Slot(root, ws.Config().ResolvedArtifactCacheDir(), offlineSourceKind,
		"git://example.invalid/repo", "", "modules/alpha", offlineSourceCommit, digest.ContentDigest(offlineSourceArchive))
	if err != nil {
		t.Fatal(err)
	}
	blob = filepath.Join(slot, cacheslot.BlobFile)
	if _, err := os.Stat(blob); err != nil {
		t.Fatalf("the online pull left no archive at the slot the build reads: %v", err)
	}
	return releasePath, catalogRoot, lockBytes, blob
}

// TestOfflinePullReadsAPinnedSourceFromTheCache is the contract: the lockfile pins
// the source and the cache holds it, so the offline pull completes without asking
// the resolver and writes the lockfile the online pull wrote.
func TestOfflinePullReadsAPinnedSourceFromTheCache(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	releasePath, catalogRoot, online, _ := onlinePullSeedingTheCache(t, root)

	refuse := &refusingResolver{}
	if err := offlinePinnedPull(t, root, releasePath, catalogRoot, refuse, true); err != nil {
		t.Fatalf("an offline pull must read a pinned, cached source from the cache: %v", err)
	}
	if refuse.calls != 0 {
		t.Errorf("the resolver was asked %d times; the cache answers a pinned source", refuse.calls)
	}
	if got := readFileForTest(t, filepath.Join(root, "release.lock")); got != online {
		t.Errorf("the offline lockfile differs from the online one:\n%s\n--- online ---\n%s", got, online)
	}
}

// TestOfflinePullRefusesAPinnedSourceTheCacheLacks keeps the refusal where the
// cache cannot answer: the resolver is asked, and its offline refusal names the
// source.
func TestOfflinePullRefusesAPinnedSourceTheCacheLacks(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	releasePath, catalogRoot, _, blob := onlinePullSeedingTheCache(t, root)
	if err := os.Remove(blob); err != nil {
		t.Fatal(err)
	}

	err := offlinePinnedPull(t, root, releasePath, catalogRoot, &refusingResolver{}, true)
	if err == nil {
		t.Fatal("an offline pull of a source the cache lacks must halt")
	}
	if !errors.Is(err, egress.ErrOfflineEgress()) {
		t.Fatalf("the halt must carry the offline refusal; got: %v", err)
	}
	if !strings.Contains(err.Error(), "git://example.invalid/repo") {
		t.Errorf("the halt does not name the source: %v", err)
	}
}

// TestOfflinePullRefusesACachedSourceWhoseDigestDisagrees holds a cached archive
// to the row's digest: an altered one halts on the integrity condition and is
// neither accepted nor refetched.
func TestOfflinePullRefusesACachedSourceWhoseDigestDisagrees(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	releasePath, catalogRoot, _, blob := onlinePullSeedingTheCache(t, root)
	if err := os.WriteFile(blob, []byte("altered"), 0o644); err != nil {
		t.Fatal(err)
	}

	refuse := &refusingResolver{}
	err := offlinePinnedPull(t, root, releasePath, catalogRoot, refuse, true)
	if err == nil {
		t.Fatal("an offline pull over an altered cached archive must halt")
	}
	if !errors.Is(err, sourcecache.ErrFetchIntegrity()) {
		t.Fatalf("the halt must carry the integrity condition; got: %v", err)
	}
	if refuse.calls != 0 {
		t.Errorf("the resolver was asked %d times; an altered archive is not refetched", refuse.calls)
	}
}
