// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package envelope

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	aggerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	jsonvalidator "github.com/aggrega-ai/aggrega-cli/pkg/validator/jsonschema"
)

// importKey is the key that, written as the only key of a field's map, asks for
// the field's whole content to be read from elsewhere.
const importKey = "$import"

// importFormFields names, for each authored entity kind, the fields directly
// under `spec` that accept `$import:`: a map written `{$import: <reference>}`
// there is resolved as the field's whole content rather than read as a map.
//
// Each field is resolved by its own reader, which is where the rules over the
// reference itself live:
//
//   - a Recipe's or FeatureRecipe's valuesMapping and workload, by the
//     content-shape dispatch of types.ValuesMapping and types.WorkloadTemplate,
//     against a file beside the entity or a MappingLibrary or WorkloadLibrary
//     entry;
//   - a Release's parameters, by types.ParametersBlock, against a file beside
//     the Release;
//   - a Component's or Feature's schema, by the substitution the catalog applies
//     as the entity is parsed, against a file beside the entity.
//
// Each entry of a Recipe's or FeatureRecipe's artifacts accepts `$import:` too,
// one level down; the artifacts map itself does not, and its schema already
// refuses a key spelled `$import`, so it needs no place here.
//
// A kind listed with no fields has no field at the spec level that accepts
// `$import:`. A kind not listed is not an authored entity — a lockfile, a
// configuration file, a rendered Workload — and the rule does not ask it.
//
// This is a deliberate second statement of which fields accept `$import:`: the
// readers above are the first, and each is written against its own typed shape
// rather than against a list a gate could read. It is kept beside them because
// drift fails loudly in the direction that silently loses content: a field a
// reader learns to import from, and that is not listed here, is refused by this
// gate the first time a document writes it, naming the field; and
// TestImportKeyWhereSomethingImportsPasses pins that every field listed here
// passes the gate.
var importFormFields = map[Kind][]string{
	KindComponent:       {"schema"},
	KindFeature:         {"schema"},
	KindRecipe:          {"valuesMapping", "workload"},
	KindFeatureRecipe:   {"valuesMapping", "workload"},
	KindRelease:         {"parameters"},
	KindAggregate:       nil,
	KindManifest:        nil,
	KindPlugin:          nil,
	KindSchemaLibrary:   nil,
	KindMappingLibrary:  nil,
	KindWorkloadLibrary: nil,
	KindArtifactLibrary: nil,
}

// importKeyFixedMaps names, for each authored entity kind, the maps below a
// `spec` field that the rule reads as well: maps at a fixed path whose keys are
// handed on as names, so a `$import` key there is read as an entry exactly as it
// is in a map directly under `spec`. Each path is the keys beneath `spec`, in
// order. A Plugin's `runtime.configKV` is handed to the plugin as configuration
// entries.
var importKeyFixedMaps = map[Kind][][]string{
	KindPlugin: {{"runtime", "configKV"}},
}

// adviceWriteEntriesInPlace is the advice for a `$import` key written where
// nothing imports.
const adviceWriteEntriesInPlace = "write the field's entries in the document itself, each under its own name; " +
	"`$import:` replaces a field's whole content only where that field accepts it"

