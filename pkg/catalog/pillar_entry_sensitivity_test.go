// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Tests for the refusal of a sensitivity declaration written inside the entry
// schema of a pillar's own node. A surface withholds a value by the path of the
// property carrying it, and the pillar's own node is no property, so such a
// declaration marks nothing a surface can withhold and the load refuses it.

package catalog

import (
	"errors"
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestPillarEntrySchemaDeclaringSensitivityIsRefusedAtLoad drives each place a
// pillar's own node can carry the declaration through the reading the load and the
// entity validation both call, and asserts the condition, the authored field and
// the keyword path. The control rows load clean.
func TestPillarEntrySchemaDeclaringSensitivityIsRefusedAtLoad(t *testing.T) {
	cases := []struct {
		name string
		spec string
		// wantField and wantKeyword are empty for a control row, which must load clean.
		wantField   string
		wantKeyword string
	}{
		{
			name:      "values with additionalProperties",
			spec:      "  schema:\n    values:\n      type: object\n      additionalProperties:\n        type: string\n        sensitive: true\n",
			wantField: "spec.schema.values", wantKeyword: "additionalProperties",
		},
		{
			name:      "provides with patternProperties",
			spec:      "  schema:\n    provides:\n      type: object\n      patternProperties:\n        \"^k\":\n          type: string\n          sensitive: true\n",
			wantField: "spec.schema.provides", wantKeyword: "patternProperties/^k",
		},
		{
			name:      "a socket valueSchema with additionalProperties",
			spec:      "  usesSchema:\n    db:\n      selector: \"component.aggrega.ai/type=database\"\n      valueSchema:\n        type: object\n        additionalProperties:\n          type: string\n          sensitive: true\n",
			wantField: "spec.usesSchema.db.valueSchema", wantKeyword: "additionalProperties",
		},
		{
			name:      "through a pillar-level reference target",
			spec:      "  schema:\n    values:\n      $ref: \"#/$defs/bag\"\n      $defs:\n        bag:\n          type: object\n          additionalProperties:\n            type: string\n            sensitive: true\n",
			wantField: "spec.schema.values", wantKeyword: "additionalProperties",
		},
		{
			name:      "inside a pillar-level allOf branch",
			spec:      "  schema:\n    values:\n      allOf:\n        - type: object\n          additionalProperties:\n            type: string\n            sensitive: true\n",
			wantField: "spec.schema.values", wantKeyword: "allOf/0/additionalProperties",
		},
		{
			name: "control: an entry schema with no marker",
			spec: "  schema:\n    values:\n      type: object\n      additionalProperties:\n        type: string\n",
		},
		{
			name: "control: the same entry schema under a named property",
			spec: "  schema:\n    values:\n      bag:\n        type: object\n        additionalProperties:\n          type: string\n          sensitive: true\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := schemaImportFixture(t, tc.spec, nil)
			comp, err := parseComponentEntity(mustRead(t, path), path)
			if err != nil {
				t.Fatalf("parse Component: %v", err)
			}
			errs := UnusablePillarContractErrors(
				"Component", comp.Metadata.Name, path, comp.Spec.Extends,
				&comp.Spec.Schema, comp.Spec.UsesSchema, nil,
			)
			found := unplaceableSensitivityFindings(path, comp.Spec.Extends, &comp.Spec.Schema, comp.Spec.UsesSchema, nil)
			if tc.wantField == "" {
				if len(errs) != 0 || len(found) != 0 {
					t.Fatalf("control row refused: %v (findings %v)", errors.Join(errs...), found)
				}
				return
			}
			if len(errs) != 1 || !errors.Is(errs[0], resolver.ErrPillarEntrySchemaDeclaresSensitive()) {
				t.Fatalf("want one refusal under the entry-schema condition, got %v", errors.Join(errs...))
			}
			if len(found) != 1 || found[0].field != tc.wantField || found[0].keyword != tc.wantKeyword {
				t.Errorf("findings = %+v, want field %q keyword %q", found, tc.wantField, tc.wantKeyword)
			}
		})
	}
}

// TestPillarEntrySchemaReadingToleratesUnreadableBodies asserts that a body no
// compile accepts, and an entity carrying no schema, produce no finding and no
// panic.
func TestPillarEntrySchemaReadingToleratesUnreadableBodies(t *testing.T) {
	for _, spec := range []string{
		"  schema:\n    values:\n      port: { type: object, min: 5 }\n",
		"  schema:\n    values: nonsense\n",
		"  schema: {}\n",
		"  usesSchema:\n    db:\n      selector: \"component.aggrega.ai/type=database\"\n      valueSchema:\n        port: { type: object, min: 5 }\n",
	} {
		path := schemaImportFixture(t, spec, nil)
		comp, err := parseComponentEntity(mustRead(t, path), path)
		if err != nil {
			t.Fatalf("parse Component: %v", err)
		}
		found := unplaceableSensitivityFindings(path, comp.Spec.Extends, &comp.Spec.Schema, comp.Spec.UsesSchema, nil)
		if !slices.Equal(found, nil) {
			t.Errorf("spec %q: findings %+v, want none", spec, found)
		}
	}
}
