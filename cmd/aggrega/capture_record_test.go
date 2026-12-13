// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build verification

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/diffcapture"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/trace"
	"github.com/aggrega-ai/aggrega-cli/internal/siblingrepo"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// captureFixtureDir is the compiler fixture the capture is checked against. Its
// Release holds a connection with an inject block, from api to db, and an
// attachment declared at the boundary both components sit in, whose
// FeatureRecipe renders once for that boundary.
const captureFixtureDir = "../../internal/compiler/testdata/compose-networks-of"

// captureFixtureComponents and captureFixtureRecipes are the Components and the
// compose Recipes the fixture shares with the feature-matrix fixture.
const (
	captureFixtureComponents = "../../internal/compiler/testdata/feature-matrix/catalog/base"
	captureFixtureRecipes    = "../../internal/compiler/testdata/feature-matrix/catalog/recipes/compose-sourced-with-bridge"
)

// captureBuild copies the fixture into a fresh workspace and builds its Release
// in process through the command tree, with sink on the build's context when it
// is not nil, and with the further arguments given. It returns the workspace and
// what the build wrote to the process standard output, which carries the graph
// --ir-graph writes.
//
// The fixture's Recipes read local sources, so they are copied into the
// workspace and pinned there first, as their author would before a build.
func captureBuild(t *testing.T, sink *diffcapture.Sink, extra ...string) (string, string) {
	t.Helper()
	hub, err := siblingrepo.Dir(wasmtest.ModuleRoot(t), "aggrega-hub")
	if siblingrepo.IsAbsent(err) {
		t.Skipf("the fixture's catalog reads a schema library from aggrega-hub, which is not beside this repository: %v", err)
	}
	if err != nil {
		t.Fatalf("aggrega-hub is beside this repository at %s but cannot be read as a checkout: %v", hub, err)
	}
	root := t.TempDir()
	copyExampleInputs(t, captureFixtureDir, root)
	recipes := filepath.Join(root, "recipes")
	for _, name := range []string{"api", "db"} {
		// Each Recipe in a directory of its own, as pinning requires, beside the
		// one source file it reads.
		home := filepath.Join(recipes, name)
		for _, file := range []string{name + ".yaml", filepath.Join("sources", name+".yaml")} {
			body, err := os.ReadFile(filepath.Join(captureFixtureRecipes, file))
			if err != nil {
				t.Fatal(err)
			}
			writeFixture(t, filepath.Join(home, file), string(body))
		}
		runCaptureCommand(t, t.Context(), "pin", filepath.Join(home, name+".yaml"), "--workspace-root", root)
	}
	base, err := filepath.Abs(captureFixtureComponents)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{
		"build",
		"--release", filepath.Join(root, "release.yaml"),
		"--workspace-root", root,
		"--auto-pull", "--quiet", "--ir-graph", "--unredacted",
		"--catalog", filepath.Join(root, "catalog"),
		"--catalog", base,
		"--catalog", recipes,
		"--catalog", filepath.Join(hub, "aggrega-catalog", "schemalibrary", "base-components", "1.0.0"),
	}
	args = append(args, extra...)

	ctx := t.Context()
	if sink != nil {
		ctx = diffcapture.WithSink(ctx, sink)
	}
	return root, runCaptureCommand(t, ctx, args...)
}

// runCaptureCommand runs the command tree in process over ctx and returns what it
// wrote to the process standard output, where a build writes the graph
// --ir-graph asks for, failing the test on an error.
func runCaptureCommand(t *testing.T, ctx context.Context, args ...string) string {
	t.Helper()
	var err error
	out := captureBuildStdout(t, func() {
		cmd := newRootCmd()
		cmd.SetArgs(args)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		_, err = cmd.ExecuteContextC(ctx)
	})
	if err != nil {
		t.Fatalf("aggrega %s: %v", strings.Join(args, " "), err)
	}
	return out
}

// graphOf returns the graph a build wrote to its standard output, which opens
// after the line the fill of the lockfile prints.
func graphOf(t *testing.T, stream string) string {
	t.Helper()
	start := strings.Index(stream, "\n{")
	if start < 0 {
		t.Fatalf("the build wrote no graph:\n%s", stream)
	}
	document, _ := splitLeadingGraph(t, stream[start+1:])
	return document
}

