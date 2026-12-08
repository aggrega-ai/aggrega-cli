// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline

import (
	"context"
	"errors"
	"slices"
	"sort"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
)

// renderedCoordinates supplies the two axes a rule declared over assembled output
// is invoked once per — one provider's contribution at one evaluated assembly path
// — derived from the attribution the render published.
//
// It is a local axis rather than the production one deliberately: this file's
// subject is whether the PRESENTATION answers from a compiled build, so the
// enumeration is built here from the render's own attribution and nothing here
// should be read as the production enumeration.
//
// Both axes are derived from what the render produced rather than from what the
// test expects, and both are sorted, so the enumeration is a function of the build
// and the same on every run.
type renderedCoordinates struct {
	paths   []constraint.AuthoredCoordinate
	byGroup map[string][]string
}

func newRenderedCoordinates(res *renderer.RenderResult, sourceFile string) renderedCoordinates {
	byGroup := map[string][]string{}
	for _, c := range res.Contributions {
		if !slices.Contains(byGroup[c.AssemblyPath], c.Provider) {
			byGroup[c.AssemblyPath] = append(byGroup[c.AssemblyPath], c.Provider)
		}
	}
	names := make([]string, 0, len(byGroup))
	for path := range byGroup {
		names = append(names, path)
		sort.Strings(byGroup[path])
	}
	sort.Strings(names)

	coordinates := renderedCoordinates{byGroup: byGroup}
	for _, name := range names {
		coordinates.paths = append(coordinates.paths, constraint.AuthoredCoordinate{
			Value: name, SourceFile: sourceFile,
		})
	}
	return coordinates
}

func (c renderedCoordinates) AssemblyPaths() []constraint.AuthoredCoordinate { return c.paths }

func (c renderedCoordinates) AssemblyGroupProviders(assemblyPath string) []string {
	return c.byGroup[assemblyPath]
}

// renderedContentSubstituted answers the assembled-file bytes with chosen content
// and leaves every other fact to the presentation the render published.
//
// It exists because the input the rendered stage's declared rule is there to
// refuse is exactly an input whose render never completes: the path that runs
// today scans the assembled output for the same marker and halts on it, so a build
// carrying one publishes no result and there is no presentation to read it from.
// Substituting the one fact under test keeps every other value the real render
// produced, so the objections raised below follow from a real traversal over real
// coordinates and only the offending bytes are chosen.
type renderedContentSubstituted struct {
	constraint.RenderedView
	content []byte
}

func (v renderedContentSubstituted) AssembledFileContent(_ string, _ string, _ string) []byte {
	return v.content
}

