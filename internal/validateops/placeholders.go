// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validateops

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	schemas "github.com/aggrega-ai/aggrega-schemas"
	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/jsonpointer"
	"github.com/aggrega-ai/aggrega-cli/pkg/entitykind"
	aggerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
	jsonvalidator "github.com/aggrega-ai/aggrega-cli/pkg/validator/jsonschema"
	"github.com/aggrega-ai/aggrega-cli/pkg/yamlpos"
)

// placeholder is one value a document's kind requires that the document leaves
// as an empty string: the dotted key path, in the spelling the envelope gate
// reports its findings under, and the keys it joins, the key node the value sits
// under and the position read off it, its column counted in characters, what the
// value takes, the whole description the property's schema gives it, and whether
// that schema or one its references lead to declares the value sensitive.
type placeholder struct {
	path        string
	keys        []string
	key         *yaml.Node
	line        int
	column      int
	takes       string
	description string
	sensitive   bool
	undeclared  bool
}

// placeholderError reports every placeholder a document carries, at once, each
// named with what it takes.
//
// It wraps the envelope gate's own refusal of the same document when the gate
// refused it, so the condition that refusal carries — its short code, its
// registered sentence and its sentinel — reaches every caller exactly as it did
// before, and only the explanation of the empty values changes. When the schema
// admits every empty value listed, the gate refused nothing and there is no
// condition to carry: the refusal is this scope's alone.
type placeholderError struct {
	path         string
	placeholders []placeholder

	// schema is the envelope gate's refusal of the document, or nil when the
	// gate accepted it.
	schema error

	// rest is the gate's own rendering of the findings that are not about a
	// placeholder, empty when every finding was one. It is the gate's text,
	// never a restatement of it.
	rest string
}

// Error renders the refusal: the gate's remaining findings when there are any,
// otherwise the gate's condition sentence when the gate refused the document,
// then one line per placeholder in document order.
func (e *placeholderError) Error() string {
	var b strings.Builder
	switch {
	case e.rest != "":
		b.WriteString(e.rest)
		b.WriteString("\n  ")
	case e.schema != nil:
		// The sentence is the condition the gate's refusal reports: the gate
		// refuses some documents under a condition of its own rather than the
		// schema one.
		condition := envelope.ErrEntityEnvelope()
		var gate *envelope.Error
		if errors.As(e.schema, &gate) && gate != nil {
			condition = gate.Condition()
		}
		b.WriteString(aggerrors.ComposeMessage(condition, nil, ""))
		b.WriteString(": ")
	}
	noun, owes := "placeholders", "each of these needs one"
	if len(e.placeholders) == 1 {
		noun, owes = "placeholder", "it needs one"
	}
	fmt.Fprintf(&b, "%d %s still owed in %s; an empty required value is not a value, so %s before the document validates:",
		len(e.placeholders), noun, e.path, owes)
	for _, p := range e.placeholders {
		fmt.Fprintf(&b, "\n    %d:%d: %s takes %s", p.line, p.column, p.path, p.takes)
	}
	return b.String()
}

// Unwrap reports the envelope gate's refusal, so a caller matching the gate's
// condition matches this refusal too wherever the gate refused the document.
func (e *placeholderError) Unwrap() error { return e.schema }

// placeholderRefusal reads the values a document leaves empty and, when there
// are any, returns the refusal naming every one of them. It returns nil when
// the document carries none, and the caller then reports the gate's own verdict
// unchanged.
//
// schemaErr is the envelope gate's verdict on the same bytes. The reading sits
// beside that gate rather than inside it, and that is deliberate: every catalog
// load runs the gate, so a change to what the gate reports would change what
// every load reports. Read here, the explanation reaches the scope an author
// runs over one document — the scope a drafted document is checked with — and
// a catalog load meeting the same empty value reports exactly what it reported
// before.
//
// A document the gate could not parse, or could not validate at all, has no
// values to read, so the gate's own failure stands.
func placeholderRefusal(kind envelope.Kind, data []byte, path string, schemaErr error) error {
	var gate *envelope.Error
	if schemaErr != nil && !errors.As(schemaErr, &gate) {
		return nil
	}
	found, err := readPlaceholders(kind, data, path)
	if err != nil {
		return errors.Join(fmt.Errorf("read the values %q leaves empty: %w", path, err), schemaErr)
	}
	if len(found) == 0 {
		return nil
	}
	refusal := &placeholderError{path: path, placeholders: found, schema: schemaErr}
	if gate != nil {
		if rest := findingsAwayFrom(gate.Findings, found); len(rest) > 0 {
			// A copy of the refusal rather than a fresh one, so the condition it
			// reports and the advice true of that condition travel with the
			// findings that remain.
			remaining := *gate
			remaining.Findings = rest
			refusal.rest = remaining.Error()
		}
	}
	return refusal
}

