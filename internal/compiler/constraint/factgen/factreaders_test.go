// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// factsRetainedWithoutReader names each declared fact that no production code
// reads, with the reason it stays declared rather than being withdrawn.
//
// Declaring a fact puts its accessor on its stage's view, and every presentation
// of that stage or a later one then answers it, so a fact nothing reads costs an
// implementation and generated code without answering any rule's question. Each
// fact here is therefore either waiting for the rule that reads it or carries a
// declaration something else derives from, and the reason says which. Whether a
// waiting fact is finally read or withdrawn is decided when its rule is proposed.
//
// The list only shrinks. The census below fails on a fact with no reader that is
// missing here, and on an entry whose fact gained a reader, so an entry leaves the
// moment it stops being true.
var factsRetainedWithoutReader = map[string]string{
	"artifact-projection-content": "It answers what one artifact projected to, beside the name set the " +
		"artifact axis enumerates; only tests of the retained projection read it, and no rule over an " +
		"artifact's projected content has been placed.",
	"authored-component-schema-text": "It answers a component type's configuration contract as written, " +
		"for a rule over the written form rather than the compiled one; no such rule has been placed.",
	"boundary-declared-component-references": "It is the only fact keyed by a boundary's component " +
		"reference, so the subject kind the rules over those entries run over derives from its " +
		"declaration; the traversal hands each rule its entry from the same fold, so none needs the set " +
		"through this accessor.",
	"release-authored-edge-configurations": "It is the only fact keyed by a Release per-edge entry, so " +
		"the subject kind the rules over those entries run over derives from its declaration; the " +
		"traversal hands each rule its entry from the same walk, so none needs the set through this " +
		"accessor.",
	"resolved-parameter": "It is the only fact keyed by a node's parameter, so the subject kind the " +
		"parameter traversal invokes a rule with derives from its declaration; no rule over a node's " +
		"resolved parameters has been placed.",
	"socket-infra-schema-text": "It answers the contract a dependency socket declares over the " +
		"operator's per-edge configuration, as written, for a rule over the written form; no such rule " +
		"has been placed.",
	"socket-value-schema-text": "It answers the contract a dependency socket declares over the " +
		"developer's per-edge configuration, as written, for a rule over the written form; no such rule " +
		"has been placed.",
	"values-mapping-template-refs": "It answers the context paths an inline values mapping reads, " +
		"collected in the direction a rule reporting values nothing reads needs; no such rule has been " +
		"placed.",
}

// factReaderCensus is what the reader census found over the module's production
// source.
type factReaderCensus struct {
	// Reads are, per fact name, the sites reading its accessor, as file:line in
	// walk order.
	Reads map[string][]string

	// Undecided are, per fact name, the sites naming its accessor whose operand
	// the census could not give a type, so it cannot say whether they read it.
	Undecided map[string][]string

	// Sites is how many selections naming some fact's accessor the census
	// classified, readers or not. A census that classified none has measured
	// nothing.
	Sites int
}

