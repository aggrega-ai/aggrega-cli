// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compilerops"
	"github.com/aggrega-ai/aggrega-cli/internal/lintops"
	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// libraryImportWorkspace is a workspace whose one Release reaches a Recipe on
// each template-library axis: the svc Recipe imports its Workload from a
// WorkloadLibrary and an artifact from an ArtifactLibrary, and the web Recipe
// imports its values mapping from a MappingLibrary. No schema refers to a
// library, so nothing but the imports reaches one.
var libraryImportWorkspace = map[string]string{
	".aggrega-config.yaml": `workspace:
  catalog_dirs:
    - ./catalog
offline: true
auto_pull: false
`,
	"r.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: rel
  environment: testing
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    svc-b:
      directory: ./dist/svc
      components:
        svc: {}
    web-b:
      directory: ./dist/web
      components:
        web: {}
`,
	"aggregate.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: aggregate
  version: "1.0.0"
spec:
  components:
    svc:
      type: demo/svc
    web:
      type: demo/web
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
        demo/svc:1.0.0: helm/svc:1.0.0
        demo/web:1.0.0: helm-chart/web:1.0.0
`,
	"catalog/component/demo/svc/1.0.0/component.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: demo/svc
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: server
spec:
  schema:
    values: {}
`,
	"catalog/component/demo/web/1.0.0/component.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: demo/web
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: server
spec:
  schema:
    values: {}
`,
	"catalog/recipe/helm/svc/1.0.0/recipe.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: svc
  version: "1.0.0"
spec:
  capability: helm
  implements: demo/svc
  workload:
    $import: "BaseWorkloads#/workloads/SimpleServer"
  artifacts:
    support:
      $import: "PlatformArtifacts#/artifacts/Support"
`,
	"catalog/recipe/helm-chart/web/1.0.0/recipe.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: web
  version: "1.0.0"
spec:
  capability: helm-chart
  implements: demo/web
  source: ./chart
  valuesMapping:
    $import: "BaseMappings#/mappings/WebValues"
`,
	"catalog/recipe/helm-chart/web/1.0.0/chart/Chart.yaml": `apiVersion: v2
name: web
version: 0.1.0
`,
	"catalog/recipe/helm-chart/web/1.0.0/chart/values.yaml": `image: web:latest
replicas: 1
`,
	"catalog/recipe/helm-chart/web/1.0.0/chart/templates/deployment.yaml": `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
spec:
  replicas: {{ .Values.replicas }}
`,
	"catalog/libraries/base-workloads.yaml": `apiVersion: aggrega.ai/v1beta1
kind: WorkloadLibrary
metadata:
  name: BaseWorkloads
  version: "1.0.0"
spec:
  workloads:
    SimpleServer: |
      apiVersion: aggrega.ai/v1beta1
      kind: Workload
      replicas: 1
      containers:
        main:
          image: svc:latest
          ports:
            web: 8080
      services:
        http:
          type: ClusterIP
          ports:
            web: 8080
`,
	"catalog/libraries/base-mappings.yaml": `apiVersion: aggrega.ai/v1beta1
kind: MappingLibrary
metadata:
  name: BaseMappings
  version: "1.0.0"
spec:
  mappings:
    WebValues: |
      {
        "image": "web:latest",
        "replicas": 2
      }
`,
	"catalog/libraries/platform-artifacts.yaml": `apiVersion: aggrega.ai/v1beta1
kind: ArtifactLibrary
metadata:
  name: PlatformArtifacts
  version: "1.0.0"
spec:
  artifacts:
    Support:
      config.yaml: |
        apiVersion: v1
        kind: ConfigMap
        metadata:
          name: "{{ .context.instance_id }}-support"
        data:
          owner: platform
`,
}

