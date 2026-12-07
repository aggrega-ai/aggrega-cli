// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"encoding/json"
	"strings"
	"testing"

	libschema "github.com/google/jsonschema-go/jsonschema"
)

const anyOfDescribedSchema = `{
	"type": "object",
	"properties": {
		"uses": {
			"description": "Lists targets, or names each\n   connection under an alias.",
			"anyOf": [
				{ "type": "array", "items": { "type": "string" } },
				{ "type": "object", "additionalProperties": { "type": "string" } }
			]
		}
	}
}`

// TestAnyOfFailureQuotesTheSchemaDescription pins that an anyOf node's own
// description closes the no-match finding, once, at the node's path, and that
// a node without one keeps the bare message.
func TestAnyOfFailureQuotesTheSchemaDescription(t *testing.T) {
	t.Parallel()
	const sentence = "Lists targets, or names each connection under an alias"

	t.Run("described node quotes it once at its path", func(t *testing.T) {
		t.Parallel()
		v := buildValidator(t, anyOfDescribedSchema)
		rpt, _ := v.Validate(map[string]any{"uses": 7}, nil)
		var found *Finding
		for i := range rpt.Findings {
			if rpt.Findings[i].Keyword == "anyOf" {
				found = &rpt.Findings[i]
			}
		}
		if found == nil {
			t.Fatalf("no anyOf finding: %v", rpt.Findings)
		}
		if found.FieldPath != "uses" {
			t.Errorf("FieldPath = %q, want uses", found.FieldPath)
		}
		if n := strings.Count(found.Message, sentence); n != 1 {
			t.Errorf("description appears %d times, want 1: %s", n, found.Message)
		}
	})

	t.Run("a matching branch yields no finding", func(t *testing.T) {
		t.Parallel()
		v := buildValidator(t, anyOfDescribedSchema)
		rpt, _ := v.Validate(map[string]any{"uses": []any{"a"}}, nil)
		if len(rpt.Findings) != 0 {
			t.Errorf("findings = %v, want none", rpt.Findings)
		}
	})

	t.Run("an undescribed node keeps today's text", func(t *testing.T) {
		t.Parallel()
		message := func(schema string) string {
			rpt, _ := buildValidator(t, schema).Validate([]any{}, nil)
			if len(rpt.Findings) != 1 {
				t.Fatalf("findings = %v, want one", rpt.Findings)
			}
			return rpt.Findings[0].Message
		}
		bare := message(`{ "anyOf": [ { "type": "string" }, { "type": "integer" } ] }`)
		if !strings.HasPrefix(bare, "no anyOf branch matched: branch[0]: ") || strings.HasSuffix(bare, ".") {
			t.Errorf("undescribed message = %q", bare)
		}
		described := message(`{ "description": "Say which.", "anyOf": [ { "type": "string" }, { "type": "integer" } ] }`)
		if described != bare+". Say which" {
			t.Errorf("described message = %q, want the bare text then the description", described)
		}
	})

	// What prints a finding closes its sentence, often with a period of its own
	// before what it adds, so the message ends without one: a description's
	// closing period is left off rather than printed twice.
	t.Run("a description's closing period is left to what prints the finding", func(t *testing.T) {
		t.Parallel()
		rpt, _ := buildValidator(t, `{ "description": "Say which.", "anyOf": [ { "type": "string" }, { "type": "integer" } ] }`).Validate([]any{}, nil)
		if len(rpt.Findings) != 1 {
			t.Fatalf("findings = %v, want one", rpt.Findings)
		}
		if message := rpt.Findings[0].Message; !strings.HasSuffix(message, ". Say which") {
			t.Errorf("message = %q, want it to end with the description and no period after it", message)
		}
	})

	t.Run("a branch-level anyOf quotes its own description", func(t *testing.T) {
		t.Parallel()
		v := buildValidator(t, `{
			"type": "object",
			"additionalProperties": {
				"description": "Pick a string or a number.",
				"anyOf": [ { "type": "string" }, { "type": "number" } ]
			}
		}`)
		rpt, _ := v.Validate(map[string]any{"k": []any{}}, nil)
		if !findingsContain(rpt, "anyOf", "Pick a string or a number") {
			t.Errorf("expected the node description in the finding; got %v", rpt.Findings)
		}
	})
}

// TestAnyOfDescriptionThatIsNotAStringDoesNotPanic pins that a schema whose
// anyOf node carries a non-string description is refused or ignored, never a
// panic.
func TestAnyOfDescriptionThatIsNotAStringDoesNotPanic(t *testing.T) {
	t.Parallel()
	schema := &libschema.Schema{}
	if err := json.Unmarshal([]byte(`{"description": 5, "anyOf": [ {"type": "string"}, {"type": "integer"} ]}`), schema); err != nil {
		return // refused at load: nothing reaches the walker
	}
	v, err := New(schema)
	if err != nil {
		return
	}
	rpt, _ := v.Validate([]any{}, nil)
	if rpt == nil {
		t.Fatal("nil report")
	}
}
