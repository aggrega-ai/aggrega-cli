// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	schemas "github.com/aggrega-ai/aggrega-schemas"
)

// One shipped declaration, authored two ways.
//
// The first is the configuration schema exactly as it ships: its registry
// list names the shape of an element through the document's reusable
// definitions. The second alters one thing and nothing else — that shape is
// moved to a declared property, and the list's element reference is pointed
// at it there. A reference naming a definition can be stood up on its own;
// a reference naming a property can be only once it is carried to a
// definition, because standing a position up carries the definitions in scope
// onto it and nothing else.
//
// The pairing is the whole point. A position that is checked by nothing
// reports nothing, and nothing reads exactly like a document that is fine —
// so correctness here cannot be stated as a finding count. It is stated as
// agreement with an authoring whose enforcement is not in question: the two
// documents say the same thing about a registry entry, so they must accept
// and refuse the same documents.

// registriesThroughDefinition is the configuration schema as shipped.
func registriesThroughDefinition(t *testing.T) *jsonschema.Schema {
	t.Helper()
	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(schemas.AggregaConfigV1beta1), &s); err != nil {
		t.Fatalf("decode the configuration schema: %v", err)
	}
	return &s
}

// registriesThroughProperty is the same schema with the registry-entry
// shape relocated to a declared property and the element reference
// retargeted at it. Every constraint is the one that ships; only where the
// shape is declared, and how the list reaches it, differ.
func registriesThroughProperty(t *testing.T) *jsonschema.Schema {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal([]byte(schemas.AggregaConfigV1beta1), &document); err != nil {
		t.Fatalf("decode the configuration schema: %v", err)
	}

	definitions, ok := document["$defs"].(map[string]any)
	if !ok {
		t.Fatal("the configuration schema declares no reusable definitions")
	}
	shape, ok := definitions["RegistryConfig"]
	if !ok {
		t.Fatal("the configuration schema no longer declares a RegistryConfig definition")
	}
	delete(definitions, "RegistryConfig")

	properties, ok := document["properties"].(map[string]any)
	if !ok {
		t.Fatal("the configuration schema declares no properties")
	}
	properties["registryShape"] = shape

	registries, ok := properties["registries"].(map[string]any)
	if !ok {
		t.Fatal("the configuration schema no longer declares a registries property")
	}
	registries["items"] = map[string]any{"$ref": "#/properties/registryShape"}

	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("re-encode the altered schema: %v", err)
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(encoded, &s); err != nil {
		t.Fatalf("decode the altered schema: %v", err)
	}
	return &s
}

// registryDocuments are documents the registry-entry shape decides, one per
// way of getting it wrong plus the one that is right.
var registryDocuments = []struct {
	name     string
	document any
	accepted bool
}{
	{
		name:     "an entry omitting the host it applies to",
		document: map[string]any{"registries": []any{map[string]any{}}},
	},
	{
		name:     "an entry carrying a key the shape does not declare",
		document: map[string]any{"registries": []any{map[string]any{"host": "example.test", "trusted_identites": []any{}}}},
	},
	{
		name:     "a host written as a number",
		document: map[string]any{"registries": []any{map[string]any{"host": 42}}},
	},
	{
		name:     "the list itself written as a string",
		document: map[string]any{"registries": "example.test"},
	},
	{
		name:     "a well-formed entry",
		document: map[string]any{"registries": []any{map[string]any{"host": "example.test", "name": "example"}}},
		accepted: true,
	},
}

// TestRegistryShapeDecidesTheSameDocumentsThroughEitherAuthoring is the
// contract: relocating a shape and pointing a reference at its new home
// changes where the shape is written and nothing about what it accepts.
func TestRegistryShapeDecidesTheSameDocumentsThroughEitherAuthoring(t *testing.T) {
	t.Parallel()

	throughDefinition, err := New(registriesThroughDefinition(t))
	if err != nil {
		t.Fatalf("build a validator for the shipped authoring: %v", err)
	}
	throughProperty, err := New(registriesThroughProperty(t))
	if err != nil {
		t.Fatalf("build a validator for the altered authoring: %v", err)
	}

	// Without this the test would pass on a schema that never exercised
	// the case at all: if the alteration stopped needing its references
	// carried, both authorings would agree for the ordinary reason and the
	// agreement would prove nothing.
	requireCarried(t, throughProperty)

	for _, document := range registryDocuments {
		t.Run(document.name, func(t *testing.T) {
			shipped, err := throughDefinition.Validate(document.document, nil)
			if err != nil {
				t.Fatalf("shipped authoring: %v", err)
			}
			relocated, err := throughProperty.Validate(document.document, nil)
			if err != nil {
				t.Fatalf("altered authoring: %v", err)
			}

			shippedAccepts := len(shipped.Findings) == 0
			relocatedAccepts := len(relocated.Findings) == 0

			if shippedAccepts != document.accepted {
				t.Errorf("shipped authoring: accepted=%v, want %v (findings: %v)",
					shippedAccepts, document.accepted, shipped.Findings)
			}
			if relocatedAccepts != document.accepted {
				t.Errorf("altered authoring: accepted=%v, want %v (findings: %v)",
					relocatedAccepts, document.accepted, relocated.Findings)
			}
		})
	}
}

// TestPositionBehindARelocatedShapeReportsAtTheValueAtFault pins where the
// failure is named: at the value at fault, exactly where the shipped authoring
// names it. The path is what an editor places a marker from, so it is part of
// the contract rather than a detail of the message.
func TestPositionBehindARelocatedShapeReportsAtTheValueAtFault(t *testing.T) {
	t.Parallel()

	document := map[string]any{"registries": []any{map[string]any{}}}
	for _, authoring := range []struct {
		name   string
		schema *jsonschema.Schema
	}{
		{"shipped", registriesThroughDefinition(t)},
		{"relocated", registriesThroughProperty(t)},
	} {
		v, err := New(authoring.schema)
		if err != nil {
			t.Fatalf("%s: build a validator: %v", authoring.name, err)
		}
		report, err := v.Validate(document, nil)
		if err != nil {
			t.Fatalf("%s: validate: %v", authoring.name, err)
		}
		if len(report.Findings) != 1 {
			t.Fatalf("%s: expected one finding, got %d: %v", authoring.name, len(report.Findings), report.Findings)
		}
		if report.Findings[0].FieldPath != "registries[0].host" {
			t.Errorf("%s: finding named %q, want %q", authoring.name, report.Findings[0].FieldPath, "registries[0].host")
		}
	}
}

