// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	libschema "github.com/google/jsonschema-go/jsonschema"
)

// TestUnmodelledUnevaluatedKeywordRefusesTheSchema pins that a leftover-value
// keyword the walk cannot model is never dropped without a word.
//
// Each schema below declares unevaluatedProperties or unevaluatedItems where
// part of what it counts as already evaluated is out of the position's reach.
// Such a keyword is neither walked nor left in the copy of the position the
// library checks, so a validator built from the schema would accept every
// value the keyword refuses. Building one is therefore refused, through the
// condition every unbuildable schema raises, naming the keyword, the
// position's instance path and its location in the schema document, and what
// keeps the keyword from being enforced there.
//
// The refusal comes before any instance is read, so it is the same for a value
// the keyword would refuse and for one it would accept: no instance is needed
// to pin it.
func TestUnmodelledUnevaluatedKeywordRefusesTheSchema(t *testing.T) {
	cases := []struct {
		name     string
		schema   string
		keyword  string
		path     string
		location string
		beside   string
	}{
		{
			name: "unevaluatedProperties beside allOf at a declared property",
			schema: `{"type":"object","properties":{"values":{
				"type":"object",
				"allOf":[{"properties":{"a":{"type":"string"}}}],
				"unevaluatedProperties":false}}}`,
			keyword:  "unevaluatedProperties",
			path:     "values",
			location: "#/properties/values",
			beside:   "allOf",
		},
		{
			name: "unevaluatedProperties beside a reference at the root",
			schema: `{"$defs":{"Foo":{"type":"object","properties":{"name":{"type":"string"}}}},
				"$ref":"#/$defs/Foo","unevaluatedProperties":false}`,
			keyword:  "unevaluatedProperties",
			path:     "",
			location: "#",
			beside:   "$ref",
		},
		{
			name: "unevaluatedProperties beside allOf inside a combinator branch",
			schema: `{"type":"object","properties":{"spec":{"anyOf":[
				{"type":"object","properties":{"a":{"type":"string"}},
				 "allOf":[{"properties":{"b":{"type":"string"}}}],"unevaluatedProperties":false},
				{"type":"string"}]}}}`,
			keyword:  "unevaluatedProperties",
			path:     "spec",
			location: "#/properties/spec/anyOf/0",
			beside:   "allOf",
		},
		{
			name: "unevaluatedItems beside contains",
			schema: `{"type":"object","properties":{"rows":{
				"type":"array","prefixItems":[{"type":"string"}],
				"contains":{"type":"string"},"unevaluatedItems":false}}}`,
			keyword:  "unevaluatedItems",
			path:     "rows",
			location: "#/properties/rows",
			beside:   "contains",
		},
		{
			name: "unevaluatedItems beside allOf at an element position",
			schema: `{"type":"object","properties":{"rows":{"type":"array","items":{
				"type":"array","allOf":[{"prefixItems":[{"type":"string"}]}],
				"unevaluatedItems":false}}}}`,
			keyword:  "unevaluatedItems",
			path:     "rows",
			location: "#/properties/rows/items",
			beside:   "allOf",
		},
		{
			name: "unevaluatedProperties beside a reference in a branch the library would check whole",
			schema: `{"$defs":{"Foo":{"type":"object","properties":{"name":{"type":"string"}}}},
				"type":"object","properties":{"spec":{"anyOf":[
				{"$ref":"#/$defs/Foo","unevaluatedProperties":false},
				{"type":"string"}]}}}`,
			keyword:  "unevaluatedProperties",
			path:     "spec",
			location: "#/properties/spec/anyOf/0",
			beside:   "$ref",
		},
		{
			name: "unevaluatedProperties beside allOf in a reusable definition",
			schema: `{"$defs":{"Closed":{"type":"object",
				"allOf":[{"properties":{"a":{"type":"string"}}}],"unevaluatedProperties":false}},
				"type":"object","properties":{"x":{"$ref":"#/$defs/Closed"}}}`,
			keyword:  "unevaluatedProperties",
			path:     "",
			location: "#/$defs/Closed",
			beside:   "allOf",
		},
		{
			name: "a leftover schema that does not resolve at its own position",
			schema: `{"type":"object","properties":{"a":{"type":"string"}},
				"unevaluatedProperties":{"$ref":"#/properties/a"}}`,
			keyword:  "unevaluatedProperties",
			path:     "",
			location: "#",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := &libschema.Schema{}
			if err := json.Unmarshal([]byte(c.schema), schema); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}

			validator, err := New(schema)
			if err == nil {
				// Show what the built validator does with a value the keyword
				// refuses, so the failure says what the missing refusal costs.
				report, _ := validator.Validate(map[string]any{}, nil)
				t.Fatalf("the validator was built, so %s is enforced by nothing at %s; findings for an empty "+
					"document: %d", c.keyword, c.location, len(report.Findings))
			}
			if !errors.Is(err, ErrSchemaResolve()) {
				t.Fatalf("refused through another condition: %v", err)
			}
			var refusal *AdapterError
			if !errors.As(err, &refusal) {
				t.Fatalf("refusal is not an adapter error: %T %v", err, err)
			}
			if refusal.Keyword != c.keyword {
				t.Errorf("refusal names keyword %q, want %q", refusal.Keyword, c.keyword)
			}
			if refusal.Path != c.path {
				t.Errorf("refusal names path %q, want %q", refusal.Path, c.path)
			}
			if !strings.Contains(refusal.Message, " at "+c.location+" ") &&
				!strings.Contains(refusal.Message, " at "+c.location+",") {
				t.Errorf("refusal does not name the position %s: %q", c.location, refusal.Message)
			}
			if c.beside != "" && !strings.Contains(refusal.Message, "beside "+strconv.Quote(c.beside)) {
				t.Errorf("refusal does not name %q as what keeps the keyword from being enforced: %q",
					c.beside, refusal.Message)
			}
			if c.beside == "" && !strings.Contains(refusal.Message, "does not resolve") {
				t.Errorf("refusal does not say the keyword's own schema does not resolve: %q", refusal.Message)
			}
		})
	}
}