// outputTree reads every file the build wrote to the workspace's output
// directory, by slash path relative to it, which is the path the render placed
// it at.
func outputTree(t *testing.T, root string) map[string][]byte {
	t.Helper()
	dist := filepath.Join(root, "dist")
	tree := map[string][]byte{}
	if err := filepath.WalkDir(dist, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dist, p)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(p)
		tree[filepath.ToSlash(rel)] = body
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return tree
}

// TestCaptureLeavesTheBuildUnchanged builds the fixture with a sink on its
// context and without one, and the two builds write the same output files, byte
// for byte, and the same graph.
func TestCaptureLeavesTheBuildUnchanged(t *testing.T) {
	sink := diffcapture.NewSink()
	withRoot, withOut := captureBuild(t, sink)
	withoutRoot, withoutOut := captureBuild(t, nil)
	withGraph, withoutGraph := graphOf(t, withOut), graphOf(t, withoutOut)
	if withGraph != withoutGraph {
		t.Errorf("the graph differs with a sink on the build:\nwith:\n%s\nwithout:\n%s", withGraph, withoutGraph)
	}
	with, without := outputTree(t, withRoot), outputTree(t, withoutRoot)
	if len(with) == 0 {
		t.Fatal("the build wrote no file; the comparison would be vacuous")
	}
	for _, path := range slices.Sorted(unionKeys(with, without)) {
		a, inWith := with[path]
		b, inWithout := without[path]
		switch {
		case !inWith:
			t.Errorf("%s is written only without a sink", path)
		case !inWithout:
			t.Errorf("%s is written only with a sink", path)
		case !bytes.Equal(a, b):
			t.Errorf("%s differs with a sink:\nwith:\n%s\nwithout:\n%s", path, a, b)
		}
	}
	if rec := sink.Record(); rec.Pipes == nil {
		t.Error("the build with a sink recorded no pipe; it did not record at all")
	}
}

