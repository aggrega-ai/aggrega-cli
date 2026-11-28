// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/hclconst"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// scope is what an expression is lowered in: one module instance.
type scope struct {
	// cfg is the module directory the instance reads its configuration from.
	cfg *config
	// prefix opens the ID of each node the module declares: empty at the
	// root, "module.<call>." inside a local module flattened into its caller.
	prefix string
	// args are a local module call's arguments, lowered in the caller's
	// scope, by the name of the variable each sets; nil at the root, where a
	// variable is a parameter.
	args map[string]cloudimport.Prop
	// locals are the module's local values, by name, each lowered where it is
	// read.
	locals map[string]hcl.Expression
	// each is the instance being lowered where its resource repeats, or
	// whose arguments are lowered where its module call repeats; nil
	// elsewhere.
	each *repeatKey
	// outputs returns the value of the output name of the module call call
	// where the call is a local module flattened into this one, read with
	// the key given where indexed says an index right after the call reads
	// one; false where it is none, and a reference reads the output of a
	// module node.
	outputs func(call, key string, indexed bool, name string) (cloudimport.Prop, bool)
}

// with returns s lowering the instance each, s itself where each is nil.
func (s *scope) with(each *repeatKey) *scope {
	if each == nil {
		return s
	}
	out := *s
	out.each = each
	return &out
}

// repeatKey is one instance of a repeated resource or module call: an
// instance of a count sets Index alone, an instance of a for_each sets Key and
// Value.
type repeatKey struct {
	// Index is the instance's count.index.
	Index cloudimport.Value
	// Key is the instance's each.key, and Value its each.value.
	Key   string
	Value cloudimport.Prop
}

// metaArguments are the arguments of a resource Terraform reads itself, which
// no provider takes: a body's properties leave them out.
var metaArguments = []string{"count", "for_each", "provider", "depends_on", "lifecycle"}

// dynamicBlock is the block type writing the nested blocks of its label once
// for each item of a collection, when the configuration is applied.
const dynamicBlock = "dynamic"

// rootScope returns the scope of the root module read into cfg: its
// variables the graph's parameters, its local values its own.
func rootScope(cfg *config) *scope {
	return &scope{cfg: cfg, locals: cfg.locals()}
}

// locals returns the local values the locals blocks of c declare, by name:
// a name declared twice, which Terraform refuses, keeps the first.
func (c *config) locals() map[string]hcl.Expression {
	out := map[string]hcl.Expression{}
	for _, b := range c.Blocks {
		if b.Kind != "locals" {
			continue
		}
		attrs, _ := b.Body.JustAttributes()
		for _, a := range byOffset(attrs) {
			if _, seen := out[a.Name]; !seen {
				out[a.Name] = a.Expr
			}
		}
	}
	return out
}

// lower lowers expr into one value of the core, as [scope.prop] lowers it: a
// property holding one value is that value; an object or a list whose every
// value is a literal is that literal, its members in the order written; any
// other object or list, and JSON text jsonencode writes, is text Terraform
// evaluates that the draft does not write.
func (s *scope) lower(expr hcl.Expression) (cloudimport.Value, []aggrega.Diagnostic) {
	l := s.lowering()
	src := s.srcOf(expr)
	p := l.top(expr, src)
	switch {
	case p.Value != nil && !p.Encoded:
		return p.Value, nil
	case p.Encoded:
		return l.unwritable(expr, src, "it is JSON text jsonencode writes, which the draft carries only as a "+
			"property").Value, nil
	}
	if raw, ok := literalJSON(p); ok {
		return cloudimport.Literal{JSON: raw}, nil
	}
	return l.unwritable(expr, src, "it is an object or a list holding values that are no literals, which the "+
		"draft carries as no one value").Value, nil
}

// prop lowers expr into a property of the core, as Terraform reads it when it
// applies the configuration, each reference read from the traversal HCL
// reads:
//
//   - an expression reading no variable that [hclconst.Evaluable] holds of —
//     operation-free: no operation, function call, conditional, for
//     expression, splat, template directive or step over a computed value —
//     is the literal its value is (HCL's Value with no context), a number
//     exactly as written; any other is not evaluated ahead of time;
//   - an object or a list is its members or items, each lowered, in the order
//     written; one holding none is its empty literal, {} or [];
//   - a template is the text it composes of its literal text and its
//     interpolations, through [cloudimport.Concat]; a literal part as
//     Terraform reads it, so "$${x}" is the text ${x} and "%%{x}" the text
//     %{x};
//   - var.x is the parameter x at the root and the argument the call binds
//     it to in a local module; local.y the value of its expression, lowered
//     where it is read; count.index, each.key and each.value the instance's;
//   - <type>.<name>.<attr…> is a reference to that attribute of the
//     resource, data.<type>.<name>.<attr…> of the data source, and
//     module.<call>.<output…> of the module node's output, where the call is
//     no local module, and otherwise the value that output holds; an index
//     right after a resource, data source or module call selects the
//     instance its key names, "<id>-<key>";
//   - jsonencode(<value>) is that value lowered, marked Encoded;
//   - every other function call, a conditional, a for expression, a splat, a
//     template directive, an operation, an index over a computed value,
//     terraform.workspace and path are text Terraform evaluates when it
//     applies the configuration,
//     which a Recipe would write as literal text: an [cloudimport.Opaque] for
//     the terraform target, its Owed saying why and naming what it reads, so
//     the core leaves it for the answers file and warns value-not-carried;
//   - a local value reading itself, a value whose lowering spends past the
//     read's [cloudimport.Budget], a local value, composed text or a value
//     reading values composed elsewhere larger than
//     [cloudimport.MaxValueSize], and a number literal past
//     [hclconst.MaxNumberExponent] written into text, are left so too, the
//     reason in their Owed; a number literal past it is its token as written.
//
// Lowering reports no diagnostic of its own: the core warns of each value
// left where it would write it.
func (s *scope) prop(expr hcl.Expression) (cloudimport.Prop, []aggrega.Diagnostic) {
	l := s.lowering()
	return l.top(expr, s.srcOf(expr)), nil
}

