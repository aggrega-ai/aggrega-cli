// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/aggrega-ai/aggrega-cli/internal/authoredshape"
)

// walk is the pre-walk phase of New. Walks the schema recursively,
// collecting x-aggrega-when: and x-aggrega-validate: node positions,
// pre-compiling their templates, and building the else: branch of each
// x-aggrega-when: node for the walk.
//
// A predicate is placed at the position of the schema it is written in, and
// the walk follows only the keywords whose sub-schemas apply at a position it
// can name before an instance arrives: properties (each property's schema, at
// the instance path appended with the property name), and allOf/anyOf/oneOf,
// not, if/then/else and dependentSchemas, whose sub-schemas apply at the same
// instance position as the node holding them and add no path segment (then: /
// else: are walked whether or not the node carries x-aggrega-when:, so nested
// predicates inside them are discovered).
//
// Every other keyword holding a sub-schema — items, prefixItems, contains,
// additionalProperties, patternProperties, propertyNames and the leftover-value
// keywords — applies it at each element, entry or key an instance happens to
// hold, a position no predicate is placed at. What sits beneath such a keyword
// is walked by walkUnplaced instead, which records each predicate there, and
// each reference applying a definition there, so New refuses the schema rather
// than accepting a predicate that would check nothing, or the whole array or
// map in place of each value in it; see refuseUnplacedPredicates.
//
// What the walk finds is recorded in scope, at its instance path relative to
// the position the scope applies at: instancePath[start:]. The document is one
// scope, applying at the instance root. Each reusable definition is a scope of
// its own, walked where it is declared and applying wherever a reference
// reaches it: a reference is recorded in the scope holding it, at its position,
// and the definition it names is resolved against the definitions in scope
// there (defs, the enclosing ones overridden by nearer ones), as the index
// resolves it. So a predicate written inside a definition gates each position
// the definition applies at, evaluated against that position's surrounding
// object, as it would written out in place there; see placePredicates.
// instancePath is also the path an error names: for a definition, the path of
// the position declaring it.
//
// pointer is the node's own location in the schema document, composed as
// indexSubSchemas composes a position's; it names a position construction
// refuses. Every keyword holding several sub-schemas under names is visited in
// name order, so the same schema is refused for the same position on every
// run.
//
// The walk completes silently on success. Errors are *AdapterError
// wrapping ErrSchemaResolve (when a then: / else: branch fails to
// resolve) or ErrExtensionEval (when a template fails to parse).
func (a *googleAdapter) walk(s *jsonschema.Schema, scope *predicateScope, instancePath []string, start int, pointer string, defs map[string]*jsonschema.Schema) error {
	if s == nil {
		return nil
	}
	defs = definitionsInScope(defs, s.Defs)
	at := instancePath[start:]

	// Check Schema.Extra for x-aggrega-* extension keywords.
	if s.Extra != nil {
		if whenTpl, ok := s.Extra["x-aggrega-when"]; ok {
			if err := a.collectWhenNode(s, scope, instancePath, start, pointer, whenTpl); err != nil {
				return err
			}
		}
		if validateTpl, ok := s.Extra["x-aggrega-validate"]; ok {
			if err := a.collectValidateNode(s, scope, instancePath, start, validateTpl); err != nil {
				return err
			}
		}
	}

	// A reference applies the definition it names at this position, after
	// this node's own predicate, which gates the position as a whole.
	if _, definition, ok := localDefsTarget(s.Ref, defs); ok {
		scope.entries = append(scope.entries, predicateEntry{at: append([]string{}, at...), definition: definition})
	}

	// Recurse into sub-schemas. Recursion happens whether or not this
	// node carried x-aggrega-when: — nested predicates inside then: /
	// else: still need discovery.

	// Properties: each property's schema is a sub-schema at instance
	// path appended with the property name.
	for _, name := range sortedSchemaNames(s.Properties) {
		subPath := append(append([]string{}, instancePath...), name)
		if err := a.walk(s.Properties[name], scope, subPath, start, childPointer(pointer, name), defs); err != nil {
			return err
		}
	}

	// Composition keywords: each composing entry applies at the same
	// instance position as the parent node.
	for index, sub := range s.AllOf {
		if err := a.walk(sub, scope, instancePath, start, memberPointer(pointer, "allOf", strconv.Itoa(index)), defs); err != nil {
			return err
		}
	}
	for index, sub := range s.AnyOf {
		if err := a.walk(sub, scope, instancePath, start, memberPointer(pointer, "anyOf", strconv.Itoa(index)), defs); err != nil {
			return err
		}
	}
	for index, sub := range s.OneOf {
		if err := a.walk(sub, scope, instancePath, start, memberPointer(pointer, "oneOf", strconv.Itoa(index)), defs); err != nil {
			return err
		}
	}
	if s.Not != nil {
		if err := a.walk(s.Not, scope, instancePath, start, keywordPointer(pointer, "not"), defs); err != nil {
			return err
		}
	}

	// If/Then/Else: same instance position as parent.
	if s.If != nil {
		if err := a.walk(s.If, scope, instancePath, start, keywordPointer(pointer, "if"), defs); err != nil {
			return err
		}
	}
	if s.Then != nil {
		if err := a.walk(s.Then, scope, instancePath, start, keywordPointer(pointer, "then"), defs); err != nil {
			return err
		}
	}
	if s.Else != nil {
		if err := a.walk(s.Else, scope, instancePath, start, keywordPointer(pointer, "else"), defs); err != nil {
			return err
		}
	}

	if err := a.walkDefinitions(s, instancePath, pointer, defs); err != nil {
		return err
	}

	// DependentSchemas: each applies at the same instance position as the
	// parent node, once its trigger key is present.
	for _, trigger := range sortedSchemaNames(s.DependentSchemas) {
		if err := a.walk(s.DependentSchemas[trigger], scope, instancePath, start, memberPointer(pointer, "dependentSchemas", trigger), defs); err != nil {
			return err
		}
	}

	// Every other keyword holding a sub-schema applies it at positions no
	// predicate is placed at.
	for _, child := range subSchemas(s) {
		keyword, _, _ := strings.Cut(child.segment, "/")
		if placingKeywords[keyword] {
			continue
		}
		if err := a.walkUnplaced(child.schema, keyword, pointer+"/"+child.segment, defs, instancePath); err != nil {
			return err
		}
	}

	return nil
}

