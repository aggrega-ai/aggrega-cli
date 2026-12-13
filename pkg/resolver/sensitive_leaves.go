// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"sort"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/jsonpointer"
	"github.com/aggrega-ai/aggrega-cli/pkg/compactform"
	"github.com/aggrega-ai/aggrega-cli/pkg/refcycle"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	jsonvalidator "github.com/aggrega-ai/aggrega-cli/pkg/validator/jsonschema"
)

// SensitiveLeaves records which leaves an entity's schema declares sensitive,
// one set per pillar, keyed by the flat-dotted property path from the pillar
// root. The path spelling matches the one the per-leaf provenance maps use, so a
// caller holding both can join them by key.
//
// The three pillars are kept apart because a path is unique only within its
// pillar: an entity may declare `host` in `values` and again in `provides` and
// mean different data.
type SensitiveLeaves struct {
	Values   map[string]bool
	Infra    map[string]bool
	Provides map[string]bool
}

// Any reports whether the entity declares at least one sensitive leaf in any
// pillar. It is the one home for "does this entity declare sensitivity at all",
// so no caller has to decide which pillars that question spans.
func (s SensitiveLeaves) Any() bool {
	return len(s.Values) > 0 || len(s.Infra) > 0 || len(s.Provides) > 0
}

// Covers reports whether a pillar-leaf coordinate — the "values.<path>" /
// "infra.<path>" spelling a display prints and the graph carries — names data
// this entity's schema declares sensitive. A declaration on the coordinate
// itself covers it, and so does a declaration on any object containing it.
//
// It is the one home for "is this authored datum withheld", so every surface
// that shows a values-or-infra leaf asks the same question of the same
// declarations and cannot come to a different answer. The two halves it
// composes each have a home of their own: the coordinate spelling and the
// covering rule are both read from the shared leaf-coordinate primitives, so
// neither is restated here.
//
// A coordinate under any other pillar reports false rather than guessing which
// set was meant. That is not a narrowing of the axis: a provides key is
// governed by the declarations of the entity that PUBLISHES it, so it is asked
// through the edge that carries it rather than against the consumer's own
// declarations.
func (s SensitiveLeaves) Covers(coordinate string) bool {
	pillar, path, ok := types.SplitPillarCoordinate(coordinate)
	if !ok {
		return false
	}
	return types.PathCoveredBy(path, s.withheldPillar(pillar))
}

// holdsBeneath reports whether a declared path lies strictly beneath a position
// in one pillar: the position is an object holding, somewhere inside it, data
// this entity's schema declares sensitive. path is the flat-dotted path from the
// pillar root, and the empty path is the pillar root itself, which holds every
// declaration the pillar makes.
//
// It is the downward half of what Covers answers upward, and a surface needs it
// wherever something reports a whole position at once. A report at a position
// may reproduce the value written there, and that value contains the values
// beneath it, so a declaration below the position reaches the report even though
// it does not cover the position itself. Matching is segment-wise, as in Covers:
// a declaration at dbPasswordExtra does not lie beneath db.
//
// Only values and infra are read, for the reason Covers gives.
func (s SensitiveLeaves) holdsBeneath(pillar, path string) bool {
	for declared := range s.withheldPillar(pillar) {
		if path == "" || strings.HasPrefix(declared, path+".") {
			return true
		}
	}
	return false
}

// withheldPillar returns the declared set of one pillar whose authored data a
// surface withholds, and nil for any other pillar name. It is the one statement
// of which pillars those are, read by both directions of the covering question.
func (s SensitiveLeaves) withheldPillar(pillar string) map[string]bool {
	switch pillar {
	case types.PillarValues:
		return s.Values
	case types.PillarInfra:
		return s.Infra
	}
	return nil
}

