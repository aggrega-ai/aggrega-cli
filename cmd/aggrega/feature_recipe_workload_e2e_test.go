// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

// featureRecipeWorkloadFixture writes a workspace whose one component carries a
// Feature realized by a FeatureRecipe that declares an inline workload: for
// provider, and returns the catalog directory and the Release path. The
// FeatureRecipe's workload templates nothing, because an attachment's render
// context carries no component values. Every entity is local, so nothing
// reaches a registry.
func featureRecipeWorkloadFixture(t *testing.T, root, provider string) (catalogDir, releasePath string) {
	t.Helper()
	catalogDir = filepath.Join(root, "catalog")
	writeFixture(t, filepath.Join(catalogDir, "component/example/compute/web/1.0.0/component.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/compute/web
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
    component.aggrega.ai/category: compute
spec: {}
`)
	writeFixture(t, filepath.Join(catalogDir, "feature/example/sidecar/1.0.0/feature.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: example/sidecar
  version: 1.0.0
spec: {}
`)
	writeFixture(t, filepath.Join(catalogDir, "feature-recipe/"+provider+"/sidecar/1.0.0/recipe.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: FeatureRecipe
metadata:
  name: sidecar
  version: 1.0.0
spec:
  capability: `+provider+`
  implements: example/sidecar:1.0.0
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    replicas: 1
    containers:
      sidecar:
        image: test-sidecar:latest
        ports:
          web: 9090
`)
	writeFixture(t, filepath.Join(catalogDir, "recipe/"+provider+"/web/1.0.0/recipe.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: web
  version: 1.0.0
spec:
  capability: `+provider+`
  implements: example/compute/web:1.0.0
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      main:
        image: app:1
`)
	writeFixture(t, filepath.Join(root, "aggregate.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: site
  version: "1.0.0"
spec:
  components:
    web:
      type: example/compute/web
      features:
        extra:
          type: example/sidecar
`)
	writeFixture(t, filepath.Join(root, "manifest.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: site-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        example/compute/web:1.0.0: `+provider+`/web:1.0.0
    features:
      type:
        example/sidecar:1.0.0: `+provider+`/sidecar:1.0.0
`)
	releasePath = filepath.Join(root, "release.yaml")
	writeFixture(t, releasePath, `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: site-release
  environment: testing
  version: "1.0.0"
spec:
  aggregate: site
  manifest: site-manifest
  boundaries:
    app:
      directory: app
      components:
        web: {}
`)
	return catalogDir, releasePath
}

// helmContainerNames reads every Deployment the helm build wrote under the
// boundary and returns, per Deployment, the names of its containers. A document
// is found by its kind among the files written rather than by a file name, so
// the assertion reads what was rendered and not where a naming convention puts
// it.
func helmContainerNames(t *testing.T, root string) map[string][]string {
	t.Helper()
	var files []string
	base := filepath.Join(root, "dist", "app", "helm")
	if err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(path) == ".yaml" {
			files = append(files, path)
		}
		return nil
	}); err != nil {
		t.Fatalf("read the helm output: %v", err)
	}
	out := map[string][]string{}
	for _, f := range files {
		dec := yaml.NewDecoder(bytes.NewReader(mustReadFile(t, f)))
		for {
			var doc struct {
				Kind     string `yaml:"kind"`
				Metadata struct {
					Name string `yaml:"name"`
				} `yaml:"metadata"`
				Spec struct {
					Template struct {
						Spec struct {
							Containers []struct {
								Name string `yaml:"name"`
							} `yaml:"containers"`
						} `yaml:"spec"`
					} `yaml:"template"`
				} `yaml:"spec"`
			}
			if err := dec.Decode(&doc); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatalf("parse %s: %v", f, err)
			}
			if doc.Kind != "Deployment" {
				continue
			}
			for _, c := range doc.Spec.Template.Spec.Containers {
				out[doc.Metadata.Name] = append(out[doc.Metadata.Name], c.Name)
			}
		}
	}
	return out
}

// TestFeatureRecipeSynthesizedWorkloadBuildsThroughTheBinary pulls and builds a
// Release whose attachment's FeatureRecipe declares an inline workload for the
// helm provider, and reads the Deployments the build wrote: the container the
// FeatureRecipe's workload declares must arrive in the output beside the one the
// component's Recipe declares, each decoded and compared by kind and container
// name.
func TestFeatureRecipeSynthesizedWorkloadBuildsThroughTheBinary(t *testing.T) {
	root := t.TempDir()
	catalogDir, rel := featureRecipeWorkloadFixture(t, root, "helm")
	if err := pullRun(context.Background(), pullConfig{
		ws:          resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}),
		ReleasePath: rel,
		CatalogDirs: []string{catalogDir},
		DiagOut:     io.Discard,
		Out:         io.Discard,
		diag:        buildDiagOptions{quiet: true},
	}); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if err := dispatchBuildInRoot(t, resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}),
		rel, []string{catalogDir}, false, io.Discard, io.Discard); err != nil {
		t.Fatalf("build: %v", err)
	}

	got := helmContainerNames(t, root)
	var sidecarOwners, mainOwners int
	for _, containers := range got {
		for _, c := range containers {
			switch c {
			case "sidecar":
				sidecarOwners++
			case "main":
				mainOwners++
			}
		}
	}
	if sidecarOwners != 1 || mainOwners != 1 {
		t.Errorf("want one Deployment container named sidecar (the FeatureRecipe's) and one named main (the Recipe's); got %v", got)
	}
}
