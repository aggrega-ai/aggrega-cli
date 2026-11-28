// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/hashicorp/hcl/v2"
)

// lit is the literal JSON raw.
func lit(raw string) cloudimport.Literal {
	return cloudimport.Literal{JSON: json.RawMessage(raw)}
}

// blockOf returns the block of the kind given and the labels given cfg
// declares.
func blockOf(t *testing.T, cfg *config, kind string, labels ...string) block {
	t.Helper()
	for _, b := range cfg.Blocks {
		if b.Kind == kind && reflect.DeepEqual(b.Labels, labels) {
			return b
		}
	}
	t.Fatalf("no %s %q among the blocks read", kind, labels)
	return block{}
}

// argument returns the expression of b's argument name.
func argument(t *testing.T, b block, name string) hcl.Expression {
	t.Helper()
	content, _, _ := b.Body.PartialContent(&hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: name}}})
	if content == nil || content.Attributes[name] == nil {
		t.Fatalf("the %s block %q writes no argument %s", b.Kind, b.Labels, name)
	}
	return content.Attributes[name].Expr
}

// output returns the value expression of the output name cfg declares.
func output(t *testing.T, cfg *config, name string) hcl.Expression {
	t.Helper()
	return argument(t, blockOf(t, cfg, "output", name), "value")
}

// lowered lowers the value of the output name of cfg in s, failing t on any
// diagnostic.
func lowered(t *testing.T, s *scope, cfg *config, name string) cloudimport.Value {
	t.Helper()
	v, diags := s.lower(output(t, cfg, name))
	noDiagnostics(t, diags)
	return v
}

// noDiagnostics fails t on any diagnostic.
func noDiagnostics(t *testing.T, diags []aggrega.Diagnostic) {
	t.Helper()
	if len(diags) != 0 {
		t.Fatalf("diagnostics = %+v, want none", diags)
	}
}

// left fails t unless v is text for the terraform target the draft does not
// write: an Opaque whose Owed says why, reading no parameter written in
// place and no resource by its ID, so the core leaves it for the answers
// file and warns value-not-carried. It returns the Opaque.
func left(t *testing.T, what string, v cloudimport.Value) cloudimport.Opaque {
	t.Helper()
	o, ok := v.(cloudimport.Opaque)
	if !ok {
		t.Fatalf("%s lowers to %#v, want text the draft does not write", what, v)
	}
	if o.Target != formatName || o.Owed == "" || len(o.Params) != 0 || len(o.Reads) != 0 || o.OwedBesideReads != "" {
		t.Fatalf("%s lowers to %#v, want an Opaque for terraform owing why, with no Params, Reads or "+
			"OwedBesideReads", what, o)
	}
	return o
}

// deployTimeOwed is the Owed of text Terraform evaluates of the kind given,
// reading what reads.
func deployTimeOwed(kind, reads string) string {
	return "it is " + kind + " Terraform evaluates when it applies the configuration, reading " + reads +
		", which a Recipe would write as literal text"
}

func TestLowerLiteral(t *testing.T) {
	cfg := readFixture(t, "lower/literal")
	s := rootScope(cfg)
	for _, row := range []struct {
		output string
		want   cloudimport.Value
	}{
		{"text", cloudimport.Text("orders")},
		{"integer", lit("12345678901234567890123")},
		{"decimal", lit("3.141592653589793238462643")},
		{"negative", lit("-1")},
		{"flag", lit("true")},
		{"nothing", lit("null")},
		{"list", lit(`[1,"a"]`)},
		{"object", lit(`{"zone":"b","size":2}`)},
	} {
		if got := lowered(t, s, cfg, row.output); !reflect.DeepEqual(got, row.want) {
			t.Errorf("%s lowers to %#v, want %#v", row.output, got, row.want)
		}
	}
	sum := left(t, "1 + 2", lowered(t, s, cfg, "sum"))
	if want := deployTimeOwed("an operation", "only the literals it is written with"); sum.Text != "1 + 2" ||
		sum.Owed != want {
		t.Errorf("1 + 2 is left as %#v, want an operation not evaluated ahead of time", sum)
	}
	p, diags := s.prop(output(t, cfg, "object"))
	noDiagnostics(t, diags)
	want := cloudimport.Prop{Props: []cloudimport.Prop{{Name: "zone", Value: cloudimport.Text("b")},
		{Name: "size", Value: lit("2")}}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("the object reads as the property %#v, want its members %#v", p, want)
	}
}

