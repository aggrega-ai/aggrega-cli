// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// exportedFactsStub answers the facts the rule reads and no other: the embedded view is
// nil, so any other read panics. scopes holds the attachments of the connecting node
// that read their targets' facts, with the scope each renders in.
type exportedFactsStub struct {
	constraint.DescribedView
	exported    string
	declares    bool
	attachments []string
	scopes      map[string]string
}

func (s exportedFactsStub) PerEdgeExportedComponent(string, string, string) string { return s.exported }
func (s exportedFactsStub) PerEdgeResolvedTarget(string, string, string) string    { return "suite" }
func (s exportedFactsStub) NodeDeclaresComponents(node string) bool {
	return node == "suite" && s.declares
}
func (s exportedFactsStub) MergedAttachmentNames(string) []string { return s.attachments }
func (s exportedFactsStub) AttachmentReadsTargetRenderFacts(_, attachment string) bool {
	_, reads := s.scopes[attachment]
	return reads
}
func (s exportedFactsStub) AttachmentExecutionScope(_, attachment string) string {
	return s.scopes[attachment]
}
func (s exportedFactsStub) NodeMappedRecipeReference(node string) (string, bool) {
	return node + "-chart:1.0.0", true
}

// TestComponentFactsRule_RefusesOnlyWhatIsReadAndCannotBeToldApart varies one thing at a
// time from the connection the rule refuses.
func TestComponentFactsRule_RefusesOnlyWhatIsReadAndCannotBeToldApart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		view exportedFactsStub
		want string
	}{
		{name: "read, and declared by no Recipe", want: `read by "inspect"`,
			view: exportedFactsStub{exported: "api", attachments: []string{"audit", "inspect"}, scopes: map[string]string{"inspect": ""}}},
		{name: "read by two", want: `read by "audit, inspect"`,
			view: exportedFactsStub{exported: "api", attachments: []string{"audit", "inspect"}, scopes: map[string]string{"inspect": "", "audit": "component"}}},
		{name: "the whole component",
			view: exportedFactsStub{attachments: []string{"inspect"}, scopes: map[string]string{"inspect": ""}}},
		{name: "a Recipe declaring components",
			view: exportedFactsStub{exported: "api", declares: true, attachments: []string{"inspect"}, scopes: map[string]string{"inspect": ""}}},
		{name: "attachments that read no target",
			view: exportedFactsStub{exported: "api", attachments: []string{"audit"}}},
		{name: "a reader that renders once for a boundary",
			view: exportedFactsStub{exported: "api", attachments: []string{"inspect"}, scopes: map[string]string{"inspect": executionScopeBoundary}}},
		{name: "no attachment", view: exportedFactsStub{exported: "api"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := runExportedComponentRenderFactsRule(context.Background(), tc.view,
				crossProviderLinkEdges{edges: []constraint.EdgeInstance{oneConnection("client", "apis", "main")}})
			if tc.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			var finding *cerrors.CompilerError
			if !errors.Is(err, ErrComponentFactsUnavailable()) || !errors.As(err, &finding) {
				t.Fatalf("got %v, want the connection refused", err)
			}
			text := cerrors.CauseChain(err)
			for _, want := range []string{tc.want, `connection "main"`, `target "suite"`, `exported component "api"`, `Recipe "suite-chart:1.0.0"`} {
				if !strings.Contains(text, want) {
					t.Errorf("the refusal does not carry %s: %s", want, text)
				}
			}
			if at := finding.Source().Locator; at != ".spec.components.client.uses.apis.main" {
				t.Errorf("the refusal is positioned at %q, want the connection's own entry", at)
			}
		})
	}
}
