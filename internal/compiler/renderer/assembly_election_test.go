// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAssemblyElectionFirstNameIsTheFirstNonEmptyResolvedValue holds the name the
// assembler is handed to the first boundary, in the order the group heard them,
// that resolved the annotation to something.
func TestAssemblyElectionFirstNameIsTheFirstNonEmptyResolvedValue(t *testing.T) {
	named := dispatchKey{Path: "out/a", Provider: "p"}
	unnamed := dispatchKey{Path: "out/b", Provider: "p"}

	var names types.OrderedMap[string]
	names.Set("one", "")
	names.Set("two", "b")
	names.Set("three", "c")

	elections := &assemblyElections{byGroup: map[dispatchKey]assemblyElection{
		named:   {nameAnnotation: "x/name", names: names},
		unnamed: {},
	}}

	if got := elections.firstName(named); got != "b" {
		t.Errorf("firstName over names (\"\", b, c) = %q, want %q", got, "b")
	}
	if got := elections.firstName(unnamed); got != "" {
		t.Errorf("firstName over a record with no name annotation = %q, want empty", got)
	}
	if got := elections.firstName(dispatchKey{Path: "absent"}); got != "" {
		t.Errorf("firstName for a group nothing was recorded for = %q, want empty", got)
	}
}

// TestOrchestratorReadsBoundaryAnnotationsOnlyForTheElection holds the render
// entry point to one read of the boundary annotation cascade for naming: it never
// indexes the resolved annotations by boundary, because the election record
// already holds what each boundary resolved.
func TestOrchestratorReadsBoundaryAnnotationsOnlyForTheElection(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "orchestrator.go", nil, 0)
	if err != nil {
		t.Fatalf("parse orchestrator.go: %v", err)
	}
	var found *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "RenderAll" {
			found = fn
		}
	}
	if found == nil {
		t.Fatal("RenderAll is not declared in orchestrator.go")
	}
	ast.Inspect(found, func(n ast.Node) bool {
		idx, ok := n.(*ast.IndexExpr)
		if !ok {
			return true
		}
		if sel, ok := idx.X.(*ast.SelectorExpr); ok && sel.Sel.Name == "BoundaryAnnotations" {
			t.Errorf("RenderAll indexes BoundaryAnnotations by boundary; read the election record instead")
		}
		return true
	})
}
