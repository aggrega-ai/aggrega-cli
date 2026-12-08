// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"strings"
	"testing"
)

// TestValidate_PredicateComparesNumbersByValue pins that a validate: predicate
// comparing the field's number with a number written in the template runs and
// answers by value, whichever kind (whole or decimal) carries either side.
func TestValidate_PredicateComparesNumbersByValue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		fieldType string
		predicate string
		pass      float64
		fail      float64
	}{
		{"lt against an integer literal", "integer", "{{ lt . 10 }}", 3, 12},
		{"ne against an integer literal", "integer", "{{ ne . 22 }}", 80, 22},
		{"eq against an integer literal", "integer", "{{ eq . 5 }}", 5, 6},
		{"lt against a decimal literal", "number", "{{ lt . 10.5 }}", 3.25, 10.5},
		{"ne against a decimal literal", "number", "{{ ne . 2.5 }}", 3, 2.5},
		{"eq an integer literal against a decimal value", "number", "{{ eq . 3 }}", 3.0, 3.5},
		{"a decimal literal against a whole value", "integer", "{{ lt . 10.5 }}", 3, 11},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			v, err := New(mustCompileAndConvert(t, `
n:
  type: `+tc.fieldType+`
  validate: '`+tc.predicate+`'
  validateMessage: "n is out of range"
`))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			rpt, err := v.Validate(map[string]any{"n": tc.pass}, nil)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if len(rpt.Findings) != 0 {
				t.Errorf("the passing value must raise no finding; got %v", rpt.Findings)
			}
			rpt, err = v.Validate(map[string]any{"n": tc.fail}, nil)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			got := findingsWith(rpt, "n", "x-aggrega-validate")
			if len(rpt.Findings) != 1 || len(got) != 1 || got[0].Message != "n is out of range" {
				t.Errorf("the failing value must raise exactly the validateMessage; got %v", rpt.Findings)
			}
		})
	}
}

// TestValidate_WhenComparesASiblingNumberToAnIntegerLiteral pins that a when:
// predicate comparing a sibling number with a whole-number literal gates what
// it guards.
func TestValidate_WhenComparesASiblingNumberToAnIntegerLiteral(t *testing.T) {
	t.Parallel()
	v, err := New(mustCompileAndConvert(t, `
port: { type: integer }
tls:
  when: '{{ lt $.port 1024 }}'
  then:
    cert: { type: string, required: true }
`))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rpt, err := v.Validate(map[string]any{"port": float64(443), "tls": map[string]any{}}, nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) != 1 || len(findingsWith(rpt, "tls.cert", "required")) != 1 {
		t.Errorf("a true when: must require the gated field and say nothing else; got %v", rpt.Findings)
	}
	rpt, err = v.Validate(map[string]any{"port": float64(8080), "tls": map[string]any{}}, nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) != 0 {
		t.Errorf("a false when: must gate nothing; got %v", rpt.Findings)
	}
}

// TestValidate_PredicateRefusesANumberComparedWithText pins that a number is
// never compared with text in a predicate: the comparison is a predicate
// finding naming both kinds.
func TestValidate_PredicateRefusesANumberComparedWithText(t *testing.T) {
	t.Parallel()
	v, err := New(mustCompileAndConvert(t, `
n:
  type: integer
  validate: '{{ eq . "3" }}'
  validateMessage: "n must be 3"
`))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rpt, err := v.Validate(map[string]any{"n": float64(3)}, nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	got := findingsWith(rpt, "n", "x-aggrega-validate")
	if len(rpt.Findings) != 1 || len(got) != 1 {
		t.Fatalf("want exactly one predicate finding at n; got %v", rpt.Findings)
	}
	msg := got[0].Message
	if !strings.HasPrefix(msg, notEvaluatedPrefix) || !strings.Contains(msg, "cannot compare a number with text") {
		t.Errorf("the finding must say the predicate could not run, naming a number and text; got %q", msg)
	}
}