// TestCaptureRecordsTheBuild builds the fixture with a sink and an unredacted
// trace, and holds the record to what the build itself reports: the graph's
// nodes, each node's pipe after its attachments delivered against the trace's
// inject slot, each node's connection view against the trace's inject-mapping
// slot, the output paths against the files written, and the connection entries
// against the fixture's own documents.
func TestCaptureRecordsTheBuild(t *testing.T) {
	sink := diffcapture.NewSink()
	root, graphOut := captureBuild(t, sink, "--trace", "--trace-unredacted")
	rec := sink.Record()

	encoded, err := rec.Encode()
	if err != nil {
		t.Fatalf("the record does not encode: %v", err)
	}
	if _, err := diffcapture.DecodeRecord(encoded); err != nil {
		t.Fatalf("the record does not decode: %v\n%s", err, encoded)
	}

	document := graphOf(t, graphOut)
	var graph struct {
		Spec struct {
			Nodes types.OrderedMap[json.RawMessage] `json:"nodes"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(document), &graph); err != nil {
		t.Fatalf("the graph the build wrote does not decode: %v", err)
	}
	if rec.Nodes == nil || rec.Nodes.IR == nil {
		t.Fatal("the record carries no graph nodes")
	}
	if got, want := []string(*rec.Nodes.IR), graph.Spec.Nodes.Keys(); !slices.Equal(got, want) {
		t.Errorf("nodes.ir is %q; the graph the build wrote holds %q", got, want)
	}

	if rec.Pipes == nil || rec.Uses == nil {
		t.Fatal("the record carries no pipes or no connection views")
	}
	if got, want := pairKeys(*rec.Pipes), graph.Spec.Nodes.Keys(); !slices.Equal(got, want) {
		t.Errorf("pipes are recorded for %q; want one per graph node, %q", got, want)
	}
	for _, entry := range *rec.Pipes {
		node, pipes := entry.Key, entry.Value
		if pipes.Attachments == nil {
			t.Errorf("node %s: no pipe recorded after its attachments delivered", node)
			continue
		}
		slot := readTraceSlot(t, root, node, trace.PassInject)
		var traced types.InjectPipe
		if value, ok := slot["context.inject"]; ok {
			if err := value.Decode(&traced); err != nil {
				t.Fatalf("node %s: the trace's inject slot does not decode: %v", node, err)
			}
		}
		assertSameJSON(t, "node "+node+": pipes.attachments against the trace's inject slot",
			*pipes.Attachments, diffcapture.PipeOf(traced))

		mapped := readTraceSlot(t, root, node, trace.PassPhaseA)
		var view types.OrderedMap[types.EnrichedEdge]
		if value, ok := mapped["context.uses"]; ok {
			if err := value.Decode(&view); err != nil {
				t.Fatalf("node %s: the trace's inject-mapping slot does not decode: %v", node, err)
			}
		}
		recorded, _ := rec.Uses.Get(node)
		if got, want := pairKeys(recorded), view.Keys(); !slices.Equal(got, want) {
			t.Errorf("node %s: uses aliases %q; the trace's inject-mapping slot holds %q", node, got, want)
		}
		for _, alias := range view.Keys() {
			edge, _ := view.Get(alias)
			got, _ := recorded.Get(alias)
			assertSameJSON(t, "node "+node+": uses."+alias+".provides against the trace", got.Provides, diffcapture.BagOf(edge.Provides))
		}
	}

	// The consumer's pipe holds nothing of its connection before the connection
	// delivers: a pipe recorded by reference would show what the render wrote
	// into it afterwards.
	apiPipes, _ := rec.Pipes.Get("api")
	if apiPipes.Self == nil || apiPipes.Edges == nil {
		t.Fatal("node api: its pipe is not recorded at its own block and at its connections")
	}
	if len(apiPipes.Self.Env) != 0 {
		t.Errorf("node api: its pipe before its connections delivered holds env %v; want none", apiPipes.Self.Env)
	}
	dbProvides, _ := rec.Provides.Get("db")
	host, _ := dbProvides.Get("host")
	port, _ := dbProvides.Get("port")
	assertSameJSON(t, "node api: env once its connection delivered", apiPipes.Edges.Env,
		diffcapture.Bag{{Key: "DB_HOST", Value: host}, {Key: "DB_PORT", Value: port}})

	if rec.Outputs == nil || rec.Outputs.Paths == nil {
		t.Fatal("the record carries no output paths")
	}
	artifacts := slices.Sorted(maps.Keys(outputTree(t, root)))
	if got := pairKeys(*rec.Outputs.Paths); !slices.Equal(got, artifacts) {
		t.Errorf("outputs.paths are %q; the build wrote %q", got, artifacts)
	}

	agent := diffcapture.FeatureUses{
		Type: "test/networks-agent:1.0.0", Instance: "agent",
		Surface: constraint.ContributionReleaseBoundary, Uses: diffcapture.UsesBlock{},
	}
	inject := diffcapture.Mapping{{Key: "env", Value: diffcapture.Pairs[string, string]{
		{Key: "DB_HOST", Value: "host"}, {Key: "DB_PORT", Value: "port"},
	}}}
	verbose := diffcapture.Pairs[string, diffcapture.VerboseEntry]{{Key: "db", Value: diffcapture.VerboseEntry{Target: "db", Inject: &inject}}}
	connectionNode := func(id string, uses diffcapture.UsesBlock) diffcapture.ConnectionNode {
		return diffcapture.ConnectionNode{
			ID: id, Component: uses,
			Attachments: diffcapture.List[diffcapture.FeatureUses]{},
			Scope:       diffcapture.List[diffcapture.FeatureUses]{},
			Boundary:    diffcapture.List[diffcapture.FeatureUses]{agent},
			Release:     diffcapture.Pairs[string, diffcapture.Pairs[string, diffcapture.ReleaseEntry]]{},
		}
	}
	want := diffcapture.Connections{
		Nodes: diffcapture.List[diffcapture.ConnectionNode]{
			connectionNode("api", diffcapture.UsesBlock{{Key: "databases", Value: diffcapture.Socket{Verbose: &verbose}}}),
			connectionNode("db", diffcapture.UsesBlock{}),
		},
		Exports: diffcapture.Pairs[string, string]{},
		Pruned:  diffcapture.List[string]{},
	}
	if rec.Connections == nil {
		t.Fatal("the record carries no connection entries")
	}
	assertSameJSON(t, "connections against the fixture's documents", *rec.Connections, want)
}

// TestCaptureHooksKeepWhatTheyWereHanded hands each hook that takes the
// render's own values a pipe, a bag or a connection view, then writes over a key
// of that value in place, as the placeholder stamp and an attachment's inject
// mapping write over a delivered key, and the record keeps what each hook was
// handed.
func TestCaptureHooksKeepWhatTheyWereHanded(t *testing.T) {
	sink := diffcapture.NewSink()
	ctx := diffcapture.WithSink(t.Context(), sink)
	pipe := types.InjectPipe{}
	pipe.Env.Set("K", "handed")
	bag := types.OrderedMap[string]{}
	bag.Set("k", "handed")
	view := types.OrderedMap[types.EnrichedEdge]{}
	view.Set("alias", types.EnrichedEdge{Target: "t", Socket: "s", Provides: bag})

	diffcapture.Pipe(ctx, "n", diffcapture.StageSelf, pipe)
	diffcapture.StampBefore(ctx, "n", pipe)
	diffcapture.Provides(ctx, []string{"n"}, map[string]types.OrderedMap[string]{"n": bag}, nil)
	diffcapture.Augment(ctx, "n", 0, bag)
	diffcapture.Uses(ctx, "n", view)
	pipe.Env.Set("K", "written later")
	bag.Set("k", "written later")
	diffcapture.Stamp(ctx, "n", pipe, nil, nil)

	rec := sink.Record()
	handed := diffcapture.Bag{{Key: "K", Value: "handed"}}
	pipes, _ := rec.Pipes.Get("n")
	assertSameJSON(t, "the pipe the self stage was handed", pipes.Self.Env, handed)
	stamp, _ := rec.Stamp.Get("n")
	assertSameJSON(t, "the pipe the stamp found", stamp.Before.Env, handed)
	assertSameJSON(t, "the pipe the stamp left", stamp.After.Env, diffcapture.Bag{{Key: "K", Value: "written later"}})
	kept := diffcapture.Bag{{Key: "k", Value: "handed"}}
	provides, _ := rec.Provides.Get("n")
	assertSameJSON(t, "the provides handed", provides, kept)
	augment, _ := rec.Augment.Get(0)
	assertSameJSON(t, "the augmenting bag handed", augment, kept)
	uses, _ := rec.Uses.Get("n")
	entry, _ := uses.Get("alias")
	assertSameJSON(t, "the connection view handed", entry.Provides, kept)
}

// readTraceSlot reads one node's slot of the trace the build wrote, as its
// top-level entries.
func readTraceSlot(t *testing.T, root, node string, pass trace.Pass) map[string]yaml.Node {
	t.Helper()
	var found []string
	if err := filepath.WalkDir(filepath.Join(root, ".trace"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == pass.String()+".yaml" && filepath.Base(filepath.Dir(p)) == node {
			found = append(found, p)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("node %s: the trace holds %d %s slots; want one: %q", node, len(found), pass, found)
	}
	body, err := os.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	slot := map[string]yaml.Node{}
	if err := yaml.Unmarshal(body, &slot); err != nil {
		t.Fatalf("node %s: %s does not decode: %v", node, found[0], err)
	}
	return slot
}

func assertSameJSON(t *testing.T, subject string, got, want any) {
	t.Helper()
	g, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("%s: %v", subject, err)
	}
	w, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("%s: %v", subject, err)
	}
	if !bytes.Equal(g, w) {
		t.Errorf("%s:\ngot:  %s\nwant: %s", subject, g, w)
	}
}

func pairKeys[V any](pairs diffcapture.Pairs[string, V]) []string {
	keys := make([]string, 0, len(pairs))
	for _, e := range pairs {
		keys = append(keys, e.Key)
	}
	return keys
}

func unionKeys(maps ...map[string][]byte) func(func(string) bool) {
	return func(yield func(string) bool) {
		seen := map[string]bool{}
		for _, m := range maps {
			for k := range m {
				if !seen[k] {
					seen[k] = true
					if !yield(k) {
						return
					}
				}
			}
		}
	}
}
