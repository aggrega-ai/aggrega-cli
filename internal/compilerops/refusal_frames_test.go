// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compilerops

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/analyzer"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// terminalDetectionTargets returns the type each errors.As detection branch of
// the terminal renderer's formatCompilerErrorAt looks for, spelled as the source
// spells it (package qualifier and type name), read from the renderer's own file.
func terminalDetectionTargets(t *testing.T) []string {
	t.Helper()
	path := filepath.Join("..", "..", "cmd", "aggrega", "error_format.go")
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	var fn *ast.FuncDecl
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.Name == "formatCompilerErrorAt" {
			fn = f
		}
	}
	if fn == nil {
		t.Fatalf("formatCompilerErrorAt not found in %s", path)
	}
	// Each detection variable is declared `var x *pkg.Type`.
	declared := map[string]string{}
	ast.Inspect(fn, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		star, ok := vs.Type.(*ast.StarExpr)
		if !ok {
			return true
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		for _, name := range vs.Names {
			declared[name.Name] = pkg.Name + "." + sel.Sel.Name
		}
		return true
	})
	var targets []string
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		fun, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || fun.Sel.Name != "As" {
			return true
		}
		addr, ok := call.Args[1].(*ast.UnaryExpr)
		if !ok {
			return true
		}
		id, ok := addr.X.(*ast.Ident)
		if !ok {
			return true
		}
		if typ, ok := declared[id.Name]; ok {
			targets = append(targets, typ)
		}
		return true
	})
	sort.Strings(targets)
	return targets
}

// TestClassifyFrameClaimsEveryTypeTheTerminalRendersOnItsOwnTerms holds the
// classification to the terminal renderer's detection branches. The set of claimed
// types is read from those branches, so no list of it lives here to drift; the
// values below only turn a type name the branches use into an instance, and a
// branch whose type has none fails loudly instead of being skipped.
func TestClassifyFrameClaimsEveryTypeTheTerminalRendersOnItsOwnTerms(t *testing.T) {
	// The envelope branch is FrameEnvelope, not FrameClaimed.
	const envelope = "cerrors.CompilerError"
	instances := map[string]error{
		"compilerops.SkipContextError":      &SkipContextError{},
		"resolver.ResolverError":            &resolver.ResolverError{},
		"validator.WorkloadValidationError": &validator.WorkloadValidationError{},
		"validator.ValidationError":         &validator.ValidationError{},
		"analyzer.AnalysisError":            &analyzer.AnalysisError{},
		envelope:                            nil,
	}
	targets := terminalDetectionTargets(t)
	if len(targets) == 0 {
		t.Fatal("no detection branch read from the terminal renderer")
	}
	for _, typ := range targets {
		if typ == envelope {
			continue
		}
		inst, ok := instances[typ]
		if !ok {
			t.Errorf("terminal renderer detects %s on its own terms and this test has no instance of it; add one, and add the type to ClassifyFrame", typ)
			continue
		}
		if got := ClassifyFrame(inst); got != FrameClaimed {
			t.Errorf("ClassifyFrame(%s) = %v, want FrameClaimed", typ, got)
		}
	}
}