// Placeholder is one value a document of a single-entity kind leaves empty, as
// the single-entity scope names it: the dotted key path, spelled as the envelope
// gate spells the paths of its findings, what the value takes, and the key the
// reading found it under.
type Placeholder struct {
	KeyPath string
	Takes   string

	// Keys are the keys KeyPath joins, from the top of the walk to the empty
	// value, so a key holding the separator is read back as the one key it is.
	Keys []string

	// Description is the whole description the value's own schema gives it — one
	// written beside a reference before the referenced schema's — its whitespace
	// folded to single spaces, and empty where that schema gives none. Takes opens
	// with the description's first sentence where there is one.
	Description string

	// Sensitive reports whether the value's own schema, or a schema its
	// references lead to, declares it sensitive.
	Sensitive bool

	// Key is the mapping key the empty value sits under, from the reading's own
	// parse of the same bytes, so its coordinates are the document's. It is the
	// key itself even where the key's own name contains a dot — a label key such
	// as component.aggrega.ai/type — which KeyPath spells with the same separator
	// as the steps between keys, so a field-path walk resolving KeyPath cannot
	// address it. A surface positioning the placeholder converts this node into
	// its own position units rather than resolving KeyPath.
	Key *yaml.Node

	// Undeclared reports that no schema declares the key: an open object admits
	// it, or one an open object admits holds it ([PlaceholdersAdmitted]).
	Undeclared bool
}

// Placeholders is the single-entity scope's reading of a document's
// placeholders, for a surface that reports each one at its own key rather than
// as the one grouped refusal ValidateEntity returns.
type Placeholders struct {
	// Entries are the placeholders, ordered by where each sits in the document.
	Entries []Placeholder

	// Refusal is the refusal ValidateEntity returns for the same bytes. Where
	// the envelope gate refused the document its chain carries the condition
	// that refusal carries, and where the gate accepted it the chain carries no
	// condition, so the identifiers a surface reads off it are the ones the
	// command reports for those bytes.
	Refusal error

	found []placeholder
}

// FindingsAwayFrom returns the envelope findings the refusal still reports
// beside its placeholders: those whose field path is not a placeholder's. It is
// the rule ValidateEntity applies to the same findings, so a surface dropping
// what it drops reports the placeholder in place of the finding the empty value
// fails, and every other finding as the gate reported it.
func (p Placeholders) FindingsAwayFrom(findings []jsonvalidator.Finding) []jsonvalidator.Finding {
	return findingsAwayFrom(findings, p.found)
}

// ReadPlaceholders reads the values a document leaves empty exactly as
// ValidateEntity reads them before it reports the envelope gate's verdict:
// kind is the kind the caller classified the document as, and schemaErr is the
// gate's verdict on the same bytes.
//
// It reports false when kind is not one the single-entity scope accepts, when
// the document leaves no required value empty, and when there was nothing to
// read — the gate could not parse or validate the document, or the reading
// could not run over it. The caller then reports the gate's verdict as it
// stands. A reading that could not run is where this and ValidateEntity part:
// the command refuses the document naming the failure, and a surface reporting
// each placeholder at its key has no key to report that failure at.
func ReadPlaceholders(kind envelope.Kind, data []byte, path string, schemaErr error) (Placeholders, bool) {
	if _, accepted := knownEntityKind(string(kind)); !accepted {
		return Placeholders{}, false
	}
	var refusal *placeholderError
	if !errors.As(placeholderRefusal(kind, data, path, schemaErr), &refusal) {
		return Placeholders{}, false
	}
	return Placeholders{Entries: exported(refusal.placeholders), Refusal: refusal, found: refusal.placeholders}, true
}