// body returns the properties b writes, in the order written: each argument
// lowered as [scope.prop] lowers it; a nested block written once its object,
// the blocks of one type written several times a list of their objects, and
// an expression's own list its items, each at its index. The meta-arguments
// count, for_each, provider, depends_on and lifecycle are left out, and each
// dynamic block is left out with a value-not-carried warning naming it.
func (s *scope) body(b hcl.Body) ([]cloudimport.Prop, []aggrega.Diagnostic) {
	return s.bodyLeaving(b, metaArguments)
}

// bodyLeaving returns the properties b writes as [scope.body] does, leaving
// out the arguments leave names in place of a resource's meta-arguments.
func (s *scope) bodyLeaving(b hcl.Body, leave []string) ([]cloudimport.Prop, []aggrega.Diagnostic) {
	// readDir refuses a body members cannot read, so what reading reports
	// here is reported there.
	ms, _ := members(b)
	var diags []aggrega.Diagnostic
	var out []cloudimport.Prop
	for _, m := range ms {
		switch {
		case slices.Contains(leave, m.Name):
			continue
		case m.Name == dynamicBlock:
			diags = append(diags, dynamicNotCarried(m)...)
			continue
		}
		p := s.bodyMember(m, &diags)
		p.Name = m.Name
		out = append(out, p)
	}
	return out, diags
}

// bodyMember lowers one member of a body, or of a nested block or an object
// it holds: a leaf as [scope.prop] lowers it, an object into its members and
// a list into its items, a dynamic block among them left out.
func (s *scope) bodyMember(m member, diags *[]aggrega.Diagnostic) cloudimport.Prop {
	switch m.Shape {
	case objectShape:
		var p cloudimport.Prop
		for _, c := range m.Members {
			if c.Name == dynamicBlock {
				*diags = append(*diags, dynamicNotCarried(c)...)
				continue
			}
			cp := s.bodyMember(c, diags)
			cp.Name = c.Name
			p.Props = append(p.Props, cp)
		}
		if len(p.Props) == 0 {
			return emptyObject(m.Block)
		}
		return p
	case listShape:
		var p cloudimport.Prop
		for _, item := range m.Items {
			p.Items = append(p.Items, s.bodyMember(item, diags))
		}
		if len(p.Items) == 0 {
			return emptyList()
		}
		return p
	}
	p, d := s.prop(m.Expr)
	*diags = append(*diags, d...)
	return p
}

// dynamicNotCarried warns value-not-carried of each dynamic block m holds,
// by its label: Terraform writes its blocks when it applies the
// configuration, one for each item of its for_each.
func dynamicNotCarried(m member) []aggrega.Diagnostic {
	labels := m.Members
	if m.Shape != objectShape || len(labels) == 0 {
		labels = []member{m}
	}
	out := make([]aggrega.Diagnostic, 0, len(labels))
	for _, label := range labels {
		d := cloudimport.Report(cloudimport.CodeValueNotCarried, fmt.Sprintf("the dynamic block %s at %s:%d, "+
			"whose blocks Terraform writes once for each item of its for_each when it applies the configuration, "+
			"is not carried: write the blocks it makes by hand", label.Name, label.Range.Filename,
			label.Range.Start.Line))
		d.SourceRef = label.Range.Filename
		out = append(out, d)
	}
	return out
}

// srcOf returns the text the ranges of expr index: the bytes of the file
// writing it.
func (s *scope) srcOf(expr hcl.Expression) []byte {
	if s.cfg == nil {
		return nil
	}
	return s.cfg.Src[expr.Range().Filename]
}

// lowering is the lowering of one value in a scope.
type lowering struct {
	s *scope
	// budget counts what the lowering spends: each expression and each
	// member or item it lowers, a local value's expression each time it is
	// read among them.
	budget cloudimport.Budget
	// over records that the lowering spent past its budget.
	over bool
	// inside names the local values being lowered, outermost first, so one
	// reading itself is left rather than followed for ever.
	inside []string
	// composed records that the lowering read a value composed elsewhere: a
	// local value, an argument, an output or each.value.
	composed bool
}

// lowering returns a lowering of one value in s.
func (s *scope) lowering() *lowering {
	return &lowering{s: s}
}

// top lowers expr, written in src, as one value: where its lowering spends
// past the budget, or where it reads values composed elsewhere and holds more
// than [cloudimport.MaxValueSize], the whole is left.
func (l *lowering) top(expr hcl.Expression, src []byte) cloudimport.Prop {
	p := l.prop(expr, src)
	switch {
	case l.over:
		return l.unwritable(expr, src, fmt.Sprintf("its local values, arguments and the text it composes expand "+
			"past the %d expansions the import follows in one value", cloudimport.MaxExpansion))
	case l.composed && cloudimport.PropSize(p) > cloudimport.MaxValueSize:
		return l.unwritable(expr, src, "it is "+cloudimport.TooLarge())
	}
	return p
}