// TestPositionBehindARelocatedShapeReportsIdentically pins byte-identity
// across repeated calls, which the whole-document check has to preserve
// because it is the one place the schema library's own iteration is
// reachable.
func TestPositionBehindARelocatedShapeReportsIdentically(t *testing.T) {
	t.Parallel()

	v, err := New(registriesThroughProperty(t))
	if err != nil {
		t.Fatalf("build a validator: %v", err)
	}
	document := map[string]any{"registries": []any{map[string]any{"host": 42}}}

	var first string
	for i := 0; i < 32; i++ {
		report, err := v.Validate(document, nil)
		if err != nil {
			t.Fatalf("validate: %v", err)
		}
		encoded, err := json.Marshal(report.Findings)
		if err != nil {
			t.Fatalf("encode findings: %v", err)
		}
		if i == 0 {
			first = string(encoded)
			continue
		}
		if string(encoded) != first {
			t.Fatalf("call %d reported differently\n first: %s\n  this: %s", i, first, encoded)
		}
	}
}

// TestSchemaLocationsReadsTheWholeChain pins the reason a failure's chain is
// read location by location rather than by its last one: a reference moves the
// chain, so the last location names where the constraint is declared while an
// earlier one names where the value being checked sits, and a declaration of
// sensitivity may sit on either.
func TestSchemaLocationsReadsTheWholeChain(t *testing.T) {
	t.Parallel()

	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(`{
  "type": "object",
  "properties": {
    "element": { "type": "string", "minLength": 3 },
    "list": { "type": "array", "items": { "$ref": "#/properties/element" } }
  }
}`), &s); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resolved, err := s.Resolve(nil)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	failure := resolved.Validate(map[string]any{"list": []any{"ab"}})
	if failure == nil {
		t.Fatal("expected the document to be refused")
	}

	locations := schemaLocations(failure)
	if len(locations) < 3 {
		t.Fatalf("expected the whole chain, got %v", locations)
	}
	if last := locations[len(locations)-1]; last != "/properties/element" {
		t.Errorf("last location %q; the chain is expected to end at the referenced declaration", last)
	}
	if !strings.HasPrefix(locations[len(locations)-2], "/properties/list/") {
		t.Errorf("the location before the reference (%q) is expected to sit under the position that carries it",
			locations[len(locations)-2])
	}
}

// TestBothReferenceShapesNameTheValueAtFault pins that a constraint reached
// through a pointer into a declared property is reported exactly as one reached
// directly: at the value at fault, which is the path an editor places its
// marker from.
func TestBothReferenceShapesNameTheValueAtFault(t *testing.T) {
	t.Parallel()

	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(`{
  "type": "object",
  "properties": {
    "primary": {
      "type": "object",
      "properties": {
        "resources": {
          "type": "object",
          "properties": {
            "requests": {
              "type": "object",
              "properties": { "cpu": { "type": "string", "pattern": "^[0-9]+(m|\\.[0-9]+)?$" } }
            }
          }
        }
      }
    },
    "secondary": {
      "type": "object",
      "properties": {
        "resources": { "$ref": "#/properties/primary/properties/resources" }
      }
    }
  }
}`), &s); err != nil {
		t.Fatalf("decode: %v", err)
	}
	v, err := New(&s)
	if err != nil {
		t.Fatalf("build a validator: %v", err)
	}

	badValue := map[string]any{"requests": map[string]any{"cpu": "!!"}}
	goodValue := map[string]any{"requests": map[string]any{"cpu": "500m"}}

	for _, expected := range []struct {
		name     string
		document any
		path     string
	}{
		{"reached directly", map[string]any{"primary": map[string]any{"resources": badValue}}, "primary.resources.requests.cpu"},
		{"reached through a pointer into a property", map[string]any{"secondary": map[string]any{"resources": badValue}}, "secondary.resources.requests.cpu"},
	} {
		report, err := v.Validate(expected.document, nil)
		if err != nil {
			t.Fatalf("%s: %v", expected.name, err)
		}
		if len(report.Findings) != 1 {
			t.Fatalf("%s: expected one finding, got %d: %v", expected.name, len(report.Findings), report.Findings)
		}
		if report.Findings[0].FieldPath != expected.path {
			t.Errorf("%s: named %q, want %q", expected.name, report.Findings[0].FieldPath, expected.path)
		}
	}

	report, err := v.Validate(map[string]any{"secondary": map[string]any{"resources": goodValue}}, nil)
	if err != nil {
		t.Fatalf("a well-formed document: %v", err)
	}
	if len(report.Findings) != 0 {
		t.Errorf("a well-formed document was refused: %v", report.Findings)
	}
}

// TestNoShippedSchemaNeedsItsReferencesCarried pins that every schema the
// product validates against is indexed exactly as written: each reference in it
// names a root definition, so the rewrite that carries references is never
// applied to it and nothing about how it reports depends on that rewrite.
func TestNoShippedSchemaNeedsItsReferencesCarried(t *testing.T) {
	t.Parallel()

	corpus := map[string]string{
		"AggregaConfig":   schemas.AggregaConfigV1beta1,
		"Aggregate":       schemas.AggregateV1beta1,
		"ArtifactLibrary": schemas.ArtifactLibraryV1beta1,
		"CacheMetadata":   schemas.CacheMetadataV1beta1,
		"Component":       schemas.ComponentV1beta1,
		"Feature":         schemas.FeatureV1beta1,
		"FeatureRecipe":   schemas.FeatureRecipeV1beta1,
		"IR":              schemas.IRSchemaV1beta1,
		"Lockfile":        schemas.LockfileV1beta1,
		"Manifest":        schemas.ManifestV1beta1,
		"MappingLibrary":  schemas.MappingLibraryV1beta1,
		"Plugin":          schemas.PluginV1beta1,
		"Recipe":          schemas.RecipeV1beta1,
		"Release":         schemas.ReleaseV1beta1,
		"SchemaLibrary":   schemas.SchemaLibraryV1beta1,
		"Workload":        schemas.WorkloadV1beta1,
		"WorkloadLibrary": schemas.WorkloadLibraryV1beta1,
	}
	for kind, source := range corpus {
		var s jsonschema.Schema
		if err := json.Unmarshal([]byte(source), &s); err != nil {
			t.Errorf("%s: decode: %v", kind, err)
			continue
		}
		v, err := New(&s)
		if err != nil {
			t.Errorf("%s: build a validator: %v", kind, err)
			continue
		}
		a, ok := v.(*googleAdapter)
		if !ok {
			t.Fatal("expected the package's own adapter")
		}
		if a.root != &s || len(a.carried) != 0 {
			t.Errorf("%s: the schema's references were carried (%d definitions added)", kind, len(a.carried))
		}
	}
}

