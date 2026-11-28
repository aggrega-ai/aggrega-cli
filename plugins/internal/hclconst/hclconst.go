// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package hclconst decides which expressions of HCL's native syntax are
// evaluated ahead of time, with no evaluation context, and bounds the numbers
// written in decimal. An operation, a function call, a conditional, a for
// expression, a splat or a step over a computed value can make a number while
// HCL evaluates it, which HCL then writes with every digit wherever it reads it
// as text — 1*"1e600000000" is a few bytes of source and hundreds of millions
// of digits —, and a template interpolated in a template is written anew at
// every level. So an expression is evaluated only where [Evaluable] holds of
// it: one free of them all, holding no number literal past the bound
// ([Constant]), or a plain number literal, negated or not, of any size
// ([PlainNumber]), which HCL evaluates without writing its digits and whose
// reader bounds any text it writes of it through [NumberText]. The package
// imports only the standard library, HCL's native syntax and cty, so every
// reader of HCL, a plugin guest among them, decides it in one place.
package hclconst

import (
	"math/big"
	"strconv"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// MaxNumberExponent bounds, either way, the binary exponent of a number
// written in decimal, as [big.Float.MantExp] gives it. 1024 is the largest
// exponent of a float64, so a number within the bound writes a few hundred
// digits at most; a float64's smallest subnormals, down to 2^-1074, lie past
// it.
const MaxNumberExponent = 1024

// NumberWithinBound reports whether f is finite and its binary exponent is
// within MaxNumberExponent either way, so its decimal text is bounded,
// writing none of it.
func NumberWithinBound(f *big.Float) bool {
	if f == nil || f.IsInf() {
		return false
	}
	if f.Sign() == 0 {
		return true
	}
	exp := f.MantExp(nil)
	return exp <= MaxNumberExponent && exp >= -MaxNumberExponent
}

// NumberText returns f written in decimal with every digit of its value, as
// a number is written where it is read as text; false where
// [NumberWithinBound] does not hold of f, and its text would not be bounded.
func NumberText(f *big.Float) (string, bool) {
	if !NumberWithinBound(f) {
		return "", false
	}
	return f.Text('f', -1), true
}

// PlainNumber reports whether expr is a number literal, or one negated, which
// HCL evaluates without writing its digits, however large.
func PlainNumber(expr hclsyntax.Expression) bool {
	if neg, ok := expr.(*hclsyntax.UnaryOpExpr); ok && neg.Op == hclsyntax.OpNegate {
		expr = neg.Val
	}
	lit, ok := expr.(*hclsyntax.LiteralValueExpr)
	return ok && lit.Val.Type() == cty.Number
}

// Evaluable reports whether HCL's Value with no context may evaluate expr: a
// plain number literal ([PlainNumber]), or an expression [Constant] holds of.
// A caller writing the number a plain literal evaluates to in decimal bounds it
// through [NumberText].
func Evaluable(expr hclsyntax.Expression) bool {
	return PlainNumber(expr) || Constant(expr)
}

// Constant reports whether expr is operation-free, a static walk of its
// syntax that evaluates nothing: a literal — a number within
// MaxNumberExponent, or a number literal within it negated —, a template, a
// list or an object of such, an expression in parentheses, or a reference,
// which HCL refuses with no context before computing anything. An operation,
// a function call, a conditional, a for expression, a splat, a template
// directive, an index or an attribute read after a computed value, a template
// interpolated in a template, within parentheses or not, and a number literal
// past the bound anywhere in it, make it no constant: HCL writes a template's
// text anew at every level it is interpolated at, so nested templates spend
// time growing with the square of their depth. [Refusal] names which.
func Constant(expr hclsyntax.Expression) bool {
	return Refusal(expr) == ""
}

// Refusal names what makes expr no constant ([Constant]) — the first such part
// a walk of its syntax meets, in the order written —, as a phrase a message
// can hold, such as "an operation" or "a template interpolated in a
// template"; empty where expr is a constant.
func Refusal(expr hclsyntax.Expression) string {
	switch e := expr.(type) {
	case *hclsyntax.LiteralValueExpr:
		if !numberWithinBound(e.Val) {
			return NumberPastTheBound
		}
		return ""
	case *hclsyntax.UnaryOpExpr:
		lit, ok := e.Val.(*hclsyntax.LiteralValueExpr)
		if !ok || e.Op != hclsyntax.OpNegate || lit.Val.Type() != cty.Number {
			return "an operation"
		}
		if !numberWithinBound(lit.Val) {
			return NumberPastTheBound
		}
		return ""
	case *hclsyntax.TemplateExpr:
		for _, part := range e.Parts {
			if template(part) {
				return nestedTemplate
			}
			if why := Refusal(part); why != "" {
				return why
			}
		}
		return ""
	case *hclsyntax.TemplateWrapExpr:
		if template(e.Wrapped) {
			return nestedTemplate
		}
		return Refusal(e.Wrapped)
	case *hclsyntax.TupleConsExpr:
		for _, item := range e.Exprs {
			if why := Refusal(item); why != "" {
				return why
			}
		}
		return ""
	case *hclsyntax.ObjectConsExpr:
		for _, item := range e.Items {
			if why := Refusal(item.KeyExpr); why != "" {
				return why
			}
			if why := Refusal(item.ValueExpr); why != "" {
				return why
			}
		}
		return ""
	case *hclsyntax.ObjectConsKeyExpr:
		return Refusal(e.Wrapped)
	case *hclsyntax.ParenthesesExpr:
		return Refusal(e.Expression)
	case *hclsyntax.ScopeTraversalExpr:
		return ""
	case *hclsyntax.BinaryOpExpr:
		return "an operation"
	case *hclsyntax.FunctionCallExpr:
		return "a function call"
	case *hclsyntax.ConditionalExpr:
		return "a conditional"
	case *hclsyntax.ForExpr:
		return "a for expression"
	case *hclsyntax.SplatExpr:
		return "a splat"
	case *hclsyntax.TemplateJoinExpr:
		return "a template directive"
	case *hclsyntax.IndexExpr, *hclsyntax.RelativeTraversalExpr:
		return "an index or an attribute read after a computed value"
	}
	return "an expression HCL computes"
}

// NumberPastTheBound is the phrase [Refusal] names a number literal past
// MaxNumberExponent by, for a reader naming such a number written in another
// syntax.
var NumberPastTheBound = "a number whose binary exponent passes " + strconv.Itoa(MaxNumberExponent) + " either way"

// nestedTemplate is the phrase [Refusal] names a template interpolated in a
// template by.
const nestedTemplate = "a template interpolated in a template"

// template reports whether expr, within any parentheses around it, is a
// template.
func template(expr hclsyntax.Expression) bool {
	for {
		p, ok := expr.(*hclsyntax.ParenthesesExpr)
		if !ok {
			break
		}
		expr = p.Expression
	}
	switch expr.(type) {
	case *hclsyntax.TemplateExpr, *hclsyntax.TemplateWrapExpr:
		return true
	}
	return false
}

// numberWithinBound reports whether v, a literal's value, is no number or a
// number [NumberWithinBound] holds of.
func numberWithinBound(v cty.Value) bool {
	if v.Type() != cty.Number || v.IsNull() || !v.IsKnown() {
		return true
	}
	return NumberWithinBound(v.AsBigFloat())
}
