// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	libschema "github.com/google/jsonschema-go/jsonschema"
)

// unplacedSentence is the clause every refusal of a predicate the walk cannot
// place carries.
const unplacedSentence = "would apply to no position the validator can place"

// TestNewRefusesAPredicateItCannotPlace pins that a when: or validate:
// predicate reached under a keyword applying its schema to array elements or to
// entries matched by key, written there or brought there by a reference, refuses
// the schema when the validator is built. The refusal names the predicate's
// location in the schema document and the keyword it sits under, so a predicate
// is never accepted and then checked against nothing, or against the whole
// array or map in place of each element or entry.
func TestNewRefusesAPredicateItCannotPlace(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		schema      string
		wantKeyword string
		wantPath    string
		wantPointer string
		wantUnder   string
	}{
		{
			name: "validate: on each element of a list",
			schema: `{"type": "object", "properties": {"hosts": {"type": "array",
				"items": {"type": "string", "x-aggrega-validate": "{{ regexMatch \"^[a-z.]+$\" . }}"}}}}`,
			wantKeyword: "x-aggrega-validate", wantPath: "hosts",
			wantPointer: "#/properties/hosts/items", wantUnder: `"items"`,
		},
		{
			name: "validate: on each entry of an open map",
			schema: `{"type": "object", "properties": {"labels": {"type": "object",
				"additionalProperties": {"type": "string", "x-aggrega-validate": "{{ regexMatch \"^[a-z]+$\" . }}"}}}}`,
			wantKeyword: "x-aggrega-validate", wantPath: "labels",
			wantPointer: "#/properties/labels/additionalProperties", wantUnder: `"additionalProperties"`,
		},
		{
			name: "when: inside each entry a key pattern matches",
			schema: `{"type": "object", "properties": {"listeners": {"type": "object",
				"patternProperties": {"^l": {"type": "object", "properties": {
					"secure": {"type": "boolean"},
					"cert": {"type": "string", "x-aggrega-when": "{{ .secure }}"}}}}}}}`,
			wantKeyword: "x-aggrega-when", wantPath: "listeners.cert",
			wantPointer: "#/properties/listeners/patternProperties/^l/properties/cert", wantUnder: `"patternProperties"`,
		},
		{
			name: "validate: in the definition each element references",
			schema: `{"type": "object", "properties": {"hosts": {"type": "array", "items": {"$ref": "#/$defs/Host"}}},
				"$defs": {"Host": {"type": "string", "x-aggrega-validate": "{{ regexMatch \"^[a-z.]+$\" . }}"}}}`,
			wantKeyword: "$ref", wantPath: "hosts",
			wantPointer: "#/properties/hosts/items", wantUnder: `"Host"`,
		},
		{
			name: "validate: on each element of a tuple",
			schema: `{"type": "object", "properties": {"pair": {"type": "array",
				"prefixItems": [{"type": "string"}, {"type": "string", "x-aggrega-validate": "{{ ne . \"\" }}"}]}}}`,
			wantKeyword: "x-aggrega-validate", wantPath: "pair",
			wantPointer: "#/properties/pair/prefixItems/1", wantUnder: `"prefixItems"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			schema := &libschema.Schema{}
			if err := json.Unmarshal([]byte(tc.schema), schema); err != nil {
				t.Fatalf("unmarshal schema: %v", err)
			}
			_, err := New(schema)
			if err == nil {
				t.Fatal("the schema was accepted; want it refused for a predicate no position carries")
			}
			if !errors.Is(err, ErrSchemaResolve()) {
				t.Errorf("want the construction refusal's condition; got %v", err)
			}
			var refusal *AdapterError
			if !errors.As(err, &refusal) {
				t.Fatalf("want an *AdapterError; got %T", err)
			}
			if refusal.Keyword != tc.wantKeyword || refusal.Path != tc.wantPath {
				t.Errorf("refusal names keyword %q at %q; want %q at %q", refusal.Keyword, refusal.Path, tc.wantKeyword, tc.wantPath)
			}
			for _, want := range []string{tc.wantPointer + " ", tc.wantUnder, unplacedSentence} {
				if !strings.Contains(refusal.Message, want) {
					t.Errorf("refusal does not carry %q: %q", want, refusal.Message)
				}
			}
		})
	}
}

// TestNewUnderPropertyRefusesAPredicateItCannotPlace pins the refusal through
// the one-property assembly a pillar is checked under, so the location it names
// is the pillar's own field inside the document an author's contract compiles
// to.
func TestNewUnderPropertyRefusesAPredicateItCannotPlace(t *testing.T) {
	t.Parallel()
	pillar := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"labels": map[string]any{
				"type": "object",
				"additionalProperties": map[string]any{
					"type":               "string",
					"x-aggrega-validate": `{{ regexMatch "^[a-z]+$" . }}`,
				},
			},
		},
	}
	_, err := NewUnderProperty("values", pillar, nil)
	var refusal *AdapterError
	if !errors.As(err, &refusal) || !errors.Is(err, ErrSchemaResolve()) {
		t.Fatalf("want the construction refusal; got %v", err)
	}
	if refusal.Path != "values.labels" || refusal.Keyword != "x-aggrega-validate" ||
		!strings.Contains(refusal.Message, "#/properties/values/properties/labels/additionalProperties ") {
		t.Errorf("the refusal must name values.labels and its location; got %+v", *refusal)
	}
}

// TestNewAcceptsEveryPredicateItPlaces pins the other side: a predicate on a
// declared property, one in a definition a declared property references, and a
// definition carrying no predicate referenced from a list's elements all build.
func TestNewAcceptsEveryPredicateItPlaces(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		`{"type": "object", "properties": {"name": {"type": "string", "x-aggrega-validate": "{{ ne . \"\" }}"}}}`,
		`{"type": "object", "properties": {"host": {"$ref": "#/$defs/Host"}},
			"$defs": {"Host": {"type": "string", "x-aggrega-validate": "{{ ne . \"\" }}"}}}`,
		`{"type": "object", "properties": {"hosts": {"type": "array", "items": {"$ref": "#/$defs/Host"}},
			"mode": {"type": "string", "x-aggrega-when": "{{ eq $.on true }}"}},
			"$defs": {"Host": {"type": "string", "minLength": 1}}}`,
	} {
		schema := &libschema.Schema{}
		if err := json.Unmarshal([]byte(src), schema); err != nil {
			t.Fatalf("unmarshal schema: %v", err)
		}
		if _, err := New(schema); err != nil {
			t.Errorf("a predicate the walk places must build: %v\n%s", err, src)
		}
	}
}
