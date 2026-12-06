// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// offlineStructuredSourceExample is the worked example whose Recipe reads its
// Compose file from a path beside it through a structured source: block, with one
// field of the block written as a template over the Recipe's locals.
const offlineStructuredSourceExample = "offline-structured-source"

// buildOfflineStructuredSource builds the example's Release in a fresh workspace
// declared offline, with the Release's image replaced by image, and returns the
// emitted Compose file.
//
// Offline is enforced by construction, as in the Terraform examples' hermetic
// build: the workspace config sets offline, so neither the pull nor the build may
// reach a registry. The Recipe's source names a path, so nothing is fetched and
// the build succeeds only if that holds.
func buildOfflineStructuredSource(t *testing.T, catalogRoot, image string) []byte {
	t.Helper()
	ws := t.TempDir()
	copyExampleInputs(t, workedExampleDir(t, offlineStructuredSourceExample), ws)

	releasePath := filepath.Join(ws, "release.yaml")
	release, err := os.ReadFile(releasePath)
	if err != nil {
		t.Fatalf("read the example's Release: %v", err)
	}
	const shipped = "image: nginx:1.27.3"
	if !bytes.Contains(release, []byte(shipped)) {
		t.Fatalf("the example's Release no longer names %q, so the test cannot vary the image it reads", shipped)
	}
	release = bytes.Replace(release, []byte(shipped), []byte("image: "+image), 1)
	if err := os.WriteFile(releasePath, release, 0o644); err != nil {
		t.Fatalf("write the Release: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(ws, ".aggrega-config.yaml"),
		[]byte("default_registry: hub.aggrega.ai\nauto_pull: false\noffline: true\n"),
		0o644,
	); err != nil {
		t.Fatalf("write offline config: %v", err)
	}

	catalogDirs := []string{filepath.Join(ws, "catalog"), seedEmbeddedProviderOverlay(t, "provider/compose"), catalogRoot}
	if err := pullRun(context.Background(), pullConfig{ws: resolveTempWorkspace(t, tempWorkspaceOptions{Root: ws}), ReleasePath: releasePath, CatalogDirs: catalogDirs, DiagOut: io.Discard, Out: io.Discard, diag: buildDiagOptions{quiet: true}}); err != nil {
		t.Fatalf("offline pull of %q (a network dependency would fail here): %v", offlineStructuredSourceExample, err)
	}
	if err := dispatchBuildInRoot(t, resolveTempWorkspace(t, tempWorkspaceOptions{Root: ws}), releasePath, catalogDirs, false, io.Discard, io.Discard); err != nil {
		t.Fatalf("offline build of %q: %v", offlineStructuredSourceExample, err)
	}
	return distFile(t, readExampleDistTree(t, ws), "compose/docker-compose.yaml")
}

// TestOfflineStructuredSourceExampleBuilds builds the offline-structured-source
// example with network access refused and reads the emitted Compose file. The
// label it asserts is written from `.source.image_tag`, a field of the
// structured source: block whose template reads a local computed from the
// Release's image, so it reaches the output only if the block's template was
// evaluated against the locals. The second build changes the image and expects
// the label to follow it, which a value fixed in the Recipe could not do.
func TestOfflineStructuredSourceExampleBuilds(t *testing.T) {
	t.Parallel()
	catalogRoot := siblingCatalogRootForExamples(t)

	for _, tc := range []struct{ image, tag string }{
		{image: "nginx:1.27.3", tag: "1.27.3"},
		{image: "nginx:1.26.1", tag: "1.26.1"},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			compose := buildOfflineStructuredSource(t, catalogRoot, tc.image)
			want := "example.source-image-tag: " + tc.tag
			if !strings.Contains(string(compose), want) {
				t.Errorf("the emitted Compose file does not carry %q, the value the structured source's templated field produced:\n%s", want, compose)
			}
			// The base file the source's url names supplies the restart policy;
			// the line proves the file was read from disk.
			if !strings.Contains(string(compose), "restart: unless-stopped") {
				t.Errorf("the emitted Compose file carries nothing of the file the source's url names:\n%s", compose)
			}
		})
	}
}
