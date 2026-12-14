// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build verification

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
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

// compositionFixtureDir is the workspace the composition is checked against: a
// root Aggregate importing one module, data, whose two components the Release
// places.
const compositionFixtureDir = "testdata/module-connection-target"

// compositionModule is the module document compositionBuild writes over the
// fixture's own: the fixture's two components, a third whose toggle is written
// as toggle, and an export alias, so the composition carries a removed component
// and an export besides the module. The module declares one parameter, on, which
// the importing document does not fulfil.
func compositionModule(toggle string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: store-module
  version: "1.0.0"
spec:
  parameters:
    on:
      type: string
  components:
    consumer:
      type: core/api
      uses:
        databases:
          main:
            target: store
    store:
      type: core/db
    spare:
      type: core/db
      active: ` + toggle + `
  exportedComponents:
    db: store
`
}

// compositionBuild copies the composition fixture into a fresh workspace, writes
// its module with the spare component's toggle written as given, and builds its Release
// in process through the command tree with sink on the build's context. It
// returns what the build wrote to the process standard output, which carries the
// graph a finished build writes, and the error the build ended with.
func compositionBuild(t *testing.T, sink *diffcapture.Sink, toggle string) (string, error) {
	t.Helper()
	hub, ok := corpusHubCatalogDir(t)
	if !ok {
		t.Skip("the fixture builds against the standard catalog of aggrega-hub, which is not checked out beside this repository")
	}
	root := filepath.Join(t.TempDir(), "w")
	corpusWorkspaceCopy(t, compositionFixtureDir, root)
	writeFixture(t, filepath.Join(root, "catalog", "aggregates", "store-module.yaml"), compositionModule(toggle))
	row := corpusRow{Release: "release.yaml", Catalogs: []string{"catalog", corpusHubCatalog}}
	var err error
	out := captureBuildStdout(t, func() {
		cmd := newRootCmd()
		cmd.SetArgs(corpusBuildArgs(root, hub, row))
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		_, err = cmd.ExecuteContextC(diffcapture.WithSink(t.Context(), sink))
	})
	return out, err
}

// documentPrefixes returns the prefix of every document a composition holds, in
// its order.
func documentPrefixes(c *diffcapture.Composition) []string {
	prefixes := make([]string, 0, len(c.Documents))
	for _, d := range c.Documents {
		prefixes = append(prefixes, d.Prefix)
	}
	return prefixes
}

// TestCaptureRecordsTheComposition builds a root Aggregate importing a module
// and holds the composition the record carries to what the build reports
// elsewhere: the documents to the root and the module, in the order they load,
// with each toggle as written; the flattened components to the graph's nodes;
// each identity to the graph node's fields; and the removed components and the
// export aliases to the module's document and to what the connection pass read.
func TestCaptureRecordsTheComposition(t *testing.T) {
	sink := diffcapture.NewSink()
	out, err := compositionBuild(t, sink, "false")
	if err != nil {
		t.Fatalf("the build halted: %v", err)
	}
	rec := sink.Record()
	encoded, err := rec.Encode()
	if err != nil {
		t.Fatalf("the record does not encode: %v", err)
	}
	if _, err := diffcapture.DecodeRecord(encoded); err != nil {
		t.Fatalf("the record does not decode: %v\n%s", err, encoded)
	}
	if rec.Composition == nil || rec.Composition.Flattened == nil {
		t.Fatalf("the record carries no flattened composition: %s", encoded)
	}
	c := rec.Composition

	if got, want := documentPrefixes(c), []string{"", "data"}; !slices.Equal(got, want) {
		t.Fatalf("documents are recorded for the prefixes %q; want the root, then the module: %q", got, want)
	}
	rootDocument, module := c.Documents[0], c.Documents[1]
	assertSameJSON(t, "the root's imports", rootDocument.Imports,
		diffcapture.Pairs[string, diffcapture.ModuleImport]{{Key: "data", Value: diffcapture.ModuleImport{Type: "store-module"}}})
	if module.Type != "store-module" || module.ImportedBy != rootDocument.SourceFile {
		t.Errorf("the module is recorded as type %q imported by %q; want store-module imported by the root's file %q",
			module.Type, module.ImportedBy, rootDocument.SourceFile)
	}
	assertSameJSON(t, "the module's exports", module.Exports, diffcapture.Pairs[string, string]{{Key: "db", Value: "store"}})
	if len(module.Subsystems) != 1 || !module.Subsystems[0].Value.Synthesized {
		t.Fatalf("the module's subsystems are %+v; want the one default subsystem its top-level components fold into", module.Subsystems)
	}
	toggles := map[string]string{}
	for _, comp := range module.Subsystems[0].Value.Components {
		toggle, err := json.Marshal(comp.Value.Active)
		if err != nil {
			t.Fatal(err)
		}
		toggles[comp.Key] = string(toggle)
	}
	if want := map[string]string{"consumer": `"absent"`, "store": `"absent"`, "spare": `false`}; !maps.Equal(toggles, want) {
		t.Errorf("the module's toggles are recorded as %v; want %v", toggles, want)
	}

	var graph struct {
		Spec struct {
			Nodes types.OrderedMap[struct {
				Component            string `json:"component"`
				SubsystemPath        string `json:"subsystem_path"`
				SynthesizedSubsystem bool   `json:"synthesized_subsystem"`
				SourceFile           string `json:"source_file"`
			}] `json:"nodes"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(graphOf(t, out)), &graph); err != nil {
		t.Fatalf("the graph the build wrote does not decode: %v", err)
	}
	ids := make([]string, 0, len(c.Flattened.Nodes))
	for _, node := range c.Flattened.Nodes {
		ids = append(ids, node.ID)
	}
	if want := graph.Spec.Nodes.Keys(); !slices.Equal(ids, want) {
		t.Errorf("flattened.nodes are %q; the graph the build wrote holds %q", ids, want)
	}
	if rec.Nodes == nil || rec.Nodes.Identities == nil {
		t.Fatal("the record carries no node identities")
	}
	identities := diffcapture.Pairs[string, diffcapture.Identity]{}
	for id, node := range graph.Spec.Nodes.All() {
		identities = append(identities, diffcapture.Pair[string, diffcapture.Identity]{Key: id, Value: diffcapture.Identity{
			Type: node.Component, SubsystemPath: node.SubsystemPath,
			SynthesizedSubsystem: node.SynthesizedSubsystem, SourceFile: node.SourceFile,
		}})
	}
	assertSameJSON(t, "nodes.identities against the graph the build wrote", *rec.Nodes.Identities, identities)

	if rec.Connections == nil {
		t.Fatal("the record carries no connection entries")
	}
	if got, want := []string(c.Flattened.Pruned), []string{"data.spare"}; !slices.Equal(got, want) {
		t.Errorf("flattened.pruned is %q; the module removes %q", got, want)
	}
	assertSameJSON(t, "flattened.pruned against the components the connection pass read as removed",
		c.Flattened.Pruned, rec.Connections.Pruned)
	assertSameJSON(t, "flattened.exports", c.Flattened.Exports, diffcapture.Pairs[string, string]{{Key: "data.db", Value: "data.store"}})
	assertSameJSON(t, "flattened.exports against the aliases the connection pass read",
		c.Flattened.Exports, rec.Connections.Exports)
	assertSameJSON(t, "flattened.modules", c.Flattened.Modules, diffcapture.Pairs[string, string]{{Key: "data", Value: rootDocument.SourceFile}})
}

