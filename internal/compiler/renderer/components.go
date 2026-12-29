// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/selector"
	"github.com/aggrega-ai/aggrega-cli/pkg/truthy"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// EvaluateComponents resolves the components a Recipe declares into the ones the
// node's render hands its provider, in the order the Recipe declares them.
//
// Each component's when is evaluated first and judged by the shared truthiness
// rule. A falsy result leaves the component out: its selector is not evaluated,
// nothing is handed over for it, and nothing about it is checked. An empty when
// keeps the component.
//
// Where every when is falsy the result is empty: nothing is handed over, as for a
// Recipe declaring no components, and a workload the render still emits is not
// judged to be in none.
//
// A kept component's selector is evaluated against data, the context the Recipe's
// values mapping is evaluated against, and handed over as it resolved. Whether the
// text is a label selector is [ComponentSelectorIsALabelSelector]'s to say, asked
// before the provider is called.
//
// Withheld is recorded over everything withheld names, entries inside lists
// included, although the marking other plugin inputs carry leaves those out. That
// marking can make a guest refuse its input; this one only decides what a sentence
// may quote, so the wider reading costs no build.
func EvaluateComponents(components types.OrderedMap[types.RecipeComponent], data *types.TemplateContext, withheld redact.Keys) ([]ResolvedComponent, error) {
	var out []ResolvedComponent
	for name, component := range components.All() {
		if component.When != "" {
			rendered, err := EvalTemplate(componentFieldLabel(name, componentFieldWhen), component.When, data, withheld)
			if err != nil {
				return nil, err
			}
			if !truthy.Bool(rendered) {
				continue
			}
		}
		text, err := EvalTemplate(componentFieldLabel(name, componentFieldSelector), component.Selector, data, withheld)
		if err != nil {
			return nil, err
		}
		out = append(out, ResolvedComponent{
			Name:     name,
			Selector: text,
			Withheld: templateReadsWithheld(component.Selector, withheld),
		})
	}
	return out, nil
}

// componentSelectorText is a component's resolved selector as a report shows it:
// quoted, or the placeholder where it is withheld.
func componentSelectorText(c ResolvedComponent) string {
	if c.Withheld {
		return redact.Placeholder()
	}
	return strconv.Quote(c.Selector)
}

// resolvedComponentSelector is what a rule may read of one component's resolved
// selector. The parser's own words quote the text, so for a withheld selector the
// fault says only which requirement it is about.
func resolvedComponentSelector(c ResolvedComponent) constraint.ComponentSelector {
	out := constraint.ComponentSelector{
		Component: c.Name,
		Shown:     c.Selector,
		Empty:     strings.TrimSpace(c.Selector) == "",
	}
	if c.Withheld {
		out.Shown = redact.Placeholder()
	}
	_, err := selector.Parse(c.Selector)
	if err == nil {
		return out
	}
	var syntax *selector.SyntaxError
	switch {
	case !errors.As(err, &syntax):
		out.Fault = "it is not a label selector"
	case c.Withheld:
		out.Fault = fmt.Sprintf("requirement %d is not a label requirement", syntax.Position)
	default:
		out.Fault = fmt.Sprintf("requirement %d is not a label requirement: %s", syntax.Position, syntax.Reason)
	}
	return out
}

// handedOverSelectors is the node and template-field axes for the rule asked about
// the selectors one node's render hands its provider.
type handedOverSelectors struct {
	// nodeID is the node being rendered, and the key the rule's fact is held under.
	nodeID string

	// sourceFile positions a finding at the Recipe the components are declared in. It
	// labels rather than answers.
	sourceFile string

	// components are the ones handed over, in the order the Recipe declares them.
	components []ResolvedComponent
}

// Nodes yields the one node being rendered.
func (h handedOverSelectors) Nodes() []constraint.NodeInstance {
	return []constraint.NodeInstance{{ID: h.nodeID}}
}

// NodeTemplateFields yields the selector field of each component handed over, and
// nothing for any other node.
func (h handedOverSelectors) NodeTemplateFields(node string) []constraint.TemplateFieldCoordinate {
	if node != h.nodeID {
		return nil
	}
	out := make([]constraint.TemplateFieldCoordinate, len(h.components))
	for i, c := range h.components {
		out[i] = constraint.TemplateFieldCoordinate{
			Value:        componentFieldLabel(c.Name, componentFieldSelector),
			SourceFile:   h.sourceFile,
			AuthoredKeys: []string{recipeFieldComponents, c.Name, componentFieldSelector},
		}
	}
	return out
}

