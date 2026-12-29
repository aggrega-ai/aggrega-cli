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

	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/diffcapture"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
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

// The generated wiring test draws at least generatedWiringCases cases; the
// generated compositions test draws from each of its generators until at least
// generatedCompositionCases compositions reached the graph; and the generated
// cascades test draws until at least generatedCascadeCases cases reached the
// attachment cascade.
const (
	generatedWiringCases      = 200
	generatedCompositionCases = 100
	generatedCascadeCases     = 100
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

// buildEnd is how the build a record comes from ended: whether it finished, and
// the short code it halted with.
type buildEnd struct {
	finished bool
	code     string
}

// buildEndOf is how a build returning err ended.
func buildEndOf(err error) buildEnd {
	if err == nil {
		return buildEnd{finished: true}
	}
	code, _ := cerrors.ShortCodeOf(err)
	return buildEnd{code: code}
}

// modelHaltCodes are the short codes of the halts the model computes, read off
// their conditions: those flattening meets, the identity collision asked once
// it returns, and the type clash the attachment cascade meets.
func modelHaltCodes() []string {
	halts := []error{
		topology.ErrInvalidActive(), topology.ErrMaxDepth(), topology.ErrSubAggregateLoad(),
		topology.ErrSubAggregateNameCollision(), topology.ErrReexportCycle(),
		topology.ErrSubsystemComponentIdentityCollision(), ir.ErrFeatureTypeMismatch(),
	}
	codes := make([]string, 0, len(halts))
	for _, halt := range halts {
		code, _ := cerrors.ShortCodeOf(halt)
		codes = append(codes, code)
	}
	return codes
}

// cascadeHaltCode is the short code of the type clash, the one halt the
// attachment cascade meets.
func cascadeHaltCode() string {
	code, _ := cerrors.ShortCodeOf(ir.ErrFeatureTypeMismatch())
	return code
}

// modelSection is one section of the model's answer and the section of a record
// it answers.
type modelSection struct {
	name string
	// fromRecord returns the compiler's own value of the section, from the record
	// and how its build ended, and whether there is one.
	fromRecord func(rec diffcapture.Record, end buildEnd) (any, bool)
	// project reduces a value of the section, from either side, to the part the
	// comparison holds the two to; nil holds them to the whole value.
	project func(any) any
}

// modelSections are the sections the model answers, each with the section of
// the record the compiler computed it in.
var modelSections = []modelSection{
	{
		// The composition flattening returned, against the one the model's
		// flattening builds from the documents the build read.
		name: "composition",
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
			if rec.Composition == nil || rec.Composition.Flattened == nil {
				return nil, false
			}
			return *rec.Composition.Flattened, true
		},
	},
	{
		// The connection entries the edge pass read, against the ones the model
		// derives whole from the documents and the Release.
		name: "connections",
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
			if rec.Connections == nil {
				return nil, false
			}
			return *rec.Connections, true
		},
	},
	{
		// Each component's attachment cascade as the build ran it, against the
		// model's cascade from the documents, the Release, the side table and
		// the declared defaults.
		name: "cascade",
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
			if rec.Cascade == nil {
				return nil, false
			}
			return *rec.Cascade, true
		},
	},
	{
		// How the build ended, against the model's verdict over the documents
		// flattening read and the cascade's inputs: "clean" for a build that
		// finished, and the halt by its short code for a build halting with one
		// the model computes. A build halting with any other code holds no
		// verdict the model answers, and a record without the documents holds
		// no input the model's verdict reads.
		name: "verdict",
		fromRecord: func(rec diffcapture.Record, end buildEnd) (any, bool) {
			switch {
			case rec.Composition == nil:
				return nil, false
			case end.finished:
				return "clean", true
			case slices.Contains(modelHaltCodes(), end.code):
				return map[string]any{"halt": end.code}, true
			}
			return nil, false
		},
	},
	{
		// The node identities the graph holds, against the ones the model keeps
		// of the components flattening met.
		name: "nodes",
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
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
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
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
		// alone does not say, so the edges are held to the coordinates that
		// identify a connection.
		name: "irEdges",
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
			if rec.IREdges == nil {
				return nil, false
			}
			return *rec.IREdges, true
		},
		project: edgeCoordinates,
	},
	{
		name: "pipes",
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
			if rec.Pipes == nil {
				return nil, false
			}
			return *rec.Pipes, true
		},
	},
	{
		name: "uses",
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
			if rec.Uses == nil {
				return nil, false
			}
			return *rec.Uses, true
		},
	},
	{
		name: "stamp",
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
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
		fromRecord: func(rec diffcapture.Record, _ buildEnd) (any, bool) {
			if rec.Outputs == nil || rec.Outputs.Paths == nil || rec.Outputs.BeforeLink == nil || rec.Outputs.Universe == nil {
				return nil, false
			}
			return map[string]any{"unproduced": []any{}, "foreign": []any{}, "linkChangedPaths": false}, true
		},
	},
}

