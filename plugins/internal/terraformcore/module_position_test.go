// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package terraformcore_test

import (
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/terraformcore"
)

var moduleSourcePattern = regexp.MustCompile(`(?m)^\s*source\s*=\s*"([^"]*)"`)

// moduleSources reads every `source` the root configuration's module blocks carry.
func moduleSources(t *testing.T, root []byte) []string {
	t.Helper()
	var out []string
	for _, m := range moduleSourcePattern.FindAllStringSubmatch(string(root), -1) {
		out = append(out, m[1])
	}
	return out
}

// holdsTopLevelFile reports whether a module block's source names a directory
// that directly holds at least one of the placed files. A directory holding none
// is an empty module, which Terraform accepts without complaint, so the
// configuration would be reported valid while nothing the contributor rendered
// was read.
func holdsTopLevelFile(source string, placed []string) bool {
	dir := path.Clean(source)
	for _, p := range placed {
		if path.Dir(p) == dir {
			return true
		}
	}
	return false
}

// TestModuleSourceNamesTheDirectoryHoldingTheAttachmentsFiles holds the module
// position contract: an attachment's configuration sits directly in the
// directory its `module` block names. Files are placed the way the host places
// them, under the directory it reports, and the block's source must name that
// directory, with a configuration file directly in it rather than only below it.
func TestModuleSourceNamesTheDirectoryHoldingTheAttachmentsFiles(t *testing.T) {
	t.Parallel()
	configurationFiles := []string{"main.tf", "variables.tf"}
	cases := []struct {
		name string
		// directory is where the host placed this contributor's own files.
		directory string
		id        string
	}{
		{name: "component scope", directory: terraformcore.ModulesDirName + "/db", id: "db"},
		{name: "boundary scope", directory: terraformcore.ModulesDirName + "/api--guardrail", id: "feature#api/guardrail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files, err := terraformcore.AssembleRoot([]terraformcore.RootComponent{
				{ID: tc.id, OutputDirectory: tc.directory},
			})
			if err != nil {
				t.Fatalf("assembly refused: %v", err)
			}
			if len(files) != 1 {
				t.Fatalf("got %d root files, want 1", len(files))
			}
			sources := moduleSources(t, files[0].Content)
			if len(sources) != 1 {
				t.Fatalf("got %d module sources, want 1: %q", len(sources), sources)
			}
			if want := "./" + tc.directory; sources[0] != want {
				t.Fatalf("module source = %q, want %q", sources[0], want)
			}

			var placed []string
			for _, f := range configurationFiles {
				placed = append(placed, tc.directory+"/"+f)
			}
			if !holdsTopLevelFile(sources[0], placed) {
				t.Errorf("source %q holds none of the placed files %q directly", sources[0], placed)
			}

			// A position composed one segment deeper than the files' own, as one
			// derived from the contributor's identity would be for an attachment
			// placed inside its host, names a directory with files only below it.
			deeper, err := terraformcore.AssembleRoot([]terraformcore.RootComponent{
				{ID: tc.id, OutputDirectory: tc.directory + "/" + path.Base(tc.directory)},
			})
			if err != nil {
				t.Fatalf("assembly refused: %v", err)
			}
			deeperSources := moduleSources(t, deeper[0].Content)
			if len(deeperSources) != 1 || !strings.HasPrefix(deeperSources[0], sources[0]+"/") {
				t.Fatalf("the deeper position did not reach the source: %q", deeperSources)
			}
			if holdsTopLevelFile(deeperSources[0], placed) {
				t.Errorf("source %q one directory too deep still reads as holding a file directly", deeperSources[0])
			}
		})
	}
}
