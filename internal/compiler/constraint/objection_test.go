// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import (
	"slices"
	"strings"
	"testing"
)

// separatorBearingSites is one node carrying attachments a Release wrote: one
// whose own name carries the locator dialect's separator, one written under a
// component key a composition gave a component it contributed, and one whose
// position nothing truncates. The first wires a socket, so the socket axis is
// asked about a coordinate written beneath a name the locator cannot address.
func separatorBearingSites() recordedSites {
	app := NodeInstance{ID: "app", SourceFile: "aggregate.yaml", AuthoredName: "app"}
	return recordedSites{
		node:  app,
		names: []string{"a.b", "scrape", "plain"},
		sites: map[string]AttachmentSite{
			"a.b": AttachmentSiteInBlock(AuthoringDocumentRelease,
				AuthoredSite{ScopePath: "prod", Component: "app"}, "a.b", "release.yaml"),
			"scrape": AttachmentSiteInBlock(AuthoringDocumentRelease,
				AuthoredSite{ScopePath: "prod", Component: "mod.app"}, "scrape", "release.yaml"),
			"plain": AttachmentSiteInBlock(AuthoringDocumentRelease,
				AuthoredSite{ScopePath: "prod", Component: "app"}, "plain", "release.yaml"),
		},
		sockets: map[string][]string{"a.b": {"db"}},
	}
}

// renderedFinding is one objection as a reader is handed it: where it is
// positioned and the detail it renders.
type renderedFinding struct {
	locator string
	detail  []string
}

func renderedFindings(objections []Objection) []renderedFinding {
	out := make([]renderedFinding, 0, len(objections))
	for _, o := range objections {
		out = append(out, renderedFinding{locator: o.Locator(), detail: o.RenderedDetail()})
	}
	return out
}

// TestObjectionOverASeparatorBearingSubjectCarriesTheTruncatedCoordinate proves
// a finding over a subject whose locator gave up a coordinate names that
// coordinate, captioned by the subject's kind, when the rule raising it names
// nothing at all.
//
// The rules here caption nothing on purpose. A rule that names its subject's
// coordinates makes a finding look complete whether or not the framework would
// have completed it, so only a rule that forgets shows which of the two did.
//
// A Release writes an attachment's name as its author chooses, and the name may
// carry the separator the locator divides its segments with. The locator then
// stops at the block holding it, which tells the reader where to look and not
// which entry. The same holds beneath a component key a Release writes for a
// component a composition contributed: the key ends the locator, and the
// attachment written under it goes with it.
//
// INVARIANT: a coordinate a subject's kind spells on its locator path, and that
// the locator gave up, is named in the finding raised about the subject.
// CONSEQUENCE: without it, each rule over the kind has to remember to name what
// its position lost, and a rule that forgets reports a block and leaves the
// author to guess which entry inside it is at fault.
func TestObjectionOverASeparatorBearingSubjectCarriesTheTruncatedCoordinate(t *testing.T) {
	t.Parallel()

	fixture := separatorBearingSites()

	t.Run("an attachment, named whatever the rule raised", func(t *testing.T) {
		t.Parallel()

		raised, err := RunOnNodeAttachments(nil, fixture, fixture, traversalView{},
			Check[traversalView, NodeAttachmentSubject]{
				Sentinel: errRuleBroken,
				Severity: SeverityFatal,
				Run: func(_ traversalView, s NodeAttachmentSubject) []Objection {
					return []Objection{s.Raise(errRuleBroken)}
				},
			})
		if err != nil {
			t.Fatalf("the traversal returned %v with no cancellation signal supplied; want no error", err)
		}
		want := []renderedFinding{
			{locator: ".spec.boundaries.prod.components.app.features", detail: []string{`attachment "a.b"`}},
			{locator: ".spec.boundaries.prod.components", detail: []string{`attachment "scrape"`}},
			{locator: ".spec.boundaries.prod.components.app.features.plain"},
		}
		got := renderedFindings(raised)
		if !slices.EqualFunc(got, want, func(a, b renderedFinding) bool {
			return a.locator == b.locator && slices.Equal(a.detail, b.detail)
		}) {
			t.Errorf("the findings read\n  %+v\nwant\n  %+v\n"+
				"a locator stopped short of the attachment, so the finding is the only thing left to "+
				"name it; and a whole locator needs nothing named", got, want)
		}
		if message := ObjectionMessage(raised[0]); message != `rule broken (attachment "a.b")` {
			t.Errorf("the message reads %q; want the attachment named after the rule's wording", message)
		}
		// The coordinate completes how the finding reads, and is not a value the
		// rule supplied: a reader taking the rule's values by position finds none.
		if values := raised[0].Detail(); values != nil {
			t.Errorf("the rule's values read %q; want none — the rule supplied none", values)
		}
	})

	t.Run("a socket written beneath the attachment, named with it", func(t *testing.T) {
		t.Parallel()

		raised, err := RunOnNodeAttachmentSockets(nil, fixture, fixture, fixture, traversalView{},
			Check[traversalView, NodeAttachmentSocketSubject]{
				Sentinel: errRuleBroken,
				Severity: SeverityFatal,
				Run: func(_ traversalView, s NodeAttachmentSocketSubject) []Objection {
					return []Objection{s.Raise(errRuleBroken)}
				},
			})
		if err != nil {
			t.Fatalf("the traversal returned %v with no cancellation signal supplied; want no error", err)
		}
		if len(raised) != 1 {
			t.Fatalf("the traversal raised %d objection(s) over one wired socket; want 1", len(raised))
		}
		want := []string{`attachment "a.b"`, `socket "db"`}
		if got := raised[0].RenderedDetail(); !slices.Equal(got, want) {
			t.Errorf("the finding names %q; want %q — the locator stopped at the attachment, so the "+
				"socket under it went with it", got, want)
		}
	})

	t.Run("a configuration leaf, named whole however many keys it spans", func(t *testing.T) {
		t.Parallel()

		f := attachmentLeafFixture(composedNode, authoredKeyInfra, "tls.cert",
			"releases/prod.yaml", AuthoredSite{ScopePath: "prod", Component: "billing.api"})
		o := oneAttachmentLeaf(t, f).Raise(errRuleBroken)
		want := []string{`attachment "audit"`, `pillar "infra"`, `key "tls.cert"`}
		if got := o.RenderedDetail(); !slices.Equal(got, want) {
			t.Errorf("the finding names %q; want %q", got, want)
		}

		// The same leaf on an entry naming no component: its levels are keys the
		// locator spells one under the next, so nothing was given up.
		whole := attachmentLeafFixture(plainNode, authoredKeyInfra, "tls.cert",
			"releases/prod.yaml", AuthoredSite{ScopePath: "prod"})
		o = oneAttachmentLeaf(t, whole).Raise(errRuleBroken)
		if got := o.RenderedDetail(); got != nil {
			t.Errorf("the finding names %q over a locator that spells every key; want nothing", got)
		}
	})

	t.Run("an artifact's filename", func(t *testing.T) {
		t.Parallel()

		f := traversalFixture{
			nodes: []NodeInstance{webNode},
			artifacts: map[string][]AuthoredCoordinate{
				fixtureKey("web"): {{Value: "config.yaml", SourceFile: "recipes/app.yaml"}},
			},
		}
		raised, err := RunOnNodeArtifacts(nil, f, f, traversalView{},
			Check[traversalView, NodeArtifactSubject]{
				Sentinel: errRuleBroken,
				Severity: SeverityFatal,
				Run: func(_ traversalView, s NodeArtifactSubject) []Objection {
					return []Objection{s.Raise(errRuleBroken)}
				},
			})
		if err != nil {
			t.Fatalf("the traversal returned %v with no cancellation signal supplied; want no error", err)
		}
		if len(raised) != 1 {
			t.Fatalf("the traversal raised %d objection(s) over one artifact; want 1", len(raised))
		}
		if got, want := ObjectionMessage(raised[0]), `rule broken (artifact "config.yaml")`; got != want {
			t.Errorf("the message reads %q; want %q", got, want)
		}
	})
}

