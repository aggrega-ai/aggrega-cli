// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

// The explain-error tool answers with the shared explanation of the condition a
// diagnostic named, and says so when it cannot add the walk-through.
//
// What these cases cover that a cross-surface comparison cannot: the pages are
// read at THIS session's bundle coordinates. A comparison against another surface
// runs where no session pins a bundle, so it cannot tell a read at the session's
// coordinates from a read at coordinates derived a second time — and the negative
// control below is the case that separates them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"oras.land/oras-go/v2/content/memory"

	"github.com/aggrega-ai/aggrega-cli/internal/compilerops"
	"github.com/aggrega-ai/aggrega-cli/internal/haltref"
	"github.com/aggrega-ai/aggrega-cli/internal/pullops"
	"github.com/aggrega-ai/aggrega-cli/pkg/docscache"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
)

// haltFixtureHeading is the heading the fixture halting-conditions page documents
// the probe condition under.
const haltFixtureHeading = "The bundle carries no page at the path asked for"

// haltProbe returns a condition this binary really declares, with both of its
// codes and the sentence its diagnostics open with.
//
// It is read off an accessor rather than quoted, so the case names a condition
// that exists at the moment it runs. Quoting a number would pin these cases to
// one package's allocation and turn a legitimate renumbering into a failure here.
func haltProbe(t *testing.T) (short, code, message string) {
	t.Helper()
	probe := docscache.ErrPageNotFound()
	short, ok := cerrors.ShortCodeOf(probe)
	if !ok {
		t.Fatal("the probe condition reports no short code, so these cases would assert nothing")
	}
	code, ok = cerrors.CodeOf(probe)
	if !ok {
		t.Fatal("the probe condition reports no descriptive code, so these cases would assert nothing")
	}
	return short, code, probe.Error()
}

// haltDiagnostic renders a diagnostic in the shape a build prints one: the
// bracketed head carrying the category and the condition's short code, then the
// message.
//
// The code has to arrive inside a diagnostic rather than on its own, because that
// is what this surface is handed — a caller here pastes what a build gave it.
func haltDiagnostic(short, message string) string {
	return "[CATALOG_ERROR " + short + "] recipe.yaml: " + message
}

// haltFixturePages renders the two published pages in the shape the generator
// writes them: the reference resolving the condition under both of its codes, and
// the halting-conditions page documenting it under a heading, with a generated
// region pairing the code with that heading.
func haltFixturePages(short, code, sentence string) []docsFixturePage {
	return []docsFixturePage{
		{haltref.ReferencePagePath, "# Error sentinels\n\n" +
			"## " + haltref.ExplanationHeading + "\n\n" +
			"<!-- BEGIN GENERATED: " + haltref.ReferenceRegionID + " -->\n" +
			"| Code | Condition | Message |\n| --- | --- | --- |\n" +
			"| `" + short + "` | `" + code + "` | `" + sentence + "` |\n" +
			"<!-- END GENERATED: " + haltref.ReferenceRegionID + " -->\n"},
		{haltref.PagePath, "# Fatal Halts\n\n" +
			"## When reading documentation\n\n" +
			"### " + haltFixtureHeading + "\n\n" +
			"The bundle predates the page, or the path asked for is not the one it is published under.\n\n" +
			"## Finding a halt from the short code the build printed\n\n" +
			"<!-- BEGIN GENERATED: " + haltref.RegionID + " -->\n" +
			"| Short code | Opens with | Documented under |\n| --- | --- | --- |\n" +
			"| `" + short + "` | `" + sentence + "` | " + haltFixtureHeading + " |\n" +
			"<!-- END GENERATED: " + haltref.RegionID + " -->\n"},
	}
}

// pinnedDocsServer returns a server over a workspace, pinned to the fixture
// bundle coordinates and reading the bundle from the cache root given.
//
// The pin is what makes an assertion about the coordinates possible: unpinned,
// the reference is derived from the workspace's registry and the version from the
// binary's own build identity, so a case asserting which bundle was looked for
// would be asserting values the implementation chose rather than values it was
// given.
func pinnedDocsServer(t *testing.T, ws, root string) *server {
	t.Helper()
	return &server{
		out:               io.Discard,
		logw:              io.Discard,
		serverVersion:     docsTestVersion,
		launchRoot:        ws,
		docsRoot:          root,
		docsBundleRef:     docsTestRef,
		docsBundleVersion: docsTestVersion,
	}
}