// DeclaredSensitiveLeaves reads the sensitivity declarations out of an entity's
// compiled schema. The input is the whole-entity compact-form compile — the same
// schema the pillar-conformance and declared-defaults readers consume — so an
// entity that inherits a declaration through `extends` reports it exactly as it
// reports an inherited constraint.
//
// A leaf declares sensitivity by carrying the `x-aggrega-sensitive` extension
// keyword with the boolean value true, which is what compact-form `sensitive:
// true` emits. A collected path is always the dotted property chain from the
// pillar root — the path the authored datum occupies — and a declaration is
// collected from each of these positions:
//
//   - On a property, at any `properties` nesting depth.
//   - BESIDE a `$ref` or a composition keyword, where the marker sits on the
//     referring or composing property itself. That property's own path is
//     collected.
//   - INSIDE a `$ref` target. The reference is resolved and the declaration is
//     collected at the REFERRING property's path plus its own chain below that,
//     never at a path inside the target's definition — no authored datum lives
//     there.
//   - INSIDE a composition branch's own `properties`. A branch composes onto the
//     same object as the property carrying it, so the declaration is collected at
//     that property's path plus its own chain.
//   - INSIDE a subschema describing the property's elements, entries or decoded
//     content rather than a property of its own: an array's element schemas
//     (`items`, `prefixItems`, `contains`, `unevaluatedItems`), an object's entry
//     schemas (`additionalProperties`, `patternProperties`,
//     `unevaluatedProperties`), and a string's `contentSchema`. No path below an
//     element or an undeclared key is one a consumer can look up, so when anything
//     reachable from such a subschema declares sensitivity, the CARRYING
//     property's own path is collected, and the subschema is not walked for paths
//     of its own. A declared path covers everything beneath it, so the whole array
//     or map is withheld, named properties written beside an entry schema
//     included: that is the side that cannot leak.
//
// Beside and inside are distinct positions, and both are collected. Reading only
// the beside case leaves every inside declaration silently uncollected while the
// reader looks complete.
//
// The composition branches are those of `allOf`, `anyOf` and `oneOf`, whose value
// is a list of schemas; of `if`, `then`, `else` and `not`, whose value is one
// schema; and of `dependentSchemas`, whose every entry is a schema applying to the
// carrying object when the property it is named after is present, so it composes
// onto that object as any other branch does. Every one is descended, because
// under-collecting prints a datum an author asked to be withheld while
// over-collecting only withholds one an author left readable. `allOf` composes
// unconditionally. `anyOf` and `oneOf` compose whichever branch an instance
// satisfies, which a schema alone does not fix. `if`, `then`, `else` and a
// dependent schema compose on a condition evaluated against an instance, likewise
// unknown here. `not` describes a shape an instance must avoid, so collecting
// through it can only withhold a datum that could never validate — it can never
// leave one readable.
//
// Some keywords are not descended, each for its own reason. `$defs` and
// `definitions` hold definitions, which are reached only through a `$ref` naming
// one. `propertyNames` constrains the names of an object's keys, and a name holds
// no value. A keyword whose value is data rather than a schema (`const`, `enum`,
// `default`, `examples`) holds no declaration. And a contained-value keyword whose
// value is not a schema mapping, such as `additionalProperties: false`, describes
// no value and is skipped.
//
// A pillar is entered at the nodes standing at its root, which pillarRootNodes
// enumerates: the pillar node, then the node an in-document `$ref` written on it
// resolves to, and so on along the chain. Each such node's own `properties`
// declare at their names from the pillar root, so a pillar declared wholly through
// a reference is read through its target, and one that writes a property map
// beside the reference is read through both. Each such node's composition
// branches compose onto the pillar object, so a branch is read as a node standing
// at the pillar root in turn: its `properties` declare at their own names, and its
// `$ref` and its nested branches are followed the same way. A marker on the pillar
// node, or on a branch at the pillar root, declares nothing, since no single datum
// sits there. A contained-value keyword written there is not read either: no
// property carries the elements or entries it describes, so there is no path to
// collect for them. One that declares sensitivity is refused as the catalog
// loads, which UnplaceableSensitiveDeclarations decides.
//
// A `$ref` is resolved as a pointer into the compiled document: each enclosing
// node from the referring property outward to the document root is tried, nearest
// first, so a definitions block emitted beside the properties that use it
// resolves. A pointer no enclosing node resolves collects the referring
// property's own path instead of being skipped: what the target declares is
// unknown, so naming the referring property is the most precise declaration
// available, and the only one that cannot under-report. That is enough on its
// own, because a declared path COVERS everything beneath it wherever this
// reader's output is consumed — Covers is the one home for that question — so
// naming the referring property withholds the whole subtree it stands for. A pointer
// that revisits a target already in flight stops rather than recursing forever,
// and collects the referring path only when that target declares sensitivity
// somewhere — a recursive schema declaring none stays readable, because a path is
// sensitive only when an author said so.
//
// Only a schema is read: no value is inspected, and a property name is used as a
// path segment rather than matched against anything, so nothing here infers
// sensitivity from what a datum is called. A path is sensitive because an author
// said so.
func DeclaredSensitiveLeaves(compiled compactform.Schema) SensitiveLeaves {
	out := SensitiveLeaves{
		Values:   map[string]bool{},
		Infra:    map[string]bool{},
		Provides: map[string]bool{},
	}
	for _, pillar := range []struct {
		name string
		dest map[string]bool
	}{
		{types.PillarValues, out.Values},
		{types.PillarInfra, out.Infra},
		{"provides", out.Provides},
	} {
		pillarNode, ok := pillarSubSchema(compiled, pillar.name)
		if !ok {
			continue
		}
		collectPillarRoot(pillarNode, []map[string]any{compiled}, nil, pillar.dest)
	}
	return out
}

