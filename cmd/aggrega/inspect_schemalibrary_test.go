// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// schemaLibraryWithReference declares one schema that references the other by its $ref, so the
// detail output has a reference to show.
const schemaLibraryWithReference = `apiVersion: aggrega.ai/v1alpha1
kind: SchemaLibrary
metadata:
  name: shared
  version: 1.0.0
spec:
  schemas:
    port:
      type: integer
    endpoint:
      type: object
      properties:
        port:
          $ref: "#/schemas/port"
`

// TestInspectSchemaLibraryDetailStatesAuthoredForm pins that the detail level says the schema bodies
// are the authored form, with each $ref printed unexpanded, and that the list level is unchanged.
func TestInspectSchemaLibraryDetailStatesAuthoredForm(t *testing.T) {
	t.Parallel()

	render := func(level inspectLevel) string {
		t.Helper()
		var buf bytes.Buffer
		opts := inspectOptions{level: level, out: &buf, colorize: newColorizer(colorNever, &buf, false)}
		if err := renderSchemaLibraryFile(context.Background(), nil, "shared.yaml", []byte(schemaLibraryWithReference), nil, opts); err != nil {
			t.Fatalf("renderSchemaLibraryFile(level %v): %v", level, err)
		}
		return buf.String()
	}

	detail := render(levelDetail)
	if !strings.Contains(detail, "References are shown unexpanded") {
		t.Errorf("detail output does not say the references are shown unexpanded; got:\n%s", detail)
	}
	if !strings.Contains(detail, `$ref: "#/schemas/port"`) {
		t.Errorf("detail output does not carry the reference verbatim; got:\n%s", detail)
	}

	if got, want := render(levelList), "port\nendpoint\n"; got != want {
		t.Errorf("list output changed:\ngot:\n%q\nwant:\n%q", got, want)
	}
}
