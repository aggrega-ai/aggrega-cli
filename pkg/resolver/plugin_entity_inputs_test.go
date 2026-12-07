// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestEntityCommandMirrorProjectsOrderAndFlags pins the command-mirror projection:
// commands keep their declared order, a flagless command projects a nil flag list,
// and each flag's fields are copied one to one.
func TestEntityCommandMirrorProjectsOrderAndFlags(t *testing.T) {
	var entity types.Plugin
	entity.Spec.Commands = []types.PluginCommand{
		{Name: "first", Description: "the first command"},
		{
			Name:        "second",
			Description: "the second command",
			Flags: []types.PluginCommandFlag{
				{Name: "output", Shorthand: "o", Description: "where to write", Type: "string", Default: "out.txt"},
				{Name: "force", Description: "overwrite", Type: "bool", Default: "false"},
			},
		},
	}

	got := EntityCommandMirror(entity)
	if len(got) != 2 {
		t.Fatalf("EntityCommandMirror returned %d commands, want 2", len(got))
	}
	if got[0].Name != "first" || got[1].Name != "second" {
		t.Fatalf("command order = [%s %s], want [first second]", got[0].Name, got[1].Name)
	}
	if got[0].Description != "the first command" {
		t.Errorf("first.Description = %q, want %q", got[0].Description, "the first command")
	}
	if got[0].Flags != nil {
		t.Errorf("flagless command Flags = %#v, want nil", got[0].Flags)
	}

	want := []wasm.PluginCommandFlag{
		{Name: "output", Shorthand: "o", Description: "where to write", Type: "string", Default: "out.txt"},
		{Name: "force", Description: "overwrite", Type: "bool", Default: "false"},
	}
	if len(got[1].Flags) != len(want) {
		t.Fatalf("second Flags has %d entries, want %d", len(got[1].Flags), len(want))
	}
	for i := range want {
		if got[1].Flags[i] != want[i] {
			t.Errorf("second Flags[%d] = %#v, want %#v", i, got[1].Flags[i], want[i])
		}
	}
}