// seedHaltDocsWorkspace caches a bundle carrying the halting-conditions pages in
// a cache root of this test's own and returns a server over a fresh workspace,
// pinned to it.
func seedHaltDocsWorkspace(t *testing.T, pages []docsFixturePage) *server {
	t.Helper()
	root := t.TempDir()

	store := memory.New()
	if _, err := oci.Push(context.Background(), store, docsTestVersion, oci.MediaTypeDocs, docsBundleTar(t, pages), nil); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if _, err := docscache.ResolveAndCache(context.Background(), store, docsTestRef, docsTestVersion, root, nil); err != nil {
		t.Fatalf("ResolveAndCache: %v", err)
	}

	return pinnedDocsServer(t, t.TempDir(), root)
}

// explainErrorPayload calls the tool and returns its decoded structured payload
// beside the text block.
func explainErrorPayload(t *testing.T, s *server, args explainErrorArgs) (explainErrorResult, string) {
	t.Helper()
	res := callTool(t, s, "explain-error", args)
	if res.IsError {
		t.Fatalf("explain-error reported error: %s", res.Content[0].Text)
	}
	var payload explainErrorResult
	if err := json.Unmarshal(res.StructuredContent, &payload); err != nil {
		t.Fatalf("unmarshal explain-error payload: %v", err)
	}
	return payload, res.Content[0].Text
}

// TestExplainErrorCarriesThePublishedWalkThrough is the primary in-package proof:
// a diagnostic carrying a real short code is answered with the condition and the
// entry the published page documents it under, not with a path to a document.
func TestExplainErrorCarriesThePublishedWalkThrough(t *testing.T) {
	t.Parallel()
	short, code, sentence := haltProbe(t)
	s := seedHaltDocsWorkspace(t, haltFixturePages(short, code, sentence))

	payload, text := explainErrorPayload(t, s, explainErrorArgs{
		Message: haltDiagnostic(short, sentence),
		Kind:    "recipe",
	})

	if payload.Condition == nil {
		t.Fatalf("the answer carries no condition, so the code in the diagnostic resolved to nothing; note: %q", payload.Note)
	}
	// The condition's own three facts, compared against the accessors rather than
	// against anything the answer supplied.
	if payload.Condition.ShortCode != short || payload.Condition.Code != code || payload.Condition.Message != sentence {
		t.Errorf("the answer reports a different condition than the registry declares:\n"+
			"got  %s / %s / %s\nwant %s / %s / %s",
			payload.Condition.ShortCode, payload.Condition.Code, payload.Condition.Message, short, code, sentence)
	}
	if payload.Reference != haltref.ExplanationURL() {
		t.Errorf("reference = %q; want the same address a diagnostic's pointer carries (%q)",
			payload.Reference, haltref.ExplanationURL())
	}

	// The walk-through arrived, so nothing is missing and the note has nothing to
	// report. Asserting the pair is what separates a real answer from one that
	// returned the condition and quietly dropped the prose.
	if len(payload.Entries) != 1 {
		t.Fatalf("got %d published entries, want the one the page documents this condition under: %+v",
			len(payload.Entries), payload.Entries)
	}
	if payload.Entries[0].Heading != haltFixtureHeading {
		t.Errorf("entry heading = %q, want %q", payload.Entries[0].Heading, haltFixtureHeading)
	}
	if payload.Note != "" {
		t.Errorf("the walk-through was reported missing while %d entries arrived: %q", len(payload.Entries), payload.Note)
	}

	// The prose block and the structured entries are the same answer, so the entry
	// the payload names has to be present in the text a reader is shown.
	if !strings.Contains(text, payload.Entries[0].Body) {
		t.Errorf("the text block omits the entry the payload carries:\n--- text ---\n%s\n--- entry ---\n%s",
			text, payload.Entries[0].Body)
	}
	// The pointer to the kind's authoring contract is unaffected by any of this: it
	// answers a different question — where to read the contract for the thing that
	// failed — and both belong on the answer.
	if payload.DocPointer != haltref.PublishedURL(docEntityDir+"recipe.md") {
		t.Errorf("doc pointer = %q, want the recipe language-reference page's published address", payload.DocPointer)
	}
}

