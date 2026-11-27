// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"bytes"
	"cmp"
	"encoding/json"
	"math/big"
	"slices"
	"strconv"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/draftyaml"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// repetitionSchema reads how a resource, a data source or a module call
// repeats.
var repetitionSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "count"}, {Name: "for_each"}}}

// repetition is how a resource, a data source or a module call repeats, as
// [builder.repeatOf] reads its count or for_each.
type repetition struct {
	// by is the meta-argument it repeats by, count or for_each; empty where
	// it writes neither.
	by string
	// keys are its instances' keys where the source states them literally, in
	// the order Terraform orders its instances: a count's indices, a
	// for_each's keys in lexical order. Empty, not nil, is a literal
	// repetition of no instance; nil is one whose instances are not literal.
	keys []string
	// each are the values each instance reads, aligned with keys.
	each []repeatKey
	// condition is the boolean parameter a count of one instance or none
	// deploys its one instance under, the index 0; nil where it is none.
	condition cloudimport.Value
}

// none reports whether r is a literal repetition of no instance.
func (r repetition) none() bool {
	return r.keys != nil && len(r.keys) == 0
}

// repeatOf reads how blk, whose expressions are lowered in s, repeats, as
// Terraform deploys its instances:
//
//   - a count lowering to a literal whole number n from 0 deploys the
//     instances 0 to n-1, each reading its index as count.index;
//   - a count written as <reference> ? 1 : 0, in parentheses, in a template
//     or alone, whose reference lowers to the parameter of a root variable of
//     type bool — var.<p> at the root, a variable a module call binds to such
//     a parameter below it — deploys its one instance, the index 0, under
//     that parameter;
//   - a for_each lowering to an object, or to a literal map or object,
//     deploys one instance for each key, in lexical order, each reading the
//     key as each.key and its value as each.value; a for_each of toset over a
//     list of literal text, and one of such a list, deploys one instance for
//     each distinct text, which it reads as each.key and each.value alike; a
//     key written twice takes the value written last, as HCL reads an object;
//   - a count or a for_each written as a local value is read as that value's
//     expression, once its name is followed;
//   - every other count and for_each — a variable, any other conditional, a
//     call, a reference, a value too large to carry — states no literal keys.
//
// Each literal repetition spends one expansion of the read's budget for each
// instance it deploys ([cloudimport.Budget]): one whose instances the budget
// left can no longer pay for states no literal keys either, as the core's
// bound on what one read expands holds across every repetition of it. A
// block writing both a count and a for_each, which Terraform refuses, is read
// by its count.
func (b *builder) repeatOf(blk block, s *scope) repetition {
	content, _, _ := blk.Body.PartialContent(repetitionSchema)
	if content == nil {
		return repetition{}
	}
	if a := content.Attributes["count"]; a != nil {
		return b.countOf(a.Expr, s)
	}
	if a := content.Attributes["for_each"]; a != nil {
		return b.forEachOf(a.Expr, s)
	}
	return repetition{}
}

// countOf reads a count written as expr, lowered in s, as [builder.repeatOf]
// says.
func (b *builder) countOf(expr hcl.Expression, s *scope) repetition {
	r := repetition{by: "count"}
	native, src, ok := nativeOf(s.followLocals(expr), s)
	if ok {
		if cond := b.conditionOf(native, src, s); cond != nil {
			if b.repeats.Spend(1) {
				r.keys, r.each, r.condition = []string{"0"}, []repeatKey{{Index: index(0)}}, cond
			}
			return r
		}
	}
	var p cloudimport.Prop
	if ok {
		p = s.lowerIn(native, src)
	} else {
		p, _ = s.prop(expr)
	}
	n, ok := wholeCount(p)
	if !ok || !b.repeats.Spend(n) {
		return r
	}
	r.keys, r.each = make([]string, n), make([]repeatKey, n)
	for i := range n {
		r.keys[i], r.each[i] = strconv.Itoa(i), repeatKey{Index: index(i)}
	}
	return r
}

// index is the literal count.index of the instance i.
func index(i int) cloudimport.Literal {
	return cloudimport.Literal{JSON: json.RawMessage(strconv.Itoa(i))}
}

// wholeCount returns the count p, a lowered count, states: a literal whole
// number from 0 to [cloudimport.MaxExpansion], or literal text writing one in
// decimal digits, which Terraform converts to that number; false for any
// other value, a count past the bound among them.
func wholeCount(p cloudimport.Prop) (int, bool) {
	lit, ok := p.Value.(cloudimport.Literal)
	if !ok || p.Encoded {
		return 0, false
	}
	raw := string(bytes.TrimSpace(lit.JSON))
	if text, isText := schemadraft.JSONText(lit.JSON); isText {
		raw = text
	}
	if !jsonNumber.MatchString(raw) {
		return 0, false
	}
	f, _, err := big.ParseFloat(raw, 10, 64, big.ToZero)
	if err != nil || !f.IsInt() || f.Sign() < 0 || f.Cmp(big.NewFloat(cloudimport.MaxExpansion)) > 0 {
		return 0, false
	}
	n, _ := f.Int64()
	return int(n), true
}

