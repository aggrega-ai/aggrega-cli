// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build verification

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/diffcapture"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// The tests here hold the compiler to the model of its core in verification/.
// Each builds inputs through the compiler with a capture sink, writes every
// record it captured to one file, runs the model's executable over that file
// once, and compares each section of the model's answer with the section the
// compiler computed. A difference fails, naming the record, the section, the
// first key path at which the two differ, and both values there.

// modelExecutablePath is where `lake build` in verification/ writes the model's
// executable, relative to the module root.
var modelExecutablePath = filepath.Join("verification", ".lake", "build", "bin", "aggrega-model")

// The generated wiring test draws at least generatedWiringCases cases, and the
// generated compositions test draws until at least generatedCompositionCases
// compositions reached the graph.
const (
	generatedWiringCases      = 200
	generatedCompositionCases = 100
)

// modelExecutable returns the model's executable, failing t when it has not
// been built.
func modelExecutable(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(wasmtest.ModuleRoot(t), modelExecutablePath)
	if info, err := os.Stat(exe); err != nil || info.IsDir() {
		t.Fatalf("the model's executable is not at %s (%v): run `lake build` in verification/ to build it", exe, err)
	}
	return exe
}

// modelAnswers writes records to one file, runs the model's executable over it
// once, and returns the model's answer to each record, in order, each as its
// sections by name.
func modelAnswers(t *testing.T, exe string, records []diffcapture.Record) []map[string]json.RawMessage {
	t.Helper()
	var file bytes.Buffer
	for _, rec := range records {
		line, err := rec.Encode()
		if err != nil {
			t.Fatalf("record %q does not encode: %v", rec.ID, err)
		}
		file.Write(line)
		file.WriteByte('\n')
	}
	path := filepath.Join(t.TempDir(), "records.jsonl")
	if err := os.WriteFile(path, file.Bytes(), 0o644); err != nil {
		t.Fatalf("write the records file: %v", err)
	}
	cmd := exec.Command(exe, path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("the model's executable refused the records file %s: %v\n%s", path, err, stderr.String())
	}
	var answers []map[string]json.RawMessage
	sc := bufio.NewScanner(&stdout)
	sc.Buffer(nil, 1<<30)
	for sc.Scan() {
		answer := map[string]json.RawMessage{}
		if err := json.Unmarshal(sc.Bytes(), &answer); err != nil {
			t.Fatalf("the model's answer on line %d is not a JSON object: %v\n%s", len(answers)+1, err, sc.Bytes())
		}
		answers = append(answers, answer)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read the model's answers: %v", err)
	}
	if len(answers) != len(records) {
		t.Fatalf("the model answered %d records; the file holds %d", len(answers), len(records))
	}
	for i, answer := range answers {
		var id string
		if err := json.Unmarshal(answer["id"], &id); err != nil || id != records[i].ID {
			t.Fatalf("the model's answer %d names record %s; the file's record %d is %q", i+1, answer["id"], i+1, records[i].ID)
		}
	}
	return answers
}

// modelSection is one section of the model's answer and the section of a record
// it answers.
type modelSection struct {
	name string
	// fromRecord returns the compiler's own value of the section and whether the
	// record holds it.
	fromRecord func(rec diffcapture.Record) (any, bool)
	// project reduces a value of the section, from either side, to the part the
	// comparison holds the two to; nil holds them to the whole value.
	project func(any) any
}