// TestExplainErrorSaysWhyTheWalkThroughIsMissing is the page-less case, and the
// failure mode it exists for is silence: a surface that omitted the section would
// leave a reader believing no explanation had ever been written.
//
// The condition itself is declared inside the binary, so it is answered with no
// bundle at all — which is what makes the note a statement about the walk-through
// rather than about the whole reply.
func TestExplainErrorSaysWhyTheWalkThroughIsMissing(t *testing.T) {
	t.Parallel()
	short, code, sentence := haltProbe(t)
	// An empty workspace and an empty cache root: no bundle cached, and this
	// surface acquires at the start of the run rather than here, so nothing is
	// fetched.
	s := pinnedDocsServer(t, t.TempDir(), t.TempDir())

	payload, text := explainErrorPayload(t, s, explainErrorArgs{Message: haltDiagnostic(short, sentence)})

	if payload.Condition == nil {
		t.Fatal("the condition is declared inside the binary and does not depend on the documentation, " +
			"yet the answer carries none")
	}
	if payload.Condition.ShortCode != short || payload.Condition.Code != code || payload.Condition.Message != sentence {
		t.Errorf("the answer reports a different condition than the registry declares:\n"+
			"got  %s / %s / %s\nwant %s / %s / %s",
			payload.Condition.ShortCode, payload.Condition.Code, payload.Condition.Message, short, code, sentence)
	}
	if len(payload.Entries) != 0 {
		t.Errorf("a session with no documentation to read produced %d published entries: %+v",
			len(payload.Entries), payload.Entries)
	}
	if payload.Note == "" {
		t.Fatal("the walk-through is absent and the answer says nothing about it, which reads to a " +
			"caller as though no explanation existed")
	}
	// The reason has to name the artifact rather than report that something was not
	// found, and it has to reach the prose as well as the payload — a caller reading
	// only the text block is the one most likely to conclude nothing exists.
	for _, want := range []string{docsTestRef, docsTestVersion, haltref.PublishedPath(haltref.PagePath)} {
		if !strings.Contains(payload.Note, want) {
			t.Errorf("the note omits %q, so it does not say what was missing: %s", want, payload.Note)
		}
	}
	if !strings.Contains(text, payload.Note) {
		t.Errorf("the note reaches the payload and not the prose:\n--- text ---\n%s\n--- note ---\n%s",
			text, payload.Note)
	}
}

// explainRetiredProbe is a short code the retirement record holds, and
// explainUnregisteredProbe one that is shaped like a code and is neither registered
// nor retired.
//
// Both are quoted rather than read off an accessor because there is nothing to read
// them off: the retirement record answers a lookup — is THIS number retired — and
// enumerates nothing, deliberately, since a retired number is a positive
// declaration rather than a gap in a sequence. Both quotes are checked against the
// registry and the record before they are used, so a case pointed at a number whose
// status changed fails saying so rather than quietly measuring nothing.
const (
	explainRetiredProbe      = "E0157"
	explainUnregisteredProbe = "E0000"
)

