// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
)

// boundaryLocalsFacts answers the facts the two boundary-rooted locals checks
// read, for one attachment declared on one boundary, and panics on any other
// fact: it embeds the presentation interface with no value behind it.
type boundaryLocalsFacts struct {
	constraint.DescribedView

	scope    string
	declared []string
	text     map[string]string
}

func (f boundaryLocalsFacts) BoundaryAttachmentExecutionScope(_, _ string) string { return f.scope }

func (f boundaryLocalsFacts) BoundaryAttachmentDeclaredLocalsKeys(_, _ string) []string {
	return f.declared
}

func (f boundaryLocalsFacts) BoundaryAttachmentAuthoredLocals(_, _, key string) string {
	return f.text[key]
}

// boundaryLocalsAxes presents one boundary, its one attachment and the locals
// that attachment's FeatureRecipe declares.
type boundaryLocalsAxes struct{ keys []string }

func (boundaryLocalsAxes) Boundaries() []constraint.AuthoredCoordinate {
	return []constraint.AuthoredCoordinate{{Value: "prod"}}
}

func (boundaryLocalsAxes) BoundaryAttachments(string) []string { return []string{"audit"} }

func (a boundaryLocalsAxes) BoundaryAttachmentLocalsKeys(_, _ string) []constraint.AuthoredCoordinate {
	out := make([]constraint.AuthoredCoordinate, 0, len(a.keys))
	for _, k := range a.keys {
		out = append(out, constraint.AuthoredCoordinate{Value: k, SourceFile: "fr.yaml"})
	}
	return out
}

// TestBoundaryRootedLocalsRuleSkipsAnAttachmentWithoutBoundaryScope proves the two
// boundary-rooted locals checks speak only for an attachment whose FeatureRecipe
// generates once for the boundary. An attachment declared on a boundary whose
// FeatureRecipe states no scope generates per component, and the node-rooted
// checks already report its block once for each component; a boundary-rooted
// report on top of those would state one authored line once more than the build
// evaluates it.
func TestBoundaryRootedLocalsRuleSkipsAnAttachmentWithoutBoundaryScope(t *testing.T) {
	cases := []struct {
		name     string
		declared []string
		text     map[string]string
		check    constraint.Check[constraint.DescribedView, constraint.BoundaryAttachmentLocalsKeySubject]
		want     error
	}{
		{
			name:     "a forward reference",
			declared: []string{"first", "second"},
			text:     map[string]string{"first": "{{ .locals.second }}", "second": "x"},
			check:    BoundaryAttachmentLocalsEntryReadsNoLaterSibling,
			want:     ErrLocalsForwardReference(),
		},
		{
			name:     "a key the block never declares",
			declared: []string{"first"},
			text:     map[string]string{"first": "{{ .locals.nowhere }}"},
			check:    BoundaryAttachmentLocalsEntryReadsOnlyDeclaredSiblings,
			want:     ErrLocalsUnknownReference(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := func(scope string) []constraint.Objection {
				t.Helper()
				axes := boundaryLocalsAxes{keys: tc.declared}
				got, err := constraint.RunOnBoundaryAttachmentLocalsKeys(
					nil, axes, axes, axes,
					constraint.DescribedView(boundaryLocalsFacts{scope: scope, declared: tc.declared, text: tc.text}),
					tc.check,
				)
				if err != nil {
					t.Fatalf("the walk failed: %v", err)
				}
				return got
			}
			if got := run(executionScopeBoundary); len(got) != 1 {
				t.Fatalf("a boundary-scope attachment raised %d objection(s), want exactly 1", len(got))
			} else if !errors.Is(got[0].Sentinel(), tc.want) {
				t.Fatalf("the objection is %v, want %v", got[0].Sentinel(), tc.want)
			}
			for _, scope := range []string{"", "component"} {
				if got := run(scope); len(got) != 0 {
					t.Errorf("an attachment with scope %q raised %d boundary-rooted objection(s), want 0", scope, len(got))
				}
			}
		})
	}
}