// PlaceholdersOf reads the values a document of an entity kind leaves empty
// where its kind's own schema requires one, by the reading ValidateEntity
// reports them under, whatever else the envelope gate would say of the
// document. Any kind whose schema the binary carries is read — an Aggregate, a
// Release and a Manifest among them, which the single-entity scope does not
// validate — and a kind with none, or a document the reading cannot parse, is
// refused.
//
// It is the reading a surface takes over a document it composed itself — a
// drafted one — to say which values are still owed before anything validates it.
func PlaceholdersOf(kind envelope.Kind, data []byte, path string) ([]Placeholder, error) {
	found, err := readPlaceholders(kind, data, path)
	if err != nil {
		return nil, err
	}
	return exported(found), nil
}

// PlaceholdersUnder reads node — a mapping inside the document data, whose keys
// lead to it from the top of the document along prefix — against schema, a JSON
// Schema document whose own references resolve inside it, such as one pillar of a
// catalog Component's or Feature's compiled contract. It returns every value node
// leaves as an empty string under a key schema declares a property for, required
// or not, at any depth of the mappings it declares, in document order, each path
// opening with prefix.
//
// It is the same reading [PlaceholdersOf] takes, made over every declared key
// rather than over the required ones: a value a draft leaves empty under a key a
// catalog entity's schema declares is a value nothing supplied, whether or not
// that schema could require it.
func PlaceholdersUnder(schema map[string]any, node *yaml.Node, data []byte, prefix []string) []Placeholder {
	if schema == nil || node == nil {
		return nil
	}
	return exported(readPlaceholdersUnder(schema, schema, node, data, prefix, readDeclared))
}

// PlaceholdersAdmitted reads node as [PlaceholdersUnder] does, and also reads
// every key a mapping writes that its schema admits without declaring — a member
// of an object open to keys it does not name — against the schema the object
// admits such a key under, descending every such mapping the same way; each
// value read so, and each beneath it, is marked Undeclared. A value read so is
// described by that schema alone, never by the open object's own description,
// which says what the object holds rather than what one member of it is; where
// that schema says nothing, the value takes any non-empty value.
//
// An object is open where its additionalProperties is true, a schema, or absent,
// and neither it nor a member of its allOf sets additionalProperties or
// unevaluatedProperties to false. patternProperties is not read: a key it names
// is read against the schema additionalProperties gives where the object is
// open, and not read where it is not.
//
// It is the reading of a document whose undeclared keys a reader of its own
// tells apart — a drafted Release, whose open objects hold the keys a Recipe
// reads — and it leaves to that reader which undeclared value is owed.
func PlaceholdersAdmitted(schema map[string]any, node *yaml.Node, data []byte, prefix []string) []Placeholder {
	if schema == nil || node == nil {
		return nil
	}
	return exported(readPlaceholdersUnder(schema, schema, node, data, prefix, readAdmitted))
}

// exported projects found placeholders onto the exported shape.
func exported(found []placeholder) []Placeholder {
	out := make([]Placeholder, 0, len(found))
	for _, p := range found {
		out = append(out, Placeholder{KeyPath: p.path, Takes: p.takes, Keys: p.keys, Description: p.description,
			Sensitive: p.sensitive, Key: p.key, Undeclared: p.undeclared})
	}
	return out
}

// findingsAwayFrom returns the findings whose field path is not a placeholder's.
// A finding at a placeholder's path is a constraint the empty value fails, and
// the placeholder line already says what the value takes.
func findingsAwayFrom(findings []jsonvalidator.Finding, found []placeholder) []jsonvalidator.Finding {
	owed := make(map[string]bool, len(found))
	for _, p := range found {
		owed[p.path] = true
	}
	var rest []jsonvalidator.Finding
	for _, f := range findings {
		if !owed[f.FieldPath] {
			rest = append(rest, f)
		}
	}
	return rest
}

