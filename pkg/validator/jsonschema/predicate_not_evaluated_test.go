// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"strings"
	"testing"
)

// notEvaluatedPrefix opens the message of the finding a validate: predicate
// that cannot run on its value produces.
const notEvaluatedPrefix = "the predicate could not be evaluated on this value: "

// findingsWith returns the findings at path carrying keyword.
func findingsWith(rpt *Report, path, keyword string) []Finding {
	var out []Finding
	for _, f := range rpt.Findings {
		if f.FieldPath == path && f.Keyword == keyword {
			out = append(out, f)
		}
	}
	return out
}

// TestValidate_PredicateThatCannotRunKeepsEveryOtherFinding pins that a
// validate: predicate failing to run on its value is reported at the field,
// with the template's own reason, while every finding the walk gathered stays:
// the field's own type refusal and a sibling's refusal alike. Numbers reach a
// predicate as float64, so a string function handed one cannot run.
func TestValidate_PredicateThatCannotRunKeepsEveryOtherFinding(t *testing.T) {
	t.Parallel()
	v, err := New(mustCompileAndConvert(t, `
db_size:
  type: string
  pattern: "^[1-9][0-9]*(Mi|Gi|Ti)$"
  validate: '{{ regexFind "^[0-9]+" . | atoi | lt 100 }}'
  validateMessage: "db_size must exceed 100 in its declared unit"
replicas: { type: integer }
`))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rpt, err := v.Validate(map[string]any{"db_size": float64(50), "replicas": "three"}, nil)
	if err != nil {
		t.Fatalf("a predicate that cannot run must be reported as a finding, not end the validation: %v", err)
	}

	typed := findingsWith(rpt, "db_size", "validation")
	if len(typed) != 1 || !strings.Contains(typed[0].Message, `want "string"`) {
		t.Errorf("the type refusal at db_size must stay; got %v", rpt.Findings)
	}
	if len(findingsWith(rpt, "replicas", "validation")) != 1 {
		t.Errorf("the sibling's type refusal must stay; got %v", rpt.Findings)
	}
	predicate := findingsWith(rpt, "db_size", "x-aggrega-validate")
	if len(predicate) != 1 {
		t.Fatalf("want one predicate finding at db_size; got %v", rpt.Findings)
	}
	if msg := predicate[0].Message; !strings.HasPrefix(msg, notEvaluatedPrefix) ||
		!strings.Contains(msg, "expected string; got float64") {
		t.Errorf("the predicate finding must say it could not run, with the template's reason; got %q", msg)
	}
}

// TestValidate_WhenThatCannotRunKeepsWhatItGates pins that a when: predicate
// failing to run on its surrounding object is reported at the gated field and
// withdraws nothing: the requirement it gates stays, as it would were the
// predicate to hold.
func TestValidate_WhenThatCannotRunKeepsWhatItGates(t *testing.T) {
	t.Parallel()
	v, err := New(mustCompileAndConvert(t, `
port: { type: integer }
tls:
  when: '{{ eq $.port "443" }}'
  then:
    cert: { type: string, required: true }
`))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rpt, err := v.Validate(map[string]any{"port": float64(443), "tls": map[string]any{}}, nil)
	if err != nil {
		t.Fatalf("a predicate that cannot run must be reported as a finding, not end the validation: %v", err)
	}
	if len(findingsWith(rpt, "tls.cert", "required")) != 1 {
		t.Errorf("the requirement the predicate gates must stay; got %v", rpt.Findings)
	}
	gate := findingsWith(rpt, "tls", "x-aggrega-when")
	if len(gate) != 1 {
		t.Fatalf("want one predicate finding at tls; got %v", rpt.Findings)
	}
	if msg := gate[0].Message; !strings.HasPrefix(msg, "the predicate could not be evaluated on the object holding this field") ||
		!strings.Contains(msg, "cannot compare a number with text") {
		t.Errorf("the gate's finding must say it could not run, with the template's reason; got %q", msg)
	}
}

// TestValidate_PredicateReasonIsWithheldWithEveryValue pins that the reason a
// validate: predicate could not run is withheld where the validator withholds
// every value: unlike the authored validateMessage, the template's report may
// quote what the predicate read, here the key it looked up.
func TestValidate_PredicateReasonIsWithheldWithEveryValue(t *testing.T) {
	t.Parallel()
	const secret = "hunter2-PLAINTEXT"
	v, err := New(mustCompileAndConvert(t, `
token:
  type: string
  validate: '{{ index (dict "known" true) . }}'
  validateMessage: "token must be a known one"
`), WithholdEveryValue(" (withheld)"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rpt, err := v.Validate(map[string]any{"token": secret}, nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	predicate := findingsWith(rpt, "token", "x-aggrega-validate")
	if len(predicate) != 1 {
		t.Fatalf("want one predicate finding at token; got %v", rpt.Findings)
	}
	if strings.Contains(predicate[0].Message, secret) {
		t.Errorf("the predicate's reason quotes the value: %q", predicate[0].Message)
	}
}
