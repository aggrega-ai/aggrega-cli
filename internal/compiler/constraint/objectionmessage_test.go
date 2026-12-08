// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import "testing"

// The message a rule reports through.
//
// A rule's message is the rule's registered wording, then the values the check
// supplied. The wording is read off the condition the sentinel registers, which
// is what every diagnostic naming a condition does, so a rule cannot come to
// state its own wording differently from the way the rest of the compiler states
// it. A sentinel is a registered identity by type, so there is no rule without
// wording to read.

// TestAMessageReadsAsTheRulesWordingThenItsValues drives the message over the
// shapes a rule can raise.
//
// The rows are the grid rather than a sample: no detail, one bare value, several,
// one captioned, a mix, a value carrying a comma and a space, and an empty value.
// A value carrying the separator is the row that catches a renderer that joined
// without quoting, and an empty value is the row that catches one that let a value
// vanish into the separator.
func TestAMessageReadsAsTheRulesWordingThenItsValues(t *testing.T) {
	t.Parallel()

	p := newProvenance("aggregate.yaml", authoredKeySpec, authoredKeyComponents, "web")

	for _, tc := range []struct {
		name   string
		detail []DetailValue
		want   string
	}{
		{
			name: "no detail reads as the wording alone",
			want: "rule broken",
		},
		{
			name:   "one bare value",
			detail: []DetailValue{Uncaptioned(".workload")},
			want:   `rule broken (".workload")`,
		},
		{
			name:   "several bare values keep the order the rule supplied",
			detail: []DetailValue{Uncaptioned("first"), Uncaptioned("second")},
			want:   `rule broken ("first", "second")`,
		},
		{
			name:   "one captioned value reads as its caption then the value",
			detail: []DetailValue{Captioned("artifact", "policy.yaml")},
			want:   `rule broken (artifact "policy.yaml")`,
		},
		{
			name: "a bare value and a captioned one mix in one message",
			detail: []DetailValue{
				Uncaptioned(".workload"),
				Captioned("artifact", "policy.yaml"),
			},
			want: `rule broken (".workload", artifact "policy.yaml")`,
		},
		{
			name:   "a value carrying the separator stays one value",
			detail: []DetailValue{Uncaptioned("a value with spaces, and a comma"), Uncaptioned("plain")},
			want:   `rule broken ("a value with spaces, and a comma", "plain")`,
		},
		{
			name:   "an empty value stays visible",
			detail: []DetailValue{Uncaptioned(""), Captioned("socket", "")},
			want:   `rule broken ("", socket "")`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := ObjectionMessage(p.RaiseWith(errRuleBroken, tc.detail...))
			if got != tc.want {
				t.Errorf("the message reads\n  %s\nwant\n  %s", got, tc.want)
			}
		})
	}
}
