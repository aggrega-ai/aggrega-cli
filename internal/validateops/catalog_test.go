// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validateops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// TestValidateCatalogReportsEmptySourceRecipe runs the whole-catalog scope over a
// catalog holding one Recipe that writes its source entry and leaves it empty,
// and asserts the scope refuses it with the condition the per-entity scope and a
// build raise for the same document, rather than reporting a clean catalog. A
// control Recipe declaring a source passes, so the refusal is caused by the
// empty entry alone.
func TestValidateCatalogReportsEmptySourceRecipe(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name       string
		sourceLine string
		wantEmpty  bool
	}{
		{name: "an entry written and left empty", sourceLine: "  source: \"\"\n", wantEmpty: true},
		{name: "a source naming a path", sourceLine: "  source: ./chart\n"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			ws := t.TempDir()
			catalogDir := filepath.Join(ws, "catalog")
			if err := os.MkdirAll(catalogDir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			doc := "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: server-recipe\n  version: \"1.0.0\"\nspec:\n  capability: helm\n  implements: core/server\n" + row.sourceLine
			if err := os.WriteFile(filepath.Join(catalogDir, "recipe.yaml"), []byte(doc), 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
			res, err := ValidateCatalog(t.Context(), ws, ".aggrega/cache", []string{catalogDir}, nil, nil)
			if !row.wantEmpty {
				if err != nil || !res.Valid {
					t.Fatalf("the control must pass the whole-catalog check; valid=%v err=%v", res.Valid, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("catalog validation passed over an empty-source Recipe; result=%+v", res)
			}
			if !errors.Is(err, validator.ErrEmptySource()) {
				t.Fatalf("want the empty-source condition, got: %v", err)
			}
		})
	}
}