// spend records one expansion, false where the lowering spent its budget.
func (l *lowering) spend() bool {
	if l.over || !l.budget.Spend(1) {
		l.over = true
		return false
	}
	return true
}

// prop lowers expr, written in src, as [scope.prop] says.
func (l *lowering) prop(expr hcl.Expression, src []byte) cloudimport.Prop {
	if !l.spend() {
		return cloudimport.Prop{}
	}
	native, ok := expr.(hclsyntax.Expression)
	if !ok {
		return l.json(expr, src)
	}
	switch e := native.(type) {
	case *hclsyntax.ObjectConsExpr, *hclsyntax.TupleConsExpr:
		m := valueOf(expr)
		if m.Shape == leafShape {
			return l.deployTime(expr, src, "an object whose keys are computed")
		}
		return l.structure(m, src)
	case *hclsyntax.TemplateWrapExpr:
		return l.prop(e.Wrapped, src)
	case *hclsyntax.ParenthesesExpr:
		return l.prop(e.Expression, src)
	case *hclsyntax.TemplateExpr:
		return l.template(e, src)
	case *hclsyntax.ScopeTraversalExpr, *hclsyntax.RelativeTraversalExpr, *hclsyntax.IndexExpr:
		if tr, ok := l.path(native, src); ok {
			return l.reference(tr, expr, src)
		}
		if l.over {
			return cloudimport.Prop{}
		}
	case *hclsyntax.FunctionCallExpr:
		if e.Name == "jsonencode" && len(e.Args) == 1 && !e.ExpandFinal {
			return l.encoded(e, src)
		}
		return l.deployTime(expr, src, "a call of "+e.Name)
	case *hclsyntax.ConditionalExpr:
		return l.deployTime(expr, src, "a conditional")
	case *hclsyntax.ForExpr:
		return l.deployTime(expr, src, "a for expression")
	case *hclsyntax.SplatExpr:
		return l.deployTime(expr, src, "a splat")
	}
	if lit, isLiteral, ok := literalOf(native, src); isLiteral {
		if !ok {
			return l.unwritable(expr, src, numberPastBound)
		}
		return cloudimport.Prop{Value: lit}
	}
	switch native.(type) {
	case *hclsyntax.BinaryOpExpr, *hclsyntax.UnaryOpExpr:
		return l.deployTime(expr, src, "an operation")
	case *hclsyntax.IndexExpr, *hclsyntax.RelativeTraversalExpr:
		return l.deployTime(expr, src, "an index")
	}
	return l.deployTime(expr, src, "an expression")
}

// json lowers an expression of the JSON syntax: an object or an array into
// its members or items, a string as the template Terraform reads it as, so
// "${var.x}" is the parameter x and "$${x}" the text ${x}, and a number, a
// boolean or null as its literal.
func (l *lowering) json(expr hcl.Expression, src []byte) cloudimport.Prop {
	if m := valueOf(expr); m.Shape != leafShape {
		return l.structure(m, src)
	}
	v, diags := expr.Value(nil)
	if diags.HasErrors() || !v.IsWhollyKnown() || !v.Type().IsPrimitiveType() && !v.IsNull() {
		return l.deployTime(expr, src, "an object whose keys are computed")
	}
	if v.IsNull() || v.Type() != cty.String {
		if lit, ok := literal(v, textAt(src, expr.Range())); ok {
			return cloudimport.Prop{Value: lit}
		}
		return l.unwritable(expr, src, numberPastBound)
	}
	text := []byte(v.AsString())
	rng := expr.Range()
	tmpl, parsed := hclsyntax.ParseTemplate(text, rng.Filename, hcl.Pos{Line: rng.Start.Line, Column: rng.Start.Column})
	if parsed.HasErrors() {
		return l.unwritable(expr, src, "it is a template that does not parse, which Terraform refuses")
	}
	return l.prop(tmpl, text)
}

// structure lowers m, read off an expression written in src: a leaf as prop
// lowers its expression, an object into its members and a list into its
// items, each lowered, an object or a list holding none its empty literal.
// One whose members or items, read from values composed elsewhere, pass
// [cloudimport.MaxValueSize] is left as soon as they do.
func (l *lowering) structure(m member, src []byte) cloudimport.Prop {
	size := 0
	tooLarge := func(p cloudimport.Prop) bool {
		size += 1 + cloudimport.PropSize(p)
		return l.composed && size > cloudimport.MaxValueSize
	}
	switch m.Shape {
	case objectShape:
		var p cloudimport.Prop
		for _, c := range m.Members {
			if !l.spend() {
				return cloudimport.Prop{}
			}
			cp := l.structure(c, src)
			if l.over {
				return cloudimport.Prop{}
			}
			if tooLarge(cp) {
				return l.leftAt(m.Range, src, "it is "+cloudimport.TooLarge())
			}
			cp.Name = c.Name
			p.Props = append(p.Props, cp)
		}
		if len(p.Props) == 0 {
			return emptyObject(m.Block)
		}
		return p
	case listShape:
		var p cloudimport.Prop
		for _, item := range m.Items {
			if !l.spend() {
				return cloudimport.Prop{}
			}
			ip := l.structure(item, src)
			if l.over {
				return cloudimport.Prop{}
			}
			if tooLarge(ip) {
				return l.leftAt(m.Range, src, "it is "+cloudimport.TooLarge())
			}
			p.Items = append(p.Items, ip)
		}
		if len(p.Items) == 0 {
			return emptyList()
		}
		return p
	}
	return l.prop(m.Expr, src)
}

