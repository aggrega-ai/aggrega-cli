// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"fmt"

	"github.com/aggrega-ai/aggrega-cli/internal/gotmpl"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// AssertionContext is the template data bound to one assertion-evaluation
// invocation. The shape matches §The template context in
// language-reference/templates/assertions-block.md.
//
// Field availability by the stage each assertion kind is evaluated at:
//
//   - Component / Feature assertions, at the graph stage (the finalised
//     graph): Values, Infra, Uses, Features, Metadata are populated;
//     Provides, Locals, Recipe are nil (a missingkey=error halt fires on
//     accidental references).
//   - Recipe / FeatureRecipe assertions, at the hydrated stage (each node's
//     locals and provides resolved): all fields populated.
//
// Iteration order across nested maps is alphabetical-key-ordered (matches
// the renderer's TemplateAlphabeticalMapDeep discipline). Author order is
// preserved at the OrderedMap layer but flattened to alphabetical at the
// template-render boundary; assertion predicates don't depend on key
// iteration order.
// The json tags name the keys an assertion body reads, and each one spells the
// field name exactly. They are declared rather than left to a fallback because
// the delivered key set is a published authoring contract: catalog assertions are
// written against these spellings, so the surface states them instead of
// inheriting whatever a tag-less field would be named.
type AssertionContext struct {
	Values   map[string]any          `json:"values"`
	Infra    map[string]any          `json:"infra"`
	Uses     map[string]any          `json:"uses"`
	Features map[string]any          `json:"features"`
	Metadata map[string]any          `json:"metadata"`
	Provides map[string]any          `json:"provides"`
	Locals   map[string]any          `json:"locals"`
	Recipe   *AssertionRecipeContext `json:"recipe"`
}

// AssertionRecipeContext exposes Recipe-specific surface to Recipe /
// FeatureRecipe assertions: metadata for identity (name, version, etc.) plus
// source for the chart or module the Recipe sources. Nil for Component /
// Feature assertions.
//
// The json tags carry the same reason as AssertionContext's: the delivered key
// set is what assertion bodies are authored against, so it is declared here.
type AssertionRecipeContext struct {
	Metadata map[string]any `json:"metadata"`
	Source   any            `json:"source"`
}

// EvaluateAssertion runs the named template body against the context. The
// evaluator uses missingkey=error: any reference to a missing key halts
// with a no-such-key diagnostic. Authors needing optional-field idioms
// use hasKey to gate the reference, or the optional helper, which takes
// the map, the key and the fallback and performs the presence check
// directly: `optional .values "optional" <fallback>`. (Plain Sprig default
// does NOT work under missingkey=error: the bare reference
// `.values.optional` halts before default can fire. Reading the key
// through index does not help either: index of a map key the map does not
// hold halts naming the key, on this surface as on every other.)
//
// It reads every number the context carries as a number, exactly as a value
// template does: `if`, `with`, `not`, `empty` and `default` take a zero as empty,
// a number prints in its shortest decimal form, and an authored decimal equals the
// same number written in the body. Telling an authored 0 from an absent key is the
// presence helpers' job, `hasKey` and `optional`.
//
// Its eq, ne, lt, le, gt and ge compare numbers by value whatever kind carries
// them, and refuse a number against text naming both kinds; the bindings and
// their full behaviour are [gotmpl.AssertionComparisons].
//
// Returns nil on pass (template renders to empty/whitespace and no fail
// call). Returns a non-nil error wrapping ErrAssertionFailed on
// {{ fail "..." }} invocation. An execution that stops for any other reason
// carrying no condition of its own — a missingkey=error halt above all — is
// the assertion stopping too, so it wraps ErrAssertionFailed as well, its text
// carrying the template engine's; [AssertionCalledFail] tells the two apart. An
// execution failure that names a condition of its own keeps it, and a parse
// failure wraps the template engine's error alone.
//
// withheld names what of ctx an author declared sensitive. An assertion whose
// body reads such a value and fails on a fail call whose sentence is written out
// in the body reports that sentence as written, whatever branch led to the call.
// Any other failure of such a body reports its own sentence with the placeholder
// where the value stood, or, where what it did depended on what the value holds,
// the failing position and a sentence saying the text is withheld — never the
// value. The condition it reports is unchanged either way.
func EvaluateAssertion(name, body string, ctx AssertionContext, withheld redact.Keys) error {
	// The assertion surface declares no narrowing: every field the context type
	// defines is readable from an assertion. What it contributes is two things.
	// fail is the one function that exists only here, because an assertion is the
	// only surface whose purpose is to halt the build rather than to produce text.
	// And it reads every number as a number through the one reading the value
	// surface uses — the numbers field below — and compares with the comparison set
	// the value surface installs, so an author's number means the same thing in an
	// assertion as in a value template.
	funcs := gotmpl.AssertionComparisons()
	funcs[failFunction] = assertionFail
	_, err := templateEval{
		name:       name,
		text:       body,
		scope:      templateScope{}.with(ctx, withheld),
		missingKey: missingKeyError,
		numbers:    true,
		extraFuncs: funcs,
		failed: func(stage templateEvalStage, err error) error {
			// The caller that knows where the assertion was written names it, with its
			// entity and instance; the template engine's own text beneath already
			// carries the name it was handed. A wrap here quoting that name again
			// would state it twice on one line.
			if stage == stageParse {
				return fmt.Errorf("parse: %w", err)
			}
			if _, coded := cerrors.ShortCodeOf(err); !coded {
				err = &assertionTextStop{err: err}
			}
			return err
		},
	}.run()
	return err
}

// assertionFail is the fail an assertion calls: it halts with the assertion
// condition followed by the author's message, and composes its text from that
// message alone. It is a named function rather than a literal at the binding
// because the evaluator recognises it by identity — see
// [templateEval.failComposesFromMessage] — to release a failure whose message is
// written out in the assertion.
func assertionFail(msg string) (string, error) {
	return "", fmt.Errorf("%w: %s", ErrAssertionFailed(), msg)
}

// assertionTextStop is an assertion that stopped while it was evaluated rather
// than by calling fail: a key it reads that the context does not hold, or any
// other execution failure that names no condition of its own.
//
// It carries the assertion condition, because the stop is the assertion halting
// the build and a reader holding it looks it up under that condition like any
// other. Its text is the condition's sentence followed by the template engine's
// own, which names the key and the position — the shape a fail call's text takes,
// the condition's sentence followed by what the author wrote. The engine's error
// is kept as text rather than as a second branch of the chain, so the stop reads
// as one chain from the build's head down, as a fail call does; it carries no
// condition of its own, which is when this wraps it. It stays distinguishable
// from a fail call because the two are judged differently where an entity is
// checked on its own — see [AssertionCalledFail].
type assertionTextStop struct {
	err error
}

func (s *assertionTextStop) Error() string {
	return ErrAssertionFailed().Error() + ": " + s.err.Error()
}

// Unwrap yields the assertion condition, so it is the identity a reader of the
// chain finds.
func (s *assertionTextStop) Unwrap() error { return ErrAssertionFailed() }

// AssertionCalledFail reports whether err stopped on an assertion that called
// fail, as opposed to one that stopped on its own text — a key it reads that the
// context does not hold. Both carry the assertion condition; only the first is
// a verdict the assertion's author wrote.
func AssertionCalledFail(err error) bool {
	if !errors.Is(err, ErrAssertionFailed()) {
		return false
	}
	var stop *assertionTextStop
	return !errors.As(err, &stop)
}
