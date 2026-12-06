// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pointerescapetest

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// goCopy matches a Go statement that applies one half of the pointer token escape
// or its inverse: a replacement whose pattern is "~0" or "~1", or a replacer
// holding either.
var goCopy = regexp.MustCompile(`(?:ReplaceAll|NewReplacer)\([^\n]*"~[01]"`)

// rustCopy matches a Rust replacement whose pattern is "~0" or "~1".
var rustCopy = regexp.MustCompile(`\.replace\([^\n]*"~[01]"`)

// skippedDir reports whether the census leaves a directory unread: build output,
// dependency trees and fixtures hold files that are not this module's sources.
func skippedDir(name string) bool {
	switch name {
	case ".git", "node_modules", "target", "dist", "testdata", "third-party":
		return true
	}
	return false
}

// unhookedCopies searches root for every source file that carries a copy of the
// pointer token escape and returns the files whose tests do not read the vector,
// together with the number of copies found. A Go copy is hooked when a test file
// in its package imports this package; a Rust copy is hooked when its own file
// reads pointer_escape.json or takes its cases from the crate's shared vector
// module.
func unhookedCopies(t *testing.T, root string) (unhooked []string, found int) {
	t.Helper()
	hookedDirs := map[string]bool{}
	var goFiles, rustFiles []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skippedDir(d.Name()) && path != root {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case strings.HasSuffix(path, "_test.go"):
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(src), "internal/pointerescapetest") {
				hookedDirs[filepath.Dir(path)] = true
			}
		case strings.HasSuffix(path, ".go"):
			goFiles = append(goFiles, path)
		case strings.HasSuffix(path, ".rs"):
			rustFiles = append(rustFiles, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	for _, path := range goFiles {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !goCopy.Match(src) {
			continue
		}
		found++
		if !hookedDirs[filepath.Dir(path)] {
			unhooked = append(unhooked, path)
		}
	}
	for _, path := range rustFiles {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !rustCopy.Match(src) {
			continue
		}
		found++
		if !strings.Contains(string(src), "pointer_escape.json") && !strings.Contains(string(src), "pointer_escape_vector::cases") {
			unhooked = append(unhooked, path)
		}
	}
	slices.Sort(unhooked)
	return unhooked, found
}

// TestEveryEscapeCopyReadsTheVector searches this repository's sources for every
// copy of the pointer token escape and fails for each one whose tests do not read
// the shared vector, so a copy added or left unhooked cannot pass.
func TestEveryEscapeCopyReadsTheVector(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	unhooked, found := unhookedCopies(t, root)
	if found == 0 {
		t.Fatal("the search found no copy of the pointer token escape, so it has stopped reading the sources")
	}
	for _, path := range unhooked {
		t.Errorf("%s carries a copy of the pointer token escape that no test holds to the shared vector", path)
	}
}

// TestCensusReportsAnUnhookedCopy plants one Go copy and one Rust copy in a
// scratch tree, with and without a test that reads the vector, and checks that the
// census reports exactly the unhooked ones.
func TestCensusReportsAnUnhookedCopy(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	goBody := "package p\n\nfunc e(s string) string { return strings.ReplaceAll(s, \"~\", \"~0\") }\n"
	write("hooked/e.go", goBody)
	write("hooked/e_test.go", "package p\n\nimport _ \"x/internal/pointerescapetest\"\n")
	write("bare/e.go", goBody)
	write("bare/e_test.go", "package p\n")
	rustBody := "fn e(s: &str) -> String { s.replace('~', \"~0\") }\n"
	write("r/hooked.rs", rustBody+"// include_str!(\"pointer_escape.json\")\n")
	write("r/bare.rs", rustBody)

	unhooked, found := unhookedCopies(t, root)
	if found != 4 {
		t.Errorf("the search found %d planted copies, want 4", found)
	}
	want := []string{filepath.Join(root, "bare", "e.go"), filepath.Join(root, "r", "bare.rs")}
	if !slices.Equal(unhooked, want) {
		t.Errorf("unhooked = %q, want %q", unhooked, want)
	}
}
