// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/parsercore"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// hostParse reads a source as the host's parser of the syntax named does,
// and refuses it as the import socket hands an importer a parser's refusal:
// the message of its halting diagnostic. A request for a syntax other than
// hcl and json fails, so a reader asking for another is caught.
func hostParse(syntax string, source []byte) (json.RawMessage, error) {
	var out struct {
		tree  json.RawMessage
		halts []string
	}
	switch syntax {
	case "hcl":
		parsed := parsercore.ParseHCL(source)
		out.tree = parsed.Tree
		for _, d := range parsed.Diagnostics {
			if d.Severity == "halt" {
				out.halts = append(out.halts, d.Message)
			}
		}
	case "json":
		parsed := parsercore.ParseJSON(source)
		out.tree = parsed.Tree
		for _, d := range parsed.Diagnostics {
			if d.Severity == "halt" {
				out.halts = append(out.halts, d.Message)
			}
		}
	default:
		return nil, fmt.Errorf("the reader asked for the %q syntax", syntax)
	}
	if len(out.halts) > 0 {
		return nil, errors.New(out.halts[0])
	}
	return out.tree, nil
}

// paramsOf reads the variables of the root module of testdata/lower/<dir>
// and the variable files beside it.
func paramsOf(t *testing.T, dir string) (variables, []aggrega.Diagnostic) {
	t.Helper()
	files := fixture(t, "lower/"+dir)
	cfg, diags := readDir(".", files)
	if len(diags) != 0 || cfg == nil {
		t.Fatalf("readDir(%s) = %v, %+v", dir, cfg != nil, diags)
	}
	return readParams(cfg, files, hostParse)
}

// supplied returns the value supplied to each parameter, by name, nil where
// none is.
func supplied(params []cloudimport.Parameter) map[string]cloudimport.Value {
	out := map[string]cloudimport.Value{}
	for _, p := range params {
		out[p.Name] = p.Supplied
	}
	return out
}

// onlyCode fails t unless diags is one diagnostic of code, with the severity
// the vocabulary gives it, and returns it.
func onlyCode(t *testing.T, diags []aggrega.Diagnostic, code cloudimport.Code) aggrega.Diagnostic {
	t.Helper()
	want := cloudimport.Report(code, "")
	if len(diags) != 1 || diags[0].Code != want.Code || diags[0].Severity != want.Severity {
		t.Fatalf("diagnostics = %+v, want one %s", diags, code)
	}
	return diags[0]
}

func TestReadParamsDeclarations(t *testing.T) {
	vars, diags := paramsOf(t, "params/native")
	noDiagnostics(t, diags)
	params, notes := vars.Params, vars.Notes
	computed := cloudimport.Opaque{Text: `upper("x")`, Target: formatName, Owed: "it is a default written as an " +
		"expression, and Terraform reads a variable's default only as a literal value"}
	want := []cloudimport.Parameter{
		{Name: "name", Type: "string", Description: "the queue's name", Default: cloudimport.Text("orders")},
		{Name: "size", Type: "number", Default: lit("2.50")},
		{Name: "enabled", Type: "bool", Default: lit("true")},
		{Name: "zones", Type: "list", Default: lit(`["a","b"]`)},
		{Name: "ids", Type: "list"},
		{Name: "pair", Type: "list"},
		{Name: "tags", Type: "map", Default: lit(`{"team":"platform","env":"prod"}`)},
		{Name: "db", Type: "object"},
		{Name: "anything"},
		{Name: "untyped"},
		{Name: "password", Type: "string", Secure: true},
		{Name: "region", Type: "string", Default: cloudimport.Text("eu-west-1")},
		{Name: "computed", Type: "string", Default: computed},
		{Name: "optional", Type: "string", Default: lit("null")},
		{Name: "escaped", Type: "string", Description: "a ${literal}", Default: cloudimport.Text("${x}")},
		{Name: "guarded", Type: "string"},
		{Name: "product", Type: "number", Default: cloudimport.Opaque{Text: `1*"1e600000000"`, Target: formatName,
			Owed: deployTimeOwed("an operation", "only the literals it is written with")}},
	}
	if !reflect.DeepEqual(params, want) {
		t.Errorf("parameters\n%#v\nwant\n%#v", params, want)
	}
	wantNotes := []string{
		"The variable region declares nullable = false, which the draft does not carry: Terraform reads a null " +
			"value given it as its default.",
		"The variable region validates its value in a validation block, whose condition the draft does not carry.",
	}
	if !reflect.DeepEqual(notes, wantNotes) {
		t.Errorf("notes\n%q\nwant\n%q", notes, wantNotes)
	}
}