// requireCarried fails the test unless v is the package's own adapter built
// from a document whose references were carried, so a case meant to exercise
// a reference the walk could not stand up as written cannot pass by having
// stopped needing one.
func requireCarried(t *testing.T, v Validator) {
	t.Helper()
	a, ok := v.(*googleAdapter)
	if !ok {
		t.Fatal("expected the package's own adapter")
	}
	if len(a.carried) == 0 {
		t.Fatal("the schema no longer needs its references carried; the case proves nothing in that state")
	}
}

// twoPositionsBehindCrossPropertyReferences carries two properties whose
// references point into a declared property, so neither stands up on its own
// until the references are carried.
func twoPositionsBehindCrossPropertyReferences(t *testing.T) *jsonschema.Schema {
	t.Helper()
	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(`{
  "type": "object",
  "properties": {
    "shape": { "type": "string", "minLength": 3 },
    "first": { "$ref": "#/properties/shape" },
    "second": { "$ref": "#/properties/shape" }
  }
}`), &s); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return &s
}

// TestEveryViolatedPositionBehindAPointerIsReported pins that a document
// violating several positions reached through pointers into a declared property
// is reported at each of them, in position order, and identically on every
// call.
func TestEveryViolatedPositionBehindAPointerIsReported(t *testing.T) {
	t.Parallel()

	v, err := New(twoPositionsBehindCrossPropertyReferences(t))
	if err != nil {
		t.Fatalf("build a validator: %v", err)
	}
	requireCarried(t, v)

	var first string
	for i := 0; i < 32; i++ {
		document := map[string]any{"first": "a", "second": "b", "shape": "fine"}
		report, err := v.Validate(document, nil)
		if err != nil {
			t.Fatalf("validate: %v", err)
		}
		if len(report.Findings) != 2 {
			t.Fatalf("expected two findings, got %d: %v", len(report.Findings), report.Findings)
		}
		if report.Findings[0].FieldPath != "first" || report.Findings[1].FieldPath != "second" {
			t.Fatalf("findings named %q and %q, want first and second",
				report.Findings[0].FieldPath, report.Findings[1].FieldPath)
		}
		encoded, err := json.Marshal(report.Findings)
		if err != nil {
			t.Fatalf("encode findings: %v", err)
		}
		if i == 0 {
			first = string(encoded)
		} else if string(encoded) != first {
			t.Fatalf("call %d reported differently\n first: %s\n  this: %s", i, first, encoded)
		}
	}

	// The caller's document is not altered.
	document := map[string]any{"first": "a", "second": "b"}
	if _, err := v.Validate(document, nil); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(document) != 2 {
		t.Errorf("the caller's document was altered: %v", document)
	}

	// One violated position among several is still named alone.
	report, err := v.Validate(map[string]any{"first": "abc", "second": "b"}, nil)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(report.Findings) != 1 || report.Findings[0].FieldPath != "second" {
		t.Errorf("expected one finding at second, got %v", report.Findings)
	}
}

// TestEveryViolatedPositionBehindAPointerIsReportedPastAFailureOutsideThem pins
// that a failure outside every position reached through a pointer does not hide
// those positions: a value the walk refuses itself, at a property or inside a
// list element, and a constraint the walk withdraws because its when-gate is
// false, are each reported or withdrawn on their own, and every violated
// position is still named, with the same findings on every call.
//
// The library reports one failure per check and visits a node's declared
// properties in an order that changes between calls, so a check of the whole
// document would name none, one or both of the positions depending on which
// failure it happened to meet first.
func TestEveryViolatedPositionBehindAPointerIsReportedPastAFailureOutsideThem(t *testing.T) {
	t.Parallel()

	v := mustValidator(t, `{
  "type": "object",
  "properties": {
    "on": { "type": "boolean" },
    "shape": { "type": "string", "minLength": 3 },
    "first": { "$ref": "#/properties/shape" },
    "second": { "$ref": "#/properties/shape" },
    "rows": {
      "type": "array",
      "items": { "type": "object", "properties": { "name": { "type": "string", "minLength": 3 } } }
    },
    "gated": {
      "type": "object",
      "x-aggrega-when": "{{ eq $.on true }}",
      "if": true,
      "then": { "required": ["cert"] }
    }
  }
}`)
	requireCarried(t, v)

	cases := []struct {
		name     string
		document func() map[string]any
		want     []string
	}{
		{
			name:     "a value the walk refuses beside them",
			document: func() map[string]any { return map[string]any{"first": "a", "second": "b", "shape": "x"} },
			want:     []string{"first", "second", "shape"},
		},
		{
			name: "a constraint the walk withdraws beside them",
			document: func() map[string]any {
				return map[string]any{"on": false, "gated": map[string]any{}, "first": "a", "second": "b", "shape": "fine"}
			},
			want: []string{"first", "second"},
		},
		{
			name: "a value the walk refuses inside a list element beside them",
			document: func() map[string]any {
				return map[string]any{"rows": []any{map[string]any{"name": "x"}}, "first": "a", "second": "b"}
			},
			want: []string{"first", "rows[0].name", "second"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var first string
			for i := 0; i < 32; i++ {
				report, err := v.Validate(c.document(), nil)
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				encoded, err := json.Marshal(report.Findings)
				if err != nil {
					t.Fatalf("encode findings: %v", err)
				}
				if i == 0 {
					first = string(encoded)
				} else if string(encoded) != first {
					t.Fatalf("call %d reported differently\n first: %s\n  this: %s", i, first, encoded)
				}
				paths := make([]string, 0, len(report.Findings))
				for _, f := range report.Findings {
					paths = append(paths, f.FieldPath)
				}
				if strings.Join(paths, ",") != strings.Join(c.want, ",") {
					t.Fatalf("call %d named %v, want %v: %v", i, paths, c.want, report.Findings)
				}
			}
		})
	}
}

