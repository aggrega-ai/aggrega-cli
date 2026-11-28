// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cloudimport

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// repeated returns a node db repeating over keys, each instance's Body holding
// its key under index.
func repeated(keys []string) *Node {
	return &Node{ID: "db", Type: "server", Source: "main.json#/resources/db", Repeat: &Repetition{
		Keys: keys,
		Instance: func(key string) *Node {
			return &Node{ID: "db", Type: "server", Body: []Prop{{Name: "index", Value: Literal{JSON: json.RawMessage(strconv.Quote(key))}}}}
		},
	}}
}

func TestExpandLiteralKeys(t *testing.T) {
	g := &Graph{Nodes: []*Node{{ID: "app"}, repeated([]string{"0", "1", "2"})}}
	if diags := Expand(g); len(diags) != 0 {
		t.Fatalf("diagnostics = %+v", diags)
	}
	if got, want := ids(g.Nodes), []string{"app", "db-0", "db-1", "db-2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	for i, n := range g.Nodes[1:] {
		key := strconv.Itoa(i)
		if n.Repeat != nil {
			t.Fatalf("%s still repeats", n.ID)
		}
		if want := []Prop{{Name: "index", Value: Literal{JSON: json.RawMessage(strconv.Quote(key))}}}; !reflect.DeepEqual(n.Body, want) {
			t.Fatalf("%s body = %+v, want the instance of key %s", n.ID, n.Body, key)
		}
	}
}

func TestExpandRewritesDependenciesOnTheRepeatedNode(t *testing.T) {
	g := &Graph{Nodes: []*Node{{ID: "app", DependsOn: []string{"net", "db"}}, repeated([]string{"0", "1"})}}
	Expand(g)
	if got, want := g.Nodes[0].DependsOn, []string{"net", "db-0", "db-1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("app depends on %q, want %q", got, want)
	}
}

func TestExpandComputedWarns(t *testing.T) {
	db := repeated(nil)
	db.Repeat.Instance = func(string) *Node {
		t.Fatal("an instance was drafted for a repetition the source computes")
		return nil
	}
	g := &Graph{Nodes: []*Node{db}}
	diags := Expand(g)
	if len(diags) != 1 || diags[0].Code != string(CodeRepetitionNotExpanded) || diags[0].Severity != aggrega.SeverityWarn {
		t.Fatalf("diagnostics = %+v, want one repetition-not-expanded warning", diags)
	}
	if diags[0].SourceRef != db.Source {
		t.Fatalf("source ref = %q, want %q", diags[0].SourceRef, db.Source)
	}
	if got := ids(g.Nodes); !reflect.DeepEqual(got, []string{"db"}) || g.Nodes[0].Repeat != nil {
		t.Fatalf("nodes = %q, repeat = %+v; want db once, no longer repeating", got, g.Nodes[0].Repeat)
	}
}

func TestExpandZeroInstancesReportsTheResource(t *testing.T) {
	db := repeated([]string{})
	g := &Graph{Nodes: []*Node{{ID: "app"}, db}}
	diags := Expand(g)
	if got := ids(g.Nodes); !reflect.DeepEqual(got, []string{"app"}) {
		t.Fatalf("nodes = %q, want db absent", got)
	}
	if len(diags) != 1 || diags[0].Code != string(CodeResourceNotCarried) || diags[0].Severity != aggrega.SeverityWarn ||
		!strings.Contains(diags[0].Message, "db") || diags[0].SourceRef != db.Source {
		t.Fatalf("diagnostics = %+v, want one resource-not-carried warning naming db", diags)
	}
}

func TestExpandRecordsWhatEachRepeatedNodeDeploys(t *testing.T) {
	gone := repeated([]string{})
	gone.ID = "gone"
	computed := repeated(nil)
	computed.ID = "computed"
	g := &Graph{Nodes: []*Node{{ID: "app"}, computed, repeated([]string{"0", "1"}), gone}}
	Expand(g)
	want := map[string][]string{"db": {"db-0", "db-1"}, "gone": nil}
	if !reflect.DeepEqual(g.Expanded, want) {
		t.Fatalf("expanded = %q, want %q", g.Expanded, want)
	}
	if ids, ok := g.Expanded["gone"]; !ok || ids != nil {
		t.Fatalf("gone is recorded as %q, %v; want recorded as deploying no instance", ids, ok)
	}
}

