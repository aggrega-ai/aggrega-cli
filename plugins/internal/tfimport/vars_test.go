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
func paramsOf(t *testing.T, dir string) ([]cloudimport.Parameter, []string, []aggrega.Diagnostic) {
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
	params, notes, diags := paramsOf(t, "params/native")
	noDiagnostics(t, diags)
	computed := cloudimport.Opaque{Text: `upper("x")`, Target: formatName, Owed: "it is a default written as an " +
		"expression, and Terraform reads a variable's default only as a literal value"}
	want := []cloudimport.Parameter{
		{Name: "name", Type: "string", Description: "the queue's name", Default: cloudimport.Text("orders")},
		{Name: "size", Type: "number", Default: lit("2.5")},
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
		{Name: "optional", Type: "string"},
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
// whose types are written as text, as those of a .tf file.
func TestReadParamsDeclarationsInJSON(t *testing.T) {
	params, notes, diags := paramsOf(t, "params/json")
	noDiagnostics(t, diags)
	want := []cloudimport.Parameter{
		{Name: "name", Type: "string", Description: "the queue's name", Default: cloudimport.Text("orders")},
		{Name: "zones", Type: "list", Default: lit(`["a","b"]`)},
		{Name: "tags", Type: "map"},
		{Name: "db", Type: "object"},
		{Name: "anything"},
		{Name: "password", Type: "string", Secure: true},
		{Name: "region", Type: "string"},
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
	params, _, diags := paramsOf(t, "varfiles/order")
	noDiagnostics(t, diags)
	want := map[string]cloudimport.Value{
		"region": cloudimport.Text("eu-central-1"),
		"size":   lit("2"),
		"tier":   cloudimport.Text("b"),
		"owner":  cloudimport.Text("platform"),
		"env":    cloudimport.Text("prod"),
	}
	if got := supplied(params); !reflect.DeepEqual(got, want) {
		t.Errorf("supplied %#v, want %#v", got, want)
	}
	read, notRead := varFiles(".", fixture(t, "lower/varfiles/order"))
	var names []string
	for _, f := range read {
		names = append(names, f.Name)
	}
	if wantRead := []string{"terraform.tfvars", "terraform.tfvars.json", "a.auto.tfvars.json", "b.auto.tfvars",
		"prod.tfvars"}; !reflect.DeepEqual(names, wantRead) || len(notRead) != 0 {
		t.Errorf("variable files read %q, not read %q; want %q read", names, notRead, wantRead)
	}
}

// TestSeveralVarFilesNoneRead reads neither of two variable files Terraform
// reads only where a command names one, naming both, and still reads the
// file Terraform loads itself.
func TestSeveralVarFilesNoneRead(t *testing.T) {
	params, _, diags := paramsOf(t, "varfiles/several")
	d := onlyCode(t, diags, cloudimport.CodeParameterFilesNotRead)
	if !strings.Contains(d.Message, "dev.tfvars, prod.tfvars") {
		t.Errorf("message %q does not name dev.tfvars and prod.tfvars", d.Message)
	}
	want := map[string]cloudimport.Value{"region": cloudimport.Text("eu-west-1"), "env": nil}
	if got := supplied(params); !reflect.DeepEqual(got, want) {
		t.Errorf("supplied %#v, want %#v", got, want)
	}
	_, notRead := varFiles(".", fixture(t, "lower/varfiles/several"))
	if !reflect.DeepEqual(notRead, []string{"dev.tfvars", "prod.tfvars"}) {
		t.Errorf("variable files not read %q, want dev.tfvars and prod.tfvars", notRead)
	}
}

// TestReadParamsUndeclaredVariableNotRead names a value a variable file sets
// for a variable the root module does not declare, and reads the others.
func TestReadParamsUndeclaredVariableNotRead(t *testing.T) {
	params, _, diags := paramsOf(t, "varfiles/undeclared")
	d := onlyCode(t, diags, cloudimport.CodeValueNotCarried)
	if want := "the variable file terraform.tfvars sets the variable unknown, which the root module declares no " +
		"variable of, so it is not read: remove it from the file, or declare the variable"; d.Message != want ||
		d.SourceRef != "terraform.tfvars" {
		t.Errorf("diagnostic %+v, want %q on terraform.tfvars", d, want)
	}
	if got := supplied(params); !reflect.DeepEqual(got, map[string]cloudimport.Value{"region": cloudimport.Text("eu-west-1")}) {
		t.Errorf("supplied %#v, want region alone", got)
	}
}

// TestReadParamsVariableFileThatDoesNotParse halts with the importer kit's
// parse-failed naming the variable file, as Terraform refuses to read it.
func TestReadParamsVariableFileThatDoesNotParse(t *testing.T) {
	_, _, diags := paramsOf(t, "varfiles/broken")
	if len(diags) != 1 || diags[0].Code != kitParseFailed.Code || diags[0].Severity != kitParseFailed.Severity ||
		diags[0].SourceRef != "terraform.tfvars" {
		t.Fatalf("diagnostics = %+v, want parse-failed naming terraform.tfvars", diags)
	}
}