// TestEveryCallNamesTheSamePositionsBehindReferencesWhateverEnclosesThem pins
// that which positions reached through a pointer or an anchor are named is
// decided by the document alone, whatever encloses them: a requirement written
// inside a combinator or a conditional at the value enclosing them, a check
// that value fails before its properties are read, and a failure at the
// document root each leave every violated position named, with the same report
// on every call.
//
// The library reports one failure per check and visits a node's declared
// properties in an order that changes between calls. A check whose input
// depends on what an earlier check happened to report therefore names
// different positions on different calls, and a check whose input is the
// whole document can stop at a failure outside every position before it
// reaches one.
func TestEveryCallNamesTheSamePositionsBehindReferencesWhateverEnclosesThem(t *testing.T) {
	t.Parallel()

	const positions = `
    "shape": { "type": "string", "minLength": 3 },
    "first": { "$ref": "#/properties/shape" },
    "second": { "$ref": "#/properties/shape" }`
	twoViolated := func() map[string]any {
		return map[string]any{"first": "a", "second": "b", "shape": "fine"}
	}

	cases := []struct {
		name      string
		schema    string
		document  func() map[string]any
		positions []string
		want      []string
	}{
		{
			name:      "a requirement inside a combinator at the root",
			schema:    `{"type":"object","allOf":[{"required":["first"]}],"properties":{` + positions + `}}`,
			document:  twoViolated,
			positions: []string{"first", "second"},
			want:      []string{"first", "second"},
		},
		{
			name:      "a requirement inside a conditional at the root",
			schema:    `{"type":"object","if":{"required":["second"]},"then":{"required":["first"]},"properties":{` + positions + `}}`,
			document:  twoViolated,
			positions: []string{"first", "second"},
			want:      []string{"first", "second"},
		},
		{
			name: "a position inside a value failing a check made before its properties are read",
			schema: `{"type":"object","properties":{"holder":{
				"type":"object",
				"not":{"required":["forbidden"]},
				"properties":{
					"shape":{"$anchor":"holderShape","type":"string","minLength":3},
					"first":{"$ref":"#holderShape"}}}}}`,
			document: func() map[string]any {
				return map[string]any{"holder": map[string]any{"forbidden": true, "first": "a"}}
			},
			positions: []string{"holder.first"},
			want:      []string{"holder.first"},
		},
		{
			name:   "positions beside a failure at the document root",
			schema: `{"type":"object","not":{"required":["forbidden"]},"properties":{` + positions + `}}`,
			document: func() map[string]any {
				return map[string]any{"forbidden": true, "first": "a", "second": "b"}
			},
			positions: []string{"first", "second"},
			want:      []string{"first", "second"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			v := mustValidator(t, c.schema)
			requireCarried(t, v)

			var first string
			for i := 0; i < 64; i++ {
				report, err := v.Validate(c.document(), nil)
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				var named []string
				for _, f := range report.Findings {
					for _, position := range c.positions {
						if isUnderPath(f.FieldPath, position) {
							named = append(named, f.FieldPath)
							break
						}
					}
				}
				if strings.Join(named, ",") != strings.Join(c.want, ",") {
					t.Fatalf("call %d named %v among the positions behind references, want %v: %v",
						i, named, c.want, report.Findings)
				}
				encoded, err := json.Marshal(report.Findings)
				if err != nil {
					t.Fatalf("encode findings: %v", err)
				}
				if i == 0 {
					first = string(encoded)
				} else if string(encoded) != first {
					t.Fatalf("call %d reported differently\n first: %s\n  this: %s", i, first, encoded)
				}
			}
		})
	}
}

// TestAPositionInsideADefinitionReachedThroughAReferenceIsNamed pins that a
// position behind a pointer into a declared property, declared inside a
// reusable definition the walk descends into in place of the reference naming
// it, is checked and named at its own path, and judged against the schema the
// pointer names in the document rather than against the definition's own
// property of the same name.
func TestAPositionInsideADefinitionReachedThroughAReferenceIsNamed(t *testing.T) {
	t.Parallel()

	v := mustValidator(t, `{
  "type": "object",
  "properties": {
    "shape": { "type": "string", "minLength": 3 },
    "holder": { "$ref": "#/$defs/Holder" }
  },
  "$defs": {
    "Holder": {
      "type": "object",
      "properties": {
        "shape": { "type": "string" },
        "first": { "$ref": "#/properties/shape" }
      }
    }
  }
}`)
	requireCarried(t, v)

	var first string
	for i := 0; i < 64; i++ {
		report, err := v.Validate(map[string]any{"holder": map[string]any{"first": "x"}}, nil)
		if err != nil {
			t.Fatalf("validate: %v", err)
		}
		if len(report.Findings) != 1 || report.Findings[0].FieldPath != "holder.first" {
			t.Fatalf("call %d: expected one finding, at holder.first; got %v", i, report.Findings)
		}
		if !strings.Contains(report.Findings[0].Message, `"x"`) {
			t.Fatalf("call %d: the finding does not report the failing value: %q", i, report.Findings[0].Message)
		}
		if i == 0 {
			first = report.Findings[0].Message
		} else if report.Findings[0].Message != first {
			t.Fatalf("call %d reported differently\n first: %s\n  this: %s", i, first, report.Findings[0].Message)
		}
	}
}