var (
	_ constraint.NodeEnumerator              = handedOverSelectors{}
	_ constraint.NodeTemplateFieldEnumerator = handedOverSelectors{}
)

// runComponentSelectorRule records what the selectors of the components handed to a
// node's provider resolved to, asks the rule declared over them, and returns what it
// raised as the render's halt. Every selector at fault is reported.
//
// It is called between the values pass, which resolves them, and the first call into
// the node's provider, so a provider is never handed a selector it cannot match by.
// A render whose caller supplied no presentation is not asked, as with every rule
// over this stage; a presentation without its retention halts, because it would
// answer that no component was handed over.
func runComponentSelectorRule(cancelled constraint.Cancellation, state *PhaseBState) error {
	if state == nil || state.hydratedFacts == nil || len(state.Components) == 0 {
		return nil
	}
	findingFile := artifactFindingFile(state)
	if state.hydrated == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{File: findingFile},
			"the selectors of the components this Recipe declares could not be checked")
	}
	state.hydrated.recordComponentSelectors(state.NodeID, state.Components)

	axes := handedOverSelectors{nodeID: state.NodeID, sourceFile: findingFile, components: state.Components}
	var found stageFindings
	objections, err := constraint.RunOnNodeTemplateFields(
		cancelled, axes, axes, state.hydratedFacts, ComponentSelectorIsALabelSelector,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(ComponentSelectorIsALabelSelector.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(state.hydratedFacts), unrouted)
	}
	halt := objectionsAsHalt(found.halting, "components of this Recipe whose selector is not a label selector")
	return cmp.Or(selfReportRefusalOf(state.hydratedFacts), halt)
}

// RequireComponentReport holds what a node's provider reported about the
// components it was handed to one component for each workload.
//
// reports holds one report per crossing of the node's own render, in the order the
// crossings ran; a crossing whose guest returned none stands as the zero report.
// They are judged together, once: a component's workloads may come from the source
// alone and another's from the artifacts, so no one crossing can tell whether a
// selector matched nothing. The checks are asked in this order, because each means
// something only where the one before it passed:
//
//   - Every report must hold one count per component handed over, none below zero,
//     and all three of its lists; otherwise the provider's account cannot be read
//     and the build halts with [ErrComponentReportMismatch]. A provider handed no
//     components owes no report, and one that returns one anyway is refused the
//     same way. No components are handed over where the Recipe's every when is
//     false, so the two checks below need at least one component switched on.
//   - Every component must have matched a workload in some crossing. The first, in
//     the order the Recipe declares them, that matched none halts with
//     [ErrComponentSelectorMatchedNothing]. The workloads no component matched are
//     named beside it, because the one its selector missed is usually among them.
//   - No workload may be in no component or in several, or the build halts with
//     [ErrWorkloadNotInOneComponent], naming each such workload in the provider's
//     own words, its labels among them.
//
// document is the name of the Recipe declaring the components, and file is where a
// finding about that Recipe is positioned. A selector that matched nothing is
// positioned at the entry that writes it; the other findings are about no one entry
// and are positioned at the node.
func RequireComponentReport(sent []ResolvedComponent, reports []rendercore.ComponentReport, document, file, nodeID, provider string) error {
	for i, report := range reports {
		if fault := componentReportFault(sent, report); fault != "" {
			return componentReportMismatchErr(sent, nodeID, provider,
				fmt.Sprintf("%s for render %d of %d", fault, i+1, len(reports)))
		}
	}
	matched := make([]int, len(sent))
	var unassigned, shared []string
	for _, report := range reports {
		for i, count := range report.Matched {
			matched[i] += count
		}
		unassigned = append(unassigned, report.Unassigned...)
		shared = append(shared, report.Shared...)
	}
	for i, count := range matched {
		if count == 0 {
			return componentMatchedNothingErr(sent[i], unassigned, document, file, nodeID, provider)
		}
	}
	if len(unassigned) > 0 || len(shared) > 0 {
		return workloadNotInOneComponentErr(sent, unassigned, shared, document, nodeID, provider)
	}
	return nil
}

