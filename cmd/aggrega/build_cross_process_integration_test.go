// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aggrega-ai/aggrega-cli/internal/siblingrepo"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
)

// crossProcessRowsInFlight bounds how many rows build at once; each row runs two
// processes, so twice this many builds run together.
const crossProcessRowsInFlight = 2

// crossProcessRun is what one build process left behind.
type crossProcessRun struct {
	exit   int
	code   string
	graph  []byte
	dist   map[string][]byte
	stderr string
}

// shortCodeLine finds the first short code in brackets in a halting build's
// report, whether or not a class name precedes it inside the brackets.
var shortCodeLine = regexp.MustCompile(`\[(?:[A-Z_]+ )?(E[0-9]{4})\]`)

// TestBuildIsByteIdenticalAcrossProcesses builds every Release of the
// differential corpus in two separate processes of the built binary and holds
// the two to the same outcome, the same artifact tree and the same IR graph.
//
// The processes differ in what a build's determinism has to survive and Go lets a
// caller vary: each is its own process, so its scheduling, its allocation order
// and its map-iteration seed are its own; each works in a copy of the
// workspace at an absolute path of its own, of the same depth, so no path is shared
// and the workspace-relative paths a graph records agree; and one runs
// under GOMAXPROCS=1 while the other keeps the default, so work that is
// concurrent in one is serial in the other. Go offers no control over the
// map-iteration seed, so separate processes are the means by which the runtime
// varies it, and a build whose bytes depended on a map's iteration order would
// differ between them.
//
// A row's manifest outcome is part of the comparison. A build whose exit status or
// short code differs from the row's fails naming the row, and a build that halts
// agrees only on its outcome: two halts never count as byte-identical output over
// nothing, and a build that finishes must have written artifacts and a graph.
func TestBuildIsByteIdenticalAcrossProcesses(t *testing.T) {
	rows := differentialCorpus(t)
	hub, ok := corpusHubCatalogDir(t)
	if !ok {
		t.Skip("aggrega-hub is not checked out beside this repository, and every row builds against its catalog")
	}
	bin := buildServeBinary(t)

	inFlight := make(chan struct{}, crossProcessRowsInFlight)
	ran := 0
	for _, row := range rows {
		src, present := corpusWorkspaceDir(t, row)
		if !present {
			continue
		}
		ran++
		t.Run(row.key(), func(t *testing.T) {
			t.Parallel()
			inFlight <- struct{}{}
			defer func() { <-inFlight }()

			base := t.TempDir()
			// Two roots whose names differ and whose depth is the same: the IR graph
			// names a source file outside the workspace relative to the workspace
			// root, so a root at another depth would change that path by design.
			rootA := filepath.Join(base, "first", "w")
			rootB := filepath.Join(base, "second", "workspace-copy")
			for _, root := range []string{rootA, rootB} {
				copyExampleInputs(t, src, root)
				if err := os.WriteFile(filepath.Join(root, ".aggrega-config.yaml"),
					[]byte("default_registry: hub.aggrega.ai\nauto_pull: false\noffline: true\n"), 0o644); err != nil {
					t.Fatalf("write the workspace configuration: %v", err)
				}
			}

			var runA, runB crossProcessRun
			done := make(chan struct{})
			go func() {
				defer close(done)
				runB = runCorpusBuild(t, bin, rootB, hub, row, "GOMAXPROCS=1")
			}()
			runA = runCorpusBuild(t, bin, rootA, hub, row)
			<-done

			for name, run := range map[string]crossProcessRun{"default GOMAXPROCS": runA, "GOMAXPROCS=1": runB} {
				if run.exit != row.Exit || run.code != strings.ReplaceAll(row.Code, corpusNoCode, "") {
					t.Errorf("row %s under %s: the build ended with exit status %d and code %q, the manifest records exit status %d and code %q\nstderr: %s",
						row.key(), name, run.exit, run.code, row.Exit, row.Code, run.stderr)
				}
			}
			if t.Failed() {
				return
			}
			if row.Exit == 0 {
				if len(runA.dist) == 0 || len(runA.graph) == 0 {
					t.Fatalf("row %s finished but left %d artifacts and a %d-byte graph, so there is nothing to compare", row.key(), len(runA.dist), len(runA.graph))
				}
			} else if len(runA.dist) != 0 || len(runB.dist) != 0 {
				t.Errorf("row %s halted with code %s yet left artifacts: %v and %v", row.key(), row.Code, sortedKeys(runA.dist), sortedKeys(runB.dist))
			}
			assertByteIdenticalTrees(t, runA.dist, runB.dist)
			if !bytes.Equal(runA.graph, runB.graph) {
				t.Errorf("row %s: the IR graph differs between the two processes (%d and %d bytes)", row.key(), len(runA.graph), len(runB.graph))
			}
		})
	}
	if ran == 0 {
		t.Skip("no repository the manifest names is checked out beside this one")
	}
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

// runCorpusBuild runs the built binary over the workspace copy at root and
// collects its outcome, its IR graph and the artifact tree it wrote. extra is
// appended to the environment; the environment's own GOMAXPROCS is dropped
// first, so a run without it keeps the runtime's default.
func runCorpusBuild(t *testing.T, bin, root, hub string, row corpusRow, extra ...string) crossProcessRun {
	t.Helper()
	cmd := exec.Command(bin, corpusBuildArgs(root, hub, row)...)
	cmd.Dir = root
	var env []string
	for _, e := range builtBinaryEnv(t, extra...) {
		if strings.HasPrefix(e, "GOMAXPROCS=") && len(extra) == 0 {
			continue
		}
		env = append(env, e)
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	timer := time.AfterFunc(10*time.Minute, func() { _ = cmd.Process.Kill() })
	err := cmd.Run()
	timer.Stop()

	run := crossProcessRun{stderr: strings.TrimSpace(stderr.String())}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		run.exit = exitErr.ExitCode()
	default:
		t.Fatalf("row %s: run the built binary: %v", row.key(), err)
	}
	if m := shortCodeLine.FindStringSubmatch(run.stderr); m != nil {
		run.code = m[1]
	}
	run.graph = irGraphOf(stdout.Bytes())
	run.dist = readCorpusDist(t, root)
	return run
}

// irGraphOf returns the JSON object the build wrote ahead of its summary, or nil
// when it wrote none. The graph starts at a line holding only an opening brace.
func irGraphOf(stdout []byte) []byte {
	start := -1
	if bytes.HasPrefix(stdout, []byte("{\n")) {
		start = 0
	} else if i := bytes.Index(stdout, []byte("\n{\n")); i >= 0 {
		start = i + 1
	}
	if start < 0 {
		return nil
	}
	var raw json.RawMessage
	if err := json.NewDecoder(bytes.NewReader(stdout[start:])).Decode(&raw); err != nil {
		return nil
	}
	return raw
}

// readCorpusDist reads every file under root's output directory into a map from
// slash-separated relative path to bytes. A build that wrote none yields an empty
// map.
func readCorpusDist(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	distRoot := filepath.Join(root, "dist")
	err := filepath.WalkDir(distRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(distRoot, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("read the artifacts under %s: %v", distRoot, err)
	}
	return out
}