// TestLeftoverItemsBesideAnItemsSchemaBehindAPointerIsEnforced pins that
// unevaluatedItems written beside an element schema reached through a pointer
// into a declared property is neither dropped nor applied with the element set
// computed too small: an element the element schema accepts is not reported as
// left over, and one it refuses is named at its own index.
func TestLeftoverItemsBesideAnItemsSchemaBehindAPointerIsEnforced(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		items string
	}{
		{"items", `"items":{"$ref":"#/properties/shape"}`},
		{"prefixItems", `"prefixItems":[{"$ref":"#/properties/shape"}]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := mustValidator(t, `{"type":"object","properties":{
				"shape":{"type":"string","minLength":3},
				"rows":{"type":"array",`+c.items+`,"unevaluatedItems":false}}}`)
			requireCarried(t, v)

			report, err := v.Validate(map[string]any{"rows": []any{"abc"}}, nil)
			if err != nil {
				t.Fatalf("validate: %v", err)
			}
			if len(report.Findings) != 0 {
				t.Errorf("an element the element schema accepts was refused: %v", report.Findings)
			}

			report, err = v.Validate(map[string]any{"rows": []any{"x"}}, nil)
			if err != nil {
				t.Fatalf("validate: %v", err)
			}
			if len(report.Findings) != 1 || report.Findings[0].FieldPath != "rows[0]" {
				t.Errorf("expected one finding at rows[0], got %v", report.Findings)
			}
		})
	}
}

// TestEverySubtreeOnceCheckedWholeNamesEachFailureOnEveryCall pins that a value
// failing in more than one place inside a subtree the schema library once
// checked in one call is reported at every one of those places, the same
// report on every call: a position reached through a pointer into a declared
// property, whether the pointer sits at the position or below it; the else:
// branch of a node carrying a when: predicate once the predicate is false, and
// its then: branch while it holds; the closed form inside such a position,
// whose refused keys the library names together in the order it meets them;
// a pillar built under its property that holds a pointer of its own, failing
// outside the pointer and through it; a position whose path runs through a
// property name containing a dot; the definition a reference beside a
// constraint of its own names; a definition met again inside its own
// expansion, one and two levels down; and the triggers of one position's
// dependentRequired.
//
// A library call stops at the first failure it meets and reaches it by
// iterating maps, so a call over such a subtree names one of its failures, a
// different one from call to call.
func TestEverySubtreeOnceCheckedWholeNamesEachFailureOnEveryCall(t *testing.T) {
	t.Parallel()

	const pillar = `primary:
  resources:
    requests:
      cpu: { type: string, minLength: 3 }
      memory: { type: string, minLength: 3 }
secondary:
  resources: { $ref: "#/properties/primary/properties/resources" }
name: { type: string, minLength: 3 }
tag: { type: string, minLength: 3 }
`
	const dottedPillar = `shape: { type: string, minLength: 3 }
labels:
  properties:
    app.kubernetes.io/name: { $ref: "#/properties/shape" }
`
	const recursiveNode = `{"$ref":"#/$defs/Node","$defs":{"Node":{"type":"object","properties":{
		"name":{"type":"string","minLength":3},"tag":{"type":"string","minLength":3},"child":{"$ref":"#/$defs/Node"}}}}}`
	underValues := func(source string) func(t *testing.T) Validator {
		return func(t *testing.T) Validator {
			v, err := NewUnderProperty("values", compilePillar(t, source), nil)
			if err != nil {
				t.Fatalf("NewUnderProperty: %v", err)
			}
			return v
		}
	}
	fromJSON := func(schema string) func(t *testing.T) Validator {
		return func(t *testing.T) Validator { return mustValidator(t, schema) }
	}

	cases := []struct {
		name     string
		build    func(t *testing.T) Validator
		document func() map[string]any
		want     []string
	}{
		{
			name: "a pointer at the position naming an object",
			build: fromJSON(`{"type":"object","properties":{
				"pair":{"type":"object","properties":{"x":{"type":"string","minLength":3},"y":{"type":"string","minLength":3}}},
				"first":{"$ref":"#/properties/pair"}}}`),
			document: func() map[string]any { return map[string]any{"first": map[string]any{"x": "a", "y": "b"}} },
			want:     []string{"first.x", "first.y"},
		},
		{
			name: "pointers below the position",
			build: fromJSON(`{"type":"object","properties":{
				"shape":{"type":"string","minLength":3},
				"holder":{"type":"object","properties":{"x":{"$ref":"#/properties/shape"},"y":{"$ref":"#/properties/shape"}}}}}`),
			document: func() map[string]any { return map[string]any{"holder": map[string]any{"x": "a", "y": "b"}} },
			want:     []string{"holder.x", "holder.y"},
		},
		{
			name: "the else: branch of a when-gated node",
			build: fromJSON(`{"type":"object","properties":{
				"on":{"type":"boolean"},
				"gated":{"type":"object","x-aggrega-when":"{{ eq $.on true }}","if":true,"then":{},
					"else":{"type":"object","properties":{"x":{"type":"string","minLength":3},"y":{"type":"string","minLength":3}}}}}}`),
			document: func() map[string]any {
				return map[string]any{"on": false, "gated": map[string]any{"x": "a", "y": "b"}}
			},
			want: []string{"gated.x", "gated.y"},
		},
		{
			name: "the then: branch of a when-gated node",
			build: fromJSON(`{"type":"object","properties":{
				"on":{"type":"boolean"},
				"gated":{"type":"object","x-aggrega-when":"{{ eq $.on true }}","if":true,
					"then":{"type":"object","properties":{"x":{"type":"string","minLength":3},"y":{"type":"string","minLength":3}}}}}}`),
			document: func() map[string]any {
				return map[string]any{"on": true, "gated": map[string]any{"x": "a", "y": "b"}}
			},
			want: []string{"gated.x", "gated.y"},
		},
		{
			name: "the closed form inside a position behind a pointer",
			build: fromJSON(`{"type":"object","properties":{
				"shape":{"type":"object","properties":{"a":{}},"additionalProperties":false},
				"first":{"$ref":"#/properties/shape"}}}`),
			document: func() map[string]any {
				return map[string]any{"first": map[string]any{"x": 1, "y": 2, "z": 3, "w": 4}}
			},
			want: []string{"first.w", "first.x", "first.y", "first.z"},
		},
		{
			name:     "a pillar holding a pointer, failing outside it",
			build:    underValues(pillar),
			document: func() map[string]any { return map[string]any{"values": map[string]any{"name": "a", "tag": "b"}} },
			want:     []string{"values.name", "values.tag"},
		},
		{
			name:  "a pillar holding a pointer, failing through it",
			build: underValues(pillar),
			document: func() map[string]any {
				return map[string]any{"values": map[string]any{"secondary": map[string]any{"resources": map[string]any{
					"requests": map[string]any{"cpu": "a", "memory": "b"}}}}}
			},
			want: []string{"values.secondary.resources.requests.cpu", "values.secondary.resources.requests.memory"},
		},
		{
			name: "a position below a property name containing a dot",
			build: fromJSON(`{"type":"object","properties":{
				"shape":{"type":"string","minLength":3},
				"app.kubernetes.io":{"type":"object","properties":{"first":{"$ref":"#/properties/shape"}}}}}`),
			document: func() map[string]any { return map[string]any{"app.kubernetes.io": map[string]any{"first": "a"}} },
			want:     []string{"app.kubernetes.io.first"},
		},
		{
			name: "the definition a reference beside a constraint of its own names",
			build: fromJSON(`{"type":"object","properties":{
				"p":{"$ref":"#/$defs/Pair","type":"object"}},
				"$defs":{"Pair":{"type":"object","properties":{"x":{"type":"string","minLength":3},"y":{"type":"string","minLength":3}}}}}`),
			document: func() map[string]any { return map[string]any{"p": map[string]any{"x": "a", "y": "b"}} },
			want:     []string{"p.x", "p.y"},
		},
		{
			name:  "a definition met again inside its own expansion",
			build: fromJSON(recursiveNode),
			document: func() map[string]any {
				return map[string]any{"name": "okay", "tag": "okay", "child": map[string]any{"name": "a", "tag": "b"}}
			},
			want: []string{"child.name", "child.tag"},
		},
		{
			name:  "a definition met again two levels down",
			build: fromJSON(recursiveNode),
			document: func() map[string]any {
				return map[string]any{"name": "okay", "child": map[string]any{"name": "okay",
					"child": map[string]any{"name": "a", "tag": "b"}}}
			},
			want: []string{"child.child.name", "child.child.tag"},
		},
		{
			name:     "two dependentRequired triggers at one position",
			build:    fromJSON(`{"type":"object","dependentRequired":{"a":["x"],"b":["y"]}}`),
			document: func() map[string]any { return map[string]any{"a": 1, "b": 2} },
			want:     []string{"", ""},
		},
		{
			name:  "a pillar position named with a dot",
			build: underValues(dottedPillar),
			document: func() map[string]any {
				return map[string]any{"values": map[string]any{"labels": map[string]any{"app.kubernetes.io/name": "a"}}}
			},
			want: []string{"values.labels.app.kubernetes.io/name"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			v := c.build(t)
			rendered := requireStableAcrossPasses(t, v, c.document, 64)
			var paths []string
			if rendered != "" {
				for _, line := range strings.Split(strings.TrimSuffix(rendered, "\n"), "\n") {
					paths = append(paths, strings.SplitN(line, "\t", 2)[0])
				}
			}
			if strings.Join(paths, ",") != strings.Join(c.want, ",") {
				t.Fatalf("named %v, want %v:\n%s", paths, c.want, rendered)
			}
		})
	}
}

// TestCarryingKeepsTheLibraryVerdict holds the reading of references carrying
// relies on to the schema library's own: for documents reaching a schema
// through every kind of reference the library resolves — a pointer into a
// declared property, a pointer into a definition's insides, an anchor, the
// document itself, the draft-07 definitions block, a resource embedded under an
// identifier of its own, and a dynamic reference in a document of one resource —
// the validator accepts exactly the instances the library accepts against the
// document as authored, and leaves that document as it was.
func TestCarryingKeepsTheLibraryVerdict(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		schema    string
		instances []any
	}{
		{
			name: "a pointer into a declared property",
			schema: `{"type":"object","properties":{"shape":{"type":"object","required":["n"],"properties":{"n":{"type":"integer","minimum":2}}},
				"first":{"$ref":"#/properties/shape"}}}`,
			instances: []any{
				map[string]any{"first": map[string]any{"n": 3.0}},
				map[string]any{"first": map[string]any{"n": 1.0}},
				map[string]any{"first": map[string]any{}},
				map[string]any{"first": "text"},
			},
		},
		{
			name: "a pointer into the inside of a definition",
			schema: `{"type":"object","$defs":{"A":{"type":"object","properties":{"inner":{"type":"string","pattern":"^[a-z]+$"}}}},
				"properties":{"a":{"$ref":"#/$defs/A"},"b":{"$ref":"#/$defs/A/properties/inner"}}}`,
			instances: []any{
				map[string]any{"a": map[string]any{"inner": "ok"}, "b": "ok"},
				map[string]any{"b": "NOT"},
				map[string]any{"a": map[string]any{"inner": "NOT"}},
			},
		},
		{
			name: "an anchor",
			schema: `{"type":"object","properties":{"pair":{"$anchor":"P","type":"object","properties":{"x":{"type":"string","minLength":3}}},
				"first":{"$ref":"#P"}}}`,
			instances: []any{
				map[string]any{"first": map[string]any{"x": "abc"}},
				map[string]any{"first": map[string]any{"x": "a"}},
			},
		},
		{
			name:   "the document itself",
			schema: `{"type":"object","properties":{"name":{"type":"string","minLength":3},"child":{"$ref":"#"}}}`,
			instances: []any{
				map[string]any{"name": "abc", "child": map[string]any{"name": "def", "child": map[string]any{}}},
				map[string]any{"child": map[string]any{"child": map[string]any{"name": "a"}}},
			},
		},
		{
			name: "the draft-07 definitions block",
			schema: `{"type":"object",
				"definitions":{"N":{"type":"integer","maximum":5}},"properties":{"n":{"$ref":"#/definitions/N"}}}`,
			instances: []any{
				map[string]any{"n": 4.0},
				map[string]any{"n": 6.0},
			},
		},
		{
			name: "a resource embedded under an identifier of its own",
			schema: `{"$id":"https://example.test/root.json","type":"object",
				"$defs":{"A":{"type":"object","properties":{"b":{"type":"string"}}}},
				"properties":{
					"r":{"$id":"https://example.test/r.json","type":"object",
						"$defs":{"A":{"type":"object","properties":{"s":{"type":"string"},"b":{"$ref":"#/properties/s"}}}},
						"properties":{"s":{"type":"string","minLength":3},"a":{"$ref":"#/$defs/A"}}},
					"t":{"$ref":"r.json#/properties/s"},
					"u":{"$ref":"https://example.test/root.json#/$defs/A"}}}`,
			instances: []any{
				map[string]any{"r": map[string]any{"a": map[string]any{"b": "abc"}}, "t": "abc", "u": map[string]any{"b": "x"}},
				map[string]any{"r": map[string]any{"a": map[string]any{"b": "x"}}},
				map[string]any{"t": "x"},
				map[string]any{"u": map[string]any{"b": 1.0}},
			},
		},
		{
			name: "an anchor declared twice by one schema written out twice",
			schema: `{"type":"object","$defs":{"P":{"$anchor":"P","type":"string","minLength":3}},
				"properties":{"x":{"type":"object","$defs":{"P":{"$anchor":"P","type":"string","minLength":3}},
					"properties":{"y":{"$ref":"#P"}}}}}`,
			instances: []any{
				map[string]any{"x": map[string]any{"y": "abc"}},
				map[string]any{"x": map[string]any{"y": "a"}},
			},
		},
		{
			name: "a dynamic reference in a document of one resource",
			schema: `{"type":"object","$defs":{"N":{"$dynamicAnchor":"n","type":"string","minLength":3}},
				"properties":{"d":{"$dynamicRef":"#n"}}}`,
			instances: []any{
				map[string]any{"d": "abc"},
				map[string]any{"d": "a"},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var authored jsonschema.Schema
			if err := json.Unmarshal([]byte(c.schema), &authored); err != nil {
				t.Fatalf("decode: %v", err)
			}
			before, err := json.Marshal(&authored)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			v, err := New(&authored)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			requireCarried(t, v)
			after, err := json.Marshal(&authored)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if string(before) != string(after) {
				t.Fatalf("the caller's schema was altered\nbefore: %s\n after: %s", before, after)
			}

			var reference jsonschema.Schema
			if err := json.Unmarshal([]byte(c.schema), &reference); err != nil {
				t.Fatalf("decode: %v", err)
			}
			library, err := reference.Resolve(nil)
			if err != nil {
				t.Fatalf("the library does not resolve the case: %v", err)
			}
			for _, instance := range c.instances {
				libraryAccepts := library.Validate(instance) == nil
				report, err := v.Validate(instance, nil)
				if err != nil {
					t.Fatalf("validate %v: %v", instance, err)
				}
				if accepts := len(report.Findings) == 0; accepts != libraryAccepts {
					t.Errorf("instance %v: the validator accepts=%v, the library accepts=%v (findings: %v)",
						instance, accepts, libraryAccepts, report.Findings)
				}
			}
		})
	}
}

// TestAResourceEmbeddedUnderItsOwnIdentifierReadsItsOwnDefinitions pins that a
// reference inside a resource the document embeds under an identifier of its
// own names that resource's definitions and properties, not the root's or a
// definition's own: a pointer into the resource's properties, written inside
// one of its definitions that declares a property of the same name, names the
// resource's, both where the root declares a definition of the same name as the
// resource's — which a reading from the root would judge the value against —
// and where it declares none, which such a reading would find nothing for and
// check the value against nothing. A value the resource's property refuses is
// refused, at its own path.
func TestAResourceEmbeddedUnderItsOwnIdentifierReadsItsOwnDefinitions(t *testing.T) {
	t.Parallel()

	const resource = `"r":{"$id":"https://example.test/r.json","type":"object",
		"$defs":{"A":{"type":"object","properties":{"s":{"type":"string"},"b":{"$ref":"#/properties/s"}}}},
		"properties":{"s":{"type":"string","minLength":3},"a":{"$ref":"#/$defs/A"}}}`
	cases := []struct {
		name string
		root string
	}{
		{"the root declares a definition of the same name", `"A":{"type":"object","properties":{"b":{"type":"string"}}}`},
		{"the root declares none of that name", `"Other":{"type":"object","properties":{"c":{"type":"string"}}}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			v := mustValidator(t, `{"type":"object","$defs":{`+c.root+`},"properties":{`+resource+`}}`)
			rendered := requireStableAcrossPasses(t, v, func() map[string]any {
				return map[string]any{"r": map[string]any{"a": map[string]any{"b": "x"}}}
			}, 8)
			if !strings.HasPrefix(rendered, "r.a.b\t") || strings.Count(rendered, "\n") != 1 {
				t.Fatalf("expected one finding, at r.a.b; got:\n%s", rendered)
			}
		})
	}
}