// TestAModelledOrHarmlessLeftoverKeywordIsNotRefused is the other side of the
// refusal: where the keyword is walked, or constrains nothing, the schema
// builds and a value is judged as the schema says.
//
// A keyword beside the keywords it counts is walked and keeps halting on a
// leftover key or element. A keyword written as true accepts everything, so
// nothing is lost by not modelling it beside an applicator.
func TestAModelledOrHarmlessLeftoverKeywordIsNotRefused(t *testing.T) {
	cases := []struct {
		name     string
		schema   string
		accepted string
		refused  string
		at       string
		keyword  string
	}{
		{
			name: "unevaluatedProperties beside the properties it counts",
			schema: `{"type":"object","properties":{"values":{
				"type":"object","properties":{"a":{"type":"string"}},
				"unevaluatedProperties":false}}}`,
			accepted: `{"values":{"a":"x"}}`,
			refused:  `{"values":{"a":"x","extra":1}}`,
			at:       "values.extra",
			keyword:  "unevaluatedProperties",
		},
		{
			name: "unevaluatedItems beside the element positions it counts",
			schema: `{"type":"object","properties":{"pair":{
				"type":"array","prefixItems":[{"type":"string"}],
				"unevaluatedItems":false}}}`,
			accepted: `{"pair":["a"]}`,
			refused:  `{"pair":["a","spill"]}`,
			at:       "pair[1]",
			keyword:  "unevaluatedItems",
		},
		{
			name: "unevaluatedProperties written as true beside allOf",
			schema: `{"type":"object","properties":{"values":{
				"type":"object","allOf":[{"properties":{"a":{"type":"string"}}}],
				"unevaluatedProperties":true}}}`,
			accepted: `{"values":{"a":"x","extra":1}}`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			validator := mustValidator(t, c.schema)

			var accepted map[string]any
			if err := json.Unmarshal([]byte(c.accepted), &accepted); err != nil {
				t.Fatalf("unmarshal accepted instance: %v", err)
			}
			report, err := validator.Validate(accepted, nil)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if len(report.Findings) != 0 {
				t.Errorf("a value the schema permits was refused:\n%s", renderFindings(report))
			}

			if c.refused == "" {
				return
			}
			var refused map[string]any
			if err := json.Unmarshal([]byte(c.refused), &refused); err != nil {
				t.Fatalf("unmarshal refused instance: %v", err)
			}
			report, err = validator.Validate(refused, nil)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if len(report.Findings) != 1 {
				t.Fatalf("want one finding for the leftover value, got %d:\n%s", len(report.Findings), renderFindings(report))
			}
			if got := report.Findings[0]; got.FieldPath != c.at || got.Keyword != c.keyword {
				t.Errorf("finding at %q under %q, want %q under %q:\n%s",
					got.FieldPath, got.Keyword, c.at, c.keyword, renderFindings(report))
			}
		})
	}
}
