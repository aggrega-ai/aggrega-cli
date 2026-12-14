// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/irtest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"pgregory.net/rapid"
)

// entry is one key and its value, as an ordered map holds them.
type entry struct{ key, value string }

// entriesOf reads an ordered map back as its entries, in order.
func entriesOf(m types.OrderedMap[string]) []entry {
	var out []entry
	for k, v := range m.All() {
		out = append(out, entry{k, v})
	}
	return out
}

// spellEntries writes entries with every key and value quoted, so the empty
// string and non-ASCII text read unambiguously in a failure.
func spellEntries(entries []entry) string {
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = fmt.Sprintf("%q: %q", e.key, e.value)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// customMechanism is one custom mechanism of an inject pipe: its name and what
// it delivers.
type customMechanism struct {
	name    string
	entries []entry
}

// pipeView is an inject pipe read back whole and in order: the three core
// mechanisms, each custom mechanism in the order the pipe holds them, and the
// merged view.
type pipeView struct {
	env, file, arg []entry
	custom         []customMechanism
	all            []entry
}

// viewOfPipe reads an inject pipe back whole and in order.
func viewOfPipe(p types.InjectPipe) pipeView {
	v := pipeView{env: entriesOf(p.Env), file: entriesOf(p.File), arg: entriesOf(p.Arg), all: entriesOf(p.All)}
	for name, delivered := range p.Additional.All() {
		v.custom = append(v.custom, customMechanism{name, entriesOf(delivered)})
	}
	return v
}

// String writes the view with every key and value quoted.
func (v pipeView) String() string {
	custom := make([]string, len(v.custom))
	for i, m := range v.custom {
		custom[i] = fmt.Sprintf("%q %s", m.name, spellEntries(m.entries))
	}
	return fmt.Sprintf("env %s, file %s, arg %s, custom [%s], all %s",
		spellEntries(v.env), spellEntries(v.file), spellEntries(v.arg), strings.Join(custom, ", "), spellEntries(v.all))
}

// use is one entry of a consumer's uses projection read back: the key the
// consumer reads it by, its target and socket, and the provides it carries.
type use struct {
	key, target, socket string
	provides            []entry
}

// viewOfUses reads a uses projection back in order.
func viewOfUses(m types.OrderedMap[types.EnrichedEdge]) []use {
	var out []use
	for key, edge := range m.All() {
		out = append(out, use{key, edge.Target, edge.Socket, entriesOf(edge.Provides)})
	}
	return out
}

// spellUses writes a uses projection with every string quoted.
func spellUses(uses []use) string {
	parts := make([]string, len(uses))
	for i, u := range uses {
		parts[i] = fmt.Sprintf("%q -> %q on %q provides %s", u.key, u.target, u.socket, spellEntries(u.provides))
	}
	return "[" + strings.Join(parts, "; ") + "]"
}

// spellCase writes a drawn case's nodes, edges, bags and declarations, so a
// failing draw reads in full.
func spellCase(wc propgen.WiringCase) string {
	var b strings.Builder
	fmt.Fprintf(&b, "nodes %q", wc.Graph.Spec.Nodes.Keys())
	for i, edge := range wc.Graph.Spec.Edges {
		mechanisms := []string{}
		for name, mapping := range edge.Inject.All() {
			mechanisms = append(mechanisms, fmt.Sprintf("%q %s", name, spellEntries(entriesOf(mapping))))
		}
		fmt.Fprintf(&b, "\n    edge %d: %q -> %q on %q as %q, inject [%s]",
			i, edge.Source, edge.Target, edge.Socket, edge.Alias, strings.Join(mechanisms, ", "))
	}
	ids := make([]string, 0, len(wc.Provides))
	for id := range wc.Provides {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		fmt.Fprintf(&b, "\n    bag of %q: %s", id, spellEntries(entriesOf(wc.Provides[id])))
	}
	ids = ids[:0]
	for id := range wc.Declared {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		keys := make([]string, 0, len(wc.Declared[id]))
		for key := range wc.Declared[id] {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		fmt.Fprintf(&b, "\n    declared by %q: %q", id, keys)
	}
	return b.String()
}

// deliveredPipe is the inject pipe the consumer's connections deliver into an
// empty pipe.
func deliveredPipe(consumer string, wc propgen.WiringCase) types.InjectPipe {
	pipe, _ := renderer.BuildInjectPipe(nil)
	renderer.RehydrateInjectFromProvides(&pipe, wc.Graph.Spec.Edges, consumer, wc.Provides, wc.Graph, renderer.RecipeLookup{}, nil)
	return pipe
}

// projectedUses is the consumer's uses projection.
func projectedUses(consumer string, wc propgen.WiringCase) types.OrderedMap[types.EnrichedEdge] {
	return renderer.AssembleEnrichedUses(consumer, wc.Graph, wc.Provides, wc.Declared)
}

// refPipe states what the String Pipe delivers into a consumer's empty inject
// pipe, written from the contract:
//
//   - A connection delivers when the consumer is its source, its inject mapping
//     names a mechanism, and its target's id holds a provides bag. The target
//     need not be a node: the pipe reads the bag the id holds.
//   - An entry of mechanism m mapping local key k to provides key p delivers the
//     bag's value for p under k in m, and nothing where the bag holds no p.
//   - Each mechanism holds its entries in connection order, then mapping order.
//     A connection resolves env, file and arg, then its custom mechanisms in
//     sorted order.
//   - env, file and arg are always present. A custom mechanism is present, empty
//     where nothing resolved, once a delivering connection names it, so the pipe
//     holds custom mechanisms in the order connections first name them.
//   - .all merges arg, env, file, then the custom mechanisms sorted by name: a key
//     keeps the position it first took, and the last mechanism delivering it gives
//     its value.
//
// It is a deliberate near-duplicate of the edge delivery
// (renderer.RehydrateInjectFromProvides). A property comparing the delivery with
// itself would agree whatever the delivery did, so this restatement shares no
// helper with it and disagrees at the first input where the delivery leaves the
// contract.
func refPipe(t *rapid.T, consumer string, wc propgen.WiringCase) pipeView {
	var v pipeView
	customAt := map[string]int{}
	for _, edge := range wc.Graph.Spec.Edges {
		if edge.Source != consumer || edge.Inject.Len() == 0 {
			continue
		}
		bag, published := wc.Provides[edge.Target]
		if !published {
			continue
		}
		var custom []string
		for _, name := range edge.Inject.Keys() {
			if name != "env" && name != "file" && name != "arg" {
				custom = append(custom, name)
			}
		}
		slices.Sort(custom)
		for _, name := range append([]string{"env", "file", "arg"}, custom...) {
			mapping, named := edge.Inject.Get(name)
			if !named {
				continue
			}
			var delivered []entry
			for localKey, providesKey := range mapping.All() {
				if value, ok := bag.Get(providesKey); ok {
					delivered = append(delivered, entry{localKey, value})
				}
			}
			switch name {
			case "env":
				v.env = append(v.env, delivered...)
			case "file":
				v.file = append(v.file, delivered...)
			case "arg":
				v.arg = append(v.arg, delivered...)
			default:
				at, seen := customAt[name]
				if !seen {
					at = len(v.custom)
					customAt[name] = at
					v.custom = append(v.custom, customMechanism{name: name})
				}
				v.custom[at].entries = append(v.custom[at].entries, delivered...)
			}
		}
	}

	mechanisms := []customMechanism{{"env", v.env}, {"file", v.file}, {"arg", v.arg}}
	mechanisms = append(mechanisms, v.custom...)
	for _, m := range mechanisms {
		seen := map[string]bool{}
		for _, e := range m.entries {
			if seen[e.key] {
				t.Fatalf("the drawn case delivers %q twice under %q to %q: the generator broke its own no-collision rule", e.key, m.name, consumer)
			}
			seen[e.key] = true
		}
	}

	sorted := slices.Clone(v.custom)
	slices.SortFunc(sorted, func(a, b customMechanism) int { return strings.Compare(a.name, b.name) })
	at := map[string]int{}
	for _, group := range append([][]entry{v.arg, v.env, v.file}, entriesOfMechanisms(sorted)...) {
		for _, e := range group {
			if i, taken := at[e.key]; taken {
				v.all[i].value = e.value
				continue
			}
			at[e.key] = len(v.all)
			v.all = append(v.all, e)
		}
	}
	return v
}

// entriesOfMechanisms lists what each custom mechanism delivers, in the order
// given.
func entriesOfMechanisms(ms []customMechanism) [][]entry {
	out := make([][]entry, len(ms))
	for i, m := range ms {
		out[i] = m.entries
	}
	return out
}

// refUses states what a consumer's uses projection holds, written from the
// contract: one entry per connection of the consumer whose target is a node, in
// connection order, keyed by its alias or, where it has none, by its target, and
// carrying the target's provides bag narrowed to the keys its Component declares
// in the bag's own order. A target with no declaration read keeps its whole bag,
// and a target with no bag carries none.
//
// It is a deliberate near-duplicate of renderer.AssembleEnrichedUses, kept
// independent of it for the reason refPipe gives.
func refUses(t *rapid.T, consumer string, wc propgen.WiringCase) []use {
	var out []use
	keys := map[string]bool{}
	for _, edge := range wc.Graph.Spec.Edges {
		if edge.Source != consumer {
			continue
		}
		if _, isNode := wc.Graph.Spec.Nodes.Get(edge.Target); !isNode {
			continue
		}
		key := edge.Alias
		if key == "" {
			key = edge.Target
		}
		if keys[key] {
			t.Fatalf("the drawn case connects %q twice under %q: the generator broke its own unique-alias rule", consumer, key)
		}
		keys[key] = true
		provides := entriesOf(wc.Provides[edge.Target])
		if declared, read := wc.Declared[edge.Target]; read {
			provides = slices.DeleteFunc(provides, func(e entry) bool { return !declared[e.key] })
		}
		out = append(out, use{key, edge.Target, edge.Socket, provides})
	}
	return out
}

// TestStringPipeDeliversExactlyTheConnectedValues holds every node's inject
// pipe, delivered from its connections into an empty pipe, to refPipe: an entry
// is present with value v exactly when one of the node's connections maps it to
// a provides key whose value in the target's bag is v, each mechanism keeps
// connection order and then mapping order, and .all merges the mechanisms in
// their fixed order with a key keeping its first position and its last value.
func TestStringPipeDeliversExactlyTheConnectedValues(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		wc := propgen.Wiring().Draw(t, "wiring")
		for _, consumer := range wc.Graph.Spec.Nodes.Keys() {
			got, want := viewOfPipe(deliveredPipe(consumer, wc)), refPipe(t, consumer, wc)
			if got.String() != want.String() {
				t.Fatalf("the pipe of %q holds\n  %s\nits connections deliver\n  %s\nin\n  %s", consumer, got, want, spellCase(wc))
			}
		}
	})
}

