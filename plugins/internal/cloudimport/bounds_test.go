// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cloudimport

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"
)

// TestSizeMeasuresTextAndParts measures each kind of value by the bytes of
// the text and JSON it holds — a stored secret by its reference text — one
// more for each part of composed text, and a property by its value and one
// more for each member and item.
func TestSizeMeasuresTextAndParts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		v    Value
		want int
	}{
		{Literal{JSON: json.RawMessage(`"abc"`)}, 5},
		{Param{Name: "Env"}, 3},
		{Ref{Node: "Db", Attr: []string{"Endpoint", "Port"}}, 14},
		{Credential{Node: "Db", What: "SecretString"}, 14},
		{Opaque{Text: "!Ref AWS::Region", Target: "cloudformation", Params: []string{"Env"}}, 16},
		{Compose{Parts: []Value{Param{Name: "Env"}, Text("-net")}}, 1 + 3 + 1 + 6},
		{Stored{Store: "ssm-secure", Locator: "/db", Text: "{{resolve:ssm-secure:/db}}"}, len("{{resolve:ssm-secure:/db}}")},
		{nil, 0},
	} {
		if got := Size(c.v); got != c.want {
			t.Errorf("Size(%#v) = %d, want %d", c.v, got, c.want)
		}
	}
	p := Prop{Name: "Tags", Props: []Prop{{Name: "a", Value: Text("x")}, {Name: "b", Items: []Prop{{Value: Text("yz")}}}}}
	if got, want := PropSize(p), (1+3)+(1+(1+4)); got != want {
		t.Errorf("PropSize = %d, want %d", got, want)
	}
}

// TestBudgetSpendsToMaxExpansion spends expansions up to MaxExpansion and
// refuses past it, recording nothing for a refused spend.
func TestBudgetSpendsToMaxExpansion(t *testing.T) {
	t.Parallel()
	var b Budget
	if !b.Spend(MaxExpansion - 1) {
		t.Fatalf("a budget refuses %d expansions", MaxExpansion-1)
	}
	if b.Spend(2) {
		t.Errorf("a budget spends past MaxExpansion")
	}
	if !b.Spend(1) {
		t.Errorf("a refused spend recorded expansions: the last one within the bound is refused")
	}
	if b.Spend(1) {
		t.Errorf("a budget spends past MaxExpansion")
	}
}

// TestNumberTextBoundsTheExponent writes a number within MaxNumberExponent
// with every digit, and refuses one past it either way, and an infinity,
// without writing its digits.
func TestNumberTextBoundsTheExponent(t *testing.T) {
	t.Parallel()
	parse := func(s string) *big.Float {
		f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	for _, c := range []struct{ in, want string }{
		{"1e3", "1000"}, {"1.10", "1.1"}, {"-2.5", "-2.5"}, {"0", "0"}, {"1e300", "1" + strings.Repeat("0", 300)},
	} {
		if got, ok := NumberText(parse(c.in)); !ok || got != c.want {
			t.Errorf("NumberText(%s) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}
	for _, in := range []string{"1e600000000", "1e-600000000", "-1e400"} {
		if got, ok := NumberText(parse(in)); ok {
			t.Errorf("NumberText(%s) writes %d bytes, want it refused", in, len(got))
		}
	}
	if _, ok := NumberText(new(big.Float).SetInf(false)); ok {
		t.Errorf("NumberText writes an infinity")
	}
}
