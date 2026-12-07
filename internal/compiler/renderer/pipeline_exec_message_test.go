// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	frp "github.com/aggrega-ai/aggrega-cli/internal/compiler/featurerecipe_pipeline"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// TestPipelineStepFailureTopLineNamesTheStep proves the summary a pipeline step
// failure carries names the step and opens the contract detail, so the first
// line of the diagnostic says which step failed and why. The inner sentinel stays
// matchable, and an error with nothing beneath it keeps the generic summary.
func TestPipelineStepFailureTopLineNamesTheStep(t *testing.T) {
	t.Run("a step failure names the step and the cause", func(t *testing.T) {
		cause := errors.New("call \"step\": a nested sequence is not an expressible setting value\nsecond line of detail")
		walkErr := fmt.Errorf("%w: step %q (index %d) invoke: %w", frp.ErrPipelineStepFailed(), "configure-db", 2, cause)

		got := mapWalkError(walkErr, "router", true)

		var ce *cerrors.CompilerError
		if !errors.As(got, &ce) {
			t.Fatalf("want a CompilerError, got %T", got)
		}
		summary := ce.Message()
		if !strings.HasPrefix(summary, `node "router": `) {
			t.Errorf("summary %q must start with the node", summary)
		}
		if !strings.Contains(summary, `step "configure-db"`) {
			t.Errorf("summary %q must name the step", summary)
		}
		if !strings.Contains(summary, "a nested sequence is not an expressible setting value") {
			t.Errorf("summary %q must carry the first line of the cause", summary)
		}
		if strings.Contains(summary, "second line of detail") || strings.Contains(summary, "\n") {
			t.Errorf("summary %q must stop at the first line", summary)
		}
		if !errors.Is(got, frp.ErrPipelineStepFailed()) {
			t.Errorf("the inner sentinel must stay matchable: %v", got)
		}
	})

	t.Run("an error with nothing beneath it keeps the generic summary", func(t *testing.T) {
		got := mapWalkError(errors.New("bare failure"), "router", true)

		var ce *cerrors.CompilerError
		if !errors.As(got, &ce) {
			t.Fatalf("want a CompilerError, got %T", got)
		}
		if want := `node "router": pipeline step failed`; ce.Message() != want {
			t.Errorf("summary = %q, want %q", ce.Message(), want)
		}
	})
}
