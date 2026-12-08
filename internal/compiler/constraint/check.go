// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"

// Check is a constraint check as a value: the sentinel naming the rule, what a
// violation of it does to the build, and the predicate itself. Its two type
// parameters are the whole of its declaration.
//
// V names the facts the check reads — one of the view interfaces, each of which
// exposes exactly the facts complete at one point in the compilation. Because a
// view exposes named facts and never a raw document, the type parameter states
// what the check reads exhaustively rather than approximately.
//
// There is no parameter for a host power, because a check declares none.
// Reading the filesystem, resolving a plugin, fetching an artifact, reading
// workspace configuration are what the compiler reaches for while it produces
// facts, never what a predicate does; so the power is declared on the stage
// whose fact production exercises it, and a stage reaching for nothing declares
// that rather than omitting it. A check receives its view and its subject and
// nothing else, so every value it reads was already produced for it, including
// every value some production used a power to obtain. A view is not the route
// to a power either: no accessor hands back a callable, and a guard in this
// package refuses one that does.
//
// S names what the check is invoked once per. A subject also carries the
// provenance of the thing it stands for, which is how an objection acquires a
// source file and a locator without the check assembling either.
//
// # It carries no stage, no caller list and no traversal
//
// That absence is the mechanism, not an omission. The point in the compilation
// a check runs at follows from V: it is the point at which the innermost view
// in V's embedding chain is satisfied, and views embed one another, so their
// order is a fact the compiler already knows. Which callers exercise the check
// follows from the same value intersected with how far each caller compiles.
// What the check iterates follows from S.
//
// A Stage field would let a declaration and a computation disagree about the
// same check, which is the arrangement this framework replaces: a placement
// asserted next to the facts it is supposed to follow from is a placement a
// reviewer has to audit by reconstructing the author's reasoning. A caller list
// would go stale the moment a caller was added. A traversal field would make a
// check able to choose what "once" means for it, and "once per instance of S"
// is exactly what the framework owns.
//
// # What constrains each parameter
//
// V is constrained by [View], the contract every view satisfies. View declares
// no method, so the constraint admits any type today; it is written as View
// rather than as the empty constraint because the name is what states the
// intent, and because a method added to the base contract tightens this
// constraint in the same edit rather than needing one here.
//
// S is constrained by [Subject]. Every subject kind embeds Subject and adds its
// own unexported marker, so a check declaring one kind cannot be handed
// another, and no type declared outside this package satisfies Subject at all.
//
// Both parameters are named at every use, because Go has no type-parameter
// defaults. That is the reason each one has to earn its place: a parameter
// carrying no value position would still have to be written out at every
// declaration, so the cost of an idle one is paid by every author.
type Check[V View, S Subject] struct {
	// Sentinel names the rule the check enforces. An objection the check
	// raises carries it, and it is the identity a caller matches on.
	//
	// It is a registered identity rather than any error, so a rule has a
	// registered condition — a code, a short code and a sentence — from the
	// moment it is declared, and one without does not compile. The accessor a
	// package publishes for the condition returns that type for exactly this
	// reason; one returning error publishes the value for matching alone.
	Sentinel cerrors.Identity

	// Severity is what a raised objection does to the build. The stage runners
	// of the pipeline and of the render read it through [RouteBySeverity],
	// which picks the stream an objection lands on from this value alone; that
	// function names the passes that still choose a stream by hand.
	Severity Severity

	// SubjectOnly, when non-empty, declares that this check's predicate draws
	// its whole input from its subject, so V names no fact the check consumes.
	//
	// A predicate over the subject alone is a real shape rather than an
	// oversight. An identity, a locator or a name is a property of the thing
	// the check is asked about, carried by the subject and supplied by no view.
	// Such a check still names a view, because V is what fixes the point in the
	// compilation it runs at, and it names the point where the rule has to be
	// asked rather than a point some fact placed it at.
	//
	// The value names what the predicate reads from its subject and why that is
	// not a view fact. It is prose naming an accessor rather than a bare flag
	// for two reasons that pull the same way: a flag is satisfiable by saying
	// nothing, and a claim stated in terms of the body can be held against the
	// body — a value naming something this predicate does not read is
	// describing some other check.
	//
	// It says nothing about how wide V is. A predicate that does read a fact
	// still declares the view its facts require, and this field does not excuse
	// a view wider than they do.
	//
	// Leaving it empty is the ordinary case.
	SubjectOnly string

	// Run evaluates the rule against the facts and one subject instance, and
	// returns one objection per violation it finds — nil when the input
	// satisfies the rule.
	//
	// It takes exactly the view and the subject. Everything else a check could
	// want is either a fact, and therefore on the view, or a host power, which
	// a check never declares — a power is declared on the stage whose fact
	// production exercises it, and no predicate holds one.
	Run func(V, S) []Objection
}