// readPlaceholders walks a document against its kind's own schema and returns
// every required value the document leaves as an empty string, ordered by
// where each sits in the document.
//
// Which values are required is read from the schema, never from a list kept
// here. The walk follows a property's `required` list from the document root
// through the properties those lists name, and through a `$ref` or an `allOf`
// member on the way, because each of those applies unconditionally — and
// through the branch of an `if` asking only which keys are present, decided by
// the document's own keys (see requiredOf). It does not descend a branch that
// applies only sometimes — `anyOf`, `oneOf`, a conditional on anything else —
// nor into the items of a list or the entries of a map: a
// property required only once its optional container exists is not a value
// every document of the kind owes.
//
// An empty string is a placeholder unless the schema itself names the empty
// string as a value it takes, through an enumeration or a constant, and only
// where the property may be a string at all. A key the document omits is not a
// placeholder, because the gate already names a missing property; a null is not
// either, because the drafted form of a required string is the empty string.
func readPlaceholders(kind envelope.Kind, data []byte, path string) ([]placeholder, error) {
	raw, ok := schemas.SchemaByKind(entitykind.Segment(entitykind.Kind(kind)))
	if !ok {
		return nil, fmt.Errorf("no schema is embedded for kind %s", kind)
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return nil, fmt.Errorf("decode the %s schema: %w", kind, err)
	}
	doc, err := envelope.ParseDecodable(data, path)
	if err != nil {
		return nil, err
	}
	top := doc
	if top.Kind == yaml.DocumentNode {
		if len(top.Content) == 0 {
			return nil, nil
		}
		top = top.Content[0]
	}
	return readPlaceholdersUnder(root, root, top, data, nil, readRequired), nil
}

// keyReading is which keys of a mapping a walk reads.
type keyReading int

const (
	// readRequired reads the keys the schema requires, as [readPlaceholders]
	// describes.
	readRequired keyReading = iota
	// readDeclared reads every key the schema declares a property for, required
	// or not.
	readDeclared
	// readAdmitted reads every key the schema declares a property for, and every
	// other key an open object admits ([PlaceholdersAdmitted]).
	readAdmitted
)

// readPlaceholdersUnder is the one walk every reading takes: it reads node
// against schema, a schema inside the document root its references resolve
// against, and returns the values node leaves as an empty string, ordered by
// where each sits, each path opening with prefix. reading says which keys of each
// mapping are read: the required ones, as [readPlaceholders] describes; every key
// the schema declares a property for, required or not, descending every such
// mapping — the reading of a drafted value no source supplied, under a key a
// catalog entity's schema declares; or those and every key an open object admits.
func readPlaceholdersUnder(root, schema map[string]any, node *yaml.Node, data []byte, prefix []string,
	reading keyReading) []placeholder {
	r := placeholderReader{
		root: root,
		// The refusal prints each position for a reader of the document, so its
		// column counts characters, the unit yaml.v3 records a node's column in:
		// an index counting bytes would print a later column on a line where a
		// multi-byte character precedes the key.
		idx:     yamlpos.BuildLineIndexWithEncoding(data, yamlpos.PositionEncodingUTF32),
		reading: reading,
	}
	r.walk(schema, node, prefix, 0, false)
	sort.SliceStable(r.found, func(i, j int) bool {
		if r.found[i].line != r.found[j].line {
			return r.found[i].line < r.found[j].line
		}
		return r.found[i].column < r.found[j].column
	})
	return r.found
}

// maxSchemaDepth bounds the walk and every reference it follows, so a schema
// whose references form a loop ends the walk rather than the process.
const maxSchemaDepth = 64

// placeholderReader carries one walk: the schema document references resolve
// against, the index positions are converted through, which keys of each mapping
// are read, and what was found.
type placeholderReader struct {
	root    map[string]any
	idx     yamlpos.LineIndex
	reading keyReading
	found   []placeholder
}

// namesOf returns the keys a mapping of the document is read under: the names the
// schema requires; or each key the mapping writes that the schema declares a
// property for, or, where admitted keys are read too, that an open object admits,
// in the order it writes them.
func (r *placeholderReader) namesOf(schema map[string]any, node *yaml.Node) []string {
	if r.reading == readRequired {
		return r.requiredOf(schema, node, 0)
	}
	open := r.reading == readAdmitted && r.admittedOf(schema) != nil
	var names []string
	for i := 0; i+1 < len(node.Content); i += 2 {
		name := node.Content[i].Value
		if open || r.propertyOf(schema, name, 0) != nil {
			names = append(names, name)
		}
	}
	return dedupe(names)
}