// emptyObject and emptyList are an object and a list holding nothing, as a
// property holds them: the literal each is. An empty object is marked as an
// empty nested block where block says the source wrote one.
func emptyObject(block bool) cloudimport.Prop {
	return cloudimport.Prop{Value: cloudimport.Literal{JSON: json.RawMessage("{}")}, EmptyBlock: block}
}

func emptyList() cloudimport.Prop {
	return cloudimport.Prop{Value: cloudimport.Literal{JSON: json.RawMessage("[]")}}
}

// template lowers a template written in src to the text it composes: its
// literal parts as text and its interpolations each lowered, a number or a
// boolean as the text Terraform writes it as. A template holding a %{ }
// directive is left, and so is one interpolating a value the draft writes as
// no text — text Terraform evaluates, an object, a list, null, JSON text, a
// number past [hclconst.MaxNumberExponent] — and one composing, of several
// parts or of values composed elsewhere, more than [cloudimport.MaxValueSize],
// before its text is composed.
func (l *lowering) template(e *hclsyntax.TemplateExpr, src []byte) cloudimport.Prop {
	parts := make([]cloudimport.Value, 0, len(e.Parts))
	size := 0
	for _, part := range e.Parts {
		if directive(part, src) {
			return l.deployTime(e, src, "a template directive")
		}
		p := l.prop(part, src)
		if l.over {
			return cloudimport.Prop{}
		}
		v, ok := textPart(p)
		if !ok {
			if o, isOpaque := p.Value.(cloudimport.Opaque); isOpaque && !p.Encoded {
				return l.unwritable(e, src, o.Owed)
			}
			if p.Encoded {
				return l.unwritable(e, src, "it interpolates JSON text jsonencode writes into a template, which "+
					"the draft does not compose")
			}
			if lit, isLit := p.Value.(cloudimport.Literal); isLit && jsonNumber.Match(bytes.TrimSpace(lit.JSON)) {
				return l.unwritable(e, src, numberPastBound)
			}
			return l.unwritable(e, src, "it interpolates a value that is no text into a template, reading "+
				l.s.reads(part))
		}
		if size += cloudimport.Size(v); (len(e.Parts) > 1 || l.composed) && size > cloudimport.MaxValueSize {
			return l.unwritable(e, src, "it composes text "+cloudimport.TooLarge())
		}
		parts = append(parts, v)
	}
	return cloudimport.Prop{Value: cloudimport.Concat(parts)}
}

// directive reports whether a part of a template written in src is a %{ }
// directive: a for directive, or an if directive, which HCL reads as a
// conditional written from its opening %{.
func directive(part hclsyntax.Expression, src []byte) bool {
	switch part.(type) {
	case *hclsyntax.TemplateJoinExpr:
		return true
	case *hclsyntax.ConditionalExpr:
		return strings.HasPrefix(textAt(src, part.Range()), "%{")
	}
	return false
}

// textPart returns the part of composed text p is: literal text as it is, a
// literal number or boolean as the text Terraform writes it as — a number in
// decimal with every digit, within [hclconst.MaxNumberExponent] —, and a
// parameter, a reference or composed text as it is; false for any other.
func textPart(p cloudimport.Prop) (cloudimport.Value, bool) {
	if p.Encoded || p.Value == nil {
		return nil, false
	}
	switch v := p.Value.(type) {
	case cloudimport.Literal:
		if _, ok := schemadraft.JSONText(v.JSON); ok {
			return v, true
		}
		switch raw := string(bytes.TrimSpace(v.JSON)); raw {
		case "true", "false":
			return cloudimport.Text(raw), true
		default:
			n, err := cty.ParseNumberVal(raw)
			if err != nil {
				return nil, false
			}
			text, ok := hclconst.NumberText(n.AsBigFloat())
			if !ok {
				return nil, false
			}
			return cloudimport.Text(text), true
		}
	case cloudimport.Param, cloudimport.Ref, cloudimport.Compose:
		return v, true
	}
	return nil, false
}

// encoded lowers jsonencode(<value>), written in src: the value lowered and
// marked Encoded, so references read inside it and a draft writes it as its
// JSON text. A value holding JSON text jsonencode writes is left: the core
// encodes the members of an encoded value, not the text of one inside it.
func (l *lowering) encoded(e *hclsyntax.FunctionCallExpr, src []byte) cloudimport.Prop {
	p := l.prop(e.Args[0], src)
	if l.over {
		return cloudimport.Prop{}
	}
	if holdsEncoded(p) {
		return l.unwritable(e, src, "it is JSON text jsonencode writes of a value holding JSON text jsonencode "+
			"writes, which the draft does not encode")
	}
	p.Encoded = true
	return p
}

// holdsEncoded reports whether p or a member or an item beneath it is JSON
// text jsonencode writes.
func holdsEncoded(p cloudimport.Prop) bool {
	if p.Encoded {
		return true
	}
	return slices.ContainsFunc(p.Props, holdsEncoded) || slices.ContainsFunc(p.Items, holdsEncoded)
}