// TestStringPipeIgnoresBagsOutsideTheConnections redraws the provides bag and
// the declaration of every id a node does not connect to, and holds the node's
// inject pipe and uses projection unchanged: a published value reaches a
// consumer only through the consumer's own connections. A redrawn bag may be
// dropped, emptied, or hold the very provides keys the drawn mappings reference,
// with values of its own, so a read of any bag but a target's shows.
func TestStringPipeIgnoresBagsOutsideTheConnections(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		wc := propgen.Wiring().Draw(t, "wiring")
		for _, consumer := range wc.Graph.Spec.Nodes.Keys() {
			other := redrawnOutsideTheConnections(t, consumer, wc)
			if a, b := viewOfPipe(deliveredPipe(consumer, wc)).String(), viewOfPipe(deliveredPipe(consumer, other)).String(); a != b {
				t.Fatalf("the pipe of %q moved when only bags it does not connect to changed:\n  before %s\n  after  %s\nin\n  %s\nredrawn as\n  %s", consumer, a, b, spellCase(wc), spellCase(other))
			}
			if a, b := spellUses(viewOfUses(projectedUses(consumer, wc))), spellUses(viewOfUses(projectedUses(consumer, other))); a != b {
				t.Fatalf("the uses of %q moved when only bags it does not connect to changed:\n  before %s\n  after  %s\nin\n  %s\nredrawn as\n  %s", consumer, a, b, spellCase(wc), spellCase(other))
			}
		}
	})
}