// DeclaredSocketSensitiveLeaves reads which leaves of a connection's
// configuration a socket's per-edge contract declares sensitive: the contract the
// CONSUMING component type declares under spec.usesSchema.<socket>, valueSchema
// for the values pillar and infraSchema for the infra pillar. Provides is always
// empty, because a socket's contract describes the configuration the consumer
// writes for a connection and never what the target publishes.
//
// Each pillar is compiled through the one home for compiling a socket's
// contract — the compile the per-edge conformance gate and the declared-defaults
// materialisation read — and the declarations are read out of it by
// DeclaredSensitiveLeaves, the reader every entity's declarations come from. So a
// leaf is declared on a connection on exactly the reading it would be declared on
// a component, and this function adds nothing but the choice of contract.
//
// A component type the catalog does not hold, a socket it does not declare, a
// pillar the socket declares no contract for, and a contract that does not
// compile each contribute nothing to that pillar — the last is reported where
// contracts are resolved, not here, exactly as it is for the defaults the same
// compile materialises.
func DeclaredSocketSensitiveLeaves(catalog CatalogLookup, compType, socket string) SensitiveLeaves {
	out := SensitiveLeaves{}
	if compiled, ok := CompileSocketPillarSchema(catalog, compType, socket, types.PillarValues); ok {
		out.Values = DeclaredSensitiveLeaves(compiled).Values
	}
	if compiled, ok := CompileSocketPillarSchema(catalog, compType, socket, types.PillarInfra); ok {
		out.Infra = DeclaredSensitiveLeaves(compiled).Infra
	}
	return out
}

// pillarRootNode is one node standing at a pillar root, with the reference
// scopes in force there, the node itself nearest, and the pointers followed to
// reach it.
type pillarRootNode struct {
	node   map[string]any
	scopes []map[string]any
	refs   []string
}

// pillarRootNodes returns the nodes standing at one pillar root: the node given,
// then — when it carries an in-document `$ref` — the node that reference resolves
// to, and so on along the references each target carries in turn. A value under
// the pillar must satisfy every one of them, so every one declares for the pillar.
// It is the one home for following a pillar's references, read by the sensitivity
// reader and, through pillarPropertyMaps, by the reader of the key names a pillar
// publishes, so the two cannot follow different chains.
//
// The pointer resolves against scopes nearest first, with the node itself
// nearest: a definitions block authored on the pillar node is the one its pointer
// was written against. A caller holding a whole-entity compile passes the
// document root as the outer scope; a caller holding a compile of the pillar
// alone passes none, and the pillar node is then the whole document. refs holds
// the pointers already followed to reach node. A pointer revisiting one of them
// ends the chain, and so does a pointer no scope resolves: the pillar is a root
// rather than a datum, so there is no path to collect in place of the target, as
// an unresolvable reference on a property collects the property. Such a pillar
// builds no validator, so it is refused as the catalog loads rather than read
// here.
func pillarRootNodes(node map[string]any, outer []map[string]any, refs []string) []pillarRootNode {
	var out []pillarRootNode
	scopes := pushScope(outer, node)
	for {
		out = append(out, pillarRootNode{node: node, scopes: scopes, refs: refs})
		ref, present := node["$ref"].(string)
		if !present {
			return out
		}
		if _, cyclic := refcycle.Check(refs, ref); cyclic {
			return out
		}
		target, resolved := resolvePointer(ref, scopes)
		if !resolved {
			return out
		}
		refs = refcycle.Push(refs, ref)
		node = target
		scopes = pushScope(scopes, target)
	}
}

