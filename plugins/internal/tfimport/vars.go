// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"path"
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/draftyaml"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/hclconst"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// variableSchema reads what a variable block declares.
var variableSchema = &hcl.BodySchema{
	Attributes: []hcl.AttributeSchema{
		{Name: "type"}, {Name: "default"}, {Name: "description"}, {Name: "sensitive"}, {Name: "nullable"},
	},
	Blocks: []hcl.BlockHeaderSchema{{Type: "validation"}},
}

// variables is what the reader reads of the root module's variables and of
// the variable files beside it.
type variables struct {
	// Params are the parameters the root module's variables are, in the
	// order it declares them.
	Params []cloudimport.Parameter
	// Notes name what of the variables the draft does not carry, each a line
	// of the comment opening the Aggregate.
	Notes []string
	// Read are the variable files read, in the order read, and NotRead the
	// variable files the import was handed and did not read, in name order.
	Read, NotRead []string
}

// readParams returns the parameters the root module's variables are, each
// supplied the value the variable files Terraform reads beside it give it,
// the notes naming what of them the draft does not carry, and the variable
// files read and not read.
//
// A parameter takes the variable's type as the core reads a parameter's type
// — string, number and bool as written; list, set and tuple types list; map
// types map; object types object; any, and no type, none —, its description,
// its default where it is a literal, and Secure where it is sensitive. A
// variable's default and description are read with no evaluation context, as
// Terraform reads them: in a .tf.json file a string is the text it writes,
// never a template. A default of null is the literal null, the variable being
// optional; a default written as an expression is kept as text the draft does
// not write, which the Aggregate's parameter names in its comment as not
// carried. nullable = false and a validation block are named in a note, not
// carried.
//
// vars are the files the import is handed: the variable files directly in
// root's directory among them are read in the order [varFiles] gives, *.tfvars
// through the host's hcl parser and *.tfvars.json through its json parser,
// a later file's value winning. Several variable files Terraform reads only
// where a command names one are none read, with a parameter-files-not-read
// warning naming them; a value for a variable root does not declare, and a
// value the import does not read ([unreadValues]), are not read, with a
// value-not-carried warning naming each. A variable file that does not parse,
// or a *.tfvars file giving a variable a value reading a variable or calling
// a function, halts with the importer kit's parse-failed, as Terraform
// refuses it. A null
// value is the literal null for a variable Terraform reads null into, and
// leaves the default of one declared nullable = false, as Terraform does.
func readParams(root *config, vars []file, parse cloudimport.ParseFunc) (variables, []aggrega.Diagnostic) {
	var out variables
	var strict map[string]bool
	var diags []aggrega.Diagnostic
	out.Params, out.Notes, strict, diags = declaredParams(root)
	read, others := varFiles(root.Dir, vars)
	if len(others) > 0 {
		diags = append(diags, cloudimport.Report(cloudimport.CodeParameterFilesNotRead, "the root module's directory "+
			"holds several variable files Terraform reads only where a command names one, "+
			strings.Join(others, ", ")+", and the import reads none of them, as one import drafts one Release for "+
			"one environment: leave beside the configuration only the one whose values the Release takes, or "+
			"rename it to end in .auto.tfvars"))
	}
	for _, f := range read {
		out.Read = append(out.Read, f.Name)
		diags = append(diags, supply(out.Params, strict, f, parse)...)
	}
	for _, f := range vars {
		if k := classify(f.Name); (k == kindVarsAuto || k == kindVarsOther) && !slices.Contains(out.Read, f.Name) {
			out.NotRead = append(out.NotRead, f.Name)
		}
	}
	slices.Sort(out.NotRead)
	return out, diags
}