// redrawnOutsideTheConnections returns wc with the provides bag and the
// declaration of every id the consumer has no connection to drawn afresh. The
// ids are visited in a fixed order, so a failing case replays from its seed.
func redrawnOutsideTheConnections(t *rapid.T, consumer string, wc propgen.WiringCase) propgen.WiringCase {
	connected := map[string]bool{}
	var referenced, ids []string
	listed := map[string]bool{}
	list := func(id string) {
		if !listed[id] {
			listed[id] = true
			ids = append(ids, id)
		}
	}
	for _, id := range wc.Graph.Spec.Nodes.Keys() {
		list(id)
	}
	for _, edge := range wc.Graph.Spec.Edges {
		list(edge.Target)
		if edge.Source == consumer {
			connected[edge.Target] = true
		}
		for _, mapping := range edge.Inject.All() {
			for _, providesKey := range mapping.All() {
				if !slices.Contains(referenced, providesKey) {
					referenced = append(referenced, providesKey)
				}
			}
		}
	}
	var rest []string
	for id := range wc.Provides {
		rest = append(rest, id)
	}
	for id := range wc.Declared {
		rest = append(rest, id)
	}
	slices.Sort(rest)
	for _, id := range rest {
		list(id)
	}

	keys := propgen.Key()
	if len(referenced) > 0 {
		keys = rapid.OneOf(rapid.SampledFrom(referenced), propgen.Key())
	}
	other := propgen.WiringCase{
		Graph:    wc.Graph,
		Provides: map[string]types.OrderedMap[string]{},
		Declared: map[string]map[string]bool{},
	}
	for _, id := range ids {
		if connected[id] {
			if bag, ok := wc.Provides[id]; ok {
				other.Provides[id] = bag
			}
			if declared, ok := wc.Declared[id]; ok {
				other.Declared[id] = declared
			}
			continue
		}
		switch rapid.IntRange(0, 2).Draw(t, "redrawn bag") {
		case 0:
			// No bag for this id.
		case 1:
			other.Provides[id] = types.OrderedMap[string]{}
		default:
			bag := types.OrderedMap[string]{}
			for _, key := range rapid.SliceOfNDistinct(keys, 0, 6, rapid.ID[string]).Draw(t, "redrawn bag keys") {
				bag.Set(key, rapid.String().Draw(t, "redrawn provides value"))
			}
			other.Provides[id] = bag
		}
		if rapid.Bool().Draw(t, "redrawn declaration read") {
			declared := map[string]bool{}
			for _, key := range rapid.SliceOfNDistinct(keys, 0, 6, rapid.ID[string]).Draw(t, "redrawn declared keys") {
				declared[key] = true
			}
			other.Declared[id] = declared
		}
	}
	return other
}