// admittedOf returns the schema an open object admits a key it does not declare
// under, as [PlaceholdersAdmitted] reads it: the schema its additionalProperties
// gives, or one saying nothing where that is true or absent. It is nil where the
// object is closed: its additionalProperties or unevaluatedProperties, or a
// member of its allOf's, is false.
func (r *placeholderReader) admittedOf(schema map[string]any) map[string]any {
	schema = r.resolve(schema, 0)
	if schema == nil || r.closed(schema, 0) {
		return nil
	}
	if admitted, ok := schema["additionalProperties"].(map[string]any); ok {
		return admitted
	}
	return map[string]any{}
}

// closed reports whether schema, or a member of its allOf, refuses every key it
// does not declare.
func (r *placeholderReader) closed(schema map[string]any, depth int) bool {
	schema = r.resolve(schema, depth)
	if schema == nil || depth > maxSchemaDepth {
		return false
	}
	if schema["additionalProperties"] == false || schema["unevaluatedProperties"] == false {
		return true
	}
	for _, member := range asSlice(schema["allOf"]) {
		if m, ok := member.(map[string]any); ok && r.closed(m, depth+1) {
			return true
		}
	}
	return false
}

// walk reads one mapping of the document against the schema that governs it.
// undeclared says the mapping sits beneath a key no schema declares, which an
// open object admits.
func (r *placeholderReader) walk(schema map[string]any, node *yaml.Node, keyPath []string, depth int,
	undeclared bool) {
	node = dealias(node)
	schema = r.resolve(schema, 0)
	if schema == nil || node == nil || node.Kind != yaml.MappingNode || depth > maxSchemaDepth {
		return
	}
	for _, name := range r.namesOf(schema, node) {
		key, value := mappingEntry(node, name)
		if key == nil {
			continue
		}
		value = dealias(value)
		if value == nil {
			continue
		}
		written, admitted := r.propertyOf(schema, name, 0), undeclared
		if written == nil && r.reading == readAdmitted {
			written, admitted = r.admittedOf(schema), true
		}
		prop := r.resolve(written, 0)
		path := append(append([]string(nil), keyPath...), name)
		switch {
		case value.Kind == yaml.ScalarNode && value.ShortTag() == "!!str" && value.Value == "":
			if prop == nil || declaresEmpty(prop) || !mayBeString(prop) {
				continue
			}
			pos := r.idx.NodeToPosition(key)
			description, sensitive := r.declaredAlong(written)
			r.found = append(r.found, placeholder{
				path:        strings.Join(path, "."),
				keys:        path,
				key:         key,
				line:        pos.Line + 1,
				column:      pos.Character + 1,
				takes:       takes(prop, description),
				description: strings.Join(strings.Fields(description), " "),
				sensitive:   sensitive,
				undeclared:  admitted,
			})
		case value.Kind == yaml.MappingNode:
			r.walk(prop, value, path, depth+1, admitted)
		}
	}
}

// requiredOf returns the property names a schema requires of node, in the order
// it lists them, with the names its `allOf` members require after them, and then
// the names the branch of a conditional decided by node's own keys requires.
//
// A conditional is followed only where its `if` asks nothing but which keys are
// present — a `required` list and no other keyword — so the branch that applies
// is read off the mapping itself, and for this document that branch applies
// unconditionally: the Release's `spec`, say, requires `manifest` in the branch
// taken when it does not extend another Release. A condition on anything else is
// not decided here, and neither branch is followed. A name the taken branch
// requires is read under the property the schema itself or its `allOf` members
// declare (propertyOf); a property declared only inside the branch is not read,
// so a key it names is passed over rather than read without its schema.
func (r *placeholderReader) requiredOf(schema map[string]any, node *yaml.Node, depth int) []string {
	schema = r.resolve(schema, depth)
	if schema == nil || depth > maxSchemaDepth {
		return nil
	}
	var out []string
	for _, v := range asSlice(schema["required"]) {
		if name, ok := v.(string); ok {
			out = append(out, name)
		}
	}
	for _, member := range asSlice(schema["allOf"]) {
		if m, ok := member.(map[string]any); ok {
			out = append(out, r.requiredOf(m, node, depth+1)...)
		}
	}
	if branch, decided := r.branchTaken(schema, node); decided {
		out = append(out, r.requiredOf(branch, node, depth+1)...)
	}
	return dedupe(out)
}