// pillarPropertyMap is one property map a pillar declares.
type pillarPropertyMap struct {
	properties map[string]any
}

// pillarPropertyMaps returns every property map one compiled pillar node
// declares: the `properties` of each node pillarRootNodes yields for it, in chain
// order. It is what the reader of the key names a pillar publishes reads.
//
// A reference on the pillar node composes with a property map written beside it:
// a value under the pillar must satisfy both, so both declare. Each map is
// returned on its own rather than merged into one, because the two may declare
// the same name differently, and a reader asking what is declared must see both
// declarations rather than whichever was written last.
//
// Only `properties` and `$ref` are read on the pillar node and on each target: a
// composition branch there is not entered. The sensitivity reader does enter one,
// and the difference is deliberate. A name published out of a `not` or an `anyOf`
// branch would make a Recipe owe a key nobody declared the pillar holds, while a
// declaration collected out of one only withholds a datum. Both readers follow
// the same chain of nodes, so they agree on every property map those nodes write.
func pillarPropertyMaps(pillarNode map[string]any, outer []map[string]any) []pillarPropertyMap {
	var out []pillarPropertyMap
	for _, at := range pillarRootNodes(pillarNode, outer, nil) {
		if props, ok := at.node["properties"].(map[string]any); ok {
			out = append(out, pillarPropertyMap{properties: props})
		}
	}
	return out
}

// collectPillarRoot records the declarations made at one pillar root: by each
// node pillarRootNodes yields, through its own property map, read at the names it
// declares, and through each of its composition branches, read as a node standing
// at the root in turn. No marker on a node at the root is read, and no
// contained-value keyword there is read. refs holds the pointers followed to reach
// node and travels into every branch, so a branch referring back along the chain
// ends it rather than recursing.
func collectPillarRoot(node map[string]any, outer []map[string]any, refs []string, out map[string]bool) {
	for _, at := range pillarRootNodes(node, outer, refs) {
		if props, ok := at.node["properties"].(map[string]any); ok {
			collectSensitiveLeafPaths(props, "", at.scopes, at.refs, out)
		}
		for _, branch := range branchSchemas(at.node) {
			collectPillarRoot(branch, at.scopes, at.refs, out)
		}
	}
}

// branchListKeywords are the composition keywords whose value is a list of
// schemas. A branch composes onto the object carrying it, so a declaration inside
// one contributes at the carrying property's own path.
var branchListKeywords = []string{"allOf", "anyOf", "oneOf"}

// branchNodeKeywords are the composition keywords whose value is a single schema,
// composing the same way.
var branchNodeKeywords = []string{"if", "then", "else", "not"}

// branchMapKeywords are the composition keywords whose value maps a property name
// to a schema. Each schema applies to the carrying object when the property it is
// named after is present, so it composes onto that object as a branch does.
var branchMapKeywords = []string{"dependentSchemas"}

// containedNodeKeywords are the keywords whose value is a single schema
// describing a property's elements, entries or decoded content rather than a
// property of its own. No path below one is a path a consumer can look up, so a
// declaration inside one is collected at the carrying property's own path.
var containedNodeKeywords = []string{
	"items", "contains", "unevaluatedItems",
	"additionalProperties", "unevaluatedProperties", "contentSchema",
}

// containedListKeywords are the contained-value keywords whose value is a list of
// schemas, one for each array position.
var containedListKeywords = []string{"prefixItems"}

// containedMapKeywords are the contained-value keywords whose value maps a key
// pattern to the schema of every entry whose key matches it.
var containedMapKeywords = []string{"patternProperties"}

// branchSchemas returns every composition branch a node carries: each entry of a
// list-valued keyword, the value of a single-schema keyword, and each entry of a
// map-valued keyword. A value that is not a schema mapping is no branch. The order
// among a map's entries is by key.
func branchSchemas(node map[string]any) []map[string]any {
	return subschemas(node, branchNodeKeywords, branchListKeywords, branchMapKeywords)
}