func TestLowerVariable(t *testing.T) {
	cfg := readFixture(t, "lower/variable")
	root := rootScope(cfg)
	if got := lowered(t, root, cfg, "env"); !reflect.DeepEqual(got, cloudimport.Param{Name: "env"}) {
		t.Errorf("var.env at the root lowers to %#v, want the parameter env", got)
	}
	host := left(t, "var.db.host at the root", lowered(t, root, cfg, "host"))
	if host.Text != "var.db.host" || !strings.Contains(host.Owed, "a part of the variable db") {
		t.Errorf("var.db.host at the root is left as %#v, want its text owing the part of db it reads", host)
	}

	address := cloudimport.Ref{Node: "aws_db_instance.orders", Attr: []string{"address"}}
	module := &scope{cfg: cfg, prefix: "module.app.", args: map[string]cloudimport.Prop{
		"env": {Value: cloudimport.Text("prod")},
		"db":  {Props: []cloudimport.Prop{{Name: "host", Value: address}, {Name: "port", Value: lit("5432")}}},
	}}
	if got := lowered(t, module, cfg, "env"); !reflect.DeepEqual(got, cloudimport.Text("prod")) {
		t.Errorf("var.env in a local module lowers to %#v, want the argument bound to it", got)
	}
	if got := lowered(t, module, cfg, "host"); !reflect.DeepEqual(got, address) {
		t.Errorf("var.db.host in a local module lowers to %#v, want the host of the argument bound to db", got)
	}
	unset := &scope{cfg: cfg, prefix: "module.app.", args: map[string]cloudimport.Prop{}}
	o := left(t, "an unset variable in a local module", lowered(t, unset, cfg, "env"))
	if want := "it reads the variable env of module.app, which the module call sets no value of"; o.Owed != want {
		t.Errorf("an unset variable owes %q, want %q", o.Owed, want)
	}
}

func TestLowerLocal(t *testing.T) {
	cfg := readFixture(t, "lower/local")
	s := rootScope(cfg)
	want := cloudimport.Compose{Parts: []cloudimport.Value{cloudimport.Text("orders-"), cloudimport.Param{Name: "env"}}}
	if got := lowered(t, s, cfg, "alias"); !reflect.DeepEqual(got, want) {
		t.Errorf("local.alias lowers to %#v, want the text local.name composes %#v", got, want)
	}
	if got := lowered(t, s, cfg, "team_tag"); !reflect.DeepEqual(got, cloudimport.Text("platform")) {
		t.Errorf("local.tags.team lowers to %#v, want the text local.team holds", got)
	}
	tags, diags := s.prop(output(t, cfg, "tags"))
	noDiagnostics(t, diags)
	wantTags := cloudimport.Prop{Props: []cloudimport.Prop{{Name: "team", Value: cloudimport.Text("platform")},
		{Name: "env", Value: cloudimport.Param{Name: "env"}}}}
	if !reflect.DeepEqual(tags, wantTags) {
		t.Errorf("local.tags reads as %#v, want %#v", tags, wantTags)
	}

	cycle := left(t, "a local value reading itself", lowered(t, s, cfg, "cycle"))
	if want := "it reads the local value first, which reads itself through local.first, local.second, " +
		"local.first, a cycle Terraform refuses"; cycle.Owed != want {
		t.Errorf("a cycle owes %q, want %q", cycle.Owed, want)
	}
	missing := left(t, "a local value no block declares", lowered(t, s, cfg, "missing"))
	if want := "it reads the local value absent, which no locals block declares"; missing.Owed != want {
		t.Errorf("a missing local value owes %q, want %q", missing.Owed, want)
	}
	part := left(t, "a part of a local value left", lowered(t, s, cfg, "computed_part"))
	if want := deployTimeOwed("a call of upper", "only the literals it is written with"); part.Text !=
		"local.computed.part" || part.Owed != want {
		t.Errorf("local.computed.part is left as %#v, want its own text owing %q", part, want)
	}
}

