// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package catalog

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
)

// refusedPinnedLibYAML is a SchemaLibrary whose envelope is sound and whose
// content a catalog refuses: a schema entry carrying a keyword library content
// may not use. Its header declares the identity the refusal must keep.
func refusedPinnedLibYAML(name string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: SchemaLibrary
metadata:
  name: ` + name + `
  version: 1.0.0
spec:
  schemas:
    Storage:
      type: object
      $dynamicAnchor: node
`
}

// TestRefusedLockfilePinnedLibraryDeclaresItsIdentity pins that a lockfile-pinned
// SchemaLibrary refused for its content is reported with the kind, name and
// version its bytes declare. The refusal is recorded under the pinned reference
// rather than under a file, so the identity has to come from the bytes the fold
// held; without it the record matches no failing reference and is never promoted.
func TestRefusedLockfilePinnedLibraryDeclaresItsIdentity(t *testing.T) {
	ws := t.TempDir()
	pin := writePinnedSlot(t, ws, cacheUnderCatalogDir, "DbSizing:1.0.0", oci.MediaTypeSchemaLibrary, []byte(refusedPinnedLibYAML("DbSizing")))
	key := PinKey{Kind: "SchemaLibrary", URI: "DbSizing"}

	subject := NewLazyLookup(ws, cacheUnderCatalogDir, []string{ws}, nil)
	subject.SetPins(Pins{key: pin})

	var skipped []SkippedEntity
	captureNotices(t, subject, func() { skipped = subject.SkippedEntities() })

	if len(skipped) != 1 {
		t.Fatalf("want exactly the one refused pinned library, got %d: %+v", len(skipped), skipped)
	}
	got := skipped[0]
	if got.Path != pinnedSlotLabel(key) {
		t.Errorf("the refusal is keyed %q, want the pinned reference %q", got.Path, pinnedSlotLabel(key))
	}
	if got.Err == nil {
		t.Error("the refusal carries no reason")
	}
	if got.Kind != "SchemaLibrary" || got.Name != "DbSizing" || got.Version != "1.0.0" {
		t.Errorf("the refusal declares kind %q name %q version %q, want SchemaLibrary DbSizing 1.0.0", got.Kind, got.Name, got.Version)
	}
}

// refusedPinnedRecipeYAML is a Recipe whose header declares an identity and whose
// spec carries no output-bearing block, which envelope validation refuses.
func refusedPinnedRecipeYAML(name string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: ` + name + `
  version: 1.0.0
spec:
  capability: helm
  implements: core/` + name + `
`
}

// TestRefusedLockfilePinnedRecipeIsPromotedExactOrAbsent drives the promotion rule
// over refused pinned Recipes, which a reference can name: one refusal that
// matches the failing reference is promoted, and two that match it single out
// none. (A SchemaLibrary is never named by an entity reference, so its refusal
// is reported by identity but never singled out by SoleRefusalFor.)
func TestRefusedLockfilePinnedRecipeIsPromotedExactOrAbsent(t *testing.T) {
	ws := t.TempDir()
	pins := Pins{}
	for _, slot := range []struct{ uri, name string }{{"helm/alpha", "alpha"}, {"helm/beta", "beta"}, {"helm/twin", "alpha"}} {
		pins[PinKey{Kind: "Recipe", URI: slot.uri}] = writePinnedSlot(t, ws, cacheUnderCatalogDir, slot.uri+":1.0.0", oci.MediaTypeRecipe,
			bundleWith(t, map[string]string{"recipe.yaml": refusedPinnedRecipeYAML(slot.name)}))
	}

	t.Run("one refusal matches and is promoted", func(t *testing.T) {
		subject := NewLazyLookup(ws, cacheUnderCatalogDir, []string{ws}, nil)
		subject.SetPins(Pins{{Kind: "Recipe", URI: "helm/beta"}: pins[PinKey{Kind: "Recipe", URI: "helm/beta"}]})
		var skipped []SkippedEntity
		captureNotices(t, subject, func() { skipped = subject.SkippedEntities() })
		sole, ok := SoleRefusalFor(skipped, "helm/beta:1.0.0", "recipe")
		if !ok || sole.Path != pinnedSlotLabel(PinKey{Kind: "Recipe", URI: "helm/beta"}) {
			t.Fatalf("the pinned refusal was not promoted: ok=%v skipped=%+v", ok, skipped)
		}
	})

	t.Run("two refusals declaring the same identity promote none", func(t *testing.T) {
		subject := NewLazyLookup(ws, cacheUnderCatalogDir, []string{ws}, nil)
		subject.SetPins(pins)
		var skipped []SkippedEntity
		captureNotices(t, subject, func() { skipped = subject.SkippedEntities() })
		if len(skipped) != 3 {
			t.Fatalf("want three refused pinned Recipes, got %d: %+v", len(skipped), skipped)
		}
		if sole, ok := SoleRefusalFor(skipped, "helm/alpha:1.0.0", "recipe"); ok {
			t.Fatalf("two refusals match the reference, yet one was promoted: %+v", sole)
		}
	})
}