// containedSchemas returns every contained-value subschema a node carries, in the
// same shapes and order as branchSchemas.
func containedSchemas(node map[string]any) []map[string]any {
	return subschemas(node, containedNodeKeywords, containedListKeywords, containedMapKeywords)
}

// namedSchema is a subschema with the keyword path that reaches it from the
// node carrying it: the keyword alone for a single-schema keyword, the keyword and
// the list position for a list, the keyword and the key for a map.
type namedSchema struct {
	path   string
	schema map[string]any
}

// subschemas returns the schema mappings a node holds under the given keywords,
// read by the shape each set's values take.
func subschemas(node map[string]any, nodeKeywords, listKeywords, mapKeywords []string) []map[string]any {
	named := namedSubschemas(node, nodeKeywords, listKeywords, mapKeywords)
	out := make([]map[string]any, 0, len(named))
	for _, n := range named {
		out = append(out, n.schema)
	}
	return out
}

// namedSubschemas is the one reading of where a node keeps schemas under a set of
// keywords, and it names each by the keyword path that reaches it. A map's entries
// come in key order so the same input names its subschemas in the same order.
func namedSubschemas(node map[string]any, nodeKeywords, listKeywords, mapKeywords []string) []namedSchema {
	var out []namedSchema
	for _, keyword := range nodeKeywords {
		if schema, ok := node[keyword].(map[string]any); ok {
			out = append(out, namedSchema{path: keyword, schema: schema})
		}
	}
	for _, keyword := range listKeywords {
		list, _ := node[keyword].([]any)
		for i, raw := range list {
			if schema, ok := raw.(map[string]any); ok {
				out = append(out, namedSchema{path: keyword + "/" + strconv.Itoa(i), schema: schema})
			}
		}
	}
	for _, keyword := range mapKeywords {
		entries, _ := node[keyword].(map[string]any)
		keys := make([]string, 0, len(entries))
		for key := range entries {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if schema, ok := entries[key].(map[string]any); ok {
				out = append(out, namedSchema{path: keyword + "/" + key, schema: schema})
			}
		}
	}
	return out
}

// UnplaceableSensitiveDeclarations returns the keyword path of each contained-value
// keyword, written where a pillar's own node stands, whose subschema declares
// sensitivity: "additionalProperties", "patternProperties/^k", or
// "allOf/0/additionalProperties" for one inside a pillar-level branch.
//
// Such a declaration marks no position a surface can withhold. A property's own
// path is what the reader collects and what every surface withholds by, and the
// pillar's own node has none, so the reader collects nothing for it and its
// entries print in clear. The load refuses the pillar instead, and this is the one
// home for deciding which pillars to refuse: it reads the nodes pillarRootNodes
// yields (the pillar node and each reference target along its chain) and each
// composition branch standing at the root, in the order the keywords are
// declared, with a map's entries in key order. outer is the scope stack the
// pillar's references resolve against, as for pillarPropertyMaps.
//
// A contained-value keyword on a node under a named property is not reported: that
// property's path is collected, and withholds the whole value.
func UnplaceableSensitiveDeclarations(pillarNode map[string]any, outer []map[string]any) []string {
	var out []string
	unplaceableAtRoot(pillarNode, outer, nil, "", &out)
	return out
}

// unplaceableAtRoot appends the keyword paths of one pillar root, prefixed with the
// branch path that led to it, and recurses into each composition branch as a node
// standing at the root in turn.
func unplaceableAtRoot(node map[string]any, outer []map[string]any, refs []string, prefix string, out *[]string) {
	for _, at := range pillarRootNodes(node, outer, refs) {
		for _, contained := range namedSubschemas(at.node, containedNodeKeywords, containedListKeywords, containedMapKeywords) {
			if nodeDeclaresSensitive(contained.schema, pushScope(at.scopes, contained.schema), nil) {
				*out = append(*out, prefix+contained.path)
			}
		}
		for _, branch := range namedSubschemas(at.node, branchNodeKeywords, branchListKeywords, branchMapKeywords) {
			unplaceableAtRoot(branch.schema, at.scopes, at.refs, prefix+branch.path+"/", out)
		}
	}
}