// path returns the traversal expr reads from its root, written in src: a
// traversal, an attribute or an index read after one, and an index whose key
// is a literal string or number; false for any other expression.
func (l *lowering) path(expr hclsyntax.Expression, src []byte) (hcl.Traversal, bool) {
	switch e := expr.(type) {
	case *hclsyntax.ScopeTraversalExpr:
		return e.Traversal, true
	case *hclsyntax.ParenthesesExpr:
		return l.path(e.Expression, src)
	case *hclsyntax.RelativeTraversalExpr:
		base, ok := l.path(e.Source, src)
		if !ok {
			return nil, false
		}
		return append(slices.Clone(base), e.Traversal...), true
	case *hclsyntax.IndexExpr:
		base, ok := l.path(e.Collection, src)
		if !ok {
			return nil, false
		}
		key, ok := indexKey(l.prop(e.Key, src))
		if !ok {
			return nil, false
		}
		return append(slices.Clone(base), hcl.TraverseIndex{Key: key, SrcRange: e.Key.Range()}), true
	}
	return nil, false
}

// indexKey returns the key of an index p is: a literal string or number.
func indexKey(p cloudimport.Prop) (cty.Value, bool) {
	lit, ok := p.Value.(cloudimport.Literal)
	if !ok || p.Encoded {
		return cty.NilVal, false
	}
	if s, ok := schemadraft.JSONText(lit.JSON); ok {
		return cty.StringVal(s), true
	}
	n, err := cty.ParseNumberVal(string(bytes.TrimSpace(lit.JSON)))
	if err != nil {
		return cty.NilVal, false
	}
	return n, true
}

// reference lowers the traversal tr, which expr written in src reads, as
// [scope.prop] says.
func (l *lowering) reference(tr hcl.Traversal, expr hcl.Expression, src []byte) cloudimport.Prop {
	s := l.s
	root := tr.RootName()
	if len(tr) < 2 {
		return l.deployTime(expr, src, "a reference to "+root)
	}
	name, named := attrName(tr[1])
	rest := tr[2:]
	if !named {
		return l.unwritable(expr, src, "it reads "+root+" by an index, which Terraform refuses")
	}
	switch root {
	case "var":
		if s.args == nil {
			if len(rest) > 0 {
				return l.unwritable(expr, src, "it reads a part of the variable "+name+", and the Aggregate reads a "+
					"parameter whole")
			}
			return cloudimport.Prop{Value: cloudimport.Param{Name: name}}
		}
		arg, ok := s.args[name]
		l.composed = true
		if !ok {
			return l.unwritable(expr, src, "it reads the variable "+name+s.of()+", which the module call sets no "+
				"value of")
		}
		return l.descend(arg, rest, expr, src)
	case "local":
		return l.local(name, rest, expr, src)
	case "count":
		if name != "index" || s.each == nil || s.each.Index == nil {
			return l.unwritable(expr, src, "it reads count."+name+" outside an instance of a resource "+
				"repeated by count")
		}
		return l.descend(cloudimport.Prop{Value: s.each.Index}, rest, expr, src)
	case "each":
		switch {
		case s.each == nil || s.each.Index != nil:
			return l.unwritable(expr, src, "it reads each."+name+" outside an instance of a resource repeated "+
				"by for_each")
		case name == "key":
			return l.descend(cloudimport.Prop{Value: cloudimport.Text(s.each.Key)}, rest, expr, src)
		case name == "value":
			l.composed = true
			return l.descend(s.each.Value, rest, expr, src)
		}
		return l.unwritable(expr, src, "it reads each."+name+", which Terraform does not declare")
	case "terraform":
		if name == "workspace" {
			return l.deployTime(expr, src, "the workspace name")
		}
		return l.deployTime(expr, src, "the value of terraform."+name)
	case "path":
		return l.deployTime(expr, src, "a path")
	case "self":
		return l.deployTime(expr, src, "a reference to the resource itself")
	case "data":
		dataName, ok := attrNameAt(rest, 0)
		if !ok {
			return l.unwritable(expr, src, "it reads every data source of the type "+name+" as one object, which "+
				"the draft carries as no one value")
		}
		return l.ref(s.prefix+"data."+name+"."+dataName, rest[1:], expr, src)
	case "module":
		return l.module(name, rest, expr, src)
	}
	return l.ref(s.prefix+root+"."+name, rest, expr, src)
}

// local lowers the local value name, read with the steps rest by expr
// written in src: the value of its expression, lowered where it is read; one
// larger than [cloudimport.MaxValueSize] is left.
func (l *lowering) local(name string, rest []hcl.Traverser, expr hcl.Expression, src []byte) cloudimport.Prop {
	e, ok := l.s.locals[name]
	if !ok {
		return l.unwritable(expr, src, "it reads the local value "+name+l.s.of()+", which no locals block "+
			"declares")
	}
	if at := slices.Index(l.inside, name); at >= 0 {
		chain := make([]string, 0, len(l.inside)-at+1)
		for _, n := range append(slices.Clone(l.inside[at:]), name) {
			chain = append(chain, "local."+n)
		}
		return l.unwritable(expr, src, "it reads the local value "+name+", which reads itself through "+
			strings.Join(chain, ", ")+", a cycle Terraform refuses")
	}
	l.inside = append(l.inside, name)
	l.composed = true
	p := l.prop(e, l.s.srcOf(e))
	l.inside = l.inside[:len(l.inside)-1]
	switch {
	case l.over:
		return cloudimport.Prop{}
	case cloudimport.PropSize(p) > cloudimport.MaxValueSize:
		return l.unwritable(expr, src, "it reads the local value "+name+", "+cloudimport.TooLarge())
	}
	return l.descend(p, rest, expr, src)
}

