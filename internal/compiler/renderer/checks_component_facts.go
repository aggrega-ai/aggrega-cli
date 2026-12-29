// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"cmp"
	"context"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// ExportedComponentRenderFactsAreAvailable reports a connection to a component its
// target exports, where an attachment of the connecting node reads its targets' render
// facts and the Recipe rendering the target declares no components.
//
// The render of such a target reports one set of facts for all of it, so which of them
// are the exported component's cannot be told. A connection to the whole component is
// not asked about, and neither is one no attachment reads the facts of. An attachment
// rendered once for a boundary is handed no target's facts, whatever its FeatureRecipe
// declares, so it reads none.
//
// It raises once for a connection, naming every attachment that reads it.
var ExportedComponentRenderFactsAreAvailable = constraint.Check[
	constraint.DescribedView,
	constraint.EdgeSubject,
]{
	Sentinel: ErrComponentFactsUnavailable(),
	Severity: constraint.SeverityFatal,
	Run: func(
		v constraint.DescribedView,
		s constraint.EdgeSubject,
	) []constraint.Objection {
		node, socket, alias := s.NodeID(), s.SocketName(), s.AliasName()
		exported := v.PerEdgeExportedComponent(node, socket, alias)
		if exported == "" {
			return nil
		}
		target := v.PerEdgeResolvedTarget(node, socket, alias)
		if v.NodeDeclaresComponents(target) {
			return nil
		}
		var readers []string
		for _, attachment := range v.MergedAttachmentNames(node) {
			if v.AttachmentReadsTargetRenderFacts(node, attachment) &&
				v.AttachmentExecutionScope(node, attachment) != executionScopeBoundary {
				readers = append(readers, attachment)
			}
		}
		if len(readers) == 0 {
			return nil
		}
		recipe, _ := v.NodeMappedRecipeReference(target)
		return []constraint.Objection{s.RaiseWithAdvice(
			ErrComponentFactsUnavailable(),
			"Map the target to a Recipe that declares components, or connect to the whole component.",
			constraint.Captioned("connection", alias),
			constraint.Captioned("target", target),
			constraint.Captioned("exported component", exported),
			constraint.Captioned("Recipe", recipe),
			constraint.Captioned("read by", strings.Join(readers, ", ")),
		)}
	},
}

// runExportedComponentRenderFactsRule invokes the rule declared over a connection to an
// exported component whose render facts an attachment reads and nothing can tell apart,
// and returns what it raised as the render's halt.
//
// It runs before anything renders, because every fact it reads is a declaration. Every
// offending connection is reported.
func runExportedComponentRenderFactsRule(
	ctx context.Context,
	view constraint.DescribedView,
	coordinates constraint.EdgeEnumerator,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the connections to exported components could not be checked for render facts their target cannot tell apart")
	}
	var found stageFindings
	objections, err := constraint.RunOnEdges(ctx.Err, coordinates, view, ExportedComponentRenderFactsAreAvailable)
	if err != nil {
		return err
	}
	if unrouted := found.record(ExportedComponentRenderFactsAreAvailable.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(view), objectionsAsHalt(
		found.halting, "connections to an exported component whose render facts cannot be told apart"))
}