// writeLibraryImportWorkspace lays libraryImportWorkspace down in a fresh
// directory, leaving out the file named by omit (none when it is empty), and
// returns the workspace resolved at its root and the Release's path.
func writeLibraryImportWorkspace(t *testing.T, omit string) (*workspaceconfig.ResolvedWorkspace, string) {
	t.Helper()
	root := t.TempDir()
	if _, ok := libraryImportWorkspace[omit]; omit != "" && !ok {
		t.Fatalf("the workspace has no file %q to leave out, so the case would show nothing", omit)
	}
	for name, body := range libraryImportWorkspace {
		if name == omit {
			continue
		}
		writeFixture(t, filepath.Join(root, name), body)
	}
	rw, err := workspaceconfig.Resolve(root, root, func(string) string { return "" })
	if err != nil {
		t.Fatalf("resolve the workspace: %v", err)
	}
	return rw, filepath.Join(root, "r.yaml")
}

// TestValidateReleaseRefusesALibraryABuildCannotResolve validates a Release whose
// closure imports a library the workspace does not hold, one axis at a time, and
// holds the command to what a build and a lint of the same Release do: they halt
// on the library, so validate fails, with the condition lint halts with, naming
// the library. The same workspace holding every library validates clean, so the
// refusal is the missing library's and nothing else's.
//
// 🔴 PLANTED DEFECT: skip the library gate in compilerops.Validate and every
// missing-library case passes validation while lint still halts.
func TestValidateReleaseRefusesALibraryABuildCannotResolve(t *testing.T) {
	t.Run("every library held", func(t *testing.T) {
		rw, release := writeLibraryImportWorkspace(t, "")
		var diag, out bytes.Buffer
		if err := validateRelease(t.Context(), rw, release, nil, compilerops.VerbosityDetailed, false, false, &diag, &out); err != nil {
			t.Fatalf("a Release whose every library is held was refused: %v\n%s", err, diag.String())
		}
		if !strings.Contains(out.String(), "release dependency validation passed") {
			t.Fatalf("the clean run did not report a pass:\n%s", out.String())
		}
	})

	for _, tc := range []struct {
		name    string
		omit    string
		library string
	}{
		{name: "an ArtifactLibrary", omit: "catalog/libraries/platform-artifacts.yaml", library: "PlatformArtifacts"},
		{name: "a WorkloadLibrary", omit: "catalog/libraries/base-workloads.yaml", library: "BaseWorkloads"},
		{name: "a MappingLibrary", omit: "catalog/libraries/base-mappings.yaml", library: "BaseMappings"},
	} {
		t.Run(tc.name+" the workspace does not hold", func(t *testing.T) {
			rw, release := writeLibraryImportWorkspace(t, tc.omit)

			lintErr := lintops.RunRelease(t.Context(), rw, release, nil, nil, io.Discard, io.Discard, nil)
			if !errors.Is(lintErr, closure.ErrUnresolvableURI()) {
				t.Fatalf("lint did not halt with the unresolvable-reference condition (got %v), so the case does not "+
					"show the refusal validate must match", lintErr)
			}

			for _, verbosity := range []string{compilerops.VerbosityDetailed, compilerops.VerbosityConcise} {
				var diag, out bytes.Buffer
				err := validateRelease(t.Context(), rw, release, nil, verbosity, false, false, &diag, &out)
				if err == nil {
					t.Fatalf("%s: validate passed a Release whose %s %q is not held, which lint and a build refuse\n%s",
						verbosity, tc.name, tc.library, out.String())
				}
				if !errors.Is(err, closure.ErrUnresolvableURI()) {
					t.Fatalf("%s: validate refused with %v, want the unresolvable-reference condition lint halts with", verbosity, err)
				}
				if !strings.Contains(err.Error(), strconv.Quote(tc.library)) {
					t.Errorf("%s: the refusal does not name the library %q: %v", verbosity, tc.library, err)
				}
				if strings.Contains(out.String(), "passed") {
					t.Errorf("%s: a refused validation reported a pass:\n%s", verbosity, out.String())
				}
			}
		})
	}
}