// TestReadParamsDeclarationsInJSON reads the variables of a .tf.json file,
// whose types are written as text, as those of a .tf file; a default and a
// description are read with no evaluation context, as Terraform reads them,
// so text is as written and never a template, and a number its token.
func TestReadParamsDeclarationsInJSON(t *testing.T) {
	vars, diags := paramsOf(t, "params/json")
	noDiagnostics(t, diags)
	params, notes := vars.Params, vars.Notes
	want := []cloudimport.Parameter{
		{Name: "name", Type: "string", Description: "the queue's name", Default: cloudimport.Text("orders")},
		{Name: "zones", Type: "list", Default: lit(`["a","b"]`)},
		{Name: "tags", Type: "map"},
		{Name: "db", Type: "object"},
		{Name: "anything"},
		{Name: "password", Type: "string", Secure: true},
		{Name: "region", Type: "string"},
		{Name: "size", Type: "number", Default: lit("2.50")},
		{Name: "escaped", Type: "string", Description: "${not a template}", Default: cloudimport.Text("$${x}")},
	}
	if !reflect.DeepEqual(params, want) {
		t.Errorf("parameters\n%#v\nwant\n%#v", params, want)
	}
	if len(notes) != 2 || !strings.Contains(notes[0], "nullable = false") || !strings.Contains(notes[1], "validation block") {
		t.Errorf("notes = %q, want region's nullable and validation named", notes)
	}
}

// TestAutoVarFilesInTerraformsOrder reads terraform.tfvars, then
// terraform.tfvars.json, then the *.auto.tfvars and *.auto.tfvars.json files
// in lexical order, then the one other variable file, a later file's value
// winning: each value supplied, and the literal default left as it is.
func TestAutoVarFilesInTerraformsOrder(t *testing.T) {
	vars, diags := paramsOf(t, "varfiles/order")
	noDiagnostics(t, diags)
	want := map[string]cloudimport.Value{
		"region": cloudimport.Text("eu-central-1"),
		"size":   lit("2"),
		"tier":   cloudimport.Text("b"),
		"owner":  cloudimport.Text("platform"),
		"env":    cloudimport.Text("prod"),
	}
	if got := supplied(vars.Params); !reflect.DeepEqual(got, want) {
		t.Errorf("supplied %#v, want %#v", got, want)
	}
	if wantRead := []string{"terraform.tfvars", "terraform.tfvars.json", "a.auto.tfvars.json", "b.auto.tfvars",
		"prod.tfvars"}; !reflect.DeepEqual(vars.Read, wantRead) || len(vars.NotRead) != 0 {
		t.Errorf("variable files read %q, not read %q; want %q read", vars.Read, vars.NotRead, wantRead)
	}
}

// TestSeveralVarFilesNoneRead reads neither of two variable files Terraform
// reads only where a command names one, naming both, and still reads the
// file Terraform loads itself; a variable file of another directory is not
// read either, and every one not read is listed.
func TestSeveralVarFilesNoneRead(t *testing.T) {
	vars, diags := paramsOf(t, "varfiles/several")
	d := onlyCode(t, diags, cloudimport.CodeParameterFilesNotRead)
	if !strings.Contains(d.Message, "dev.tfvars, prod.tfvars") {
		t.Errorf("message %q does not name dev.tfvars and prod.tfvars", d.Message)
	}
	want := map[string]cloudimport.Value{"region": cloudimport.Text("eu-west-1"), "env": nil}
	if got := supplied(vars.Params); !reflect.DeepEqual(got, want) {
		t.Errorf("supplied %#v, want %#v", got, want)
	}
	if wantNotRead := []string{"dev.tfvars", "other/terraform.tfvars", "prod.tfvars"}; !reflect.DeepEqual(vars.NotRead,
		wantNotRead) || !reflect.DeepEqual(vars.Read, []string{"terraform.tfvars"}) {
		t.Errorf("variable files read %q, not read %q; want terraform.tfvars read, %q not", vars.Read, vars.NotRead,
			wantNotRead)
	}
}