// pushScope returns a new scope stack with node appended, copying rather than
// extending in place. The copy is load-bearing: sibling branches of one node each
// extend the same stack, and an in-place append would let one branch's entry land
// in the slot another branch is about to write.
func pushScope(scopes []map[string]any, node map[string]any) []map[string]any {
	return append(append([]map[string]any{}, scopes...), node)
}

// collectSensitiveLeafPaths walks a compiled property map, recording the dotted
// path of every property whose node declares sensitivity. Segments join with "."
// at every nesting level, matching the flat-dotted leaf paths the per-leaf
// provenance maps are keyed by; a mismatch there would make a nested declaration
// unfindable by a consumer holding a leaf path. Insertion order is irrelevant —
// the output is a set, addressed by key and never iterated for emission.
func collectSensitiveLeafPaths(props map[string]any, prefix string, scopes []map[string]any, refs []string, out map[string]bool) {
	for name, raw := range props {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		collectSensitiveNode(node, path, scopes, refs, out)
	}
}

// collectSensitiveNode records path when node declares sensitivity, then follows
// every route by which a declaration can reach the datum at path: nested
// properties, each composition branch, each contained-value subschema, and the
// target of a reference. Branch and reference descents keep the SAME path,
// because a branch composes onto the carrying object and a reference target's
// content is what the referring property holds; only a `properties` descent
// extends the path. A contained-value subschema is asked only whether anything
// reachable from it declares sensitivity, and path itself is recorded when it
// does.
//
// The declared-defaults walk over the same compiled schema deliberately draws a
// NARROWER line — it follows `properties` only and contributes nothing through a
// reference, a composition branch or a contained-value subschema. The two are not
// one walk that drifted into two, and unifying them would be a defect, for two
// independent reasons.
//
// They feed different sides of the build. This walk decides what is withheld and
// what is marked sensitive, never what is rendered: every human-readable surface
// withholds a collected path; where a key of the values a provider receives is a
// collected path, the provider is told that key is sensitive; a values mapping
// reading a collected path is marked sensitive as a whole; and an attachment of
// an entity declaring any path is marked sensitive. So collecting more can move a
// rendered byte, but only as a target's own response to a marking — a Terraform
// override declaring a module input sensitive, or the refusal of a marked
// mapping's literal inputs, which halts the build — and never by adding a value
// to what is rendered. The defaults walk materialises authored values into the
// render context, so widening it would put defaults into rendered artifacts that
// are not there today.
//
// They have opposite fail-safe directions. Reading sensitivity must catch
// everything, so a path collected that need not have been only withholds a datum
// an author left readable. Materialising a default must follow what an author
// wrote, so a default reached through a branch an instance does not satisfy would
// invent a value nobody declared.
func collectSensitiveNode(node map[string]any, path string, scopes []map[string]any, refs []string, out map[string]bool) {
	if declaresSensitive(node) {
		out[path] = true
	}
	// The node joins the scope stack before any descent so a definitions block it
	// carries is visible to the pointers written beneath it.
	inner := pushScope(scopes, node)
	if child, ok := node["properties"].(map[string]any); ok {
		collectSensitiveLeafPaths(child, path, inner, refs, out)
	}
	for _, branch := range branchSchemas(node) {
		collectSensitiveNode(branch, path, inner, refs, out)
	}
	// Whether a contained subschema declares anything does not depend on the
	// pointers this walk has in flight: an element schema referring back to a
	// definition being walked still reaches what that definition declares, so the
	// question starts with none in flight.
	for _, contained := range containedSchemas(node) {
		if nodeDeclaresSensitive(contained, pushScope(inner, contained), nil) {
			out[path] = true
			break
		}
	}
	ref, present := node["$ref"].(string)
	if !present {
		return
	}
	// The in-flight key is the pointer as written. Two scopes resolving the same
	// spelling to different targets therefore read as one revisit, which stops a
	// descent that could have continued — the same direction as an unresolvable
	// pointer, so it withholds rather than leaks.
	if _, cyclic := refcycle.Check(refs, ref); cyclic {
		if refTargetDeclaresSensitive(ref, inner, nil) {
			out[path] = true
		}
		return
	}
	target, resolved := resolvePointer(ref, inner)
	if !resolved {
		out[path] = true
		return
	}
	collectSensitiveNode(target, path, inner, refcycle.Push(refs, ref), out)
}