// censusFactReaders finds, for each declared fact, the production sites that read
// its accessor.
//
// A site reads a fact when it selects a method of the accessor's name whose
// signature is the accessor's own: a call, a method value handed on as a function,
// or a method expression. The selection is decided by type-checking the package
// holding it, not by its spelling, and that is what the census needs: the
// presentations implementing the views often keep a fact's value in a structure
// field named after the fact, so a by-name search counts each such field access as
// a reader and finds facts read that nothing asks for.
//
// Three things that select the accessor are not readers. A generated file, whose
// accessor uses are the views' own scaffolding. A method of the accessor's own
// name reaching the same accessor on another value, which forwards the question
// rather than asking it. And a selection whose signature differs, which is some
// other type's method sharing the name.
//
// The source is the module read's production set: test files and the packages
// only tests import are outside it. Packages outside this module are given to
// the type-checker as empty stand-ins, since every view, presentation and rule
// is declared inside it; a site whose operand's type runs through one of those
// stand-ins gets no type, and is reported as undecided rather than counted
// either way.
func censusFactReaders(m *moduleSource, constraintDir string, decls []factDecl) (factReaderCensus, error) {
	out := factReaderCensus{Reads: map[string][]string{}, Undecided: map[string][]string{}}

	factOfAccessor := map[string]string{}
	for _, f := range decls {
		factOfAccessor[accessorName(f.Name)] = f.Name
	}

	byDir := map[string][]sourceFile{}
	var dirs []string
	for _, f := range m.Files {
		if _, seen := byDir[f.Dir]; !seen {
			dirs = append(dirs, f.Dir)
		}
		byDir[f.Dir] = append(byDir[f.Dir], f)
	}
	if len(byDir[constraintDir]) == 0 {
		return out, fmt.Errorf("the module read holds no production file in %s, where the views are "+
			"declared, so no accessor's signature can be read", constraintDir)
	}

	tc := &sourceTypeChecker{m: m, byDir: byDir, pkgs: map[string]*types.Package{},
		infos: map[string]*types.Info{}, standIns: map[string]*types.Package{}}
	views := tc.check(constraintDir)

	accessorType := map[string]types.Type{}
	for _, f := range decls {
		view := views.Scope().Lookup(viewName(f.Stage))
		if view == nil {
			return out, fmt.Errorf("fact %q is declared at stage %q and %s declares no %s, so the "+
				"views were not regenerated from the registry", f.Name, f.Stage, constraintDir, viewName(f.Stage))
		}
		method, _, _ := types.LookupFieldOrMethod(view.Type(), false, views, accessorName(f.Name))
		fn, ok := method.(*types.Func)
		if !ok {
			return out, fmt.Errorf("%s declares no %s accessor for fact %q, so the views were not "+
				"regenerated from the registry", viewName(f.Stage), accessorName(f.Name), f.Name)
		}
		accessorType[f.Name] = fn.Type()
	}

	for _, dir := range dirs {
		var named []sourceFile
		for _, f := range byDir[dir] {
			if !generatedSource(f.Path) && namesAnAccessor(f.File, factOfAccessor) {
				named = append(named, f)
			}
		}
		if len(named) == 0 {
			continue
		}
		tc.check(dir)
		info := tc.infos[dir]
		for _, f := range named {
			for _, decl := range f.File.Decls {
				var forwarding string
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv != nil {
					forwarding = fn.Name.Name
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					fact := factOfAccessor[sel.Sel.Name]
					if fact == "" || sel.Sel.Name == forwarding {
						return true
					}
					site := fmt.Sprintf("%s:%d", f.Path, m.Fset.Position(sel.Sel.Pos()).Line)
					if selection, ok := info.Selections[sel]; ok {
						out.Sites++
						if selection.Kind() != types.FieldVal &&
							types.Identical(selection.Obj().Type(), accessorType[fact]) {
							out.Reads[fact] = append(out.Reads[fact], site)
						}
						return true
					}
					// A qualified identifier names a package's declaration, never a
					// method of a value, so it is no reader of any accessor.
					if qualifier, ok := sel.X.(*ast.Ident); ok {
						if _, isPackage := info.Uses[qualifier].(*types.PkgName); isPackage {
							return true
						}
					}
					out.Undecided[fact] = append(out.Undecided[fact], site)
					return true
				})
			}
		}
	}
	return out, nil
}

// generatedSource reports whether a file is one this module generates, whose
// uses of an accessor are scaffolding rather than a reader.
func generatedSource(file string) bool {
	return strings.HasSuffix(file, "_gen.go")
}

// namesAnAccessor reports whether a file holds any selector spelled as a fact's
// accessor, which is what makes its package worth type-checking.
func namesAnAccessor(f *ast.File, factOfAccessor map[string]string) bool {
	var found bool
	ast.Inspect(f, func(n ast.Node) bool {
		if found {
			return false
		}
		if sel, ok := n.(*ast.SelectorExpr); ok && factOfAccessor[sel.Sel.Name] != "" {
			found = true
		}
		return !found
	})
	return found
}

// sourceTypeChecker type-checks this module's production packages from the
// module read's own parse, each once, and stands an empty package in for every
// import from outside the module.
type sourceTypeChecker struct {
	m        *moduleSource
	byDir    map[string][]sourceFile
	pkgs     map[string]*types.Package
	infos    map[string]*types.Info
	standIns map[string]*types.Package
}

// Import resolves an import path for the type-checker.
func (c *sourceTypeChecker) Import(importPath string) (*types.Package, error) {
	if dir, ok := c.m.dirOfImportPath(strconv.Quote(importPath)); ok && len(c.byDir[dir]) > 0 {
		return c.check(dir), nil
	}
	if p, ok := c.standIns[importPath]; ok {
		return p, nil
	}
	p := types.NewPackage(importPath, path.Base(importPath))
	p.MarkComplete()
	c.standIns[importPath] = p
	return p, nil
}