// TestRenderedPresentationAnswersFromTheCompiledBuild is the invocation proof for
// the presentation of what a render produced.
//
// It compiles a real workspace, renders it, takes the presentation the render
// itself published, and asks a declared rule of it. The facts this stage declares
// are answered from the attribution the assembly retained, so a value that
// answered emptily would fail the assertions below before any rule was asked
// anything.
func TestRenderedPresentationAnswersFromTheCompiledBuild(t *testing.T) {
	t.Run("the view is built on the production path", func(t *testing.T) {
		out, catalogLookup, recipeLookup := hydratedFixture(t)
		res := renderCompiledFixtureHydrated(t, out, catalogLookup, recipeLookup)
		if res.RenderedView == nil {
			t.Fatal("the render published no view of what it produced; nothing can be invoked through it")
		}
		view := res.RenderedView

		// The assembled-output facts, against the attribution the render published.
		// The attribution's own non-emptiness is asserted first: an accessor
		// answering empty would satisfy every rule invoked through it.
		if len(res.Contributions) == 0 {
			t.Fatal("the render recorded no assembly attribution; the two facts below would answer from nothing")
		}
		contribution := res.Contributions[0]
		if len(contribution.Boundaries) == 0 || len(contribution.OutputPaths) == 0 {
			t.Fatalf("the first attribution names %d boundaries and %d paths; the assertions below need both",
				len(contribution.Boundaries), len(contribution.OutputPaths))
		}
		group, provider := contribution.AssemblyPath, contribution.Provider

		paths := view.EmittedFilePathSet(group, provider)
		if len(paths) == 0 {
			t.Fatalf("EmittedFilePathSet(%q, %q) is empty for a group the attribution names", group, provider)
		}
		if !sort.StringsAreSorted(paths) {
			t.Errorf("EmittedFilePathSet(%q, %q) = %v, want path order", group, provider, paths)
		}
		for _, path := range paths {
			if _, held := res.Files[path]; !held {
				t.Errorf("EmittedFilePathSet(%q, %q) names %q, which the result's file map does not hold", group, provider, path)
			}
		}

		path := paths[0]
		content := view.AssembledFileContent(group, provider, path)
		if len(content) == 0 {
			t.Fatalf("AssembledFileContent(%q, %q, %q) is empty for a path the same group wrote", group, provider, path)
		}
		if want := res.Files[path].Content; string(content) != string(want) {
			t.Errorf("AssembledFileContent(%q, %q, %q) = %q, want the bytes the result holds %q", group, provider, path, content, want)
		}

		// The embedded presentations answer here too, which is what makes this a
		// stage view rather than a bag of this stage's own facts: the node's labels
		// belong to the graph's own.
		nodes := out.IRGraph.Spec.Nodes.Keys()
		if len(nodes) == 0 {
			t.Fatal("the compiled graph holds no node; the delegation below would be asserted over nothing")
		}
		node := nodes[0]
		if labels := view.NodeLabels(node); labels.Len() == 0 {
			t.Errorf("NodeLabels(%q) is empty; the graph view is not being delegated to", node)
		}

		// A coordinate the render did not reach answers with each fact's zero value
		// rather than with another coordinate's.
		if got := view.EmittedFilePathSet("no-such-group", provider); got != nil {
			t.Errorf("EmittedFilePathSet(\"no-such-group\", %q) = %v, want no paths", provider, got)
		}
		if got := view.AssembledFileContent(group, provider, "no-such-path"); got != nil {
			t.Errorf("AssembledFileContent(%q, %q, \"no-such-path\") = %q, want no bytes", group, provider, got)
		}

		t.Logf("view answers %d path(s) for %q/%q", len(paths), group, provider)
	})

	t.Run("a rule declared at that stage is invoked through it", func(t *testing.T) {
		out, catalogLookup, recipeLookup := hydratedFixture(t)
		res := renderCompiledFixtureHydrated(t, out, catalogLookup, recipeLookup)
		if res.RenderedView == nil {
			t.Fatal("the render published no view")
		}
		coordinates := newRenderedCoordinates(res, invocationReleasePath)

		// The traversal must actually visit something. A filter that selected no
		// subject would report no objection and read exactly like a rule that ran
		// and approved, so the subject count is measured rather than assumed.
		visited := 0
		for _, path := range coordinates.AssemblyPaths() {
			for _, provider := range coordinates.AssemblyGroupProviders(path.Value) {
				visited += len(res.EmittedPaths(path.Value, provider))
			}
		}
		if visited == 0 {
			t.Fatal("the traversal would visit no emitted path; a finding from it would certify nothing")
		}

		objections, err := constraint.RunOnAssemblyPathProviders(
			context.Background().Err, coordinates, coordinates, res.RenderedView,
			renderer.CrossBoundaryLinkPlaceholderResolved,
		)
		if err != nil {
			t.Fatalf("traversal: %v", err)
		}

		// The render completed, so the path that runs today admitted every assembled
		// file this build carries. The rule reading the same bytes through the
		// presentation must admit them too — the two implementations compared over
		// one build rather than reasoned about.
		if len(objections) != 0 {
			t.Fatalf("rule raised %d objection(s) over a build the render admitted: %v", len(objections), objections)
		}
		t.Logf("rule invoked over %d emitted path(s) across %d assembly path(s); no objection, agreeing with the render",
			visited, len(coordinates.AssemblyPaths()))
	})

	t.Run("the same rule raises on bytes the render refuses", func(t *testing.T) {
		out, catalogLookup, recipeLookup := hydratedFixture(t)
		res := renderCompiledFixtureHydrated(t, out, catalogLookup, recipeLookup)
		coordinates := newRenderedCoordinates(res, invocationReleasePath)

		visited := 0
		for _, path := range coordinates.AssemblyPaths() {
			for _, provider := range coordinates.AssemblyGroupProviders(path.Value) {
				visited += len(res.EmittedPaths(path.Value, provider))
			}
		}
		if visited == 0 {
			t.Fatal("the traversal would visit no emitted path")
		}

		offending := []byte("wired: " + rendercore.CrossBoundaryLinkSentinelPrefix + "api/host\n")
		var substituted constraint.RenderedView = renderedContentSubstituted{
			RenderedView: res.RenderedView, content: offending,
		}
		raised, err := constraint.RunOnAssemblyPathProviders(
			context.Background().Err, coordinates, coordinates, substituted,
			renderer.CrossBoundaryLinkPlaceholderResolved,
		)
		if err != nil {
			t.Fatalf("traversal: %v", err)
		}
		if len(raised) != visited {
			t.Fatalf("rule raised %d objection(s) over %d path(s) carrying an unresolved marker, want %d", len(raised), visited, visited)
		}
		for _, o := range raised {
			if !errors.Is(o.Sentinel(), renderer.ErrOrphanCrossBoundaryLinkPlaceholder()) {
				t.Errorf("objection sentinel = %v, want the unresolved cross-boundary marker condition", o.Sentinel())
			}
			if detail := o.Detail(); len(detail) != 2 {
				t.Errorf("objection detail = %v, want the provider and the emitted path", detail)
			}
		}
	})
}