// varFiles returns the variable files directly in the directory dir that
// Terraform reads when it applies the configuration there, in the order it
// reads them — terraform.tfvars, terraform.tfvars.json, then each
// *.auto.tfvars and *.auto.tfvars.json file in lexical order, then the one
// other *.tfvars or *.tfvars.json file, read last as a command naming it
// reads it — and, where the directory holds several such other files, their
// names, in lexical order, none of them read.
func varFiles(dir string, files []file) ([]file, []string) {
	dir = path.Clean(dir)
	var auto, other []file
	for _, f := range files {
		if path.Dir(f.Name) != dir {
			continue
		}
		switch classify(f.Name) {
		case kindVarsAuto:
			auto = append(auto, f)
		case kindVarsOther:
			other = append(other, f)
		}
	}
	rank := func(f file) int {
		switch path.Base(f.Name) {
		case "terraform.tfvars":
			return 0
		case "terraform.tfvars.json":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(auto, func(a, b file) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(path.Base(a.Name), path.Base(b.Name))
	})
	if len(other) == 1 {
		return append(auto, other[0]), nil
	}
	var names []string
	for _, f := range other {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	return auto, names
}

// declaredParams returns the parameters the variable blocks of root declare,
// in order, the notes naming what of them the draft does not carry, and the
// names of those declared nullable = false.
func declaredParams(root *config) ([]cloudimport.Parameter, []string, map[string]bool, []aggrega.Diagnostic) {
	var diags []aggrega.Diagnostic
	var params []cloudimport.Parameter
	var notes []string
	strict := map[string]bool{}
	s := &scope{cfg: root}
	for _, b := range root.Blocks {
		if b.Kind != "variable" || len(b.Labels) != 1 {
			continue
		}
		name := b.Labels[0]
		p := cloudimport.Parameter{Name: name}
		content, _, _ := b.Body.PartialContent(variableSchema)
		if content == nil {
			params = append(params, p)
			continue
		}
		if a, ok := content.Attributes["type"]; ok {
			p.Type = typeName(a.Expr)
		}
		if a, ok := content.Attributes["description"]; ok {
			p.Description = descriptionOf(a.Expr)
		}
		if a, ok := content.Attributes["default"]; ok {
			var why string
			p.Default, why = typedValue(name, p.Type, s.defaultOf(a.Expr), "its default in "+b.File)
			if why != "" {
				d := cloudimport.Report(cloudimport.CodeValueNotCarried, why)
				d.SourceRef = b.File
				diags = append(diags, d)
			}
		}
		if a, ok := content.Attributes["sensitive"]; ok {
			p.Secure, _ = boolOf(a.Expr)
		}
		if a, ok := content.Attributes["nullable"]; ok {
			if nullable, written := boolOf(a.Expr); written && !nullable {
				strict[name] = true
				notes = append(notes, "The variable "+draftyaml.Comment(name)+" declares nullable = false, which the "+
					"draft does not carry: Terraform reads a null value given it as its default.")
			}
		}
		switch n := len(content.Blocks.OfType("validation")); {
		case n == 1:
			notes = append(notes, "The variable "+draftyaml.Comment(name)+" validates its value in a validation "+
				"block, whose condition the draft does not carry.")
		case n > 1:
			notes = append(notes, "The variable "+draftyaml.Comment(name)+" validates its value in validation "+
				"blocks, whose conditions the draft does not carry.")
		}
		params = append(params, p)
	}
	return params, notes, strict, diags
}

// writtenAsExpression is why a variable's default that reads something or
// calls a function is not carried.
const writtenAsExpression = "it is a default written as an expression, and Terraform reads a variable's default " +
	"only as a literal value"

// defaultOf returns the default a variable declares by expr, read with no
// evaluation context as Terraform reads it: in a .tf.json file the value as
// written ([verbatim]); in a .tf file the literal it lowers to, null among
// them. A default reading something or calling a function is text the draft
// does not write, as Terraform refuses it; any other default the lowering
// leaves — one it does not evaluate ahead of time, or past its budget or a
// bound — keeps what that lowering owes.
func (s *scope) defaultOf(expr hcl.Expression) cloudimport.Value {
	src := s.srcOf(expr)
	native, isNative := expr.(hclsyntax.Expression)
	if !isNative {
		if raw, ok := verbatim(expr, src); ok {
			return cloudimport.Literal{JSON: raw}
		}
		return cloudimport.Opaque{Text: exprText(expr, src), Target: formatName, Owed: "it is a default the import " +
			"does not read as a literal value"}
	}
	v, _ := s.lower(expr)
	if lit, ok := v.(cloudimport.Literal); ok {
		return lit
	}
	if o, left := v.(cloudimport.Opaque); left && len(native.Variables()) == 0 && !holdsCall(native) {
		return o
	}
	return cloudimport.Opaque{Text: exprText(expr, src), Target: formatName, Owed: writtenAsExpression}
}

// typedValue returns the literal v as the variable type typ holds it, as
// Terraform converts a value to the type a variable declares: text that is a
// number is that number, its digits as written, for a number; text that is
// true or false is that boolean, for a bool; a number or a boolean is its text,
// for a string. A value of a type Terraform converts no further, null, and a
// value that is not a literal are returned as they are. Text a number or a
// bool declares and Terraform cannot convert, which it refuses, is not
// carried: the value returned is nil and the text names why, as the
// value-not-carried warning gives it.
func typedValue(name, typ string, v cloudimport.Value, where string) (cloudimport.Value, string) {
	lit, ok := v.(cloudimport.Literal)
	if !ok {
		return v, ""
	}
	text, isText := schemadraft.JSONText(lit.JSON)
	raw := bytes.TrimSpace(lit.JSON)
	switch {
	case typ == "string" && !isText && (jsonNumber.Match(raw) || string(raw) == "true" || string(raw) == "false"):
		return cloudimport.Text(string(raw)), ""
	case !isText:
		return v, ""
	case typ == "number":
		if n, err := cty.ParseNumberVal(text); err == nil {
			if converted, ok := literalRaw(n, text); ok {
				return cloudimport.Literal{JSON: converted}, ""
			}
		}
		return nil, "the variable " + name + " is a number and " + where + " gives it the value " + string(lit.JSON) +
			", which is no number, so it is not carried: write a whole or decimal number such as 300 or 0.5"
	case typ == "bool":
		if text == "true" || text == "false" {
			return cloudimport.Literal{JSON: json.RawMessage(text)}, ""
		}
		return nil, "the variable " + name + " is a bool and " + where + " gives it the value " + string(lit.JSON) +
			", which is neither true nor false, so it is not carried: write true or false"
	}
	return v, ""
}

// verbatim returns the JSON value an expression of the JSON syntax, written
// in src, is read as with no evaluation context: an object's members and an
// array's items in the order written, a string as the text it writes, never
// a template, and a number as its token; false where it does not evaluate.
func verbatim(expr hcl.Expression, src []byte) (json.RawMessage, bool) {
	if pairs, diags := hcl.ExprMap(expr); !diags.HasErrors() {
		var b bytes.Buffer
		b.WriteByte('{')
		for i, p := range pairs {
			k, kd := p.Key.Value(nil)
			raw, ok := verbatim(p.Value, src)
			if kd.HasErrors() || k.IsNull() || !k.IsKnown() || k.Type() != cty.String || !ok {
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
	}
	if items, diags := hcl.ExprList(expr); !diags.HasErrors() {
		var b bytes.Buffer
		b.WriteByte('[')
		for i, item := range items {
			raw, ok := verbatim(item, src)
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
	v, ok := evaluate(expr)
	if !ok {
		return nil, false
	}
	return literalRaw(v, textAt(src, expr.Range()))
}

// typeName returns the type a variable's type constraint expr is, as the
// core reads a parameter's type: string, number or bool; list for a list, a
// set or a tuple; map for a map; object for an object; empty for any and for
// a type Terraform does not name. A .tf.json file writes the constraint as
// text, which HCL reads as the same keyword or call.
func typeName(expr hcl.Expression) string {
	name := hcl.ExprAsKeyword(expr)
	if call, diags := hcl.ExprCall(expr); name == "" && !diags.HasErrors() {
		name = call.Name
	}
	switch name {
	case "string", "number", "bool":
		return name
	case "list", "set", "tuple":
		return "list"
	case "map", "object":
		return name
	}
	return ""
}

// descriptionOf returns the text a variable's description expr writes, read
// with no evaluation context as Terraform reads it: in a .tf file a template
// of literal text, its escapes read, and in a .tf.json file the string as
// written, never a template; empty where it writes none.
func descriptionOf(expr hcl.Expression) string {
	if _, native := expr.(hclsyntax.Expression); native {
		text, _ := literalString(expr)
		return text
	}
	v, ok := evaluate(expr)
	if !ok || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
		return ""
	}
	return v.AsString()
}

// boolOf returns the boolean expr writes as a literal; false where it writes
// none.
func boolOf(expr hcl.Expression) (value, written bool) {
	v, ok := evaluate(expr)
	if !ok || v.IsNull() || !v.IsKnown() || v.Type() != cty.Bool {
		return false, false
	}
	return v.True(), true
}

// supply supplies each parameter of params the value the variable file f
// gives it, parsed by the host's parser of its syntax, and returns what it
// reports; strict names the variables declared nullable = false. A value the
// import does not read ([unreadValues]) is not supplied, and value-not-carried
// names it with the reason the file's syntax admits: in a .tfvars.json file, a
// number past the bound alone.
func supply(params []cloudimport.Parameter, strict map[string]bool, f file, parse cloudimport.ParseFunc) []aggrega.Diagnostic {
	syntax := "hcl"
	if strings.HasSuffix(f.Name, ".json") {
		syntax = "json"
	}
	tree, err := parse(syntax, f.Bytes)
	var unread map[string]string
	if err == nil {
		unread, err = unreadValues(f, syntax, tree)
	}
	if err != nil {
		return []aggrega.Diagnostic{importer.ParseFailed(aggrega.ImportSource{Name: f.Name}, formatName, err)}
	}
	if !schemadraft.IsJSONObject(tree) {
		d := cloudimport.Report(cloudimport.CodeValueNotCarried, "the variable file "+f.Name+" holds no values by "+
			"variable name, so it is not read: write each value as name = value")
		d.SourceRef = f.Name
		return []aggrega.Diagnostic{d}
	}
	var diags []aggrega.Diagnostic
	for _, e := range importer.ObjectEntries(tree) {
		i := slices.IndexFunc(params, func(p cloudimport.Parameter) bool { return p.Name == e.Key })
		var why string
		switch {
		case i < 0:
			why = "sets the variable " + e.Key + ", which the root module declares no variable of, so it is not read: " +
				"remove it from the file, or declare the variable"
		case unread[e.Key] != "" && syntax == "json":
			why = "gives the variable " + e.Key + " a value holding " + unread[e.Key] + ", which the import does " +
				"not read, so it is not supplied: write each number within that bound"
		case unread[e.Key] != "":
			why = "gives the variable " + e.Key + " a value holding " + unread[e.Key] + ", which the import does " +
				"not evaluate ahead of time, so it is not supplied: write its value as a literal"
		}
		if why != "" {
			d := cloudimport.Report(cloudimport.CodeValueNotCarried, "the variable file "+f.Name+" "+why)
			d.SourceRef = f.Name
			diags = append(diags, d)
			continue
		}
		v := suppliedValue(e.Value)
		if lit, ok := v.(cloudimport.Literal); ok && string(lit.JSON) == "null" && strict[e.Key] {
			v = nil
		}
		typed, why := typedValue(e.Key, params[i].Type, v, "the variable file "+f.Name)
		if why != "" {
			d := cloudimport.Report(cloudimport.CodeValueNotCarried, why)
			d.SourceRef = f.Name
			diags = append(diags, d)
		}
		params[i].Supplied = typed
	}
	return diags
}

// unreadValues returns the variables the variable file f, of the syntax
// given and read by the host's parser into tree, gives a value the import
// does not read, by name, each with what makes it so, or why Terraform refuses
// the file. Alike in either
// syntax, a value holding a number whose binary exponent passes
// [hclconst.MaxNumberExponent], at the top of it or anywhere inside it, is not
// read, as the draft writes no such number. In a *.tfvars file, read from its
// own bytes with HCL's parser, a value reading a variable or calling a
// function, or a block, is refused, as Terraform refuses it, naming the
// variable and where it is written; any other value [hclconst.Constant] does
// not hold of — an operation, a conditional, a for expression, a splat, a
// template directive, a template interpolated in a template, an index over a
// computed value — is not read, as the import evaluates it no more than the
// host's parser does, which writes it as its source text; and a value
// Terraform cannot evaluate with no context is refused. Terraform reads a
// *.tfvars.json file's values as written, so they are read so. Each value not
// read is given what makes it so, as [hclconst.Refusal] names it.
func unreadValues(f file, syntax string, tree json.RawMessage) (map[string]string, error) {
	unread := map[string]string{}
	if syntax == "json" {
		for _, e := range importer.ObjectEntries(tree) {
			if !jsonNumbersWithinBound(e.Value) {
				unread[e.Key] = hclconst.NumberPastTheBound
			}
		}
		return unread, nil
	}
	parsed, diags := hclsyntax.ParseConfig(f.Bytes, f.Name, hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return nil, diags
	}
	attrs, diags := parsed.Body.JustAttributes()
	if diags.HasErrors() {
		return nil, diags
	}
	for _, a := range byOffset(attrs) {
		native, ok := a.Expr.(hclsyntax.Expression)
		switch {
		case !ok:
			continue
		case len(native.Variables()) > 0 || holdsCall(native):
			return nil, fmt.Errorf("the variable %s is given a value that is no literal, reading a variable or "+
				"calling a function, which a variable file cannot hold: %s", a.Name, native.Range())
		case !hclconst.Constant(native):
			unread[a.Name] = hclconst.Refusal(native)
			continue
		}
		if _, diags := native.Value(nil); diags.HasErrors() {
			return nil, fmt.Errorf("the variable %s is given a value Terraform cannot evaluate: %s", a.Name,
				diags.Error())
		}
	}
	return unread, nil
}

// jsonNumbersWithinBound reports whether every number the JSON raw holds, at
// any depth, is within [hclconst.MaxNumberExponent], reading each number's
// token and writing none in decimal.
func jsonNumbersWithinBound(raw json.RawMessage) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if err != nil {
			return true
		}
		n, ok := tok.(json.Number)
		if !ok {
			continue
		}
		f, _, err := big.ParseFloat(n.String(), 10, 512, big.ToNearestEven)
		if err != nil || !hclconst.NumberWithinBound(f) {
			return false
		}
	}
}

// suppliedValue returns the value a variable file writes as raw: text
// through [cloudimport.Text], and any other value, null among them, as its
// compact JSON.
func suppliedValue(raw json.RawMessage) cloudimport.Value {
	if s, ok := schemadraft.JSONText(raw); ok {
		return cloudimport.Text(s)
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil {
		return nil
	}
	return cloudimport.Literal{JSON: compact.Bytes()}
}
