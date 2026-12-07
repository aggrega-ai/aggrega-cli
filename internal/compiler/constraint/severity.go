// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import "fmt"

// Severity is what a raised objection does to the build: halt it, report it and
// let the build finish, or halt only a run that emits something a person will
// apply. A check declares its severity, so the consequence of a violation is
// part of the declaration rather than a property of which collection the
// check's output happens to be appended to.
//
// The three values are the three outcomes this compiler distinguishes, and the
// third is not a softening of the first. It separates a run that EMITS from one
// that only DESCRIBES a composition — a distinction the two values below cannot
// express, because each of them says the same thing to every reporting surface.
// A rule that recorded a finding without affecting any build's outcome would be
// a policy verdict at the plugin boundary rather than a check here, and such a
// verdict carries that boundary's own vocabulary.
//
// This is deliberately its own vocabulary rather than a reuse of one the
// compiler already carries. The others each belong to a boundary — an
// artifact's deprecation marker, a tolerant lockfile load, the editor protocol
// the language server publishes on, and the plugin diagnostic every Wasm socket
// shares, whose severity is a closed set the shared diagnostic contract declares
// and the socket boundary enforces — and they differ from one another because
// the boundaries do. A check sits at no boundary: it runs in-process over the
// compilation's own product and hands back an objection the framework converts
// for whichever surface reads it. Binding a check's declaration to a wire
// vocabulary would couple it to a surface it never reaches.
//
// The zero value names no severity. A check states one explicitly, so an
// omission reads as an omission rather than as the milder of the two.
type Severity string

const (
	// SeverityFatal halts the build. The objection is a violation the build
	// cannot proceed past, and the author has to change an input to get past
	// it.
	SeverityFatal Severity = "fatal"

	// SeverityWarning reports the objection and lets the build finish. It is
	// the severity of an advisory: a rule worth telling the author about that
	// does not make the emitted output wrong.
	SeverityWarning Severity = "warning"

	// SeverityEmissionFatal refuses a run that emits something a person will
	// apply, and is carried — without refusing — by a run that only describes a
	// composition. It is the severity of a rule whose subject makes the emitted
	// output wrong while leaving the composition perfectly describable: an
	// instance that resolved to nothing to render through is the shape it exists
	// for, since a picture of that composition is exactly what the author needs
	// in order to fix it.
	//
	// # Which reporting surfaces refuse and which carry, and who decides
	//
	// The severity states the consequence; it does not name the surfaces. The
	// stage that invokes a rule hands what it raised to the stream this value
	// names, through [RouteBySeverity], and what a stream then does to a run is
	// answered by the entry that reports — a rule cannot know which surface asked
	// it. WHICH runs emit is answered the same way: an entry that produces a graph
	// and nothing else carries the objection, an entry that renders refuses on
	// it, and an entry that serves both postures reads the caller's own
	// declaration of which one it is.
	//
	// # The coverage bound, stated because an unstated bound reads as full
	//
	// A surface that carries the objection reports it only if it has a channel to
	// report it ON. Two of this compiler's entries produce a graph for a caller
	// that renders nothing and expose no finding stream at all, so an objection
	// raised at this severity reaches them and is reported to NOBODY there. That
	// is not a hole this severity opened — it is what those surfaces already do
	// with the condition today — but a reader who is told only that the finding
	// is "carried" would take it to mean "shown", and it is not.
	//
	// And an entry serving both postures can only be as precise as the
	// declaration its caller makes. Where the only such declaration is one asked
	// for a particular condition, a second rule declared at this severity inherits
	// that caller's answer rather than getting one of its own; giving it one means
	// the caller declaring emission in its own right.
	SeverityEmissionFatal Severity = "emission-fatal"
)

// Streams is where one reporting site sends what a rule raised, one member per
// declared severity. A nil member is a severity the site carries no stream for.
//
// It is a set of callbacks rather than a set of slices because the shape a
// finding takes differs between sites: one converts an objection into the
// finding its boundary reports under the entity the rule is attributed to,
// another keeps the objection to be rendered as a halt later, and a third joins
// it to a warning stream. What the sites share is the choice of stream, and that
// choice is [RouteBySeverity]'s alone.
type Streams struct {
	// Fatal receives what a rule declaring [SeverityFatal] raised.
	Fatal func([]Objection)

	// Warning receives what a rule declaring [SeverityWarning] raised.
	Warning func([]Objection)

	// EmissionFatal receives what a rule declaring [SeverityEmissionFatal]
	// raised.
	EmissionFatal func([]Objection)
}

// RouteBySeverity hands what one rule raised to the member of streams its
// declared severity names, and returns nil; a rule that raised nothing reaches
// no stream.
//
// It is the one reading of a declared severity. Routing by hand at each call is
// how a rule comes to declare one consequence and receive another: both
// spellings compile, both read correctly, and nothing compares them. Here the
// declaration is the only input, so the two cannot disagree.
//
// A severity the site carries no stream for, an unknown one and the zero value
// alike, is refused with an [*UnroutedSeverityError] and reaches no stream. A
// default would pick a stream for a value none of them names, which is a
// consequence nobody declared: the halting stream would refuse a run the rule
// never meant to refuse, and any other would silence the rule on a surface that
// should have refused. site names the reporting site in the refusal.
//
// # Which sites read the declaration through it
//
// The stage runners of the pipeline and of the render route every rule they
// invoke through this function. The passes of the resolver, of the topology
// package and of the validator still choose a stream by hand at each call, so a
// rule invoked from one of them lands wherever that call appends it, whatever it
// declared.
func RouteBySeverity(site string, severity Severity, raised []Objection, streams Streams) error {
	if len(raised) == 0 {
		return nil
	}
	var stream func([]Objection)
	switch severity {
	case SeverityFatal:
		stream = streams.Fatal
	case SeverityWarning:
		stream = streams.Warning
	case SeverityEmissionFatal:
		stream = streams.EmissionFatal
	}
	if stream == nil {
		return &UnroutedSeverityError{Site: site, Severity: severity, Raised: len(raised)}
	}
	stream(raised)
	return nil
}

// UnroutedSeverityError is the refusal [RouteBySeverity] returns for findings
// declared at a severity the reporting site carries no stream for. It is a fault
// in the compiler, between a rule's declaration and the site that invokes it,
// rather than in any document.
type UnroutedSeverityError struct {
	// Site names the reporting site that refused.
	Site string

	// Severity is the severity the rule declared.
	Severity Severity

	// Raised is how many findings the rule raised.
	Raised int
}

// Error names the site, the declared severity and how many findings were
// refused.
func (e *UnroutedSeverityError) Error() string {
	return fmt.Sprintf("%s: a rule raised %d finding(s) at severity %q, which this site carries no stream for",
		e.Site, e.Raised, e.Severity)
}