// importKeyWhereNothingImports refuses a document that writes `$import` as a key
// of a map directly under `spec` whose field does not accept `$import:`, and
// returns nil for every other document.
//
// Such a map is read as an ordinary map holding an entry named `$import`. In
// assertions that entry is a rule whose body is the reference text, so it never
// fails, and every guardrail the author meant to bring in is absent; in provides
// it is a published key named `$import`, in locals a local of that name. The
// author asked for the field's content to come from elsewhere, and nothing says
// it did not. The schema admits the key because these maps are open string maps,
// and narrowing them would refuse documents the schema of an earlier release
// accepts, so the refusal is applied here, to a document the schema accepted.
//
// It reports under ErrEntityEnvelope, the gate's own condition, rather than a
// condition of its own. Writing one entry of these maps as `{$import: …}` is the
// same mistake one level down, and the schema refuses that spelling under this
// condition because the entry's value must be a string — so both spellings of
// the one mistake carry one code. The condition is set on the violation
// explicitly, which is what tells a surface that the schema accepted the
// document: the refusal is labelled as a rule beyond the schema, not as the
// schema's.
//
// Only the root of each field is read, together with the maps at a fixed path
// importKeyFixedMaps names. Below that a map is the field's own content — a
// value, a nested schema, a provider's source keys — and a key there is the
// author's, just as only a field-root `$import:` replaces content where it is
// resolved. A map is read as a decode reads it: an alias as the map it names,
// and a merge key `<<` as the keys of the map or maps it merges, because a field
// decoded into a plain Go map receives those keys.
//
// The findings follow the order the fields are written in, one per field, then
// one per fixed map in the order importKeyFixedMaps lists them, each positioned
// at the `$import` key where the document writes it in that map itself.
func importKeyWhereNothingImports(key compiledKey, path string, data []byte) error {
	accepting, asked := importFormFields[key.kind]
	if !asked {
		return nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		// The bytes passed the schema, so they parse; were they not to parse as a
		// node tree, the typed decode that follows the gate is what refuses them,
		// and this rule adds no refusal in front of that one.
		return nil
	}
	spec := mappingEntry(documentRoot(&doc), "spec")
	if spec == nil {
		return nil
	}
	var fields []string
	for _, entry := range mappingEntries(spec) {
		name := entry.key
		if name.Kind != yaml.ScalarNode || slices.Contains(accepting, name.Value) {
			continue
		}
		if mappingEntry(entry.value, importKey) != nil {
			fields = append(fields, name.Value)
		}
	}
	for _, at := range importKeyFixedMaps[key.kind] {
		m := spec
		for _, k := range at {
			m = mappingEntry(m, k)
		}
		if mappingEntry(m, importKey) != nil {
			fields = append(fields, strings.Join(at, "."))
		}
	}
	if len(fields) == 0 {
		return nil
	}

	e := &Error{
		Kind:      key.kind,
		Path:      path,
		condition: ErrEntityEnvelope(),
		advice:    adviceWriteEntriesInPlace,
	}
	locate, _ := fieldLocator(data, path)
	e.Positions = make(map[string]aggerrors.SourceLocation, len(fields))
	for _, field := range fields {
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

// documentRoot returns the node a parsed document's content starts at: the
// document node's one child, followed through an alias.
func documentRoot(doc *yaml.Node) *yaml.Node {
	n := doc
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		n = n.Content[0]
	}
	return followAlias(n)
}

// mappingEntry returns the value under key in the mapping n, followed through an
// alias, or nil where n is not a mapping or carries no such key. The keys are
// those mappingEntries reads.
func mappingEntry(n *yaml.Node, key string) *yaml.Node {
	for _, e := range mappingEntries(n) {
		if e.key.Kind == yaml.ScalarNode && e.key.Value == key {
			return followAlias(e.value)
		}
	}
	return nil
}

// keyValue is one key of a mapping and the value written under it.
type keyValue struct{ key, value *yaml.Node }

// mappingEntries returns the keys of the mapping n as a decode into a Go map
// reads them, or nil where n is not a mapping: n followed through an alias, the
// keys n writes itself in the order written, then the keys of each map a merge
// key `<<` names, in the order merged, a key already read winning over a later
// one. A merged map is expanded the same way, and a map merged twice is read
// once.
func mappingEntries(n *yaml.Node) []keyValue {
	var out []keyValue
	seen := map[string]bool{}
	visited := map[*yaml.Node]bool{}
	var read func(m *yaml.Node)
	read = func(m *yaml.Node) {
		m = followAlias(m)
		if m == nil || m.Kind != yaml.MappingNode || visited[m] {
			return
		}
		visited[m] = true
		var merged []*yaml.Node
		for i := 0; i+1 < len(m.Content); i += 2 {
			k, v := m.Content[i], m.Content[i+1]
			if k.Kind == yaml.ScalarNode && k.ShortTag() == mergeTag {
				merged = append(merged, v)
				continue
			}
			if k.Kind == yaml.ScalarNode {
				if seen[k.Value] {
					continue
				}
				seen[k.Value] = true
			}
			out = append(out, keyValue{key: k, value: v})
		}
		for _, v := range merged {
			if v = followAlias(v); v != nil && v.Kind == yaml.SequenceNode {
				for _, item := range v.Content {
					read(item)
				}
				continue
			}
			read(v)
		}
	}
	read(n)
	return out
}

// mergeTag is the tag a YAML merge key `<<` resolves to.
const mergeTag = "!!merge"

// followAlias returns the node an alias names, or n itself when it is not an
// alias. A document whose anchor is aliased inside its own content is refused
// before any rule runs, so the chain ends.
func followAlias(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}