// TestADynamicReferenceBesideAnEmbeddedResourceIsRefused pins that a schema the
// walk cannot check faithfully is refused when the validator is built, naming
// the dynamic reference's position and keyword, rather than checked against a
// reading that differs from the document's. A dynamic reference resolves against the
// resources the evaluation has entered, outermost first, and the walk starts an
// evaluation at every position it checks, so in a document that embeds a
// resource under an identifier of its own the reference may name a different
// schema there than the document does.
func TestADynamicReferenceBesideAnEmbeddedResourceIsRefused(t *testing.T) {
	t.Parallel()

	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(`{"$id":"https://example.test/root.json","type":"object",
		"$defs":{"rootN":{"$dynamicAnchor":"n","type":"string","minLength":5}},
		"properties":{"r":{"$id":"https://example.test/r.json","type":"object",
			"$defs":{"rN":{"$dynamicAnchor":"n","type":"string","minLength":1}},
			"properties":{"s":{"type":"string"},
				"p":{"type":"object","properties":{"q":{"$ref":"#/properties/s"},"d":{"$dynamicRef":"#n"}}}}}}}`), &s); err != nil {
		t.Fatalf("decode: %v", err)
	}
	_, err := New(&s)
	if err == nil {
		t.Fatal("a schema whose dynamic reference the walk cannot resolve as the document does was accepted")
	}
	if !errors.Is(err, ErrSchemaResolve()) {
		t.Fatalf("refused with %v, want the schema-resolution condition", err)
	}
	var refusal *AdapterError
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal is not an adapter error: %T %v", err, err)
	}
	if refusal.Path != "r.p.d" || refusal.Keyword != "$dynamicRef" {
		t.Errorf("the refusal names %q under %q, want the dynamic reference at r.p.d under %q",
			refusal.Path, refusal.Keyword, "$dynamicRef")
	}
}

