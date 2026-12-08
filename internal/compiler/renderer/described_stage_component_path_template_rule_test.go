// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// The proofs in this file cover the path template a Release writes on a
// COMPONENT entry rather than on a scope: the per-component `subDirectory:`,
// which wins over the scope's own when it is written.
//
// They drive the production invocation site over the real presentation and the
// real enumeration, as the scope-level proofs beside them do, and they read each
// finding off the halt through its own position and its own identity. A finding
// is asserted at the key the author wrote it under, because that is what the
// declaration adds over the evaluation beneath it: the evaluation refuses the
// same text when it places the component, reported against the component's node
// with no position inside the Release and for the first template it reaches.

const (
	// componentPathTemplateScopeLocator is the nested scope's own site, where a
	// component the scope names directly is written under its components key.
	componentPathTemplateScopeLocator = pathTemplateScopeLocator

	// componentPathTemplateModule and componentPathTemplateLocal spell a
	// component a routing entry names: the module it sits in, and the local
	// name the entry writes it under. The id the entry addresses is the two
	// joined, which appears nowhere in the document.
	componentPathTemplateModule = "billing"
	componentPathTemplateLocal  = "api"
)

// componentEntries builds a component map in the order the pairs are given:
// each name followed by the `subDirectory:` it writes, empty for one that writes
// none.
func componentEntries(pairs ...string) types.OrderedMap[types.BoundaryComponent] {
	out := types.OrderedMap[types.BoundaryComponent]{}
	for i := 0; i+1 < len(pairs); i += 2 {
		out.Set(pairs[i], types.BoundaryComponent{SubDirectory: pairs[i+1]})
	}
	return out
}

// scopedComponentRelease builds a Release whose nested scope writes the path
// templates the caller states and holds the given component entries: direct
// ones under its own components key, routed ones inside a routing entry for one
// sub-module.
//
// The scopes nest because a component's locator repeats the container's key for
// each level of the scope holding it, and a single-level fixture would pass a
// traversal that dropped the repetition.
func scopedComponentRelease(
	directory, subDirectory string,
	direct, routed types.OrderedMap[types.BoundaryComponent],
) *types.Release {
	inner := types.Boundary{Directory: directory, SubDirectory: subDirectory, Components: direct}
	if routed.Len() > 0 {
		inner.Aggregates = types.OrderedMap[types.AggregateRouting]{}
		inner.Aggregates.Set(componentPathTemplateModule, types.AggregateRouting{Components: routed})
	}
	nested := types.OrderedMap[types.Boundary]{}
	nested.Set(pathTemplateInnerScope, inner)

	boundaries := types.OrderedMap[types.Boundary]{}
	boundaries.Set(pathTemplateOuterScope, types.Boundary{Boundaries: nested})

	release := &types.Release{}
	release.Spec.Boundaries = boundaries
	return release
}

// flatComponentRelease builds a Release naming no scope at all, its components
// written at the document's top level. The compiler holds them in a scope it
// synthesizes, which no key in the file spells.
func flatComponentRelease(components types.OrderedMap[types.BoundaryComponent]) *types.Release {
	release := &types.Release{}
	release.Spec.Components = components
	return release
}

// componentPathTemplateHalt drives the path-template rules through the
// production invocation site over one authored Release, and returns the halt.
func componentPathTemplateHalt(t *testing.T, release *types.Release) error {
	t.Helper()
	graph := &types.IRGraph{}
	recipes := map[string]*types.Recipe{}
	lookup := RecipeLookup{}
	resolved := &resolver.ResolveResult{Release: release, ReleasePath: pathTemplateFile}

	view := newDescribedView(
		context.Background(), graph, stubGraphFacts{},
		recipes, lookup, resolved.Release, newStepDescriptorMemo(), nil, nil,
		nil, nil, nil, nil,
	)
	if view == nil {
		t.Fatal("the view was not built; there is nothing for the rules to read")
	}
	axes := newDescribedStageCoordinates(graph, localsAxis{}, recipes, lookup, resolved)
	if axes == nil {
		t.Fatal("the enumeration refused to build over a graph and a Release document")
	}

	// The calibration is taken before the verdict is read. The component axis has
	// to present one subject for every template the Release writes on a component
	// entry, and the presentation has to answer each with text: a walk over no
	// subject raises nothing, and a rule handed empty text decides about a
	// template nobody wrote — both of which read exactly like a walk that ran and
	// approved.
	presented := axes.BoundaryComponentPathTemplateFields()
	if want := writtenComponentTemplates(release); len(presented) != want {
		t.Fatalf("the component axis presents %d path template(s) for a Release writing %d on its "+
			"component entries; the verdict below would certify nothing", len(presented), want)
	}
	for _, instance := range presented {
		if text := view.BoundaryComponentAuthoredPathTemplateText(instance.Reference, instance.Field); text == "" {
			t.Fatalf("the axis presents %q on %q and the view answers it empty; the verdict below would "+
				"decide about text nobody wrote", instance.Field, instance.Reference)
		}
	}
	return runAuthoredPathTemplateRule(context.Background(), view, axes)
}

