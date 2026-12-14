// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/irtest"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"go.yaml.in/yaml/v3"
)

// TestEveryCoreInjectMechanismIsHandledByEachSite walks the declared core
// mechanism set and drives each site that reads it with a block dictating that
// one mechanism, so a name added to the declaration and missed by a site fails
// here.
func TestEveryCoreInjectMechanismIsHandledByEachSite(t *testing.T) {
	core := resolver.CoreInjectMechanismNames()
	if len(core) == 0 {
		t.Fatal("the core inject mechanism declaration is empty")
	}
	for _, name := range core {
		t.Run(name, func(t *testing.T) {
			// Edge and attachment delivery: a mapping naming it yields it as a
			// core mechanism, never as a custom one.
			var keys types.OrderedMap[string]
			keys.Set("k", "v")
			var mapping types.OrderedMap[types.OrderedMap[string]]
			mapping.Set(name, keys)
			var yielded []string
			for mech := range deliveryMappingMechanisms(mapping) {
				yielded = append(yielded, mech)
			}
			if !slices.Equal(yielded, []string{name}) {
				t.Fatalf("deliveryMappingMechanisms yielded %v, want [%s]", yielded, name)
			}
			if custom := customInjectMechanisms(mapping); len(custom) != 0 {
				t.Fatalf("customInjectMechanisms counted core mechanism %q as custom: %v", name, custom)
			}

			// Resolve keys: the pipe's own field takes the write, Additional stays empty.
			var pipe types.InjectPipe
			dest, keep := injectPipeMechanism(&pipe, name)
			dest.Set("k", "v")
			keep()
			if pipe.Additional.Len() != 0 {
				t.Fatalf("injectPipeMechanism stored core mechanism %q in Additional", name)
			}

			// Attachment delivery record: the pipe's write is reported under the name.
			var got []string
			for _, d := range pipeDeliveries(pipe) {
				got = append(got, d.Mechanism+"/"+d.DeliveryKey)
			}
			if !slices.Equal(got, []string{name + "/k"}) {
				t.Fatalf("pipeDeliveries reported %v, want [%s/k]", got, name)
			}

			// Self-inject: a block dictating only this mechanism yields it.
			block := &types.InjectBlock{}
			payload := []any{map[string]any{"in": "k", "value": "v"}}
			switch name {
			case "env":
				block.Env = payload
			case "file":
				block.File = payload
			case "arg":
				block.Arg = payload
			default:
				t.Fatalf("test has no block field for core mechanism %q: extend it with the declaration", name)
			}
			var self []string
			for mech := range selfInjectMechanisms(block) {
				self = append(self, mech)
			}
			if !slices.Equal(self, []string{name}) {
				t.Fatalf("selfInjectMechanisms yielded %v, want [%s]", self, name)
			}

			// Authored decoding: a block and a pipe that name only this
			// mechanism, read from YAML and from JSON, fill the typed field
			// and leave Additional empty.
			blockPayload := func(b *types.InjectBlock) any {
				switch name {
				case "env":
					return b.Env
				case "file":
					return b.File
				case "arg":
					return b.Arg
				}
				t.Fatalf("test has no block field for core mechanism %q: extend it with the declaration", name)
				return nil
			}
			pipeLen := func(p *types.InjectPipe) int {
				switch name {
				case "env":
					return p.Env.Len()
				case "file":
					return p.File.Len()
				case "arg":
					return p.Arg.Len()
				}
				t.Fatalf("test has no pipe field for core mechanism %q: extend it with the declaration", name)
				return 0
			}
			blockYAML := name + ":\n  - in: k\n    value: v\n"
			blockJSON := `{"` + name + `":[{"in":"k","value":"v"}]}`
			pipeYAML := name + ":\n  k: v\n"
			pipeJSON := `{"` + name + `":{"k":"v"}}`

			var yb types.InjectBlock
			if err := yaml.Unmarshal([]byte(blockYAML), &yb); err != nil {
				t.Fatalf("InjectBlock YAML decode: %v", err)
			}
			if blockPayload(&yb) == nil || yb.Additional.Len() != 0 {
				t.Fatalf("InjectBlock.UnmarshalYAML did not fill the %s field, or stored it in Additional", name)
			}
			var jb types.InjectBlock
			if err := json.Unmarshal([]byte(blockJSON), &jb); err != nil {
				t.Fatalf("InjectBlock JSON decode: %v", err)
			}
			if blockPayload(&jb) == nil || jb.Additional.Len() != 0 {
				t.Fatalf("InjectBlock.UnmarshalJSON did not fill the %s field, or stored it in Additional", name)
			}

			var yp types.InjectPipe
			if err := yaml.Unmarshal([]byte(pipeYAML), &yp); err != nil {
				t.Fatalf("InjectPipe YAML decode: %v", err)
			}
			if pipeLen(&yp) != 1 || yp.Additional.Len() != 0 {
				t.Fatalf("InjectPipe.UnmarshalYAML did not fill the %s field, or stored it in Additional", name)
			}
			var jp types.InjectPipe
			if err := json.Unmarshal([]byte(pipeJSON), &jp); err != nil {
				t.Fatalf("InjectPipe JSON decode: %v", err)
			}
			if pipeLen(&jp) != 1 || jp.Additional.Len() != 0 {
				t.Fatalf("InjectPipe.UnmarshalJSON did not fill the %s field, or stored it in Additional", name)
			}
		})
	}
}

