// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end proof, through the real pipeline and the embedded helm guest, that
// the namespace a Release declares for a boundary reaches the files a Recipe adds
// as artifacts, and that the provider's support claim says so: an artifacts-only
// node raises no advisory for the namespace key while a key the claim does not
// cover on that input is still advised beside it.

package compiler_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

func artifactsNamespaceInput(release string) pipelinetest.Input {
	return pipelinetest.Input{
		ReleasePath:  "testdata/helm-artifacts-namespace/" + release,
		CatalogPaths: []string{"testdata/helm-artifacts-namespace/catalog"},
	}
}

// emittedFile returns the one emitted file whose path ends in suffix.
func emittedFile(t *testing.T, artifacts map[string][]byte, suffix string) (string, string) {
	t.Helper()
	var paths []string
	for p := range artifacts {
		if strings.HasSuffix(p, suffix) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	if len(paths) != 1 {
		t.Fatalf("want one emitted file ending %q, got %v", suffix, paths)
	}
	return paths[0], string(artifacts[paths[0]])
}

// TestHelmArtifactsNamespacePlacement_PlacesTheDeclaredNamespaceAndHonoursTheClaim
// builds an artifacts-only node in a boundary declaring a namespace and an image
// registry. The ConfigMap writing no namespace lands in the declared one, the
// pinned one and the cluster-scoped ClusterRole keep what they wrote, the
// namespace key is not advised, and the image-registry key, which the claim does
// not cover on this input, is.
func TestHelmArtifactsNamespacePlacement_PlacesTheDeclaredNamespaceAndHonoursTheClaim(t *testing.T) {
	t.Parallel()
	result := pipelinetest.Build(t, artifactsNamespaceInput("release-namespaced.yaml"))

	_, plain := emittedFile(t, result.Artifacts, "app-config.yaml")
	if !strings.Contains(plain, "\n  namespace: app-zone\n") {
		t.Errorf("the ConfigMap writing no namespace was not placed in app-zone:\n%s", plain)
	}
	_, pinned := emittedFile(t, result.Artifacts, "pinned-config.yaml")
	if !strings.Contains(pinned, "\n  namespace: kube-system\n") || strings.Contains(pinned, "app-zone") {
		t.Errorf("the ConfigMap pinning kube-system changed:\n%s", pinned)
	}
	_, role := emittedFile(t, result.Artifacts, "reader-role.yaml")
	if strings.Contains(role, "namespace:") {
		t.Errorf("the cluster-scoped ClusterRole was given a namespace:\n%s", role)
	}

	got := annotationAdvisories(result.Advisories)
	if keys := got["app"]; len(keys) != 1 || keys[0] != "aggrega.ai/image-registry" {
		t.Errorf("advisories for app = %v; want exactly [aggrega.ai/image-registry]: the namespace key is covered on artifacts-only input, the registry key is not", keys)
	}
	for _, d := range result.Advisories {
		if strings.Contains(d.Message, "artifacts-only input") && strings.Contains(d.Message, "aggrega.ai/namespace") {
			t.Errorf("the namespace key was advised on artifacts-only input: %s", renderer.RenderDiagnosticText(d))
		}
	}
}

// TestHelmArtifactsNamespacePlacement_DeclaredNothingLeavesTheFilesAsWritten builds
// the same node with no namespace declared: no file carries one the Recipe did not
// write, and the file names are the ones the namespaced build emits.
func TestHelmArtifactsNamespacePlacement_DeclaredNothingLeavesTheFilesAsWritten(t *testing.T) {
	t.Parallel()
	bare := pipelinetest.Build(t, artifactsNamespaceInput("release-no-namespace.yaml"))
	placed := pipelinetest.Build(t, artifactsNamespaceInput("release-namespaced.yaml"))

	_, plain := emittedFile(t, bare.Artifacts, "app-config.yaml")
	if strings.Contains(plain, "namespace:") {
		t.Errorf("a build declaring no namespace wrote one:\n%s", plain)
	}
	var bareNames, placedNames []string
	for p := range bare.Artifacts {
		bareNames = append(bareNames, p)
	}
	for p := range placed.Artifacts {
		placedNames = append(placedNames, p)
	}
	sort.Strings(bareNames)
	sort.Strings(placedNames)
	if strings.Join(bareNames, "\n") != strings.Join(placedNames, "\n") {
		t.Errorf("placing a namespace moved files:\n%v\n%v", bareNames, placedNames)
	}
}

// TestHelmArtifactsNamespacePlacement_PlacementIsDeterministic pins identical
// bytes on repeated builds of the placed node.
func TestHelmArtifactsNamespacePlacement_PlacementIsDeterministic(t *testing.T) {
	t.Parallel()
	pipelinetest.AssertDeterministic(t, artifactsNamespaceInput("release-namespaced.yaml"))
}

// TestHelmArtifactsNamespacePlacement_AFileHoldingNoResourceBuildsBesideAConfigMap
// builds a node whose artifacts are a ConfigMap, a shell script and a YAML
// sequence. The script and the sequence hold no resource, so they are emitted as
// written, and the ConfigMap beside them is still placed.
func TestHelmArtifactsNamespacePlacement_AFileHoldingNoResourceBuildsBesideAConfigMap(t *testing.T) {
	t.Parallel()
	result := pipelinetest.Build(t, artifactsNamespaceInput("release-mixed.yaml"))

	_, cm := emittedFile(t, result.Artifacts, "app-config.yaml")
	if !strings.Contains(cm, "\n  namespace: app-zone\n") {
		t.Errorf("the ConfigMap was not placed in app-zone:\n%s", cm)
	}
	_, script := emittedFile(t, result.Artifacts, "run.sh")
	if !strings.HasPrefix(script, "#!/bin/sh\n") || strings.Contains(script, "app-zone") {
		t.Errorf("the script changed:\n%s", script)
	}
	_, list := emittedFile(t, result.Artifacts, "list.yaml")
	if strings.TrimSpace(list) != "- a\n- b" || strings.Contains(list, "app-zone") {
		t.Errorf("the sequence changed:\n%s", list)
	}
}

// TestHelmArtifactsNamespacePlacement_AnArtifactThatIsNotYAMLStillHalts keeps the
// halt on an artifact that does not parse, with a namespace declared.
func TestHelmArtifactsNamespacePlacement_AnArtifactThatIsNotYAMLStillHalts(t *testing.T) {
	t.Parallel()
	_, err := pipelinetest.BuildE(t, artifactsNamespaceInput("release-malformed.yaml"))
	if err == nil {
		t.Fatal("a malformed artifact built")
	}
	for _, want := range []string{`artifact "broken.yaml" template output is not valid YAML`} {
		if text := err.Error() + "\n" + cerrors.CauseChain(err); !strings.Contains(text, want) {
			t.Errorf("the halt does not say %q: %s", want, text)
		}
	}
}
