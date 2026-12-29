// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestExportedTargetCandidates(t *testing.T) {
	root := newCandidacyWorkspace(t)
	exporting := candidacyDBComponent + `  exportedComponents:
    writer:
      description: Where writes go.
    reader: {}
`
	if err := os.WriteFile(filepath.Join(root, "components", "db.yaml"), []byte(exporting), 0o644); err != nil {
		t.Fatalf("write db.yaml: %v", err)
	}
	s := &server{out: io.Discard, logw: io.Discard, serverVersion: "test", launchRoot: root}
	res := callDiscoveryTool(t, s, "connection-candidates", map[string]any{
		"workspace_root": root,
		"node":           "example/compute/web",
	})
	var got connectionCandidatesPayload
	decodeStructured(t, res, &got)

	want := []string{
		"Component example/data/db",
		"Component example/data/db.writer",
		"Component example/data/db.reader",
	}
	if names := targetNames(got.Sockets[0].Targets); !reflect.DeepEqual(names, want) {
		t.Errorf("targets = %v, want %v", names, want)
	}
	for _, line := range []string{
		"      Component example/data/db [components/db.yaml]\n",
		"      Component example/data/db.writer [components/db.yaml]\n          Where writes go.\n",
		"      Component example/data/db.reader [components/db.yaml]\n",
	} {
		if !strings.Contains(res.Content[0].Text, line) {
			t.Errorf("text lacks %q:\n%s", line, res.Content[0].Text)
		}
	}
}

// The listed name is of a Component, and the tool says what a connection writes.
func TestConnectionCandidatesDescribesAnExportedTarget(t *testing.T) {
	for _, want := range []string{"`<instance>.<name>`", "an instance whose type is that Component"} {
		if !strings.Contains(connectionCandidatesToolSpec.description, want) {
			t.Errorf("the description lacks %q", want)
		}
	}
}