// placingKeywords are the keywords holding sub-schemas that walk follows itself:
// those applying their sub-schemas at the node's own instance position or at a
// property it declares by name, and the definition blocks, which are scopes of
// their own.
var placingKeywords = map[string]bool{
	"properties": true, "allOf": true, "anyOf": true, "oneOf": true, "not": true,
	"if": true, "then": true, "else": true, "dependentSchemas": true, "$defs": true, "definitions": true,
}

// walkDefinitions walks each definition s declares as a scope of its own. A
// definition applies at no position until a reference reaches it, so a
// predicate inside one gates nothing where it is declared. Every one is walked,
// referenced or not, so a template that does not parse is refused wherever it is
// written.
func (a *googleAdapter) walkDefinitions(s *jsonschema.Schema, instancePath []string, pointer string, defs map[string]*jsonschema.Schema) error {
	for _, keyword := range []string{"$defs", "definitions"} {
		declared := s.Defs
		if keyword == "definitions" {
			declared = s.Definitions
		}
		for _, name := range sortedSchemaNames(declared) {
			definition := declared[name]
			own := &predicateScope{}
			a.definitionPredicates[definition] = own
			if err := a.walk(definition, own, instancePath, len(instancePath), memberPointer(pointer, keyword, name), defs); err != nil {
				return err
			}
		}
	}
	return nil
}

// unplacedPredicate is a predicate, or a reference applying a definition, met
// beneath a keyword that applies its sub-schema at positions no predicate is
// placed at. Exactly one of predicate and definition is set.
type unplacedPredicate struct {
	// pointer is where it is written in the schema document.
	pointer string
	// keyword is the keyword it sits beneath.
	keyword string
	// predicate is the predicate keyword written in place.
	predicate string
	// definition and name are the definition a reference applies.
	definition *jsonschema.Schema
	name       string
}

// walkUnplaced records, for refuseUnplacedPredicates to judge once the walk is
// over, every predicate and every reference applying a definition in s and
// beneath it, s being a sub-schema that keyword applies at positions no
// predicate is placed at. pointer is s's own location in the schema document. The
// definitions declared on the way are walked as scopes of their own, as walk
// walks them, since a definition applies wherever a reference reaches it rather
// than where it is declared.
func (a *googleAdapter) walkUnplaced(s *jsonschema.Schema, keyword, pointer string, defs map[string]*jsonschema.Schema, instancePath []string) error {
	if s == nil {
		return nil
	}
	defs = definitionsInScope(defs, s.Defs)
	for _, predicate := range []string{"x-aggrega-when", "x-aggrega-validate"} {
		if _, ok := s.Extra[predicate]; ok {
			a.unplaced = append(a.unplaced, unplacedPredicate{pointer: pointer, keyword: keyword, predicate: predicate})
		}
	}
	if name, definition, ok := localDefsTarget(s.Ref, defs); ok {
		a.unplaced = append(a.unplaced, unplacedPredicate{pointer: pointer, keyword: keyword, definition: definition, name: name})
	}
	if err := a.walkDefinitions(s, instancePath, pointer, defs); err != nil {
		return err
	}
	for _, child := range subSchemas(s) {
		if held, _, _ := strings.Cut(child.segment, "/"); held == "$defs" || held == "definitions" {
			continue
		}
		if err := a.walkUnplaced(child.schema, keyword, pointer+"/"+child.segment, defs, instancePath); err != nil {
			return err
		}
	}
	return nil
}

// settlePredicates refuses a predicate the walk met where no predicate is
// placed (see refuseUnplacedPredicates), and then removes every reference to a
// definition from which no x-aggrega-when: or x-aggrega-validate: node can be
// reached, through any chain of references, so placing the predicates for an
// instance follows only the references that lead to one. A schema carrying no
// predicate — every schema shipped with the compiler — then places nothing on
// any call.
func (a *googleAdapter) settlePredicates() error {
	scopes := make([]*predicateScope, 0, len(a.definitionPredicates)+1)
	scopes = append(scopes, a.predicates)
	// Only membership is read from what is built below, so the order the
	// scopes are listed in reaches nothing.
	for _, scope := range a.definitionPredicates {
		scopes = append(scopes, scope)
	}
	carries := map[*predicateScope]bool{}
	for changed := true; changed; {
		changed = false
		for _, scope := range scopes {
			if carries[scope] {
				continue
			}
			for _, entry := range scope.entries {
				if entry.when != nil || entry.validate != nil || carries[a.definitionPredicates[entry.definition]] {
					carries[scope] = true
					changed = true
					break
				}
			}
		}
	}
	if err := a.refuseUnplacedPredicates(carries); err != nil {
		return err
	}
	for _, scope := range scopes {
		kept := scope.entries[:0]
		for _, entry := range scope.entries {
			if entry.definition == nil || carries[a.definitionPredicates[entry.definition]] {
				kept = append(kept, entry)
			}
		}
		scope.entries = kept
	}
	return nil
}