// TestLowerLocalLargerThanOneValueIsLeft leaves, with the core's TooLarge, a
// local value larger than one value the draft carries, text composed past it
// before it is composed, and a value reading local values past it; a local
// value within it is read.
func TestLowerLocalLargerThanOneValueIsLeft(t *testing.T) {
	half := strings.Repeat("x", cloudimport.MaxValueSize/2+1)
	src := fmt.Sprintf("locals {\n  half   = %q\n  whole  = \"${local.half}${local.half}\"\n"+
		"  listed = [local.half, local.half]\n}\n\n"+
		"output \"one\" {\n  value = local.half\n}\n\n"+
		"output \"whole\" {\n  value = local.whole\n}\n\n"+
		"output \"listed\" {\n  value = local.listed\n}\n\n"+
		"output \"many\" {\n  value = [local.half, local.half]\n}\n", half)
	cfg, diags := readDir(".", []file{{Name: "main.tf", Bytes: []byte(src)}})
	if cfg == nil || len(diags) != 0 {
		t.Fatalf("readDir = %v, %+v", cfg != nil, diags)
	}
	s := rootScope(cfg)
	if got := lowered(t, s, cfg, "one"); !reflect.DeepEqual(got, cloudimport.Text(half)) {
		t.Errorf("a local value within the bound lowers to %d bytes of %T, want its text", cloudimport.Size(got), got)
	}
	for _, row := range []struct{ output, text, owed string }{
		{"whole", `"${local.half}${local.half}"`, "it composes text " + cloudimport.TooLarge()},
		{"listed", "[local.half, local.half]", "it is " + cloudimport.TooLarge()},
		{"many", "[local.half, local.half]", "it is " + cloudimport.TooLarge()},
	} {
		o := left(t, row.output, lowered(t, s, cfg, row.output))
		if o.Text != row.text || o.Owed != row.owed {
			t.Errorf("%s is left as the text %q owing %q, want %q owing %q", row.output, o.Text, o.Owed, row.text,
				row.owed)
		}
	}
}

// TestLowerNumbersPastTheExponentBound reads a literal number as its token,
// as written, however large or small, in either syntax; it leaves a number
// literal past hclconst.MaxNumberExponent written into text, whose decimal
// digits would not be bounded, and an operation on one, which is not
// evaluated ahead of time; and it writes a number within the bound into text
// in decimal.
func TestLowerNumbersPastTheExponentBound(t *testing.T) {
	operation := deployTimeOwed("an operation", "only the literals it is written with")
	for _, syntax := range []string{"native", "json"} {
		cfg := readFixture(t, "lower/numbers/"+syntax)
		s := rootScope(cfg)
		for _, row := range []struct {
			output string
			want   cloudimport.Value
		}{
			{"huge", lit("1e600000000")},
			{"tiny", lit("1e-600000000")},
			{"as_written", lit("1.50")},
			{"decimal_text", cloudimport.Text("n-1.5")},
		} {
			if got := lowered(t, s, cfg, row.output); !reflect.DeepEqual(got, row.want) {
				t.Errorf("%s: %s lowers to %#v, want %#v", syntax, row.output, got, row.want)
			}
		}
		quoted := func(text string) string {
			if syntax == "native" {
				return `"` + text + `"`
			}
			return text
		}
		for _, row := range []struct{ output, text, owed string }{
			{"huge_computed", "1e600000000 + 0", operation},
			{"tiny_computed", "1e-600000000 * 1", operation},
			{"huge_text", quoted("n-${1e600000000}"), numberPastBound},
			{"tiny_text", quoted("n-${1e-600000000}"), numberPastBound},
			{"compared_text", `"n-${1e600000000}" == "n"`, operation},
		} {
			o := left(t, row.output, lowered(t, s, cfg, row.output))
			if o.Text != row.text || o.Owed != row.owed {
				t.Errorf("%s: %s is left as the text %q owing %q, want %q owing %q", syntax, row.output, o.Text,
					o.Owed, row.text, row.owed)
			}
		}
	}
}

