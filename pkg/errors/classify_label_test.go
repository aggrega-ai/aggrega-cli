// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package errors

import "testing"

// TestEntityLabelRoundTripsThroughTheClassifier holds EntityLabel and
// ClassifyEntityCategory to one shape: the label a kind and a name build is
// classified the way the kind itself is, and a label with no name is the kind
// alone, with no trailing space.
func TestEntityLabelRoundTripsThroughTheClassifier(t *testing.T) {
	for _, kind := range []string{"Aggregate", "Release", "Manifest", "Recipe", "Component", "Feature", "FeatureRecipe"} {
		want, ok := ClassifyEntityKind(kind)
		if !ok {
			t.Fatalf("ClassifyEntityKind(%q) reported the kind uncovered", kind)
		}
		got, ok := ClassifyEntityCategory(EntityLabel(kind, "my-name"))
		if !ok || got != want {
			t.Errorf("ClassifyEntityCategory(EntityLabel(%q, ...)) = %v, %v; want %v, true", kind, got, ok, want)
		}
		if l := EntityLabel(kind, "my-name"); l != kind+" my-name" {
			t.Errorf("EntityLabel(%q, %q) = %q", kind, "my-name", l)
		}
	}
	if got := EntityLabel("Release", ""); got != "Release" {
		t.Errorf(`EntityLabel("Release", "") = %q, want "Release"`, got)
	}
}