// edgeCoordinates reduces a list of edges to the coordinates that identify each
// connection: source, target, the exported component it reaches where it reaches
// one, socket, alias, the attachment that drew it and whether a Release entry
// created it.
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
		for _, name := range []string{"source", "target", "exportedComponent", "socket", "alias", "originFeatureInstance", "originRelease"} {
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

// compareAnswer compares each section check names between the record, read
// beside how its build ended, and the model's answer, failing t at the first
// difference of each, and returns the names of the sections it compared.
func compareAnswer(t *testing.T, label string, rec diffcapture.Record, end buildEnd, answer map[string]json.RawMessage, check sectionCheck) []string {
	t.Helper()
	var compared []string
	for _, section := range modelSections {
		required := slices.Contains(check.required, section.name)
		if !required && !slices.Contains(check.optional, section.name) {
			continue
		}
		goValue, inRecord := section.fromRecord(rec, end)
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
// A build that finishes reached every section, and each must be on both sides;
// its verdict is "clean". A build that halts contributes the sections it
// reached before halting, and the test logs which; its output verdict is not
// compared, since a halted build makes no claim about the files it would have
// written. The sections a halting build reached are:
//
//   - the composition, where flattening returned one;
//   - the connection entries, where the record holds them and every input the
//     model derives them from: the documents, the Release, the side table, the
//     declared defaults and the cascade;
//   - the cascade, where the record holds an entry for every component the
//     build placed, or the cascade itself halted: the model runs the cascade
//     over every component up to the first whose cascade halts, and a component
//     another halt kept the build from reaching has no entry;
//   - the nodes, the edges and the graph's edges, where the record holds them;
//   - a section the model answers per node from that node's own inputs, where
//     the record holds it for every node of the graph.
//
// A halting build's verdict is compared where it halts with a code the model
// computes, and is required then: flattening's halts, the identity collision
// asked once flattening returns, and the cascade's type clash. A build halting
// with any other code makes no claim the model's verdict answers, and the test
// logs that its verdict is not compared.
func TestDifferentialModelAgreesOverTheCorpus(t *testing.T) {
	exe := modelExecutable(t)
	rows := differentialCorpus(t)
	hub, ok := corpusHubCatalogDir(t)
	if !ok {
		t.Skip("aggrega-hub is not checked out beside this repository, and every row builds against its catalog")
	}

	type built struct {
		row corpusRow
		end buildEnd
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
		builds = append(builds, built{row: row, end: buildEnd{finished: row.Exit == 0, code: strings.ReplaceAll(row.Code, corpusNoCode, "")}})
	}
	if ran == 0 {
		t.Skip("no repository the manifest names is checked out beside this one")
	}
	if len(records) == 0 {
		t.Fatal("no row built to the outcome its manifest row records, so there is nothing to compare")
	}

	answers := modelAnswers(t, exe, records)
	all := []string{"composition", "connections", "cascade", "verdict", "nodes", "edges", "irEdges", "pipes", "uses", "stamp", "outputs"}
	sections := 0
	for i, rec := range records {
		label := "row " + builds[i].row.key()
		end := builds[i].end
		check := sectionCheck{required: all}
		if !end.finished {
			check = sectionCheck{optional: reachedSections(rec, end)}
			verdict := "its verdict is not compared, since the model computes no such halt"
			if _, held := verdictSection().fromRecord(rec, end); held {
				check.required = []string{"verdict"}
				verdict = "its verdict is compared"
			}
			t.Logf("%s halts with %s; compared over the sections it reached: %q; %s", label, builds[i].row.Code, check.optional, verdict)
		}
		sections += len(compareAnswer(t, label, rec, end, answers[i], check))
	}
	logComparison(t, len(records), sections)
}

// verdictSection is the section comparing how a build ended with the model's
// verdict.
func verdictSection() modelSection {
	at := slices.IndexFunc(modelSections, func(s modelSection) bool { return s.name == "verdict" })
	return modelSections[at]
}

// reachedSections names the sections a halting build's record holds whole: a
// section written once a build reaches it, a section the model derives from
// inputs the record holds, the cascade where it covers every component the
// build placed or itself halted, and a section the model answers for every
// node of the graph where the record holds it for every node.
func reachedSections(rec diffcapture.Record, end buildEnd) []string {
	var out []string
	if rec.Composition != nil && rec.Composition.Flattened != nil {
		out = append(out, "composition")
	}
	if rec.Connections != nil && rec.Composition != nil && rec.Release != nil && rec.SideTable != nil &&
		rec.Defaults != nil && rec.Cascade != nil {
		out = append(out, "connections")
	}
	if cascadeWhole(rec, end) {
		out = append(out, "cascade")
	}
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

// cascadeWhole is whether a record's cascade is the one the model computes in
// full: the build ran it for every component it placed, or it halted inside
// the cascade, where the model's cascade halts too.
func cascadeWhole(rec diffcapture.Record, end buildEnd) bool {
	if rec.Cascade == nil || rec.Placement == nil {
		return false
	}
	if !end.finished && end.code == cascadeHaltCode() {
		return true
	}
	for _, placed := range *rec.Placement {
		if _, ok := rec.Cascade.Get(placed.Key); !ok {
			return false
		}
	}
	return true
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
		sections += len(compareAnswer(t, rec.ID, rec, buildEnd{}, answers[i], sectionCheck{required: []string{"pipes", "uses"}}))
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
	return graphRecord(rt, c, nil, resolver.CatalogLookup{Component: propgen.CompositionCatalog()})
}

// graphRecord builds a composition's documents through the graph entry with a
// capture sink, reading the Manifest given, which may be nil, and the
// Components and Features lookup serves, and returns what it recorded and the
// error the graph build ended with.
func graphRecord(rt rapid.TB, c propgen.Composition, manifest *types.Manifest, lookup resolver.CatalogLookup) (diffcapture.Record, error) {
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
			Manifest:          manifest,
			AggregateRawBytes: []byte(c.Aggregate),
			AggregatePath:     "aggregate.yaml",
			ReleasePath:       "release.yaml",
			WorkspaceConfig:   &workspaceconfig.Config{},
			PluginPins:        pluginpath.NoPins(),
		},
		lookup,
		renderer.RecipeLookup{},
		loader,
		func(gs *pipeline.GraphScope) error {
			diffcapture.Graph(ctx, gs.IRGraph)
			return nil
		})
	return sink.Record(), err
}

// TestDifferentialModelAgreesOverGeneratedCompositions draws compositions from
// Compositions and from NestedCompositions, builds each through the graph
// entry with a capture sink, and holds the model's answer to each to what the
// build computed.
//
// A drawn composition covers more than a build accepts, so the graph entry
// refuses most of them. A composition the resolution refuses before flattening
// contributes no record. One that halts inside flattening contributes its
// verdict, which the model computes from the documents flattening read. One
// flattening returned and the composition then refused before drawing its
// edges contributes no record either. One the rules over the composition
// refuse after it drew its edges contributes the composition and those edges,
// which the record holds whatever the rules then decide, and its verdict where
// the rule refusing it is one the model computes. Draws from each generator
// continue until at least generatedCompositionCases compositions reached the
// graph, and each of those contributes its nodes, its graph edges, its
// connection entries, its cascade and its verdict as well.
func TestDifferentialModelAgreesOverGeneratedCompositions(t *testing.T) {
	exe := modelExecutable(t)
	// A bound on the draws, so a generator that stops producing compositions the
	// graph entry accepts fails here rather than drawing until the test's timeout.
	const maxDraws = 100 * generatedCompositionCases
	type kept struct {
		documents    propgen.Composition
		end          buildEnd
		flattened    bool
		reachedGraph bool
	}
	var records []diffcapture.Record
	var builds []kept
	for _, source := range []struct {
		name      string
		generator *rapid.Generator[propgen.Composition]
	}{
		{"Compositions", propgen.Compositions()},
		{"NestedCompositions", propgen.NestedCompositions()},
	} {
		draws, refused, halted, graphs, before := 0, 0, 0, 0, len(records)
		for graphs < generatedCompositionCases && !t.Failed() {
			if draws >= maxDraws {
				t.Fatalf("%s: %d compositions drawn and %d reached the graph; want %d", source.name, draws, graphs, generatedCompositionCases)
			}
			rapid.Check(t, func(rt *rapid.T) {
				c := source.generator.Draw(rt, "composition")
				rec, err := compositionRecord(rt, c)
				draws++
				end := buildEndOf(err)
				graph := rec.Nodes != nil && rec.Nodes.IR != nil
				flattened := rec.Composition != nil && rec.Composition.Flattened != nil
				inFlattening := rec.Composition != nil && !flattened
				switch {
				case err == nil && !graph:
					rt.Fatalf("the graph entry accepted the composition and recorded no graph\n%s", compositionDocuments(c))
				case inFlattening && !slices.Contains(modelHaltCodes(), end.code):
					rt.Fatalf("the composition halted inside flattening with %q, a halt the model does not compute: %v\n%s", end.code, err, compositionDocuments(c))
				case inFlattening:
					halted++
				case rec.TopologyEdges == nil:
					refused++
					return
				}
				rec.ID = fmt.Sprintf("%s case %d", source.name, len(records))
				records = append(records, rec)
				builds = append(builds, kept{documents: c, end: end, flattened: flattened, reachedGraph: graph})
				if graph {
					graphs++
				}
			})
		}
		t.Logf("%s: %d compositions drawn: %d refused before their edges were drawn, %d halted inside flattening, %d refused after their edges were drawn, %d reached the graph",
			source.name, draws, refused, halted, len(records)-before-halted-graphs, graphs)
	}
	if t.Failed() {
		return
	}
	answers := modelAnswers(t, exe, records)
	sections := 0
	verdicts := map[string]int{}
	for i, rec := range records {
		b := builds[i]
		var check sectionCheck
		if b.flattened {
			check.required = []string{"composition", "edges"}
		}
		if b.reachedGraph {
			check.required = append(check.required, "nodes", "irEdges", "connections", "cascade")
		}
		if v, held := verdictSection().fromRecord(rec, b.end); held {
			check.required = append(check.required, "verdict")
			verdicts[showJSON(v)]++
		}
		before := t.Failed()
		sections += len(compareAnswer(t, rec.ID, rec, b.end, answers[i], check))
		if !before && t.Failed() {
			t.Logf("%s:\n%s", rec.ID, compositionDocuments(b.documents))
		}
	}
	t.Logf("verdicts compared: %v", verdicts)
	logComparison(t, len(records), sections)
}

// exportedTargetTypes are the Components a composition of exportedTarget names:
// a suite exporting a component that lists the keys its connections read, one with
// an empty list and one with no list, a store exporting nothing, and the consumer.
var exportedTargetTypes = map[string]string{
	"core/suite:1.0.0": `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/suite
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "stateful-server"
spec:
  exportedComponents:
    api:
      provides: [host]
    console:
      provides: []
    web: {}
  schema:
    provides:
      host: { type: string }
`,
	"core/store:1.0.0": `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/store
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "stateful-server"
spec:
  schema: {}
`,
	"core/consumer:1.0.0": `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/consumer
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "server"
spec:
  usesSchema:
    databases:
      selector: "component.aggrega.ai/type=stateful-server"
`,
}

// targetWriter is where the one connection of an exportedTarget is written.
type targetWriter int

const (
	// inRoot writes it in the root Aggregate, on the component `app`.
	inRoot targetWriter = iota
	// inModule writes it in the document of the module `dify`, on its component
	// `user`.
	inModule
	// inRelease writes it in the Release, on the module's component `dify.user`.
	inRelease
)

// String says where the connection is written, for a row's name.
func (w targetWriter) String() string {
	return [...]string{inRoot: "the root Aggregate", inModule: "the module's document", inRelease: "the Release"}[w]
}

// exportedTarget is the composition whose one connection is written with target,
// in the document writer says. It holds the suites `dify` and `own`, a removed one
// `off`, a store `db`, and these modules, `dify` and `own` each bearing the name of
// a suite beside it:
//
//   - `m` holds a suite `dify` and a removed one of its own. It publishes the
//     first whole, one component it exports and a name it does not export, and the
//     second whole. A module `dify` inside it publishes the name `api`, which
//     nothing in that module has, and `m` publishes the alias again.
//   - `dify` publishes a store under the name of a component the suite `dify`
//     exports, and the name `api`, which nothing in it has.
//   - `own` publishes that name under itself, and a component its suite `x`
//     exports under the name it is written with.
func exportedTarget(target string, writer targetWriter) propgen.Composition {
	const head = "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\nmetadata:\n  name: %s\n  version: \"1.0.0\"\nspec:\n"
	// uses is the dependency block holding the connection, where in is the
	// document that writes it, and an empty one elsewhere.
	uses := func(in targetWriter) string {
		if in != writer {
			return "uses: {}"
		}
		return "uses: { databases: { main: { target: " + target + " } } }"
	}
	return propgen.Composition{
		Aggregate: fmt.Sprintf(head, "exported-target") + `  aggregates:
    m:
      type: suite-module:1.0.0
    dify:
      type: store-module:1.0.0
    own:
      type: own-module:1.0.0
  components:
    dify:
      type: core/suite:1.0.0
    own:
      type: core/suite:1.0.0
    off:
      type: core/suite:1.0.0
      active: false
    db:
      type: core/store:1.0.0
    app:
      type: core/consumer:1.0.0
      ` + uses(inRoot) + "\n",
		Release: `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: exported-target
  environment: local
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    cluster:
      directory: ./dist/cluster
      components:
        dify: {}
        own: {}
        db: {}
        app: {}
        m.dify: {}
        m.dify.store: {}
        dify.store: {}
        own.x: {}
        dify.user:
          ` + uses(inRelease) + "\n",
		Modules: []propgen.Module{
			{Type: "suite-module:1.0.0", Document: fmt.Sprintf(head, "suite-module") + `  aggregates:
    dify:
      type: inner-module:1.0.0
  components:
    dify:
      type: core/suite:1.0.0
    off:
      type: core/suite:1.0.0
      active: false
  exportedComponents:
    suite: dify
    front: dify.api
    wrong: dify.apii
    gone: off
    relay: dify.leak
`},
			{Type: "store-module:1.0.0", Document: fmt.Sprintf(head, "store-module") + `  components:
    store:
      type: core/store:1.0.0
    user:
      type: core/consumer:1.0.0
      ` + uses(inModule) + `
  exportedComponents:
    web: store
    leak: api
`},
			{Type: "inner-module:1.0.0", Document: fmt.Sprintf(head, "inner-module") + `  components:
    store:
      type: core/store:1.0.0
  exportedComponents:
    leak: api
`},
			{Type: "own-module:1.0.0", Document: fmt.Sprintf(head, "own-module") + `  components:
    x:
      type: core/suite:1.0.0
  exportedComponents:
    api: api
    x.api: x.api
`},
		},
	}
}

// TestDifferentialModelAgreesOverExportedComponents enumerates what the target of
// a connection can name, and the document that writes it, against what the
// connection reaches: a whole component, a component another one exports, either of
// them through a module's alias, or neither. It builds each through the graph entry
// with a capture sink and holds the model's own resolution of the target to the
// compiler's.
//
// A target the rules over the composition refuse is refused after the edges are
// drawn, so its row compares the composition and the edges, which hold what the
// refused target was taken for; a row that reaches the graph compares every
// section the graph entry computes.
func TestDifferentialModelAgreesOverExportedComponents(t *testing.T) {
	exe := modelExecutable(t)
	components := map[string]types.Component{}
	for ref, document := range exportedTargetTypes {
		var component types.Component
		if err := yaml.Unmarshal([]byte(document), &component); err != nil {
			t.Fatalf("component %s: %v", ref, err)
		}
		components[ref] = component
	}
	lookup := resolver.CatalogLookup{Component: func(ref string) (types.Component, bool) {
		component, held := components[ref]
		return component, held
	}}

	rows := []struct {
		target string
		writer targetWriter
		// node and exported are what the connection is recorded as reaching.
		node, exported string
		// refused is the condition the build halts on, nil for a target it accepts.
		refused error
	}{
		{target: "dify", node: "dify"},
		{target: "dify.api", node: "dify", exported: "api"},
		{target: "dify.console", node: "dify", exported: "console"},
		{target: "m.suite", node: "m.dify"},
		{target: "m.suite.console", node: "m.dify", exported: "console"},
		{target: "m.front", node: "m.dify", exported: "api"},
		// The module's alias, not the component of that name the suite exports.
		{target: "dify.web", node: "dify.store"},
		{target: "m.suite.web", node: "m.dify", exported: "web"},
		// The module's component is the root's to name in the Release.
		{target: "dify.api", writer: inRelease, node: "dify", exported: "api"},
		{target: "own.x.api", node: "own.x", exported: "api"},

		{target: "dify.apii", node: "dify.apii", refused: topology.ErrUsesTargetNotExported()},
		{target: "db.api", node: "db.api", refused: topology.ErrUsesTargetNotExported()},
		{target: "m.wrong", node: "m.dify.apii", refused: topology.ErrUsesTargetNotExported()},
		{target: "m.dify.api", node: "m.dify", exported: "api", refused: topology.ErrUsesTargetNotExported()},
		{target: "nope.api", node: "nope.api", refused: topology.ErrDanglingUsesTarget()},
		{target: "dify.api.host", node: "dify.api.host", refused: topology.ErrDanglingUsesTarget()},
		{target: "m.front.api", node: "m.front.api", refused: topology.ErrDanglingUsesTarget()},
		{target: "off.api", node: "off.api", refused: topology.ErrUsesPrunedComponent()},
		{target: "m.gone", node: "m.off", refused: topology.ErrUsesPrunedComponent()},
		{target: "m.gone.api", node: "m.gone.api", refused: topology.ErrUsesPrunedComponent()},

		// The name `api`, written in the document of a module that bears the name of
		// a suite beside it: by a component of the module, and by an alias the module
		// publishes, once, again from the module around it, and under itself. It is a
		// name of the module, which has none, and never what the suite exports.
		{target: "api", writer: inModule, node: "dify.api", refused: topology.ErrDanglingUsesTarget()},
		{target: "dify.leak", node: "dify.api", refused: topology.ErrDanglingUsesTarget()},
		{target: "m.relay", node: "m.dify.api", refused: topology.ErrDanglingUsesTarget()},
		{target: "own.api", node: "own.api", refused: topology.ErrDanglingUsesTarget()},
	}
	records := make([]diffcapture.Record, len(rows))
	ends := make([]buildEnd, len(rows))
	for i, row := range rows {
		name := fmt.Sprintf("target %s in %s", row.target, row.writer)
		rec, err := graphRecord(t, exportedTarget(row.target, row.writer), nil, lookup)
		ends[i] = buildEndOf(err)
		want := buildEnd{finished: true}
		if row.refused != nil {
			want = buildEndOf(row.refused)
		}
		if ends[i] != want {
			t.Errorf("%s: the build ended with %+v; want %+v: %v", name, ends[i], want, err)
		}
		if rec.TopologyEdges == nil || len(*rec.TopologyEdges) != 1 {
			t.Fatalf("%s: the record holds the edges %v; want one", name, rec.TopologyEdges)
		}
		if e := (*rec.TopologyEdges)[0]; e.Target != row.node || e.ExportedComponent != row.exported {
			t.Errorf("%s: the connection reaches %q, exported component %q; want %q, %q",
				name, e.Target, e.ExportedComponent, row.node, row.exported)
		}
		rec.ID = name
		records[i] = rec
	}
	answers := modelAnswers(t, exe, records)
	sections := 0
	for i, rec := range records {
		check := sectionCheck{required: []string{"composition", "edges"}}
		if ends[i].finished {
			check.required = append(check.required, "nodes", "irEdges", "connections", "cascade", "verdict")
		}
		sections += len(compareAnswer(t, rec.ID, rec, ends[i], answers[i], check))
	}
	logComparison(t, len(records), sections)
}

// cascadeLookup serves the Components and Features a Cascades case names.
func cascadeLookup() resolver.CatalogLookup {
	return resolver.CatalogLookup{Component: propgen.CompositionCatalog(), Feature: propgen.CascadeFeatures()}
}

// TestDifferentialModelAgreesOverGeneratedCascades draws attachment cascades,
// builds each case's documents, its Manifest and a catalog serving its
// Components and its Features with their declared defaults through the graph
// entry with a capture sink, and holds the model's answer to each to the
// composition and the cascade the build computed.
//
// A case the resolution or the rules over the composition refuse before the
// cascade runs contributes no record. A case whose cascade meets a type clash
// halts there, and is compared on its verdict as well, over the components
// before the one that halted. A case refused after the cascade, by the rules
// over the merged attachments or the finished graph, contributes its cascade
// for every component, and its verdict is not compared, since the model
// computes no such halt. Draws continue until at least generatedCascadeCases
// cases reached the cascade.
func TestDifferentialModelAgreesOverGeneratedCascades(t *testing.T) {
	exe := modelExecutable(t)
	const maxDraws = 100 * generatedCascadeCases
	var records []diffcapture.Record
	var ends []buildEnd
	var cases []propgen.AttachmentCase
	draws, refused := 0, 0
	for len(records) < generatedCascadeCases && !t.Failed() {
		if draws >= maxDraws {
			t.Fatalf("%d cases drawn and %d reached the cascade; want %d", draws, len(records), generatedCascadeCases)
		}
		rapid.Check(t, func(rt *rapid.T) {
			a := propgen.Cascades().Draw(rt, "cascade")
			rec, err := graphRecord(rt, a.Composition, propgen.MustManifest(rt, a.Manifest), cascadeLookup())
			draws++
			end := buildEndOf(err)
			if !cascadeWhole(rec, end) {
				refused++
				return
			}
			rec.ID = fmt.Sprintf("cascade case %d", len(records))
			records = append(records, rec)
			ends = append(ends, end)
			cases = append(cases, a)
		})
	}
	if t.Failed() {
		return
	}
	answers := modelAnswers(t, exe, records)
	sections := 0
	outcomes := map[string]int{}
	for i, rec := range records {
		check := sectionCheck{required: []string{"composition", "cascade"}}
		outcome := "finished"
		if !ends[i].finished {
			outcome = "halted " + ends[i].code
		}
		if _, held := verdictSection().fromRecord(rec, ends[i]); held {
			check.required = append(check.required, "verdict")
		}
		outcomes[outcome]++
		before := t.Failed()
		sections += len(compareAnswer(t, rec.ID, rec, ends[i], answers[i], check))
		if !before && t.Failed() {
			t.Logf("%s:\n%sManifest:\n%s", rec.ID, compositionDocuments(cases[i].Composition), cases[i].Manifest)
		}
	}
	t.Logf("%d cases drawn: %d refused before the cascade ran for every component; of the rest: %v", draws, refused, outcomes)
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
