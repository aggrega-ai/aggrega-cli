// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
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
// A kept component's selector is evaluated against data, the context the Recipe's
// values mapping is evaluated against, and handed over as it resolved: whether the
// text is a label selector is not asked here.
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
//     same way.
//   - Every component must have matched a workload in some crossing. The first, in
//     the order the Recipe declares them, that matched none halts with
//     [ErrComponentSelectorMatchedNothing]. The workloads no component matched are
//     named beside it, because the one its selector missed is usually among them.
//   - No workload may be in no component or in several, or the build halts with
//     [ErrWorkloadNotInOneComponent], naming each such workload in the provider's
//     own words, its labels among them.
//
// document is the name of the Recipe declaring the components.
func RequireComponentReport(sent []ResolvedComponent, reports []rendercore.ComponentReport, document, nodeID, provider string) error {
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
			return componentMatchedNothingErr(sent[i], unassigned, document, nodeID, provider)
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
	return componentReportErr(ErrComponentReportMismatch(), nodeID, provider,
		[]string{fmt.Sprintf("handed %d components", len(sent)), returned}, "")
}

// componentMatchedNothingErr raises [ErrComponentSelectorMatchedNothing] for one
// component.
func componentMatchedNothingErr(c ResolvedComponent, unassigned []string, document, nodeID, provider string) error {
	values := []string{
		inDocument(document, fmt.Sprintf("%s.%s", recipeFieldComponents, c.Name)),
		"selector " + componentSelectorText(c),
	}
	if len(unassigned) > 0 {
		values = append(values, "in no component: "+strings.Join(unassigned, "; "))
	}
	return componentReportErr(ErrComponentSelectorMatchedNothing(), nodeID, provider, values,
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
	return componentReportErr(ErrWorkloadNotInOneComponent(), nodeID, provider, values, strings.Join(advice, "; "))
}

// inDocument names a key of a document, after the document's name where it is
// known.
func inDocument(document, key string) string {
	if document == "" {
		return key
	}
	return fmt.Sprintf("%q %s", document, key)
}

// componentReportErr raises one condition about a provider's component report,
// composed from the condition's registered sentence, the node and the provider it
// is about, and the occurrence's own values.
func componentReportErr(condition error, nodeID, provider string, values []string, advice string) error {
	about := []string{fmt.Sprintf("node %q", nodeID)}
	if provider != "" {
		about = append(about, fmt.Sprintf("provider %q", provider))
	}
	return cerrors.Wrap(condition, cerrors.CatalogError,
		cerrors.SourceLocation{Instance: nodeID},
		cerrors.ComposeMessage(condition, append(about, values...), advice))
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
	return RequireComponentReport(s.Components, s.ComponentReports, document, nodeID, provider)
}