// TestExplainErrorDiscriminatesASpentNumberFromAnUnrecognisedOne is the pin on what
// the answer adds when nothing resolves, and the two codes are opposites.
//
// A short code that named a condition once is a fact about the number, and every
// other surface reports it, so this one carries that refusal as its note. A run of
// characters that merely looks like a code — under no registration and in no
// retirement record — is not a fact about the diagnostic, so the answer adds nothing
// to it. Both directions are pinned because a repair aimed at the first that also
// fired on the second would start asserting something about every code-shaped token
// a caller happened to paste.
//
// Each code runs twice, against a workspace holding the published pages and against
// one holding nothing, and the pair discriminates rather than decorates: a spent
// number is answered out of a declaration and reads no pages at all, so a change
// that consulted the documentation first would reach the empty workspace with a
// combined refusal and fail that row alone.
func TestExplainErrorDiscriminatesASpentNumberFromAnUnrecognisedOne(t *testing.T) {
	t.Parallel()
	short, code, sentence := haltProbe(t)

	note, retired := cerrors.RetiredShortCode(explainRetiredProbe)
	if !retired {
		t.Fatalf("%s is not in the retirement record, so this case no longer exercises a spent "+
			"number; point it at one that is retired", explainRetiredProbe)
	}
	// Built from the retirement record and the refusal's own type, neither of which
	// this surface reads to compose an answer — so a reworded sentence fails here
	// instead of moving both sides of the comparison at once.
	spent := (&haltref.RetiredCodeError{ShortCode: explainRetiredProbe, Note: note}).Error()

	if _, err := haltref.Resolve(explainUnregisteredProbe); err == nil {
		t.Fatalf("%s resolves to a condition, so the silent rows no longer exercise an unrecognised "+
			"code; point them at one nothing declares", explainUnregisteredProbe)
	}
	if _, alsoRetired := cerrors.RetiredShortCode(explainUnregisteredProbe); alsoRetired {
		t.Fatalf("%s is in the retirement record, so the silent rows are measuring the other case",
			explainUnregisteredProbe)
	}

	for _, tc := range []struct {
		name     string
		code     string
		seeded   bool
		wantNote string
	}{
		{"a spent number, with the pages cached", explainRetiredProbe, true, spent},
		{"a spent number, with no documentation at all", explainRetiredProbe, false, spent},
		{"an unrecognised code, with the pages cached", explainUnregisteredProbe, true, ""},
		{"an unrecognised code, with no documentation at all", explainUnregisteredProbe, false, ""},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			s := pinnedDocsServer(t, t.TempDir(), t.TempDir())
			if tc.seeded {
				s = seedHaltDocsWorkspace(t, haltFixturePages(short, code, sentence))
			}

			diagnostic := haltDiagnostic(tc.code, "what a build reported")
			payload, text := explainErrorPayload(t, s, explainErrorArgs{Message: diagnostic, Kind: "recipe"})

			if payload.Note != tc.wantNote {
				t.Errorf("note = %q\nwant %q", payload.Note, tc.wantNote)
			}
			// Nothing resolved on any row, so none of them may report a condition: a
			// caller would render one whose every value is blank as an answer.
			if payload.Condition != nil {
				t.Errorf("%s was reported as a condition: %+v", tc.code, *payload.Condition)
			}
			if len(payload.Entries) != 0 {
				t.Errorf("%s carried %d published entries: %+v", tc.code, len(payload.Entries), payload.Entries)
			}
			if payload.Reference != "" {
				t.Errorf("%s carried the address a condition is published at: %q", tc.code, payload.Reference)
			}

			// The prose is the diagnostic, whatever the note carries, and the pointer,
			// composed here rather than read back from the surface that wrote it.
			want := diagnostic
			if tc.wantNote != "" {
				want += "\n\n" + tc.wantNote
			}
			want += "\n\nSee: " + haltref.PublishedURL(docEntityDir+"recipe.md")
			if payload.Guidance != want {
				t.Errorf("the prose is not the diagnostic, the note and the pointer.\n--- got ---\n%s\n"+
					"--- want ---\n%s", payload.Guidance, want)
			}
			if text != payload.Guidance {
				t.Errorf("the text block and the payload's prose differ.\n--- text ---\n%s\n"+
					"--- payload ---\n%s", text, payload.Guidance)
			}
		})
	}
}