// modelSections are the sections the model answers, each with the section of
// the record the compiler computed it in.
var modelSections = []modelSection{
	{
		// The node identities the graph holds, against the ones the model keeps
		// of the components flattening met.
		name: "nodes",
		fromRecord: func(rec diffcapture.Record) (any, bool) {
			if rec.Nodes == nil || rec.Nodes.IR == nil {
				return nil, false
			}
			return *rec.Nodes.IR, true
		},
	},
	{
		// The edges the composition drew, against the model's edge pass over the
		// authored connection entries.
		name: "edges",
		fromRecord: func(rec diffcapture.Record) (any, bool) {
			if rec.TopologyEdges == nil {
				return nil, false
			}
			return *rec.TopologyEdges, true
		},
	},
	{
		// The graph's edges, against the model's copy of the composition's. A
		// graph edge may carry the Feature type its attachment resolves to where
		// the composition wrote the attachment's type as authored, which an edge
		// alone does not say, so the edges are held to the six coordinates that
		// identify a connection.
		name: "irEdges",
		fromRecord: func(rec diffcapture.Record) (any, bool) {
			if rec.IREdges == nil {
				return nil, false
			}
			return *rec.IREdges, true
		},
		project: edgeCoordinates,
	},
	{
		name: "pipes",
		fromRecord: func(rec diffcapture.Record) (any, bool) {
			if rec.Pipes == nil {
				return nil, false
			}
			return *rec.Pipes, true
		},
	},
	{
		name: "uses",
		fromRecord: func(rec diffcapture.Record) (any, bool) {
			if rec.Uses == nil {
				return nil, false
			}
			return *rec.Uses, true
		},
	},
	{
		name: "stamp",
		fromRecord: func(rec diffcapture.Record) (any, bool) {
			if rec.Stamp == nil {
				return nil, false
			}
			return *rec.Stamp, true
		},
	},
	{
		// A build that finishes has placed every output file through a producer
		// its declarations admit, and its link pass changed no path; the verdict
		// it stands for is the empty one. The verdict is the model's reading of
		// the record's output section, so it is compared where the record holds
		// that section whole.
		name: "outputs",
		fromRecord: func(rec diffcapture.Record) (any, bool) {
			if rec.Outputs == nil || rec.Outputs.Paths == nil || rec.Outputs.BeforeLink == nil || rec.Outputs.Universe == nil {
				return nil, false
			}
			return map[string]any{"unproduced": []any{}, "foreign": []any{}, "linkChangedPaths": false}, true
		},
	},
}

// edgeCoordinates reduces a list of edges to the coordinates that identify each
// connection: source, target, socket, alias, the attachment that drew it and
// whether a Release entry created it.
func edgeCoordinates(v any) any {
	edges, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(edges))
	for i, e := range edges {
		fields, ok := e.(map[string]any)
		if !ok {
			out[i] = e
			continue
		}
		kept := map[string]any{}
		for _, name := range []string{"source", "target", "socket", "alias", "originFeatureInstance", "originRelease"} {
			if value, present := fields[name]; present {
				kept[name] = value
			}
		}
		out[i] = kept
	}
	return out
}

// sectionCheck says which sections of one record are compared.
type sectionCheck struct {
	// required are the sections both the record and the model's answer must
	// hold; a missing one fails.
	required []string
	// optional are compared where both sides hold them.
	optional []string
}

// compareAnswer compares each section check names between the record and the
// model's answer, failing t at the first difference of each, and returns the
// names of the sections it compared.
func compareAnswer(t *testing.T, label string, rec diffcapture.Record, answer map[string]json.RawMessage, check sectionCheck) []string {
	t.Helper()
	var compared []string
	for _, section := range modelSections {
		required := slices.Contains(check.required, section.name)
		if !required && !slices.Contains(check.optional, section.name) {
			continue
		}
		goValue, inRecord := section.fromRecord(rec)
		raw, inAnswer := answer[section.name]
		if !inRecord || !inAnswer {
			if required {
				t.Errorf("%s: section %s: the record holds it: %t; the model's answer holds it: %t", label, section.name, inRecord, inAnswer)
			}
			continue
		}
		goJSON := asJSON(t, goValue)
		modelJSON := decodeJSON(t, raw)
		if section.project != nil {
			goJSON, modelJSON = section.project(goJSON), section.project(modelJSON)
		}
		if path, g, m, differ := firstJSONDifference("", goJSON, modelJSON); differ {
			t.Errorf("%s: section %s differs at %s:\n  Go:    %s\n  model: %s", label, section.name, orRoot(path), showJSON(g), showJSON(m))
		}
		compared = append(compared, section.name)
	}
	return compared
}

// absent stands for a member or element one side of a comparison does not hold.
type absent struct{}

