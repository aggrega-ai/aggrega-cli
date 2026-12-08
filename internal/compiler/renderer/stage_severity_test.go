// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// The proofs in this file cover how the render's stage runners choose the stream
// a rule's findings land on: from the severity the rule declares, through the
// one recorder every stage shares, and never by which conversion a runner happens
// to call. The census beside them holds every runner of this package and of the
// pipeline's stages to that.

// stepCheckDeclaredAt is a rule over each step of a node's own pipeline that
// refuses every step it is asked about, declared at severity and naming sentinel.
// It reads nothing from its view, so the fixture's presentation answers no fact.
func stepCheckDeclaredAt(
	severity constraint.Severity, sentinel cerrors.Identity,
) constraint.Check[constraint.DescribedView, constraint.NodePipelineStepSubject] {
	return constraint.Check[constraint.DescribedView, constraint.NodePipelineStepSubject]{
		Sentinel: sentinel,
		Severity: severity,
		Run: func(_ constraint.DescribedView, s constraint.NodePipelineStepSubject) []constraint.Objection {
			return []constraint.Objection{s.Raise(sentinel, s.StepID())}
		},
	}
}

// raisedOverTheDescribedStage walks check over the described stage's step axis of
// the cancellation fixture and returns what it raised, failing unless the walk
// reached every step: a walk that reached nothing would hand the recorder nothing,
// and every routing assertion would pass on it.
func raisedOverTheDescribedStage(
	t *testing.T, check constraint.Check[constraint.DescribedView, constraint.NodePipelineStepSubject],
) []constraint.Objection {
	t.Helper()

	reads := 0
	raised, err := constraint.RunOnNodePipelineSteps(
		context.Background().Err, cancelAxes{}, cancelAxes{},
		constraint.DescribedView(refusingFacts{reads: &reads}), check,
	)
	if err != nil {
		t.Fatalf("the walk returned %v with nothing cancelling it", err)
	}
	if want := cancelNodeCount * cancelStepsPerNode; len(raised) != want {
		t.Fatalf("the walk raised %d objection(s); want %d, one per step of the fixture", len(raised), want)
	}
	return raised
}

// TestRendererStageRunnersRouteByDeclaredSeverity declares one rule advisory and
// one fatal over the described stage, raises from both, and asserts each reaches
// the stream its declaration names: the advisory the warnings a runner hands
// back, the fatal one the render's halt. A runner whose only channel is the halt
// refuses the advisory rather than halting on it, and every runner refuses a
// severity it carries no stream for, as the topology stage does.
func TestRendererStageRunnersRouteByDeclaredSeverity(t *testing.T) {
	t.Parallel()

	advisorySentinel, fatalSentinel := ErrCrossProviderLinkUnsupported(), ErrPluginProviderIncompatible()
	advisory := stepCheckDeclaredAt(constraint.SeverityWarning, advisorySentinel)
	fatal := stepCheckDeclaredAt(constraint.SeverityFatal, fatalSentinel)
	total := cancelNodeCount * cancelStepsPerNode

	t.Run("a runner carrying both streams", func(t *testing.T) {
		t.Parallel()

		// Both rules are recorded into one accumulator in one run, so a swap of the
		// two streams cannot pass as each landing where it should.
		var found stageFindings
		if err := found.recordAdvising(advisory.Severity, raisedOverTheDescribedStage(t, advisory)); err != nil {
			t.Fatalf("the advisory rule was refused at a runner carrying the warning stream: %v", err)
		}
		if err := found.recordAdvising(fatal.Severity, raisedOverTheDescribedStage(t, fatal)); err != nil {
			t.Fatalf("the fatal rule was refused at a runner carrying the halt: %v", err)
		}

		assertEverySentinel(t, "warnings", found.advisories, total, advisorySentinel)
		assertEverySentinel(t, "halt", found.halting, total, fatalSentinel)

		halt := objectionsAsHalt(found.halting, "steps")
		if !errors.Is(halt, fatalSentinel) {
			t.Errorf("the halt %v does not carry the fatal rule's condition", halt)
		}
		if errors.Is(halt, advisorySentinel) {
			t.Errorf("the halt %v carries the advisory rule's condition; an advisory never halts the render", halt)
		}
		if got := len(objectionsAsAdvisories(found.advisories)); got != total {
			t.Errorf("the advisories converted to %d warning(s); want %d", got, total)
		}
	})

	t.Run("a runner whose only channel is the halt", func(t *testing.T) {
		t.Parallel()

		var found stageFindings
		err := found.record(advisory.Severity, raisedOverTheDescribedStage(t, advisory))
		assertRefused(t, err, constraint.SeverityWarning, total)
		if len(found.halting) != 0 || len(found.advisories) != 0 {
			t.Errorf("a refused advisory reached a stream (halt %d, warnings %d); want neither",
				len(found.halting), len(found.advisories))
		}

		// CONTROL — the same runner halts on the fatal rule, so the refusal above
		// is about the advisory's declaration rather than a recorder that routes
		// nothing.
		if err := found.record(fatal.Severity, raisedOverTheDescribedStage(t, fatal)); err != nil {
			t.Fatalf("the fatal rule was refused at a runner carrying the halt: %v", err)
		}
		assertEverySentinel(t, "halt", found.halting, total, fatalSentinel)
	})

	t.Run("a severity no runner carries a stream for", func(t *testing.T) {
		t.Parallel()

		for _, severity := range []constraint.Severity{
			constraint.SeverityEmissionFatal, constraint.Severity("advisory"), constraint.Severity(""),
		} {
			raised := raisedOverTheDescribedStage(t, stepCheckDeclaredAt(severity, fatalSentinel))
			for name, record := range map[string]func(*stageFindings) error{
				"halt only": func(f *stageFindings) error { return f.record(severity, raised) },
				"advising":  func(f *stageFindings) error { return f.recordAdvising(severity, raised) },
			} {
				var found stageFindings
				assertRefused(t, record(&found), severity, total)
				if len(found.halting) != 0 || len(found.advisories) != 0 {
					t.Errorf("%s runner: severity %q reached a stream (halt %d, warnings %d); want neither",
						name, severity, len(found.halting), len(found.advisories))
				}
			}
		}
	})

	t.Run("a rule that raised nothing", func(t *testing.T) {
		t.Parallel()

		var found stageFindings
		for _, severity := range []constraint.Severity{
			constraint.SeverityFatal, constraint.SeverityWarning, constraint.Severity(""),
		} {
			if err := found.record(severity, nil); err != nil {
				t.Errorf("a rule declaring %q that raised nothing was refused: %v", severity, err)
			}
			if err := found.recordAdvising(severity, nil); err != nil {
				t.Errorf("a rule declaring %q that raised nothing was refused: %v", severity, err)
			}
		}
		if len(found.halting) != 0 || len(found.advisories) != 0 {
			t.Errorf("nothing raised, yet the streams hold halt %d, warnings %d", len(found.halting), len(found.advisories))
		}
	})
}