// TestReadParamsUndeclaredVariableNotRead names a value a variable file sets
// for a variable the root module does not declare, and reads the others.
func TestReadParamsUndeclaredVariableNotRead(t *testing.T) {
	vars, diags := paramsOf(t, "varfiles/undeclared")
	d := onlyCode(t, diags, cloudimport.CodeValueNotCarried)
	if want := "the variable file terraform.tfvars sets the variable unknown, which the root module declares no " +
		"variable of, so it is not read: remove it from the file, or declare the variable"; d.Message != want ||
		d.SourceRef != "terraform.tfvars" {
		t.Errorf("diagnostic %+v, want %q on terraform.tfvars", d, want)
	}
	if got := supplied(vars.Params); !reflect.DeepEqual(got, map[string]cloudimport.Value{"region": cloudimport.Text("eu-west-1")}) {
		t.Errorf("supplied %#v, want region alone", got)
	}
}

// TestReadParamsVariableFileThatDoesNotParse halts with the importer kit's
// parse-failed naming the variable file, as Terraform refuses to read it.
func TestReadParamsVariableFileThatDoesNotParse(t *testing.T) {
	_, diags := paramsOf(t, "varfiles/broken")
	if len(diags) != 1 || diags[0].Code != kitParseFailed.Code || diags[0].Severity != kitParseFailed.Severity ||
		diags[0].SourceRef != "terraform.tfvars" {
		t.Fatalf("diagnostics = %+v, want parse-failed naming terraform.tfvars", diags)
	}
}

// TestReadParamsNullInAVariableFile reads a later file's null as Terraform
// reads it: the variable Terraform reads null into is supplied the literal
// null, and the one declared nullable = false is left to its default.
func TestReadParamsNullInAVariableFile(t *testing.T) {
	vars, diags := paramsOf(t, "varfiles/null")
	noDiagnostics(t, diags)
	want := map[string]cloudimport.Value{"open": lit("null"), "strict": nil}
	if got := supplied(vars.Params); !reflect.DeepEqual(got, want) {
		t.Errorf("supplied %#v, want %#v", got, want)
	}
	if given, ok := vars.Params[1].Given(); !ok || !reflect.DeepEqual(given, cloudimport.Text("kept")) {
		t.Errorf("the variable declared nullable = false is given %#v, %v; want its default", given, ok)
	}
}

// TestReadParamsVariableFileValueThatIsNoLiteral halts with the importer
// kit's parse-failed, naming the file and the variable, where a .tfvars file
// gives a variable an expression reading another, as Terraform refuses it;
// the same text quoted is read as the text it is.
func TestReadParamsVariableFileValueThatIsNoLiteral(t *testing.T) {
	_, diags := paramsOf(t, "varfiles/expression")
	if len(diags) != 1 || diags[0].Code != kitParseFailed.Code || diags[0].Severity != kitParseFailed.Severity ||
		diags[0].SourceRef != "terraform.tfvars" ||
		!strings.Contains(diags[0].Message, "the variable env is given a value that is no literal") ||
		!strings.Contains(diags[0].Message, "terraform.tfvars:1,7") {
		t.Fatalf("diagnostics = %+v, want parse-failed naming terraform.tfvars, env and where it is written", diags)
	}
	vars, diags := paramsOf(t, "varfiles/quoted")
	noDiagnostics(t, diags)
	if got := supplied(vars.Params); !reflect.DeepEqual(got, map[string]cloudimport.Value{"env": cloudimport.Text("var.other")}) {
		t.Errorf("supplied %#v, want the quoted text", got)
	}
}

// pastTheBound is what makes a value holding a number past
// hclconst.MaxNumberExponent not read, as the messages below name it.
const pastTheBound = "a number whose binary exponent passes 1024 either way"

// notEvaluated is the value-not-carried message naming a value the variable
// file file gives the variable name that the import does not read, for the
// reason why: in a .tfvars.json file, which holds no operation, a number past
// the bound.
func notEvaluated(file, name, why string) string {
	if strings.HasSuffix(file, ".json") {
		return "the variable file " + file + " gives the variable " + name + " a value holding " + why + ", which " +
			"the import does not read, so it is not supplied: write each number within that bound"
	}
	return "the variable file " + file + " gives the variable " + name + " a value holding " + why + ", which the " +
		"import does not evaluate ahead of time, so it is not supplied: write its value as a literal"
}

