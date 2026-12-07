// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package analyzer

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// labelsInAuthorOrder builds a label set whose keys are deliberately not in
// alphabetical order, so a rendering that sorted or iterated a Go map would
// read differently from the order the author wrote.
func labelsInAuthorOrder() types.OrderedMap[string] {
	m := types.NewOrderedMap[string]()
	m.Set("example.com/tier", "gold")
	m.Set("example.com/a-first", "yes")
	return *m
}

const labelsInAuthorOrderRendered = "example.com/tier=gold, example.com/a-first=yes"

// labelEvidenceView answers the facts the three selector rules read, from one
// place, so the proofs below vary one value at a time.
type labelEvidenceView struct {
	constraint.GraphView
	labels types.OrderedMap[string]
}

func (labelEvidenceView) PerEdgeOriginFeatureType(string, string, string) string { return "" }
func (labelEvidenceView) FlattenedNodeComponentType(string) (string, bool) {
	return "core/service", true
}
func (labelEvidenceView) SocketSelector(string, string) string                { return "example.com/never=present" }
func (labelEvidenceView) PerEdgeResolvedTarget(string, string, string) string { return "target" }
func (v labelEvidenceView) NodeLabels(string) types.OrderedMap[string]        { return v.labels }
func (labelEvidenceView) AttachmentResolvedType(string, string) string        { return "core/feature" }
func (labelEvidenceView) FeatureAppliesTo(string) string                      { return "example.com/never=present" }
func (labelEvidenceView) FeatureAppliesToAnyOf(string) []types.SelectorTerm   { return nil }

type oneEdge struct{}

func (oneEdge) Edges() []constraint.EdgeInstance {
	return []constraint.EdgeInstance{{
		Node:   constraint.NodeInstance{ID: "consumer", SourceFile: "aggregate.yaml", AuthoredName: "consumer"},
		Socket: "upstream",
		Alias:  "target",
	}}
}

type oneAttachment struct{}

func (oneAttachment) Nodes() []constraint.NodeInstance {
	return []constraint.NodeInstance{{ID: "app", SourceFile: "aggregate.yaml", AuthoredName: "app"}}
}
func (oneAttachment) Attachments(string) []string { return []string{"metrics"} }

// theOneObjection fails unless exactly one objection was raised, naming the
// sentinel the rule was registered under.
func theOneObjection(t *testing.T, raised []constraint.Objection, err error, want error) constraint.Objection {
	t.Helper()
	if err != nil {
		t.Fatalf("traversal: %v", err)
	}
	if len(raised) != 1 {
		t.Fatalf("raised %d objection(s); want 1, so the detail below is the rule's own", len(raised))
	}
	if !errors.Is(raised[0].Sentinel(), want) {
		t.Fatalf("the objection carries %v; want %v", raised[0].Sentinel(), want)
	}
	return raised[0]
}

// TestSelectorViolationNamesTargetLabels proves both arms of the selector
// violation name the label set that failed the match, in the order the author
// wrote it, beside the constraint and the subject they already carried.
func TestSelectorViolationNamesTargetLabels(t *testing.T) {
	t.Parallel()
	view := constraint.GraphView(labelEvidenceView{labels: labelsInAuthorOrder()})

	t.Run("a socket's selector the target's labels do not satisfy", func(t *testing.T) {
		t.Parallel()
		raised, err := constraint.RunOnEdges(nil, oneEdge{}, view, EdgeTargetSatisfiesSocketSelector)
		got := theOneObjection(t, raised, err, ErrSelectorViolation())
		detail := got.Detail()
		for _, want := range []string{"example.com/never=present", "target", labelsInAuthorOrderRendered} {
			if !slices.ContainsFunc(detail, func(d string) bool { return strings.Contains(d, want) }) {
				t.Errorf("detail %q does not carry %s", detail, want)
			}
		}
	})

	t.Run("a Feature's applicability the component's labels do not satisfy", func(t *testing.T) {
		t.Parallel()
		raised, err := constraint.RunOnNodeAttachments(
			nil, oneAttachment{}, oneAttachment{}, view, AttachmentSatisfiesFeatureApplicability)
		got := theOneObjection(t, raised, err, ErrSelectorViolation())
		detail := got.Detail()
		for _, want := range []string{"example.com/never=present", "core/feature", "app", labelsInAuthorOrderRendered} {
			if !slices.ContainsFunc(detail, func(d string) bool { return strings.Contains(d, want) }) {
				t.Errorf("detail %q does not carry %s", detail, want)
			}
		}
	})
}

// TestSlotSelectorUnsatisfiedNamesFeatureLabels proves the slot rule names the
// labels of the Feature filling the slot, in author order, beside the
// constraint, the slot and the Feature's type.
func TestSlotSelectorUnsatisfiedNamesFeatureLabels(t *testing.T) {
	t.Parallel()
	check := constraint.Check[constraint.GraphView, constraint.NodeSubject]{
		Sentinel: ErrSlotSelectorUnsatisfied(),
		Severity: constraint.SeverityFatal,
		Run: func(_ constraint.GraphView, s constraint.NodeSubject) []constraint.Objection {
			return slotSelectorObjections(s, "example.com/never=present", labelsInAuthorOrder(),
				"core/secret-value", "correction", constraint.Captioned(captionDeclaredOnSlot, "identity"))
		},
	}
	raised, err := constraint.RunOnNodes(nil,
		enumeratedNodes{{ID: "app", SourceFile: "aggregate.yaml", AuthoredName: "app"}},
		constraint.GraphView(nil), check)
	got := theOneObjection(t, raised, err, ErrSlotSelectorUnsatisfied())
	detail := got.Detail()
	for _, want := range []string{"example.com/never=present", "identity", "core/secret-value", labelsInAuthorOrderRendered} {
		if !slices.ContainsFunc(detail, func(d string) bool { return strings.Contains(d, want) }) {
			t.Errorf("detail %q does not carry %s", detail, want)
		}
	}
}
