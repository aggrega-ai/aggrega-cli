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
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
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
	return fixtureBuild(t, sink, compositionFixtureDir, "release.yaml", func(root string) {
		writeFixture(t, filepath.Join(root, "catalog", "aggregates", "store-module.yaml"), compositionModule(toggle))
	})
}

// fixtureBuild copies the fixture at dir into a fresh workspace, lets prepare
// write over the copy when it is not nil, and builds the copy's Release at
// release in process through the command tree, as a corpus row whose catalogs
// are the fixture's own and the standard one, with sink on the build's context.
// It returns what the build wrote to the process standard output, which carries
// the graph a finished build writes, and the error the build ended with.
func fixtureBuild(t *testing.T, sink *diffcapture.Sink, dir, release string, prepare func(root string)) (string, error) {
	t.Helper()
	hub, ok := corpusHubCatalogDir(t)
	if !ok {
		t.Skip("the fixture builds against the standard catalog of aggrega-hub, which is not checked out beside this repository")
	}
	root := filepath.Join(t.TempDir(), "w")
	corpusWorkspaceCopy(t, dir, root)
	if prepare != nil {
		prepare(root)
	}
	row := corpusRow{Release: release, Catalogs: []string{"catalog", corpusHubCatalog}}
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

// cascadeFixtureDir is the fixture the cascade's capture is checked against. Its
// component api carries an attachment named settings that its own block, its
// subsystem, its boundary and its Release entry each write, the boundary's
// connecting api to the datastore db; an annotation the Aggregate writes on it
// that expands into the values of an attachment of its own name; and one the
// Release writes on it that expands into the infra of an attachment the
// boundary also writes. Its Release entry connects it to db as well, and db, in
// a boundary of its own, carries no attachment. The Feature declares one default
// in each pillar. Its second Release builds a copy of the Aggregate whose
// subsystem gives settings another Feature type.
const cascadeFixtureDir = "testdata/attachment-cascade"

// cascadeContribution is what a test asks of one contribution the merge
// received: its surface, its name and type, its trees as JSON, how it came to
// be, and its scope.
type cascadeContribution struct {
	surface, name, featureType string
	values, infra              string
	expandedOn                 string
	scope                      diffcapture.Scope
}

// TestCaptureRecordsTheCascade builds the cascade fixture and holds what the
// record carries to the fixture and to what the build reports elsewhere: the
// attachment names each component held before the expansion; the side table at
// the two names the expansion added; the boundary tree; the declared defaults;
// the contributions the merge received, in the order of the tiers the fixture
// writes them in; and the attachments and their order to the graph the build
// wrote.
func TestCaptureRecordsTheCascade(t *testing.T) {
	sink := diffcapture.NewSink()
	out, err := fixtureBuild(t, sink, cascadeFixtureDir, "release.yaml", nil)
	if err != nil {
		t.Fatalf("the build halted: %v", err)
	}
	rec := sink.Record()
	encoded := mustEncode(t, rec)
	if _, err := diffcapture.DecodeRecord(encoded); err != nil {
		t.Fatalf("the record does not decode: %v\n%s", err, encoded)
	}
	if rec.BeforeExpansion == nil || rec.Placement == nil || rec.Release == nil || rec.SideTable == nil || rec.Defaults == nil || rec.Cascade == nil {
		t.Fatalf("the record lacks a section of the cascade: %s", encoded)
	}

	assertSameJSON(t, "the boundary path each node is placed under", *rec.Placement,
		diffcapture.Pairs[string, string]{{Key: "api", Value: "cluster"}, {Key: "db", Value: "data"}})

	assertSameJSON(t, "the attachments each component held before the expansion", *rec.BeforeExpansion,
		diffcapture.Pairs[diffcapture.Couple, diffcapture.List[string]]{
			{Key: diffcapture.Couple{"cluster", "api"}, Value: diffcapture.List[string]{"settings"}},
			{Key: diffcapture.Couple{"data", "db"}, Value: diffcapture.List[string]{}},
			{Key: diffcapture.Couple{"subsystems.tier.components.api", ""}, Value: diffcapture.List[string]{"settings"}},
			{Key: diffcapture.Couple{"subsystems.store.components.db", ""}, Value: diffcapture.List[string]{}},
		})

	sideTable := *rec.SideTable
	if got, want := sideTableKeys(sideTable), []diffcapture.ProvenanceKey{
		{"cluster", "api", "probe.test/host"},
		{"subsystems.tier.components.api", "", "probe.test/pool"},
	}; !slices.Equal(got, want) {
		t.Fatalf("the side table holds %q; want an entry at each name the expansion added: %q", got, want)
	}
	for _, e := range sideTable {
		if e.Value.AnnotationKey != e.Key[2] {
			t.Errorf("the side-table entry at %q names the annotation %q; want the name it expanded into", e.Key, e.Value.AnnotationKey)
		}
	}
	if host := sideTable[0].Value; host.Site.Annotation != "probe.test/host" || host.Site.SourceFile == "" {
		t.Errorf("the Release annotation's entry is positioned at %+v; want its annotation entry in the Release's file", host.Site)
	}

	if got := pairKeys(rec.Release.Boundaries); !slices.Equal(got, []string{"cluster", "data"}) {
		t.Fatalf("the boundary tree holds %q; want the two boundaries", got)
	}
	cluster := rec.Release.Boundaries[0].Value
	if got := pairKeys(cluster.Features); !slices.Equal(got, []string{"settings", "probe.test/host"}) {
		t.Errorf("the boundary's attachments are %q; want settings and probe.test/host", got)
	}
	settingsWide, _ := cluster.Features.Get("settings")
	hostWide, _ := cluster.Features.Get("probe.test/host")
	if got, other := mustMarshal(t, settingsWide.Uses), mustMarshal(t, hostWide.Uses); got != `[["databases",{"compact":["db"]}]]` || other != `[]` {
		t.Errorf("the boundary's attachments connect %s and %s; want settings to db and probe.test/host nowhere", got, other)
	}
	api, ok := cluster.Components.Get("api")
	if !ok {
		t.Fatalf("the boundary tree holds no entry for api: %+v", cluster.Components)
	}
	if got := pairKeys(api.Features); !slices.Equal(got, []string{"settings", "probe.test/host"}) {
		t.Errorf("the Release entry's attachments are %q; want settings, then the one the expansion added", got)
	}
	if got := mustMarshal(t, api.Uses); got != `[["databases",[["main",{"target":"db","creates":true}]]]]` {
		t.Errorf("the Release entry's own connections are %s; want its one connection to db", got)
	}
	if rec.Connections == nil {
		t.Fatal("the record carries no connection entries")
	}
	at := slices.IndexFunc(rec.Connections.Nodes, func(n diffcapture.ConnectionNode) bool { return n.ID == "api" })
	if at < 0 {
		t.Fatal("the connection entries hold none for api")
	}
	assertSameJSON(t, "the Release entry's own connections against those the connection pass read", api.Uses, rec.Connections.Nodes[at].Release)
	data := rec.Release.Boundaries[1].Value
	if db, ok := data.Components.Get("db"); !ok || mustMarshal(t, db.Uses) != `[]` || len(db.Features) != 0 {
		t.Errorf("the data boundary's entry for db is %+v; want one naming no attachment and no connection", db)
	}

	assertSameJSON(t, "the declared defaults", *rec.Defaults, diffcapture.Pairs[string, diffcapture.FeatureDefaults]{{
		Key: "feature.test/probe",
		Value: diffcapture.FeatureDefaults{
			Values: diffcapture.Tree{{Key: "d", Value: diffcapture.TreeValue{Leaf: json.RawMessage(`"declared"`)}}},
			Infra:  diffcapture.Tree{{Key: "e", Value: diffcapture.TreeValue{Leaf: json.RawMessage(`"declared"`)}}},
		},
	}})

	if got := pairKeys(*rec.Cascade); !slices.Equal(got, []string{"api", "db"}) {
		t.Fatalf("the cascade holds %q; want api's, then db's", got)
	}
	if db, _ := rec.Cascade.Get("db"); db.BoundaryPath != "data" || len(db.Contributions) != 0 || len(db.Attachments) != 0 || len(db.Order) != 0 {
		t.Errorf("db's cascade is %+v; want one under data that received and built nothing", db)
	}
	node, _ := rec.Cascade.Get("api")
	if node.BoundaryPath != "cluster" {
		t.Errorf("api's cascade is placed under %q; want cluster", node.BoundaryPath)
	}
	// The root Aggregate and the Release are the composing documents; a
	// component's own block and a Release entry reach one component, a subsystem
	// and a boundary every component they hold.
	oneComponent, shared := diffcapture.Scope{Authority: 1, Reach: 1}, diffcapture.Scope{Authority: 1, Reach: 0}
	want := []cascadeContribution{
		{constraint.ContributionAggregateComponent, "settings", "feature.test/probe", `[["x",{"leaf":"component"}]]`, `[]`, "", oneComponent},
		{constraint.ContributionAggregateComponent, "probe.test/pool", "feature.test/probe", `[["v",{"leaf":"from-the-aggregate"}]]`, `[]`, "aggregate", oneComponent},
		{constraint.ContributionSubsystem, "settings", "feature.test/probe", `[["x",{"leaf":"subsystem"}],["y",{"leaf":"subsystem"}]]`, `[]`, "", shared},
		{constraint.ContributionReleaseBoundary, "settings", "feature.test/probe", `[]`, `[["i",{"leaf":"boundary"}],["j",{"leaf":"boundary"}]]`, "", shared},
		{constraint.ContributionReleaseBoundary, "probe.test/host", "feature.test/probe", `[]`, `[["w",{"leaf":"boundary"}]]`, "", shared},
		{constraint.ContributionReleaseComponent, "settings", "", `[]`, `[["i",{"leaf":"component"}]]`, "", oneComponent},
		{constraint.ContributionReleaseComponent, "probe.test/host", "feature.test/probe", `[]`, `[["w",{"leaf":"from-the-release"}]]`, "release", oneComponent},
	}
	got := make([]cascadeContribution, 0, len(node.Contributions))
	for _, c := range node.Contributions {
		values, infra := mustMarshal(t, c.Values), mustMarshal(t, c.Infra)
		side := ""
		if c.Source.Expansion != nil {
			side = c.Source.Expansion.Side
			entry, found := sideTable.Get(sideTableKeyOf(c.Source.Expansion.Side, node.BoundaryPath, c.Name))
			if c.Source.Expansion.Key != c.Name || !found || entry.AnnotationSource != c.Source.Expansion.Source {
				t.Errorf("the expanded contribution to %s names %+v; want the annotation the side table holds for it, %+v", c.Name, *c.Source.Expansion, entry)
			}
		}
		if inject := mustMarshal(t, c.Inject); inject != `[]` {
			t.Errorf("the contribution to %s carries the inject mapping %s; the fixture writes none", c.Name, inject)
		}
		got = append(got, cascadeContribution{c.Surface, c.Name, c.Type, values, infra, side, c.Scope})
	}
	if !slices.Equal(got, want) {
		t.Errorf("the merge received:\n%+v\nwant the tiers in the order the fixture writes them:\n%+v", got, want)
	}

	var graph struct {
		Spec struct {
			FeatureValuesMapping types.OrderedMap[types.OrderedMap[types.IRFeatureEntry]] `json:"feature_values_mapping"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(graphOf(t, out)), &graph); err != nil {
		t.Fatalf("the graph the build wrote does not decode: %v", err)
	}
	written, ok := graph.Spec.FeatureValuesMapping.Get("api")
	if !ok {
		t.Fatal("the graph the build wrote holds no attachment for api")
	}
	fromGraph := make(diffcapture.Pairs[string, diffcapture.Entry], 0, written.Len())
	for name, entry := range written.All() {
		fromGraph = append(fromGraph, diffcapture.Pair[string, diffcapture.Entry]{Key: name, Value: diffcapture.EntryOf(entry)})
	}
	assertSameJSON(t, "cascade.api.attachments against the graph the build wrote", node.Attachments, fromGraph)
	if got, want := []string(node.Order), written.Keys(); !slices.Equal(got, want) {
		t.Errorf("cascade.api.order is %q; the graph the build wrote orders api's attachments %q", got, want)
	}

	// The merge's answers the fixture is written to show: the component's leaf
	// outranks its subsystem's and its Release entry's the boundary's, a
	// declared default fills what no tier wrote, and a written leaf keeps its
	// place against an expansion's.
	settings, _ := node.Attachments.Get("settings")
	if got := mustMarshal(t, settings.Values); got != `[["x",{"leaf":"component"}],["y",{"leaf":"subsystem"}],["d",{"leaf":"declared"}]]` {
		t.Errorf("settings' values are %s", got)
	}
	if got := mustMarshal(t, settings.Infra); got != `[["i",{"leaf":"component"}],["j",{"leaf":"boundary"}],["e",{"leaf":"declared"}]]` {
		t.Errorf("settings' infra is %s", got)
	}
	host, _ := node.Attachments.Get("probe.test/host")
	if got := mustMarshal(t, host.Infra); host.Origin != "explicit" || got != `[["w",{"leaf":"boundary"}],["e",{"leaf":"declared"}]]` {
		t.Errorf("probe.test/host is %s with infra %s; want the boundary's written leaf kept over the expansion's", host.Origin, got)
	}
	pool, _ := node.Attachments.Get("probe.test/pool")
	if pool.Origin != "annotation" || pool.AnnotationKey != "probe.test/pool" {
		t.Errorf("probe.test/pool is %s under %q; want the Aggregate annotation's expansion", pool.Origin, pool.AnnotationKey)
	}
}

// TestCaptureRecordsTheCascadeInputsOfAHaltedCascade builds the cascade
// fixture's copy whose subsystem gives settings another Feature type, so the
// merge halts on api, the one node. The record holds what the graph build read
// before any node — the boundary tree and the side table — and a cascade holding
// no entry for the node whose cascade halted.
func TestCaptureRecordsTheCascadeInputsOfAHaltedCascade(t *testing.T) {
	sink := diffcapture.NewSink()
	_, err := fixtureBuild(t, sink, cascadeFixtureDir, "release-type-clash.yaml", nil)
	if !errors.Is(err, ir.ErrFeatureTypeMismatch()) {
		t.Fatalf("the build ended with %v; want the halt on an attachment two tiers give different types", err)
	}
	rec := sink.Record()
	if _, err := diffcapture.DecodeRecord(mustEncode(t, rec)); err != nil {
		t.Fatalf("the record of the halted build does not decode: %v", err)
	}
	if rec.BeforeExpansion == nil || rec.Placement == nil || rec.Release == nil || rec.SideTable == nil {
		t.Fatalf("the record lacks what the graph build read before any node: %+v", rec)
	}
	assertSameJSON(t, "the boundary path each node is placed under, the halted node's included", *rec.Placement,
		diffcapture.Pairs[string, string]{{Key: "api", Value: "cluster"}, {Key: "db", Value: "data"}})
	if rec.Cascade == nil {
		t.Fatal("the record carries no cascade section; the graph build started")
	}
	if _, found := rec.Cascade.Get("api"); found {
		t.Errorf("the record holds a cascade for api, whose cascade halted")
	}
}

// sideTableKeys returns the keys of a side table, in its order.
func sideTableKeys(table diffcapture.Pairs[diffcapture.ProvenanceKey, diffcapture.ProvenanceRecord]) []diffcapture.ProvenanceKey {
	keys := make([]diffcapture.ProvenanceKey, 0, len(table))
	for _, e := range table {
		keys = append(keys, e.Key)
	}
	return keys
}

// sideTableKeyOf is the side-table key the cascade fixture's api files an
// expansion on side under: its boundary path and its name on the Release side,
// its component path on the Aggregate side.
func sideTableKeyOf(side, boundaryPath, name string) diffcapture.ProvenanceKey {
	if side == "release" {
		return diffcapture.ProvenanceKey{boundaryPath, "api", name}
	}
	return diffcapture.ProvenanceKey{"subsystems.tier.components.api", "", name}
}

// mustMarshal returns v as JSON, failing t when it has none.
func mustMarshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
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