// TestContextUsesProjectsTheConnectedBagsNarrowed holds every node's uses
// projection to refUses: its keys are the aliases of the node's connections to
// nodes, or their targets where they carry no alias, in connection order, and
// each carries its target's bag narrowed to the declared keys, or whole where no
// declaration was read.
func TestContextUsesProjectsTheConnectedBagsNarrowed(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		wc := propgen.Wiring().Draw(t, "wiring")
		for _, consumer := range wc.Graph.Spec.Nodes.Keys() {
			got, want := spellUses(viewOfUses(projectedUses(consumer, wc))), spellUses(refUses(t, consumer, wc))
			if got != want {
				t.Fatalf("the uses of %q are\n  %s\nits connections project\n  %s\nin\n  %s", consumer, got, want, spellCase(wc))
			}
		}
	})
}

// ordered builds an ordered map from alternating keys and values.
func ordered(pairs ...string) types.OrderedMap[string] {
	m := types.OrderedMap[string]{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m.Set(pairs[i], pairs[i+1])
	}
	return m
}

// injectMapping builds an edge's inject mapping from alternating mechanism
// names and their key maps, in the order given.
func injectMapping(pairs ...any) types.OrderedMap[types.OrderedMap[string]] {
	m := types.OrderedMap[types.OrderedMap[string]]{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m.Set(pairs[i].(string), pairs[i+1].(types.OrderedMap[string]))
	}
	return m
}

// wiringOf builds a case from nodes, edges and bags written out by hand. Each
// edge is held to the IR schema before it is placed in the graph.
func wiringOf(t testing.TB, nodes []string, edges []types.IREdge, provides map[string]types.OrderedMap[string]) propgen.WiringCase {
	held := types.OrderedMap[types.IRNode]{}
	for _, id := range nodes {
		held.Set(id, types.IRNode{})
	}
	return propgen.WiringCase{
		Graph:    &types.IRGraph{APIVersion: types.IRAPIVersion, Kind: types.IRKind, Spec: types.IRSpec{Nodes: held, Edges: irtest.RequireConformingEdges(t, edges...)}},
		Provides: provides,
	}
}

