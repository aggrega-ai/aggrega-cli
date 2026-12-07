// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/compactform"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
	"go.yaml.in/yaml/v3"
)

// TestTheTerminalStatesAPillarBodyCompileFailureOnce holds the terminal's
// rendering of a refused schema pillar body to stating the compact-form failure
// once, whether the refusal's sentence or a caused-by frame carries it.
func TestTheTerminalStatesAPillarBodyCompileFailureOnce(t *testing.T) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte("infra:\n  port: { type: object, min: 5 }\n"), &doc); err != nil {
		t.Fatalf("parse the body: %v", err)
	}
	refusal := validator.ValidateSchemaPillars("Component", "core/bad-body", "fixtures/bad-body.yaml", "", doc.Content[0], nil)
	var compileErr *compactform.CompileError
	if !errors.As(refusal, &compileErr) {
		t.Fatalf("the body must fail to compile for this fixture to mean anything; got: %v", refusal)
	}
	out := formatCompilerError(refusal)
	if n := strings.Count(out, compileErr.Error()); n != 1 {
		t.Errorf("the terminal states the compact-form failure %d times, want once:\n%s", n, out)
	}
}

// TestTheTerminalNamesAPillarBodyRefusalByItsOwnCondition holds the condition a
// refused schema pillar body is reported under to the refusal's own, not the
// compact-form failure's beneath it: the head's short code is the first identity
// the chain names, and the refusal's is the one the head must carry.
func TestTheTerminalNamesAPillarBodyRefusalByItsOwnCondition(t *testing.T) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte("infra:\n  port: { type: object, min: 5 }\n"), &doc); err != nil {
		t.Fatalf("parse the body: %v", err)
	}
	refusal := validator.ValidateSchemaPillars("Component", "core/bad-body", "fixtures/bad-body.yaml", "", doc.Content[0], nil)
	want, ok := cerrors.ShortCodeOf(validator.ErrSchemaPillarBodyCompile())
	if !ok || want == "" {
		t.Fatal("the refusal's condition carries no short code, so the assertion would be vacuous")
	}
	if got, _ := cerrors.ShortCodeOf(refusal); got != want {
		t.Errorf("the refusal reports short code %q, want its own %q", got, want)
	}
	if head := "[CATALOG_ERROR " + want + "]"; !strings.Contains(formatCompilerError(refusal), head) {
		t.Errorf("the terminal's head lacks %s:\n%s", head, formatCompilerError(refusal))
	}
}
