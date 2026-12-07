// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestArtifactsWalkWithoutAPresentationHalts proves a render that was handed the
// graph's presentation and reaches the artifacts walk holding neither the node's
// presentation nor an attachment owner halts as the compiler's own fault, instead
// of walking with no pillar rule behind it and shipping an undeclared reference as
// a placeholder. A render whose input was assembled without the graph's
// presentation is not refused.
func TestArtifactsWalkWithoutAPresentationHalts(t *testing.T) {
	build := func(supplied bool) (*stubArtifactsEmitter, *PhaseBState, error) {
		tmplCtx, state, nodeCtx := newArtifactsCtx()
		resetArtifacts(state)
		state.Recipe.Spec.Artifacts.Set("cm.yaml", types.ArtifactEntry{Inline: "kind: {{ .workload }}\n"})
		state.callerPresentationSupplied = supplied
		emitter := &stubArtifactsEmitter{}
		err := phaseB3(context.Background(), tmplCtx, state, emitter, nodeCtx)
		return emitter, state, err
	}

	emitter, state, err := build(true)
	var compilerErr *cerrors.CompilerError
	if !errors.As(err, &compilerErr) {
		t.Fatalf("the walk returned %v, want the compiler's internal-error halt", err)
	}
	if compilerErr.Category() != cerrors.CatalogError {
		t.Errorf("the halt is filed under %v, want %v", compilerErr.Category(), cerrors.CatalogError)
	}
	if got := compilerErr.Source().File; got != state.RecipePath {
		t.Errorf("the halt is positioned at %q, want the Recipe %q", got, state.RecipePath)
	}
	if len(emitter.got.Entries) != 0 || len(state.EmittedFiles) != 0 {
		t.Errorf("a refused walk still projected %d entr(ies) and %d file(s)", len(emitter.got.Entries), len(state.EmittedFiles))
	}

	emitter, _, err = build(false)
	if err != nil {
		t.Fatalf("an input assembled without the graph's presentation was refused: %v", err)
	}
	if len(emitter.got.Entries) != 1 {
		t.Errorf("the unrefused walk projected %d entr(ies), want 1", len(emitter.got.Entries))
	}
}
