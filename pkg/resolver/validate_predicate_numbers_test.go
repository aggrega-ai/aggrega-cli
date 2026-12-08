// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"strings"
	"testing"
)

// TestEvalValidatePredicate_ComparesNumbersByValue pins that a parameter's
// validate: predicate compares the value with a number written in the template
// by value, whichever form (whole or decimal) carries either side.
func TestEvalValidatePredicate_ComparesNumbersByValue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		predicate string
		value     any
		want      bool
	}{
		{"decimal value against a whole literal", "{{ lt .value 10 }}", float64(3), true},
		{"whole value against a decimal literal", "{{ lt .value 10.5 }}", 3, true},
		{"decimal value not equal a whole literal", "{{ ne .value 22 }}", float64(80), true},
		{"decimal value equal to a whole literal", "{{ ne .value 22 }}", float64(22), false},
		{"whole value above the literal", "{{ lt .value 10 }}", 12, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := evalValidatePredicate(tc.predicate, tc.value)
			if err != nil || got != tc.want {
				t.Errorf("%s on %T(%v): got (%v, %v); want (%v, nil)", tc.predicate, tc.value, tc.value, got, err, tc.want)
			}
		})
	}
}

// TestEvalValidatePredicate_RefusesANumberComparedWithText pins that a number
// is never compared with text: the predicate cannot run and says so naming both.
func TestEvalValidatePredicate_RefusesANumberComparedWithText(t *testing.T) {
	t.Parallel()
	_, err := evalValidatePredicate(`{{ eq .value "3" }}`, 3)
	if err == nil || !strings.Contains(err.Error(), "cannot compare a number with text") {
		t.Errorf("want a refusal naming a number and text; got %v", err)
	}
}
