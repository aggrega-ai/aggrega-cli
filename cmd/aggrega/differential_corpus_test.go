// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/siblingrepo"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
)

// differentialCorpusManifest is the manifest of Releases that two tests read,
// relative to this package's directory: the cross-process build test holds each
// to byte-identical output, and the model comparison holds what each build
// computed to the model's answers.
const differentialCorpusManifest = "testdata/differential-corpus.tsv"

// corpusHubCatalog is the catalog column's name for the standard catalog in the
// aggrega-hub checkout beside this repository.
const corpusHubCatalog = "@hub"

// corpusNoCode is the code column's value for a build that finishes.
const corpusNoCode = "-"

// corpusRow is one Release of the differential corpus and the outcome its build
// has: the exit status, and for a build that halts the short code it reports.
type corpusRow struct {
	// Workspace is the workspace directory, written from the directory that holds
	// the repositories: its first element names the repository, so the row reads
	// the same wherever the checkouts sit.
	Workspace string
	// Release is the Release file, relative to Workspace.
	Release string
	// Catalogs are the catalog directories the build searches, in order: a
	// directory relative to Workspace, or corpusHubCatalog.
	Catalogs []string
	// Exit is the exit status the build ends with, 0 or 1.
	Exit int
	// Code is the short code of the halt, or corpusNoCode for a build that
	// finishes.
	Code string
}

// key names the row in a failure: the Release it builds.
func (r corpusRow) key() string {
	return r.Workspace + "/" + r.Release
}

// corpusCodePattern is a short code as a halt reports it.
var corpusCodePattern = regexp.MustCompile(`^E[0-9]{4}$`)

// parseDifferentialCorpus reads the manifest's rows. It refuses a row with the
// wrong number of columns, an exit status or code that does not describe an
// outcome, a row out of order and a row that repeats, each naming the line.
func parseDifferentialCorpus(manifest string) ([]corpusRow, error) {
	var rows []corpusRow
	seen := map[string]int{}
	var previous string
	sc := bufio.NewScanner(strings.NewReader(manifest))
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) != 5 {
			return nil, fmt.Errorf("line %d has %d columns, want 5 (workspace, release, catalogs, exit, code)", n, len(cols))
		}
		row := corpusRow{Workspace: cols[0], Release: cols[1], Catalogs: strings.Split(cols[2], ","), Code: cols[4]}
		switch cols[3] {
		case "0":
			row.Exit = 0
		case "1":
			row.Exit = 1
		default:
			return nil, fmt.Errorf("line %d (%s): exit status %q is neither 0 nor 1", n, row.key(), cols[3])
		}
		if (row.Exit == 0) != (row.Code == corpusNoCode) || (row.Exit != 0 && !corpusCodePattern.MatchString(row.Code)) {
			return nil, fmt.Errorf("line %d (%s): exit status %d does not go with code %q", n, row.key(), row.Exit, row.Code)
		}
		if row.Workspace == "" || row.Release == "" || cols[2] == "" {
			return nil, fmt.Errorf("line %d: a workspace, a release and a catalog list are each required", n)
		}
		if first, dup := seen[row.key()]; dup {
			return nil, fmt.Errorf("line %d (%s) repeats line %d", n, row.key(), first)
		}
		if row.key() < previous {
			return nil, fmt.Errorf("line %d (%s) is out of order: rows are sorted by workspace and release", n, row.key())
		}
		seen[row.key()] = n
		previous = row.key()
		rows = append(rows, row)
	}
	return rows, sc.Err()
}

// differentialCorpus returns the manifest's rows, failing t when the manifest
// cannot be read or is malformed.
func differentialCorpus(t testing.TB) []corpusRow {
	t.Helper()
	raw, err := os.ReadFile(differentialCorpusManifest)
	if err != nil {
		t.Fatalf("read the differential corpus manifest: %v", err)
	}
	rows, err := parseDifferentialCorpus(string(raw))
	if err != nil {
		t.Fatalf("differential corpus manifest %s: %v", differentialCorpusManifest, err)
	}
	if len(rows) == 0 {
		t.Fatalf("differential corpus manifest %s holds no rows", differentialCorpusManifest)
	}
	return rows
}