// resolvePointer resolves an in-document reference against a stack of enclosing
// scopes, nearest first, and reports false when no scope holds the pointed-to
// node. A reference naming another document is never resolvable here: a
// cross-document reference is merged into the consumer's own schema before this
// reader sees it, so one that survived is a reference this reader cannot follow.
//
// Nearest-first matters because a definitions block is emitted on the node whose
// properties use it, not hoisted to the document root, so the innermost scope
// holding the pointer's own first segment is the one an author wrote it against.
func resolvePointer(ref string, scopes []map[string]any) (map[string]any, bool) {
	if !strings.HasPrefix(ref, "#") {
		return nil, false
	}
	pointer := strings.TrimPrefix(ref, "#")
	segments := []string{}
	if pointer != "" {
		if !strings.HasPrefix(pointer, "/") {
			return nil, false
		}
		for _, segment := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
			segments = append(segments, jsonpointer.Unescape(segment))
		}
	}
	for i := len(scopes) - 1; i >= 0; i-- {
		if node, found := walkPointer(scopes[i], segments); found {
			return node, true
		}
	}
	return nil, false
}

func walkPointer(scope map[string]any, segments []string) (map[string]any, bool) {
	node := scope
	for _, segment := range segments {
		next, ok := node[segment].(map[string]any)
		if !ok {
			return nil, false
		}
		node = next
	}
	return node, true
}

// refTargetDeclaresSensitive answers one narrower question than the path walk
// above: does anything reachable from this reference declare sensitivity at all,
// regardless of where. It exists because a reference that revisits a target
// already in flight cannot be enumerated further, and the two answers available
// there are opposite failures — stopping silently leaves a recursive tail
// readable, while withholding unconditionally invents sensitivity on a recursive
// schema whose author declared none. This predicate separates the two cases, so
// the tail is withheld exactly when the recursion carries a declaration.
//
// It is deliberately a second, simpler walk rather than a reuse of the path walk:
// it collects no paths and never withholds on a revisit, which is sound for a
// question about mere reachability — a marker anywhere in the reachable graph sits
// on some node reached by a non-repeating chain. Folding the two together would
// make the path walk's revisit rule depend on its own result.
func refTargetDeclaresSensitive(ref string, scopes []map[string]any, refs []string) bool {
	if _, cyclic := refcycle.Check(refs, ref); cyclic {
		return false
	}
	target, resolved := resolvePointer(ref, scopes)
	if !resolved {
		return true
	}
	return nodeDeclaresSensitive(target, pushScope(scopes, target), refcycle.Push(refs, ref))
}

// nodeDeclaresSensitive reports whether node, or anything reachable from it,
// declares sensitivity: through its property map, each composition branch, each
// contained-value subschema, and its reference. It descends every route the path
// walk descends, because it answers for a subschema the path walk does not
// enumerate, and a route it skipped would be a gap the path walk does not have.
// scopes already holds node, so a pointer written on it resolves against it
// first.
func nodeDeclaresSensitive(node map[string]any, scopes []map[string]any, refs []string) bool {
	if declaresSensitive(node) {
		return true
	}
	var reachable []map[string]any
	if child, ok := node["properties"].(map[string]any); ok {
		for _, raw := range child {
			if property, ok := raw.(map[string]any); ok {
				reachable = append(reachable, property)
			}
		}
	}
	reachable = append(reachable, branchSchemas(node)...)
	reachable = append(reachable, containedSchemas(node)...)
	for _, sub := range reachable {
		if nodeDeclaresSensitive(sub, pushScope(scopes, sub), refs) {
			return true
		}
	}
	if ref, present := node["$ref"].(string); present {
		return refTargetDeclaresSensitive(ref, scopes, refs)
	}
	return false
}

// declaresSensitive reports whether one compiled schema node carries the
// sensitivity marker — the shape compact-form `sensitive: true` emits.
//
// The decision is the validator's own predicate, not a reading of it made here:
// this reader decides which authored data every display withholds, and the
// validator decides which refused values its findings withhold, and one answer
// to "does this node declare it" is what keeps the two from disagreeing about
// the same schema.
func declaresSensitive(node map[string]any) bool {
	return jsonvalidator.DeclaresSensitive(node)
}
