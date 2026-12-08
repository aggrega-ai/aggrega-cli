// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"embed"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"testing"
)

// packageSources is this package's source as the build compiling this test read
// it, so the census below judges the files the test binary was built from.
//
//go:embed *.go
var packageSources embed.FS

// providerCapabilityMethods are the crossings every provider carries on
// [Provider] itself: workload synthesis, artifact placement and the delimiter
// pair artifact entries are read with. The census reads Provider's declared
// methods as well; these are named again so that moving one of them back out
// into an interface of its own, behind an assertion, is still refused rather
// than leaving the census reading a Provider that no longer declares it.
var providerCapabilityMethods = []string{"SynthesizeWorkload", "EmitArtifacts", "ArtifactTemplateDelimiters"}

// TestProviderSeamHasNoOptionalAssertions holds that no code of this package
// type-asserts an engine to an interface carrying a method every provider
// carries. Every provider implements the whole of Provider, so such an assertion
// cannot fail on one, and the branch behind its failure is code no render
// reaches: a refusal that never fires, or a fallback that never applies. The
// method is called on the Provider instead.
func TestProviderSeamHasNoOptionalAssertions(t *testing.T) {
	fset := token.NewFileSet()
	var files []*ast.File
	err := fs.WalkDir(packageSources, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(name, "_test.go") {
			return err
		}
		src, err := packageSources.ReadFile(name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			return err
		}
		files = append(files, file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no source of this package was read, so the census judged nothing")
	}
	for _, offender := range providerSeamAssertions(fset, files) {
		t.Error(offender)
	}
}

// TestProviderSeamCensusFindsEveryAssertionShape proves the census can fail. Each
// row is a source asserting an engine to an interface that carries a Provider
// method, in one of the shapes such an assertion can take: a named interface
// carrying one of the capability methods, one carrying a method Provider declares
// and the capability list does not name, an interface literal, a case of a type
// switch, and an interface that only embeds one declaring such a method. The last
// row asserts an interface carrying no Provider method and must raise nothing.
func TestProviderSeamCensusFindsEveryAssertionShape(t *testing.T) {
	const head = `package p

type Provider interface {
	Render() error
	Contract() bool
}
`
	rows := []struct {
		name string
		src  string
		want []string
	}{
		{"a named interface carrying a capability method", head + `
type Placer interface{ EmitArtifacts() error }

func f(e Provider) { _, _ = e.(Placer) }
`, []string{"p.go:10: type assertion to Placer, which declares EmitArtifacts"}},
		{"a named interface carrying a declared Provider method", head + `
type Lister interface{ Contract() bool }

func f(e Provider) { _, _ = e.(Lister) }
`, []string{"p.go:10: type assertion to Lister, which declares Contract"}},
		{"an interface literal", head + `
func f(e Provider) {
	if d, ok := e.(interface{ ArtifactTemplateDelimiters() (string, string) }); ok {
		_, _ = d.ArtifactTemplateDelimiters()
	}
}
`, []string{"p.go:9: type assertion to interface{...}, which declares ArtifactTemplateDelimiters"}},
		{"a case of a type switch", head + `
type Synth interface{ SynthesizeWorkload() error }

func f(e Provider) {
	switch e.(type) {
	case Synth:
	}
}
`, []string{"p.go:12: type assertion to Synth, which declares SynthesizeWorkload"}},
		{"an interface that only embeds a declaring one", head + `
type Synth interface{ SynthesizeWorkload() error }
type Wider interface{ Synth }

func f(e Provider) { _, _ = e.(Wider) }
`, []string{"p.go:11: type assertion to Wider, which declares SynthesizeWorkload"}},
		{"an interface carrying no Provider method", head + `
type Codec interface{ PipelineCodec() bool }

func f(e Provider) { _, _ = e.(Codec) }
`, nil},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "p.go", row.src, 0)
			if err != nil {
				t.Fatal(err)
			}
			got := providerSeamAssertions(fset, []*ast.File{file})
			if fmt.Sprint(got) != fmt.Sprint(row.want) {
				t.Errorf("census raised %q; want %q", got, row.want)
			}
		})
	}
}

// providerSeamAssertions names each type assertion, and each case of a type
// switch, whose target is an interface declaring a method of Provider or one of
// providerCapabilityMethods. A target declared in another package is not read,
// because its methods are not in these files.
func providerSeamAssertions(fset *token.FileSet, files []*ast.File) []string {
	interfaces := map[string]*ast.InterfaceType{}
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				ts := spec.(*ast.TypeSpec)
				if it, ok := ts.Type.(*ast.InterfaceType); ok {
					interfaces[ts.Name.Name] = it
				}
			}
		}
	}

	carried := map[string]bool{}
	for _, m := range providerCapabilityMethods {
		carried[m] = true
	}
	if provider, ok := interfaces["Provider"]; ok {
		for _, m := range interfaceMethods(provider, interfaces, map[*ast.InterfaceType]bool{}) {
			carried[m] = true
		}
	}

	var out []string
	check := func(at token.Pos, target ast.Expr) {
		for {
			paren, ok := target.(*ast.ParenExpr)
			if !ok {
				break
			}
			target = paren.X
		}
		var it *ast.InterfaceType
		label := "interface{...}"
		switch target := target.(type) {
		case *ast.Ident:
			it = interfaces[target.Name]
			label = target.Name
		case *ast.InterfaceType:
			it = target
		}
		if it == nil {
			return
		}
		for _, m := range interfaceMethods(it, interfaces, map[*ast.InterfaceType]bool{}) {
			if carried[m] {
				pos := fset.Position(at)
				out = append(out, fmt.Sprintf("%s:%d: type assertion to %s, which declares %s", pos.Filename, pos.Line, label, m))
				return
			}
		}
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.TypeAssertExpr:
				if n.Type != nil {
					check(n.Pos(), n.Type)
				}
			case *ast.TypeSwitchStmt:
				for _, stmt := range n.Body.List {
					for _, target := range stmt.(*ast.CaseClause).List {
						check(target.Pos(), target)
					}
				}
			}
			return true
		})
	}
	return out
}

// interfaceMethods lists the methods an interface declares, in declaration order,
// including those of the interfaces of this package it embeds.
func interfaceMethods(it *ast.InterfaceType, interfaces map[string]*ast.InterfaceType, seen map[*ast.InterfaceType]bool) []string {
	if seen[it] {
		return nil
	}
	seen[it] = true
	var out []string
	for _, field := range it.Methods.List {
		if len(field.Names) > 0 {
			for _, name := range field.Names {
				out = append(out, name.Name)
			}
			continue
		}
		if embedded, ok := field.Type.(*ast.Ident); ok {
			if inner, ok := interfaces[embedded.Name]; ok {
				out = append(out, interfaceMethods(inner, interfaces, seen)...)
			}
		}
	}
	return out
}
