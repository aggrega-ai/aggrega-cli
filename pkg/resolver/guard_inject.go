// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"github.com/aggrega-ai/aggrega-cli/pkg/compactform"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"go.yaml.in/yaml/v3"
)

// fromEntry pairs a delivery key with the provides key it references.
type fromEntry struct {
	deliveryKey string
	providesKey string
}

// decodeFromEntries extracts (delivery-key, provides-key) pairs from one
// inject mechanism's authored value: the list of {in, from?, value?} entries
// the inject_delivery definition describes. Each entry carrying `from:` yields a
// reference; a `value:` entry is a template or a literal and never a
// provides-key reference. A payload that is not a list yields none. The pairs
// come in author order.
//
// An empty `from:` is a reference when emptyFromNamesAKey is true and none when
// it is false. A connection delivers what the component it points at publishes,
// so an empty `from:` there names a key that component does not publish; a
// component's own injection block reads an empty `from:` as an entry that
// references nothing and delivers its `value:`.
func decodeFromEntries(raw any, emptyFromNamesAKey bool) []fromEntry {
	var out []fromEntry
	entries, ok := raw.([]any)
	if !ok {
		return out
	}
	for _, entry := range entries {
		in, _, from, _, hasFrom, ok := types.DecodeVerboseInjectEntry(entry)
		if !ok || !hasFrom || (from == "" && !emptyFromNamesAKey) {
			continue
		}
		out = append(out, fromEntry{deliveryKey: in, providesKey: from})
	}
	return out
}

// ComponentProvidesKeys returns the set of declared `provides` keys for a
// catalog Component — the output contract a realizing Recipe must publish. The
// keys are the property names the `provides` pillar in the Component's
// spec.schema declares, its own and those of a definition an in-document $ref on
// the pillar node names, compiled to JSON Schema 2020-12 via pkg/compactform (the
// same compile path the provider-base and pillar validators use). A Component
// with no spec.schema, no `provides` pillar, or a `provides` pillar that declares
// no properties yields an empty set. Mirrors FeatureProvidesKeys; both delegate
// to pillarKeysFromSchema.
//
// The schema is read as-authored on the resolved Component; cross-document
// $ref expansion uses the supplied SchemaLibraries map when present.
func ComponentProvidesKeys(comp types.Component, libraries map[string]types.SchemaLibrary) map[string]bool {
	return pillarKeysFromSchema(comp.Spec.Schema, "provides", libraries)
}

// ConnectionProvidesKeys returns the set of `provides` keys a connection to comp
// may read. With no exported name the connection reaches the whole component and
// reads every key its contract declares ([ComponentProvidesKeys]). With one it
// reads the keys that exported component lists, none where it lists none, or
// every declared key where it carries no list at all.
//
// It is the one answer to what such a connection reads: the rule refusing a
// delivery that names another key and the render handing a template the
// connection's keys both ask it here.
func ConnectionProvidesKeys(comp types.Component, exported string, libraries map[string]types.SchemaLibrary) map[string]bool {
	entry, _ := comp.Spec.ExportedComponents.Get(exported)
	if entry.Provides == nil {
		return ComponentProvidesKeys(comp, libraries)
	}
	keys := make(map[string]bool, len(entry.Provides))
	for _, key := range entry.Provides {
		keys[key] = true
	}
	return keys
}

// ComponentValuesKeys returns the set of top-level keys a catalog Component's
// `values` pillar declares — the names an Aggregate may set on an instance of
// it. It reads the pillar exactly as ComponentProvidesKeys reads `provides`:
// compiled through pkg/compactform, with cross-document $ref expansion against
// the supplied SchemaLibraries, and empty for a Component declaring no values
// pillar or one that declares no properties. Only the names are read; no value
// and no default is.
func ComponentValuesKeys(comp types.Component, libraries map[string]types.SchemaLibrary) map[string]bool {
	return pillarKeysFromSchema(comp.Spec.Schema, types.PillarValues, libraries)
}

// FeatureProvidesKeys returns the provides-pillar keys a Feature declares in its
// spec.schema — the output contract a realizing FeatureRecipe must publish.
// Mirrors ComponentProvidesKeys; both delegate to pillarKeysFromSchema.
func FeatureProvidesKeys(feat types.Feature, libraries map[string]types.SchemaLibrary) map[string]bool {
	return pillarKeysFromSchema(feat.Spec.Schema, "provides", libraries)
}

// pillarKeysFromSchema extracts the property names one pillar of an entity's
// spec.schema node declares (compact-form-aware). Empty when the schema declares
// no such pillar or the pillar fails to compile (the pillar validator reports
// that fault).
//
// The names are those of every property map the compiled pillar declares, read
// through pillarPropertyMaps: a pillar written as an in-document reference
// publishes the names its target declares, and one written as a reference beside
// a property map publishes the names of both. The pillar is compiled alone, so
// its own node is the document a pointer on it resolves against — the same
// document the pillar validator builds from.
func pillarKeysFromSchema(schema yaml.Node, pillar string, libraries map[string]types.SchemaLibrary) map[string]bool {
	keys := map[string]bool{}
	node := &schema
	if node.Kind == 0 {
		return keys
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		node = node.Content[0]
	}
	if node.Kind != yaml.MappingNode {
		return keys
	}

	var pillarNode *yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == pillar {
			pillarNode = node.Content[i+1]
			break
		}
	}
	if pillarNode == nil {
		return keys
	}

	opts := []compactform.CompileOption{}
	if libraries != nil {
		opts = append(opts, compactform.WithSchemaLibraries(libraries))
	}
	compiled, err := compactform.Compile(pillarNode, opts...)
	if err != nil {
		// A pillar that fails to compile is reported by the catalog pillar
		// validator at load; this reader treats it as declaring no keys rather
		// than emitting a second diagnostic for the same fault.
		return keys
	}
	for _, declared := range pillarPropertyMaps(compiled, nil) {
		for k := range declared.properties {
			keys[k] = true
		}
	}
	return keys
}