// TestAFindingNamingItsCoordinateIsNotHandedASecondCopy proves a rule that names
// a coordinate its locator gave up, under any caption or none, reads it once.
//
// The rules over a kind name their coordinates in more than one way: bare,
// because the registered wording already says what the value is, or under a
// caption of the rule's own choosing. Which caption the rule chose is the rule's
// grammar, so the decision is made on the value the rule supplied rather than on
// how either copy would read.
//
// INVARIANT: a finding never names one coordinate twice.
// CONSEQUENCE: a rule that already names its coordinate would read it twice, once
// in its own words and once in the kind's.
func TestAFindingNamingItsCoordinateIsNotHandedASecondCopy(t *testing.T) {
	t.Parallel()

	fixture := separatorBearingSites()
	for _, tc := range []struct {
		name  string
		raise func(NodeAttachmentSubject) Objection
		want  []string
	}{
		{
			name: "under the kind's own caption",
			raise: func(s NodeAttachmentSubject) Objection {
				return s.RaiseWith(errRuleBroken, Captioned("attachment", s.AttachmentName()))
			},
			want: []string{`attachment "a.b"`},
		},
		{
			name: "under a caption of the rule's own",
			raise: func(s NodeAttachmentSubject) Objection {
				return s.RaiseWith(errRuleBroken, Captioned("feature", s.AttachmentName()))
			},
			want: []string{`feature "a.b"`},
		},
		{
			name: "bare, because the rule's wording names it",
			raise: func(s NodeAttachmentSubject) Objection {
				return s.Raise(errRuleBroken, s.AttachmentName())
			},
			want: []string{`"a.b"`},
		},
		{
			name: "as the element a raise is positioned at",
			raise: func(s NodeAttachmentSubject) Objection {
				return s.RaiseAt(errRuleBroken, s.AttachmentName())
			},
			want: []string{`"a.b"`},
		},
		{
			name: "beside a value of the rule's own, which the coordinate follows",
			raise: func(s NodeAttachmentSubject) Objection {
				return s.RaiseWithAdvice(errRuleBroken, "Rename it.", Uncaptioned("core/token"))
			},
			want: []string{`"core/token"`, `attachment "a.b"`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			raised, err := RunOnNodeAttachments(nil, fixture, fixture, traversalView{},
				Check[traversalView, NodeAttachmentSubject]{
					Sentinel: errRuleBroken,
					Severity: SeverityFatal,
					Run: func(_ traversalView, s NodeAttachmentSubject) []Objection {
						if s.AttachmentName() != "a.b" {
							return nil
						}
						return []Objection{tc.raise(s)}
					},
				})
			if err != nil {
				t.Fatalf("the traversal returned %v with no cancellation signal supplied; want no error", err)
			}
			if len(raised) != 1 {
				t.Fatalf("the traversal raised %d objection(s) over one attachment; want 1", len(raised))
			}
			got := raised[0].RenderedDetail()
			if !slices.Equal(got, tc.want) {
				t.Errorf("the finding names %q; want %q", got, tc.want)
			}
			if n := strings.Count(strings.Join(got, ", "), `"a.b"`); n != 1 {
				t.Errorf("the finding names the attachment %d time(s) in %q; want once", n, got)
			}
		})
	}
}
