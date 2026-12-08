// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	schemas "github.com/aggrega-ai/aggrega-schemas"

	"github.com/aggrega-ai/aggrega-cli/internal/schemamirror"
)

// TestPathTemplateContextMirrorsItsSchema holds PathTemplateContext to
// path-template-context-v1beta1.schema.json in both directions. The two control
// rows walk a type that drops a declared property and a type that adds an
// undeclared one against the same schema, and must be reported exactly, so a
// clean result on the real row comes from a walk that can fail.
func TestPathTemplateContextMirrorsItsSchema(t *testing.T) {
	t.Parallel()
	var doc map[string]any
	if err := json.Unmarshal([]byte(schemas.PathTemplateContextV1beta1), &doc); err != nil {
		t.Fatalf("decode the path-template-context schema: %v", err)
	}
	defs, _ := doc["$defs"].(map[string]any)

	// controlShort drops every declared property but one.
	type controlShort struct {
		Capability string `json:"capability"`
	}
	// controlLong carries the declared top-level properties and one more.
	type controlLong struct {
		Capability     string               `json:"capability"`
		BoundaryName   string               `json:"boundary_name"`
		Parameters     map[string]any       `json:"parameters"`
		ComponentID    string               `json:"component_id"`
		Manifest       PathTemplateManifest `json:"manifest"`
		ParentBoundary map[string]any       `json:"parent_boundary"`
		Extra          string               `json:"extra"`
	}

	for _, tc := range []struct {
		name           string
		root           reflect.Type
		wantUnbound    []string
		wantUndeclared []string
	}{
		{name: "the path-template context", root: reflect.TypeOf(PathTemplateContext{})},
		{
			name:        "control: a type missing declared properties",
			root:        reflect.TypeOf(controlShort{}),
			wantUnbound: []string{".boundary_name", ".component_id", ".manifest", ".parameters", ".parent_boundary"},
		},
		{
			name:           "control: a type carrying an undeclared field",
			root:           reflect.TypeOf(controlLong{}),
			wantUndeclared: []string{".extra"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got schemamirror.Findings
			schemamirror.Walk(doc, tc.root, "", defs, &got)
			sort.Strings(got.Unbound)
			sort.Strings(got.Undeclared)
			if !reflect.DeepEqual(got.Unbound, tc.wantUnbound) {
				t.Errorf("schema properties with no Go field = %v; want %v", got.Unbound, tc.wantUnbound)
			}
			if !reflect.DeepEqual(got.Undeclared, tc.wantUndeclared) {
				t.Errorf("Go fields the schema does not declare = %v; want %v", got.Undeclared, tc.wantUndeclared)
			}
		})
	}
}
