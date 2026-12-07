// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lintops

import (
	"bytes"
	"errors"
	"testing"

	"oras.land/oras-go/v2/content/memory"

	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
)

// TestLintHaltingExitReportsFindingsThroughTheCollector runs a publish-time lint
// over a SchemaLibrary carrying a halting finding, against an in-memory registry
// holding no predecessor. The collector holds the finding with the key path the
// rule located it by, and the run returns the halt through its condition's accessor.
func TestLintHaltingExitReportsFindingsThroughTheCollector(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "publishing-linter.wasm")
	proposedPath := writeEntityFile(t, readFixture(t, "participation", "dynamic_refs.yaml"), "1.0.0")
	collect := &FindingCollector{}
	cfg := Config{
		EntityPath:     proposedPath,
		PrePublish:     true,
		PluginPath:     pluginPath,
		PolicyResolver: func(_ string, ws bool) bool { return ws },
		FetchTarget:    &memoryRegistryTarget{Store: memory.New()},
		Workspace:      resolveTempWorkspace(t),
		DiagOut:        &bytes.Buffer{},
		Out:            &bytes.Buffer{},
		Collect:        collect,
	}

	err := RunEntity(t.Context(), cfg)
	if !errors.Is(err, ErrDynamicRefs()) {
		t.Fatalf("the run must halt on the dynamic-refs condition; got %v", err)
	}
	if !collect.Reached() {
		t.Fatal("the collector was not reached before the halt")
	}
	var found []Finding
	for _, f := range collect.Report().Findings {
		if f.RuleID == "dynamic-refs" {
			found = append(found, f)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one dynamic-refs finding in the collector, got %d in %+v", len(found), collect.Report().Findings)
	}
	if found[0].Location == nil {
		t.Fatal("the finding carries no location")
	}
	if got, want := found[0].Location.KeyPath, "/properties/child"; got != want {
		t.Errorf("finding key path = %q, want %q", got, want)
	}
}
