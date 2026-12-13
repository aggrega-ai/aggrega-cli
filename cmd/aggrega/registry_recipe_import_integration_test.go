// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build integration

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
)

// importedFilesRecipePublisher is a publisher tree whose Recipe takes its
// workload and one artifact from files beside it.
var importedFilesRecipePublisher = map[string]string{
	"component/acme/compute/carried/1.0.0/component.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: acme/compute/carried
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
    component.aggrega.ai/category: compute
spec:
  schema:
    values:
      port: { type: integer, default: 8080 }
`,
	"recipe/helm/carried-import/1.0.0/recipe.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: carried-import
  version: 1.0.0
spec:
  capability: helm
  implements: acme/compute/carried:1.0.0
  workload:
    $import: ./workload.tmpl
  artifacts:
    extra.yaml:
      $import: ./extra.yaml
`,
	"recipe/helm/carried-import/1.0.0/workload.tmpl": `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  server:
    image: carried-image:published
    ports:
      http: {{ .values.port }}
`,
	"recipe/helm/carried-import/1.0.0/extra.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: carried-extra
data:
  origin: the-published-archive
`,
}

// importedFilesRecipeConsumer is a consumer workspace that reaches the
// publisher's entities by identity only, with decoys at the root under the
// names the Recipe's imports carry.
var importedFilesRecipeConsumer = map[string]string{
	"aggregate.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: aggregate
  version: "1.0.0"
spec:
  components:
    front:
      type: acme/compute/carried:1.0.0
`,
	"manifest.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        acme/compute/carried:1.0.0: helm/carried-import:1.0.0
`,
	"release.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: dev
  environment: development
  version: "1.0.0"
spec:
  aggregate: aggregate
  manifest: manifest
  components:
    front: {}
`,
	"workload.tmpl": `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  server:
    image: decoy-image:consumer
`,
	"extra.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: decoy\ndata:\n  origin: the-consumer-directory\n",
}

// archiveEntryNames lists the file entries of a gzip tar archive.
func archiveEntryNames(t *testing.T, blob []byte) []string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		t.Fatalf("open the archive: %v", err)
	}
	tr := tar.NewReader(zr)
	var names []string
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read the archive: %v", err)
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		names = append(names, path.Clean(h.Name))
	}
	sort.Strings(names)
	return names
}

// TestIntegration_PulledRecipeRendersTheFilesItsArchiveCarries publishes a
// Recipe whose workload and artifact come from files it imports, pulls it into
// a workspace with no catalog of its own, and builds.
//
// The publication is an archive of the Recipe's document and the two files it
// names. The build's output carries those files' content and not the content of
// same-named files at the consumer's root, which shows the imports were read
// from what was published.
func TestIntegration_PulledRecipeRendersTheFilesItsArchiveCarries(t *testing.T) {
	host := startRegistry(t, nil)

	pub := t.TempDir()
	for rel, body := range importedFilesRecipePublisher {
		writeFixture(t, filepath.Join(pub, filepath.FromSlash(rel)), body)
	}
	publisher := resolveTempWorkspace(t, tempWorkspaceOptions{Root: pub})
	for _, entity := range []string{
		"component/acme/compute/carried/1.0.0/component.yaml",
		"recipe/helm/carried-import/1.0.0/recipe.yaml",
	} {
		if err := pushRun(t.Context(), pushConfig{Workspace: publisher, EntityPath: filepath.Join(pub, entity), Registry: host, PinSources: boolPtr(true)}); err != nil {
			t.Fatalf("push %s: %v", entity, err)
		}
	}

	repo, err := oci.NewRemoteRepository(host+"/recipe/helm/carried-import", &http.Client{})
	if err != nil {
		t.Fatalf("repository: %v", err)
	}
	published, err := oci.Pull(context.Background(), repo, "1.0.0")
	if err != nil {
		t.Fatalf("pull the published Recipe back: %v", err)
	}
	if want, _ := oci.MediaTypeFor("Recipe", true); published.MediaType != want {
		t.Fatalf("the Recipe published as %q; a Recipe carrying files publishes as %q", published.MediaType, want)
	}
	entries := archiveEntryNames(t, published.Bytes)
	var unexpected []string
	have := map[string]bool{}
	for _, e := range entries {
		have[e] = true
		switch e {
		case "recipe.yaml", "workload.tmpl", "extra.yaml", "entity.lock":
		default:
			unexpected = append(unexpected, e)
		}
	}
	for _, need := range []string{"recipe.yaml", "workload.tmpl", "extra.yaml"} {
		if !have[need] {
			t.Errorf("the archive lacks %q; its entries are %q", need, entries)
		}
	}
	if len(unexpected) > 0 {
		t.Errorf("the archive carries entries the Recipe does not declare: %q", unexpected)
	}

	ws := t.TempDir()
	for rel, body := range importedFilesRecipeConsumer {
		writeFixture(t, filepath.Join(ws, rel), body)
	}
	writeWorkspaceConfig(t, ws, "workspace:\n  catalog_dirs: []\ndefault_registry: \""+host+"\"\noffline: false")
	t.Chdir(ws)
	consumer := resolveTempWorkspace(t, tempWorkspaceOptions{Root: ws})
	if err := pullRun(context.Background(), pullConfig{ws: consumer, ReleasePath: "release.yaml"}); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if err := dispatchBuild(context.Background(), consumer, "release.yaml", nil, false, os.Stderr, os.Stdout); err != nil {
		t.Fatalf("build: %v", err)
	}

	var rendered strings.Builder
	if err := filepath.WalkDir(filepath.Join(ws, "dist"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, rerr := os.ReadFile(p)
		rendered.Write(data)
		return rerr
	}); err != nil {
		t.Fatalf("read rendered output: %v", err)
	}
	out := rendered.String()
	for _, want := range []string{"carried-image:published", "origin: the-published-archive"} {
		if !strings.Contains(out, want) {
			t.Errorf("the rendered output does not carry %q:\n%s", want, out)
		}
	}
	for _, decoy := range []string{"decoy-image:consumer", "the-consumer-directory"} {
		if strings.Contains(out, decoy) {
			t.Errorf("the rendered output carries the consumer's %q instead of the published file", decoy)
		}
	}
}
