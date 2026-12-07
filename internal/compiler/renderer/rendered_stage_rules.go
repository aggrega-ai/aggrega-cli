// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"cmp"
	"context"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// renderedStageAxes is every axis a rule declared over a render's assembled
// output is invoked once per: the evaluated assembly paths groups landed at, and
// the providers that assembled at each.
//
// It is named as one set because an invocation needs both together. A value
// satisfying one of them cannot be handed to the traversal at all, and the
// failure a partial value would produce is a rule invoked zero times — which
// reports exactly what a rule that ran and approved reports.
//
// It is the same pair the stage before this is keyed by, and that is the point
// rather than an accident: what a rule here reports on — an output path two
// contributors met at, a placeholder a provider left standing — is a property of
// the GROUP that assembled it, and a group is what boundaries whose path
// declarations evaluate alike collapse into. Keyed per boundary a rule here is
// invoked once per boundary of a collapsed group about output there is one copy
// of, and one of those invocations positions its finding at a boundary that
// contributed nothing. The paths themselves are read as a fact rather than
// enumerated as an axis, because the subject names the group and each rule asks
// its own question of each path the group wrote.
type renderedStageAxes interface {
	constraint.AssemblyPathEnumerator
	constraint.AssemblyGroupProviderEnumerator
}

// runRenderedStageRules invokes the rules declared over what a render assembled,
// and returns what they raised as the render's own halt.
//
// It runs after the assembly has flushed its groups into the result, which is the
// first point the facts it reads exist: the paths a group wrote, the contributors
// that placed a file at one of them and the bytes standing there are read from the
// attribution the flush completes, so a reading placed before it would ask about
// output that had not been attributed yet and would be answered with nothing. The
// two axes it is invoked over are complete earlier — they are the grouping's own —
// which is why the same enumeration serves the stage before this one.
//
// It also runs after the cross-boundary link pass, which is what the placeholder
// rule here needs: a resolved link replaces its own placeholder, so a reading taken
// before resolution would object to every marker the pass was about to remove.
// The flush does not change bytes — it moves each group's files into the result
// under their write prefix — so running after it observes exactly the
// post-resolution bytes.
//
// # The two rules are asked in order, and the order is the reason
//
// The collision reading comes first and its halt is returned before the
// placeholder reading is asked at all. Two contributors meeting on one path leave
// one of their two files out of the assembly, and a placeholder standing in the
// file that was left out is a consequence of the collision rather than a finding
// of its own — so asking the placeholder rule first would report the symptom and
// leave the cause unmentioned. Both halts are reported through
// [selfReportRefusalOf], so a plugin self-report the presentation could not obtain
// is named in place of either.
//
// # The two halts carry different attributions
//
// A collision is a fault in what two catalog documents declare: two Recipes chose
// output names that meet, and the remedy is an edit to one of them. A surviving
// placeholder is not something an author wrote — the host stamps the marker and a
// provider's link resolution is supposed to replace it, so one left standing means
// resolution never reached it, a fault on the translation side with nothing in any
// catalog document to correct. So the two readings render through the two
// category-bearing entries rather than through one: the wording and the position
// are the same mechanic, and only the attribution differs.
//
// Neither reading names a boundary in its position, and that is the shape rather
// than an omission: both report on a group, a group several boundaries fed has no
// single authored site, and the collision reading names every boundary that fed it
// in its detail so an operator has each site without being told which is at fault.
//
// # The two absent-presentation conditions are DIFFERENT questions
//
// The collision reading HALTS, so it cannot treat an absent presentation as an
// ordinary outcome the way an advisory can. The presentation it reads extends one
// the render's CALLER supplies, and the chain is cumulative — so the two cases are
// separated rather than collapsed.
//
// A caller that supplied NO presentation gets no reading. That caller assembled a
// render's input directly, which is asking for a render rather than for a build.
//
// 🔴 That is a real bound and it is stated rather than implied: such a caller gets
// no collision reading, so two contributors meeting on one output path assemble for
// it instead of halting, and whichever of their two files the assembly kept is the
// one it receives. The build path supplies the presentation, so the bound
// does not reach a build; it reaches exactly the callers that assemble a render's
// input themselves.
//
// A presentation absent BENEATH a present caller presentation is not an outcome, it
// is a chain that broke inside this package: the attribution, the presentation and
// the enumeration are completed together, unconditionally, at one site. It halts
// through [incompleteInputsHalt] rather than returning nothing, because the two are
// indistinguishable to any reader downstream and silence is indistinguishable from
// approval. An enumeration absent beneath a present presentation is the same broken
// chain and halts the same way, whoever supplied the presentation.
//
// The cancellation signal is the caller's own, so a long walk over a large
// output stops within one group of the caller asking it to.
func runRenderedStageRules(
	ctx context.Context,
	callerPresentationSupplied bool,
	view constraint.RenderedView,
	coordinates renderedStageAxes,
) error {
	if view == nil {
		if !callerPresentationSupplied {
			return nil
		}
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the assembled output could not be checked for two contributors writing one output path")
	}
	if coordinates == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{},
			"the assembled output could not be checked for two contributors writing one output path "+
				"or a cross-boundary link placeholder left unresolved")
	}
	var found stageFindings
	objections, err := constraint.RunOnAssemblyPathProviders(
		ctx.Err, coordinates, coordinates, view,
		AssembledPathWrittenByOneContributor,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(AssembledPathWrittenByOneContributor.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	if halt := objectionsAsHalt(
		found.halting, "assembled output paths written by more than one contributor",
	); halt != nil {
		return cmp.Or(selfReportRefusalOf(view), halt)
	}
	objections, err = constraint.RunOnAssemblyPathProviders(
		ctx.Err, coordinates, coordinates, view,
		CrossBoundaryLinkPlaceholderResolved,
	)
	if err != nil {
		return err
	}
	if unrouted := found.record(CrossBoundaryLinkPlaceholderResolved.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(view), unrouted)
	}
	halt := objectionsAsTranslationHalt(
		found.halting, "assembled output retaining unresolved cross-boundary link placeholders")
	return cmp.Or(selfReportRefusalOf(view), halt)
}

// objectionsAsTranslationHalt renders what a rule about produced output raised as
// the render's halt, attributing the fault to the translation rather than to a
// catalog document.
//
// It is the sibling of [objectionsAsHalt] and shares the whole of that function's
// per-objection rendering; what it does not share is the category, which is the
// one thing the two readings genuinely differ on. A rule about what an entity
// declares sends an author to a document to edit; a rule about a marker the host
// stamped and a provider failed to resolve has no such document, so reporting it
// as a catalog fault would send an author looking through a Recipe that is not at
// fault.
//
// One objection is returned as itself and several are joined under an envelope,
// for the reason the shared rendering gives: a position is something to navigate
// to, and one message naming several of them can be navigated to none.
func objectionsAsTranslationHalt(objections []constraint.Objection, envelope string) error {
	return objectionsAsCategorisedHalt(objections, cerrors.TranslationError, envelope)
}
