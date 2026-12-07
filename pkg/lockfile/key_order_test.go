// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lockfile_test

import (
	"path/filepath"
	"reflect"
	"testing"

	schemas "github.com/aggrega-ai/aggrega-schemas"
	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
)

// topLevelKeys returns the keys of the mapping document in doc, in the order the
// document lists them.
func topLevelKeys(t *testing.T, doc []byte) []string {
	t.Helper()
	var root yaml.Node
	if err := yaml.Unmarshal(doc, &root); err != nil {
		t.Fatalf("parse: %v", err)
	}
	m := root.Content[0]
	var keys []string
	for i := 0; i < len(m.Content); i += 2 {
		keys = append(keys, m.Content[i].Value)
	}
	return keys
}

// schemaPropertyKeys returns the keys of the lockfile schema's top-level
// "properties", in declaration order.
func schemaPropertyKeys(t *testing.T) []string {
	t.Helper()
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(schemas.LockfileV1beta1), &root); err != nil {
		t.Fatalf("parse schema: %v", err)
	}
	top := root.Content[0]
	for i := 0; i < len(top.Content); i += 2 {
		if top.Content[i].Value != "properties" {
			continue
		}
		props := top.Content[i+1]
		var keys []string
		for j := 0; j < len(props.Content); j += 2 {
			keys = append(keys, props.Content[j].Value)
		}
		return keys
	}
	t.Fatal("lockfile schema has no top-level properties")
	return nil
}

// TestLockfileTopLevelKeyOrderMatchesTheSchemaOrder pins the emitted top-level
// key sequence of a lockfile to the order of the lockfile schema's properties.
// The order is alphabetical with one deliberate exception, artifact_libraries,
// which is last; the test fails if either the struct or the schema moves it alone.
func TestLockfileTopLevelKeyOrderMatchesTheSchemaOrder(t *testing.T) {
	lf := &lockfile.Lockfile{
		Version:           1,
		Release:           "release.yaml",
		GeneratedAt:       "2026-01-01T00:00:00Z",
		ReleaseDocuments:  []lockfile.ReleaseDocument{{Path: "release.yaml", Digest: "sha256:aa"}},
		Toolchain:         &lockfile.ToolchainStamp{CompilerVersion: "1.0.0"},
		Entities:          []lockfile.Entity{},
		ExternalInputs:    []lockfile.ExternalInput{},
		MappingLibraries:  []lockfile.MappingLibrary{},
		Mutators:          []lockfile.MutatorAttachment{},
		Plugins:           []lockfile.Plugin{},
		Providers:         []lockfile.ProviderBinding{},
		SchemaLibraries:   []lockfile.SchemaLibrary{},
		SourceArtifacts:   []lockfile.SourceArtifact{},
		VerdictInputs:     []lockfile.VerdictInput{},
		WorkloadLibraries: []lockfile.WorkloadLibrary{},
		ArtifactLibraries: []lockfile.ArtifactLibrary{},
	}
	out, err := lockfile.CanonicalBytesPreservingTimestamp(filepath.Join(t.TempDir(), "absent.lock"), lf)
	if err != nil {
		t.Fatalf("canonical bytes: %v", err)
	}
	got := topLevelKeys(t, out)
	want := schemaPropertyKeys(t)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("emitted top-level key order differs from the schema's property order\n got: %v\nwant: %v", got, want)
	}
	if last := got[len(got)-1]; last != "artifact_libraries" {
		t.Fatalf("artifact_libraries is the one key kept out of alphabetical position, last; last key is %q", last)
	}
}