// module lowers module.<call> read with the steps rest by expr written in
// src: an index right after the call selects the instance its key names; the
// output the next step names is the value it holds in that instance where the
// call is a local module, and otherwise a reference to that output of the
// module node's instance, "<id>-<key>".
func (l *lowering) module(call string, rest []hcl.Traverser, expr hcl.Expression, src []byte) cloudimport.Prop {
	key, indexed := "", false
	if len(rest) > 0 {
		if idx, ok := rest[0].(hcl.TraverseIndex); ok {
			if key, ok = keyText(idx.Key); !ok {
				return l.unwritable(expr, src, "it reads an instance of the module call "+call+" by a key that is "+
					"no string or number")
			}
			indexed, rest = true, rest[1:]
		}
	}
	out, ok := attrNameAt(rest, 0)
	if !ok {
		return l.unwritable(expr, src, "it reads every output of the module call "+call+" as one object, which "+
			"the draft carries as no one value")
	}
	if l.s.outputs != nil {
		if p, local := l.s.outputs(call, key, indexed, out); local {
			l.composed = true
			return l.descend(p, rest[1:], expr, src)
		}
	}
	id := l.s.prefix + "module." + call
	if indexed {
		id += "-" + key
	}
	return l.ref(id, rest, expr, src)
}

// ref returns a reference to the node id read with the steps rest by expr
// written in src: an index right after it selects the instance its key
// names, "<id>-<key>", and each step after names an attribute, an index
// written in decimal.
func (l *lowering) ref(id string, rest []hcl.Traverser, expr hcl.Expression, src []byte) cloudimport.Prop {
	if len(rest) > 0 {
		if idx, ok := rest[0].(hcl.TraverseIndex); ok {
			key, ok := keyText(idx.Key)
			if !ok {
				return l.unwritable(expr, src, "it reads an instance of "+id+" by a key that is no string or number")
			}
			id, rest = id+"-"+key, rest[1:]
		}
	}
	var attr []string
	for _, step := range rest {
		seg, ok := stepText(step)
		if !ok {
			return l.unwritable(expr, src, "it reads an attribute of "+id+" by a key that is no string or number")
		}
		attr = append(attr, seg)
	}
	return cloudimport.Prop{Value: cloudimport.Ref{Node: id, Attr: attr}}
}

// descend reads the part of p the steps rest name, which expr written in src
// reads: a member of an object, an item of a list, a member or an item of a
// literal, and an attribute of a reference, an index right after a node
// selecting its instance. A part p does not hold, and a part of a parameter,
// composed text or JSON text, is left; a part of text left already is left
// for what that text owes, as the text reading the part.
func (l *lowering) descend(p cloudimport.Prop, rest []hcl.Traverser, expr hcl.Expression, src []byte) cloudimport.Prop {
	for _, step := range rest {
		seg, ok := stepText(step)
		if !ok {
			return l.unwritable(expr, src, "it reads a part of a value by a key that is no string or number")
		}
		_, isIndex := step.(hcl.TraverseIndex)
		if o, left := p.Value.(cloudimport.Opaque); left && !p.Encoded {
			return l.unwritable(expr, src, o.Owed)
		}
		next, ok := part(p, seg, isIndex)
		if !ok {
			return l.unwritable(expr, src, "it reads the part "+seg+" of a value that holds none, reading "+
				l.s.reads(expr))
		}
		p = next
	}
	return p
}

// part returns the member or item seg names of p, false where p holds none.
func part(p cloudimport.Prop, seg string, isIndex bool) (cloudimport.Prop, bool) {
	switch {
	case p.Encoded:
		return cloudimport.Prop{}, false
	case p.Value != nil:
		switch v := p.Value.(type) {
		case cloudimport.Ref:
			if isIndex && len(v.Attr) == 0 {
				return cloudimport.Prop{Value: cloudimport.Ref{Node: v.Node + "-" + seg}}, true
			}
			return cloudimport.Prop{Value: cloudimport.Ref{Node: v.Node, Attr: append(slices.Clone(v.Attr), seg)}}, true
		case cloudimport.Literal:
			raw, ok := literalPart(v.JSON, seg)
			if !ok {
				return cloudimport.Prop{}, false
			}
			return literalProp(raw), true
		}
		return cloudimport.Prop{}, false
	case len(p.Props) > 0:
		for _, m := range p.Props {
			if m.Name == seg {
				return m, true
			}
		}
	case len(p.Items) > 0:
		if i, err := strconv.Atoi(seg); err == nil && i >= 0 && i < len(p.Items) {
			return p.Items[i], true
		}
	}
	return cloudimport.Prop{}, false
}