// writtenComponentTemplates counts the component entries of a Release built by
// this file that write a `subDirectory:` of their own, read off the literal the
// test built.
//
// It is a deliberate near-duplicate of the walk the axis enumerates entries by:
// an independent count over what was written is what a walk dropping one of the
// component axes is measured against, and counting through the production walk
// would agree with whatever that walk dropped.
func writtenComponentTemplates(release *types.Release) int {
	count := func(components types.OrderedMap[types.BoundaryComponent]) int {
		n := 0
		for _, component := range components.All() {
			if component.SubDirectory != "" {
				n++
			}
		}
		return n
	}
	var routes func(types.OrderedMap[types.AggregateRouting]) int
	routes = func(routing types.OrderedMap[types.AggregateRouting]) int {
		n := 0
		for _, route := range routing.All() {
			n += count(route.Components) + routes(route.Aggregates)
		}
		return n
	}
	var scopes func(types.OrderedMap[types.Boundary]) int
	scopes = func(boundaries types.OrderedMap[types.Boundary]) int {
		n := 0
		for _, b := range boundaries.All() {
			n += count(b.Components) + routes(b.Aggregates) + scopes(b.Boundaries)
		}
		return n
	}
	return count(release.Spec.Components) + scopes(release.Spec.Boundaries)
}

// pathTemplateFinding is one finding a halt carries, read through its own
// accessors: the document and the key it is positioned at, and the finding
// itself, whose identity is matched against a condition.
type pathTemplateFinding struct {
	file    string
	locator string
	err     error
}

// pathTemplateFindings reads every finding a halt carries, in the order the halt
// carries them. A halt joining several findings is read member by member, which
// is the shape a display surface renders; a halt carrying one is that one.
func pathTemplateFindings(t *testing.T, halt error) []pathTemplateFinding {
	t.Helper()
	var out []pathTemplateFinding
	for _, leaf := range haltLeaves(halt) {
		var finding *cerrors.CompilerError
		if !errors.As(leaf, &finding) {
			t.Fatalf("a finding is not a positioned diagnostic: %v", leaf)
		}
		out = append(out, pathTemplateFinding{
			file:    finding.Source().File,
			locator: finding.Source().Locator,
			err:     leaf,
		})
	}
	return out
}

// findingsAt returns the findings positioned at one key of the Release document.
func findingsAt(findings []pathTemplateFinding, locator string) []pathTemplateFinding {
	var out []pathTemplateFinding
	for _, f := range findings {
		if f.file == pathTemplateFile && f.locator == locator {
			out = append(out, f)
		}
	}
	return out
}

// TestComponentSubDirectoryPathTemplateFaultsAreDeclared is the breadth proof for
// the per-component field: two components each carrying a different fault are
// both reported from one build, each at the key it was written under.
//
// The two faults differ on purpose. A halt carrying both identities can only
// have come from two findings over two fields, so the breadth is read off the
// identities rather than off a count a single finding raised twice would also
// satisfy. The evaluation beneath the declaration stops at the first template
// it reaches, so it carries one of them at most.
//
// A third component writes a template that is legal on this field and refused
// on the scope's own `directory:` — the component's own id — and the scope's
// own fields are clean, so a finding anywhere but the two planted keys is a
// fault of the rules rather than of the fixture.
func TestComponentSubDirectoryPathTemplateFaultsAreDeclared(t *testing.T) {
	t.Parallel()

	release := scopedComponentRelease(
		"regions/{{ .boundary_name }}", "{{ .capability }}",
		componentEntries(
			"api", "{{ .region }}",
			"worker", "{{ .manifest.recipe_nmae }}",
			"web", "{{ .capability }}/{{ .component_id }}",
		),
		types.OrderedMap[types.BoundaryComponent]{},
	)
	halt := componentPathTemplateHalt(t, release)
	if halt == nil {
		t.Fatal("the declared rules admitted two component templates each carrying a planted fault; " +
			"the per-component field is reached by nothing ahead of its evaluation")
	}
	findings := pathTemplateFindings(t, halt)

	for _, want := range []struct {
		component string
		condition error
		other     error
	}{
		{component: "api", condition: ErrPathTemplateInvalidField(), other: ErrTemplateUnknownRoot()},
		{component: "worker", condition: ErrTemplateUnknownRoot(), other: ErrPathTemplateInvalidField()},
	} {
		locator := componentPathTemplateScopeLocator + ".components." + want.component + ".subDirectory"
		at := findingsAt(findings, locator)
		if len(at) != 1 {
			t.Errorf("the halt positions %d finding(s) at %s; want one, at the key the author wrote",
				len(at), locator)
			continue
		}
		if !errors.Is(at[0].err, want.condition) {
			t.Errorf("the finding at %s does not carry %v: %v", locator, want.condition, at[0].err)
		}
		if errors.Is(at[0].err, want.other) {
			t.Errorf("the finding at %s also carries %v, which this template does not commit: %v",
				locator, want.other, at[0].err)
		}
	}
	if len(findings) != 2 {
		t.Errorf("the halt carries %d finding(s); want the two planted, one per offending component: %v",
			len(findings), halt)
	}
}