// check type-checks one package directory, once, and returns its package.
//
// The errors the stand-ins cause are expected and dropped: a reference into a
// stand-in has no type, and every site that depends on one is reported by the
// census as undecided rather than read through a type it does not have.
func (c *sourceTypeChecker) check(dir string) *types.Package {
	if p, ok := c.pkgs[dir]; ok {
		return p
	}
	importPath := c.m.Path
	if dir != "." {
		importPath += "/" + dir
	}
	// The language refuses an import cycle, so a package is never re-entered
	// while it is being checked; the placeholder makes that structural here too.
	c.pkgs[dir] = types.NewPackage(importPath, path.Base(dir))
	files := make([]*ast.File, 0, len(c.byDir[dir]))
	for _, f := range c.byDir[dir] {
		files = append(files, f.File)
	}
	info := &types.Info{
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Uses:       map[*ast.Ident]types.Object{},
	}
	conf := types.Config{Importer: c, Error: func(error) {}, FakeImportC: true}
	p, _ := conf.Check(importPath, c.m.Fset, files, info)
	c.pkgs[dir] = p
	c.infos[dir] = info
	return p
}

// factReaderFindings is what the partition reports: facts with no reader and no
// recorded reason, and recorded reasons that no longer hold.
type factReaderFindings struct {
	unexplained []string
	stale       []string
}

// partitionFactReaders sets the declared facts against the census and the
// retained list.
//
// It is one implementation rather than one per caller, so the calibration that
// plants an unread fact exercises the very partition the gate reads.
func partitionFactReaders(decls []factDecl, reads map[string][]string, retained map[string]string) factReaderFindings {
	declared := map[string]bool{}
	var out factReaderFindings
	for _, f := range decls {
		declared[f.Name] = true
		if _, listed := retained[f.Name]; !listed && len(reads[f.Name]) == 0 {
			out.unexplained = append(out.unexplained, f.Name)
		}
	}
	for name, why := range retained {
		switch {
		case !declared[name]:
			out.stale = append(out.stale, name+" (no fact of that name is declared)")
		case why == "":
			out.stale = append(out.stale, name+" (recorded with no reason given)")
		case len(reads[name]) > 0:
			out.stale = append(out.stale, name+" (read at "+strings.Join(reads[name], ", ")+")")
		}
	}
	sort.Strings(out.unexplained)
	sort.Strings(out.stale)
	return out
}

// constraintModuleDir is the views' package directory relative to the module
// root, derived from the same relative spelling the regeneration targets use.
func constraintModuleDir(t *testing.T, m *moduleSource) string {
	t.Helper()
	abs, err := filepath.Abs(constraintPackageDir)
	if err != nil {
		t.Fatalf("locate %s: %v", constraintPackageDir, err)
	}
	rel, err := filepath.Rel(m.Root, abs)
	if err != nil {
		t.Fatalf("place %s under the module root %s: %v", abs, m.Root, err)
	}
	return filepath.ToSlash(rel)
}

// TestEveryDeclaredFactHasAProductionReaderOrARetainedReason holds the registry
// to its readers: a declared fact that no production code reads fails here unless
// factsRetainedWithoutReader states why it stays, and an entry there whose fact
// has since gained a reader fails too.
//
// What it cannot see, stated so a green is not read as more than it is: a reader
// in a file the module read leaves out (a test, a package only tests import, a
// nested module) does not count, which is the point; and a reader whose operand
// passes through a package from outside this module has no type here, so it is
// reported as undecided. An undecided site fails the test only where it is the
// one thing that could make a fact with no confirmed reader read.
func TestEveryDeclaredFactHasAProductionReaderOrARetainedReason(t *testing.T) {
	t.Parallel()

	m, err := readModuleSource()
	if err != nil {
		t.Fatalf("read the module's source: %v", err)
	}
	census, err := censusFactReaders(m, constraintModuleDir(t, m), facts)
	if err != nil {
		t.Fatalf("census the facts' production readers: %v", err)
	}

	// The census is asserted to have measured the tree before its absences are
	// believed: a census that classified no site, or found no fact read, reports
	// every fact unread for want of an instrument.
	if census.Sites == 0 || len(census.Reads) == 0 {
		t.Fatalf("the census classified %d site(s) and found %d fact(s) read, so it measured nothing",
			census.Sites, len(census.Reads))
	}
	t.Logf("census: %d site(s) classified, %d of %d fact(s) read in production",
		census.Sites, len(census.Reads), len(facts))

	for _, f := range facts {
		if sites := census.Undecided[f.Name]; len(census.Reads[f.Name]) == 0 && len(sites) > 0 {
			t.Errorf("fact %s has no production reader the census can confirm, and %s name its "+
				"accessor through a value whose type the census could not establish, so whether it "+
				"is read is undecided", f.Name, strings.Join(sites, ", "))
		}
	}

	found := partitionFactReaders(facts, census.Reads, factsRetainedWithoutReader)
	if len(found.unexplained) > 0 {
		t.Errorf("%d declared fact(s) have no production reader and no recorded reason: %s\n"+
			"for each, build the rule that reads it, withdraw the declaration, or state in "+
			"factsRetainedWithoutReader why it stays", len(found.unexplained),
			strings.Join(found.unexplained, ", "))
	}
	if len(found.stale) > 0 {
		t.Errorf("%d retained entr(ies) no longer hold: %s\nremove each entry",
			len(found.stale), strings.Join(found.stale, "; "))
	}

	// A fact planted with no reader and no reason must come back by name, or the
	// partition is not the instrument the verdict above rests on.
	const planted = "planted-fact-nothing-reads"
	withPlanted := append(append([]factDecl(nil), facts...), factDecl{Name: planted})
	calibrated := partitionFactReaders(withPlanted, census.Reads, factsRetainedWithoutReader)
	if !containsString(calibrated.unexplained, planted) {
		t.Errorf("a fact planted with no reader and no reason was not reported: %v", calibrated.unexplained)
	}
}