// TestAReferenceToAnAnchorTwoSchemasDeclareIsRefused pins that a reference
// naming an anchor two different schemas of one resource declare refuses the
// schema when the validator is built, naming the reference's position: the
// library keeps one of the two by an order of its own, so which schema the
// reference names is not the document's to say.
func TestAReferenceToAnAnchorTwoSchemasDeclareIsRefused(t *testing.T) {
	t.Parallel()

	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(`{"type":"object","properties":{
		"a":{"$anchor":"X","type":"string"},
		"b":{"$anchor":"X","type":"integer"},
		"c":{"$ref":"#X"}}}`), &s); err != nil {
		t.Fatalf("decode: %v", err)
	}
	_, err := New(&s)
	if err == nil {
		t.Fatal("a reference naming an anchor two different schemas declare was accepted")
	}
	if !errors.Is(err, ErrSchemaResolve()) {
		t.Fatalf("refused with %v, want the schema-resolution condition", err)
	}
	var refusal *AdapterError
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal is not an adapter error: %T %v", err, err)
	}
	if refusal.Path != "c" || refusal.Keyword != "$ref" {
		t.Errorf("the refusal names %q under %q, want the reference at c under %q", refusal.Path, refusal.Keyword, "$ref")
	}
}

// TestADocumentInAnotherDialectIsRefused pins that a document whose root
// declares a dialect other than JSON Schema 2020-12 is refused when the
// validator is built, naming the keyword at the root, rather than checked
// position by position as 2020-12: a draft-07 document's dependencies, which
// the library enforces against the whole document, would otherwise be checked
// by nothing below the root.
func TestADocumentInAnotherDialectIsRefused(t *testing.T) {
	t.Parallel()
	const body = `"type":"object","properties":{"cfg":{"type":"object","dependencies":{"a":["b"]}}}}`

	for _, dialect := range []string{
		"http://json-schema.org/draft-07/schema#",
		"https://json-schema.org/draft-07/schema#",
		"http://json-schema.org/draft-04/schema#",
		"https://json-schema.org/draft/2020-12/schema#",
	} {
		var authored jsonschema.Schema
		if err := json.Unmarshal([]byte(`{"$schema":"`+dialect+`",`+body), &authored); err != nil {
			t.Fatalf("%s: decode: %v", dialect, err)
		}
		_, err := New(&authored)
		if !errors.Is(err, ErrSchemaResolve()) {
			t.Fatalf("%s: New = %v, want the refusal of a schema that cannot be checked", dialect, err)
		}
		var refusal *AdapterError
		if !errors.As(err, &refusal) {
			t.Fatalf("%s: the refusal is not an *AdapterError: %v", dialect, err)
		}
		if refusal.Path != "" || refusal.Keyword != "$schema" {
			t.Errorf("%s: the refusal names %q under %q, want the root under %q", dialect, refusal.Path, refusal.Keyword, "$schema")
		}
	}

	for _, accepted := range []string{`{`, `{"$schema":"https://json-schema.org/draft/2020-12/schema",`} {
		var authored jsonschema.Schema
		if err := json.Unmarshal([]byte(accepted+body), &authored); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if _, err := New(&authored); err != nil {
			t.Errorf("%s...: New: %v, want a 2020-12 document accepted", accepted, err)
		}
	}
}