// componentReportFault says what makes one report unreadable for the components
// handed over, and is empty for a report that can be read.
func componentReportFault(sent []ResolvedComponent, report rendercore.ComponentReport) string {
	switch {
	case len(sent) == 0:
		return "returned a component report"
	case report.Matched == nil && report.Unassigned == nil && report.Shared == nil:
		return "returned no component report"
	case report.Matched == nil:
		return "returned a report without its matched list"
	case report.Unassigned == nil:
		return "returned a report without its unassigned list"
	case report.Shared == nil:
		return "returned a report without its shared list"
	case len(report.Matched) != len(sent):
		return fmt.Sprintf("returned %d matched counts", len(report.Matched))
	}
	if i := slices.IndexFunc(report.Matched, func(count int) bool { return count < 0 }); i >= 0 {
		return fmt.Sprintf("returned a matched count of %d for component %q", report.Matched[i], sent[i].Name)
	}
	return ""
}

// componentReportMismatchErr raises [ErrComponentReportMismatch] with what the
// provider was handed and what it returned instead of a readable report.
func componentReportMismatchErr(sent []ResolvedComponent, nodeID, provider, returned string) error {
	return providerReportErr(ErrComponentReportMismatch(), cerrors.SourceLocation{Instance: nodeID}, provider,
		[]string{fmt.Sprintf("handed %d components", len(sent)), returned}, "")
}

// componentMatchedNothingErr raises [ErrComponentSelectorMatchedNothing] for one
// component, at its selector in the Recipe.
func componentMatchedNothingErr(c ResolvedComponent, unassigned []string, document, file, nodeID, provider string) error {
	values := []string{
		inDocument(document, fmt.Sprintf("%s.%s", recipeFieldComponents, c.Name)),
		"selector " + componentSelectorText(c),
	}
	if len(unassigned) > 0 {
		values = append(values, "in no component: "+strings.Join(unassigned, "; "))
	}
	at := cerrors.SourceLocation{File: file, Locator: componentSelectorLocator(c.Name), Instance: nodeID}
	return providerReportErr(ErrComponentSelectorMatchedNothing(), at, provider, values,
		"correct the selector so that it matches the labels of this component's workloads; where a build renders "+
			"none of them, give the component a when that is false in that build")
}

// workloadNotInOneComponentErr raises [ErrWorkloadNotInOneComponent], naming every
// workload in no component and then every one in several.
func workloadNotInOneComponentErr(sent []ResolvedComponent, unassigned, shared []string, document, nodeID, provider string) error {
	names := make([]string, len(sent))
	for i, c := range sent {
		names[i] = strconv.Quote(c.Name)
	}
	values := []string{inDocument(document, recipeFieldComponents+" "+strings.Join(names, ", "))}
	var advice []string
	if len(unassigned) > 0 {
		values = append(values, "in no component: "+strings.Join(unassigned, "; "))
		advice = append(advice, "extend a component's selector to a workload that is in none, declare a component for it, "+
			"or leave it out of what the source renders with an omits entry")
	}
	if len(shared) > 0 {
		values = append(values, "in several components: "+strings.Join(shared, "; "))
		advice = append(advice, "narrow the selectors that match the same workload until only one does")
	}
	return providerReportErr(ErrWorkloadNotInOneComponent(), cerrors.SourceLocation{Instance: nodeID}, provider, values,
		strings.Join(advice, "; "))
}

// recordComponentReport keeps what one crossing of the node's own render reported
// about the components it was handed, an absent report as the zero one. It is the
// node's component-report sink.
func (s *PhaseBState) recordComponentReport(reported *ComponentReport) {
	if reported == nil {
		reported = &ComponentReport{}
	}
	s.ComponentReports = append(s.ComponentReports, *reported)
}

// requireComponentReport judges, once the last crossing of the node's own render
// has run, everything its provider reported about the components it was handed.
//
// A render fact labelled with a component that was not handed over is refused with
// the malformed reports: it is in neither the whole node's facts nor a component's,
// so passing over it would lose it.
func (s *PhaseBState) requireComponentReport(document, nodeID, provider string) error {
	for name := range s.ComponentRenderFacts.All() {
		if !slices.ContainsFunc(s.Components, func(c ResolvedComponent) bool { return c.Name == name }) {
			return componentReportMismatchErr(s.Components, nodeID, provider,
				fmt.Sprintf("reported a render fact for component %q, which is none of them", name))
		}
	}
	return RequireComponentReport(s.Components, s.ComponentReports, document, artifactFindingFile(s), nodeID, provider)
}
