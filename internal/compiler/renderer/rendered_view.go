// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
)

// assembledOutputFacts is the seam the presentation below answers the render's
// own assembled-output facts through.
//
// It exists as a declared seam rather than as method bodies reaching into the
// result for two reasons, and the second is the load-bearing one. The render
// already retains what these facts read — the attribution beside each
// assembled group — so a presentation deriving them again would give one fact two
// producers, free to disagree with nothing comparing them; naming the seam is
// what makes the delegation visible as delegation. And the seam's method set is
// how the guard beside this file derives which facts this stage answers itself
// rather than carrying a list of them, and a list is exactly what would go stale
// the moment a further fact is declared at this stage.
type assembledOutputFacts interface {
	// EmittedFilePathSet are the output paths one assembly group wrote, in path
	// order.
	EmittedFilePathSet(assemblyPath string, provider string) []string

	// AssembledFileContent is the bytes standing at one output path of one
	// assembly group.
	AssembledFileContent(assemblyPath string, provider string, path string) []byte

	// AssembledFileProducerSet are the contributors that placed a file at one
	// output path of one assembly group, in producer order.
	AssembledFileProducerSet(assemblyPath string, provider string, path string) []string
}

// assembledOutput answers those two facts from the render's own assembly
// attribution.
//
// It holds the result rather than a copy of the attribution, because the values
// it reads are the render's and are not written to once assembly has flushed
// them; a copy would carry nothing the originals do not.
//
// Neither accessor re-derives anything. The path set is the result's own reader
// verbatim, and the content reader differs from the fact by one result: the
// result reports whether the group wrote the path at all, and a
// fact accessor returns a value and never a report, so the not-written case
// arrives as no bytes. That is the same answer this stage's other accessors give
// for a coordinate nothing recorded, so it needs no separate treatment — but it
// is an adaptation rather than a pass-through, and it is spelled out here because
// this is the only place the two shapes meet.
type assembledOutput struct {
	result *RenderResult
}

// EmittedFilePathSet returns the output paths one assembly group wrote, in path
// order.
func (a assembledOutput) EmittedFilePathSet(assemblyPath string, provider string) []string {
	return a.result.EmittedPaths(assemblyPath, provider)
}

// AssembledFileContent returns the bytes standing at one output path of one
// assembly group, and no bytes when that group wrote no such path.
func (a assembledOutput) AssembledFileContent(assemblyPath string, provider string, path string) []byte {
	content, _ := a.result.AssembledFileContent(assemblyPath, provider, path)
	return content
}

// AssembledFileProducerSet returns the contributors that placed a file at one
// output path of one assembly group, and nothing when that group wrote no such
// path.
func (a assembledOutput) AssembledFileProducerSet(assemblyPath string, provider string, path string) []string {
	return a.result.AssembledFileProducers(assemblyPath, provider, path)
}

// renderedView presents, as named facts, what a render produced: the output paths
// each assembly group wrote, the bytes standing at one of them, and the
// contributors that placed a file at one.
//
// It satisfies [constraint.RenderedView], and the compiler holds it to that
// contract at the bottom of this file rather than a comment claiming it.
//
// # The earlier stage is embedded, not re-projected
//
// A stage's view contains the stage it extends, so every fact complete before the
// render's output existed is readable here. Those facts are answered by the
// presentation of how the render grouped its nodes for assembly, embedded and
// delegated to, rather than derived again: one fact has one producer, and two
// producers of a fact are free to disagree with nothing comparing them. That
// presentation in turn embeds the one below it, so a rule
// reading an earlier fact through this value reaches the same answer that
// stage's own presentation gives. The artifact names each node projected and the
// bytes each evaluated to are among them: the node walk's retention is complete
// before any group assembles, so those facts are answered one stage earlier.
//
// # Every fact comes from the attribution the assembly retains
//
// The output-path set, the bytes at one path, and the contributors that placed a
// file at one path are read from the attribution the assembly retains beside each
// group, through the seam above.
//
// # A coordinate the render did not reach answers with a zero value
//
// A fact accessor returns a value and never an error, so a path absent from the
// attribution is answered with the zero value of the fact asked for. For a group
// that wrote no such path that is also the truthful answer, and a render that
// stopped short reports why it stopped, which is not this stage's finding.
//
// # Values are handed over uncopied
//
// The contract every view shares makes a fact's value immutable to a check, and
// this value keeps that contract. What an accessor returns is the retained value
// itself rather than a copy of it, so a check that wrote through one would change
// what every later reader sees; no check does, and the contract is where that is
// declared rather than here.
type renderedView struct {
	constraint.DispatchedView
	assembledOutputFacts
}

// newRenderedView presents what a render produced, with the facts complete
// earlier answered by the presentation of how the render grouped its nodes for
// assembly.
//
// It is unexported because the render is the one thing that builds it: both
// sources it reads are the render's own working state, so a caller outside this
// package has nothing to construct it from and the bypass does not compile.
//
// The products are taken rather than reached for, because a view projects facts
// already produced and never produces one of its own.
//
// A build constructs exactly one of these and publishes it on the render's
// result. Constructing a second one over a different seam would give this
// stage's facts a second producer, free to disagree with the first.
//
// It returns nil when the earlier presentation or the assembled-output seam is
// absent. A presentation missing either would answer a whole
// class of facts from nothing, and a presentation that answers emptily is worse
// than an absent one, because a rule reading it cannot tell an empty answer from
// a real one.
func newRenderedView(
	earlier constraint.DispatchedView,
	assembled assembledOutputFacts,
) constraint.RenderedView {
	if earlier == nil || assembled == nil {
		return nil
	}
	return &renderedView{
		DispatchedView:       earlier,
		assembledOutputFacts: assembled,
	}
}

// selfReportRefusal reports the first plugin self-report the presentation this
// one extends was asked for and could not obtain, forwarded for the reason
// [hydratedView.selfReportRefusal] gives.
func (v *renderedView) selfReportRefusal() error { return selfReportRefusalOf(v.DispatchedView) }

var _ constraint.RenderedView = (*renderedView)(nil)

// The presentation passes on the record of the one it extends.
var _ selfReportRefusalReporter = (*renderedView)(nil)