// corpusWorkspaceDir resolves a row's workspace to a directory, or reports false
// when the repository its first element names is not checked out. A directory
// that is checked out but lacks the workspace is returned all the same, for the
// caller to fail on.
func corpusWorkspaceDir(t testing.TB, row corpusRow) (string, bool) {
	t.Helper()
	repo, rest, _ := strings.Cut(row.Workspace, "/")
	moduleRoot := wasmtest.ModuleRoot(t)
	if repo == "aggrega-cli" {
		return filepath.Join(moduleRoot, filepath.FromSlash(rest)), true
	}
	dir, err := siblingrepo.Dir(moduleRoot, repo)
	switch {
	case siblingrepo.IsAbsent(err):
		return "", false
	case err != nil:
		t.Fatalf("%s is beside this repository at %s but cannot be read as a checkout: %v", repo, dir, err)
	}
	return filepath.Join(dir, filepath.FromSlash(rest)), true
}

// corpusHubCatalogDir returns the standard catalog in the aggrega-hub checkout
// beside this repository, and false when that checkout is absent.
func corpusHubCatalogDir(t testing.TB) (string, bool) {
	t.Helper()
	dir, err := siblingrepo.Dir(wasmtest.ModuleRoot(t), "aggrega-hub")
	switch {
	case siblingrepo.IsAbsent(err):
		return "", false
	case err != nil:
		t.Fatalf("aggrega-hub is beside this repository at %s but cannot be read as a checkout: %v", dir, err)
	}
	return filepath.Join(dir, "aggrega-catalog"), true
}

// corpusWorkspaceCopy copies a row's workspace src to root, leaving out what a
// build writes there and the workspace's own configuration, and gives the copy
// the configuration every row builds under, which declares the workspace
// offline and lists no plugin.
func corpusWorkspaceCopy(t *testing.T, src, root string) {
	t.Helper()
	copyExampleInputs(t, src, root)
	if err := os.WriteFile(filepath.Join(root, ".aggrega-config.yaml"),
		[]byte("default_registry: hub.aggrega.ai\nauto_pull: false\noffline: true\n"), 0o644); err != nil {
		t.Fatalf("write the workspace configuration: %v", err)
	}
}

// corpusBuildArgs returns the arguments the build of row takes inside workspace
// root, which holds a copy of the row's workspace. The build fills its lockfile
// in-process, writes the IR graph it computed to standard output with the values
// an author declared sensitive included, and searches the row's catalogs in
// order; hubCatalog is the directory corpusHubCatalog stands for.
func corpusBuildArgs(root, hubCatalog string, row corpusRow) []string {
	args := []string{
		"build",
		"--release", filepath.Join(root, filepath.FromSlash(row.Release)),
		"--workspace-root", root,
		"--auto-pull", "--quiet", "--ir-graph", "--unredacted",
	}
	for _, c := range row.Catalogs {
		dir := hubCatalog
		if c != corpusHubCatalog {
			dir = filepath.Join(root, filepath.FromSlash(c))
		}
		args = append(args, "--catalog", dir)
	}
	return args
}

// TestDifferentialCorpusManifestIsWellFormed parses every row of the manifest,
// refuses a row that repeats or is out of order, and checks that each row's
// workspace and Release exist and that each catalog it names inside the
// workspace does. A row whose repository is not checked out beside this one is
// not checked; the test skips when none is.
func TestDifferentialCorpusManifestIsWellFormed(t *testing.T) {
	rows := differentialCorpus(t)
	checked := 0
	for _, row := range rows {
		dir, present := corpusWorkspaceDir(t, row)
		if !present {
			continue
		}
		checked++
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(row.Release))); err != nil {
			t.Errorf("row %s: its Release is not there: %v", row.key(), err)
		}
		for _, c := range row.Catalogs {
			if c == corpusHubCatalog {
				continue
			}
			if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(c))); err != nil || !info.IsDir() {
				t.Errorf("row %s: its catalog directory %q is not a directory in the workspace: %v", row.key(), c, err)
			}
		}
	}
	if checked == 0 {
		t.Skip("no repository the manifest names is checked out beside this one")
	}
}