// TestCaptureRecordsTheDocumentsOfAHaltedFlattening builds the composition with
// the module's spare component toggled by the module's parameter on, which the
// importing document leaves unfulfilled, so the toggle reads as no boolean and
// flattening halts while it walks the module. The record holds the root and the
// module, read before the halt, and no flattened composition.
func TestCaptureRecordsTheDocumentsOfAHaltedFlattening(t *testing.T) {
	sink := diffcapture.NewSink()
	_, err := compositionBuild(t, sink, `"{{ .parameters.on }}"`)
	if !errors.Is(err, topology.ErrInvalidActive()) {
		t.Fatalf("the build ended with %v; want the halt on a toggle that is no boolean", err)
	}
	rec := sink.Record()
	if rec.Composition == nil {
		t.Fatal("the record carries no composition")
	}
	if got, want := documentPrefixes(rec.Composition), []string{"", "data"}; !slices.Equal(got, want) {
		t.Errorf("documents are recorded for the prefixes %q; want the root and the module read before the halt: %q", got, want)
	}
	if rec.Composition.Flattened != nil {
		t.Errorf("the halted flattening recorded a flattened composition: %+v", *rec.Composition.Flattened)
	}
	if _, err := diffcapture.DecodeRecord(mustEncode(t, rec)); err != nil {
		t.Errorf("the record of the halted build does not decode: %v", err)
	}
}

// TestCaptureRecordsTheLastFlatteningRun records one run of flattening that
// returned, then a second whose root document is followed by one module before
// it halts, and the record holds the second run alone: its two documents and no
// flattened composition.
func TestCaptureRecordsTheLastFlatteningRun(t *testing.T) {
	sink := diffcapture.NewSink()
	ctx := diffcapture.WithSink(t.Context(), sink)
	document := func(prefix string) diffcapture.AggregateDocument {
		return diffcapture.AggregateDocument{Prefix: prefix}
	}
	diffcapture.Document(ctx, document(""))
	diffcapture.Document(ctx, document("data"))
	diffcapture.Document(ctx, document("data.inner"))
	diffcapture.Flattened(ctx, diffcapture.FlattenResult{})
	diffcapture.Document(ctx, document(""))
	diffcapture.Document(ctx, document("data"))

	rec := sink.Record()
	if rec.Composition == nil {
		t.Fatal("the record carries no composition")
	}
	if got, want := documentPrefixes(rec.Composition), []string{"", "data"}; !slices.Equal(got, want) {
		t.Errorf("documents are recorded for the prefixes %q; want the last run's alone: %q", got, want)
	}
	if rec.Composition.Flattened != nil {
		t.Errorf("the last run halted, yet the record holds a flattened composition: %+v", *rec.Composition.Flattened)
	}
}

// mustEncode encodes rec, failing t when it does not encode.
func mustEncode(t *testing.T, rec diffcapture.Record) []byte {
	t.Helper()
	encoded, err := rec.Encode()
	if err != nil {
		t.Fatalf("the record does not encode: %v", err)
	}
	return encoded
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