// nodeLocalsFacts answers the facts the two node-rooted attachment locals checks
// read, for attachments on any node, and panics on any other fact.
type nodeLocalsFacts struct {
	constraint.DescribedView

	scope    string
	declared []string
	text     map[string]string
}

func (f nodeLocalsFacts) AttachmentExecutionScope(_, _ string) string { return f.scope }

func (f nodeLocalsFacts) AttachmentDeclaredLocalsKeys(_, _ string) []string { return f.declared }

func (f nodeLocalsFacts) AttachmentAuthoredLocals(_, _, key string) string { return f.text[key] }

// nodeLocalsAxes presents two nodes, each carrying one attachment whose
// FeatureRecipe declares the given locals.
type nodeLocalsAxes struct{ keys []string }

func (nodeLocalsAxes) Nodes() []constraint.NodeInstance {
	return []constraint.NodeInstance{
		{ID: "api", SourceFile: "aggregate.yaml", AuthoredName: "api"},
		{ID: "worker", SourceFile: "aggregate.yaml", AuthoredName: "worker"},
	}
}

func (nodeLocalsAxes) Attachments(string) []string { return []string{"audit"} }

func (a nodeLocalsAxes) AttachmentLocalsKeys(_, _ string) []constraint.AuthoredCoordinate {
	out := make([]constraint.AuthoredCoordinate, 0, len(a.keys))
	for _, k := range a.keys {
		out = append(out, constraint.AuthoredCoordinate{Value: k, SourceFile: "fr.yaml"})
	}
	return out
}

// TestNodeRootedLocalsRuleSkipsABoundaryScopeAttachment proves the two node-rooted
// locals checks speak only for an attachment that generates per component. A
// boundary-scope attachment's block is reported once by the boundary-rooted
// checks; the node set folds that attachment into every component the boundary
// holds, so a node-rooted report would state one authored line once for each of
// them on top of it.
func TestNodeRootedLocalsRuleSkipsABoundaryScopeAttachment(t *testing.T) {
	cases := []struct {
		name     string
		declared []string
		text     map[string]string
		check    constraint.Check[constraint.DescribedView, constraint.NodeAttachmentLocalsKeySubject]
		want     error
	}{
		{
			name:     "a forward reference",
			declared: []string{"first", "second"},
			text:     map[string]string{"first": "{{ .locals.second }}", "second": "x"},
			check:    AttachmentLocalsEntryReadsNoLaterSibling,
			want:     ErrLocalsForwardReference(),
		},
		{
			name:     "a key the block never declares",
			declared: []string{"first"},
			text:     map[string]string{"first": "{{ .locals.nowhere }}"},
			check:    AttachmentLocalsEntryReadsOnlyDeclaredSiblings,
			want:     ErrLocalsUnknownReference(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := func(scope string) []constraint.Objection {
				t.Helper()
				axes := nodeLocalsAxes{keys: tc.declared}
				got, err := constraint.RunOnNodeAttachmentLocalsKeys(
					nil, axes, axes, axes,
					constraint.DescribedView(nodeLocalsFacts{scope: scope, declared: tc.declared, text: tc.text}),
					tc.check,
				)
				if err != nil {
					t.Fatalf("the walk failed: %v", err)
				}
				return got
			}
			for _, scope := range []string{"", "component"} {
				got := run(scope)
				if len(got) != 2 {
					t.Fatalf("an attachment with scope %q raised %d node-rooted objection(s), want 1 per component (2)",
						scope, len(got))
				}
				if !errors.Is(got[0].Sentinel(), tc.want) {
					t.Fatalf("the objection is %v, want %v", got[0].Sentinel(), tc.want)
				}
			}
			if got := run(executionScopeBoundary); len(got) != 0 {
				t.Errorf("a boundary-scope attachment raised %d node-rooted objection(s), want 0", len(got))
			}
		})
	}
}
