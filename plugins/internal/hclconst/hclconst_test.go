// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package hclconst

import (
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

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

// expression parses src as the native syntax's expression.
func expression(t *testing.T, src string) hclsyntax.Expression {
	t.Helper()
	expr, diags := hclsyntax.ParseExpression([]byte(src), "x.tf", hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		t.Fatalf("%s does not parse: %s", src, diags.Error())
	}
	return expr
}

// TestConstantIsOperationFree holds of literals, templates, lists, objects,
// parentheses and references built of literals within the bound, and of no
// expression holding an operation, a call, a conditional, a for expression,
// a splat, a directive, a step over a computed value, a template interpolated
// in a template or a number literal past the bound; a plain number literal
// past the bound is evaluable and no constant.
func TestConstantIsOperationFree(t *testing.T) {
	t.Parallel()
	product := "1" + strings.Repeat("*1e-300", 999)
	for _, c := range []struct {
		src                 string
		constant, evaluable bool
	}{
		{`"orders"`, true, true},
		{`12345678901234567890123`, true, true},
		{`-1`, true, true},
		{`"port-${8080}"`, true, true},
		{`"$${x}"`, true, true},
		{`[1, "a", { zone = "b" }]`, true, true},
		{`{ ("k") = 1 }`, true, true},
		{`(true)`, true, true},
		{`var.x`, true, true},
		{"<<EOT\nhello ${var.x}\nEOT\n", true, true},
		{`1e600000000`, false, true},
		{`-1e600000000`, false, true},
		{`[1e600000000]`, false, false},
		{`"n-${1e600000000}"`, false, false},
		{`1 + 2`, false, false},
		{`1*"1e600000000"`, false, false},
		{`"n-${1*"1e600000000"}"`, false, false},
		{`1e300*1e300`, false, false},
		{product, false, false},
		{`!true`, false, false},
		{`upper("a")`, false, false},
		{`true ? 1 : 2`, false, false},
		{`[for x in [1] : x]`, false, false},
		{`[1, 2][*]`, false, false},
		{`[1, 2][0]`, false, false},
		{`({ a = 1 }).a`, false, false},
		{`"%{ if true }a%{ endif }"`, false, false},
		{`"a${"b"}"`, false, false},
		{`"${"b${var.x}"}"`, false, false},
		{`"a${("b${"c"}")}"`, false, false},
		{`["a${"b"}"]`, false, false},
	} {
		expr := expression(t, c.src)
		if got := Constant(expr); got != c.constant {
			t.Errorf("Constant(%.40s) = %v, want %v", c.src, got, c.constant)
		}
		if got := Evaluable(expr); got != c.evaluable {
			t.Errorf("Evaluable(%.40s) = %v, want %v", c.src, got, c.evaluable)
		}
	}
}

// TestRefusalNamesWhatMakesAnExpressionNoConstant names the first part of an
// expression that makes it no constant, in the order written, and nothing for
// a constant.
func TestRefusalNamesWhatMakesAnExpressionNoConstant(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ src, want string }{
		{`"orders"`, ""},
		{`[1, var.x]`, ""},
		{`1 + 2`, "an operation"},
		{`!true`, "an operation"},
		{`upper("a")`, "a function call"},
		{`true ? 1 : 2`, "a conditional"},
		{`[for x in [1] : x]`, "a for expression"},
		{`[1, 2][*]`, "a splat"},
		{`[1, 2][0]`, "an index or an attribute read after a computed value"},
		{`"%{ for x in [1] }${x}%{ endfor }"`, "a template directive"},
		{`"a${"b"}"`, "a template interpolated in a template"},
		{`[1e600000000, 1 + 2]`, "a number whose binary exponent passes 1024 either way"},
		{`{ k = 1 + 2, ("a${"b"}") = 1 }`, "an operation"},
	} {
		if got := Refusal(expression(t, c.src)); got != c.want {
			t.Errorf("Refusal(%s) = %q, want %q", c.src, got, c.want)
		}
	}
}
