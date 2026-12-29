// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/recipepin"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// componentsContext is a node with a plain value, one declared sensitive, and a
// local computed from a sensitive entry of a list.
func componentsContext() *types.TemplateContext {
	ctx := &types.TemplateContext{}
	ctx.Context.InstanceID = "shop"
	ctx.Values.Set("tier", "web")
	ctx.Values.Set("enabled", false)
	ctx.Values.Set("secret", "hunter2")
	ctx.Locals.Set("peer", "hunter2")
	return ctx
}

func componentsWithheld() redact.Keys {
	return redact.Keys{
		Values: map[string]bool{"secret": true},
		Lists:  redact.ListKeys{Locals: map[string]bool{"peer": true}},
	}
}

// recipeComponents is an ordered set of components, from name and declaration.
func recipeComponents(entries ...any) types.OrderedMap[types.RecipeComponent] {
	var out types.OrderedMap[types.RecipeComponent]
	for i := 0; i < len(entries); i += 2 {
		out.Set(entries[i].(string), entries[i+1].(types.RecipeComponent))
	}
	return out
}

// TestRecipeComponents_EvaluateInDeclaredOrder covers what a declaration resolves
// to: each selector against the node's context, a component its when switches off
// left out with its selector never evaluated, and the mark on a selector reading a
// sensitive value.
func TestRecipeComponents_EvaluateInDeclaredOrder(t *testing.T) {
	t.Parallel()
	got, err := EvaluateComponents(recipeComponents(
		"web", types.RecipeComponent{Selector: "tier={{ .values.tier }}"},
		"off", types.RecipeComponent{When: "{{ .values.enabled }}", Selector: `{{ fail "evaluated" }}`},
		"api", types.RecipeComponent{When: "yes", Selector: "app={{ .context.instance_id }}"},
		"admin", types.RecipeComponent{Selector: "key={{ .values.secret }}"},
		"peer", types.RecipeComponent{Selector: "peer={{ .locals.peer }}"},
	), componentsContext(), componentsWithheld())
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	want := []ResolvedComponent{
		{Name: "web", Selector: "tier=web"},
		{Name: "api", Selector: "app=shop"},
		{Name: "admin", Selector: "key=hunter2", Withheld: true},
		{Name: "peer", Selector: "peer=hunter2", Withheld: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	selections := []ComponentSelection{
		{Name: "web", Selector: "tier=web"},
		{Name: "api", Selector: "app=shop"},
		{Name: "admin", Selector: "key=hunter2", Sensitive: true},
		{Name: "peer", Selector: "peer=hunter2", Sensitive: true},
	}
	if handed := ComponentSelectionsOf(got); !slices.Equal(handed, selections) {
		t.Errorf("the provider is handed %+v, want %+v", handed, selections)
	}

	none, err := EvaluateComponents(recipeComponents(
		"off", types.RecipeComponent{When: "false", Selector: "tier=web"},
	), componentsContext(), componentsWithheld())
	if err != nil || none != nil || ComponentSelectionsOf(none) != nil {
		t.Errorf("a Recipe whose one component is switched off resolves to %+v, %v; want nothing handed over", none, err)
	}
}

// TestRecipeComponents_TemplateFieldsAreEnumerated holds the enumeration every rule
// over a Recipe's templates is invoked along to each component's two fields.
func TestRecipeComponents_TemplateFieldsAreEnumerated(t *testing.T) {
	t.Parallel()
	recipe := &types.Recipe{}
	recipe.Spec.Components = recipeComponents(
		"web", types.RecipeComponent{Selector: "tier=web", When: "{{ .values.on }}"},
		"api", types.RecipeComponent{Selector: "tier=api"},
	)
	want := []RecipeTemplateField{
		{Label: "components[web].when", Text: "{{ .values.on }}", AuthoredKeys: []string{"components", "web", "when"}},
		{Label: "components[web].selector", Text: "tier=web", AuthoredKeys: []string{"components", "web", "selector"}},
		{Label: "components[api].selector", Text: "tier=api", AuthoredKeys: []string{"components", "api", "selector"}},
	}
	if got := RecipeTemplateFields(recipe); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// componentReport is a well-formed report.
func componentReport(matched []int, unassigned, shared []string) ComponentReport {
	return ComponentReport{
		Matched:    matched,
		Unassigned: append([]string{}, unassigned...),
		Shared:     append([]string{}, shared...),
	}
}

// TestRecipeComponents_ReportsAreSummedThenJudged covers RequireComponentReport over
// the crossings of one node: what each condition is raised for, in which order they
// are asked, and that a count or a workload of any crossing counts.
func TestRecipeComponents_ReportsAreSummedThenJudged(t *testing.T) {
	t.Parallel()
	plain := []ResolvedComponent{{Name: "web", Selector: "tier=web"}, {Name: "api", Selector: "tier=api"}}
	withheld := []ResolvedComponent{{Name: "web", Selector: "tier=hunter2", Withheld: true}}
	const orphan = `Deployment "jobs" with pod labels tier=jobs`
	const recipeFile = "recipes/shop/recipe.yaml"
	for _, tc := range []struct {
		name    string
		sent    []ResolvedComponent
		reports []ComponentReport
		want    error
		// locator is the entry of the Recipe the finding is positioned at, empty for a
		// finding about no one entry, which is positioned at the node alone.
		locator string
		says    []string
		never   []string
	}{
		{name: "nothing handed over, nothing reported"},
		{
			name:    "each component matched in another crossing",
			sent:    plain,
			reports: []ComponentReport{componentReport([]int{1, 0}, nil, nil), componentReport([]int{0, 2}, nil, nil)},
		},
		{
			name:    "a component matched in no crossing",
			sent:    plain,
			reports: []ComponentReport{componentReport([]int{1, 0}, nil, nil), componentReport([]int{1, 0}, []string{orphan}, nil)},
			want:    ErrComponentSelectorMatchedNothing(),
			locator: ".spec.components.api.selector",
			says:    []string{`"shop-chart" components.api`, `selector "tier=api"`, "in no component: " + orphan},
		},
		{
			name:    "no crossing at all",
			sent:    plain,
			want:    ErrComponentSelectorMatchedNothing(),
			locator: ".spec.components.web.selector",
			says:    []string{"components.web"},
		},
		{
			name:    "a sensitive selector matched in no crossing",
			sent:    withheld,
			reports: []ComponentReport{componentReport([]int{0}, nil, nil)},
			want:    ErrComponentSelectorMatchedNothing(),
			locator: ".spec.components.web.selector",
			says:    []string{"components.web", "selector " + redact.Placeholder()},
			never:   []string{"hunter2"},
		},
		{
			name: "workloads of two crossings in no component",
			sent: plain,
			reports: []ComponentReport{
				componentReport([]int{1, 1}, []string{orphan}, nil),
				componentReport([]int{0, 0}, []string{`Job "seed" with no pod labels`}, nil),
			},
			want:  ErrWorkloadNotInOneComponent(),
			says:  []string{`components "web", "api"`, "in no component: " + orphan + `; Job "seed" with no pod labels`},
			never: []string{"in several"},
		},
		{
			name:    "a workload in two components",
			sent:    plain,
			reports: []ComponentReport{componentReport([]int{1, 1}, nil, []string{`Deployment "web", matched by components "web", "api"`})},
			want:    ErrWorkloadNotInOneComponent(),
			says:    []string{`in several components: Deployment "web", matched by components "web", "api"`},
			never:   []string{"in no component"},
		},
		{
			name:    "no report from one crossing",
			sent:    plain,
			reports: []ComponentReport{componentReport([]int{1, 1}, nil, nil), {}},
			want:    ErrComponentReportMismatch(),
			says:    []string{"handed 2 components", "returned no component report for render 2 of 2"},
		},
		{
			name:    "too few counts",
			sent:    plain,
			reports: []ComponentReport{componentReport([]int{1}, nil, nil)},
			want:    ErrComponentReportMismatch(),
			says:    []string{"returned 1 matched counts"},
		},
		{
			name:    "too many counts",
			sent:    plain,
			reports: []ComponentReport{componentReport([]int{1, 1, 1}, nil, nil)},
			want:    ErrComponentReportMismatch(),
			says:    []string{"returned 3 matched counts"},
		},
		{
			name:    "a count below zero that the other crossing makes up for",
			sent:    plain,
			reports: []ComponentReport{componentReport([]int{1, 2}, nil, nil), componentReport([]int{0, -1}, nil, nil)},
			want:    ErrComponentReportMismatch(),
			says:    []string{`a matched count of -1 for component "api"`},
		},
		{
			name:    "no matched list",
			sent:    plain,
			reports: []ComponentReport{{Unassigned: []string{}, Shared: []string{}}},
			want:    ErrComponentReportMismatch(),
			says:    []string{"without its matched list"},
		},
		{
			name:    "no unassigned list",
			sent:    plain,
			reports: []ComponentReport{{Matched: []int{1, 1}, Shared: []string{}}},
			want:    ErrComponentReportMismatch(),
			says:    []string{"without its unassigned list"},
		},
		{
			name:    "no shared list",
			sent:    plain,
			reports: []ComponentReport{{Matched: []int{1, 1}, Unassigned: []string{}}},
			want:    ErrComponentReportMismatch(),
			says:    []string{"without its shared list"},
		},
		{
			name:    "a report nobody asked for",
			reports: []ComponentReport{componentReport(nil, nil, nil)},
			want:    ErrComponentReportMismatch(),
			says:    []string{"handed 0 components", "returned a component report"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := RequireComponentReport(tc.sent, tc.reports, "shop-chart", recipeFile, "shop", "helm")
			if tc.want == nil {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			at := cerrors.SourceLocation{Instance: "shop"}
			if tc.locator != "" {
				at.File, at.Locator = recipeFile, tc.locator
			}
			var finding *cerrors.CompilerError
			if !errors.As(err, &finding) || finding.Source() != at {
				t.Errorf("the refusal is positioned at %q, want %q", finding.Source(), at)
			}
			detail := cerrors.CauseChain(err)
			for _, want := range append(tc.says, `node "shop"`, `provider "helm"`) {
				if !strings.Contains(detail, want) {
					t.Errorf("the refusal does not carry %q: %s", want, detail)
				}
			}
			for _, unwanted := range tc.never {
				if strings.Contains(detail, unwanted) {
					t.Errorf("the refusal carries %q: %s", unwanted, detail)
				}
			}
		})
	}
}

// TestRecipeComponents_FactsOfAComponentStayApart covers the node's record: a fact
// labelled with a component never joins the whole node's, each component's facts keep
// the order of the crossings, and a component that was not handed over is told apart
// from one whose render had nothing to read.
func TestRecipeComponents_FactsOfAComponentStayApart(t *testing.T) {
	t.Parallel()
	fact := func(component, value string) RenderFact {
		return RenderFact{Name: "service_ports", Component: component, Value: json.RawMessage(value)}
	}
	state := &PhaseBState{}
	state.setComponents([]ResolvedComponent{{Name: "web"}, {Name: "api"}, {Name: "jobs"}})
	state.recordRenderFacts([]RenderFact{fact("", `[1,2]`), fact("web", `[1]`), fact("api", `[]`)})
	state.recordRenderFacts([]RenderFact{fact("", `[3]`), fact("web", `[3]`), fact("api", `[]`)})

	if want := []RenderFact{fact("", `[1,2]`), fact("", `[3]`)}; !reflect.DeepEqual(state.RenderFacts, want) {
		t.Errorf("the whole node's facts are %+v, want %+v", state.RenderFacts, want)
	}
	for _, tc := range []struct {
		name       string
		facts      []RenderFact
		handedOver bool
	}{
		{"web", []RenderFact{fact("web", `[1]`), fact("web", `[3]`)}, true},
		{"api", []RenderFact{fact("api", `[]`), fact("api", `[]`)}, true},
		{"jobs", nil, true},
		{"off", nil, false},
	} {
		facts, handedOver := state.RenderFactsOfComponent(tc.name)
		if !reflect.DeepEqual(facts, tc.facts) || handedOver != tc.handedOver {
			t.Errorf("%s: got %+v, %v; want %+v, %v", tc.name, facts, handedOver, tc.facts, tc.handedOver)
		}
	}
	if got := state.ComponentRenderFacts.Keys(); !slices.Equal(got, []string{"web", "api", "jobs"}) {
		t.Errorf("the record is in the order %v", got)
	}
}

// TestRecipeComponents_AFactForAComponentNotHandedOverIsRefused covers a guest that
// labels a fact with a name it was not given.
func TestRecipeComponents_AFactForAComponentNotHandedOverIsRefused(t *testing.T) {
	t.Parallel()
	state := &PhaseBState{}
	state.setComponents([]ResolvedComponent{{Name: "web", Selector: "tier=web"}})
	report := componentReport([]int{1}, nil, nil)
	state.recordComponentReport(&report)
	if err := state.requireComponentReport("shop-chart", "shop", "helm"); err != nil {
		t.Fatalf("the control is refused: %v", err)
	}
	state.recordRenderFacts([]RenderFact{{Name: "service_ports", Component: "wbe", Value: json.RawMessage(`[]`)}})
	err := state.requireComponentReport("shop-chart", "shop", "helm")
	if !errors.Is(err, ErrComponentReportMismatch()) || !strings.Contains(cerrors.CauseChain(err), `"wbe"`) {
		t.Fatalf("want the label refused, got %v", err)
	}
}

// componentsAnsweringEmitter stands in for a provider guest that answers about
// components whether or not it was handed any.
type componentsAnsweringEmitter struct {
	stubArtifactsEmitter
	facts  []RenderFact
	report *ComponentReport
}

func (e *componentsAnsweringEmitter) EmitArtifacts(ctx context.Context, proj ArtifactsProjection, nodeCtx NodeRenderContext) ([]EmittedFile, error) {
	if nodeCtx.RenderFactSink != nil {
		nodeCtx.RenderFactSink(e.facts)
	}
	if nodeCtx.ComponentReportSink != nil && e.report != nil {
		nodeCtx.ComponentReportSink(e.report)
	}
	return e.stubArtifactsEmitter.EmitArtifacts(ctx, proj, nodeCtx)
}

// TestRecipeComponents_AFeatureRenderAnsweringAboutOneIsRefused covers the renders
// that are handed no components because no Recipe declaring any is rendered: a
// Feature attached to a node, whose facts are recorded for it, and one attached to a
// boundary, whose facts are recorded nowhere. The control reports a fact about its
// whole render, which reaches whoever asked for it once.
func TestRecipeComponents_AFeatureRenderAnsweringAboutOneIsRefused(t *testing.T) {
	t.Parallel()
	report := componentReport([]int{1}, nil, nil)
	labelled := []RenderFact{{Name: "service_ports", Component: "web", Value: json.RawMessage(`[]`)}}
	plain := []RenderFact{{Name: "service_ports", Value: json.RawMessage(`[]`)}}
	for _, scope := range []struct {
		name     string
		subject  diagnosticSubject
		names    string
		recorded bool
	}{
		{"on a node", componentAttachmentSubject("shop", "guard"), `attachment "guard"`, true},
		{"on a boundary", boundaryAttachmentSubject(boundaryFRKey{BoundaryPath: "main", FRInstance: "guard"}),
			`attachment "guard" at boundary "main"`, false},
	} {
		for _, tc := range []struct {
			name  string
			facts []RenderFact
			from  *ComponentReport
			says  string
		}{
			{name: "a report", from: &report, says: "returned a component report"},
			{name: "a fact for a component", facts: labelled, says: `reported a render fact for component "web"`},
			{name: "control: a fact for the whole render", facts: plain},
		} {
			t.Run(scope.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				fr := &types.FeatureRecipe{Metadata: types.FeatureRecipeMetadata{Name: "guard", Version: "1.0.0"}}
				fr.Spec.Capability = "helm"
				fr.Spec.Artifacts.Set("guard.yaml", types.ArtifactEntry{Inline: "kind: Guard\n"})
				nodeCtx := NodeRenderContext{NodeID: "shop"}
				var recorded []RenderFact
				if scope.recorded {
					nodeCtx.RenderFactSink = func(reported []RenderFact) { recorded = append(recorded, reported...) }
				}
				files, _, err := renderFeatureRecipeFiles(
					context.Background(), &componentsAnsweringEmitter{facts: tc.facts, report: tc.from}, fr,
					&types.TemplateContext{}, nodeCtx, nil, nil, "", recipepin.Pins{}, attachmentIdentity{}, scope.subject, nil,
					types.OrderedMap[types.AttachmentSlot]{}, nil, nil, types.OrderedMap[string]{}, nil, nil, redact.Keys{},
				)
				if tc.says == "" {
					if err != nil || len(files) != 1 {
						t.Fatalf("the control renders %d files, %v; want one", len(files), err)
					}
					if scope.recorded && !reflect.DeepEqual(recorded, tc.facts) {
						t.Errorf("the facts recorded are %+v, want %+v", recorded, tc.facts)
					}
					return
				}
				if !errors.Is(err, ErrComponentReportMismatch()) {
					t.Fatalf("got %v, want the answer refused", err)
				}
				chain := cerrors.CauseChain(err)
				for _, want := range []string{scope.names, `provider "helm"`, "handed 0 components", tc.says} {
					if !strings.Contains(chain, want) {
						t.Errorf("the refusal does not carry %q: %s", want, chain)
					}
				}
			})
		}
	}
}
