// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package helmcore_test

import (
	"strings"
	"testing"

	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/helmcore"
)

func artifactFile(name, content string) helmcore.ArtifactFile {
	return helmcore.ArtifactFile{Name: name, Content: []byte(content)}
}

const (
	configMapNoNamespace = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: settings\ndata:\n  k: v\n"
	configMapPinned      = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: settings\n  namespace: elsewhere\ndata:\n  k: v\n"
	clusterRoleNoNs      = "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata:\n  name: reader\nrules: []\n"
)

// TestPlaceArtifacts_PlacesANamespacedResourceWritingNone places a ConfigMap that
// writes no namespace into the declared one and keeps every other byte the file
// carries except the new line.
func TestPlaceArtifacts_PlacesANamespacedResourceWritingNone(t *testing.T) {
	t.Parallel()
	out, adv, err := helmcore.PlaceArtifactNamespaces("shop", []helmcore.ArtifactFile{artifactFile("a.yaml", configMapNoNamespace)}, 2)
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	want := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: settings\n  namespace: shop\ndata:\n  k: v\n"
	if string(out[0]) != want {
		t.Errorf("placed body:\n%s\nwant:\n%s", out[0], want)
	}
	if len(adv) != 0 {
		t.Errorf("a built-in kind raised advisories: %v", adv)
	}
}

// TestPlaceArtifacts_KeepsANamespaceTheResourceWrites keeps a namespace the
// document writes, whatever it is, and the file byte for byte.
func TestPlaceArtifacts_KeepsANamespaceTheResourceWrites(t *testing.T) {
	t.Parallel()
	out, _, err := helmcore.PlaceArtifactNamespaces("shop", []helmcore.ArtifactFile{artifactFile("a.yaml", configMapPinned)}, 2)
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if string(out[0]) != configMapPinned {
		t.Errorf("a resource writing its own namespace was changed:\n%s", out[0])
	}
}

// TestPlaceArtifacts_LeavesAClusterScopedKindWithoutOne leaves a cluster-scoped
// kind as written.
func TestPlaceArtifacts_LeavesAClusterScopedKindWithoutOne(t *testing.T) {
	t.Parallel()
	out, adv, err := helmcore.PlaceArtifactNamespaces("shop", []helmcore.ArtifactFile{artifactFile("a.yaml", clusterRoleNoNs)}, 2)
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if string(out[0]) != clusterRoleNoNs || len(adv) != 0 {
		t.Errorf("cluster-scoped kind changed or advised: %q %v", out[0], adv)
	}
}

// TestPlaceArtifacts_LeavesAKindNothingClassifiesAndReportsItOnce leaves two
// resources of a custom kind with no definition among the artifacts and reports
// the kind once, naming the artifacts as where a definition would have been.
func TestPlaceArtifacts_LeavesAKindNothingClassifiesAndReportsItOnce(t *testing.T) {
	t.Parallel()
	body := "apiVersion: example.org/v1\nkind: Thing\nmetadata:\n  name: a\n---\napiVersion: example.org/v1\nkind: Thing\nmetadata:\n  name: b\n"
	out, adv, err := helmcore.PlaceArtifactNamespaces("shop", []helmcore.ArtifactFile{artifactFile("a.yaml", body)}, 2)
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if string(out[0]) != body {
		t.Errorf("an unclassifiable kind was changed:\n%s", out[0])
	}
	if len(adv) != 1 {
		t.Fatalf("want one advisory, got %v", adv)
	}
	for _, want := range []string{`kind "Thing" in API group "example.org"`, `namespace "shop"`, "this node's artifacts"} {
		if !strings.Contains(adv[0].Message, want) {
			t.Errorf("advisory %q does not contain %q", adv[0].Message, want)
		}
	}
	if adv[0].Severity != abi.SeverityWarn {
		t.Errorf("advisory severity %v, want warn", adv[0].Severity)
	}
}

