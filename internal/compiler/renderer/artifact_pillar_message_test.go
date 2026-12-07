// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
)

// attachmentPillarFactStub answers the facts the FeatureRecipe-carried
// artifact-pillar rule reads, declaring neither pillar.
type attachmentPillarFactStub struct {
	constraint.HydratedView
	text string
}

func (s attachmentPillarFactStub) AttachmentArtifactTemplateText(node, attachment, artifact string) string {
	return s.text
}

func (attachmentPillarFactStub) AttachmentProviderArtifactTemplateDelimiters(node, attachment string) constraint.ArtifactTemplateDelimiters {
	return constraint.ArtifactTemplateDelimiters{Left: "{{", Right: "}}"}
}

func (attachmentPillarFactStub) AttachmentParsedWorkloadPresent(node, attachment string) bool {
	return false
}

func (attachmentPillarFactStub) AttachmentResolvedSourceDeclared(node, attachment string) bool {
	return false
}

// attachmentArtifactFixture enumerates one node carrying one attachment with one
// artifact entry.
type attachmentArtifactFixture struct{ node constraint.NodeInstance }

func (f attachmentArtifactFixture) Nodes() []constraint.NodeInstance {
	return []constraint.NodeInstance{f.node}
}

func (attachmentArtifactFixture) Attachments(node string) []string { return []string{"tls"} }

func (attachmentArtifactFixture) AttachmentArtifacts(node, attachment string) []constraint.AuthoredCoordinate {
	return []constraint.AuthoredCoordinate{{Value: "policy.yaml", SourceFile: "featurerecipes/tls.yaml"}}
}

// TestArtifactPillarMessageNamesNoSingleDocumentKind raises the condition once
// over a Recipe's artifact entry and once over a FeatureRecipe's, and reads the
// line an author is handed for each. Both name the pillar reference; neither calls
// the document at fault a Recipe, because the same sentence is raised over a
// FeatureRecipe's entries too.
func TestArtifactPillarMessageNamesNoSingleDocumentKind(t *testing.T) {
	t.Parallel()

	node := constraint.NodeInstance{
		ID: "web", SourceFile: "aggregate.yaml", AuthoredName: "web",
		SubsystemPath: "default", SynthesizedSubsystem: true,
	}
	const body = `image: {{ .workload }}`

	recipeFixture := artifactSiteFixture{
		nodes: []constraint.NodeInstance{node},
		artifacts: map[string][]constraint.AuthoredCoordinate{
			factKey("web"): {{Value: "policy.yaml", SourceFile: "recipes/app.yaml"}},
		},
	}
	recipeFacts := artifactPillarFactStub{
		text:            map[string]string{factKey("web", "policy.yaml"): body},
		delimiters:      map[string]constraint.ArtifactTemplateDelimiters{factKey("web"): {Left: "{{", Right: "}}"}},
		workloadPresent: map[string]bool{factKey("web"): false},
		sourceDeclared:  map[string]bool{factKey("web"): false},
	}
	fromRecipe, err := constraint.RunOnNodeArtifacts(
		nil, recipeFixture, recipeFixture, constraint.HydratedView(recipeFacts), ArtifactPillarDeclared,
	)
	if err != nil {
		t.Fatalf("recipe traversal: %v", err)
	}

	fr := attachmentArtifactFixture{node: node}
	fromFeatureRecipe, err := constraint.RunOnNodeAttachmentArtifacts(
		nil, fr, fr, fr, constraint.HydratedView(attachmentPillarFactStub{text: body}),
		AttachmentArtifactPillarDeclared,
	)
	if err != nil {
		t.Fatalf("featurerecipe traversal: %v", err)
	}

	for site, raised := range map[string][]constraint.Objection{
		"Recipe": fromRecipe, "FeatureRecipe": fromFeatureRecipe,
	} {
		if len(raised) != 1 {
			t.Fatalf("the %s-carried entry raised %d objection(s); want 1", site, len(raised))
		}
		line := constraint.ObjectionMessage(raised[0])
		if !strings.Contains(line, `".workload"`) {
			t.Errorf("the %s-carried line %q does not name the pillar reference", site, line)
		}
		if strings.Contains(line, "Recipe does not declare") {
			t.Errorf("the %s-carried line %q calls the document at fault a Recipe", site, line)
		}
	}
}
