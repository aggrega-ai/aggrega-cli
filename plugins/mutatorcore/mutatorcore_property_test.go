// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mutatorcore_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/plugins/mutatorcore"
	"pgregory.net/rapid"
)

// referenceEscape writes a node id or label key as one RFC 6901 reference
// token: "~" becomes "~0" first, then "/" becomes "~1".
//
// This is a deliberate second statement of the escape. The code under test
// builds its paths with the shared escape, so a property that called that same
// function would agree with it whatever it did; an independent restatement
// disagrees on the first id or key where the two part ways.
func referenceEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

// drawnGraph draws one to eight nodes, each with an id from Key(), a component
// type and up to three labels whose keys and values come from Key().
func drawnGraph(t *rapid.T) abi.OrderedMap[abi.MutatorNode] {
	var nodes abi.OrderedMap[abi.MutatorNode]
	for range rapid.IntRange(1, 8).Draw(t, "nodes") {
		var labels abi.OrderedMap[string]
		for range rapid.IntRange(0, 3).Draw(t, "labels") {
			labels.Set(propgen.Key().Draw(t, "label key"), propgen.Key().Draw(t, "label value"))
		}
		nodes.Set(propgen.Key().Draw(t, "node id"), abi.MutatorNode{
			Component: rapid.SampledFrom([]string{"core/web", "core/db", "core/cache", "x/y"}).Draw(t, "component"),
			Labels:    labels,
		})
	}
	return nodes
}

// requireOnlyLabelAddsAt fails t unless every operation across patches is an
// add of a string value at /nodes/<id>/labels/<key> for an id among ids and a
// key among keys, with each token escaped as RFC 6901 states.
func requireOnlyLabelAddsAt(t *rapid.T, patches []json.RawMessage, ids, keys []string) {
	allowed := map[string]bool{}
	for _, id := range ids {
		for _, key := range keys {
			allowed["/nodes/"+referenceEscape(id)+"/labels/"+referenceEscape(key)] = true
		}
	}
	for i, raw := range patches {
		var ops []struct {
			Op    string `json:"op"`
			Path  string `json:"path"`
			Value any    `json:"value"`
		}
		if err := json.Unmarshal(raw, &ops); err != nil {
			t.Fatalf("patch %d is not a JSON Patch document: %v\n%s", i, err, raw)
		}
		for _, op := range ops {
			if op.Op != "add" {
				t.Fatalf("patch %d: operation %q, want add\n%s", i, op.Op, raw)
			}
			if _, ok := op.Value.(string); !ok {
				t.Fatalf("patch %d: value %v (%T) is not a string\n%s", i, op.Value, op.Value, raw)
			}
			if !allowed[op.Path] {
				t.Fatalf("patch %d: path %q is not /nodes/<id>/labels/<key> for a drawn id and key\n%s", i, op.Path, raw)
			}
		}
	}
}

// TestLabelPatchesAddressOnlyLabels drives both label transforms over drawn
// graphs and settings, and holds every emitted operation to an add of a string
// at /nodes/<escaped id>/labels/<escaped key>. The label injector's keys are
// the keys its drawn rules set; the selector tagger's is the tag label.
func TestLabelPatchesAddressOnlyLabels(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		nodes := drawnGraph(t)
		ids := nodes.Keys()

		var cfg mutatorcore.InjectorConfig
		var setKeys []string
		for range rapid.IntRange(0, 3).Draw(t, "rules") {
			rule := mutatorcore.InjectorRule{Match: map[string]string{}, Set: map[string]string{}}
			if rapid.Bool().Draw(t, "match a drawn label") {
				node, _ := nodes.Get(rapid.SampledFrom(ids).Draw(t, "matched node"))
				for k, v := range node.Labels.All() {
					rule.Match[k] = v
				}
			}
			for range rapid.IntRange(1, 3).Draw(t, "set entries") {
				key := propgen.Key().Draw(t, "set key")
				rule.Set[key] = propgen.Key().Draw(t, "set value")
				setKeys = append(setKeys, key)
			}
			cfg.Rules = append(cfg.Rules, rule)
		}
		settings, err := json.Marshal(cfg)
		if err != nil {
			t.Fatalf("encode injector settings: %v", err)
		}
		injected, err := mutatorcore.LabelInjectorPatches(nodes, settings, nil)
		if err != nil {
			t.Fatalf("LabelInjectorPatches: %v", err)
		}
		requireOnlyLabelAddsAt(t, injected, ids, setKeys)

		mapping := map[string]string{}
		for _, component := range []string{"core/web", "core/db", "core/cache"} {
			if rapid.Bool().Draw(t, "map "+component) {
				mapping[component] = propgen.Key().Draw(t, "tag")
			}
		}
		source, err := json.Marshal(mapping)
		if err != nil {
			t.Fatalf("encode tagger mapping: %v", err)
		}
		tagSettings, err := json.Marshal(mutatorcore.TaggerSettings{Default: propgen.Key().Draw(t, "default tag")})
		if err != nil {
			t.Fatalf("encode tagger settings: %v", err)
		}
		tagged, err := mutatorcore.SelectorTaggerPatches(nodes, tagSettings, []abi.MutatorSource{{Path: "tags.yaml", Content: string(source)}})
		if err != nil {
			t.Fatalf("SelectorTaggerPatches: %v", err)
		}
		requireOnlyLabelAddsAt(t, tagged, ids, []string{mutatorcore.TaggerLabelKey})
	})
}