// TestExpandGivesEachInstanceAnIDNoOtherNodeTakes expands repeated nodes
// whose "<id>-<key>" another node of the graph, or an instance expanded
// before, takes already: the instance takes "<id>-<key>-<n>", the least n
// from 2 no node takes, and the IDs are the same on every run.
func TestExpandGivesEachInstanceAnIDNoOtherNodeTakes(t *testing.T) {
	graph := func() *Graph {
		a, a1 := repeated([]string{"1-2"}), repeated([]string{"2", "3"})
		a.ID, a1.ID = "a", "a-1"
		return &Graph{Nodes: []*Node{a, a1, repeated([]string{"0", "1", "2"}), {ID: "db-2"}, {ID: "db-2-2"}}}
	}
	g := graph()
	diags := Expand(g)
	if len(diags) != 2 || !strings.Contains(diags[0].Message, " as a-1-2-2 ") ||
		!strings.Contains(diags[1].Message, " as db-2-3 ") {
		t.Fatalf("diagnostics = %+v, want one for each instance taking an ID of its own, a-1-2-2 and db-2-3", diags)
	}
	want := []string{"a-1-2", "a-1-2-2", "a-1-3", "db-0", "db-1", "db-2", "db-2-2", "db-2-3"}
	if got := ids(g.Nodes); !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	expanded := map[string][]string{"a": {"a-1-2"}, "a-1": {"a-1-2-2", "a-1-3"}, "db": {"db-0", "db-1", "db-2-3"}}
	if !reflect.DeepEqual(g.Expanded, expanded) {
		t.Fatalf("expanded = %q, want %q", g.Expanded, expanded)
	}
	again := graph()
	if diagsAgain := Expand(again); !reflect.DeepEqual(ids(again.Nodes), want) || !reflect.DeepEqual(diagsAgain, diags) {
		t.Fatalf("a second run gives %q and %+v, want %q and %+v", ids(again.Nodes), diagsAgain, want, diags)
	}
}

// TestExpandWarnsWhereAnInstanceIDIsTaken expands repeated nodes whose
// "<id>-<key>" a node the source declares, an instance expanded before, or a
// node the source writes nowhere it names takes: each instance taking an ID
// of its own is reported once, reference-not-wired, naming the instance and
// the node holding the ID, each by its ID and by where the source writes it
// where it writes it anywhere, since a reference naming the instance by its
// key reads the holder in its place. An instance whose ID no node takes is
// reported nowhere.
func TestExpandWarnsWhereAnInstanceIDIsTaken(t *testing.T) {
	db := repeated([]string{"0", "1", "2"})
	a, a1 := repeated([]string{"1-2"}), repeated([]string{"2"})
	a.ID, a.Source, a1.ID, a1.Source = "a", "main.json#/resources/a", "a-1", "main.json#/resources/a-1"
	q := repeated([]string{"x"})
	q.ID, q.Source = "q", "main.json#/resources/q"
	g := &Graph{Nodes: []*Node{a, a1, db, {ID: "db-2", Source: "main.json#/resources/other"}, q, {ID: "q-x"}}}
	diags := Expand(g)
	if got, want := ids(g.Nodes), []string{"a-1-2", "a-1-2-2", "db-0", "db-1", "db-2", "db-2-2", "q-x", "q-x-2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	rows := []struct {
		instance, source string
		names            []string
	}{
		{"a-1-2-2", a1.Source, []string{"of a-1 ", "would be a-1-2 ", " as a-1-2-2 (main.json#/resources/a-1)",
			"a-1-2 (main.json#/resources/a), an instance of a,", "reads a-1-2 in its place"}},
		{"db-2-2", db.Source, []string{"of db ", "would be db-2 ", " as db-2-2 (main.json#/resources/db)",
			"db-2 (main.json#/resources/other) takes", "reads db-2 in its place"}},
		{"q-x-2", q.Source, []string{"of q ", "would be q-x ", " as q-x-2 (main.json#/resources/q)",
			"since q-x takes", "reads q-x in its place"}},
	}
	if len(diags) != len(rows) {
		t.Fatalf("diagnostics = %+v, want one for each of the %d instances taking an ID of its own", diags, len(rows))
	}
	for i, row := range rows {
		d := diags[i]
		if d.Code != string(CodeReferenceNotWired) || d.Severity != aggrega.SeverityWarn || d.SourceRef != row.source {
			t.Errorf("%s: diagnostic = %+v, want a reference-not-wired warning at %s", row.instance, d, row.source)
		}
		for _, name := range row.names {
			if !strings.Contains(d.Message, name) {
				t.Errorf("%s: message %q does not hold %q", row.instance, d.Message, name)
			}
		}
	}
	if strings.Contains(diags[2].Message, "q-x (") {
		t.Errorf("message %q names where the source writes q-x, which it writes nowhere it names", diags[2].Message)
	}
}