// TestExplainErrorReadsTheSessionsOwnBundle is the negative control that separates
// a read at this session's coordinates from a read at coordinates derived a second
// time.
//
// The workspace holds a bundle carrying the pages. The session is pinned to a
// different version of it — the state a session pinned to a bundle it cannot see
// is in — so an answer carrying entries would mean the read went looking somewhere
// the session never named. Without this case, a loader deriving its own
// coordinates would satisfy every other assertion here.
func TestExplainErrorReadsTheSessionsOwnBundle(t *testing.T) {
	t.Parallel()
	short, _, sentence := haltProbe(t)
	s := seedHaltDocsWorkspace(t, haltFixturePages(haltProbe(t)))

	// The positive control: at the session's own coordinates the pages are found.
	// Without it the assertion below would hold just as well over a bundle that was
	// never cached at all.
	warm, _ := explainErrorPayload(t, s, explainErrorArgs{Message: haltDiagnostic(short, sentence)})
	if len(warm.Entries) == 0 {
		t.Fatalf("the pages are not readable at the session's own coordinates, so this case cannot "+
			"measure anything; note: %q", warm.Note)
	}

	s.docsBundleVersion = docsTestVersion + "-not-cached"
	cold, _ := explainErrorPayload(t, s, explainErrorArgs{Message: haltDiagnostic(short, sentence)})
	if len(cold.Entries) != 0 {
		t.Errorf("the session is pinned to %s and the answer still carried %d published entries, so the "+
			"read resolved coordinates the session never named", s.docsBundleVersion, len(cold.Entries))
	}
	if !strings.Contains(cold.Note, s.docsBundleVersion) {
		t.Errorf("the note does not name the bundle version the session is pinned to (%s): %s",
			s.docsBundleVersion, cold.Note)
	}
}

// TestAPointerNamesAKindsPageOrAPageOutrightThroughOneLine pins the ways a
// refusal selects the page it closes with, and that every one closes with the
// same line, naming the page by the address the published documentation serves
// it at.
//
// The kind rows are the control: a kind with a page is sent to it, and no kind is
// sent to the index, byte for byte. The page rows are the refusals whose fix no
// kind's page teaches. The workspace row is a refusal of the workspace a call
// resolves, sent to the page teaching which workspace a call is answered in
// although its caller names a kind with a page of its own; the kind row above it
// with the same kind is what makes that row discriminate.
//
// The addresses are written out rather than derived, so a change to how a page
// is addressed fails here instead of moving both sides of the comparison.
func TestAPointerNamesAKindsPageOrAPageOutrightThroughOneLine(t *testing.T) {
	const diagnostic = "the operation did not complete"
	for _, tc := range []struct {
		scenario string
		got      string
		want     string
	}{
		{
			scenario: "a kind with a page of its own",
			got:      explainDiagnostic(diagnostic, "recipe"),
			want:     diagnostic + "\n\nSee: https://aggrega.ai/docs/language-reference/entities/recipe/",
		},
		{
			scenario: "no kind at all",
			got:      explainDiagnostic(diagnostic, ""),
			want:     diagnostic + "\n\nSee: https://aggrega.ai/docs/language-reference/",
		},
		{
			scenario: "a page named outright",
			got:      explainDiagnosticAt(diagnostic, docServerReference),
			want:     diagnostic + "\n\nSee: https://aggrega.ai/docs/language-reference/cli/aggrega-mcp/",
		},
		{
			scenario: "a tool failure selecting by kind",
			got:      explainToolError("It stopped.", errors.New(diagnostic), ""),
			want:     "It stopped.\n\n" + diagnostic + "\n\nSee: https://aggrega.ai/docs/language-reference/",
		},
		{
			scenario: "a tool failure selecting a kind with a page of its own",
			got:      explainToolError("It stopped.", errors.New(diagnostic), "component"),
			want: "It stopped.\n\n" + diagnostic +
				"\n\nSee: https://aggrega.ai/docs/language-reference/entities/component/",
		},
		{
			scenario: "a refusal of the workspace the call resolves, whatever kind its caller names",
			got:      explainToolError("It stopped.", toolWorkspaceRefusal(errors.New(diagnostic)), "component"),
			want: "It stopped.\n\nresolve workspace: " + diagnostic +
				"\n\nSee: https://aggrega.ai/docs/language-reference/cli/aggrega-mcp/",
		},
		{
			scenario: "a tool failure naming its page outright",
			got:      explainToolErrorAt("It stopped.", errors.New(diagnostic), docServerReference),
			want:     "It stopped.\n\n" + diagnostic + "\n\nSee: https://aggrega.ai/docs/language-reference/cli/aggrega-mcp/",
		},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("the guidance reads\n  %q\nwant\n  %q", tc.got, tc.want)
			}
		})
	}
}

