// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// otherYAMLModule is the YAML module the entity types are not defined against.
const otherYAMLModule = "gopkg.in/yaml.v3"

// importsOtherYAMLModule reports whether the Go source imports otherYAMLModule.
func importsOtherYAMLModule(t *testing.T, name string, src any) bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	for _, imp := range f.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err == nil && path == otherYAMLModule {
			return true
		}
	}
	return false
}

// TestYAMLModuleGuardDetectsAPlantedImport calibrates the scan: a source
// importing the other module is detected and one importing the sanctioned
// module is not, so a clean walk below carries meaning.
func TestYAMLModuleGuardDetectsAPlantedImport(t *testing.T) {
	planted := "package p\n\nimport (\n\t\"fmt\"\n\tyaml \"gopkg.in/yaml.v3\"\n)\n"
	if !importsOtherYAMLModule(t, "planted.go", planted) {
		t.Fatal("a source importing " + otherYAMLModule + " was not detected")
	}
	clean := "package p\n\nimport \"go.yaml.in/yaml/v3\"\n"
	if importsOtherYAMLModule(t, "clean.go", clean) {
		t.Fatal("a source importing go.yaml.in/yaml/v3 was reported as the other module")
	}
}

// TestNoGoFileImportsTheOtherYAMLModule fails naming each Go file of the
// module that imports gopkg.in/yaml.v3. Directories holding their own go.mod
// are separate modules and are skipped.
func TestNoGoFileImportsTheOtherYAMLModule(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("module root %s has no go.mod: %v", root, err)
	}
	scanned := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (d.Name() == ".git" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if path != root {
				if _, statErr := os.Stat(filepath.Join(path, "go.mod")); statErr == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		scanned++
		rel, _ := filepath.Rel(root, path)
		if importsOtherYAMLModule(t, path, nil) {
			t.Errorf("%s imports %s; import go.yaml.in/yaml/v3, the module the entity types decode with", rel, otherYAMLModule)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned == 0 {
		t.Fatal("no Go files scanned")
	}
}
