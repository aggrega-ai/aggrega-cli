// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestPillarConformance_PredicateThatCannotRunKeepsTheTypeRefusal pins the
// language reference's own validate: example against a number. The predicate
// reads its value as text and cannot run on a number, so the pillar is refused
// twice at the field: once for the value's type and once for the predicate that
// could not be evaluated on it. Neither refusal hides the other, and the
// pillar never passes for want of a verdict.
func TestPillarConformance_PredicateThatCannotRunKeepsTheTypeRefusal(t *testing.T) {
	t.Parallel()
	const schema = `values:
  db_size:
    type: string
    pattern: "^[1-9][0-9]*(Mi|Gi|Ti)$"
    validate: '{{ regexFind "^[0-9]+" . | atoi | lt 100 }}'
    validateMessage: "db_size must exceed 100 in its declared unit"
`
	values := types.OrderedMap[any]{}
	values.Set("db_size", 50)

	errs := ValidatePillarConformance(compileTestSchema(t, schema), "values", values, nil,
		"Aggregate demo", `.spec.components["db"]`, "the Component schema")

	const field = `.spec.components["db"].values.db_size`
	var typed, predicate []string
	for _, e := range errs {
		if e.Field != field {
			t.Errorf("a finding away from db_size: %s: %s", e.Field, e.Message)
			continue
		}
		switch {
		case strings.HasSuffix(e.Message, "(validation)"):
			typed = append(typed, e.Message)
		case strings.HasSuffix(e.Message, "(x-aggrega-validate)"):
			predicate = append(predicate, e.Message)
		default:
			t.Errorf("an unexpected finding at db_size: %s", e.Message)
		}
	}
	if len(typed) != 1 || !strings.Contains(typed[0], `want "string"`) {
		t.Errorf("want the type refusal at db_size; got %q", typed)
	}
	if len(predicate) != 1 ||
		!strings.Contains(predicate[0], "the predicate could not be evaluated on this value: ") ||
		!strings.Contains(predicate[0], "expected string") {
		t.Errorf("want a finding saying the predicate could not run on the value, and why; got %q", predicate)
	}
}
