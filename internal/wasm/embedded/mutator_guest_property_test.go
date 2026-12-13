// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build !wasip1 && !light

package embedded_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/plugins/mutatorcore"
	"pgregory.net/rapid"
)

// labelTransformDraws is how many drawn topologies each guest is driven with in
// each of the two properties below: every draw loads the guest afresh, so the
// count is bounded for the check. At twelve per guest and property the two
// properties finish in well under the five minutes a guest test may take.
const labelTransformDraws = 12

// labelTransformCase is one drawn input to a label-transform guest: the
// topology the host would hold, and the settings and definition files the guest
// is attached with.
type labelTransformCase struct {
	topo     *topology.TopologyResult
	sources  []topology.MutatorSource
	settings map[string]any
}

// payload encodes the case in the encoding the socket carries.
func (c labelTransformCase) payload(t *testing.T) []byte {
	t.Helper()
	return mustAssembleInput(t, c.topo, c.sources, c.settings)
}

// drawTopology draws one to eight nodes: ids and label keys and values from
// Key(), a component type, and up to two declared values.
func drawTopology(t *rapid.T) *topology.TopologyResult {
	nodes := types.NewOrderedMap[*topology.TopologyNode]()
	for range rapid.IntRange(1, 8).Draw(t, "nodes") {
		id := propgen.Key().Draw(t, "node id")
		labels := types.NewOrderedMap[string]()
		for range rapid.IntRange(0, 3).Draw(t, "labels") {
			labels.Set(propgen.Key().Draw(t, "label key"), propgen.Key().Draw(t, "label value"))
		}
		values := types.NewOrderedMap[any]()
		for range rapid.IntRange(0, 2).Draw(t, "values") {
			values.Set(propgen.Key().Draw(t, "value key"), rapid.OneOf(
				propgen.Key().AsAny(), rapid.Int64().AsAny(), rapid.Bool().AsAny(),
			).Draw(t, "value"))
		}
		nodes.Set(id, &topology.TopologyNode{
			InstanceID:    id,
			ComponentType: rapid.OneOf(rapid.SampledFrom(taggerComponents), propgen.Key()).Draw(t, "component"),
			Labels:        *labels,
			Values:        *values,
		})
	}
	return &topology.TopologyResult{Nodes: *nodes}
}

// taggerComponents are the Component types the selector tagger's drawn mappings
// name, so a drawn node meets a mapped type as often as an unmapped one.
var taggerComponents = []string{"core/web", "core/db", "core/cache", "x/y"}

// drawLabelInjectorCase draws a rule set of its settings shape: rules matching a
// drawn node's labels or nothing in particular, each setting one to three
// labels. The rules reach the guest as settings, or as a definition file when
// the settings carry none. Neither guest's describe() declares a settings
// schema; the shape is the one the label injector reads, so the draw follows
// that type.
func drawLabelInjectorCase(t *rapid.T) labelTransformCase {
	topo := drawTopology(t)
	ids := topo.Nodes.Keys()
	var cfg mutatorcore.InjectorConfig
	for range rapid.IntRange(0, 3).Draw(t, "rules") {
		rule := mutatorcore.InjectorRule{Match: map[string]string{}, Set: map[string]string{}}
		if rapid.Bool().Draw(t, "match a drawn label") {
			node, _ := topo.Nodes.Get(rapid.SampledFrom(ids).Draw(t, "matched node"))
			for k, v := range node.Labels.All() {
				rule.Match[k] = v
			}
		}
		for range rapid.IntRange(1, 3).Draw(t, "set entries") {
			rule.Set[propgen.Key().Draw(t, "set key")] = propgen.Key().Draw(t, "set value")
		}
		cfg.Rules = append(cfg.Rules, rule)
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("encode rules: %v", err)
	}
	c := labelTransformCase{topo: topo}
	if rapid.Bool().Draw(t, "rules as a definition file") {
		c.sources = []topology.MutatorSource{{Path: "rules.yaml", Content: string(encoded)}}
		return c
	}
	if err := json.Unmarshal(encoded, &c.settings); err != nil {
		t.Fatalf("decode rules as settings: %v", err)
	}
	return c
}

// drawSelectorTaggerCase draws the selector tagger's settings (a default tag)
// and its component-to-tag mapping, which the guest reads from definition
// files: up to two, the later overriding the earlier. A definition file is
// printed as JSON, which the guest's YAML reading accepts.
func drawSelectorTaggerCase(t *rapid.T) labelTransformCase {
	c := labelTransformCase{topo: drawTopology(t)}
	if rapid.Bool().Draw(t, "default tag") {
		c.settings = map[string]any{"default": propgen.Key().Draw(t, "default")}
	}
	for range rapid.IntRange(0, 2).Draw(t, "mapping files") {
		mapping := map[string]string{}
		for _, component := range taggerComponents {
			if rapid.Bool().Draw(t, "map "+component) {
				mapping[component] = propgen.Key().Draw(t, "tag")
			}
		}
		encoded, err := json.Marshal(mapping)
		if err != nil {
			t.Fatalf("encode mapping: %v", err)
		}
		c.sources = append(c.sources, topology.MutatorSource{Path: "tags.yaml", Content: string(encoded)})
	}
	return c
}

// labelTransformGuests are the two embedded guests with the draw of each one's
// input.
var labelTransformGuests = []struct {
	name string
	uri  string
	draw func(*rapid.T) labelTransformCase
}{
	{"label-injector", labelInjectorURI, drawLabelInjectorCase},
	{"selector-tagger", selectorTaggerURI, drawSelectorTaggerCase},
}

