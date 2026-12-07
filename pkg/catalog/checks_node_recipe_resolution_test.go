// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package catalog

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestNoRecipeHaltNamesTheBaseTypesRecipe drives the rule that every component
// instance resolves to a Recipe over an instance whose type no Recipe implements
// but whose base type one does. The halt must name that Recipe as a candidate and
// say the type itself maps to none; a type with no implementing ancestor keeps
// the sentence it always had. The Recipe lookup itself stays ancestry-agnostic:
// only the diagnostic reads the extends chain.
//
// 🔴 PLANTED DEFECT: in the rule (checks_node_recipe_resolution.go), drop the
// base-type detail: the first row reddens on the missing Recipe.
func TestNoRecipeHaltNamesTheBaseTypesRecipe(t *testing.T) {
	t.Parallel()
	load := func(withBaseRecipe bool) *Catalog {
		ws := t.TempDir()
		cd := filepath.Join(ws, "catalog")
		writeCatalogFile(t, cd, "base.yaml", ancestryBaseCompYAML)
		writeCatalogFile(t, cd, "mid.yaml", ancestryMidCompYAML)
		writeCatalogFile(t, cd, "leaf.yaml", ancestryLeafCompYAML)
		writeCatalogFile(t, cd, "recipe-other.yaml", ancestryOtherRecipeYAML)
		if withBaseRecipe {
			writeCatalogFile(t, cd, "recipe-base.yaml", ancestryBaseRecipeYAML)
		}
		c, err := LoadAll(ws, cd)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		return c
	}
	const leaf = "enterprise/ancestry/leaf:1.0.0"
	const baseRecipe = "compose/ancestry-base:1.0.0"
	const noAncestorAdvice = "no recipe in the catalog implements this type; write one, then map the type to it"
	const baseTypeAdvice = "no recipe implements this type itself, and a recipe implementing a type it extends is " +
		"not chosen for it; map this type to one of those recipes, or write one"

	t.Run("a Recipe implements a type the instance extends", func(t *testing.T) {
		o := noRecipeObjection(t, load(true), leaf)
		if o.Advice() != baseTypeAdvice {
			t.Errorf("the finding must advise %q; got %q", baseTypeAdvice, o.Advice())
		}
		detail := strings.Join(o.Detail(), " ")
		if !strings.Contains(detail, baseRecipe) {
			t.Errorf("the finding must name the base type's Recipe %q; got detail %v", baseRecipe, o.Detail())
		}
		if strings.Contains(detail, "recipes implementing it") {
			t.Errorf("no Recipe implements the type itself, so none may be offered as implementing it; got %v", o.Detail())
		}
	})

	t.Run("no Recipe implements the type or a type it extends", func(t *testing.T) {
		o := noRecipeObjection(t, load(false), leaf)
		if o.Advice() != noAncestorAdvice {
			t.Errorf("the finding must advise %q; got %q", noAncestorAdvice, o.Advice())
		}
		if strings.Contains(strings.Join(o.Detail(), " "), "extends") {
			t.Errorf("no base type has a Recipe, so none may be named; got %v", o.Detail())
		}
	})
}

// noRecipeObjection runs the rule over one instance of componentType no Manifest
// mapping reaches, with the resolution c computes for it, and returns its one
// objection.
func noRecipeObjection(t *testing.T, c *Catalog, componentType string) constraint.Objection {
	t.Helper()
	resolution := c.nodeRecipeResolution(&types.Manifest{}, "store", componentType, c.componentOfType, c.ComponentAncestry)
	v := resolutionView{node: "store", componentType: componentType, resolution: resolution}
	objections, err := constraint.RunOnNodes(context.Background().Err, v, constraint.TopologyView(v), NodeResolvesToARecipe)
	if err != nil {
		t.Fatalf("the walk over an uncancelled signal returned %v", err)
	}
	if len(objections) != 1 {
		t.Fatalf("an unmapped instance must be reported once; got %d objection(s)", len(objections))
	}
	if !errors.Is(objections[0].Sentinel(), ErrNoRecipeResolved()) {
		t.Fatalf("expected ErrNoRecipeResolved; got %v", objections[0].Sentinel())
	}
	return objections[0]
}