// conditionOf returns the parameter a count written as expr, of the text src,
// deploys its one instance under, where it is <reference> ? 1 : 0 and the
// reference lowers in s to the parameter of a root variable of type bool; nil
// for any other count.
func (b *builder) conditionOf(expr hclsyntax.Expression, src []byte, s *scope) cloudimport.Value {
	c, ok := expr.(*hclsyntax.ConditionalExpr)
	if !ok || !numberIs(c.TrueResult, 1) || !numberIs(c.FalseResult, 0) {
		return nil
	}
	if _, isReference := unwrap(c.Condition).(*hclsyntax.ScopeTraversalExpr); !isReference {
		return nil
	}
	p := s.lowerIn(c.Condition, src)
	param, ok := p.Value.(cloudimport.Param)
	if !ok || p.Encoded || !slices.ContainsFunc(b.params, func(q cloudimport.Parameter) bool {
		return q.Name == param.Name && q.Type == "bool"
	}) {
		return nil
	}
	return param
}

// numberIs reports whether expr is a literal number equal to n.
func numberIs(expr hclsyntax.Expression, n int64) bool {
	v, ok := evaluate(expr)
	return ok && v.Type() == cty.Number && !v.IsNull() && v.IsKnown() && v.Equals(cty.NumberIntVal(n)).True()
}

// forEachOf reads a for_each written as expr, lowered in s, as
// [builder.repeatOf] says.
func (b *builder) forEachOf(expr hcl.Expression, s *scope) repetition {
	r := repetition{by: "for_each"}
	expr = s.followLocals(expr)
	var p cloudimport.Prop
	set := false
	if native, src, ok := nativeOf(expr, s); ok {
		if call, isCall := native.(*hclsyntax.FunctionCallExpr); isCall && call.Name == "toset" && len(call.Args) == 1 &&
			!call.ExpandFinal {
			p, set = s.lowerIn(call.Args[0], src), true
		} else {
			p = s.lowerIn(native, src)
		}
	} else {
		p, _ = s.prop(expr)
	}
	entries, ok := forEachEntries(p, set)
	if !ok || !b.repeats.Spend(len(entries)) {
		return r
	}
	r.keys, r.each = make([]string, 0, len(entries)), make([]repeatKey, 0, len(entries))
	for _, e := range entries {
		r.keys = append(r.keys, e.Key)
		r.each = append(r.each, e)
	}
	return r
}

// forEachEntries returns the instances a lowered for_each p deploys, each
// with its each.key and each.value, in lexical order of their keys: an
// object's members, a literal map's or object's entries, and the distinct
// text of a list of literal text, which set says toset reads; false where p
// is none of these.
func forEachEntries(p cloudimport.Prop, set bool) ([]repeatKey, bool) {
	if p.Encoded {
		return nil, false
	}
	var out []repeatKey
	switch {
	case p.Value != nil:
		lit, ok := p.Value.(cloudimport.Literal)
		if !ok {
			return nil, false
		}
		raw := bytes.TrimSpace(lit.JSON)
		switch {
		case !set && schemadraft.IsJSONObject(raw):
			for _, e := range importer.ObjectEntries(raw) {
				out = append(out, repeatKey{Key: e.Key, Value: literalProp(e.Value)})
			}
		default:
			var items []json.RawMessage
			if json.Unmarshal(raw, &items) != nil {
				return nil, false
			}
			for _, item := range items {
				text, ok := schemadraft.JSONText(item)
				if !ok {
					return nil, false
				}
				out = append(out, repeatKey{Key: text, Value: cloudimport.Prop{Value: cloudimport.Text(text)}})
			}
		}
	case len(p.Props) > 0 && !set:
		for _, m := range p.Props {
			value := m
			value.Name = ""
			out = append(out, repeatKey{Key: m.Name, Value: value})
		}
	case len(p.Items) > 0:
		for _, item := range p.Items {
			lit, ok := item.Value.(cloudimport.Literal)
			if !ok || item.Encoded {
				return nil, false
			}
			text, ok := schemadraft.JSONText(lit.JSON)
			if !ok {
				return nil, false
			}
			out = append(out, repeatKey{Key: text, Value: cloudimport.Prop{Value: cloudimport.Text(text)}})
		}
	default:
		return nil, false
	}
	slices.SortStableFunc(out, func(a, b repeatKey) int { return cmp.Compare(a.Key, b.Key) })
	return lastOfEachKey(out), true
}

