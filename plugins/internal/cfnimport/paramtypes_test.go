// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cfnimport

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// readTyped reads the template whose Parameters section is parameters, with
// the parameters file body where it is not empty.
func readTyped(parameters, file string) (*cloudimport.Graph, []aggrega.Diagnostic) {
	text := "AWSTemplateFormatVersion: \"2010-09-09\"\nParameters:\n" + parameters + "Resources:\n  Queue:\n" +
		"    Type: AWS::SQS::Queue\n"
	sources := []aggrega.ImportSource{src("template.yaml", []byte(text))}
	if file != "" {
		sources = append(sources, src("parameters.json", []byte(file)))
	}
	return readAll("", sources...)
}

func paramOf(t *testing.T, g *cloudimport.Graph, name string) cloudimport.Parameter {
	t.Helper()
	for _, p := range g.Params {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("the graph has no parameter %s", name)
	return cloudimport.Parameter{}
}

// TestParameterNumberTextDefaultIsANumber reads a Number parameter's default
// and allowed values, written as text, as the numbers they write.
func TestParameterNumberTextDefaultIsANumber(t *testing.T) {
	t.Parallel()
	g, diags := readTyped("  Ttl: {Type: Number, Default: \"300\", AllowedValues: [\"60\", \"300\", \"0.50\"]}\n", "")
	noDiagnostics(t, diags)
	p := paramOf(t, g, "Ttl")
	if want := lit(`300`); !reflect.DeepEqual(p.Default, want) {
		t.Errorf("the default is %#v, want %#v", p.Default, want)
	}
	want := []json.RawMessage{json.RawMessage(`60`), json.RawMessage(`300`), json.RawMessage(`0.50`)}
	if !reflect.DeepEqual(p.Allowed, want) {
		t.Errorf("the allowed values are %s, want %s", p.Allowed, want)
	}
}

// TestParameterNumberSuppliedTextIsANumber reads the text a parameters file
// supplies a Number parameter, in the list form and in the Key=Value form, as
// a number.
func TestParameterNumberSuppliedTextIsANumber(t *testing.T) {
	t.Parallel()
	for name, file := range map[string]string{
		"list":  `[{"ParameterKey":"Ttl","ParameterValue":"3.5"}]`,
		"pairs": `["Ttl=3.5"]`,
	} {
		g, diags := readTyped("  Ttl: {Type: Number, Default: 300}\n", file)
		noDiagnostics(t, diags)
		if got, want := paramOf(t, g, "Ttl").Supplied, lit(`3.5`); !reflect.DeepEqual(got, want) {
			t.Errorf("%s form: the supplied value is %#v, want %#v", name, got, want)
		}
	}
}

// TestParameterNumberThatIsNoNumberIsNotCarried writes no default for a
// Number parameter whose default is no number, and warns where it is read.
func TestParameterNumberThatIsNoNumberIsNotCarried(t *testing.T) {
	t.Parallel()
	g, diags := readTyped("  Ttl: {Type: Number, Default: soon}\n", "")
	if d := paramOf(t, g, "Ttl").Default; d != nil {
		t.Errorf("the default is %#v, want none", d)
	}
	want := aggrega.Diagnostic{Severity: aggrega.SeverityWarn, Code: "value-not-carried",
		Message: "the parameter Ttl is a Number and the template template.yaml gives it the value \"soon\", which is " +
			"no number, so it is not carried: write a whole or decimal number such as 300 or 0.5",
		SourceRef: "template.yaml#/Parameters/Ttl/Default"}
	onlyDiagnostic(t, diags, want)
}

// TestParameterStringNumberAndBooleanDefaultsAreText reads a String
// parameter's default written as a number or a boolean as its text.
func TestParameterStringNumberAndBooleanDefaultsAreText(t *testing.T) {
	t.Parallel()
	g, diags := readTyped("  Version: {Type: String, Default: 3.6}\n  Flag: {Type: String, Default: true}\n", "")
	noDiagnostics(t, diags)
	for name, want := range map[string]cloudimport.Literal{"Version": lit(`"3.6"`), "Flag": lit(`"true"`)} {
		if got := paramOf(t, g, name).Default; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the default is %#v, want %#v", name, got, want)
		}
	}
}

// TestParameterSwitchStaysBoolean keeps a parameter a condition reads as a
// true/false switch a boolean parameter, whether its default is text or a
// YAML boolean.
func TestParameterSwitchStaysBoolean(t *testing.T) {
	t.Parallel()
	text := "AWSTemplateFormatVersion: \"2010-09-09\"\nParameters:\n  Enable: {Type: String, Default: true, " +
		"AllowedValues: [true, false]}\nConditions:\n  On: !Equals [!Ref Enable, \"true\"]\nResources:\n  Queue:\n" +
		"    Type: AWS::SQS::Queue\n    Condition: On\n"
	g, diags := lowered(text, "")
	noDiagnostics(t, diags)
	p := paramOf(t, g, "Enable")
	if p.Type != "boolean" || !reflect.DeepEqual(p.Default, lit(`true`)) {
		t.Errorf("the parameter is %#v, want a boolean defaulting to true", p)
	}
}
