// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types_test

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	schemas "github.com/aggrega-ai/aggrega-schemas"

	"github.com/aggrega-ai/aggrega-cli/internal/schemamirror"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The render context is hand-written rather than generated from its schema, and
// nothing validates a context against that schema at run time, so the two are
// held together here: position by position, in both directions, by the walk in
// internal/schemamirror. A property the schema declares at a position the Go
// type has no field for is a pillar a template is promised and never handed; a
// field the Go type carries at a position the schema does not declare is a
// pillar a template can read that the published contract does not name.

// TestTemplateContextMirrorsItsSchema holds the render context, the connection view
// and the attachment shape to template-context-v1beta1.schema.json in both
// directions. The two control rows walk a type that drops a declared field and a
// type that adds an undeclared one against the same definitions, and must be
// reported exactly — so a clean result on the real rows comes from a walk that
// can fail.
func TestTemplateContextMirrorsItsSchema(t *testing.T) {
	t.Parallel()
	var doc map[string]any
	if err := json.Unmarshal([]byte(schemas.TemplateContextV1beta1), &doc); err != nil {
		t.Fatalf("decode the template-context schema: %v", err)
	}
	defs, _ := doc["$defs"].(map[string]any)
	if defs["enriched_edge"] == nil || defs["template_attachment"] == nil {
		t.Fatal("the schema no longer defines the connection view or the attachment shape under $defs")
	}

	// controlAttachmentShort carries one declared field of the attachment shape.
	type controlAttachmentShort struct {
		Type string `json:"type"`
	}
	// controlAttachmentLong carries every declared field and one more.
	type controlAttachmentLong struct {
		Type            string                   `json:"type"`
		ResolvedVersion string                   `json:"resolved_version"`
		Labels          types.OrderedMap[string] `json:"labels"`
		Values          types.OrderedMap[any]    `json:"values"`
		Infra           types.OrderedMap[any]    `json:"infra"`
		Provides        types.OrderedMap[string] `json:"provides"`
		Extra           string                   `json:"extra"`
	}

	for _, tc := range []struct {
		name           string
		schema         any
		root           reflect.Type
		wantUnbound    []string
		wantUndeclared []string
	}{
		{name: "the render context", schema: doc, root: reflect.TypeOf(types.TemplateContext{})},
		{name: "the connection view", schema: defs["enriched_edge"], root: reflect.TypeOf(types.EnrichedEdge{})},
		{name: "the attachment shape", schema: defs["template_attachment"], root: reflect.TypeOf(types.TemplateAttachment{})},
		{
			name:        "control: a type missing declared fields",
			schema:      defs["template_attachment"],
			root:        reflect.TypeOf(controlAttachmentShort{}),
			wantUnbound: []string{".infra", ".labels", ".provides", ".resolved_version", ".values"},
		},
		{
			name:           "control: a type carrying an undeclared field",
			schema:         defs["template_attachment"],
			root:           reflect.TypeOf(controlAttachmentLong{}),
			wantUndeclared: []string{".extra"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got schemamirror.Findings
			schemamirror.Walk(tc.schema, tc.root, "", defs, &got)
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