// literalProp returns the property a member or an item of a literal, raw,
// is: text as text, any other value its literal.
func literalProp(raw json.RawMessage) cloudimport.Prop {
	if s, ok := schemadraft.JSONText(raw); ok {
		return cloudimport.Prop{Value: cloudimport.Text(s)}
	}
	return cloudimport.Prop{Value: cloudimport.Literal{JSON: raw}}
}

// literalPart returns the member of a JSON object, or the item of a JSON
// array, seg names in raw.
func literalPart(raw json.RawMessage, seg string) (json.RawMessage, bool) {
	for _, e := range importer.ObjectEntries(raw) {
		if e.Key == seg {
			return e.Value, true
		}
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil, false
	}
	if i, err := strconv.Atoi(seg); err == nil && i >= 0 && i < len(items) {
		return items[i], true
	}
	return nil, false
}

// attrName returns the name an attribute step reads.
func attrName(step hcl.Traverser) (string, bool) {
	a, ok := step.(hcl.TraverseAttr)
	return a.Name, ok
}

// attrNameAt returns the name the attribute step at i of steps reads.
func attrNameAt(steps []hcl.Traverser, i int) (string, bool) {
	if i >= len(steps) {
		return "", false
	}
	return attrName(steps[i])
}

// stepText returns what a step reads: an attribute's name, an index's key.
func stepText(step hcl.Traverser) (string, bool) {
	switch s := step.(type) {
	case hcl.TraverseAttr:
		return s.Name, true
	case hcl.TraverseIndex:
		return keyText(s.Key)
	}
	return "", false
}

// keyText returns an index's key as text: a string as it is, a number in
// decimal ([hclconst.NumberText]).
func keyText(key cty.Value) (string, bool) {
	if key.IsNull() || !key.IsKnown() {
		return "", false
	}
	switch key.Type() {
	case cty.String:
		return key.AsString(), true
	case cty.Number:
		return hclconst.NumberText(key.AsBigFloat())
	}
	return "", false
}

// literalOf returns the literal a native expression written in src is where
// it reads no variable and [hclconst.Evaluable] holds of it, which HCL's
// Value with no context then evaluates, as [literal] writes it; isLiteral is
// false for any other expression, which is not evaluated, and ok false for a
// literal [literal] does not write.
func literalOf(expr hclsyntax.Expression, src []byte) (lit cloudimport.Literal, isLiteral, ok bool) {
	if len(expr.Variables()) > 0 || !hclconst.Evaluable(expr) {
		return cloudimport.Literal{}, false, false
	}
	v, diags := expr.Value(nil)
	if diags.HasErrors() {
		return cloudimport.Literal{}, false, false
	}
	lit, ok = literal(v, textAt(src, expr.Range()))
	return lit, true, ok
}

// evaluate returns the value HCL's Value with no context gives expr, as
// Terraform reads a value it evaluates with none; false where it does not
// evaluate, and where expr, of the native syntax, is one [hclconst.Evaluable]
// does not hold of, which is not evaluated. An expression of the JSON syntax
// is evaluated: with no context, HCL reads its strings as written, never as
// templates, and computes nothing.
func evaluate(expr hcl.Expression) (cty.Value, bool) {
	if native, ok := expr.(hclsyntax.Expression); ok && !hclconst.Evaluable(native) {
		return cty.NilVal, false
	}
	v, diags := expr.Value(nil)
	if diags.HasErrors() {
		return cty.NilVal, false
	}
	return v, true
}

// holdsCall reports whether expr calls a function, which Terraform refuses
// where it evaluates a value with no context.
func holdsCall(expr hclsyntax.Expression) bool {
	found := false
	_ = hclsyntax.VisitAll(expr, func(n hclsyntax.Node) hcl.Diagnostics {
		if _, ok := n.(*hclsyntax.FunctionCallExpr); ok {
			found = true
		}
		return nil
	})
	return found
}

// numberPastBound says why a number is left: its decimal text would not be
// bounded.
var numberPastBound = fmt.Sprintf("it is a number whose binary exponent passes %d either way, and the draft "+
	"writes no number that large or that small", hclconst.MaxNumberExponent)

// jsonNumber matches a number token JSON reads.
var jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// literal returns the literal v is, where token is the source text writing
// it: text through [cloudimport.Text]; a number as token where token is a
// number JSON reads, so it is exact as written, and otherwise in decimal
// through [hclconst.NumberText]; a boolean; null; a list's items and a
// map's or an object's members, in cty's order, each so. It is false for a
// value not wholly known and for a computed number past
// [hclconst.MaxNumberExponent].
func literal(v cty.Value, token string) (cloudimport.Literal, bool) {
	raw, ok := literalRaw(v, token)
	return cloudimport.Literal{JSON: raw}, ok
}