// TestLowerOperationsAreNotEvaluated leaves every operation as text the draft
// does not write, evaluating none of it ahead of time — a conversion of text
// to a number past hclconst.MaxNumberExponent, a template interpolating it, a
// product of two literals within the bound whose value is past it, and a
// product of a thousand terms —, so none of them makes a number HCL writes
// with every digit.
func TestLowerOperationsAreNotEvaluated(t *testing.T) {
	product := "1" + strings.Repeat("*1e-300", 999)
	src := "output \"converted\" {\n  value = 1*\"1e600000000\"\n}\n\n" +
		"output \"interpolated\" {\n  value = \"n-${1*\"1e600000000\"}\"\n}\n\n" +
		"output \"squared\" {\n  value = 1e300*1e300\n}\n\n" +
		"output \"product\" {\n  value = " + product + "\n}\n"
	cfg, diags := readDir(".", []file{{Name: "main.tf", Bytes: []byte(src)}})
	if cfg == nil || len(diags) != 0 {
		t.Fatalf("readDir = %v, %+v", cfg != nil, diags)
	}
	s := rootScope(cfg)
	operation := deployTimeOwed("an operation", "only the literals it is written with")
	for _, row := range []struct{ output, text string }{
		{"converted", `1*"1e600000000"`},
		{"interpolated", `"n-${1*"1e600000000"}"`},
		{"squared", "1e300*1e300"},
		{"product", product},
	} {
		o := left(t, row.output, lowered(t, s, cfg, row.output))
		if o.Text != row.text || o.Owed != operation {
			t.Errorf("%s is left as the text %.60q owing %q, want %.60q owing %q", row.output, o.Text, o.Owed,
				row.text, operation)
		}
	}
}

// TestLowerLocalPastTheBudgetIsLeft reads local values each composing the
// one before twice: a value whose lowering spends within the read's budget
// is composed, and one spending past it is left whole.
func TestLowerLocalPastTheBudgetIsLeft(t *testing.T) {
	cfg := readFixture(t, "lower/budget")
	s := rootScope(cfg)
	if got, want := lowered(t, s, cfg, "within"), cloudimport.Text(strings.Repeat("x", 256)); !reflect.DeepEqual(got, want) {
		t.Errorf("local.l8 lowers to %d bytes of %T, want its 256 characters composed", cloudimport.Size(got), got)
	}
	past := left(t, "local.l14", lowered(t, s, cfg, "past"))
	want := fmt.Sprintf("its local values, arguments and the text it composes expand past the %d expansions the "+
		"import follows in one value", cloudimport.MaxExpansion)
	if past.Text != "local.l14" || past.Owed != want {
		t.Errorf("local.l14 is left as %#v, want its text owing %q", past, want)
	}
}

func TestLowerTemplate(t *testing.T) {
	env := cloudimport.Param{Name: "env"}
	for _, syntax := range []string{"native", "json"} {
		cfg := readFixture(t, "lower/template/"+syntax)
		s := rootScope(cfg)
		for _, row := range []struct {
			output string
			want   cloudimport.Value
		}{
			{"name", cloudimport.Compose{Parts: []cloudimport.Value{env, cloudimport.Text("-orders")}}},
			{"script", cloudimport.Compose{Parts: []cloudimport.Value{cloudimport.Text("#!/bin/sh\necho "), env,
				cloudimport.Text("\n")}}},
			{"port", cloudimport.Text("port-8080")},
		} {
			if got := lowered(t, s, cfg, row.output); !reflect.DeepEqual(got, row.want) {
				t.Errorf("%s: %s lowers to %#v, want %#v", syntax, row.output, got, row.want)
			}
		}
	}
}

func TestLowerTemplateDirective(t *testing.T) {
	cfg := readFixture(t, "lower/directive")
	s := rootScope(cfg)
	for _, row := range []struct {
		output, text, reads string
	}{
		{"greeting", `"hello %{ if var.formal }sir%{ else }you%{ endif }"`, "the variable formal"},
		{"roster", `"%{ for n in var.names }${n} %{ endfor }"`, "the variable names"},
	} {
		o := left(t, row.output, lowered(t, s, cfg, row.output))
		if want := deployTimeOwed("a template directive", row.reads); o.Text != row.text || o.Owed != want {
			t.Errorf("%s is left as %#v, want the text %s owing %q", row.output, o, row.text, want)
		}
	}
}

