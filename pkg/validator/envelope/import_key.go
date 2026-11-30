// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package envelope

import (
	"fmt"
	"slices"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/documentview"
	aggerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	jsonvalidator "github.com/aggrega-ai/aggrega-cli/pkg/validator/jsonschema"
)

// ErrImportKeyWhereNothingImports is the sentinel for an authored document that
// writes `$import` as a key of a map whose field does not accept `$import:`.
//
// `$import:` replaces a field's whole content only where the field accepts it: a
// Recipe's or FeatureRecipe's valuesMapping, workload and each artifacts entry, a
// Release's parameters, a Component's or Feature's schema, each of its pillars and
// its sockets' value and infra contracts. The maps an entity writes as names —
// assertions, provides, locals, output labels, a structured source, attachment
// slots, an Aggregate's parameters and exported components, a Plugin's runtime
// configuration — hold their entries as written, so a `$import` key in one of them
// is read as one more entry under that name: in assertions a rule whose body is
// the reference text and which therefore never fails, in provides a published key
// named `$import`. The author asked for the content to come from elsewhere, and
// nothing would say it did not.
//
// It is asked by this package's gate, after the document has passed its kind's
// schema. The schema admits the key because these maps are open maps of names,
// and narrowing them would refuse documents the schema of an earlier release
// accepts, so the rule is applied here instead. The rule is declared as a check
// for each authored kind that writes such a map, each reading the keys the
// presented document writes into its maps of names, and the gate presents the
// document and invokes the one for its kind. The violation is reported as an
// *Error, one finding per field positioned at its `$import` key, and it matches
// ErrEntityEnvelope as well as this sentinel, so a caller gating on the gate's one
// sentinel still catches it.
//
// The per-instance blocks are refused the same way. A component's or an attachment's
// `values` in an Aggregate, `infra` in a Release, the `annotations` of either, the
// `values` or `infra` of a connection a component or an attachment draws, and a
// Feature's appliesToAnyOf entries written as a flat map each hold their keys as
// written, whatever the contract of the Component or Feature they configure admits:
// `$import` is a language directive, so a block never takes content from it, and a
// key spelled so is one more entry named `$import` that nothing says is not wanted.
//
// Writing one entry of these maps as `{$import: …}` is a different refusal: the
// schema refuses it, because an entry's value is text.
func ErrImportKeyWhereNothingImports() error { return errImportKeyWhereNothingImports }

var errImportKeyWhereNothingImports = aggerrors.Register("import-key-where-nothing-imports", aggerrors.Meta{
	ShortCode: "E0383",
	Message:   "a `$import` key is written in a field that does not accept `$import:`; write the field's entries in place",
	RulePlace: aggerrors.RuleOverAuthoredInput(),
})

// importKey is the key that, written as the only key of a field's map, asks for
// the field's whole content to be read from elsewhere.
const importKey = documentview.ImportKey

// adviceWriteEntriesInPlace is the advice for a `$import` key written where
// nothing imports.
const adviceWriteEntriesInPlace = "write the field's entries in the document itself, each under its own name; " +
	"`$import:` replaces a field's whole content only where that field accepts it"

// namedMap is one map of names a presented document writes: the field a finding
// names, as its path beneath `spec`, and the keys the map writes.
type namedMap struct {
	field string
	keys  []string
}

// importKeysInNamedMaps is the rule itself: no map of names holds a key spelled
// `$import`. It raises one objection per map that does, in the order the maps are
// given, each carrying the field's path beneath `spec` as its one value.
//
// It is one function over every authored kind that writes such a map, and the
// declarations below hand it the maps each was invoked for. The rule does not vary
// by kind; which maps a kind writes is the document-kind axis the declarations
// express. Each declaration lists its kind's maps in the order the kind's schema
// declares the fields, so two runs over one document report the same fields in the
// same order.
func importKeysInNamedMaps(s constraint.DocumentSubject, maps []namedMap) []constraint.Objection {
	var out []constraint.Objection
	for _, m := range maps {
		if slices.Contains(m.keys, importKey) {
			out = append(out, s.RaiseWithAdvice(
				ErrImportKeyWhereNothingImports(),
				adviceWriteEntriesInPlace,
				constraint.Uncaptioned(m.field),
			))
		}
	}
	return out
}