// TestPlaceArtifacts_ClassifiesACustomKindByADefinitionInAnotherFile places a
// resource of a custom kind whose CustomResourceDefinition is another file of the
// same node.
func TestPlaceArtifacts_ClassifiesACustomKindByADefinitionInAnotherFile(t *testing.T) {
	t.Parallel()
	crd := "apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata:\n  name: things.example.org\nspec:\n  group: example.org\n  scope: Namespaced\n  names:\n    kind: Thing\n    plural: things\n"
	thing := "apiVersion: example.org/v1\nkind: Thing\nmetadata:\n  name: a\n"
	out, adv, err := helmcore.PlaceArtifactNamespaces("shop", []helmcore.ArtifactFile{artifactFile("thing.yaml", thing), artifactFile("crd.yaml", crd)}, 2)
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if !strings.Contains(string(out[0]), "  namespace: shop\n") || len(adv) != 0 {
		t.Errorf("custom kind not placed: %q %v", out[0], adv)
	}
	if string(out[1]) != crd {
		t.Errorf("the definition (cluster-scoped) was changed: %q", out[1])
	}
}

// TestPlaceArtifacts_PlacesEachDocumentOfAMultiDocumentFile places the resources
// of one file that need it and leaves the pinned one.
func TestPlaceArtifacts_PlacesEachDocumentOfAMultiDocumentFile(t *testing.T) {
	t.Parallel()
	body := configMapNoNamespace + "---\n" + configMapPinned
	out, _, err := helmcore.PlaceArtifactNamespaces("shop", []helmcore.ArtifactFile{artifactFile("a.yaml", body)}, 2)
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	got := string(out[0])
	if strings.Count(got, "namespace: shop") != 1 || strings.Count(got, "namespace: elsewhere") != 1 || strings.Count(got, "---\n") != 1 {
		t.Errorf("multi-document placement:\n%s", got)
	}
}

// TestPlaceArtifacts_NoDeclaredNamespaceLeavesEveryByteAsWritten places nothing
// and parses nothing where the Release declares no namespace.
func TestPlaceArtifacts_NoDeclaredNamespaceLeavesEveryByteAsWritten(t *testing.T) {
	t.Parallel()
	notYAML := "kind: [unclosed\n"
	out, adv, err := helmcore.PlaceArtifactNamespaces("", []helmcore.ArtifactFile{artifactFile("a.yaml", configMapNoNamespace), artifactFile("b.yaml", notYAML)}, 2)
	if err != nil || len(adv) != 0 {
		t.Fatalf("err=%v advisories=%v", err, adv)
	}
	if string(out[0]) != configMapNoNamespace || string(out[1]) != notYAML {
		t.Errorf("bytes changed with no namespace declared: %q %q", out[0], out[1])
	}
}

// TestPlaceArtifacts_AFileHoldingNoResourceIsLeftAsWritten leaves a script body, a
// YAML sequence, a bare scalar and text that is not YAML exactly as given, with
// no halt and no advisory, while the resource beside them is placed and a
// ConfigMap in the same node still classifies and places.
func TestPlaceArtifacts_AFileHoldingNoResourceIsLeftAsWritten(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"script":   "#!/bin/sh\necho \"hello: world\"\nexit 0\n",
		"sequence": "- a\n- b\n",
		"scalar":   "just text\n",
		"notyaml":  "kind: [unclosed\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, adv, err := helmcore.PlaceArtifactNamespaces("shop", []helmcore.ArtifactFile{
				artifactFile("odd", body), artifactFile("cm.yaml", configMapNoNamespace),
			}, 2)
			if err != nil || len(adv) != 0 {
				t.Fatalf("err=%v advisories=%v; a file holding no resource must not halt or be reported", err, adv)
			}
			if string(out[0]) != body {
				t.Errorf("the file changed: %q", out[0])
			}
			if !strings.Contains(string(out[1]), "  namespace: shop\n") {
				t.Errorf("the ConfigMap beside it was not placed: %q", out[1])
			}
		})
	}
}
