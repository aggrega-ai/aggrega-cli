// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package publishops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/signing"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestWithdrawalRefusesWithTheIdentityRefusalFirstInBothForms runs a single-shot
// and a batch withdrawal in an offline workspace holding no credential, and holds
// both to the one refusal: the missing identity, not the offline refusal the
// reference's registry would otherwise meet first in the single form.
func TestWithdrawalRefusesWithTheIdentityRefusalFirstInBothForms(t *testing.T) {
	t.Parallel()
	const reference = "registry.example.invalid/x:1.0.0"
	rw, err := workspaceconfig.Resolve(t.TempDir(), "", func(k string) string {
		if k == "AGGREGA_OFFLINE" {
			return "true"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("resolve workspace: %v", err)
	}
	batch := filepath.Join(t.TempDir(), "batch.yaml")
	if err := os.WriteFile(batch, []byte("- reference: "+reference+"\n  severity: warning\n  reason: probe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := DeprecateConfig{
		Workspace: rw,
		EnvLookup: func(string) string { return "" },
		IsTTY:     func() bool { return false },
	}
	single := base
	single.Reference = reference
	single.Severity = "warning"
	single.Reason = "probe"
	batched := base
	batched.From = batch

	for name, cfg := range map[string]DeprecateConfig{"single": single, "batch": batched} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := Deprecate(context.Background(), cfg)
			if !errors.Is(err, signing.ErrNoIdentityToken()) {
				t.Fatalf("the %s form refused with %v; want the missing-identity refusal first", name, err)
			}
		})
	}
}
