// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"strings"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/recipepin"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// requireNoCategory asserts err is a compiler diagnostic that carries no
// authoring category and renders no category bracket: a fault in the compiler
// itself has no author to route a reader to.
func requireNoCategory(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: no halt", name)
	}
	var ce *cerrors.CompilerError
	if !errors.As(err, &ce) {
		t.Fatalf("%s: halted with %T, want a *CompilerError", name, err)
	}
	if got := ce.Category(); got != "" {
		t.Errorf("%s: filed under %q, want no category", name, got)
	}
	headed := cerrors.HeadedCauseChain(err)
	for _, c := range []cerrors.Category{cerrors.CatalogError, cerrors.DeveloperError} {
		if strings.Contains(headed, "["+string(c)) {
			t.Errorf("%s: the one-line form carries a [%s] bracket: %s", name, c, headed)
		}
	}
}

// TestIncompleteCheckInputsHaltCarriesNoCategory drives the halts that say the
// fault is the compiler's rather than a document's, and holds each to the absent
// category.
func TestIncompleteCheckInputsHaltCarriesNoCategory(t *testing.T) {
	t.Parallel()

	requireNoCategory(t, "incompleteInputsHalt",
		incompleteInputsHalt(cerrors.SourceLocation{File: "fr.yaml"}, "the rules could not be checked"))

	input := RendererInput{
		RecordedPins: recipepin.Lookup{"doc.yaml": recipepin.Pins{
			LocalSourceDigests: []types.LocalSourceDigest{{Path: "a", Digest: "sha256:00"}},
		}},
		CatalogLookup: resolver.CatalogLookup{},
	}
	requireNoCategory(t, "checkLocalSourcePins without a reader", checkLocalSourcePins(input, "doc.yaml"))
}

// TestBoundaryContextWithoutReleaseCarriesNoCategory holds the boundary context
// built without a Release to the absent category.
func TestBoundaryContextWithoutReleaseCarriesNoCategory(t *testing.T) {
	t.Parallel()

	_, err := buildBoundaryContext(nil, "p", &types.IRGraph{}, nil, nil, nil, "")
	requireNoCategory(t, "buildBoundaryContext", err)
}
