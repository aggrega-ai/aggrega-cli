// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"encoding/json"
	"slices"
	"testing"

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