// importKeysInBlocks is the same rule over the per-instance blocks of an authored
// document: the document's presentation names each block that writes the key, as
// its path beneath `spec`, and the rule raises one objection per block in the order
// given. The condition is the one importKeysInNamedMaps raises, so the diagnostic
// does not turn on whether the key sits in a map directly under `spec` or deeper.
func importKeysInBlocks(s constraint.DocumentSubject, blocks []string) []constraint.Objection {
	var out []constraint.Objection
	for _, block := range blocks {
		out = append(out, s.RaiseWithAdvice(
			ErrImportKeyWhereNothingImports(),
			adviceWriteEntriesInPlace,
			constraint.Uncaptioned(block),
		))
	}
	return out
}

// writtenSourceKey presents a structured source's key as a map of names: the key
// alone where the source writes it, and nothing where it does not.
func writtenSourceKey(written bool) []string {
	if written {
		return []string{importKey}
	}
	return nil
}

// recipeNamedMapsHoldNoImportKey refuses a Recipe writing `$import` in one of its
// maps of names: its structured source, locals, provides, output labels and
// assertions.
//
// It is one of several declarations of one rule, and the plurality is forced by
// the check type rather than chosen: a check reads one presentation, and each
// authored kind's facts are filed apart. All raise the same condition, so the
// diagnostic an author reads does not turn on which kind they wrote.
var recipeNamedMapsHoldNoImportKey = constraint.Check[
	constraint.DocumentView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrImportKeyWhereNothingImports(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.DocumentView, s constraint.DocumentSubject) []constraint.Objection {
		doc := s.SourceFile()
		_, source := v.RecipeAuthoredSourceField(doc, importKey)
		return importKeysInNamedMaps(s, []namedMap{
			{field: "source", keys: writtenSourceKey(source)},
			{field: "locals", keys: v.RecipeLocalNames(doc)},
			{field: "provides", keys: v.RecipeProvidesKeys(doc)},
			{field: "outputLabels", keys: v.RecipeOutputLabelKeys(doc)},
			{field: "assertions", keys: v.RecipeAssertionNames(doc)},
		})
	},
}

// featureRecipeNamedMapsHoldNoImportKey refuses a FeatureRecipe writing `$import`
// in one of its maps of names: its structured source, locals, provides and
// assertions. Why the rule has a declaration per kind is stated on the Recipe's.
var featureRecipeNamedMapsHoldNoImportKey = constraint.Check[
	constraint.DocumentView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrImportKeyWhereNothingImports(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.DocumentView, s constraint.DocumentSubject) []constraint.Objection {
		doc := s.SourceFile()
		_, source := v.FeatureRecipeAuthoredSourceField(doc, importKey)
		return importKeysInNamedMaps(s, []namedMap{
			{field: "locals", keys: v.FeatureRecipeLocalNames(doc)},
			{field: "provides", keys: v.FeatureRecipeProvidesKeys(doc)},
			{field: "source", keys: writtenSourceKey(source)},
			{field: "assertions", keys: v.FeatureRecipeAssertionNames(doc)},
		})
	},
}

// componentNamedMapsHoldNoImportKey refuses a Component writing `$import` in one
// of its maps of names: its featuresSchema and assertions. Why the rule has a
// declaration per kind is stated on the Recipe's.
var componentNamedMapsHoldNoImportKey = constraint.Check[
	constraint.DocumentView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrImportKeyWhereNothingImports(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.DocumentView, s constraint.DocumentSubject) []constraint.Objection {
		doc := s.SourceFile()
		return importKeysInNamedMaps(s, []namedMap{
			{field: "featuresSchema", keys: v.ComponentAttachmentSlotNames(doc)},
			{field: "assertions", keys: v.ComponentAssertionNames(doc)},
		})
	},
}

// featureNamedMapsHoldNoImportKey refuses a Feature writing `$import` in one of
// its maps of names, its featuresSchema and assertions, or as a key of an
// appliesToAnyOf entry written as a flat map. Why the rule has a declaration per
// kind is stated on the Recipe's.
var featureNamedMapsHoldNoImportKey = constraint.Check[
	constraint.DocumentView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrImportKeyWhereNothingImports(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.DocumentView, s constraint.DocumentSubject) []constraint.Objection {
		doc := s.SourceFile()
		return append(importKeysInNamedMaps(s, []namedMap{
			{field: "featuresSchema", keys: v.FeatureAttachmentSlotNames(doc)},
			{field: "assertions", keys: v.FeatureAssertionNames(doc)},
		}), importKeysInBlocks(s, v.FeatureSelectorImportKeyTerms(doc))...)
	},
}