// refuseUnplacedPredicates returns the refusal of the first predicate the walk
// met where no predicate is placed — written there, or brought there by a
// reference applying a definition from which one can be reached, as carries
// records — and nil when there is none.
//
// Such a predicate would apply to each element, entry or key an instance holds,
// and a predicate is placed only at the position of the schema it is written in:
// the instance root, or a property declared by name. Accepted, it would check
// nothing, or be read against the whole array or map, so the schema is refused
// when the validator is built, naming where the predicate is written and the
// keyword it sits beneath. The walk records in a fixed order, so the same schema
// is refused for the same predicate on every run.
func (a *googleAdapter) refuseUnplacedPredicates(carries map[*predicateScope]bool) error {
	for _, site := range a.unplaced {
		if site.definition != nil && !carries[a.definitionPredicates[site.definition]] {
			continue
		}
		const remedy = " would apply to no position the validator can place: a predicate is checked only at the " +
			"instance root and at a property declared by name, so write the check on the property holding these " +
			"values, or state it with a schema keyword"
		at := "#" + site.pointer
		under := strconv.Quote(site.keyword)
		if site.definition == nil {
			return &AdapterError{
				Path:    instancePathFromPointer(site.pointer),
				Keyword: site.predicate,
				Message: "the predicate at " + at + " sits under " + under + ", so it" + remedy,
				Err:     ErrSchemaResolve(),
			}
		}
		applied := "a definition"
		if name := a.citation(site.name, ""); name != "" {
			applied = strconv.Quote(name)
		}
		return &AdapterError{
			Path:    instancePathFromPointer(site.pointer),
			Keyword: "$ref",
			Message: "the reference at " + at + " sits under " + under + " and applies " + applied +
				", which carries a predicate; that predicate" + remedy,
			Err: ErrSchemaResolve(),
		}
	}
	return nil
}

// definitionsInScope returns the definitions a reference at a node declaring
// local resolves against: those in scope around it, overridden by its own on
// a name both declare, as the index grafts them. It returns inScope itself
// when the node declares none.
func definitionsInScope(inScope, local map[string]*jsonschema.Schema) map[string]*jsonschema.Schema {
	if len(local) == 0 {
		return inScope
	}
	merged := make(map[string]*jsonschema.Schema, len(inScope)+len(local))
	// Each entry is a distinct key, so the order the two maps are read in does
	// not reach the result.
	maps.Copy(merged, inScope)
	maps.Copy(merged, local)
	return merged
}