// notSupplied fails t unless diags are value-not-carried warnings naming, in
// order, each variable of named — its name, then why — the variable file file
// gives a value the import does not read, for that reason.
func notSupplied(t *testing.T, diags []aggrega.Diagnostic, file string, named ...[2]string) {
	t.Helper()
	want := cloudimport.Report(cloudimport.CodeValueNotCarried, "")
	if len(diags) != len(named) {
		t.Fatalf("diagnostics = %+v, want one value-not-carried for each of %q", diags, named)
	}
	for i, n := range named {
		d := diags[i]
		if d.Code != want.Code || d.Severity != want.Severity || d.SourceRef != file ||
			d.Message != notEvaluated(file, n[0], n[1]) {
			t.Errorf("diagnostic %d = %+v, want %q", i, d, notEvaluated(file, n[0], n[1]))
		}
	}
}

// TestReadParamsVariableFileNumberPastTheBound does not supply a value a
// .tfvars file writes as a template interpolating a number past
// hclconst.MaxNumberExponent, whose digits would not be bounded, and names
// it; neither the host's parser nor the reader writes the digits.
func TestReadParamsVariableFileNumberPastTheBound(t *testing.T) {
	vars, diags := paramsOf(t, "varfiles/number")
	notSupplied(t, diags, "terraform.tfvars", [2]string{"size", pastTheBound})
	if got := supplied(vars.Params); !reflect.DeepEqual(got, map[string]cloudimport.Value{"size": nil}) {
		t.Errorf("supplied %#v, want none", got)
	}
}

// TestReadParamsVariableFileValuesNotEvaluated reads a variable file's
// values by one rule in either syntax: a value holding a number past
// hclconst.MaxNumberExponent, at the top or inside a list, is not supplied,
// and in a .tfvars file nor is a value Terraform computes — a conversion of
// text to a number inside an operation, a sum —, each named; the others are
// supplied. Nothing is evaluated past the bound, through the host's parser
// or the reader.
func TestReadParamsVariableFileValuesNotEvaluated(t *testing.T) {
	vars, diags := paramsOf(t, "varfiles/computed")
	notSupplied(t, diags, "terraform.tfvars", [2]string{"big", pastTheBound}, [2]string{"converted", "an operation"},
		[2]string{"listed", pastTheBound}, [2]string{"sum", "an operation"})
	want := map[string]cloudimport.Value{"converted": nil, "sum": nil, "big": nil, "listed": nil, "fine": lit("2")}
	if got := supplied(vars.Params); !reflect.DeepEqual(got, want) {
		t.Errorf(".tfvars: supplied %#v, want %#v", got, want)
	}
	vars, diags = paramsOf(t, "varfiles/computedjson")
	notSupplied(t, diags, "terraform.tfvars.json", [2]string{"big", pastTheBound}, [2]string{"listed", pastTheBound})
	want = map[string]cloudimport.Value{"big": nil, "listed": nil, "fine": lit("2")}
	if got := supplied(vars.Params); !reflect.DeepEqual(got, want) {
		t.Errorf(".tfvars.json: supplied %#v, want %#v", got, want)
	}
}

// TestReadParamsVariableFileNamesWhyAValueIsNotRead names, of each value a
// .tfvars file gives that the import does not evaluate, in the order the
// host's parser gives the file's values, what makes it so: a conditional, a
// template directive, a template interpolated in a template and a splat.
func TestReadParamsVariableFileNamesWhyAValueIsNotRead(t *testing.T) {
	files := filesOf(
		"main.tf", "variable \"nested\" {}\nvariable \"directive\" {}\nvariable \"chosen\" {}\n"+
			"variable \"spread\" {}\n",
		"terraform.tfvars", "nested    = \"a${\"b\"}\"\ndirective = \"%{for x in [1]}${x}%{endfor}\"\n"+
			"chosen    = true ? 1 : 2\nspread    = [{ a = 1 }][*].a\n",
	)
	cfg, diags := readDir(".", files)
	if cfg == nil || len(diags) != 0 {
		t.Fatalf("readDir = %v, %+v", cfg != nil, diags)
	}
	_, diags = readParams(cfg, files, hostParse)
	notSupplied(t, diags, "terraform.tfvars", [2]string{"chosen", "a conditional"},
		[2]string{"directive", "a template directive"}, [2]string{"nested", "a template interpolated in a template"},
		[2]string{"spread", "a splat"})
}

