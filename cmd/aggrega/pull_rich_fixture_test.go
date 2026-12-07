// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
)

// richPullFixture authors a workspace whose Release closure reaches the sections
// of a lockfile where an offline and an online pull would most plausibly part:
// each of the four library kinds, a governance attachment, and a remote source
// artifact. Everything except the source is local; the source is a git
// repository named by a URL no pull can reach, which a test supplies through a
// source resolver. It returns the Release path.
//
// Three components carry the breadth, because the shapes are mutually exclusive
// per Recipe: one sources a repository, one sources a local chart whose values
// are overlaid from a mapping-library entry, and one is sourceless and takes its
// workload and extra artifacts from libraries and its schema from a schema
// library. Each Recipe sits in a directory of its own, because a pin writes the
// one lock its entity's directory holds.
func richPullFixture(t *testing.T, root string) string {
	t.Helper()
	catalogDir := filepath.Join(root, "catalog")

	writeFixture(t, filepath.Join(root, "aggregate.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: rich-aggregate
  version: "1.0.0"
spec:
  components:
    api:
      type: core/api
    cache:
      type: core/cache
    queue:
      type: core/queue
      values:
        port: 8080
`)
	writeFixture(t, filepath.Join(root, "release.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: rich-release
  environment: testing
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    main:
      directory: ./dist/main
      components:
        api:
          infra:
            replicas: 1
        cache:
          infra:
            replicas: 1
        queue:
          infra:
            replicas: 1
`)
	writeFixture(t, filepath.Join(root, "manifest.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: rich-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        core/api: api-recipe
        core/cache: cache-recipe
        core/queue: queue-recipe
`)

	for _, name := range []string{"api", "cache", "queue"} {
		extra := ""
		switch name {
		case "cache":
			extra = "      tag: { type: string, default: \"v3\" }\n"
		case "queue":
			extra = "      port: { type: integer, default: 8080 }\n"
		}
		infra := "      replicas: { type: integer, default: 1 }\n"
		if name == "queue" {
			infra += "      storage:\n        $ref: \"DbSizing#/schemas/Storage\"\n"
		}
		writeFixture(t, filepath.Join(catalogDir, "components", name+".yaml"), fmt.Sprintf(`apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/%s
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "server"
spec:
  schema:
    values:
%s    infra:
%s`, name, valuesBlock(extra), infra))
	}

	writeFixture(t, filepath.Join(catalogDir, "schemalibraries", "dbsizing.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: SchemaLibrary
metadata:
  name: DbSizing
  version: "1.0.0"
spec:
  schemas:
    Storage:
      size: { type: string, default: "10Gi" }
`)
	writeFixture(t, filepath.Join(catalogDir, "mappinglibraries", "helmhelpers.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: MappingLibrary
metadata:
  name: HelmHelpers
  version: "1.0.0"
spec:
  mappings:
    CacheValues: |
      image: "rich-cache:{{ .values.tag }}"
`)
	writeFixture(t, filepath.Join(catalogDir, "workloadlibraries", "baseworkloads.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: WorkloadLibrary
metadata:
  name: BaseWorkloads
  version: "1.0.0"
spec:
  workloads:
    StatelessService: |
      apiVersion: aggrega.ai/v1beta1
      kind: Workload
      replicas: {{ .infra.replicas | default 1 }}
      containers:
        main:
          image: rich-queue:v1
          variables:
            STORAGE: "{{ .infra.storage.size }}"
          ports:
            web: {{ .values.port }}
`)
	writeFixture(t, filepath.Join(catalogDir, "artifactlibraries", "sharedartifacts.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: ArtifactLibrary
metadata:
  name: SharedArtifacts
  version: "1.0.0"
spec:
  artifacts:
    QueueBundle:
      queue-config.yaml: |
        apiVersion: v1
        kind: ConfigMap
        metadata:
          name: queue-{{ .values.port }}-config
        data:
          port: "{{ .values.port }}"
`)

	writeHelmRendererPlugin(t, filepath.Join(catalogDir, "providers"))
	writeFixture(t, filepath.Join(catalogDir, "plugins", "label-injector.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Plugin
metadata:
  name: label-injector
  version: "1.0.0"
  pluginType: governance
spec:
  abiVersion: v1beta1
  exports:
    - name: mutate
`)

	writeFixture(t, filepath.Join(catalogDir, "recipes", "api", "api.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: api-recipe
  version: "1.0.0"
spec:
  capability: helm
  implements: core/api
  source:
    kind: git-repository
    url: git://example.invalid/repo
    version: "v1.0.0"
    ref: "v1.0.0"
    module_subdir: modules/alpha
`)

	cacheChart := filepath.Join(catalogDir, "recipes", "cache", "chart")
	writeFixture(t, filepath.Join(cacheChart, "Chart.yaml"), "apiVersion: v2\nname: cache\nversion: 0.1.0\n")
	writeFixture(t, filepath.Join(cacheChart, "values.yaml"), "image: placeholder:latest\n")
	writeFixture(t, filepath.Join(cacheChart, "templates", "cm.yaml"), `apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ .Release.Name }}-cache
data:
  image: {{ .Values.image | quote }}
`)
	writeFixture(t, filepath.Join(catalogDir, "recipes", "cache", "cache.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: cache-recipe
  version: "1.0.0"
spec:
  capability: helm
  implements: core/cache
  source: ./chart
  valuesMapping:
    $import: HelmHelpers#/mappings/CacheValues
`)
	writeFixture(t, filepath.Join(catalogDir, "recipes", "queue", "queue.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: queue-recipe
  version: "1.0.0"
spec:
  capability: helm
  implements: core/queue
  workload:
    $import: BaseWorkloads#/workloads/StatelessService
  artifacts:
    bundle:
      $import: SharedArtifacts#/artifacts/QueueBundle
`)
	return filepath.Join(root, "release.yaml")
}

// valuesBlock returns the values properties a component fixture declares, or an
// empty mapping when it declares none, so the schema stays valid YAML either way.
func valuesBlock(properties string) string {
	if properties == "" {
		return "      {}\n"
	}
	return properties
}

// richPullWorkspaceConfig is the workspace declaration both legs of a rich pull
// read, with the egress posture the only thing that moves between them. Its
// governance block attaches a transform-role plugin, which is what puts a plugin
// attachment in the lockfile.
func richPullWorkspaceConfig(offline bool) string {
	return fmt.Sprintf(`workspace: {}
offline: %v
plugins:
  governance:
    - uri: governance/label-injector:1.0.0
      role: label-transform
      with:
        settings:
          rules:
            - match:
                component.aggrega.ai/type: server
              set:
                inject.aggrega.ai/mark: hit
`, offline)
}

// richPullSection is one lockfile section the parity proof widens over and the
// number of entries a pulled lockfile holds in it.
type richPullSection struct {
	name  string
	count int
}

// richPullSections counts the entries each lockfile section the parity proof
// widens over holds, read from the loaded document, in a fixed order.
func richPullSections(lf *lockfile.Lockfile) []richPullSection {
	return []richPullSection{
		{"plugins", len(lf.Plugins)},
		{"schema_libraries", len(lf.SchemaLibraries)},
		{"mapping_libraries", len(lf.MappingLibraries)},
		{"workload_libraries", len(lf.WorkloadLibraries)},
		{"artifact_libraries", len(lf.ArtifactLibraries)},
		{"source_artifacts", len(lf.SourceArtifacts)},
	}
}

// TestRichPullFixtureFillsTheSectionsTheParityProofWidens pulls the rich fixture
// and asserts the lockfile it wrote holds at least one entry in each section the
// ordinary authoring fixture leaves empty. It guards the widened parity proof
// against silently running over a closure that records none of them.
func TestRichPullFixtureFillsTheSectionsTheParityProofWidens(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	releasePath := richPullFixture(t, root)
	pin := true
	if err := pullRun(context.Background(), pullConfig{
		ws:             resolveWorkspaceWithConfig(t, root, richPullWorkspaceConfig(false)),
		ReleasePath:    releasePath,
		CatalogDirs:    []string{filepath.Join(root, "catalog")},
		PinSources:     &pin,
		sourceResolver: &slotWritingResolver{},
		DiagOut:        io.Discard,
		Out:            io.Discard,
	}); err != nil {
		t.Fatalf("pull: %v", err)
	}
	lf, _, err := lockfile.LoadLockfile(lockfile.PathFor(releasePath))
	if err != nil {
		t.Fatalf("load lockfile: %v", err)
	}
	sections := richPullSections(lf)
	for _, section := range sections {
		if section.count == 0 {
			t.Errorf("the rich fixture's lockfile holds no %s entry; sections: %v", section.name, sections)
		}
	}
}
