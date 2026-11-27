// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"bytes"
	"encoding/json"
	"path"
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/draftyaml"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
	"github.com/hashicorp/hcl/v2"
	"github.com/zclconf/go-cty/cty"
)

// variableSchema reads what a variable block declares.
var variableSchema = &hcl.BodySchema{
	Attributes: []hcl.AttributeSchema{
		{Name: "type"}, {Name: "default"}, {Name: "description"}, {Name: "sensitive"}, {Name: "nullable"},
	},
	Blocks: []hcl.BlockHeaderSchema{{Type: "validation"}},
}

// readParams returns the parameters the root module's variables are, in the
// order root declares them, each supplied the value the variable files
// Terraform reads beside it give it, and the notes naming what of them the
// draft does not carry, for the comment opening the Aggregate.
//
// A parameter takes the variable's type as the core reads a parameter's type
// — string, number and bool as written; list, set and tuple types list; map
// types map; object types object; any, and no type, none —, its description,
// its default where it is a literal, and Secure where it is sensitive. A
// default written as an expression is kept as text the draft does not write,
// which the Aggregate's parameter names in its comment as not carried; a
// default of null, Terraform's mark of a variable with no value, is none.
// nullable = false and a validation block are named in a note, not carried.
//
// vars are the files the import is handed: the variable files directly in
// root's directory among them are read in the order [varFiles] gives, *.tfvars
// through the host's hcl parser and *.tfvars.json through its json parser,
// as Terraform admits only literal values in them, a later file's value
// winning. Several variable files Terraform reads only where a command names
// one are none read, with a parameter-files-not-read warning naming them; a
// value for a variable root does not declare is not read, with a
// value-not-carried warning naming it; and a variable file that does not
// parse halts with the importer kit's parse-failed, as Terraform refuses it.
// A null value leaves the variable to its default.
func readParams(root *config, vars []file, parse cloudimport.ParseFunc) ([]cloudimport.Parameter, []string,
	[]aggrega.Diagnostic) {
	params, notes := declaredParams(root)
	read, notRead := varFiles(root.Dir, vars)
	var diags []aggrega.Diagnostic
	if len(notRead) > 0 {
		diags = append(diags, cloudimport.Report(cloudimport.CodeParameterFilesNotRead, "the root module's directory "+
			"holds several variable files Terraform reads only where a command names one, "+
			strings.Join(notRead, ", ")+", and the import reads none of them, as one import drafts one Release for "+
			"one environment: leave beside the configuration only the one whose values the Release takes, or "+
			"rename it to end in .auto.tfvars"))
	}
	for _, f := range read {
		diags = append(diags, supply(params, f, parse)...)
	}
	return params, notes, diags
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
// in order, and the notes naming what of them the draft does not carry.
func declaredParams(root *config) ([]cloudimport.Parameter, []string) {
	var params []cloudimport.Parameter
	var notes []string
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
			p.Description, _ = literalString(a.Expr)
		}
		if a, ok := content.Attributes["default"]; ok {
			p.Default = s.defaultOf(a.Expr)
		}
		if a, ok := content.Attributes["sensitive"]; ok {
			p.Secure, _ = boolOf(a.Expr)
		}
		if a, ok := content.Attributes["nullable"]; ok {
			if nullable, written := boolOf(a.Expr); written && !nullable {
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
	return params, notes
}

// defaultOf returns the default a variable declares by expr: its literal, or
// text the draft does not write where it is written as an expression, which
// Terraform refuses; nil for null.
func (s *scope) defaultOf(expr hcl.Expression) cloudimport.Value {
	v, _ := s.lower(expr)
	lit, ok := v.(cloudimport.Literal)
	switch {
	case ok && string(bytes.TrimSpace(lit.JSON)) == "null":
		return nil
	case ok:
		return lit
	}
	return cloudimport.Opaque{Text: exprText(expr, s.srcOf(expr)), Target: formatName, Owed: "it is a default " +
		"written as an expression, and Terraform reads a variable's default only as a literal value"}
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

// boolOf returns the boolean expr writes as a literal; false where it writes
// none.
func boolOf(expr hcl.Expression) (value, written bool) {
	v, diags := expr.Value(nil)
	if diags.HasErrors() || v.IsNull() || !v.IsKnown() || v.Type() != cty.Bool {
		return false, false
	}
	return v.True(), true
}

// supply supplies each parameter of params the value the variable file f
// gives it, parsed by the host's parser of its syntax, and returns what it
// reports.
func supply(params []cloudimport.Parameter, f file, parse cloudimport.ParseFunc) []aggrega.Diagnostic {
	syntax := "hcl"
	if strings.HasSuffix(f.Name, ".json") {
		syntax = "json"
	}
	tree, err := parse(syntax, f.Bytes)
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
		if i < 0 {
			d := cloudimport.Report(cloudimport.CodeValueNotCarried, "the variable file "+f.Name+" sets the variable "+
				e.Key+", which the root module declares no variable of, so it is not read: remove it from the file, "+
				"or declare the variable")
			d.SourceRef = f.Name
			diags = append(diags, d)
			continue
		}
		params[i].Supplied = suppliedValue(e.Value)
	}
	return diags
}

// suppliedValue returns the value a variable file writes as raw: text
// through [cloudimport.Text], any other value as its compact JSON, and nil
// for null.
func suppliedValue(raw json.RawMessage) cloudimport.Value {
	if s, ok := schemadraft.JSONText(raw); ok {
		return cloudimport.Text(s)
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil || compact.String() == "null" {
		return nil
	}
	return cloudimport.Literal{JSON: compact.Bytes()}
}