// TestComponentSubDirectoryIsCheckedByTheDeclaredPathTemplateRule holds the
// per-component field to the declared rule on every axis a Release names a
// component on, and holds the scope's own field to the finding it already had.
//
// Each row plants one offending reference and asserts the finding at the key the
// author wrote it under: a component a scope names directly, one a routing entry
// names under its local name, and one a Release naming no scope writes at its top
// level. The third sits in the scope the compiler synthesizes, which a walk over
// the declared scopes never visits, so a rule rooted there would be silent on it.
//
// One row writes the fault on two components, which is what "once per offending
// component" means: one finding at each key, not one for the scope and not two
// for one component.
func TestComponentSubDirectoryIsCheckedByTheDeclaredPathTemplateRule(t *testing.T) {
	t.Parallel()

	const offending = "{{ .nosuchname }}"
	none := types.OrderedMap[types.BoundaryComponent]{}
	scoped := func(direct, routed types.OrderedMap[types.BoundaryComponent]) *types.Release {
		return scopedComponentRelease("regions/{{ .boundary_name }}", "{{ .capability }}", direct, routed)
	}

	for _, tc := range []struct {
		name    string
		release *types.Release
		want    []string
	}{
		{
			name:    "a component the scope names directly",
			release: scoped(componentEntries("api", offending, "web", ""), none),
			want:    []string{componentPathTemplateScopeLocator + ".components.api.subDirectory"},
		},
		{
			name:    "a component a routing entry names under its local name",
			release: scoped(none, componentEntries(componentPathTemplateLocal, offending)),
			want: []string{
				componentPathTemplateScopeLocator + ".aggregates." + componentPathTemplateModule +
					".components." + componentPathTemplateLocal + ".subDirectory",
			},
		},
		{
			name:    "a component of a Release that names no scope",
			release: flatComponentRelease(componentEntries("web", offending)),
			want:    []string{".spec.components.web.subDirectory"},
		},
		{
			name:    "several offending components, each reported once",
			release: scoped(componentEntries("api", offending, "web", offending), none),
			want: []string{
				componentPathTemplateScopeLocator + ".components.api.subDirectory",
				componentPathTemplateScopeLocator + ".components.web.subDirectory",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			halt := componentPathTemplateHalt(t, tc.release)
			if halt == nil {
				t.Fatalf("the declared rules admitted a component template naming %s; the field is "+
					"left to the evaluation alone", offending)
			}
			findings := pathTemplateFindings(t, halt)
			for _, locator := range tc.want {
				at := findingsAt(findings, locator)
				if len(at) != 1 {
					t.Errorf("the halt positions %d finding(s) at %s; want one", len(at), locator)
					continue
				}
				if !errors.Is(at[0].err, ErrPathTemplateInvalidField()) {
					t.Errorf("the finding at %s does not carry %v: %v",
						locator, ErrPathTemplateInvalidField(), at[0].err)
				}
			}
			if len(findings) != len(tc.want) {
				t.Errorf("the halt carries %d finding(s); want %d, one per offending component: %v",
					len(findings), len(tc.want), halt)
			}
		})
	}

	// The control: the same text on the scope's own field is reported as it
	// always was, once and at the scope's key, and the components beneath it —
	// one writing a legal template, one writing none — add nothing.
	t.Run("the same text on the scope's own field", func(t *testing.T) {
		t.Parallel()
		release := scopedComponentRelease("regions/{{ .boundary_name }}", offending,
			componentEntries("api", "{{ .component_id }}", "web", ""), none)
		halt := componentPathTemplateHalt(t, release)
		if halt == nil {
			t.Fatalf("the declared rules admitted the scope's own template naming %s", offending)
		}
		findings := pathTemplateFindings(t, halt)
		locator := componentPathTemplateScopeLocator + ".subDirectory"
		at := findingsAt(findings, locator)
		if len(at) != 1 || !errors.Is(at[0].err, ErrPathTemplateInvalidField()) {
			t.Fatalf("the scope's own field is not reported once at %s under %v: %v",
				locator, ErrPathTemplateInvalidField(), halt)
		}
		if len(findings) != 1 {
			t.Errorf("the halt carries %d finding(s); want the scope's one alone: %v", len(findings), halt)
		}
	})

	// The admitted control: components writing only what the field admits raise
	// nothing, so every refusal above is the planted reference and not the
	// fixture.
	t.Run("component templates reading offered variables are admitted", func(t *testing.T) {
		t.Parallel()
		release := scoped(
			componentEntries("api", "{{ .capability }}/{{ .component_id }}"),
			componentEntries(componentPathTemplateLocal, "{{ .manifest.recipe_name }}"),
		)
		if halt := componentPathTemplateHalt(t, release); halt != nil {
			t.Fatalf("the rules refused component templates whose every reference this field offers: %v", halt)
		}
		if halt := componentPathTemplateHalt(t,
			flatComponentRelease(componentEntries("web", "{{ .component_id }}"))); halt != nil {
			t.Fatalf("the rules refused a top-level component template this field offers: %v", halt)
		}
	})
}