// firstJSONDifference walks two decoded JSON values together and returns the key
// path of the first place they differ, with the value each side holds there.
// An object's members are visited in key order, since a JSON object carries no
// order of its own; an array's elements in order. An element that is a
// [key, value] pair holding the same key on both sides is entered by its key,
// so the path reads as the ordered map it encodes.
func firstJSONDifference(path string, g, m any) (string, any, any, bool) {
	switch gv := g.(type) {
	case map[string]any:
		mv, ok := m.(map[string]any)
		if !ok {
			return path, g, m, true
		}
		keys := make([]string, 0, len(gv)+len(mv))
		for k := range gv {
			keys = append(keys, k)
		}
		for k := range mv {
			if _, shared := gv[k]; !shared {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, k := range keys {
			gm, inG := gv[k]
			mm, inM := mv[k]
			at := path + "." + k
			if !inG || !inM {
				return at, valueOrAbsent(gm, inG), valueOrAbsent(mm, inM), true
			}
			if p, x, y, differ := firstJSONDifference(at, gm, mm); differ {
				return p, x, y, true
			}
		}
		return "", nil, nil, false
	case []any:
		mv, ok := m.([]any)
		if !ok {
			return path, g, m, true
		}
		for i := 0; i < len(gv) || i < len(mv); i++ {
			if i >= len(gv) || i >= len(mv) {
				return fmt.Sprintf("%s[%d]", path, i), elementOrAbsent(gv, i), elementOrAbsent(mv, i), true
			}
			if key, gElem, mElem, paired := sharedPairKey(gv[i], mv[i]); paired {
				if p, x, y, differ := firstJSONDifference(path+"["+key+"]", gElem, mElem); differ {
					return p, x, y, true
				}
				continue
			}
			if p, x, y, differ := firstJSONDifference(fmt.Sprintf("%s[%d]", path, i), gv[i], mv[i]); differ {
				return p, x, y, true
			}
		}
		return "", nil, nil, false
	default:
		if g != m {
			return path, g, m, true
		}
		return "", nil, nil, false
	}
}

// sharedPairKey reports whether two elements are both [key, value] pairs with
// one scalar key, and returns the key, spelled for a path, and the two values.
func sharedPairKey(g, m any) (string, any, any, bool) {
	gp, gok := g.([]any)
	mp, mok := m.([]any)
	if !gok || !mok || len(gp) != 2 || len(mp) != 2 {
		return "", nil, nil, false
	}
	switch k := gp[0].(type) {
	case string:
		if mk, ok := mp[0].(string); ok && mk == k {
			return strconv.Quote(k), gp[1], mp[1], true
		}
	case json.Number:
		if mk, ok := mp[0].(json.Number); ok && mk == k {
			return k.String(), gp[1], mp[1], true
		}
	}
	return "", nil, nil, false
}

func valueOrAbsent(v any, present bool) any {
	if !present {
		return absent{}
	}
	return v
}

func elementOrAbsent(l []any, i int) any {
	if i >= len(l) {
		return absent{}
	}
	return l[i]
}

func orRoot(path string) string {
	if path == "" {
		return "the section's root"
	}
	return path
}

// showJSON writes a decoded value back as compact JSON, or (absent).
func showJSON(v any) string {
	if _, isAbsent := v.(absent); isAbsent {
		return "(absent)"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// asJSON encodes v and decodes it back as plain JSON values.
func asJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("encode a record section: %v", err)
	}
	return decodeJSON(t, b)
}

// decodeJSON decodes raw into plain JSON values, numbers kept as written.
func decodeJSON(t *testing.T, raw []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode a section: %v\n%s", err, raw)
	}
	return v
}

// logComparison writes the line a reader of the test's output counts the
// comparison by.
func logComparison(t *testing.T, records, sections int) {
	t.Helper()
	t.Logf("differential: %s: %d records, %d sections compared", t.Name(), records, sections)
}

// corpusBuildInProcess builds row inside the workspace copy at root through the
// command tree, in this process, with sink on the build's context, and returns
// the error the build ended with. What the build writes to the process's
// standard streams is discarded.
func corpusBuildInProcess(t *testing.T, root, hub string, row corpusRow, sink *diffcapture.Sink) error {
	t.Helper()
	var err error
	captureBuildStdout(t, func() {
		cmd := newRootCmd()
		cmd.SetArgs(corpusBuildArgs(root, hub, row))
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		_, err = cmd.ExecuteContextC(diffcapture.WithSink(t.Context(), sink))
	})
	return err
}

// buildOutcome is the exit status and short code a build ending with err
// reports, as the command's entry point maps them.
func buildOutcome(err error) (int, string) {
	if err == nil {
		return 0, ""
	}
	var ece exitCodeError
	if errors.As(err, &ece) {
		return ece.code, ""
	}
	code, _ := cerrors.ShortCodeOf(err)
	return 1, code
}

// TestDifferentialModelAgreesOverTheCorpus builds every Release of the
// differential corpus in process with a capture sink, holds each build to the
// outcome the manifest records for it, and holds the model's answer to each
// record to what the build computed.
//
// A build that finishes reached every section, and each must be on both sides.
// A build that halts contributes the sections it reached before halting, and
// the test logs which; its output verdict is not compared, since a halted build
// makes no claim about the files it would have written. A section computed per
// node is compared for a halting build only where the record holds it for every
// node of the graph: the model answers each node from that node's inputs, and a
// node the halt kept the build from reaching has none.
func TestDifferentialModelAgreesOverTheCorpus(t *testing.T) {
	exe := modelExecutable(t)
	rows := differentialCorpus(t)
	hub, ok := corpusHubCatalogDir(t)
	if !ok {
		t.Skip("aggrega-hub is not checked out beside this repository, and every row builds against its catalog")
	}

	type built struct {
		row      corpusRow
		finished bool
	}
	var records []diffcapture.Record
	var builds []built
	ran := 0
	for _, row := range rows {
		src, present := corpusWorkspaceDir(t, row)
		if !present {
			continue
		}
		ran++
		root := filepath.Join(t.TempDir(), "w")
		corpusWorkspaceCopy(t, src, root)
		sink := diffcapture.NewSink()
		err := corpusBuildInProcess(t, root, hub, row, sink)
		exit, code := buildOutcome(err)
		if exit != row.Exit || code != strings.ReplaceAll(row.Code, corpusNoCode, "") {
			t.Errorf("row %s: the build ended with exit status %d and code %q, the manifest records exit status %d and code %q: %v",
				row.key(), exit, code, row.Exit, row.Code, err)
			continue
		}
		rec := sink.Record()
		rec.ID = row.key()
		records = append(records, rec)
		builds = append(builds, built{row: row, finished: row.Exit == 0})
	}
	if ran == 0 {
		t.Skip("no repository the manifest names is checked out beside this one")
	}
	if len(records) == 0 {
		t.Fatal("no row built to the outcome its manifest row records, so there is nothing to compare")
	}

	answers := modelAnswers(t, exe, records)
	all := []string{"nodes", "edges", "irEdges", "pipes", "uses", "stamp", "outputs"}
	sections := 0
	for i, rec := range records {
		label := "row " + builds[i].row.key()
		check := sectionCheck{required: all}
		if !builds[i].finished {
			check = sectionCheck{optional: reachedSections(rec)}
			t.Logf("%s halts with %s; compared over the sections it reached: %q", label, builds[i].row.Code, check.optional)
		}
		sections += len(compareAnswer(t, label, rec, answers[i], check))
	}
	logComparison(t, len(records), sections)
}

// reachedSections names the sections a halting build's record holds whole: a
// section written once a build reaches it, and a section the model answers for
// every node of the graph where the record holds it for every node.
func reachedSections(rec diffcapture.Record) []string {
	var out []string
	if rec.Nodes != nil && rec.Nodes.IR != nil {
		out = append(out, "nodes")
	}
	if rec.TopologyEdges != nil {
		out = append(out, "edges")
	}
	if rec.IREdges != nil {
		out = append(out, "irEdges")
	}
	if rec.Nodes == nil || rec.Nodes.IR == nil {
		return out
	}
	nodes := *rec.Nodes.IR
	everyNode := func(has func(node string) bool) bool {
		for _, node := range nodes {
			if !has(node) {
				return false
			}
		}
		return true
	}
	if rec.Pipes != nil && rec.SelfInject != nil && rec.AttachmentInject != nil && everyNode(func(node string) bool {
		p, ok := rec.Pipes.Get(node)
		_, own := rec.SelfInject.Get(node)
		_, attached := rec.AttachmentInject.Get(node)
		return ok && p.Self != nil && p.Edges != nil && p.Attachments != nil && own && attached
	}) {
		out = append(out, "pipes")
	}
	if rec.Uses != nil && everyNode(func(node string) bool { _, ok := rec.Uses.Get(node); return ok }) {
		out = append(out, "uses")
	}
	// The model answers each node the stamp section holds from that node's own
	// entry, so a node the halt kept the stamp from reaching is in neither.
	if rec.Stamp != nil {
		out = append(out, "stamp")
	}
	return out
}

// wiringRecord computes, for one drawn case, the sections the inject pipe and the
// connection view of every node are assembled into, through the renderer's
// exported entries and recorded through the capture's own hooks, as a build
// records them.
//
// Each node's pipe starts as the pipe a component with no injection block of its
// own starts with (BuildInjectPipe); its connections deliver into it
// (RehydrateInjectFromProvides); and its attachment delivery runs over a graph
// holding no attachment (ResolveAttachmentInject). The merged .all view each
// stage ends with is the one buildInjectAll builds, reached through the last two,
// which call it. Its connection view is AssembleEnrichedUses. No edge of a drawn
// case reads through a boundary-scope FeatureRecipe, so no boundary state is
// given.
func wiringRecord(wc propgen.WiringCase) diffcapture.Record {
	sink := diffcapture.NewSink()
	ctx := diffcapture.WithSink(context.Background(), sink)
	graph := wc.Graph
	diffcapture.Graph(ctx, graph)

	// Every id holding a bag or a declaration: the graph's nodes, then each id
	// outside the graph an edge targets, in the order first targeted.
	order := slices.Clone(graph.Spec.Nodes.Keys())
	for _, edge := range graph.Spec.Edges {
		if !slices.Contains(order, edge.Target) {
			order = append(order, edge.Target)
		}
	}
	diffcapture.Provides(ctx, order, wc.Provides, wc.Declared)

	// A lookup that finds no FeatureRecipe, rather than none at all, so the
	// attachment delivery reads the node's attachments, finds none, and rebuilds
	// the merged view as a build's does.
	noFeatureRecipe := renderer.RecipeLookup{
		FeatureRecipe: func(string, string) (*types.FeatureRecipe, bool) { return nil, false },
	}
	for _, node := range graph.Spec.Nodes.Keys() {
		pipe, _ := renderer.BuildInjectPipe(nil)
		diffcapture.SelfInjectEntries(ctx, node, diffcapture.SelfEntries{})
		diffcapture.Pipe(ctx, node, diffcapture.StageSelf, pipe)
		renderer.RehydrateInjectFromProvides(&pipe, graph.Spec.Edges, node, wc.Provides, graph, renderer.RecipeLookup{}, nil)
		diffcapture.Pipe(ctx, node, diffcapture.StageEdges, pipe)
		_, _ = renderer.ResolveAttachmentInject(&pipe, graph, node, "", noFeatureRecipe, nil, nil, nil, nil)
		diffcapture.Pipe(ctx, node, diffcapture.StageAttachments, pipe)
		diffcapture.AttachmentInject(ctx, node, diffcapture.List[diffcapture.AttachmentInjectBlock]{})
		diffcapture.Uses(ctx, node, renderer.AssembleEnrichedUses(node, graph, wc.Provides, wc.Declared))
	}
	return sink.Record()
}

// TestDifferentialModelAgreesOverGeneratedWiring draws wiring cases, computes
// each node's inject pipe and connection view through the renderer, and holds
// the model's answer to each case to them.
func TestDifferentialModelAgreesOverGeneratedWiring(t *testing.T) {
	exe := modelExecutable(t)
	var records []diffcapture.Record
	for len(records) < generatedWiringCases && !t.Failed() {
		rapid.Check(t, func(rt *rapid.T) {
			wc := propgen.Wiring().Draw(rt, "wiring")
			rec := wiringRecord(wc)
			rec.ID = fmt.Sprintf("wiring case %d", len(records))
			records = append(records, rec)
		})
	}
	if t.Failed() {
		return
	}
	answers := modelAnswers(t, exe, records)
	sections := 0
	for i, rec := range records {
		before := t.Failed()
		sections += len(compareAnswer(t, rec.ID, rec, answers[i], sectionCheck{required: []string{"pipes", "uses"}}))
		if !before && t.Failed() {
			// The record holds the drawn case whole: the graph, every bag and
			// every declaration.
			line, _ := rec.Encode()
			t.Logf("%s, as recorded:\n%s", rec.ID, line)
		}
	}
	logComparison(t, len(records), sections)
}

// compositionRecord builds a composition's documents through the graph entry
// with a capture sink, and returns what it recorded and the error the graph
// build ended with. The graph is recorded from inside the entry's scope, where
// a build would hand it to the render. Each module the Aggregate imports is
// served from the composition by the reference the import names, and its
// components' types from the composition catalog.
func compositionRecord(rt *rapid.T, c propgen.Composition) (diffcapture.Record, error) {
	sink := diffcapture.NewSink()
	ctx := diffcapture.WithSink(context.Background(), sink)
	// The graph entry reads one Release, loaded as a build loads it: a Release
	// written with its components at the root of its spec is folded into the
	// synthesized default boundary first. A composition drawn with no Release is
	// built under a Release that declares nothing.
	release := &types.Release{}
	if c.Release != "" {
		release = propgen.MustRelease(rt, c.Release)
	}
	release = types.NormalizeRelease(release).Release()
	loader := func(ref string, _ map[string]any) (*types.Aggregate, string, map[string]any, error) {
		for _, m := range c.Modules {
			if m.Type == ref {
				return propgen.MustAggregate(rt, m.Document), ref, nil, nil
			}
		}
		return nil, "", nil, errors.New("the composition imports no module " + ref)
	}
	err := pipeline.BuildGraph(ctx,
		pipeline.Inputs{
			Release:           release,
			AggregateRawBytes: []byte(c.Aggregate),
			AggregatePath:     "aggregate.yaml",
			ReleasePath:       "release.yaml",
			WorkspaceConfig:   &workspaceconfig.Config{},
			PluginPins:        pluginpath.NoPins(),
		},
		resolver.CatalogLookup{Component: propgen.CompositionCatalog()},
		renderer.RecipeLookup{},
		loader,
		func(gs *pipeline.GraphScope) error {
			diffcapture.Graph(ctx, gs.IRGraph)
			return nil
		})
	return sink.Record(), err
}

// TestDifferentialModelAgreesOverGeneratedCompositions draws compositions,
// builds each through the graph entry with a capture sink, and holds the
// model's answer to each to the nodes, the composition's edges and the graph's
// edges the build computed.
//
// A drawn composition covers more than a build accepts, so the graph entry
// refuses most of them. A composition the resolution refuses before the
// composition draws its edges contributes no record. One the rules over the
// composition refuse after it drew its edges contributes those edges, which the
// record holds whatever the rules then decide. Draws continue until at least
// generatedCompositionCases compositions reached the graph, and each of those
// contributes its nodes and its graph edges as well.
func TestDifferentialModelAgreesOverGeneratedCompositions(t *testing.T) {
	exe := modelExecutable(t)
	// A bound on the draws, so a generator that stops producing compositions the
	// graph entry accepts fails here rather than drawing until the test's timeout.
	const maxDraws = 100 * generatedCompositionCases
	var records []diffcapture.Record
	var documents []propgen.Composition
	var reachedGraph []bool
	draws, refused, graphs := 0, 0, 0
	for graphs < generatedCompositionCases && !t.Failed() {
		if draws >= maxDraws {
			t.Fatalf("%d compositions drawn and %d reached the graph; want %d", draws, graphs, generatedCompositionCases)
		}
		rapid.Check(t, func(rt *rapid.T) {
			c := propgen.Compositions().Draw(rt, "composition")
			rec, err := compositionRecord(rt, c)
			draws++
			graph := rec.Nodes != nil && rec.Nodes.IR != nil
			switch {
			case err == nil && !graph:
				rt.Fatalf("the graph entry accepted the composition and recorded no graph\n%s", compositionDocuments(c))
			case rec.TopologyEdges == nil:
				refused++
				return
			}
			rec.ID = fmt.Sprintf("composition case %d", len(records))
			records = append(records, rec)
			documents = append(documents, c)
			reachedGraph = append(reachedGraph, graph)
			if graph {
				graphs++
			}
		})
	}
	if t.Failed() {
		return
	}
	answers := modelAnswers(t, exe, records)
	sections := 0
	for i, rec := range records {
		check := sectionCheck{required: []string{"edges"}}
		if reachedGraph[i] {
			check.required = append(check.required, "nodes", "irEdges")
		}
		before := t.Failed()
		sections += len(compareAnswer(t, rec.ID, rec, answers[i], check))
		if !before && t.Failed() {
			t.Logf("%s:\n%s", rec.ID, compositionDocuments(documents[i]))
		}
	}
	t.Logf("%d compositions drawn: %d refused before their edges were drawn, %d refused after, %d reached the graph",
		draws, refused, len(records)-graphs, graphs)
	logComparison(t, len(records), sections)
}

// compositionDocuments prints a composition's documents for a failure message.
func compositionDocuments(c propgen.Composition) string {
	out := "Aggregate:\n" + c.Aggregate
	for _, m := range c.Modules {
		out += "module " + m.Type + ":\n" + m.Document
	}
	if c.Release != "" {
		out += "Release:\n" + c.Release
	}
	return out
}