// TestEveryPositionIsJudgedByTheRootsDialect pins that a dialect written below
// the root changes nothing about how the position holding it is checked: the
// library reads a document's dialect off its root alone, and the validator,
// standing that position up on its own, accepts exactly the instances the
// library accepts against the whole document. A property merely named $schema
// is a property like any other.
func TestEveryPositionIsJudgedByTheRootsDialect(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name     string
		schema   string
		instance any
	}{
		{
			name:     "draft-07 below the root, beside dependencies",
			schema:   `{"type":"object","properties":{"cfg":{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","dependencies":{"a":["b"]}}}}`,
			instance: map[string]any{"cfg": map[string]any{"a": 1.0}},
		},
		{
			name:     "a dialect the library cannot validate, below the root",
			schema:   `{"type":"object","properties":{"cfg":{"$schema":"http://json-schema.org/draft-04/schema#","type":"object"}}}`,
			instance: map[string]any{"cfg": map[string]any{"a": 1.0}},
		},
		{
			name:     "draft-07 below the root, beside a type the value breaks",
			schema:   `{"type":"object","properties":{"cfg":{"$schema":"http://json-schema.org/draft-07/schema#","type":"object"}}}`,
			instance: map[string]any{"cfg": "text"},
		},
		{
			name:     "a property named $schema",
			schema:   `{"type":"object","properties":{"$schema":{"enum":["a"]}}}`,
			instance: map[string]any{"$schema": "b"},
		},
	} {
		var reference jsonschema.Schema
		if err := json.Unmarshal([]byte(c.schema), &reference); err != nil {
			t.Fatalf("%s: decode: %v", c.name, err)
		}
		library, err := reference.Resolve(nil)
		if err != nil {
			t.Fatalf("%s: the library does not resolve the case: %v", c.name, err)
		}
		var authored jsonschema.Schema
		if err := json.Unmarshal([]byte(c.schema), &authored); err != nil {
			t.Fatalf("%s: decode: %v", c.name, err)
		}
		v, err := New(&authored)
		if err != nil {
			t.Fatalf("%s: New: %v", c.name, err)
		}
		report, err := v.Validate(c.instance, nil)
		if err != nil {
			t.Fatalf("%s: Validate: %v", c.name, err)
		}
		libraryAccepts := library.Validate(c.instance) == nil
		if accepts := len(report.Findings) == 0; accepts != libraryAccepts {
			t.Errorf("%s: the validator accepts=%v, the library accepts=%v (findings: %v)",
				c.name, accepts, libraryAccepts, report.Findings)
		}
	}
}