// literalRaw returns the JSON v is, as [literal] writes it.
func literalRaw(v cty.Value, token string) (json.RawMessage, bool) {
	switch t := v.Type(); {
	case !v.IsWhollyKnown():
		return nil, false
	case v.IsNull():
		return json.RawMessage("null"), true
	case t == cty.String:
		return cloudimport.Text(v.AsString()).JSON, true
	case t == cty.Number:
		if jsonNumber.MatchString(token) {
			return json.RawMessage(token), true
		}
		text, ok := hclconst.NumberText(v.AsBigFloat())
		return json.RawMessage(text), ok
	case t == cty.Bool:
		return json.RawMessage(strconv.FormatBool(v.True())), true
	case t.IsObjectType() || t.IsMapType():
		var b bytes.Buffer
		b.WriteByte('{')
		for it, i := v.ElementIterator(), 0; it.Next(); i++ {
			k, e := it.Element()
			raw, ok := literalRaw(e, "")
			if !ok {
				return nil, false
			}
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(importer.String(k.AsString()))
			b.WriteByte(':')
			b.Write(raw)
		}
		b.WriteByte('}')
		return b.Bytes(), true
	case t.IsListType() || t.IsTupleType() || t.IsSetType():
		var b bytes.Buffer
		b.WriteByte('[')
		for it, i := v.ElementIterator(), 0; it.Next(); i++ {
			_, e := it.Element()
			raw, ok := literalRaw(e, "")
			if !ok {
				return nil, false
			}
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(raw)
		}
		b.WriteByte(']')
		return b.Bytes(), true
	}
	return nil, false
}

// literalJSON returns the JSON p writes where every value it holds is a
// literal: an object's members in the order written, a list's items in
// order; false otherwise.
func literalJSON(p cloudimport.Prop) (json.RawMessage, bool) {
	switch {
	case p.Encoded:
		return nil, false
	case p.Value != nil:
		lit, ok := p.Value.(cloudimport.Literal)
		return lit.JSON, ok
	case len(p.Props) > 0:
		var b bytes.Buffer
		b.WriteByte('{')
		for i, m := range p.Props {
			raw, ok := literalJSON(m)
			if !ok {
				return nil, false
			}
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(importer.String(m.Name))
			b.WriteByte(':')
			b.Write(raw)
		}
		b.WriteByte('}')
		return b.Bytes(), true
	case len(p.Items) > 0:
		var b bytes.Buffer
		b.WriteByte('[')
		for i, item := range p.Items {
			raw, ok := literalJSON(item)
			if !ok {
				return nil, false
			}
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(raw)
		}
		b.WriteByte(']')
		return b.Bytes(), true
	}
	return nil, false
}

// deployTime leaves expr, written in src, as text Terraform evaluates when
// it applies the configuration: kind names what it is, and its Owed what it
// reads.
func (l *lowering) deployTime(expr hcl.Expression, src []byte, kind string) cloudimport.Prop {
	return l.unwritable(expr, src, "it is "+kind+" Terraform evaluates when it applies the configuration, reading "+
		l.s.reads(expr)+", which a Recipe would write as literal text")
}

// unwritable leaves expr, written in src, for the author: text for the
// terraform target the draft does not write, owing why.
func (l *lowering) unwritable(expr hcl.Expression, src []byte, why string) cloudimport.Prop {
	return cloudimport.Prop{Value: cloudimport.Opaque{Text: exprText(expr, src), Target: formatName, Owed: why}}
}

// leftAt leaves the value written at rng in src for the author, as
// [lowering.unwritable] leaves an expression.
func (l *lowering) leftAt(rng hcl.Range, src []byte, why string) cloudimport.Prop {
	return cloudimport.Prop{Value: cloudimport.Opaque{Text: textAt(src, rng), Target: formatName, Owed: why}}
}

// exprText returns the text of expr as the source writes it: the bytes of
// src its range covers, and for an expression of the JSON syntax the string
// it writes, which Terraform reads as a template.
func exprText(expr hcl.Expression, src []byte) string {
	if _, native := expr.(hclsyntax.Expression); !native {
		if v, diags := expr.Value(nil); !diags.HasErrors() && v.IsKnown() && !v.IsNull() && v.Type() == cty.String {
			return v.AsString()
		}
	}
	return textAt(src, expr.Range())
}

// textAt returns the bytes of src rng covers, empty where src holds none.
func textAt(src []byte, rng hcl.Range) string {
	if rng.Start.Byte < 0 || rng.End.Byte > len(src) || rng.Start.Byte > rng.End.Byte {
		return ""
	}
	return string(src[rng.Start.Byte:rng.End.Byte])
}

// reads names what expr reads, each once, in the order written: the
// variables, local values, resources, data sources, module outputs and
// instance values its traversals start from; "only the literals it is written
// with" where it reads none.
func (s *scope) reads(expr hcl.Expression) string {
	var out []string
	for _, tr := range expr.Variables() {
		if d := s.describe(tr); !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return "only the literals it is written with"
	}
	return strings.Join(out, ", ")
}

// describe names what a traversal reads.
func (s *scope) describe(tr hcl.Traversal) string {
	root := tr.RootName()
	name, named := attrNameAt(tr, 1)
	if !named {
		return root
	}
	switch root {
	case "var":
		return "the variable " + name + s.of()
	case "local":
		return "the local value " + name + s.of()
	case "count", "each", "path", "terraform":
		return root + "." + name
	case "self":
		return "self"
	case "data":
		if dataName, ok := attrNameAt(tr, 2); ok {
			return "the data source " + s.prefix + "data." + name + "." + dataName
		}
		return "the data sources of the type " + name
	case "module":
		if out, ok := attrNameAt(tr, 2); ok {
			return "the output " + out + " of " + s.prefix + "module." + name
		}
		return s.prefix + "module." + name
	}
	return "the resource " + s.prefix + root + "." + name
}

// of names the module call the scope is an instance of, after what it
// declares: empty at the root.
func (s *scope) of() string {
	if s.prefix == "" {
		return ""
	}
	return " of " + strings.TrimSuffix(s.prefix, ".")
}