func TestLowerResourceReference(t *testing.T) {
	cfg := readFixture(t, "lower/reference")
	s := rootScope(cfg)
	address := cloudimport.Ref{Node: "aws_db_instance.orders", Attr: []string{"address"}}
	for _, row := range []struct {
		output string
		want   cloudimport.Value
	}{
		{"address", address},
		{"endpoint", cloudimport.Compose{Parts: []cloudimport.Value{address, cloudimport.Text(":5432")}}},
		{"name_tag", cloudimport.Ref{Node: "aws_db_instance.orders", Attr: []string{"tags", "Name"}}},
		{"whole", cloudimport.Ref{Node: "aws_db_instance.orders"}},
	} {
		if got := lowered(t, s, cfg, row.output); !reflect.DeepEqual(got, row.want) {
			t.Errorf("%s lowers to %#v, want %#v", row.output, got, row.want)
		}
	}
	flattened := &scope{cfg: cfg, prefix: "module.app.", args: map[string]cloudimport.Prop{}}
	want := cloudimport.Ref{Node: "module.app.aws_db_instance.orders", Attr: []string{"address"}}
	if got := lowered(t, flattened, cfg, "address"); !reflect.DeepEqual(got, want) {
		t.Errorf("in a flattened local module the reference lowers to %#v, want %#v", got, want)
	}
}