// assertEverySentinel asserts stream holds want findings, each naming sentinel.
func assertEverySentinel(t *testing.T, name string, stream []constraint.Objection, want int, sentinel error) {
	t.Helper()

	if len(stream) != want {
		t.Errorf("the %s holds %d finding(s); want %d", name, len(stream), want)
	}
	for i, o := range stream {
		if !errors.Is(o.Sentinel(), sentinel) {
			t.Errorf("the %s's finding %d names %v; want %v", name, i, o.Sentinel(), sentinel)
		}
	}
}

// assertRefused asserts err is the refusal of raised findings declared at
// severity by the render's stage runners.
func assertRefused(t *testing.T, err error, severity constraint.Severity, raised int) {
	t.Helper()

	var unrouted *constraint.UnroutedSeverityError
	if !errors.As(err, &unrouted) {
		t.Fatalf("recording severity %q returned %v; want an *constraint.UnroutedSeverityError", severity, err)
	}
	if unrouted.Site != renderStageSite || unrouted.Severity != severity || unrouted.Raised != raised {
		t.Errorf("the refusal named site %q, severity %q, %d finding(s); want %q, %q, %d",
			unrouted.Site, unrouted.Severity, unrouted.Raised, renderStageSite, severity, raised)
	}
}

// stageRunnerDirs are the directories whose runners the census holds: this
// package's, and the pipeline's, whose topology and graph stages invoke rules
// the same way.
var stageRunnerDirs = []string{".", "../pipeline"}

// TestEveryStageRunnerRecordsARuleByItsOwnDeclaredSeverity holds every function
// that invokes a rule through a constraint.RunOn* walk to hand that rule's own
// declared severity to a call in the same function — the recorder — so no runner
// chooses a stream by which slice it appends to or which conversion it calls.
func TestEveryStageRunnerRecordsARuleByItsOwnDeclaredSeverity(t *testing.T) {
	t.Parallel()

	for _, dir := range stageRunnerDirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		walks := 0
		var offenders []string
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			found, invoked := severityCensusOffenders(t, name, src)
			offenders = append(offenders, found...)
			walks += invoked
		}
		// A glob that matched nothing, or a reading that recognises no walk, would
		// pass every runner unread.
		if walks == 0 {
			t.Fatalf("the census read no constraint.RunOn* walk under %s; it is reading nothing", dir)
		}
		sort.Strings(offenders)
		for _, o := range offenders {
			t.Errorf("%s", o)
		}
	}
}

