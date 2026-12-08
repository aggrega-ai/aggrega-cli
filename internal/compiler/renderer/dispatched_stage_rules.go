// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"cmp"
	"context"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// dispatchedStageAxes is every axis a rule declared over a build's grouping is
// invoked once per: the evaluated assembly paths groups landed at, and the
// providers that assembled at each.
//
// It is named as one set because an invocation needs both together. A value
// satisfying one of them cannot be handed to the traversal at all, and the
// failure a partial value would produce is a rule invoked zero times — which
// reports exactly what a rule that ran and approved reports.
type dispatchedStageAxes interface {
	constraint.AssemblyPathEnumerator
	constraint.AssemblyGroupProviderEnumerator
}

// dispatchedStageAttachmentAxes is every axis a rule declared over where a
// boundary-scope attachment's output was sorted is invoked once per: the
// boundaries holding such an attachment, and the attachments at each.
//
// It is a set of its own rather than a widening of the group axes, because the
// two answer different questions. A group is evaluated output that nothing in the
// Release names, while an attachment is written there; a rule whose finding an
// operator acts on by moving an attachment is asked once per attachment, and the
// group it joined is a fact it reads.
type dispatchedStageAttachmentAxes interface {
	constraint.BoundaryEnumerator
	constraint.BoundaryAttachmentEnumerator
}

// runDispatchedStageRules invokes the rules declared over how a build grouped its
// rendered nodes, and returns what they raised as the render's own halt.
//
// It runs once every node has been sorted into its group and before any group
// assembles, which is the first point the facts it reads exist and the last point
// at which acting on them still saves work: the providers that met at one path,
// the boundaries behind each group, and what each group's elected engine claimed
// are read from the attribution and the election the grouping records, so a reading
// placed earlier would ask about a grouping still being built, and one placed after
// assembly would run over output the answer was always going to discard.
//
// # Why the attribution differs between the rules and is not one category
//
// The rules here do not all report the same kind of fault, and the category is
// what sends a reader to the right place. A rule about where a boundary's own path
// declaration sent its output is the operator's: the declaration is written on the
// boundary, in the Release document, and the remedy is an edit there. A rule
// about a provider whose serving plugin does not offer the assembly that provider
// claims is not — there is nothing in the Release document to correct, and the
// remedy is to serve the provider through a plugin that offers both, which makes
// it a fault of the translation. So each reading is rendered under its own
// attribution rather than under one that would be wrong for some of them. A rule
// about a boundary-scope attachment whose fragments joined a group nothing
// assembles is the operator's again: the attachment and the directory it shares
// are both written in the Release.
//
// Two readings sharing a category are still two readings, because the envelope a
// halt opens with names what was read. One envelope covering both would have to
// describe neither precisely, and the envelope is the first line an author sees.
//
// Each reading runs in the order declared below, and the first to raise anything
// halts the build. That is the same shape a single reading has when it raises
// objections about more than one group: the build stops at the first fault it can
// name. Each halt is reported through [selfReportRefusalOf], so a plugin
// self-report the presentation could not obtain is named in place of a halt a
// reading raised from the zero value it was answered with instead.
//
// An absent presentation is a render whose caller supplied none, and nothing is
// asked there. An absent axis beneath a present presentation is a broken
// arrangement rather than an outcome, for the reason the described stage's
// invocation gives, so it halts through [incompleteInputsHalt] before any fact
// is read.
//
// The cancellation signal is the caller's own, so a walk over a large grouping
// stops within one boundary of the caller asking it to.
func runDispatchedStageRules(
	ctx context.Context,
	view constraint.DispatchedView,
	coordinates dispatchedStageAxes,
	attachments dispatchedStageAttachmentAxes,
) error {
	if view == nil {
		return nil
	}
	if coordinates == nil || attachments == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the grouping of the rendered nodes could not be checked for where each group assembles and "+
				"what assembles it")
	}
	var found stageFindings
	objections, err := constraint.RunOnAssemblyPathProviders(
		ctx.Err, coordinates, coordinates, view,
		AssemblyPathNamesADirectoryBeneathTheOutputRoot,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AssemblyPathNamesADirectoryBeneathTheOutputRoot.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsOpsHalt(
		found.halting, "boundary output directories not beneath the output root",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnAssemblyPathProviders(
		ctx.Err, coordinates, coordinates, view,
		AssemblyPathServesOneProvider,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AssemblyPathServesOneProvider.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsOpsHalt(
		found.halting, "assembly paths reached by more than one provider",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnAssemblyPathProviders(
		ctx.Err, coordinates, coordinates, view,
		AssemblyGroupProviderHasItsDeclaredAssembler,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AssemblyGroupProviderHasItsDeclaredAssembler.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsTranslationHalt(
		found.halting, "dispatch groups whose provider offers no boundary assembler",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnBoundaryAttachments(
		ctx.Err, attachments, attachments, view,
		BoundaryAttachmentFragmentsReachAnAssembler,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(BoundaryAttachmentFragmentsReachAnAssembler.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsOpsHalt(
		found.halting, "boundary-level Features whose output is routed to a dispatch path nothing assembles",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnAssemblyPathProviders(
		ctx.Err, coordinates, coordinates, view,
		AssemblyGroupBoundariesAgreeOnAssemblyName,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AssemblyGroupBoundariesAgreeOnAssemblyName.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsTranslationHalt(
		found.halting, "merged dispatch groups whose boundaries disagree on the assembly name",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnAssemblyPathProviders(
		ctx.Err, coordinates, coordinates, view,
		AssemblyGroupDerivesEachNameOnce,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AssemblyGroupDerivesEachNameOnce.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsTranslationHalt(
		found.halting, "dispatch groups whose contributors derive one name more than once in one key space",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnAssemblyPathProviders(
		ctx.Err, coordinates, coordinates, view,
		AssemblyGroupPlacesEachContributorInADirectoryOfItsOwn,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AssemblyGroupPlacesEachContributorInADirectoryOfItsOwn.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	halt := objectionsAsOpsHalt(
		found.halting, "boundary-level Feature instances whose name is not a directory name")
	return cmp.Or(selfReportRefusalOf(view), halt)
}

// objectionsAsOpsHalt renders what a rule about a build's grouping, or about a
// path template the Release writes, raised as the render's halt, attributing the
// fault to how the Release was configured.
//
// It is the sibling of [objectionsAsHalt] and of [objectionsAsTranslationHalt],
// and shares the whole of their per-objection rendering; what it does not share
// is the category, which is the one thing the three of them genuinely differ on.
// A rule about what an entity declares sends an author to a catalog document; a
// rule about a marker the host stamped has no such document; a rule about where a
// boundary's output landed sends an operator to the Release document, which is
// the only place a directory declaration can be changed — and so does a rule
// about what an attachment a boundary declares delivered, since that attachment
// is written there and nowhere else, and a rule about what a `directory:` or
// `subDirectory:` template reads, since those templates are written there too.
func objectionsAsOpsHalt(objections []constraint.Objection, envelope string) error {
	return objectionsAsCategorisedHalt(objections, cerrors.OpsError, envelope)
}
