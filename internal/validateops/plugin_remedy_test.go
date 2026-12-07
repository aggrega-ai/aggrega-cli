// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validateops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSharedLayerRefusalsCarryTheCallersRemedy holds the binary-only plugin
// scope's missing-type refusal to the remedy its caller can act on: the layer
// itself names no flag, and a command line is told the flag it types today.
func TestSharedLayerRefusalsCarryTheCallersRemedy(t *testing.T) {
	t.Parallel()
	wasm := filepath.Join(t.TempDir(), "p.wasm")
	if err := os.WriteFile(wasm, []byte("\x00asm"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		supply PluginTypeSupply
		want   string
	}{
		{"no surface named", PluginTypeSupply{},
			"binary-only plugin validation needs a declared type; supply the plugin type, or supply a Plugin entity to take the type from the entity"},
		{"the command line", CommandLinePluginTypeSupply,
			"binary-only plugin validation needs a declared type; pass --type <plugin-type>, or add a Plugin entity argument to take the type from the entity"},
		{"an assistant tool", PluginTypeSupply{Type: "pass the type argument", Entity: "pass the entity argument"},
			"binary-only plugin validation needs a declared type; pass the type argument, or pass the entity argument to take the type from the entity"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ValidatePluginBinary(context.Background(), wasm, "", "", 0, tc.supply)
			if err == nil {
				t.Fatal("a binary with no declared type and no entity was accepted")
			}
			if got := err.Error(); !strings.Contains(got, tc.want) {
				t.Errorf("refusal %q, want it to say %q", got, tc.want)
			}
		})
	}
	_, err := ValidatePluginBinary(context.Background(), wasm, "", "", 0, PluginTypeSupply{})
	if err != nil && strings.Contains(err.Error(), "--") {
		t.Errorf("the layer's own refusal names a flag: %v", err)
	}
}