// branchTaken returns the `then` or `else` schema a conditional applies to node,
// reporting false where the schema has no conditional, or one whose `if` asks
// anything but which keys node writes.
func (r *placeholderReader) branchTaken(schema map[string]any, node *yaml.Node) (map[string]any, bool) {
	cond, ok := schema["if"].(map[string]any)
	if !ok || len(cond) != 1 {
		return nil, false
	}
	names, ok := cond["required"].([]any)
	if !ok {
		return nil, false
	}
	taken := "then"
	for _, v := range names {
		name, ok := v.(string)
		if !ok {
			return nil, false
		}
		if key, _ := mappingEntry(node, name); key == nil {
			taken = "else"
			break
		}
	}
	branch, ok := schema[taken].(map[string]any)
	return branch, ok
}

// propertyOf returns the schema a property is declared with, looked up on the
// schema itself and then on its `allOf` members in order.
func (r *placeholderReader) propertyOf(schema map[string]any, name string, depth int) map[string]any {
	schema = r.resolve(schema, depth)
	if schema == nil || depth > maxSchemaDepth {
		return nil
	}
	if props, ok := schema["properties"].(map[string]any); ok {
		if p, ok := props[name].(map[string]any); ok {
			return p
		}
	}
	for _, member := range asSlice(schema["allOf"]) {
		if m, ok := member.(map[string]any); ok {
			if p := r.propertyOf(m, name, depth+1); p != nil {
				return p
			}
		}
	}
	return nil
}

// resolve follows a schema's local `$ref` to the schema it names. A reference
// into another document is left unresolved, and the schema is returned as it
// stands.
func (r *placeholderReader) resolve(schema map[string]any, depth int) map[string]any {
	for hops := depth; schema != nil && hops <= maxSchemaDepth; hops++ {
		next, referred := r.follow(schema)
		if !referred {
			return schema
		}
		schema = next
	}
	return schema
}

// follow takes one step along a schema's local `$ref`: the schema it names and
// true, nil and true where it names nothing in the document, or the schema
// itself and false where it carries no local reference.
//
// This package keeps its own copy of the escape rather than importing one: the module has no shared pointer
// helper, and the shared vector in internal/pointerescapetest, not a common function, keeps every copy equal.
func (r *placeholderReader) follow(schema map[string]any) (map[string]any, bool) {
	ref, ok := schema["$ref"].(string)
	if !ok || !strings.HasPrefix(ref, "#/") {
		return schema, false
	}
	target := any(r.root)
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		m, ok := target.(map[string]any)
		if !ok {
			return nil, true
		}
		target = m[jsonpointer.Unescape(part)]
	}
	next, _ := target.(map[string]any)
	return next, true
}

// declaredAlong reads what a property declares about its value, from the schema
// it is written with and from each schema its references lead to: the
// description written nearest the property, and whether any of them declares
// the value sensitive.
//
// 🔴 Every schema along the way is read, not only the one the references end
// at: a declaration written beside a reference is part of the property's own
// schema, and following the reference alone would drop it — a secret written
// that way would then not be asked for as one.
func (r *placeholderReader) declaredAlong(schema map[string]any) (string, bool) {
	description, sensitive := "", false
	for hops := 0; schema != nil && hops <= maxSchemaDepth; hops++ {
		if description == "" {
			description, _ = schema["description"].(string)
		}
		sensitive = sensitive || jsonvalidator.DeclaresSensitive(schema)
		next, referred := r.follow(schema)
		if !referred {
			break
		}
		schema = next
	}
	return description, sensitive
}

// declaresEmpty reports whether a schema names the empty string among the
// values it takes, which makes an empty value a value rather than a placeholder.
func declaresEmpty(schema map[string]any) bool {
	if c, ok := schema["const"]; ok && c == "" {
		return true
	}
	for _, v := range asSlice(schema["enum"]) {
		if v == "" {
			return true
		}
	}
	return false
}