// TestTheFactReaderCensusReportsWhatItIsGiven calibrates the census over a small
// module whose every site is known, so each way of reading an accessor is seen
// counted and each way of only resembling one is seen passed over.
//
// Each look-alike resembles a reader in every respect but the one guard meant to
// tell it apart, so removing any guard reads its look-alike: the field holds a
// function of the accessor's own signature, the other type's method differs only
// in its signature, and the generated file and the forwarding method select the
// accessor itself.
func TestTheFactReaderCensusReportsWhatItIsGiven(t *testing.T) {
	t.Parallel()

	sources := map[string]string{
		"views/views_gen.go": `package views

type GraphView interface {
	NodeCalled(node string) bool
	NodeHandedOn(node string) []string
	NodeInGenerated() int
	NodeAsField() string
	NodeOtherShape(node string) bool
	NodeForwarded() string
}
`,
		"rules/rules.go": `package rules

import "example.test/m/views"

type projection struct{ NodeAsField func() string }

type other struct{}

func (other) NodeOtherShape(n int) bool { return n > 0 }

type forwarder struct{ inner views.GraphView }

func (f forwarder) NodeForwarded() string { return f.inner.NodeForwarded() }

func Called(v views.GraphView) bool { return v.NodeCalled("a") }

func HandedOn(v views.GraphView) []string { return apply(v.NodeHandedOn) }

func apply(f func(string) []string) []string { return f("a") }

func Field(p projection) string { return p.NodeAsField() }

func Other(o other) bool { return o.NodeOtherShape(1) }
`,
		"rules/scaffold_gen.go": `package rules

import "example.test/m/views"

func InGenerated(v views.GraphView) int { return v.NodeInGenerated() }
`,
	}
	m := &moduleSource{Root: "/calibration", Path: "example.test/m", Fset: token.NewFileSet()}
	var names []string
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f, err := parser.ParseFile(m.Fset, name, sources[name], 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		m.Files = append(m.Files, sourceFile{Dir: path.Dir(name), Path: name, File: f})
	}
	var decls []factDecl
	for _, name := range []string{
		"node-called", "node-handed-on", "node-in-generated",
		"node-as-field", "node-other-shape", "node-forwarded",
	} {
		decls = append(decls, factDecl{Name: name, Stage: "graph"})
	}

	census, err := censusFactReaders(m, "views", decls)
	if err != nil {
		t.Fatalf("census the calibration module: %v", err)
	}
	var read []string
	for name := range census.Reads {
		read = append(read, name)
	}
	sort.Strings(read)
	if want := []string{"node-called", "node-handed-on"}; strings.Join(read, ",") != strings.Join(want, ",") {
		t.Errorf("the census read %v; want exactly %v (a call and a method value read; a generated "+
			"file, a field, another type's method and a forwarding implementation do not)", read, want)
	}
	if len(census.Undecided) != 0 {
		t.Errorf("every operand in the calibration module has a type, and the census left %v undecided",
			census.Undecided)
	}

	found := partitionFactReaders(decls, census.Reads, map[string]string{
		"node-in-generated": "calibration reason",
		"node-called":       "calibration reason",
		"node-gone":         "calibration reason",
		"node-as-field":     "",
	})
	if want := "node-forwarded,node-other-shape"; strings.Join(found.unexplained, ",") != want {
		t.Errorf("the partition reported %v unexplained; want %s", found.unexplained, want)
	}
	for _, stale := range []string{"node-called (read at", "node-gone (no fact", "node-as-field (recorded with no reason"} {
		var hit bool
		for _, s := range found.stale {
			hit = hit || strings.HasPrefix(s, stale)
		}
		if !hit {
			t.Errorf("the partition did not report %q as a stale entry: %v", stale, found.stale)
		}
	}
}

// containsString reports whether a list holds a string.
func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
