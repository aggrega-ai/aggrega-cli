// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compilerops

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// compositionHome is the file every build surface routes the whole composition
// through.
const compositionHome = "internal/compilerops/verdict_trust.go"

// compositionForm is one accessor of the governance attachment list, searched in
// its call form — dot-prefixed, or package-qualified — so the declarations
// themselves are not matches, with the files permitted to call it and why.
type compositionForm struct {
	call string
	// homes maps each permitted file to the reason it may call the form.
	homes map[string]string
}

// compositionForms are the accessors that, between them, ARE the governance
// attachment list a build dispatches: the verdict half read live, the transform
// half reconstructed from the lockfile, and the transform half's reference form.
var compositionForms = []compositionForm{
	{
		call:  ".VerdictGovernanceRefs(",
		homes: map[string]string{compositionHome: "the shared composition every build surface routes through"},
	},
	{
		call:  "lockfile.MutatorAttachments(",
		homes: map[string]string{compositionHome: "the shared composition every build surface routes through"},
	},
	{
		call: "lockfile.MutatorAttachmentRefs(",
		homes: map[string]string{
			"internal/pullops/pull.go": "the graph-entry pass composes only the transform half from the record " +
				"and acquires no verdict digests, because it dispatches no verdict role",
		},
	},
}

// censusComposition walks the Go sources under root (test files, testdata and
// vendored trees excluded) and reports every composition call outside its form's
// permitted files, plus every permitted file in which its form is not found, so a
// renamed accessor or a moved root cannot pass over a corpus never read.
func censusComposition(root string) ([]string, error) {
	// found[form index][file] = call count
	found := make([]map[string]int, len(compositionForms))
	for i := range found {
		found[i] = map[string]int{}
	}
	var order []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "testdata", "node_modules", "target", ".git", "dist":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		for i, form := range compositionForms {
			if n := strings.Count(string(body), form.call); n > 0 {
				found[i][rel] += n
				order = append(order, rel+"\x00"+form.call)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var problems []string
	// order follows the walk (lexical), so the report is deterministic.
	for _, entry := range order {
		rel, call, _ := strings.Cut(entry, "\x00")
		for i, form := range compositionForms {
			if form.call != call {
				continue
			}
			if _, ok := form.homes[rel]; ok {
				continue
			}
			problems = append(problems, fmt.Sprintf("%s composes the governance attachment list itself through %s (%d call(s)); "+
				"a surface that composes it acquires no recorded verdict-plugin digests with it, and the omission is silent — "+
				"route it through %s instead, or name it as a permitted home of that form with its reason",
				rel, call, found[i][rel], compositionHome))
		}
	}
	for i, form := range compositionForms {
		for _, home := range sortedKeys(form.homes) {
			if found[i][home] == 0 {
				problems = append(problems, fmt.Sprintf("the census found no %s in %s, which is listed as its home, so it read a corpus "+
					"that cannot contain the composition; the guard would report single-sourcing it never measured", form.call, home))
			}
		}
	}
	return problems, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestGovernanceCompositionHasOneHome is the guard that keeps the composition
// single-sourced, and it guards against a failure that is silent by construction.
//
// A surface that composes the attachment list itself acquires no recorded digests
// with it: the digests arrive as a map, an unsupplied map is an empty one, and an
// empty one means "nothing is recorded" rather than "nobody supplied this". So a
// second composition site runs every configured gate while holding none of them to
// the identity that was reviewed, and nothing fails, nothing warns, and the build's
// output is byte-identical to a build that held them. Proving that today's two
// surfaces both carry the supply would say nothing about a third added later, which
// is why this guards the CALL rather than the surfaces.
//
// The census is calibrated by requiring every permitted home to be found.
func TestGovernanceCompositionHasOneHome(t *testing.T) {
	problems, err := censusComposition(moduleRootFromTestDir(t))
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// TestGovernanceCompositionCensusRefusesAnUnlistedCaller plants a source file that
// calls the transform half's reference form outside its permitted file, in a
// module of its own, and requires the census to name it and to report the missing
// homes of a tree that holds none.
func TestGovernanceCompositionCensusRefusesAnUnlistedCaller(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/compilerops/verdict_trust.go", "package x\nvar _ = lockfile.MutatorAttachments(lf)\nvar _ = cfg.Plugins.VerdictGovernanceRefs()\n")
	write("internal/pullops/pull.go", "package x\nvar _ = lockfile.MutatorAttachmentRefs(a)\n")
	problems, err := censusComposition(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("a tree holding only the permitted homes must be clean, got %v", problems)
	}

	write("internal/other/planted.go", "package x\nvar _ = lockfile.MutatorAttachmentRefs(a)\n")
	problems, err = censusComposition(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "internal/other/planted.go composes") ||
		!strings.Contains(problems[0], "lockfile.MutatorAttachmentRefs(") {
		t.Fatalf("the planted caller must be the one problem reported, got %v", problems)
	}

	empty := t.TempDir()
	problems, err = censusComposition(empty)
	if err != nil {
		t.Fatal(err)
	}
	wantMissing := 0
	for _, form := range compositionForms {
		wantMissing += len(form.homes)
	}
	if len(problems) != wantMissing {
		t.Fatalf("an empty corpus must report every listed home as not found, got %v", problems)
	}
}

// attachmentHalfCallForm is the call form of the composition's attachment half
// reached on its own, from outside this package.
const attachmentHalfCallForm = ".ComposeGovernanceAttachments("

// attachmentHalfCallers are the files allowed to reach the attachment half
// without the record of the plugin identities trusted for verdict attachments: the
// release inspection, which draws the graph a build produces and dispatches no
// verdict role, so there is no verdict plugin for that record to hold.
var attachmentHalfCallers = map[string]bool{
	"cmd/aggrega/inspect.go": true,
}

// TestTheAttachmentHalfAloneServesOnlyASurfaceDispatchingNoVerdict holds the
// exported attachment half to the surfaces that need it alone. A surface that
// dispatches a verdict attachment and composed through it would run that gate held
// to no recorded identity — the silent omission the guard above exists for, reached
// one call over — so each caller is named here, and adding one is a decision made
// in this list rather than by reaching for the function.
//
// The census is calibrated the same way: every allowed caller must be found, so a
// walk that read nothing cannot report a clean set.
func TestTheAttachmentHalfAloneServesOnlyASurfaceDispatchingNoVerdict(t *testing.T) {
	moduleRoot := moduleRootFromTestDir(t)

	found := map[string]int{}
	err := filepath.WalkDir(moduleRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "testdata", "node_modules", "target", ".git", "dist":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if n := strings.Count(string(body), attachmentHalfCallForm); n > 0 {
			rel, relErr := filepath.Rel(moduleRoot, path)
			if relErr != nil {
				return relErr
			}
			found[filepath.ToSlash(rel)] += n
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}

	for file := range attachmentHalfCallers {
		if found[file] == 0 {
			t.Errorf("the census found no call in %s, which is listed as a caller; either the census read a corpus "+
				"that cannot contain it, or the caller no longer needs the listing (found: %+v)", file, found)
		}
	}
	for file, n := range found {
		if attachmentHalfCallers[file] {
			continue
		}
		t.Errorf("%s composes the governance attachment list without the verdict-plugin record (%d call(s)); "+
			"a surface dispatching a verdict attachment composes through ApplyGovernanceComposition, and one that "+
			"dispatches none is named in attachmentHalfCallers", file, n)
	}
}

// moduleRootFromTestDir returns the module root from this package's test working
// directory, which Go sets to the package directory.
func moduleRootFromTestDir(t *testing.T) string {
	t.Helper()
	cwd, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("abs cwd: %v", err)
	}
	// This test runs from internal/compilerops/; the module root is two dirs up.
	return filepath.Dir(filepath.Dir(cwd))
}
