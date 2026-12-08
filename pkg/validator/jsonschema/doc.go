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
//     When present on a node, the adapter evaluates the predicate against
//     the instance and the surrounding parameter context. While it holds,
//     what the walk reports in the subtree stands, then: branch included;
//     while it does not, all of that is withdrawn and the instance is
//     walked through the else: branch where one is authored, and left
//     unconstrained where none is.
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
// A predicate whose template cannot run on the instance — a function handed a
// value of a type it does not take, a key an index does not find — emits a
// Finding at the position it applies at, under its own keyword, carrying the
// template's reason. Nothing else in the report is dropped for it, and a
// when: predicate that reaches no verdict withdraws nothing it gates.
//
// Written inside a reusable definition, either predicate applies wherever a
// reference applies the definition, read there as it would be written out in
// place: x-aggrega-when: gates that position and reads that position's
// surrounding object, and x-aggrega-validate: checks the value there. A
// definition a reference reaches nowhere gates and checks nothing, and one that
// contains itself applies its predicates at every depth the value reaches.
//
// The wrapper that the compact-form compiler emits for non-trivial when:
// cases (if: true + then: + optional else: + x-aggrega-when:) is walked
// as any consumer would read it — its if: accepts every value, so its
// then: applies and its else: never does — and the predicate then decides
// whether what it reported stands. The wrapper exists as a
// degraded-but-not-wrong fallback for standard JSON Schema 2020-12
// consumers that do not recognise x-aggrega-when:.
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
// byte-identical Reports. Both halves of that are load-bearing and they are
// separate properties: the same findings, in the same order.
//
// The set is the harder half. A JSON Schema library evaluates an object's
// declared properties, its key set and its combinator branches by iterating
// maps, and stops at the first failure it reaches — so where two values are
// equally at fault it reports one of them, and which one differs between
// runs. Sorting a report assembled that way fixes the order of whatever it
// happens to contain and leaves the contents varying. The adapter therefore
// reaches every position itself, in an order fixed by the instance rather
// than by a map, and asks the library only about positions where there is
// nothing left to choose between.
//
// Every position is reached that way, the ones behind references included.
// Before anything is built, a document whose references name anything but its
// root definitions by name is rewritten so that every reference does, each
// pointing at a copy of what it named (see carryReferences), so every position
// stands up on its own and is walked; a position that still does not is
// refused when the validator is built. A reference standing beside constraints
// of its own is walked as a branch applied in place beside them, and a
// definition met again inside its own expansion — a structure that contains
// itself — is walked through the branch already built for it, as deep as the
// value goes. The else: branch of a node carrying x-aggrega-when: and the
// then: branch of the wrapper beside it are walked as a combinator branch is.
// So no subtree is left to one library call that reports whichever of several
// failures it meets first. The one reference left as written is a definition
// that names itself without a value between — an allOf naming its own
// definition, say — which no validator can finish checking.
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
//   - The conditional applicator if/then/else, at a node carrying
//     x-aggrega-when: too, where the predicate then decides whether what it
//     reported stands.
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
// Everything else — every other scalar constraint, so type, enum, const and
// the numeric and string bounds — is evaluated by the underlying library at the
// single position that declares it. Those carry no ordering hazard: one
// position, one constraint, one message, with no map iterated to produce it.
// dependentRequired is the one exception the library would iterate a map for,
// and it is handed to the library one trigger at a time, in trigger order, so
// each unmet requirement is named, in the library's own words, on every call.
//
// Where the library evaluates a whole subtree on the walk's behalf — the schema
// a reference left as written names, as the reproducible-reports section
// describes — format is still checked, by a sweep of that subtree for it.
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
// Its bounds are deliberate, and none of them is silent: each refuses the
// schema when the validator is built, naming the position.
//
// An x-aggrega-when: or x-aggrega-validate: predicate is placed at the position
// of the schema it is written in: the instance root, a property declared by name,
// or a position a reference applies the definition holding it at. Written
// beneath items, prefixItems, contains, additionalProperties, patternProperties,
// propertyNames or a leftover-value keyword — in place, or in a definition a
// reference written there applies — it would apply to each element, entry or key
// a value holds, which is no position the validator places a predicate at. Such
// a schema is refused, with an error naming where the predicate or the reference
// is written and the keyword it sits beneath, because neither remaining choice
// is sound: left out, the predicate checks nothing; read at the position holding
// the keyword, it judges the whole array or map in place of each value in it.
//
// A document is checked as JSON Schema 2020-12 at every position, so one whose
// root declares any other dialect is refused, naming the $schema keyword: in
// draft-07, say, what stands beside a reference is ignored and dependencies and
// a list of items are read, and checked as 2020-12 such a document would be
// judged by rules it was not written to. A dialect written below the root is
// read as the schema library reads one there, which is not at all: the
// position holding it is judged by the root's dialect like every other.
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
// passes it. A keyword written as true constrains nothing and is never
// refused. No schema shipped with the compiler carries either keyword.
//
// A document whose references cannot be carried faithfully is refused too,
// naming where, because checked any other way it would be judged against a
// reading that differs from the document's. Three shapes cannot: a dynamic
// reference in a document that embeds a resource under an identifier of its
// own, which may name a different schema depending on where its evaluation
// starts, while the walk starts one at every position it checks; a schema
// carrying both a reference and a dynamic reference, which leaves no single
// reference the walk can stand in for what both name; and a reference naming an
// identifier or an anchor two different schemas declare, which names whichever
// of them the library happened to keep. A position whose schema
// still does not resolve on its own is refused, quoting the library's reason,
// because a position the walk cannot stand up is checked by nothing, and
// neither is anything beneath it.
//
// A reference is found the way the schema library finds it: against the
// resource its schema belongs to — the document, or a schema below it that
// declares an identifier of its own — as a pointer into the resource it names
// or an anchor declared there. So a reference inside an embedded resource
// names that resource's definitions and properties, never the root's, and a
// position is checked against the schema the document applies there, at the
// path of the value at fault, wherever the reference that reaches it points.
// No schema shipped with the compiler needs its references carried;
// TestNoShippedSchemaNeedsItsReferencesCarried pins that.
package jsonschema
