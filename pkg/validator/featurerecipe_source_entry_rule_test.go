// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validator_test

import (
	"errors"
	"strings"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// featureRecipeWithSourceEntry is a FeatureRecipe that injects whatever its source
// entry says, so the rows below differ in the source entry and in nothing else.
func featureRecipeWithSourceEntry(source any) *types.FeatureRecipe {
	fr := newFeatureRecipe("helm")
	fr.Spec.InjectMapping = `{"env": {"X": "y"}}`
	fr.Spec.Source = source
	return fr
}

// TestValidateFeatureRecipe_SourceEntry_EmptyIsRefusedAtLoad holds the same rule
// the Recipe carries: an entry written and left empty is refused with the
// empty-source condition, positioned at the entry, and the two modes it is
// ambiguous between both load.
//
// The admitting rows keep the refusing row honest: a rule refusing every
// FeatureRecipe that writes a source, or every one at all, would pass it, and the
// absent entry is the mode the halt exists to tell the empty one apart from.
func TestValidateFeatureRecipe_SourceEntry_EmptyIsRefusedAtLoad(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		source  any
		refused bool
	}{
		{name: "an entry written and left empty", source: "", refused: true},
		{name: "no entry at all, which is sourceless mode", source: nil, refused: false},
		{name: "an entry naming a path, which is sourced mode", source: "./chart", refused: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := validator.ValidateFeatureRecipe(featureRecipeWithSourceEntry(tc.source), tFile)
			if !tc.refused {
				if err != nil {
					t.Fatalf("a declared authoring mode was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("a FeatureRecipe writing its source entry and leaving it empty was admitted")
			}
			t.Logf("emitted failure: %v", err)
			if !errors.Is(err, validator.ErrEmptySource()) {
				t.Fatalf("expected the empty-source condition, got %v", err)
			}
			var compiled *cerrors.CompilerError
			if !errors.As(err, &compiled) {
				t.Fatalf("expected a categorised failure carrying a position, got %T: %v", err, err)
			}
			if got := compiled.Source(); got.File != tFile || got.Locator != ".spec.source" {
				t.Errorf("the failure is positioned at %q; want the file %q at .spec.source", got.String(), tFile)
			}
			var shaped *validator.ValidationError
			if !errors.As(err, &shaped) {
				t.Fatalf("expected *validator.ValidationError through the chain, got %v", err)
			}
			if !strings.Contains(shaped.Error(), "FeatureRecipe "+tName+":"+tVer) {
				t.Errorf("message must name the FeatureRecipe: %q", shaped.Error())
			}
		})
	}
}

// TestValidateFeatureRecipe_SourceEntry_ReportedAheadOfTheValuesOverlayRule holds
// the order: a FeatureRecipe whose only fault is an empty source entry is told
// about the entry, not about the overlay an empty entry leaves with nothing to
// overlay.
func TestValidateFeatureRecipe_SourceEntry_ReportedAheadOfTheValuesOverlayRule(t *testing.T) {
	t.Parallel()

	fr := newFeatureRecipe("helm")
	fr.Spec.Source = ""
	fr.Spec.ValuesMapping = types.ValuesMapping{Inline: `{"image": "demo:1.0"}`}

	err := validator.ValidateFeatureRecipe(fr, tFile)
	if err == nil {
		t.Fatal("a FeatureRecipe writing an empty source entry beside a values overlay was admitted")
	}
	if !errors.Is(err, validator.ErrEmptySource()) {
		t.Fatalf("expected the empty-source condition ahead of the overlay rule, got %v", err)
	}
}