// TestComponentSubDirectoryFindingNamesTheComponent holds the component-level
// finding to naming the entry it was written on, on the two shapes where the
// position cannot.
//
// An entry a routing entry names is positioned at the local name it was written
// under, which is not the id it addresses; an id a sub-module contributed, named
// directly by the scope, carries the locator dialect's separator, so its position
// names the scope's components block and stops before the field. In both, the
// component and the field reach the author only through the message, so the
// message is what is read here — through the finding's own message accessor, one
// finding at a time.
func TestComponentSubDirectoryFindingNamesTheComponent(t *testing.T) {
	t.Parallel()

	const offending = "{{ .nosuchname }}"
	none := types.OrderedMap[types.BoundaryComponent]{}

	for _, tc := range []struct {
		name      string
		release   *types.Release
		component string
		locator   string
	}{
		{
			name: "a component a routing entry names under its local name",
			release: scopedComponentRelease("", "", none,
				componentEntries(componentPathTemplateLocal, offending)),
			component: componentPathTemplateModule + "." + componentPathTemplateLocal,
			locator: componentPathTemplateScopeLocator + ".aggregates." + componentPathTemplateModule +
				".components." + componentPathTemplateLocal + ".subDirectory",
		},
		{
			name:      "an id a sub-module contributed, named directly by the scope",
			release:   scopedComponentRelease("", "", componentEntries("data.reader", offending), none),
			component: "data.reader",
			locator:   componentPathTemplateScopeLocator + ".components",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			halt := componentPathTemplateHalt(t, tc.release)
			if halt == nil {
				t.Fatalf("the declared rules admitted a component template naming %s", offending)
			}
			var leaf *cerrors.CompilerError
			findings := pathTemplateFindings(t, halt)
			if len(findings) != 1 || !errors.As(findings[0].err, &leaf) {
				t.Fatalf("the halt carries %d finding(s); want the one planted", len(findings))
			}
			if leaf.Source().Locator != tc.locator {
				t.Errorf("the finding is positioned at %q; want %q", leaf.Source().Locator, tc.locator)
			}
			for _, want := range []string{
				`component "` + tc.component + `"`,
				`written in "subDirectory"`,
			} {
				if !strings.Contains(leaf.Message(), want) {
					t.Errorf("the finding's message does not carry %s, so the author is not told which "+
						"entry's template offends: %s", want, leaf.Message())
				}
			}
		})
	}
}

// TestComponentPathTemplateEnumerationCarriesWhatTheEntryWrote holds the
// component entry's enumeration to the one list of path-template fields.
//
// An entry writes the per-component field alone, so an entry writing it presents
// exactly that field and its text, and an entry writing nothing presents nothing:
// what the render evaluates for it then is the scope's template or a default this
// package supplies, and neither is text written on the entry.
func TestComponentPathTemplateEnumerationCarriesWhatTheEntryWrote(t *testing.T) {
	t.Parallel()

	const text = "{{ .capability }}/{{ .component_id }}"
	fields := BoundaryComponentPathTemplateFields(types.BoundaryComponent{SubDirectory: text})
	if len(fields) != 1 || fields[0].Field != pathTemplateSubDirectoryField || fields[0].Text != text {
		t.Errorf("an entry writing %q presents %+v; want the one %s field carrying it",
			text, fields, pathTemplateSubDirectoryField)
	}
	if fields := BoundaryComponentPathTemplateFields(types.BoundaryComponent{}); len(fields) != 0 {
		t.Errorf("an entry writing no path template presents %d field(s); want none", len(fields))
	}
}
