// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"reflect"
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestEveryCoreInjectMechanismIsHandledByIRInjectSites is the ir half of the
// renderer's TestEveryCoreInjectMechanismIsHandledByEachSite. It walks the same
// declared core mechanism set over the two ir functions that read an injection
// block by mechanism name, convertInjectBlock and resolver.InjectMechanismPayload. Both
// are unexported, so the renderer's test cannot drive them; this one lives in
// the package that owns them. A block dictating only one core mechanism must
// come back under that name, and the payload must come from its typed field,
// never from Additional. A name the block cannot map to a field fails with the
// message to extend the test with the declaration.
func TestEveryCoreInjectMechanismIsHandledByIRInjectSites(t *testing.T) {
	core := resolver.CoreInjectMechanismNames()
	if len(core) == 0 {
		t.Fatal("the core inject mechanism declaration is empty")
	}
	for _, name := range core {
		t.Run(name, func(t *testing.T) {
			payload := []any{map[string]any{"in": "k", "value": "v"}}
			block := &types.InjectBlock{}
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

			// convertInjectBlock yields the mechanism under its own name.
			converted := convertInjectBlock(block)
			var names []string
			for mech := range converted.All() {
				names = append(names, mech)
			}
			if !slices.Equal(names, []string{name}) {
				t.Fatalf("convertInjectBlock yielded mechanisms %v, want [%s]", names, name)
			}
			if v, held := converted.Get(name); !held || v.Len() != 1 {
				t.Fatalf("convertInjectBlock did not carry the %q entry under its name", name)
			}

			// injectMechanismPayload returns the typed field's payload, and the
			// block's Additional map stays empty.
			if got := resolver.InjectMechanismPayload(block, name); !reflect.DeepEqual(got, payload) {
				t.Fatalf("InjectMechanismPayload(%q) = %v, want the field's payload %v", name, got, payload)
			}
			if block.Additional.Len() != 0 {
				t.Fatalf("core mechanism %q was stored in Additional", name)
			}
		})
	}
}