// sortedSchemaNames returns the names a keyword holding sub-schemas under names
// declares, in ascending order.
func sortedSchemaNames(children map[string]*jsonschema.Schema) []string {
	names := make([]string, 0, len(children))
	for name := range children {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// collectWhenNode records an x-aggrega-when: position in scope, at its path
// relative to the scope (instancePath[start:]), after pre-compiling its
// template, pre-resolving the then: branch and indexing the else: branch for
// the walk.
//
// The else: branch is resolved on its own, with nothing carried onto it, so
// what it may reference is what a standalone schema may; it is then indexed
// exactly as a combinator branch is, so the walk reaches every position in it
// rather than handing it to the library whole. pointer is the node's own
// location in the schema document.
func (a *googleAdapter) collectWhenNode(s *jsonschema.Schema, scope *predicateScope, instancePath []string, start int, pointer string, rawTpl any) error {
	tplStr, ok := rawTpl.(string)
	if !ok {
		return &AdapterError{
			Path:    joinPath(instancePath),
			Keyword: "x-aggrega-when",
			Message: fmt.Sprintf("expected a template written as text; got %s", authoredshape.Of(rawTpl)),
			Err:     ErrExtensionEval(),
		}
	}
	tpl, err := template.New("when").Funcs(sprigFuncs).Parse(tplStr)
	if err != nil {
		return &AdapterError{
			Path:    joinPath(instancePath),
			Keyword: "x-aggrega-when",
			Message: "template parse: " + err.Error(),
			Err:     ErrExtensionEval(),
		}
	}

	wn := &whenNode{tpl: tpl}

	if s.Then != nil {
		resolved, err := s.Then.Resolve(nil)
		if err != nil {
			return &AdapterError{
				Path:    joinPath(instancePath),
				Keyword: "then",
				Message: "then: branch Resolve: " + err.Error(),
				Err:     ErrSchemaResolve(),
			}
		}
		wn.thenResolved = resolved
	}
	if s.Else != nil {
		if _, err := s.Else.Resolve(nil); err != nil {
			return &AdapterError{
				Path:    joinPath(instancePath),
				Keyword: "else",
				Message: "else: branch Resolve: " + err.Error(),
				Err:     ErrSchemaResolve(),
			}
		}
		// The branch resolved with nothing carried onto it, so indexing it the
		// same way resolves it again; a nil here would mean the two disagree,
		// and the refusal recorded with it is what New returns.
		wn.elseBranch = a.buildBranchIndex(s.Else, nil, "", keywordPointer(pointer, "else"))
	}

	scope.entries = append(scope.entries, predicateEntry{at: append([]string{}, instancePath[start:]...), when: wn})
	return nil
}

// collectValidateNode records an x-aggrega-validate: position in scope, at its
// path relative to the scope (instancePath[start:]), after pre-compiling its
// template and capturing the x-aggrega-validateMessage: content.
func (a *googleAdapter) collectValidateNode(s *jsonschema.Schema, scope *predicateScope, instancePath []string, start int, rawTpl any) error {
	tplStr, ok := rawTpl.(string)
	if !ok {
		return &AdapterError{
			Path:    joinPath(instancePath),
			Keyword: "x-aggrega-validate",
			Message: fmt.Sprintf("expected a template written as text; got %s", authoredshape.Of(rawTpl)),
			Err:     ErrExtensionEval(),
		}
	}
	tpl, err := template.New("validate").Funcs(sprigFuncs).Parse(tplStr)
	if err != nil {
		return &AdapterError{
			Path:    joinPath(instancePath),
			Keyword: "x-aggrega-validate",
			Message: "template parse: " + err.Error(),
			Err:     ErrExtensionEval(),
		}
	}

	message := ""
	if rawMsg, ok := s.Extra["x-aggrega-validateMessage"]; ok {
		if msgStr, ok := rawMsg.(string); ok {
			message = msgStr
		}
	}
	if message == "" {
		message = "x-aggrega-validate predicate failed"
	}

	scope.entries = append(scope.entries, predicateEntry{
		at:       append([]string{}, instancePath[start:]...),
		validate: &validateNode{tpl: tpl, message: message},
	})
	return nil
}

// joinPath formats a path slice as a slash-delimited string for error
// reporting and Finding.FieldPath. An empty path renders as "".
func joinPath(path []string) string {
	if len(path) == 0 {
		return ""
	}
	return strings.Join(path, ".")
}

// childPath names a property's position beneath path. At the root the
// property name stands alone.
func childPath(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// sortedKeys returns an object's keys in ascending order, which is the
// order every walk over an instance uses. Iterating the map directly is
// what makes a report name a different one of several failing keys on each
// run.
func sortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// indexSubSchemas populates a.subResolved and a.required by walking
// schema.Properties recursively. Each sub-schema at an
// instance-reachable position gets pre-resolved via the library's
// Resolve so the per-call Validate path does not pay resolution cost.
// The sorted instance keys at Validate time + this index together
// give deterministic multi-violation Reports.
//
// $defs graft for non-root sub-schemas: a sub-schema using
// `$ref → #/$defs/X` cannot standalone-resolve because its own
// $defs scope is empty (the entries live on the root or on an
// enclosing parent). At every non-root level, the walker clones the
// sub-schema via (*Schema).CloneSchemas() and grafts a merged $defs
// map onto the clone — ambient entries (each deep-cloned to keep
// the library's tree-uniqueness invariant intact across the
// construction sweep) plus any local entries the sub-schema
// declared. Local entries take precedence on name collision,
// matching JSON Schema 2020-12's nearest-enclosing-$defs semantic.
//
// The ambient set threads through recursion: the initial call from
// New() passes the root schema's $defs as the initial ambient; each
// level's graft computes the next ambient (parent's ambient unioned
// with the sub-schema's local entries) and passes it to descendants.
// So `$ref → #/$defs/X` resolves at any depth and against any
// enclosing scope, not only against the document root.
//
// PatternProperties, DependentSchemas and AdditionalProperties are
// indexed here too, each into its own branch structure, so the walk
// reaches them rather than leaving the library to iterate the matching
// instance keys.
//
// Alongside each position's full schema, the index carries that
// position reduced to its own keywords, with its declared property
// values pruned away. The per-call walk checks a position against the
// reduced copy: one call over a whole subtree reports whichever of
// several equally-failing children the library's map iteration reached
// first, and the walk reaches each child itself. A position carrying
// only a reference — the root included — is indexed as the schema it
// names, so the recursion descends into that schema's properties
// instead of stopping at a node that declares none.
//
// Every reference in the document names one of its root definitions by the
// time the index is built (see carryReferences), so every position resolves
// on its own. One that does not refuses the schema (see refuseStandingUp): a
// position that is not indexed is checked by nothing, and neither is anything
// beneath it.
//
// pointer is the position's own location in the schema document, threaded
// alongside path to name a position construction refuses. It is composed
// from the property names as authored, before any reference is substituted.
func (a *googleAdapter) indexSubSchemas(s *jsonschema.Schema, path string, ambientDefs map[string]*jsonschema.Schema, enclosing, pointer string) error {
	if s == nil {
		return nil
	}

	if path != "" && len(ambientDefs) > 0 {
		s = s.CloneSchemas()
		merged := make(map[string]*jsonschema.Schema, len(ambientDefs)+len(s.Defs))
		for k, v := range ambientDefs {
			merged[k] = v.CloneSchemas()
		}
		for k, v := range s.Defs {
			merged[k] = v
		}
		s.Defs = merged
	}

	// A position that carries only a reference is indexed as the schema it
	// names, so this level's own recursion reaches that schema's
	// properties. Without the substitution the position would index as a
	// node with no properties of its own, its children would have no entry
	// in the index, and pruning its own call — which the next step does —
	// would leave them unchecked.
	//
	// The root is included, and it is the position where leaving the
	// reference in place costs the most. The index is what the walk
	// enforces from, so a root that indexes nothing enforces nothing: every
	// document validates clean, however malformed, because there is no
	// entry against which to find it wanting. That failure is silent and in
	// the permissive direction, which is the direction no positive test can
	// see — a schema in this shape reads as stricter than one that inlines
	// the same constraints while enforcing none of them.
	//
	// A definition that is itself only a reference is followed in turn, so a
	// chain of them ends at the schema that declares something.
	declaredSensitive := DeclaresSensitive(s.Extra)
	definition := ""
	for {
		name, substituted, ok := substituteRefOnly(s)
		if !ok {
			break
		}
		if a.expanding[name] {
			// A definition met again inside its own expansion describes a
			// structure that contains itself. Expanding it again here would
			// never end, and leaving the reference would hand everything
			// beneath this position to one library call; it is indexed as a
			// branch instead, whose own recursion closes on itself (see
			// buildBranchIndex), and the walk walks that branch here.
			if recursion := a.buildBranchIndex(s, nil, definition, pointer); recursion != nil {
				a.recursion[path] = recursion
			}
			return nil
		}
		s = substituted
		// The definition becomes the root of the library call made at this
		// position, and a library names its own call root as the root rather
		// than by name — so without recording the name here, a diagnostic
		// would no longer say which declared shape was violated. In a chain
		// the definition the position names is the one cited.
		if definition == "" {
			definition = a.citation(name, "")
		}
		a.expanding[name] = true
		defer delete(a.expanding, name)
	}

	// Noted before anything beneath the position is built, so every position
	// inside it inherits the declaration.
	defer a.enterSensitive(declaredSensitive, s)()
	if a.sensitiveDepth > 0 {
		a.sensitive[path] = s
	}

	// The name a diagnostic at this position cites.
	//
	// The instance root is the exception, and it is deliberate rather than an
	// oversight. A reference at the root and the same constraints written out
	// at the root are two authorings of one document, so they must fail
	// identically; and
	// there the definition IS the document's root, so the library's own label
	// is already accurate. Citing the name would make one set of constraints
	// report differently according to how the author chose to factor it.
	//
	// Nor is the name inherited by the positions below, for the same reason:
	// every one of them is reached by the same descent under either
	// authoring. What does inherit is a definition substituted for an
	// in-place applicator's branch, which shares its instance position with
	// its siblings and so cannot be told apart by path alone. That
	// inheritance lives in buildBranchIndex, and enclosing carries it.
	cited := definition
	if path == "" {
		cited = ""
	}
	if cited != "" {
		a.subDefinition[path] = cited
	}

	// Resolve this sub-schema as a standalone root. The root schema
	// (path == "") MUST resolve — propagating the error gives the
	// calling pipeline a fail-fast on a malformed top-level schema. A
	// position below the root that does not resolve refuses the schema
	// once the sweep is over, rather than being left out of the index.
	resolved, err := s.Resolve(nil)
	if err != nil {
		if path == "" {
			return rootResolveError(err)
		}
		a.refuseStandingUp(pointer, err)
		return nil
	}
	a.subResolved[path] = resolved

	// A reference beside constraints of its own applies the schema it names in
	// place, beside them; that schema is walked here as a branch is.
	reference := a.referenceBranch(s, "", pointer)
	if reference != nil {
		a.references[path] = reference
	}

	// The library ignores format, so the walk checks it at each position beside
	// the constraints the library checks there, and sweeps for it any region the
	// library evaluates whole at this position.
	if s.Format != "" {
		a.formats[path] = s.Format
	}
	if regions := a.libraryRegions(s); reference == nil && len(regions) > 0 {
		a.regions[path] = regions
	}

	if len(s.Required) > 0 {
		req := append([]string{}, s.Required...)
		sort.Strings(req)
		a.required[path] = req
	}

	// nextAmbient = the $defs in scope for descendants — the post-graft
	// s.Defs is exactly this (ambient unioned with local overrides).
	// At the root, s.Defs is the root's original $defs (no graft
	// occurred at path == "").
	nextAmbient := s.Defs

	if s.Properties != nil {
		propertyNames := make([]string, 0, len(s.Properties))
		for name := range s.Properties {
			propertyNames = append(propertyNames, name)
		}
		sort.Strings(propertyNames)
		for _, name := range propertyNames {
			subPath := name
			if path != "" {
				subPath = path + "." + name
			}
			if err := a.indexSubSchemas(s.Properties[name], subPath, nextAmbient, "", childPointer(pointer, name)); err != nil {
				return err
			}
		}
	}

	// Branch-index population for the seven composition / extension
	// keywords the walker covers: additionalProperties, oneOf, allOf,
	// anyOf, not, patternProperties, dependentSchemas. Each populates a
	// branchIndex via buildBranchIndex, which recursively constructs the
	// branch-local validation state for deterministic walkBranch
	// evaluation.

	// additionalProperties: <schema> — promoted to branchIndex, so
	// nested-Properties additionalProperties walk deterministically.
	//
	// The closed form is deliberately excluded. It states which keys the
	// object may carry rather than constraining any value, so routing an
	// undeclared key's value through it produced a finding at the key's own
	// path phrased as a failure to avoid matching an inverted schema —
	// wording that names neither the key nor anything the author wrote. The
	// keyword index carries the closed form instead, and the walk names
	// every unaccepted key once, together, in order.
	if s.AdditionalProperties != nil && !isClosedForm(s.AdditionalProperties) {
		if bi := a.buildBranchIndex(s.AdditionalProperties, nextAmbient, "", keywordPointer(pointer, "additionalProperties")); bi != nil {
			a.additionalPropsBranch[path] = bi
		}
	}

	if len(s.OneOf) > 0 {
		branches := make([]*branchIndex, 0, len(s.OneOf))
		for index, b := range s.OneOf {
			if bi := a.buildBranchIndex(b, nextAmbient, "", memberPointer(pointer, "oneOf", strconv.Itoa(index))); bi != nil {
				branches = append(branches, bi)
			}
		}
		if len(branches) > 0 {
			a.oneOfBranches[path] = branches
		}
	}

	if len(s.AllOf) > 0 {
		branches := make([]*branchIndex, 0, len(s.AllOf))
		for index, b := range s.AllOf {
			if bi := a.buildBranchIndex(b, nextAmbient, "", memberPointer(pointer, "allOf", strconv.Itoa(index))); bi != nil {
				branches = append(branches, bi)
			}
		}
		if len(branches) > 0 {
			a.allOfBranches[path] = branches
		}
	}

	if len(s.AnyOf) > 0 {
		branches := make([]*branchIndex, 0, len(s.AnyOf))
		for index, b := range s.AnyOf {
			if bi := a.buildBranchIndex(b, nextAmbient, "", memberPointer(pointer, "anyOf", strconv.Itoa(index))); bi != nil {
				branches = append(branches, bi)
			}
		}
		if len(branches) > 0 {
			a.anyOfBranches[path] = branches
			if description := authoredDescription(s); description != "" {
				a.anyOfDescriptions[path] = description
			}
		}
	}

	if s.Not != nil {
		if bi := a.buildBranchIndex(s.Not, nextAmbient, "", keywordPointer(pointer, "not")); bi != nil {
			a.notIndexes[path] = bi
		}
	}

	if len(s.PatternProperties) > 0 {
		patterns := make([]string, 0, len(s.PatternProperties))
		for p := range s.PatternProperties {
			patterns = append(patterns, p)
		}
		sort.Strings(patterns)
		entries := make([]*patternEntry, 0, len(patterns))
		for _, p := range patterns {
			re, perr := regexp.Compile(p)
			if perr != nil {
				return &AdapterError{
					Path:    path,
					Message: "patternProperties regex compile: " + perr.Error(),
					Err:     ErrSchemaResolve(),
				}
			}
			if bi := a.buildBranchIndex(s.PatternProperties[p], nextAmbient, "", memberPointer(pointer, "patternProperties", p)); bi != nil {
				entries = append(entries, &patternEntry{pattern: re, branch: bi})
			}
		}
		if len(entries) > 0 {
			a.patternPropsResolved[path] = entries
		}
	}

	if len(s.DependentSchemas) > 0 {
		keys := make([]string, 0, len(s.DependentSchemas))
		for k := range s.DependentSchemas {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		entries := make([]*dependentEntry, 0, len(keys))
		for _, k := range keys {
			if bi := a.buildBranchIndex(s.DependentSchemas[k], nextAmbient, "", memberPointer(pointer, "dependentSchemas", k)); bi != nil {
				entries = append(entries, &dependentEntry{triggerKey: k, branch: bi})
			}
		}
		if len(entries) > 0 {
			a.dependentSchemas[path] = entries
		}
	}

	if pk := a.buildPositionKeywords(s, nextAmbient, cited, pointer); pk != nil {
		a.keywords[path] = pk
	}

	// The reduced schema for this position, built last so it can be told
	// exactly which families the walk will evaluate here and therefore
	// which it must not repeat. Keyed on what was indexed above rather than
	// on what the schema declares, so a family the index could not build
	// stays in the reduced copy and keeps being checked.
	_, hasRequired := a.required[path]
	_, hasAllOf := a.allOfBranches[path]
	_, hasAnyOf := a.anyOfBranches[path]
	_, hasOneOf := a.oneOfBranches[path]
	_, hasNot := a.notIndexes[path]
	_, hasDependent := a.dependentSchemas[path]
	a.refuseUnmodelledTail(s, a.keywords[path], pointer, cited)
	reduced := pruneOwnKeywords(s, evaluatedByWalk{
		required:         hasRequired,
		allOf:            hasAllOf,
		anyOf:            hasAnyOf,
		oneOf:            hasOneOf,
		not:              hasNot,
		dependentSchemas: hasDependent,
		reference:        reference != nil,
	}, a.keywords[path])
	if reducedResolved, reducedErr := reduced.Resolve(nil); reducedErr == nil {
		a.subPruned[path] = reducedResolved
	}

	return nil
}

// authoredDescription is the description a schema writes on a node itself, as a
// finding's message carries it. A description is authored prose, often wrapped
// across lines in the schema document, and a refusal prints it on one line, so
// its runs of whitespace are collapsed to single spaces. And a finding's message
// ends without a period, because what prints a finding closes the sentence
// itself, often with a period before what it adds; so a description's closing
// period is left off, where it would otherwise be printed twice.
func authoredDescription(s *jsonschema.Schema) string {
	return strings.TrimRight(strings.Join(strings.Fields(s.Description), " "), ".")
}

// buildBranchIndex constructs a branchIndex for a sub-schema. A leaf
// branch gets resolved populated and nothing else; a compound branch
// gets its own pruned constraints plus a recursively-built index per
// construct, and resolved stays nil.
//
// A branch carrying only a reference to one of the schema's own
// definitions is built from the definition it names. Without that
// substitution such a branch reads as a leaf — a reference declares no
// properties of its own — and the whole referenced object would be handed
// to the library in one call, which is exactly the parent-level call that
// reports an arbitrary one of several equally-failing children. The
// substitution is refused whenever the reference sits alongside any other
// constraint (see refOnly), so an unrecognised shape keeps the behaviour
// it had.
//
// Returns nil if Resolve fails after the $defs graft, having recorded the
// branch as the reason construction fails (see refuseStandingUp): a branch left
// out is checked by nothing, and a combinator missing one of its branches
// decides a different question from the one the author wrote.
//
// pointer is the branch's own location in the schema document, composed as
// indexSubSchemas composes a position's, and each sub-schema built here takes
// its own from it; it is read only to name a position construction refuses.
func (a *googleAdapter) buildBranchIndex(s *jsonschema.Schema, ambientDefs map[string]*jsonschema.Schema, enclosing, pointer string) *branchIndex {
	if s == nil {
		return nil
	}

	if len(ambientDefs) > 0 {
		s = s.CloneSchemas()
		merged := make(map[string]*jsonschema.Schema, len(ambientDefs)+len(s.Defs))
		for k, v := range ambientDefs {
			merged[k] = v.CloneSchemas()
		}
		for k, v := range s.Defs {
			merged[k] = v
		}
		s.Defs = merged
	}

	// Inherited from the enclosing position for the same reason as in
	// indexSubSchemas, and overridden where this branch names a definition
	// of its own: the nearest name is the one that describes the shape the
	// value was checked against.
	declaredSensitive := DeclaresSensitive(s.Extra)
	definition := enclosing
	description := authoredDescription(s)
	// A definition that is itself only a reference is followed in turn, as
	// indexSubSchemas follows one, and each definition followed is recorded as
	// being expanded with this branch.
	var expanded []string
	for {
		name, substituted, ok := substituteRefOnly(s)
		if !ok || slices.Contains(expanded, name) {
			break
		}
		if open := a.openExpansion(name); open != nil {
			if open.depth == a.depth {
				// Met again at the value it is being expanded at, a definition
				// that contains itself without descending is left as the
				// reference it is.
				break
			}
			// The definition is being expanded further out, and the value in
			// hand lies beneath the one it is expanded at: a structure that
			// contains itself. The branch already being built for it is the
			// branch here too, so the walk descends through it as far as the
			// value goes, and no deeper — unless this reference declares the
			// value sensitive where that branch does not, when it is expanded
			// once more so the declaration travels with it.
			if !declaredSensitive || open.branch.sensitive != nil {
				return open.branch
			}
		}
		s = substituted
		if len(expanded) == 0 {
			definition = a.citation(name, enclosing)
		}
		expanded = append(expanded, name)
	}
	defer a.enterSensitive(declaredSensitive, s)()

	resolved, err := s.Resolve(nil)
	if err != nil {
		a.refuseStandingUp(pointer, err)
		return nil
	}

	bi := &branchIndex{definition: definition, description: description, format: s.Format}
	for _, name := range expanded {
		a.expansions = append(a.expansions, expansion{name: name, branch: bi, depth: a.depth})
	}
	defer func(open int) { a.expansions = a.expansions[:open] }(len(a.expansions) - len(expanded))
	if bi.reference = a.referenceBranch(s, definition, pointer); bi.reference == nil {
		bi.regions = a.libraryRegions(s)
	}
	if a.sensitiveDepth > 0 {
		bi.sensitive = s
	}

	// Uses the same ambient-defs threading as indexSubSchemas;
	// nextAmbient = s.Defs post-graft.
	nextAmbient := s.Defs

	// Indexed before the leaf decision, because whether the walk has
	// anything to do at this branch is part of that decision: a branch
	// declaring only array keywords carries no properties and would read as
	// a leaf, and handing it to the library entire is exactly the one call
	// that reports an arbitrary one of an element's equally-failing fields.
	bi.keywords = a.buildPositionKeywords(s, nextAmbient, definition, pointer)

	// Leaf-vs-compound decision: a branch is a leaf iff it has no
	// Properties, no nested combinators, no patternProperties, no
	// dependentSchemas, no additionalProperties, nothing the keyword index
	// picked up, and no reference beside constraints of its own.
	isLeaf := s.Properties == nil &&
		len(s.OneOf) == 0 &&
		len(s.AllOf) == 0 &&
		len(s.AnyOf) == 0 &&
		s.Not == nil &&
		len(s.PatternProperties) == 0 &&
		len(s.DependentSchemas) == 0 &&
		s.AdditionalProperties == nil &&
		bi.keywords == nil &&
		bi.reference == nil

	if isLeaf {
		bi.resolved = resolved
		return bi
	}
	bi.subBranches = map[string]*branchIndex{}
	bi.required = map[string][]string{}

	if len(s.Required) > 0 {
		req := append([]string{}, s.Required...)
		sort.Strings(req)
		bi.required[""] = req
	}

	a.depth++
	if s.Properties != nil {
		propertyNames := make([]string, 0, len(s.Properties))
		for name := range s.Properties {
			propertyNames = append(propertyNames, name)
		}
		sort.Strings(propertyNames)
		for _, name := range propertyNames {
			// Built through buildBranchIndex rather than resolved directly,
			// so the definitions in scope reach the property (a property
			// that is a reference used to fail resolution here and be
			// dropped) and so a property that is itself an object is walked
			// per-property instead of being handed to the library whole.
			if sub := a.buildBranchIndex(s.Properties[name], nextAmbient, definition, childPointer(pointer, name)); sub != nil {
				bi.subBranches[name] = sub
			}
		}
	}

	// The closed form is excluded for the same reason as at the top level:
	// it constrains no value, and the keyword index carries it.
	if s.AdditionalProperties != nil && !isClosedForm(s.AdditionalProperties) {
		if apBi := a.buildBranchIndex(s.AdditionalProperties, nextAmbient, definition, keywordPointer(pointer, "additionalProperties")); apBi != nil {
			bi.additionalPropsBranch = map[string]*branchIndex{"": apBi}
		}
	}
	a.depth--

	if len(s.OneOf) > 0 {
		branches := make([]*branchIndex, 0, len(s.OneOf))
		for index, b := range s.OneOf {
			if sub := a.buildBranchIndex(b, nextAmbient, definition, memberPointer(pointer, "oneOf", strconv.Itoa(index))); sub != nil {
				branches = append(branches, sub)
			}
		}
		if len(branches) > 0 {
			bi.oneOfBranches = map[string][]*branchIndex{"": branches}
		}
	}

	if len(s.AllOf) > 0 {
		branches := make([]*branchIndex, 0, len(s.AllOf))
		for index, b := range s.AllOf {
			if sub := a.buildBranchIndex(b, nextAmbient, definition, memberPointer(pointer, "allOf", strconv.Itoa(index))); sub != nil {
				branches = append(branches, sub)
			}
		}
		if len(branches) > 0 {
			bi.allOfBranches = map[string][]*branchIndex{"": branches}
		}
	}

	if len(s.AnyOf) > 0 {
		branches := make([]*branchIndex, 0, len(s.AnyOf))
		for index, b := range s.AnyOf {
			if sub := a.buildBranchIndex(b, nextAmbient, definition, memberPointer(pointer, "anyOf", strconv.Itoa(index))); sub != nil {
				branches = append(branches, sub)
			}
		}
		if len(branches) > 0 {
			bi.anyOfBranches = map[string][]*branchIndex{"": branches}
		}
	}

	if s.Not != nil {
		if notBi := a.buildBranchIndex(s.Not, nextAmbient, definition, keywordPointer(pointer, "not")); notBi != nil {
			bi.notIndexes = map[string]*branchIndex{"": notBi}
		}
	}

	if len(s.PatternProperties) > 0 {
		patterns := make([]string, 0, len(s.PatternProperties))
		for p := range s.PatternProperties {
			patterns = append(patterns, p)
		}
		sort.Strings(patterns)
		entries := make([]*patternEntry, 0, len(patterns))
		for _, p := range patterns {
			re, perr := regexp.Compile(p)
			if perr != nil {
				continue
			}
			a.depth++
			sub := a.buildBranchIndex(s.PatternProperties[p], nextAmbient, definition, memberPointer(pointer, "patternProperties", p))
			a.depth--
			if sub != nil {
				entries = append(entries, &patternEntry{pattern: re, branch: sub})
			}
		}
		if len(entries) > 0 {
			bi.patternPropsResolved = map[string][]*patternEntry{"": entries}
		}
	}

	if len(s.DependentSchemas) > 0 {
		keys := make([]string, 0, len(s.DependentSchemas))
		for k := range s.DependentSchemas {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		entries := make([]*dependentEntry, 0, len(keys))
		for _, k := range keys {
			if sub := a.buildBranchIndex(s.DependentSchemas[k], nextAmbient, definition, memberPointer(pointer, "dependentSchemas", k)); sub != nil {
				entries = append(entries, &dependentEntry{triggerKey: k, branch: sub})
			}
		}
		if len(entries) > 0 {
			bi.dependentSchemas = map[string][]*dependentEntry{"": entries}
		}
	}

	// The branch position's own constraints, built last so it can be told
	// which families the walk evaluates at this branch and therefore which
	// it must not repeat. Keyed on what was indexed above rather than on
	// what the branch declares, so a family the index could not build stays
	// in the reduced copy and keeps being checked.
	_, hasRequired := bi.required[""]
	_, hasAllOf := bi.allOfBranches[""]
	_, hasAnyOf := bi.anyOfBranches[""]
	_, hasOneOf := bi.oneOfBranches[""]
	_, hasNot := bi.notIndexes[""]
	_, hasDependent := bi.dependentSchemas[""]
	a.refuseUnmodelledTail(s, bi.keywords, pointer, definition)
	reduced := pruneOwnKeywords(s, evaluatedByWalk{
		required:         hasRequired,
		allOf:            hasAllOf,
		anyOf:            hasAnyOf,
		oneOf:            hasOneOf,
		not:              hasNot,
		dependentSchemas: hasDependent,
		reference:        bi.reference != nil,
	}, bi.keywords)
	if reducedResolved, reducedErr := reduced.Resolve(nil); reducedErr == nil {
		bi.ownPruned = reducedResolved
	}

	return bi
}

// expansion is one definition being substituted for a reference while a branch
// is built: the branch built for it, and how many values below the start of the
// construction the definition is expanded at.
type expansion struct {
	name   string
	branch *branchIndex
	depth  int
}

// openExpansion returns the innermost expansion of the definition named name
// still being built, or nil when none is.
func (a *googleAdapter) openExpansion(name string) *expansion {
	for i := len(a.expansions) - 1; i >= 0; i-- {
		if a.expansions[i].name == name {
			return &a.expansions[i]
		}
	}
	return nil
}

// referenceBranch indexes, as a branch, the schema a reference names where the
// reference stands beside constraints of its own and so cannot be replaced by
// what it names, or returns nil where s carries no reference or nothing beside
// one. The schema it
// names applies in place, beside those constraints, so the walk checks it at the
// position as it checks a combinator's branch there, rather than leaving it to
// one library call over the whole of it.
//
// definition is what the position cites; pointer is its location in the schema
// document.
func (a *googleAdapter) referenceBranch(s *jsonschema.Schema, definition, pointer string) *branchIndex {
	if s.Ref == "" || refOnly(s) {
		return nil
	}
	return a.buildBranchIndex(&jsonschema.Schema{Ref: s.Ref, Defs: s.Defs}, nil, definition, pointer)
}