// copyTopology returns a copy of topo whose nodes, labels and values share
// nothing with the original, so applying a guest's patches to the copy leaves
// the original as the reference to compare against.
func copyTopology(topo *topology.TopologyResult) *topology.TopologyResult {
	nodes := types.NewOrderedMap[*topology.TopologyNode]()
	for id, node := range topo.Nodes.All() {
		clone := *node
		labels := types.NewOrderedMap[string]()
		for k, v := range node.Labels.All() {
			labels.Set(k, v)
		}
		values := types.NewOrderedMap[any]()
		for k, v := range node.Values.All() {
			values.Set(k, v)
		}
		clone.Labels, clone.Values = *labels, *values
		nodes.Set(id, &clone)
	}
	return &topology.TopologyResult{Nodes: *nodes}
}

// labelAt names one label of one node.
type labelAt struct{ node, key string }

// addedLabels reads the labels the patches add, as /nodes/<id>/labels/<key>
// paths carrying one operation each; a later patch to the same label wins. It
// unescapes a token by RFC 6901 ("~1" to "/", then "~0" to "~"), independently
// of the escape the code under test uses.
func addedLabels(t *rapid.T, mo topology.MutatorOutput) map[labelAt]string {
	added := map[labelAt]string{}
	for i, raw := range mo.Patches {
		var ops []struct {
			Op    string `json:"op"`
			Path  string `json:"path"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(raw, &ops); err != nil {
			t.Fatalf("patch %d is not a JSON Patch document: %v\n%s", i, err, raw)
		}
		for _, op := range ops {
			segments := strings.Split(op.Path, "/")
			if op.Op != "add" || len(segments) != 5 || segments[0] != "" || segments[1] != "nodes" || segments[3] != "labels" {
				t.Fatalf("patch %d is not an add at /nodes/<id>/labels/<key>: %s", i, raw)
			}
			unescape := func(s string) string {
				return strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
			}
			added[labelAt{unescape(segments[2]), unescape(segments[4])}] = op.Value
		}
	}
	return added
}

// TestLabelTransformsChangeOnlyLabels drives each embedded label-transform guest
// over labelTransformDraws drawn topologies and attachments, through the
// payload encoding the socket carries. Its patches must apply to a deep copy of
// the topology without the confinement check rejecting them; afterwards the node
// set, the node order and every node field but its labels equal the original's,
// no label has disappeared, and each label that is new or changed is one a
// patch adds with that value.
func TestLabelTransformsChangeOnlyLabels(t *testing.T) {
	for _, g := range labelTransformGuests {
		t.Run(g.name, func(t *testing.T) {
			propgen.CheckAtMost(t, labelTransformDraws, func(rt *rapid.T) {
				c := g.draw(rt)
				out := runMutatorGuest(t, g.uri, c.payload(t))

				var mo topology.MutatorOutput
				if err := mo.DecodeCBORStrict(out); err != nil {
					rt.Fatalf("decode MutatorOutput: %v", err)
				}
				patched := copyTopology(c.topo)
				if err := topology.ApplyMutatorPatches(patched, mo); err != nil {
					rt.Fatalf("ApplyMutatorPatches rejected the guest's patches: %v", err)
				}

				if got, want := patched.Nodes.Keys(), c.topo.Nodes.Keys(); !reflect.DeepEqual(got, want) {
					rt.Fatalf("node set or order changed: got %q, want %q", got, want)
				}
				added := addedLabels(rt, mo)
				for id, before := range c.topo.Nodes.All() {
					after, _ := patched.Nodes.Get(id)
					beforeLabels, afterLabels := before.Labels, after.Labels
					bare, bareAfter := *before, *after
					bare.Labels, bareAfter.Labels = types.OrderedMap[string]{}, types.OrderedMap[string]{}
					if !reflect.DeepEqual(bare, bareAfter) {
						rt.Fatalf("node %q changed outside its labels:\n before %+v\n  after %+v", id, bare, bareAfter)
					}
					for k, v := range beforeLabels.All() {
						got, ok := afterLabels.Get(k)
						if !ok {
							rt.Fatalf("node %q lost label %q", id, k)
						}
						if got != v && added[labelAt{id, k}] != got {
							rt.Fatalf("node %q label %q changed from %q to %q with no patch adding it", id, k, v, got)
						}
					}
					for k, got := range afterLabels.All() {
						if _, existed := beforeLabels.Get(k); !existed && added[labelAt{id, k}] != got {
							rt.Fatalf("node %q gained label %q = %q with no patch adding it", id, k, got)
						}
					}
				}
			})
		})
	}
}

// TestLabelTransformsAreIdenticalOnFreshInstances sends one drawn payload to each
// guest twice, each call on a loader of its own, over labelTransformDraws drawn
// topologies, and requires the two outputs to be byte-equal.
func TestLabelTransformsAreIdenticalOnFreshInstances(t *testing.T) {
	for _, g := range labelTransformGuests {
		t.Run(g.name, func(t *testing.T) {
			propgen.CheckAtMost(t, labelTransformDraws, func(rt *rapid.T) {
				payload := g.draw(rt).payload(t)
				first := runMutatorGuest(t, g.uri, payload)
				second := runMutatorGuest(t, g.uri, payload)
				if !bytes.Equal(first, second) {
					rt.Fatalf("two fresh instances answered differently:\n first  %x\n second %x", first, second)
				}
			})
		})
	}
}
