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

	"github.com/aggrega-ai/aggrega-cli/internal/serve"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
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
	shared, found := serve.ConnectionCandidates(t.Context(), root, workspaceconfig.Config{}, nil, "example/compute/web", "")
	if !found || !reflect.DeepEqual(shared.Sockets, got.Sockets) {
		t.Errorf("the tool answers %+v, the shared projection %+v", got.Sockets, shared.Sockets)
	}
	for _, line := range []string{
		"example/data/db.writer [components/db.yaml]\n",
		"Where writes go.\n",
	} {
		if !strings.Contains(res.Content[0].Text, line) {
			t.Errorf("text lacks %q:\n%s", line, res.Content[0].Text)
		}
	}
}
