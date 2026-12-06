// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package jsonschema wraps the google/jsonschema-go library behind an
// adapter interface so the compiler's validator pipeline can run JSON
// Schema 2020-12 validation while honoring Aggrega's `x-aggrega-*`
// extension keywords. The adapter is the swap boundary between the
// compiler core and the concrete JSON Schema implementation; a future
// Wasm-validator socket extraction supplies an alternative implementation
// honoring the same Validator contract.
//
// The adapter recognises five extension keywords and overrides the
// library's default semantics for the first two:
//
//   - x-aggrega-when:  template predicate gating a JSON Schema subtree.
//     When present on a node, the adapter ignores the node's if:/then:/
//     else: keywords entirely; instead, it evaluates the predicate
//     against the instance and the surrounding parameter context, then
//     validates the instance against the then: branch (truthy) or the
//     else: branch (falsy + else: authored) or skips (falsy + no else:).
//   - x-aggrega-validate:  per-field template predicate; falsy result
//     emits a Finding carrying the x-aggrega-validateMessage: content.
//   - x-aggrega-selector:  pass-through metadata consumed elsewhere
//     (the catalog selector resolution machinery).
//   - x-aggrega-inject:    pass-through metadata consumed elsewhere
//     (the inject-mechanism resolution machinery).
//   - x-aggrega-sensitive: declares the value at a position sensitive. It
//     constrains nothing; a Validator built with WithholdSensitiveValues
//     reads it to decide what a finding may say (see below), and one built
//     without passes it through.
//
// The wrapper that the compact-form compiler emits for non-trivial when:
// cases (if: true + then: + optional else: + x-aggrega-when:) is
// vestigial under this adapter — the adapter never reads if:/then:/
// else: directly when x-aggrega-when: is present. The wrapper exists
// only as a degraded-but-not-wrong fallback for standard JSON Schema
// 2020-12 consumers that do not recognise x-aggrega-when:.
//
// The Validate entry point takes three arguments: the schema, the
// instance, and a Context carrying the runtime scope template predicates
// evaluate against (the Aggregate's resolved parameter map plus the
// surrounding object scope). This is the one place this validator
// departs from the standard "schema validates instance" model — Go
// template predicates require an evaluation scope, and the adapter
// surfaces it through the Context type explicitly.
//
// The adapter is intended for short-lived process use (CLI invocation;
// per-build resolution). Long-lived service consumers (catalog publishing
// pipelines, hub UI live validation) should refresh the adapter
// periodically or wrap it with a bounded LRU cache to avoid unbounded
// memory growth from the *Schema → *Resolved cache.
//
// # Reproducible reports
//
// Two runs of the same Validate call over the same instance produce
// byte-identical Reports, within one bound stated below. Both halves of that
// are load-bearing and they are separate properties: the same findings, in the
// same order.
//
// The set is the harder half. A JSON Schema library evaluates an object's
// declared properties, its key set and its combinator branches by iterating
// maps, and stops at the first failure it reaches — so where two values are
// equally at fault it reports one of them, and which one differs between
// runs. Sorting a report assembled that way fixes the order of whatever it
// happens to contain and leaves the contents varying. The adapter therefore
// reaches every position itself, in an order fixed by the instance rather
// than by a map, and asks the library only about positions where there is
// nothing left to choose between, outside the bound that follows.
//
// The bound is the subtrees the adapter hands the library whole, listed where
// format is described below: among them a position that cannot be stood up on
// its own, and the else: branch of a node carrying x-aggrega-when:. Each is
// checked with one library call, which reports the first failure it meets, so
// a value failing in more than one place inside such a subtree yields one
// finding; where those places are reached through a map, which of them the
// finding describes, and so its message and possibly its path, can differ
// between runs.
//
// The order is the rendered FieldPath, then Keyword, then Message, each
// compared as text. Two consequences follow from "as text" and are stated
// because a reader would otherwise have to infer them from one observation:
// an array index orders lexically rather than numerically, so a list long
// enough to reach ten places reports element 10 before element 2; and a
// property name containing a character below the path separator sorts ahead
// of a deeper path under a shorter name.
//
// # A value declared sensitive
//
// A schema library's sentence for a failed constraint quotes the value that
// failed it, which is what makes the sentence useful to an author — and what
// makes it unacceptable where the value is secret. A Validator built with
// WithholdSensitiveValues composes, for every finding at a position whose
// schema declares its value sensitive and at every position inside one, a
// sentence of its own from the schema: the keyword that refused the value, its
// constraint as the schema states it, and, where the value would have been, the
// redaction placeholder — the one fixed text every human-readable surface prints
// in place of a withheld value, carrying no length, no type and no hash of what
// it replaces. So a private key written where a pattern admits only a public one
// is refused with a sentence of the form
//
//	pattern: PLACEHOLDER does not satisfy pattern "-----BEGIN [A-Z ]*PUBLIC KEY-----" (the value is withheld because the schema declares it sensitive)
//
// where PLACEHOLDER stands for the redaction placeholder, and with the
// finding's path naming the key it was written under. Where the finding names
// no keyword the position declares, the sentence says only that the value does
// not satisfy the schema declared there.
//
// A declaration is inherited by every position beneath the one carrying it,
// whether the walk reaches that position itself or the library checks it as
// part of a subtree evaluated whole; in the second case the declaration is
// read off the failure's own location chain, or carried down by the format
// sweep. A declaration written beside a reference and one written inside the
// schema the reference names are both honoured.
//
// # What this adapter is the authority for
//
// The adapter is the authoritative enforcer of the keywords below, meaning
// it evaluates them itself, reports each violation at the path of the value
// that violates, and reports every one of several sibling violations rather
// than an arbitrary one:
//
//   - The declared-property families: properties, patternProperties,
//     additionalProperties in both its schema and its closed form, required
//     and dependentSchemas.
//   - The combinators: allOf, anyOf, oneOf and not.
//   - The array keywords: prefixItems, items, contains and the contains
//     count bounds.
//   - The key constraints: propertyNames and the property-count bounds.
//   - The conditional applicator if/then/else, except at a node carrying
//     x-aggrega-when:, where the predicate governs instead.
//   - The Aggrega extension keywords described above.
//   - The format keyword, which the library records and does not evaluate.
//     The names it may carry are the closed set package stringformat supports,
//     and New refuses a schema naming any other, wherever in the document the
//     name sits and whether or not an instance reaches it. A string value is
//     checked against its position's format beside every other constraint
//     there, so inside a combinator branch a format failure is a reason the
//     branch does not match, as any other failure is; a value that is not a
//     string passes, its type being its type keyword's to judge.
//
// A combinator branch is checked against the type its own shape requires
// before any of that shape is walked. A branch declaring properties,
// patternProperties, additionalProperties or dependentSchemas requires an
// object; given an instance that is not one, the adapter reports a type
// mismatch at that position and goes no further into the branch. Without
// that check each per-construct walk finds nothing to do — a non-object
// carries no keys to dispatch on — and the branch accepts a value its
// shape plainly refuses: a oneOf of a scalar form and an object form then
// matches on both branches, and the one real type mismatch surfaces as a
// spurious multiple-match at the combinator instead of at the value.
//
// Everything else — every other scalar constraint, so type, enum, const, the
// numeric and string bounds, dependentRequired — is evaluated by the
// underlying library at the single position that declares it. Those carry no
// ordering hazard: one position, one constraint, one message, with no map
// iterated to produce it.
//
// Where the library evaluates a whole subtree on the walk's behalf — the
// schema a reference names where the reference carries a constraint of its own
// beside it and so cannot stand in for it, the then: branch of a node carrying
// x-aggrega-when: under the always-true if: the compact form emits, the else:
// branch of such a node once its predicate is false, and a position that cannot
// be stood up on its own (below) — format is still checked, by a sweep of that
// subtree for it.
// The sweep follows only the applicators that apply unconditionally: declared,
// pattern and additional properties, array elements, allOf and in-document
// references. Inside anyOf, oneOf, not, if/then/else, dependentSchemas,
// contains or a nested x-aggrega-when: within such a subtree it does not
// descend, because deciding which branch applies there takes the evaluation
// the library performs; so a format there is not checked, and the sweep
// never refuses a value no constraint applies to.
//
// # What it is not the authority for
//
// Two bounds, both deliberate, and neither of them silent: the first refuses
// the schema when the validator is built, and the second is enforced by a
// coarser route whose costs are stated with it.
//
// unevaluatedProperties and unevaluatedItems are walked only where what
// counts as already-reached is computable from the position that declares
// them. Their meaning is assembled from what the neighbouring keywords
// matched, so a position that also carries a reference, a combinator, a
// conditional or a dependent schema puts part of that set out of reach: the
// applicator contributes matches this position cannot see. unevaluatedItems
// beside contains is out of reach for the same reason. A schema declaring
// either keyword out of reach is refused when the validator is built, with an
// error naming the keyword and its location in the schema document, wherever
// it is written, because neither remaining choice is sound: computed anyway,
// the set comes out too small and refuses values another applicator had in
// fact accepted; left out, the keyword is checked by nothing and every value
// passes it. So is a keyword within reach at a position the walk reduces,
// where the keyword's own schema does not resolve and so cannot be built for
// the walk to check. A keyword written as true
// constrains nothing and is never refused. No schema shipped with the compiler
// carries either keyword.
//
// A position the adapter cannot resolve on its own is enforced, but not by
// the walk, and what it loses is reporting precision rather than the
// constraint — format included, which the sweep described above checks
// there within the bound stated with it. Such a position is reached by a reference the adapter cannot
// resolve standalone — a pointer into a declared property rather than into a
// reusable definition, a pointer into another document, or a definition whose
// own references reach outside the definitions in scope — because standing a
// position up carries the definitions in scope onto it and nothing else, so
// only a name among those definitions still resolves there.
//
// The constraints at such a position are checked through the whole document
// instead, which is the one scope the reference does resolve in: the
// position's own schema is reached there by its location in the document, and
// the position's value, as the document being validated holds it, is judged
// against that schema alone. Judging the value alone is what keeps the check
// from reporting a second time on anything the walk already covered; it cannot
// leave anything uncovered either, because a position that cannot be resolved
// is not descended into, so its whole subtree is the walk's alone to miss, and
// that subtree is what the position's schema judges.
//
// Each such position is decided by its own value and nothing else, so which of
// them are named is the same on every call, whatever encloses them. A
// combinator, a conditional, a requirement or an enumeration at an enclosing
// value constrains that value rather than the position, and the walk reports
// it there: the schema of a declared property applies to the property's value
// whenever the value is present, whatever its siblings hold, so nothing around
// the position changes what it decides or keeps it from being decided. Every
// violated position is named, in position order — one declared inside a
// reusable definition the walk reached through a reference among them — except
// a position whose path runs through a property name containing a dot: a
// position is looked up in the document being validated by its dot-delimited
// path, where such a name reads as two, so that position is not checked here,
// on any call.
//
// Two costs, both stated because neither is visible from a passing document,
// and both those of the single library call each position is checked with.
// The library stops at the first failure it finds, so one finding is reported
// per position: where the value fails in more than one place inside the
// position, one of them is named, and where those places are reached through a
// map — two declared properties, two keys matched by a pattern or left to
// additional properties, two dependent schemas — which one can differ between
// calls. And the failure is named at the position the library's own location
// chain reached before the reference moved it, so it lands on the position
// carrying the reference rather than on the exact value beneath it. Prefer a
// reference into a reusable definition, which resolves and is reported in full,
// at the path of the value at fault.
// TestNoShippedSchemaCarriesAPositionThatCannotBeStoodUp pins the count of such
// positions at zero for every schema shipped with the compiler.
package jsonschema