// TestSeverityCensusRejectsEveryEscape proves the census can fail. Each row is a
// runner that invokes a rule without recording it by its own declaration, by one
// of the ways that could look acceptable; the last two rows are accepted shapes and
// must raise nothing.
func TestSeverityCensusRejectsEveryEscape(t *testing.T) {
	t.Parallel()

	const head = "package p\n"
	rows := []struct {
		name string
		src  string
		want []string
	}{
		{"appended by hand", head + `
func runA(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, CheckA)
	if err != nil {
		return err
	}
	halting = append(halting, raised...)
	return halt(halting)
}`, []string{"runA: CheckA"}},
		{"another rule's severity", head + `
func runB(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, CheckA)
	if err != nil {
		return err
	}
	return found.record(CheckB.Severity, raised)
}`, []string{"runB: CheckA"}},
		{"the severity compared rather than recorded", head + `
func runC(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, CheckA)
	if err != nil {
		return err
	}
	if CheckA.Severity == constraint.SeverityFatal {
		return halt(raised)
	}
	return nil
}`, []string{"runC: CheckA"}},
		{"one of two rules recorded", head + `
func runD(view any) error {
	raised, _ := constraint.RunOnNodes(nil, nil, view, CheckA)
	_ = found.record(CheckA.Severity, raised)
	raised, _ = constraint.RunOnNodes(nil, nil, view, CheckA)
	return halt(raised)
}`, []string{"runD: CheckA"}},
		{"an instantiated walk appended by hand", head + `
func runG(out any) error {
	raised, err := constraint.RunOnEdges[constraint.TopologyView](nil, nil, out, CheckA)
	if err != nil {
		return err
	}
	halting = append(halting, raised...)
	return nil
}`, []string{"runG: CheckA"}},
		{"the accepted shape", head + `
func runE(view any) error {
	raised, err := constraint.RunOnNodes(nil, nil, view, CheckA)
	if err != nil {
		return err
	}
	return found.record(CheckA.Severity, raised)
}`, nil},
		{"a package-qualified rule", head + `
func runF(out any) error {
	raised, err := constraint.RunOnEdges(nil, nil, out, analyzer.CheckA)
	if err != nil {
		return err
	}
	return recordByDeclaredSeverity(out, analyzer.CheckA.Severity, raised)
}`, nil},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			got, invoked := severityCensusOffenders(t, "planted.go", []byte(row.src))
			if invoked == 0 {
				t.Fatalf("the census read no walk in a runner that invokes one")
			}
			var names []string
			for _, g := range got {
				names = append(names, g[strings.Index(g, " ")+1:strings.Index(g, " is invoked")])
			}
			if strings.Join(names, ",") != strings.Join(row.want, ",") {
				t.Fatalf("census named %v from %q, want %v", names, got, row.want)
			}
		})
	}
}

// severityCensusOffenders names, per function, each rule a constraint.RunOn* walk
// invokes that no call in the same function is handed the declared severity of,
// and returns how many walks it read. A rule is matched by its expression as
// written, so a walk invoking CheckA is answered only by a call taking
// CheckA.Severity, and two walks over one rule need two such calls.
func severityCensusOffenders(t *testing.T, name string, src []byte) ([]string, int) {
	t.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	walks := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		type invocation struct {
			rule string
			pos  token.Pos
		}
		var invoked []invocation
		recorded := map[string]int{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if isRunOnCall(&ast.CallExpr{Fun: uninstantiated(call.Fun)}) {
				if len(call.Args) > 0 {
					invoked = append(invoked, invocation{types.ExprString(call.Args[len(call.Args)-1]), call.Pos()})
				}
				return true
			}
			for _, arg := range call.Args {
				if sel, ok := arg.(*ast.SelectorExpr); ok && sel.Sel.Name == "Severity" {
					recorded[types.ExprString(sel.X)]++
				}
			}
			return true
		})
		walks += len(invoked)
		for _, inv := range invoked {
			if recorded[inv.rule] > 0 {
				recorded[inv.rule]--
				continue
			}
			out = append(out, fmt.Sprintf("%s: %s: %s is invoked without its declared severity reaching a recorder",
				fset.Position(inv.pos), fn.Name.Name, inv.rule))
		}
	}
	return out, walks
}

// uninstantiated strips an explicit type-argument list from a called function, so
// constraint.RunOnEdges[V](...) is read as the walk it instantiates.
func uninstantiated(fun ast.Expr) ast.Expr {
	switch f := fun.(type) {
	case *ast.IndexExpr:
		return f.X
	case *ast.IndexListExpr:
		return f.X
	}
	return fun
}
