// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestPlacementTableCarriesShortCodes pins that each row of the generated check
// table prints the short code of the condition the check raises, resolved
// through the sentinel's own registration, and an explicit marker for a check
// that declares no condition.
func TestPlacementTableCarriesShortCodes(t *testing.T) {
	t.Parallel()

	state, err := readInvocationState()
	if err != nil {
		t.Fatalf("read the invocation state: %v", err)
	}

	// The expectation is read through the registry the compiler itself uses, so
	// no short code is written in this test.
	want, ok := cerrors.ShortCodeOf(resolver.ErrSchemaConformance())
	if !ok || want == "" {
		t.Fatalf("the error registry holds no short code for the schema-conformance condition")
	}
	var found *declaredCheck
	for i, ck := range state.Checks {
		for _, cond := range ck.Conditions {
			if cond.Sentinel == "ErrSchemaConformance" {
				found = &state.Checks[i]
			}
		}
	}
	if found == nil {
		t.Fatalf("no declared check names ErrSchemaConformance, so this test has no row to probe")
	}

	c, err := deriveChain()
	if err != nil {
		t.Fatalf("derive the chain: %v", err)
	}
	var b strings.Builder
	if err := writeInvocationSection(&b, c); err != nil {
		t.Fatalf("render the check section: %v", err)
	}
	table := b.String()
	if !strings.Contains(table, "| Check | Declared in | Stage | Condition | Invoked |") {
		t.Errorf("the check table has no condition column")
	}
	for _, line := range strings.Split(table, "\n") {
		if strings.HasPrefix(line, "| `"+found.Name+"` ") {
			if !strings.Contains(line, want) {
				t.Errorf("the row of %s does not print the short code %s the registry holds for its condition:\n%s",
					found.Name, want, line)
			}
			goto declaresNone
		}
	}
	t.Fatalf("no row for %s in the check table", found.Name)

declaresNone:
	const src = `package p

import "x/constraint"

var noCondition = constraint.Check[constraint.NodeView, constraint.Node]{
	Run: func(constraint.NodeView, constraint.Node) []constraint.Objection { return nil },
}
`
	file, perr := parser.ParseFile(token.NewFileSet(), "d/f.go", src, 0)
	if perr != nil {
		t.Fatalf("parse the fixture: %v", perr)
	}
	checks := declaredChecksIn("d", file, nil, shortCodes{})
	if len(checks) != 1 || len(checks[0].Conditions) != 0 {
		t.Fatalf("the fixture check was read as %+v, want one check declaring no condition", checks)
	}
	if got := conditionCell(checks[0].Conditions); got != noConditionMarker {
		t.Errorf("a check declaring no condition prints %q, want the explicit marker %q", got, noConditionMarker)
	}
}

// TestGeneratedRefusalExplainsItself pins that every refusal the generated bases
// carry states why it refuses and does not answer empty, in the panic message
// and in the method's godoc.
func TestGeneratedRefusalExplainsItself(t *testing.T) {
	t.Parallel()

	out, err := generateFor("viewbases_gen.go")
	if err != nil {
		t.Fatalf("generate the bases: %v", err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "viewbases_gen.go", out, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse the generated bases: %v", err)
	}

	refusals := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || len(fn.Body.List) != 1 {
			continue
		}
		stmt, ok := fn.Body.List[0].(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := stmt.X.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			continue
		}
		if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "panic" {
			continue
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			continue
		}
		refusals++
		message, _ := strconv.Unquote(lit.Value)
		if !strings.Contains(message, refusalReasoning) {
			t.Errorf("the refusal of %s does not carry the reasoning sentence:\n%s", fn.Name.Name, message)
		}
		doc := ""
		if fn.Doc != nil {
			doc = strings.Join(strings.Fields(fn.Doc.Text()), " ")
		}
		if !strings.Contains(doc, refusalReasoning) {
			t.Errorf("the godoc of %s does not carry the reasoning sentence:\n%s", fn.Name.Name, doc)
		}
	}
	if refusals == 0 {
		t.Fatal("the generated bases hold no refusing method, so this test has nothing to probe")
	}
}

// TestCallerGraphModelsCatalogHolderHop pins that a check invoked inside a
// package other than the one that holds the catalog, reached through a method of
// the type holding the catalog, is attributed to the surface that calls that
// method. The holder is the type whose method builds the lookup the catalog
// stage's facts read and calls into the package declaring the rule.
func TestCallerGraphModelsCatalogHolderHop(t *testing.T) {
	t.Parallel()

	files := []struct {
		dir, src string
		scope    map[string]string
	}{
		{"holder", `package holder

import "x/rules"

type Catalog struct{}

func (c *Catalog) Verify() { rules.Faults(rules.Lookup{}) }
`, map[string]string{"rules": "rules"}},
		{"rules", `package rules

import "x/constraint"

type Lookup struct{}

func Faults(l Lookup) { constraint.RunOnNodes(nil, nil, nil, HopRule) }
`, nil},
		{"surface", `package surface

func Entry(c *Catalog) { c.Verify() }
`, nil},
	}
	graph := &callState{Nodes: map[string]*funcNode{}}
	for _, f := range files {
		file, err := parser.ParseFile(token.NewFileSet(), f.dir+"/f.go", f.src, 0)
		if err != nil {
			t.Fatalf("parse the %s fixture: %v", f.dir, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			node := &funcNode{Dir: f.dir, Name: declaredName(fn), Exported: fn.Name.IsExported()}
			node.Key = f.dir + "::" + node.Name
			collectCalls(fn.Body, f.dir, f.scope, parameterNames(fn), map[string]bool{"RunOnNodes": true}, node)
			graph.Nodes[node.Key] = node
			graph.Order = append(graph.Order, node.Key)
		}
	}

	reaches := func() bool {
		var sites []stageSite
		indexOf := map[string]int{}
		for _, key := range graph.Order {
			for _, tr := range graph.Nodes[key].Traversals {
				indexOf[key+"\x00"+tr.Check] = len(sites)
				sites = append(sites, stageSite{Func: key, Check: tr.Check, Stage: "s"})
			}
		}
		full := reachFixedPoint(graph, sites, indexOf, false)
		return !full["surface::Entry"].empty()
	}

	if reaches() {
		t.Fatal("the surface reaches the rule before the hop is modelled, so the fixture does not exercise it")
	}
	modelCatalogHolderHop(graph, map[string]bool{"Lookup": true})
	if !reaches() {
		t.Errorf("the surface calling the holder's method is not attributed the check invoked in the package " +
			"the holder calls into")
	}
}

// TestCallerPageStatesTheCatalogHolderHop pins that the generated page names the
// one call the read follows through a value, says what that edge rests on, and no
// longer claims a plain lower bound or that every method call is followed nowhere.
func TestCallerPageStatesTheCatalogHolderHop(t *testing.T) {
	t.Parallel()

	out, err := generateFor("constraint-placement-table.md")
	if err != nil {
		t.Fatalf("generate the placement table: %v", err)
	}
	page := strings.Join(strings.Fields(string(out)), " ")
	for _, want := range []string{
		"**The one hop.**",
		"no other production type declares a method of that name",
		"rests on the name being unique",
		"an estimate and not a lower bound",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page's bounds text does not say %q", want)
		}
	}
	if strings.Contains(page, "in a variable. It follows no call through any other value") {
		t.Errorf("the page still says every method on a receiver is followed nowhere")
	}
	if strings.Contains(page, "**A reach is a lower bound.**") {
		t.Errorf("the page still claims a plain lower bound")
	}
}