// aggregateNamedMapsHoldNoImportKey refuses an Aggregate writing `$import` in one
// of its maps of names, its parameters and exportedComponents, or at the root of a
// per-instance block: the `values` and `annotations` of its components, subsystems
// and attachments and the `values` of the connections they draw. Why the rule has a
// declaration per kind is stated on the Recipe's.
var aggregateNamedMapsHoldNoImportKey = constraint.Check[
	constraint.DocumentView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrImportKeyWhereNothingImports(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.DocumentView, s constraint.DocumentSubject) []constraint.Objection {
		doc := s.SourceFile()
		return append(importKeysInNamedMaps(s, []namedMap{
			{field: "parameters", keys: v.DeclaredParameterKeys(doc)},
			{field: "exportedComponents", keys: v.AggregateExportedComponentNames(doc)},
		}), importKeysInBlocks(s, v.AggregateInstanceImportKeyBlocks(doc))...)
	},
}

// releaseInstanceBlocksHoldNoImportKey refuses a Release writing `$import` at the
// root of a per-instance block: the `annotations` of its boundaries and routed
// components, and the `infra` of its routed components, attachments and the
// connections they draw. Why the rule has a declaration per kind is stated on the
// Recipe's.
var releaseInstanceBlocksHoldNoImportKey = constraint.Check[
	constraint.DocumentView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrImportKeyWhereNothingImports(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.DocumentView, s constraint.DocumentSubject) []constraint.Objection {
		return importKeysInBlocks(s, v.ReleaseInstanceImportKeyBlocks(s.SourceFile()))
	},
}

// pluginNamedMapsHoldNoImportKey refuses a Plugin entity writing `$import` in its
// runtime.configKV map. Why the rule has a declaration per kind is stated on the
// Recipe's.
var pluginNamedMapsHoldNoImportKey = constraint.Check[
	constraint.DocumentView,
	constraint.DocumentSubject,
]{
	Sentinel: ErrImportKeyWhereNothingImports(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.DocumentView, s constraint.DocumentSubject) []constraint.Objection {
		return importKeysInNamedMaps(s, []namedMap{
			{field: "runtime.configKV", keys: v.PluginRuntimeConfigKeys(s.SourceFile())},
		})
	},
}

// importKeyObjections presents a document and invokes the declaration of the rule
// for its kind, returning what the rule raised; a kind that writes no map of names
// is not asked, and neither is a document presentDocument does not present.
func importKeyObjections(kind Kind, path string, data []byte) []constraint.Objection {
	view, presented := presentDocument(kind, path, data)
	if !presented {
		return nil
	}
	switch kind {
	case KindRecipe:
		return constraint.RunOnDocument(path, view, recipeNamedMapsHoldNoImportKey)
	case KindFeatureRecipe:
		return constraint.RunOnDocument(path, view, featureRecipeNamedMapsHoldNoImportKey)
	case KindComponent:
		return constraint.RunOnDocument(path, view, componentNamedMapsHoldNoImportKey)
	case KindFeature:
		return constraint.RunOnDocument(path, view, featureNamedMapsHoldNoImportKey)
	case KindAggregate:
		return constraint.RunOnDocument(path, view, aggregateNamedMapsHoldNoImportKey)
	case KindRelease:
		return constraint.RunOnDocument(path, view, releaseInstanceBlocksHoldNoImportKey)
	case KindPlugin:
		return constraint.RunOnDocument(path, view, pluginNamedMapsHoldNoImportKey)
	}
	return nil
}

// importKeyWhereNothingImports refuses a document writing `$import` as a key of a
// map whose field does not accept `$import:`, and returns nil for every other
// document.
//
// It renders what the rule raised into this package's *Error: one finding per
// field, positioned at the field's `$import` key where the document writes the key
// in that map itself, its sentence naming the field. The condition and the advice
// are read off the objections rather than named here, because the rule is what
// raised them.
func importKeyWhereNothingImports(key compiledKey, path string, data []byte) error {
	objections := importKeyObjections(key.kind, path, data)
	if len(objections) == 0 {
		return nil
	}

	e := &Error{
		Kind:      key.kind,
		Path:      path,
		condition: objections[0].Sentinel(),
		advice:    objections[0].Advice(),
	}
	locate, _ := fieldLocator(data, path)
	e.Positions = make(map[string]aggerrors.SourceLocation, len(objections))
	for _, o := range objections {
		// The rule supplies the field's path beneath spec as its one value; see
		// importKeysInNamedMaps.
		field := o.Detail()[0]
		at := "spec." + field + "." + importKey
		if loc, ok := locate(at); ok {
			e.Positions[at] = loc
		}
		e.Findings = append(e.Findings, jsonvalidator.Finding{
			FieldPath: at,
			Message: fmt.Sprintf("spec.%s does not accept `$import:`, so this is read as an entry named %q "+
				"and imports nothing", field, importKey),
		})
	}
	return e
}