// TestToolFailureCarriesTheConditionExplanationExplainErrorGives drives a failure
// naming a halting condition through a tool other than explain-error — the pull
// tool, whose dependency resolution refuses — and holds its text to carrying what
// explain-error answers the same condition with.
//
// A failure is the answer whose reader cannot cheaply ask a follow-up, so the
// comparison is against the tool that answers the follow-up: with the published
// pages cached, each entry explain-error teaches the authoring fix with is in the
// failure; with none to read, the reason explain-error gives for the missing
// walk-through is. The condition is the probe's, read off its accessors rather
// than quoted, so the case names one that exists when it runs.
//
// The last row is the control on the other side: a failure naming no condition is
// handed on exactly as the tool composed it, so the explanation is added for a
// condition and never for a failure as such.
func TestToolFailureCarriesTheConditionExplanationExplainErrorGives(t *testing.T) {
	t.Parallel()
	short, code, sentence := haltProbe(t)
	_, root, dirs, releasePath := pullWorkspace(t)

	refuse := func(t *testing.T, s *server, failure error) string {
		t.Helper()
		s.toolchain = pullToolchainStamp
		s.resolveDependencies = func(context.Context, pullops.Config) (pullops.Result, error) {
			return pullops.Result{}, failure
		}
		res := callPull(t, s, pullArgs{Release: releasePath, WorkspaceRoot: root, CatalogDirs: dirs})
		if !res.IsError {
			t.Fatalf("the pull completed although its resolution refused: %s", res.Content[0].Text)
		}
		return res.Content[0].Text
	}
	coded := fmt.Errorf("resolve the dependencies: %w", docscache.ErrPageNotFound())

	t.Run("with the published pages cached, the walk-through", func(t *testing.T) {
		s := seedHaltDocsWorkspace(t, haltFixturePages(short, code, sentence))
		asked, _ := explainErrorPayload(t, s, explainErrorArgs{Message: haltDiagnostic(short, sentence)})
		if asked.Condition == nil || asked.Condition.Code != code || len(asked.Entries) == 0 {
			t.Fatalf("explain-error does not answer %s with its condition and walk-through, so this row "+
				"compares nothing: %+v", short, asked)
		}

		text := refuse(t, s, coded)
		if !strings.Contains(text, code) {
			t.Errorf("the failure does not name the condition %s:\n%s", code, text)
		}
		for _, entry := range asked.Entries {
			if !strings.Contains(text, entry.Body) {
				t.Errorf("the failure omits the entry %q explain-error teaches the fix with.\n"+
					"--- failure ---\n%s\n--- entry ---\n%s", entry.Heading, text, entry.Body)
			}
		}
		// The explanation joins the failure ahead of the page it names, so the failure
		// still closes with its pointer, as explain-error's answer does.
		if pointer := "\n\n" + docPointerLine(docPointerFor("release")); !strings.HasSuffix(text, pointer) {
			t.Errorf("the failure does not close with %q:\n%s", pointer, text)
		}
	})

	t.Run("with no documentation to read, the reason the walk-through is missing", func(t *testing.T) {
		s := pinnedDocsServer(t, t.TempDir(), t.TempDir())
		asked, _ := explainErrorPayload(t, s, explainErrorArgs{Message: haltDiagnostic(short, sentence)})
		if asked.Condition == nil || asked.Note == "" {
			t.Fatalf("explain-error does not answer %s with its condition and the reason the walk-through "+
				"is missing, so this row compares nothing: %+v", short, asked)
		}

		text := refuse(t, s, coded)
		if !strings.Contains(text, asked.Note) {
			t.Errorf("the failure omits the reason explain-error gives for the missing walk-through.\n"+
				"--- failure ---\n%s\n--- reason ---\n%s", text, asked.Note)
		}
	})

	t.Run("a failure naming no condition stays as the tool composed it", func(t *testing.T) {
		s := seedHaltDocsWorkspace(t, haltFixturePages(short, code, sentence))
		uncoded := errors.New("the registry did not answer")

		text := refuse(t, s, uncoded)
		want := explainToolError(pullFailureSummary(false, 0), compilerops.FailureAnswer(uncoded), "release")
		if text != want {
			t.Errorf("a failure naming no condition gained text on its way out.\n--- got ---\n%s\n"+
				"--- want ---\n%s", text, want)
		}
	})
}