// lastOfEachKey returns sorted, entries ordered by key, with only the last
// entry of each key.
func lastOfEachKey(sorted []repeatKey) []repeatKey {
	out := sorted[:0:0]
	for i, e := range sorted {
		if i+1 < len(sorted) && sorted[i+1].Key == e.Key {
			continue
		}
		out = append(out, e)
	}
	return out
}

// followLocals returns the expression expr reads where it is a local value
// written alone, local.<name> or a JSON string interpolating it alone,
// followed through each local value written so: the expression of the last.
// A local value no locals block of s declares, or one reading itself, is
// left where it is read.
func (s *scope) followLocals(expr hcl.Expression) hcl.Expression {
	for range len(s.locals) {
		native, _, ok := nativeOf(expr, s)
		if !ok {
			return expr
		}
		tr, isTraversal := native.(*hclsyntax.ScopeTraversalExpr)
		if !isTraversal || len(tr.Traversal) != 2 || tr.Traversal.RootName() != "local" {
			return expr
		}
		name, ok := attrName(tr.Traversal[1])
		next, declared := s.locals[name]
		if !ok || !declared {
			return expr
		}
		expr = next
	}
	return expr
}

// nativeOf returns the expression of the native syntax expr is, out of any
// parentheses and template wrapping it is written in, and the text its ranges
// index: a native expression as the file holding it writes it, a JSON string
// as the template Terraform reads it as; false for any other expression of
// the JSON syntax, an object, an array, a number, a boolean or null.
func nativeOf(expr hcl.Expression, s *scope) (hclsyntax.Expression, []byte, bool) {
	native, ok := expr.(hclsyntax.Expression)
	src := s.srcOf(expr)
	if !ok {
		v, diags := expr.Value(nil)
		if diags.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
			return nil, nil, false
		}
		text, rng := []byte(v.AsString()), expr.Range()
		tmpl, parsed := hclsyntax.ParseTemplate(text, rng.Filename, hcl.Pos{Line: rng.Start.Line,
			Column: rng.Start.Column})
		if parsed.HasErrors() {
			return nil, nil, false
		}
		native, src = tmpl, text
	}
	return unwrap(native), src, true
}

// unwrap returns expr out of any parentheses and template wrapping it is
// written in.
func unwrap(expr hclsyntax.Expression) hclsyntax.Expression {
	for {
		switch e := expr.(type) {
		case *hclsyntax.ParenthesesExpr:
			expr = e.Expression
		case *hclsyntax.TemplateWrapExpr:
			expr = e.Wrapped
		default:
			return expr
		}
	}
}

// lowerIn lowers expr, written in src, as [scope.prop] lowers an expression
// of the file holding it.
func (s *scope) lowerIn(expr hclsyntax.Expression, src []byte) cloudimport.Prop {
	return s.lowering().top(expr, src)
}

// repeated returns the node of the block blk as it repeats by r: the node
// build returns reading no instance where blk does not repeat, and where its
// instances are not literal, which the core then drafts once with a
// repetition-not-expanded warning; otherwise base, the node's fields but its
// body, whose Repeat deploys for each key the node build returns reading that
// key's values — for a count of one instance or none, under its condition —,
// each built as the configuration is read, so what lowering it reports is
// reported then. A literal repetition of no instance deploys none, which the
// core warns resource-not-carried of, and a note naming the block is added to
// the comment opening the Aggregate.
func (b *builder) repeated(blk block, base cloudimport.Node, r repetition,
	build func(each *repeatKey) *cloudimport.Node) *cloudimport.Node {
	switch {
	case r.by == "":
		return build(nil)
	case r.keys == nil:
		n := build(nil)
		n.Repeat = &cloudimport.Repetition{}
		return n
	case r.none():
		b.notes = append(b.notes, "The "+kindName(blk)+" "+draftyaml.Comment(base.ID)+" at "+
			draftyaml.Comment(writtenAt(blk))+" repeats over no key, its "+r.by+" deploying no instance, so nothing "+
			"is drafted for it.")
	}
	n := base
	instances := make(map[string]*cloudimport.Node, len(r.keys))
	for i, key := range r.keys {
		inst := build(&r.each[i])
		inst.Condition = r.condition
		instances[key] = inst
	}
	n.Repeat = &cloudimport.Repetition{Keys: r.keys, Instance: func(key string) *cloudimport.Node {
		return instances[key]
	}}
	return &n
}

// kindName names what blk declares in a note: a resource, a data source or a
// module call.
func kindName(blk block) string {
	switch blk.Kind {
	case "data":
		return "data source"
	case "module":
		return "module call"
	}
	return "resource"
}
