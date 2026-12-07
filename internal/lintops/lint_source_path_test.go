// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lintops

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRuleInputSourcePathIsTheSameWhicheverWayThePathIsSpelled builds the rule
// inputs for one entity from the path as the command line takes it, relative to
// the working directory, and from the absolute path the server and the assistant
// tools pass, and asserts every rule that reads the source path is told the same
// string, in slash form.
func TestRuleInputSourcePathIsTheSameWhicheverWayThePathIsSpelled(t *testing.T) {
	root := t.TempDir()
	rel := filepath.Join("recipe", "compose", "web", "1.0.0", "recipe.yaml")
	abs := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, []byte("kind: Recipe\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Chdir(root)

	sourcePaths := func(entityPath string) map[string]string {
		t.Helper()
		got := map[string]string{}
		for _, in := range buildRuleInputs(ruleInputSources{Kind: "Recipe", EntityPath: entityPath}) {
			if in.SourcePath != "" {
				got[in.RuleID] = in.SourcePath
			}
		}
		return got
	}
	fromCLI, fromServer := sourcePaths(rel), sourcePaths(abs)
	if _, ok := fromCLI[ruleID(errNameMatchesDirectory)]; !ok {
		t.Fatalf("name-matches-directory received no source path: %v", fromCLI)
	}
	if len(fromCLI) != len(fromServer) {
		t.Fatalf("the rules told a source path differ: relative %v, absolute %v", fromCLI, fromServer)
	}
	for rule, want := range fromServer {
		if got := fromCLI[rule]; got != want {
			t.Errorf("rule %s: relative spelling gave source_path %q, absolute gave %q", rule, got, want)
		}
		if want != filepath.ToSlash(want) {
			t.Errorf("rule %s: source_path %q is not in slash form", rule, want)
		}
	}
}