func TestLowerIndexSelectsTheInstance(t *testing.T) {
	cfg := readFixture(t, "lower/index")
	s := rootScope(cfg)
	for _, row := range []struct {
		output string
		want   cloudimport.Value
	}{
		{"a_arn", cloudimport.Ref{Node: "aws_sqs_queue.q-a", Attr: []string{"arn"}}},
		{"first_url", cloudimport.Ref{Node: "aws_sqs_queue.main-0", Attr: []string{"url"}}},
	} {
		if got := lowered(t, s, cfg, row.output); !reflect.DeepEqual(got, row.want) {
			t.Errorf("%s lowers to %#v, want %#v", row.output, got, row.want)
		}
	}
	second := &scope{cfg: cfg, locals: cfg.locals(), each: &repeatKey{Index: lit("1")}}
	got, diags := second.prop(argument(t, blockOf(t, cfg, "resource", "aws_sqs_queue", "dlq"), "redrive_policy"))
	noDiagnostics(t, diags)
	want := cloudimport.Prop{Encoded: true, Props: []cloudimport.Prop{{Name: "deadLetterTargetArn",
		Value: cloudimport.Ref{Node: "aws_sqs_queue.main-1", Attr: []string{"arn"}}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("[count.index] in the instance 1 reads %#v, want %#v", got, want)
	}
}

func TestLowerSplat(t *testing.T) {
	cfg := readFixture(t, "lower/splat")
	s := rootScope(cfg)
	for _, row := range []struct{ output, text string }{
		{"ids", "aws_instance.web[*].id"},
		{"ids_attribute_splat", "aws_instance.web.*.id"},
	} {
		o := left(t, row.output, lowered(t, s, cfg, row.output))
		if want := deployTimeOwed("a splat", "the resource aws_instance.web"); o.Text != row.text || o.Owed != want {
			t.Errorf("%s is left as %#v, want the text %s owing %q", row.output, o, row.text, want)
		}
	}
}

func TestLowerModuleOutput(t *testing.T) {
	cfg := readFixture(t, "lower/module")
	outputs := func(call, _ string, _ bool, name string) (cloudimport.Prop, bool) {
		if call != "queue" {
			return cloudimport.Prop{}, false
		}
		switch name {
		case "url":
			return cloudimport.Prop{Value: cloudimport.Ref{Node: "module.queue.aws_sqs_queue.this",
				Attr: []string{"url"}}}, true
		case "settings":
			return cloudimport.Prop{Props: []cloudimport.Prop{{Name: "host", Value: cloudimport.Text("queue.internal")}}}, true
		}
		return cloudimport.Prop{}, false
	}
	s := &scope{cfg: cfg, outputs: outputs}
	for _, row := range []struct {
		output string
		want   cloudimport.Value
	}{
		{"db_endpoint", cloudimport.Ref{Node: "module.db", Attr: []string{"db_instance_endpoint"}}},
		{"queue_url", cloudimport.Ref{Node: "module.queue.aws_sqs_queue.this", Attr: []string{"url"}}},
		{"queue_host", cloudimport.Text("queue.internal")},
	} {
		if got := lowered(t, s, cfg, row.output); !reflect.DeepEqual(got, row.want) {
			t.Errorf("%s lowers to %#v, want %#v", row.output, got, row.want)
		}
	}
	whole := left(t, "module.db", lowered(t, s, cfg, "db_whole"))
	if want := "it reads every output of the module call db as one object, which the draft carries as no one " +
		"value"; whole.Owed != want {
		t.Errorf("module.db owes %q, want %q", whole.Owed, want)
	}
	inner := &scope{cfg: cfg, prefix: "module.app.", args: map[string]cloudimport.Prop{}}
	want := cloudimport.Ref{Node: "module.app.module.db", Attr: []string{"db_instance_endpoint"}}
	if got := lowered(t, inner, cfg, "db_endpoint"); !reflect.DeepEqual(got, want) {
		t.Errorf("in a flattened local module module.db's output lowers to %#v, want %#v", got, want)
	}
}

func TestLowerDataSource(t *testing.T) {
	cfg := readFixture(t, "lower/data")
	s := rootScope(cfg)
	for _, row := range []struct {
		output string
		want   cloudimport.Value
	}{
		{"vpc_id", cloudimport.Ref{Node: "data.aws_vpc.main", Attr: []string{"id"}}},
		{"cidr", cloudimport.Ref{Node: "data.aws_vpc.main", Attr: []string{"cidr_block_associations", "0",
			"cidr_block"}}},
	} {
		if got := lowered(t, s, cfg, row.output); !reflect.DeepEqual(got, row.want) {
			t.Errorf("%s lowers to %#v, want %#v", row.output, got, row.want)
		}
	}
}

// TestLowerJsonencode reads jsonencode's value as its members, marked
// Encoded, in either syntax: an empty object or list inside it is its
// literal, so a value every leaf of which is a literal encodes whole.
func TestLowerJsonencode(t *testing.T) {
	containers := cloudimport.Prop{Name: "container_definitions", Encoded: true, Items: []cloudimport.Prop{{
		Props: []cloudimport.Prop{
			{Name: "name", Value: cloudimport.Text("app")},
			{Name: "image", Value: cloudimport.Param{Name: "image"}},
			{Name: "essential", Value: lit("true")},
			{Name: "portMappings", Items: []cloudimport.Prop{{Props: []cloudimport.Prop{
				{Name: "containerPort", Value: lit("8080")}}}}},
			{Name: "environment", Value: lit("[]")},
			{Name: "dockerLabels", Value: lit("{}")},
		}}}}
	policy := cloudimport.Prop{Name: "policy", Encoded: true, Props: []cloudimport.Prop{
		{Name: "Version", Value: cloudimport.Text("2012-10-17")},
		{Name: "Statement", Value: lit("[]")},
		{Name: "Condition", Value: lit("{}")},
	}}
	for _, syntax := range []string{"native", "json"} {
		cfg := readFixture(t, "lower/jsonencode/"+syntax)
		s := rootScope(cfg)
		app, diags := s.body(blockOf(t, cfg, "resource", "aws_ecs_task_definition", "app").Body)
		noDiagnostics(t, diags)
		if want := []cloudimport.Prop{{Name: "family", Value: cloudimport.Text("app")}, containers}; !reflect.DeepEqual(app, want) {
			t.Errorf("%s: the task definition reads\n%#v\nwant\n%#v", syntax, app, want)
		}
		read, diags := s.body(blockOf(t, cfg, "resource", "aws_iam_policy", "read").Body)
		noDiagnostics(t, diags)
		if want := []cloudimport.Prop{{Name: "name", Value: cloudimport.Text("read")}, policy}; !reflect.DeepEqual(read, want) {
			t.Errorf("%s: the policy reads\n%#v\nwant\n%#v", syntax, read, want)
		}
		whole := read[1]
		whole.Encoded = false
		if raw, ok := literalJSON(whole); !ok || string(raw) != `{"Version":"2012-10-17","Statement":[],"Condition":{}}` {
			t.Errorf("%s: the policy's every leaf is no literal: %s, %v", syntax, raw, ok)
		}
	}
}

func TestLowerRepetition(t *testing.T) {
	cfg := readFixture(t, "lower/repetition")
	numbered := blockOf(t, cfg, "resource", "aws_sqs_queue", "numbered")
	keyed := blockOf(t, cfg, "resource", "aws_sqs_queue", "keyed")

	byIndex := &scope{cfg: cfg, each: &repeatKey{Index: lit("1")}}
	if got, _ := byIndex.lower(argument(t, numbered, "name")); !reflect.DeepEqual(got, cloudimport.Text("numbered-1")) {
		t.Errorf("count.index in the instance 1 composes %#v, want numbered-1", got)
	}
	byKey := &scope{cfg: cfg, each: &repeatKey{Key: "slow", Value: cloudimport.Prop{Props: []cloudimport.Prop{
		{Name: "delay", Value: lit("90")}}}}}
	if got, _ := byKey.lower(argument(t, keyed, "name")); !reflect.DeepEqual(got, cloudimport.Text("slow")) {
		t.Errorf("each.key in the instance slow lowers to %#v, want slow", got)
	}
	if got, _ := byKey.lower(argument(t, keyed, "delay_seconds")); !reflect.DeepEqual(got, lit("90")) {
		t.Errorf("each.value.delay in the instance slow lowers to %#v, want 90", got)
	}

	once := rootScope(cfg)
	v, _ := once.lower(argument(t, numbered, "name"))
	if o := left(t, "count.index outside an instance", v); o.Owed != "it reads count.index outside an instance "+
		"of a resource repeated by count" {
		t.Errorf("count.index outside an instance owes %q", o.Owed)
	}
	v, _ = once.lower(argument(t, keyed, "name"))
	if o := left(t, "each.key outside an instance", v); o.Text != "each.key" {
		t.Errorf("each.key outside an instance is left as %#v", o)
	}
}

// TestLowerDeployTimeText leaves each expression Terraform evaluates when it
// applies the configuration as text the draft does not write, its Owed
// naming what it is and what it reads.
func TestLowerDeployTimeText(t *testing.T) {
	cfg := readFixture(t, "lower/deploytime")
	s := rootScope(cfg)
	for _, row := range []struct {
		output, text, kind, reads string
	}{
		{"workspace", "terraform.workspace", "the workspace name", "terraform.workspace"},
		{"upper", `upper("a")`, "a call of upper", "only the literals it is written with"},
		{"lookup", `lookup(var.settings, "tier", "basic")`, "a call of lookup", "the variable settings"},
		{"conditional", `var.on ? "a" : "b"`, "a conditional", "the variable on"},
		{"for", "[for s in var.names : upper(s)]", "a for expression", "the variable names"},
		{"module_path", "path.module", "a path", "path.module"},
		{"operation", "var.n + 1", "an operation", "the variable n"},
		{"terraform_other", "terraform.applying", "the value of terraform.applying", "terraform.applying"},
	} {
		o := left(t, row.output, lowered(t, s, cfg, row.output))
		if want := deployTimeOwed(row.kind, row.reads); o.Text != row.text || o.Owed != want {
			t.Errorf("%s is left as %#v, want the text %s owing %q", row.output, o, row.text, want)
		}
	}
}

// TestLiteralEscapes reads text written with Terraform's escapes, and text
// holding a Go template's delimiters, as the text Terraform reads, in either
// syntax.
func TestLiteralEscapes(t *testing.T) {
	want := []cloudimport.Prop{
		{Name: "interpolation", Value: cloudimport.Text("${x}")},
		{Name: "directive", Value: cloudimport.Text("%{x}")},
		{Name: "go_template", Value: cloudimport.Text("{{ .Values }}")},
	}
	for _, syntax := range []string{"native", "json"} {
		cfg := readFixture(t, "lower/escapes/"+syntax)
		got, diags := rootScope(cfg).body(blockOf(t, cfg, "resource", "aws_ssm_parameter", "escapes").Body)
		noDiagnostics(t, diags)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the escapes read %#v, want %#v", syntax, got, want)
		}
	}
}

// TestBodyNestedBlocksAndListsAtTheirPaths reads a body's arguments and
// nested blocks in the order written: one block of a type an object, several
// a list, an expression's own list its items, an empty block its empty
// object; the meta-arguments, count and for_each among them, are left out.
func TestBodyNestedBlocksAndListsAtTheirPaths(t *testing.T) {
	cfg := readFixture(t, "lower/body")
	s := &scope{cfg: cfg, each: &repeatKey{Index: lit("0")}}
	got, _ := s.body(blockOf(t, cfg, "resource", "aws_security_group", "web").Body)
	text := cloudimport.Text
	cidrs := func(cs ...string) cloudimport.Prop {
		var items []cloudimport.Prop
		for _, c := range cs {
			items = append(items, cloudimport.Prop{Value: text(c)})
		}
		return cloudimport.Prop{Name: "cidr_blocks", Items: items}
	}
	want := []cloudimport.Prop{
		{Name: "name", Value: text("web-0")},
		{Name: "ingress", Items: []cloudimport.Prop{
			{Props: []cloudimport.Prop{{Name: "from_port", Value: lit("443")}, {Name: "to_port", Value: lit("443")},
				cidrs("10.0.0.0/8", "172.16.0.0/12")}},
			{Props: []cloudimport.Prop{{Name: "from_port", Value: lit("80")}, {Name: "to_port", Value: lit("80")},
				cidrs("10.0.0.0/8")}},
		}},
		{Name: "egress", Props: []cloudimport.Prop{{Name: "from_port", Value: lit("0")},
			{Name: "to_port", Value: lit("0")}, {Name: "protocol", Value: text("-1")}}},
		{Name: "timeouts", Value: lit("{}"), EmptyBlock: true},
		{Name: "tags", Props: []cloudimport.Prop{{Name: "Name", Value: text("web")}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the body reads\n%#v\nwant\n%#v", got, want)
	}
	each, diags := s.body(blockOf(t, cfg, "resource", "aws_security_group", "each").Body)
	noDiagnostics(t, diags)
	if want := []cloudimport.Prop{{Name: "name", Value: text("each")}}; !reflect.DeepEqual(each, want) {
		t.Errorf("a body writing for_each reads %#v, want %#v, for_each left out", each, want)
	}
}

// TestBodyDynamicBlockNotCarried leaves out each dynamic block, at the top of
// the body and inside a nested block, with a value-not-carried warning
// naming it and where it is written.
func TestBodyDynamicBlockNotCarried(t *testing.T) {
	cfg := readFixture(t, "lower/body")
	s := &scope{cfg: cfg, each: &repeatKey{Index: lit("0")}}
	_, diags := s.body(blockOf(t, cfg, "resource", "aws_security_group", "web").Body)
	want := cloudimport.Report(cloudimport.CodeValueNotCarried, "")
	if len(diags) != 2 {
		t.Fatalf("diagnostics = %+v, want one for each dynamic block", diags)
	}
	for i, at := range []string{"the dynamic block nested at main.tf:28", "the dynamic block ingress at main.tf:42"} {
		d := diags[i]
		if d.Code != want.Code || d.Severity != want.Severity || d.SourceRef != "main.tf" ||
			!strings.HasPrefix(d.Message, at+", whose blocks Terraform writes once for each item of its for_each") {
			t.Errorf("diagnostic %d = %+v, want value-not-carried naming %s", i, d, at)
		}
	}
}

// FuzzLowerConfig lowers every argument of every block, and every local
// value, of a fuzzed document read as a .tf and as a .tf.json file, seeded
// with every file of testdata/lower: no input panics, and two lowerings of
// one input give one result.
func FuzzLowerConfig(f *testing.F) {
	err := filepath.WalkDir(filepath.Join("testdata", "lower"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f.Add(b)
		return nil
	})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, doc []byte) {
		for _, name := range []string{"main.tf", "main.tf.json"} {
			cfg, _ := readDir(".", []file{{Name: name, Bytes: doc}})
			if cfg == nil {
				continue
			}
			if once, twice := lowerAll(cfg), lowerAll(cfg); once != twice {
				t.Fatalf("two lowerings of one input differ:\n%s\n%s", once, twice)
			}
		}
	})
}

// lowerAll lowers cfg's blocks and local values, and its variables into
// parameters, as text.
func lowerAll(cfg *config) string {
	var b strings.Builder
	s := rootScope(cfg)
	repeated := &scope{cfg: cfg, locals: s.locals, each: &repeatKey{Key: "k", Value: cloudimport.Prop{Value: cloudimport.Text("v")}}}
	for _, blk := range cfg.Blocks {
		for _, in := range []*scope{s, repeated} {
			props, diags := in.body(blk.Body)
			fmt.Fprintf(&b, "%s %q: %#v %+v\n", blk.Kind, blk.Labels, props, diags)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.locals)) {
		v, diags := s.lower(s.locals[name])
		fmt.Fprintf(&b, "local %s: %#v %+v\n", name, v, diags)
	}
	vars, diags := readParams(cfg, nil, nil)
	fmt.Fprintf(&b, "variables %#v %+v\n", vars, diags)
	return b.String()
}
