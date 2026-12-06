// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestValidateToolStatesAPillarBodyCompileFailureOnce holds the validate tool's
// answer for a Component whose schema pillar body does not compile to carry the
// compact-form failure once, in the structured diagnostic and in the rendered
// text alike: both print the refusal's own sentence, so the failure must be in
// that sentence and nowhere else.
func TestValidateToolStatesAPillarBodyCompileFailureOnce(t *testing.T) {
	s := newTestServer(t)
	root, catalogDir, _ := fullstackWorkspace(t)
	entityPath := filepath.Join(t.TempDir(), "component.yaml")
	const component = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/compute/bad-body
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "server"
spec:
  schema:
    infra:
      port: { type: object, min: 5 }
`
	if err := os.WriteFile(entityPath, []byte(component), 0o644); err != nil {
		t.Fatalf("write the Component: %v", err)
	}

	// The compact-form failure, without the position its own text names, which
	// follows the document it was read from.
	const failure = "(keyword \"min\"): constraint applies to integer/number/string/array; declared type is `object`"
	res := callTool(t, s, "validate", validateArgs{
		Entity:        entityPath,
		WorkspaceRoot: root,
		CatalogDirs:   []string{catalogDir},
	})
	payload := unmarshalValidatePayload(t, res)
	if payload.Valid || len(payload.Diagnostics) != 1 {
		t.Fatalf("want one blocking diagnostic; got %+v", payload)
	}
	if n := strings.Count(payload.Diagnostics[0], failure); n != 1 {
		t.Errorf("the structured diagnostic states the compact-form failure %d times, want once:\n%s", n, payload.Diagnostics[0])
	}
	text := res.Content[0].Text
	if n := strings.Count(text, failure); n != 1 {
		t.Errorf("the rendered text states the compact-form failure %d times, want once:\n%s", n, text)
	}
}