// TestCustomMechanismsKeepAuthorOrder pins the order the connection delivery
// keeps custom mechanisms in: within one connection as its mapping names them,
// across connections in the order the consumer's connections first name them,
// and .all merging them in that order after arg, env and file, so a key two
// custom mechanisms deliver takes the later-written mechanism's value.
func TestCustomMechanismsKeepAuthorOrder(t *testing.T) {
	t.Parallel()

	mapping := func(pairs ...[3]string) types.OrderedMap[types.OrderedMap[string]] {
		var out types.OrderedMap[types.OrderedMap[string]]
		for _, p := range pairs {
			keys, _ := out.Get(p[0])
			keys.Set(p[1], p[2])
			out.Set(p[0], keys)
		}
		return out
	}
	deliver := func(t *testing.T, provides NodeProvides, mappings ...types.OrderedMap[types.OrderedMap[string]]) types.InjectPipe {
		t.Helper()
		targets := []string{"t", "u"}
		var edges []types.IREdge
		for i, m := range mappings {
			edges = append(edges, types.IREdge{Source: "c", Target: targets[i], Inject: m, SocketDeclaration: types.SocketDeclarationDeclared})
		}
		edges = irtest.RequireConformingEdges(t, edges...)
		pipe, _ := BuildInjectPipe(nil)
		RehydrateInjectFromProvides(&pipe, edges, "c", provides, nil, RecipeLookup{}, nil)
		return pipe
	}
	provides := NodeProvides{"t": omStrInject("p", "1", "q", "2"), "u": omStrInject("p", "3")}

	t.Run("one connection", func(t *testing.T) {
		t.Parallel()
		pipe := deliver(t, provides, mapping(
			[3]string{"zeta", "Z", "p"},
			[3]string{"beta", "B", "p"},
		))
		if got, want := pipe.Additional.Keys(), []string{"zeta", "beta"}; !slices.Equal(got, want) {
			t.Errorf("pipe mechanisms = %v, want %v (the order the mapping names them)", got, want)
		}
		if got, want := pipe.All.Keys(), []string{"Z", "B"}; !slices.Equal(got, want) {
			t.Errorf(".all keys = %v, want %v", got, want)
		}
	})

	t.Run("two connections", func(t *testing.T) {
		t.Parallel()
		pipe := deliver(t, provides,
			mapping([3]string{"zeta", "Z", "p"}, [3]string{"beta", "B", "p"}),
			mapping([3]string{"alpha", "A", "p"}, [3]string{"zeta", "Y", "p"}),
		)
		if got, want := pipe.Additional.Keys(), []string{"zeta", "beta", "alpha"}; !slices.Equal(got, want) {
			t.Errorf("pipe mechanisms = %v, want %v (the order the connections first name them)", got, want)
		}
		zeta, _ := pipe.Additional.Get("zeta")
		if got, want := zeta.Keys(), []string{"Z", "Y"}; !slices.Equal(got, want) {
			t.Errorf("zeta keys = %v, want %v (connection order)", got, want)
		}
		if got, want := pipe.All.Keys(), []string{"Z", "Y", "B", "A"}; !slices.Equal(got, want) {
			t.Errorf(".all keys = %v, want %v (merged in the pipe's order)", got, want)
		}
	})

	t.Run("one key under two custom mechanisms", func(t *testing.T) {
		t.Parallel()
		pipe := deliver(t, provides, mapping(
			[3]string{"zeta", "K", "p"},
			[3]string{"beta", "K", "q"},
		))
		if got, _ := pipe.All.Get("K"); got != "2" {
			t.Errorf(".all K = %q, want %q (the value of beta, the mechanism written later)", got, "2")
		}
	})
}

// TestOwnBlockCustomKeysKeepAuthorOrder pins the order a component's own block
// delivers a custom mechanism's keys in: the order the author wrote its entries,
// a value entry and a from: entry alike, with the block's custom mechanisms in
// the order it names them and .all merging them in that order.
func TestOwnBlockCustomKeysKeepAuthorOrder(t *testing.T) {
	t.Parallel()

	block := &types.InjectBlock{}
	block.Additional.Set("zeta", []any{
		map[string]any{"in": "Z", "value": "z"},
		map[string]any{"in": "A", "from": "a"},
	})
	block.Additional.Set("beta", []any{
		map[string]any{"in": "B", "value": "b"},
	})
	pipe, _ := BuildInjectPipe(block)
	if err := ExecutePass2a(&pipe, block, "c", omStrInject("a", "own"), SelfInjectContext{}, redact.Keys{}); err != nil {
		t.Fatalf("ExecutePass2a: %v", err)
	}

	if got, want := pipe.Additional.Keys(), []string{"zeta", "beta"}; !slices.Equal(got, want) {
		t.Errorf("pipe mechanisms = %v, want %v (the order the block names them)", got, want)
	}
	zeta, _ := pipe.Additional.Get("zeta")
	if got, want := zeta.Keys(), []string{"Z", "A"}; !slices.Equal(got, want) {
		t.Errorf("zeta keys = %v, want %v (the order the author wrote them)", got, want)
	}
	if z, _ := zeta.Get("Z"); z != "z" {
		t.Errorf("zeta Z = %q, want %q", z, "z")
	}
	if a, _ := zeta.Get("A"); a != "own" {
		t.Errorf("zeta A = %q, want %q", a, "own")
	}
	if got, want := pipe.All.Keys(), []string{"Z", "A", "B"}; !slices.Equal(got, want) {
		t.Errorf(".all keys = %v, want %v", got, want)
	}
}