// mayBeString reports whether a schema admits a string, reading its declared
// type. A schema declaring no type admits one.
func mayBeString(schema map[string]any) bool {
	switch t := schema["type"].(type) {
	case nil:
		return true
	case string:
		return t == "string"
	case []any:
		for _, v := range t {
			if v == "string" {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// semanticVersionExample is the value a placeholder for a semantic version is
// shown as, and one the pattern is confirmed to accept before it is shown.
const semanticVersionExample = "1.0.0"

// takes says what a placeholder's value takes, read from the property's own
// schema: its enumeration, or its constant; for a pattern that behaves as the
// semantic-version grammar, a semantic version; otherwise the first sentence of
// description — the one the property is given — then its pattern; and a value
// that is not empty where the schema says nothing more.
func takes(schema map[string]any, description string) string {
	if values := asSlice(schema["enum"]); len(values) > 1 {
		parts := make([]string, 0, len(values))
		for _, v := range values {
			parts = append(parts, fmt.Sprint(v))
		}
		return "one of: " + strings.Join(parts, ", ")
	} else if len(values) == 1 {
		return fmt.Sprintf("exactly %v", values[0])
	}
	if c, ok := schema["const"]; ok {
		return fmt.Sprintf("exactly %v", c)
	}
	pattern, _ := schema["pattern"].(string)
	if pattern != "" && isSemanticVersionPattern(pattern) {
		return "a semantic version, such as " + semanticVersionExample
	}
	if s := firstSentence(description); s != "" {
		return "what its schema describes: " + s
	}
	if pattern != "" {
		return fmt.Sprintf("a value matching the pattern %q", pattern)
	}
	return "a value that is not empty"
}

// semanticVersionAccepted and semanticVersionRefused decide whether a pattern
// behaves as the semantic-version grammar, which is what lets a placeholder say
// "a semantic version" rather than print the pattern.
//
// The schemas state that grammar inline, once per kind, and nothing else in the
// product carries it, so there is no single statement to compare a pattern
// against. Probing is the reading that holds whichever way a schema spells the
// grammar: a pattern accepting every value on the first list and none on the
// second is treated as a version pattern, and any other pattern is described in
// its own words instead. A pattern that stops behaving this way is therefore
// never mislabelled; it is only described less briefly.
var (
	semanticVersionAccepted = []string{semanticVersionExample, "0.1.0", "10.20.30", "1.0.0-rc.1", "1.0.0+build.5", "1.0.0-alpha.1+001"}
	semanticVersionRefused  = []string{"", "1", "1.0", "v1.0.0", "01.0.0", "1.0.0.0", "1.0.0-", "latest"}
)

// isSemanticVersionPattern reports whether a pattern accepts every value on the
// accepted list and refuses every value on the refused list.
func isSemanticVersionPattern(pattern string) bool {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false
	}
	for _, v := range semanticVersionAccepted {
		if !re.MatchString(v) {
			return false
		}
	}
	for _, v := range semanticVersionRefused {
		if re.MatchString(v) {
			return false
		}
	}
	return true
}

// firstSentence returns a description's opening sentence: the text up to the
// first full stop that is followed by a space or ends the text, outside any
// parentheses. A description of one sentence is returned whole.
func firstSentence(description string) string {
	d := strings.TrimSpace(description)
	depth := 0
	for i := 0; i < len(d); i++ {
		switch d[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '.':
			if depth == 0 && (i+1 == len(d) || d[i+1] == ' ' || d[i+1] == '\n') {
				return d[:i+1]
			}
		}
	}
	return d
}

// mappingEntry returns the key and value nodes for a key in a mapping node, or
// two nils when the key is absent.
func mappingEntry(node *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i], node.Content[i+1]
		}
	}
	return nil, nil
}

// dealias follows an alias to the node it names. The document came through the
// envelope's parse, which refuses an anchor aliased inside its own content, so
// the chain ends; the bound is there regardless.
func dealias(node *yaml.Node) *yaml.Node {
	for hops := 0; node != nil && node.Kind == yaml.AliasNode && hops <= maxSchemaDepth; hops++ {
		node = node.Alias
	}
	return node
}

// asSlice returns a decoded JSON array, or nil for anything else.
func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// dedupe drops repeated names, keeping the first occurrence of each in order.
func dedupe(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := names[:0]
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}