// TestStringPipeKeepsAuthorOrderWhenMechanismsShareAKey fixes one consumer whose
// connections deliver one local key under arg, env and a custom mechanism, and
// another under env and file, with keys that carry "/", "~", "." and non-ASCII
// letters, and an empty provides value. Each mechanism keeps its own value in
// author order; in .all the first key takes arg's position and the custom
// mechanism's value, the second env's position and file's value.
func TestStringPipeKeepsAuthorOrderWhenMechanismsShareAKey(t *testing.T) {
	t.Parallel()
	const shared = "a/b~c.é"
	wc := wiringOf(t, []string{"api", "db", "cache"}, []types.IREdge{
		{
			Source: "api", Target: "db", Socket: "store", Alias: "primary",
			SocketDeclaration: types.SocketDeclarationDeclared,
			Inject: injectMapping(
				"env", ordered(shared, "host", ".x", "port"),
				"arg", ordered("--user", "user", shared, "port"),
			),
		},
		{
			Source: "api", Target: "cache", Socket: "secrets", Alias: "日本",
			SocketDeclaration: types.SocketDeclarationDeclared,
			Inject: injectMapping(
				"vault", ordered(shared, "token"),
				"file", ordered(".x", "cert", "日本.pem", "cert"),
			),
		},
	}, map[string]types.OrderedMap[string]{
		"api":   {},
		"db":    ordered("host", "db.internal", "port", "", "user", "svc"),
		"cache": ordered("token", "t0k", "cert", "/etc/c.pem"),
	})

	got := viewOfPipe(deliveredPipe("api", wc))
	want := pipeView{
		env:    []entry{{shared, "db.internal"}, {".x", ""}},
		file:   []entry{{".x", "/etc/c.pem"}, {"日本.pem", "/etc/c.pem"}},
		arg:    []entry{{"--user", "svc"}, {shared, ""}},
		custom: []customMechanism{{"vault", []entry{{shared, "t0k"}}}},
		all:    []entry{{"--user", "svc"}, {shared, "t0k"}, {".x", "/etc/c.pem"}, {"日本.pem", "/etc/c.pem"}},
	}
	if got.String() != want.String() {
		t.Errorf("the pipe holds\n  %s\nwant\n  %s", got, want)
	}
}

// TestStringPipeKeepsEmptyCustomMechanisms fixes one consumer whose connections
// name three custom mechanisms that resolve nothing: one whose provides key the
// target's bag lacks, one with no entry, and one read from a target whose bag
// is empty. A further connection carries no inject mapping. Each custom
// mechanism is present and empty, in the pipe and in what a template reads,
// while the connection with no mapping adds no mechanism.
func TestStringPipeKeepsEmptyCustomMechanisms(t *testing.T) {
	t.Parallel()
	wc := wiringOf(t, []string{"api", "db", "queue"}, []types.IREdge{
		{
			Source: "api", Target: "db", Socket: "store", Alias: "primary",
			SocketDeclaration: types.SocketDeclarationDeclared,
			Inject: injectMapping(
				"vault", ordered("TOKEN", "token"),
				"ssm", ordered(),
				"env", ordered("HOST", "host"),
			),
		},
		{
			Source: "api", Target: "queue", Socket: "events", Alias: "events",
			SocketDeclaration: types.SocketDeclarationDeclared,
			Inject:            injectMapping("x/kms", ordered("KEY", "key")),
		},
		{
			Source: "api", Target: "db", Socket: "store", Alias: "replica",
			SocketDeclaration: types.SocketDeclarationDeclared,
		},
	}, map[string]types.OrderedMap[string]{
		"api":   {},
		"db":    ordered("host", "db.internal"),
		"queue": {},
	})

	pipe := deliveredPipe("api", wc)
	got := viewOfPipe(pipe)
	want := pipeView{
		env:    []entry{{"HOST", "db.internal"}},
		custom: []customMechanism{{name: "ssm"}, {name: "vault"}, {name: "x/kms"}},
		all:    []entry{{"HOST", "db.internal"}},
	}
	if got.String() != want.String() {
		t.Errorf("the pipe holds\n  %s\nwant\n  %s", got, want)
	}

	template := pipe.TemplateUntaggedKeys()
	for _, name := range []string{"ssm", "vault", "x/kms"} {
		held, ok := template[name]
		if !ok {
			t.Errorf("a template reads no %q mechanism; it reads %v", name, template)
			continue
		}
		if delivered, isMap := held.(types.OrderedMap[string]); !isMap || delivered.Len() != 0 {
			t.Errorf("a template reads %q as %#v, want an empty map", name, held)
		}
	}
	if len(template) != len(want.custom) {
		t.Errorf("a template reads the custom mechanisms %v, want only the ones the connections name", template)
	}
}
