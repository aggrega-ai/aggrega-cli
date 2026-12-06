// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/compactform"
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