// TestReadParamsDefaultPastTheBudgetKeepsWhatItOwes leaves a literal default
// whose lowering spends past the budget for that reason, not as a default
// written as an expression.
func TestReadParamsDefaultPastTheBudgetKeepsWhatItOwes(t *testing.T) {
	items := strings.TrimSuffix(strings.Repeat("0, ", cloudimport.MaxExpansion), ", ")
	src := "variable \"zeros\" {\n  default = [" + items + "]\n}\n"
	cfg, diags := readDir(".", []file{{Name: "main.tf", Bytes: []byte(src)}})
	if cfg == nil || len(diags) != 0 {
		t.Fatalf("readDir = %v, %+v", cfg != nil, diags)
	}
	vars, diags := readParams(cfg, nil, hostParse)
	noDiagnostics(t, diags)
	o := left(t, "a default past the budget", vars.Params[0].Default)
	if !strings.Contains(o.Owed, "expansions the import follows in one value") || o.Owed == writtenAsExpression {
		t.Errorf("a default past the budget owes %q, want the budget named", o.Owed)
	}
}

// TestReadParamsDefaultInDeclaredType reads a default written in a type other
// than the one its variable declares as Terraform converts it, and keeps the
// text a number cannot be made of as a value the draft does not write.
func TestReadParamsDefaultInDeclaredType(t *testing.T) {
	vars, diags := paramsOf(t, "params/numtext")
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %+v, want one", diags)
	}
	d := onlyCode(t, diags, cloudimport.CodeValueNotCarried)
	wantMsg := `the variable word is a number and its default in main.tf gives it the value "abc", which is no number, ` +
		`so it is not carried: write a whole or decimal number such as 300 or 0.5`
	if d.Message != wantMsg || d.SourceRef != "main.tf" {
		t.Errorf("warning %q at %q, want %q at main.tf", d.Message, d.SourceRef, wantMsg)
	}
	want := []cloudimport.Parameter{
		{Name: "text", Type: "number", Default: lit("5")},
		{Name: "padded", Type: "number", Default: lit("2.50")},
		{Name: "flag", Type: "bool", Default: lit("true")},
		{Name: "count_text", Type: "string", Default: cloudimport.Text("5")},
		{Name: "on_text", Type: "string", Default: cloudimport.Text("false")},
		{Name: "word", Type: "number"},
	}
	if !reflect.DeepEqual(vars.Params, want) {
		t.Errorf("parameters\n%#v\nwant\n%#v", vars.Params, want)
	}
}

// TestReadParamsSuppliedInDeclaredType reads a value a variable file supplies
// in a type other than the one its variable declares as Terraform converts it,
// and warns, as value-not-carried, of text a number cannot be made of.
func TestReadParamsSuppliedInDeclaredType(t *testing.T) {
	vars, diags := paramsOf(t, "varfiles/typed")
	got := supplied(vars.Params)
	if want := lit("8"); !reflect.DeepEqual(got["size"], want) {
		t.Errorf("size supplied %#v, want %#v", got["size"], want)
	}
	if want := cloudimport.Text("42"); !reflect.DeepEqual(got["label"], want) {
		t.Errorf("label supplied %#v, want %#v", got["label"], want)
	}
	if got["ratio"] != nil {
		t.Errorf("ratio supplied %#v, want none", got["ratio"])
	}
	d := onlyCode(t, diags, cloudimport.CodeValueNotCarried)
	wantMsg := `the variable ratio is a number and the variable file terraform.tfvars gives it the value "abc", which is no number, ` +
		`so it is not carried: write a whole or decimal number such as 300 or 0.5`
	if d.Message != wantMsg || d.SourceRef != "terraform.tfvars" {
		t.Errorf("warning %q at %q, want %q at terraform.tfvars", d.Message, d.SourceRef, wantMsg)
	}
}
