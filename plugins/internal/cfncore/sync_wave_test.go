// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cfncore

import (
	"reflect"
	"testing"
)

// TestWithDependsOnMergesAuthoredSpellings pins the DependsOn merge: every
// authored spelling is read, the merged value is always a list, authored entries
// keep their order ahead of the targets, and no id appears twice.
func TestWithDependsOnMergesAuthoredSpellings(t *testing.T) {
	cases := []struct {
		name     string
		authored any
		present  bool
		targets  []string
		want     []any
	}{
		{"absent", nil, false, []string{"A", "B"}, []any{"A", "B"}},
		{"single string", "Own", true, []string{"A", "B"}, []any{"Own", "A", "B"}},
		{"list", []any{"Z", "Own"}, true, []string{"A"}, []any{"Z", "Own", "A"}},
		{"list already naming a target", []any{"A", "Own"}, true, []string{"A", "B"}, []any{"A", "Own", "B"}},
		{"single string naming a target", "A", true, []string{"A", "B"}, []any{"A", "B"}},
		{"non-string entry in a list", []any{"Own", 7, map[string]any{"Ref": "X"}}, true, []string{"A"}, []any{"Own", "A"}},
		{"non-string value", 7, true, []string{"A"}, []any{"A"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{"Type": "AWS::S3::Bucket"}
			if tc.present {
				body[dependsOnAttribute] = tc.authored
			}
			got := withDependsOn(body, tc.targets)
			list, ok := got[dependsOnAttribute].([]any)
			if !ok {
				t.Fatalf("DependsOn = %#v, want a list", got[dependsOnAttribute])
			}
			if !reflect.DeepEqual(list, tc.want) {
				t.Fatalf("DependsOn = %#v, want %#v", list, tc.want)
			}
			if got["Type"] != "AWS::S3::Bucket" {
				t.Fatalf("other attributes lost: %#v", got)
			}
			if tc.present && !reflect.DeepEqual(body[dependsOnAttribute], tc.authored) {
				t.Fatalf("the input body was mutated: %#v", body)
			}
		})
	}
}

// dependsOnOf returns the DependsOn list of one resource, or nil when it has none.
func dependsOnOf(t *testing.T, resources map[string]any, id string) []any {
	t.Helper()
	body, ok := resources[id].(map[string]any)
	if !ok {
		t.Fatalf("resource %s is not a mapping: %#v", id, resources[id])
	}
	raw, present := body[dependsOnAttribute]
	if !present {
		return nil
	}
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("resource %s DependsOn = %#v, want a list", id, raw)
	}
	return list
}

// TestApplyWaveOrderingChainsToThePrecedingWave asserts a three-wave group chains
// each resource to the immediately preceding populated wave only.
func TestApplyWaveOrderingChainsToThePrecedingWave(t *testing.T) {
	resources := map[string]any{
		"Low":   map[string]any{"Type": "T"},
		"MidB":  map[string]any{"Type": "T"},
		"MidA":  map[string]any{"Type": "T"},
		"High":  map[string]any{"Type": "T"},
		"High2": map[string]any{"Type": "T"},
	}
	waves := map[string]int{"Low": -1, "MidA": 0, "MidB": 0, "High": 5, "High2": 5}
	applyWaveOrdering(resources, waves)

	if got := dependsOnOf(t, resources, "Low"); got != nil {
		t.Fatalf("lowest wave DependsOn = %#v, want none", got)
	}
	for _, id := range []string{"MidA", "MidB"} {
		if got, want := dependsOnOf(t, resources, id), []any{"Low"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("%s DependsOn = %#v, want %#v", id, got, want)
		}
	}
	for _, id := range []string{"High", "High2"} {
		if got, want := dependsOnOf(t, resources, id), []any{"MidA", "MidB"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("%s DependsOn = %#v, want %#v", id, got, want)
		}
	}
}

// TestApplyWaveOrderingRecordsNothingForOneWave asserts a group whose resources
// share one wave is left untouched.
func TestApplyWaveOrderingRecordsNothingForOneWave(t *testing.T) {
	resources := map[string]any{
		"A": map[string]any{"Type": "T"},
		"B": map[string]any{"Type": "T", dependsOnAttribute: "A"},
	}
	want := map[string]any{
		"A": map[string]any{"Type": "T"},
		"B": map[string]any{"Type": "T", dependsOnAttribute: "A"},
	}
	applyWaveOrdering(resources, map[string]int{"A": 3, "B": 3})
	if !reflect.DeepEqual(resources, want) {
		t.Fatalf("resources = %#v, want untouched %#v", resources, want)
	}
}

// TestApplyWaveOrderingSkipsAnUncarriedResource asserts a wave-map id with no
// resource is never named as a dependency.
func TestApplyWaveOrderingSkipsAnUncarriedResource(t *testing.T) {
	resources := map[string]any{
		"Early": map[string]any{"Type": "T"},
		"Late":  map[string]any{"Type": "T"},
	}
	applyWaveOrdering(resources, map[string]int{"Early": 0, "Ghost": 1, "Late": 2})

	if _, added := resources["Ghost"]; added {
		t.Fatalf("an uncarried id gained a resource: %#v", resources)
	}
	if got, want := dependsOnOf(t, resources, "Late"), []any{"Early"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Late DependsOn = %#v, want %#v", got, want)
	}
	if got := dependsOnOf(t, resources, "Early"); got != nil {
		t.Fatalf("Early DependsOn = %#v, want none", got)
	}
}
