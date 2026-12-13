// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package parsercore_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/aggrega-ai/aggrega-cli/plugins/parsercore"
)

// parseFunc is the shared shape of every starter conversion, so one table can
// drive the round-trip, determinism, and malformed-input assertions across all
// four formats.
type parseFunc func([]byte) abi.ParseOutput

// TestParsers_RoundTripCanonicalTree pins the canonical tree each starter parser
// produces for a representative input. The expected tree is the byte-exact JSON a
// consumer receives, so the assertions double as the format's tree contract.
func TestParsers_RoundTripCanonicalTree(t *testing.T) {
	cases := []struct {
		name  string
		parse parseFunc
		src   string
		tree  string
	}{
		{
			name:  "json",
			parse: parsercore.ParseJSON,
			src:   `{"replicas": 3, "image": "nginx", "ports": [80, 443], "enabled": true}`,
			tree:  `{"enabled":true,"image":"nginx","ports":[80,443],"replicas":3}`,
		},
		{
			name:  "jsonc",
			parse: parsercore.ParseJSONC,
			src: "{\n  // the image\n  \"replicas\": 3, \"image\": \"nginx\", /* both ports */ \"ports\": [80, 443,],\n" +
				"  \"enabled\": true,\n}",
			tree: `{"enabled":true,"image":"nginx","ports":[80,443],"replicas":3}`,
		},
		{
			name:  "yaml",
			parse: parsercore.ParseYAML,
			src:   "replicas: 3\nimage: nginx\nports:\n  - 80\n  - 443\nenabled: true\n",
			tree:  `{"enabled":true,"image":"nginx","ports":[80,443],"replicas":3}`,
		},
		{
			name:  "toml",
			parse: parsercore.ParseTOML,
			src:   "replicas = 3\nimage = \"nginx\"\nports = [80, 443]\nenabled = true\n",
			tree:  `{"enabled":true,"image":"nginx","ports":[80,443],"replicas":3}`,
		},
		{
			name:  "hcl",
			parse: parsercore.ParseHCL,
			src:   "replicas = 3\nimage = \"nginx\"\nports = [80, 443]\nenabled = true\n",
			tree:  `{"enabled":true,"image":"nginx","ports":[80,443],"replicas":3}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := tc.parse([]byte(tc.src))
			if len(out.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %+v", out.Diagnostics)
			}
			if got := string(out.Tree); got != tc.tree {
				t.Fatalf("tree mismatch\n got: %s\nwant: %s", got, tc.tree)
			}
		})
	}
}

// TestHCLParser_BlocksAndPointers proves the HCL-specific structure: blocks nest
// under type then labels and collect into arrays, and a non-literal attribute
// (a resource reference) is preserved as its raw source text rather than dropped.
func TestHCLParser_BlocksAndPointers(t *testing.T) {
	src := `resource "aws_db_instance" "main" {
  engine = "postgres"
  size   = 20
}

resource "aws_db_instance" "replica" {
  replicate_source_db = aws_db_instance.main.id
}
`
	out := parsercore.ParseHCL([]byte(src))
	if len(out.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", out.Diagnostics)
	}
	want := `{"resource":{"aws_db_instance":{"main":[{"engine":"postgres","size":20}],"replica":[{"replicate_source_db":"aws_db_instance.main.id"}]}}}`
	if got := string(out.Tree); got != want {
		t.Fatalf("tree mismatch\n got: %s\nwant: %s", got, want)
	}
}

// TestParsers_MalformedYieldsDiagnostic proves a malformed source reports an error
// diagnostic rather than crashing — the contract that lets a consumer surface a
// parse failure as a finding. The formats that cannot partially recover a value
// (json, yaml, toml) return a null tree; HCL recovers whatever parsed and returns
// that partial tree alongside the diagnostics, so it is exempt from the null-tree
// assertion.
func TestParsers_MalformedYieldsDiagnostic(t *testing.T) {
	cases := []struct {
		name         string
		parse        parseFunc
		src          string
		wantNullTree bool
	}{
		{"json", parsercore.ParseJSON, `{"broken": }`, true},
		{"yaml", parsercore.ParseYAML, "key: [unterminated\n", true},
		{"toml", parsercore.ParseTOML, "key = = 1\n", true},
		{"hcl", parsercore.ParseHCL, "resource \"x\" {\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := tc.parse([]byte(tc.src))
			if len(out.Diagnostics) == 0 {
				t.Fatalf("malformed %s produced no diagnostic; tree=%s", tc.name, out.Tree)
			}
			hasError := false
			for _, d := range out.Diagnostics {
				if d.Severity == abi.SeverityHalt {
					hasError = true
				}
			}
			if !hasError {
				t.Fatalf("malformed %s produced no halt-severity diagnostic: %+v", tc.name, out.Diagnostics)
			}
			if tc.wantNullTree && string(out.Tree) != "null" {
				t.Fatalf("malformed %s tree = %s; want null", tc.name, out.Tree)
			}
		})
	}
}

// TestParsers_Deterministic pins the byte-identity invariant: parsing the same
// source twice yields a byte-identical tree, for every starter format.
func TestParsers_Deterministic(t *testing.T) {
	cases := []struct {
		name  string
		parse parseFunc
		src   string
	}{
		{"json", parsercore.ParseJSON, `{"b": 2, "a": 1, "c": {"z": 3, "y": 4}}`},
		{"yaml", parsercore.ParseYAML, "b: 2\na: 1\nc:\n  z: 3\n  y: 4\n"},
		{"toml", parsercore.ParseTOML, "b = 2\na = 1\n[c]\nz = 3\ny = 4\n"},
		{"hcl", parsercore.ParseHCL, "b = 2\na = 1\nc = { z = 3, y = 4 }\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			first := tc.parse([]byte(tc.src))
			second := tc.parse([]byte(tc.src))
			if !bytes.Equal(first.Tree, second.Tree) {
				t.Fatalf("non-deterministic %s tree:\n first: %s\nsecond: %s", tc.name, first.Tree, second.Tree)
			}
		})
	}
}

// TestParsers_IntegerPrecision proves large integers keep their exact digits
// rather than degrading through float64, so a tree round-trips a value a consumer
// can trust.
func TestParsers_IntegerPrecision(t *testing.T) {
	const big = "9007199254740993" // 2^53 + 1, unrepresentable exactly as float64
	out := parsercore.ParseJSON([]byte(`{"n": ` + big + `}`))
	if len(out.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", out.Diagnostics)
	}
	want := `{"n":` + big + `}`
	if got := string(out.Tree); got != want {
		t.Fatalf("integer precision lost\n got: %s\nwant: %s", got, want)
	}
}

// TestHCLParser_NumbersPastTheExponentBoundKeepTheirSourceText writes a number
// literal within hclconst.MaxNumberExponent with every digit, and leaves an
// attribute holding one past it either way as its source text, without writing
// its digits, a template interpolating one among them: 1e600000000 is a few
// bytes of source and hundreds of millions of digits.
func TestHCLParser_NumbersPastTheExponentBoundKeepTheirSourceText(t *testing.T) {
	src := "huge = 1e600000000\ntiny = 1e-600000000\nlisted = [1, 1e600000000]\nscaled = 1e3\n" +
		"negated = -2.50\ntext = \"n-${1e600000000}\"\n"
	out := parsercore.ParseHCL([]byte(src))
	if len(out.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", out.Diagnostics)
	}
	want := `{"huge":"1e600000000","listed":"[1, 1e600000000]","negated":-2.5,"scaled":1000,` +
		`"text":"\"n-${1e600000000}\"","tiny":"1e-600000000"}`
	if got := string(out.Tree); got != want {
		t.Fatalf("tree mismatch\n got: %s\nwant: %s", got, want)
	}
}

// TestHCLParser_ExpressionsNotOperationFreeKeepTheirSourceText evaluates only
// an operation-free expression, and leaves every other one — an operation, a
// conversion of text to a number inside one, a template interpolating one, a
// product of a thousand terms, a conditional — as its source text, evaluating
// none of it: 1*"1e600000000" makes a number of hundreds of millions of digits
// as HCL evaluates it, which a template would write in full.
func TestHCLParser_ExpressionsNotOperationFreeKeepTheirSourceText(t *testing.T) {
	product := "1" + strings.Repeat("*1e-300", 999)
	src := "converted = 1*\"1e600000000\"\ninterpolated = \"n-${1*\"1e600000000\"}\"\nsum = 1 + 2\n" +
		"product = " + product + "\nchosen = true ? 1 : 2\nliteral = [1, \"a\", { b = true }]\n"
	out := parsercore.ParseHCL([]byte(src))
	if len(out.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", out.Diagnostics)
	}
	want := `{"chosen":"true ? 1 : 2","converted":"1*\"1e600000000\"","interpolated":"\"n-${1*\"1e600000000\"}\"",` +
		`"literal":[1,"a",{"b":true}],"product":"` + product + `","sum":"1 + 2"}`
	if got := string(out.Tree); got != want {
		t.Fatalf("tree mismatch\n got: %s\nwant: %s", got, want)
	}
}

// TestHCLParser_ATemplateInterpolatedInATemplateKeepsItsSourceText leaves a
// template interpolated in a template, within parentheses or not, as its
// source text, evaluating none of it, and evaluates a template interpolating
// a literal: HCL writes a template's text anew at every level it is
// interpolated at.
func TestHCLParser_ATemplateInterpolatedInATemplateKeepsItsSourceText(t *testing.T) {
	src := "nested = \"a${\"b\"}\"\nwrapped = \"a${(\"b${\"c\"}\")}\"\nplain = \"a${1}\"\n"
	out := parsercore.ParseHCL([]byte(src))
	if len(out.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", out.Diagnostics)
	}
	want := `{"nested":"\"a${\"b\"}\"","plain":"a1","wrapped":"\"a${(\"b${\"c\"}\")}\""}`
	if got := string(out.Tree); got != want {
		t.Fatalf("tree mismatch\n got: %s\nwant: %s", got, want)
	}
}

// TestHCLParser_AMalformedNumberLiteralYieldsItsHaltDiagnostic gives the parser
// number literals HCL refuses as malformed. Each yields a halt diagnostic and a
// tree that is JSON, never a crash: the attribute whose literal HCL could not
// read keeps its source text.
func TestHCLParser_AMalformedNumberLiteralYieldsItsHaltDiagnostic(t *testing.T) {
	for _, src := range []string{"a = 1.5.5\n", "a = 1..5\n", "a = 1.5.5.5\n", "a = 1e5.5\n"} {
		t.Run(strings.TrimSpace(src), func(t *testing.T) {
			out := parsercore.ParseHCL([]byte(src))
			halted := false
			for _, d := range out.Diagnostics {
				halted = halted || d.Severity == abi.SeverityHalt
			}
			if !halted {
				t.Fatalf("no halt diagnostic: %+v", out.Diagnostics)
			}
			if !json.Valid(out.Tree) {
				t.Fatalf("tree %q is not JSON", out.Tree)
			}
		})
	}
}
