// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// pluginOutputRefusals are the conditions that refuse the output an attached
// transform plugin returned. Each is raised through a plain wrap, the way the
// annotation and label transform stages raise it.
var pluginOutputRefusals = map[string]error{
	"annotation-injection-rejected":         pipeline.ErrAnnotationInjectionRejected(),
	"annotation-injection-duplicate-target": pipeline.ErrAnnotationInjectionDuplicateTarget(),
	"mutator-patch-rejected":                topology.ErrMutatorPatchRejected(),
}

// A refusal of a transform plugin's returned output names the plugin's policy as
// the concern, because whoever maintains the attached plugin or its policy is
// who must act; the printed head carries the policy category and the
// condition's own short code.
func TestRefusedPluginOutputPrintsThePolicyHead(t *testing.T) {
	t.Parallel()
	for name, condition := range pluginOutputRefusals {
		condition := condition
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			short, ok := cerrors.ShortCodeOf(condition)
			if !ok {
				t.Fatalf("condition %q carries no short code", name)
			}
			err := fmt.Errorf("transform stage: %w: one fault", condition)
			got := formatCompilerError(err)
			want := "[" + string(cerrors.PolicyError) + " " + short + "]"
			if !strings.HasPrefix(got, want) {
				t.Fatalf("head does not open with the policy category\n want prefix: %s\n got:         %s", want, got)
			}
			if n := strings.Count(got, "one fault"); n != 1 {
				t.Errorf("occurrence text appears %d times, want 1:\n%s", n, got)
			}
		})
	}
}

// The envelope a refused plugin output is rendered from carries the policy
// category through the category accessor, and an unrelated error gets none.
func TestPolicyEnvelopeCategoryThroughAccessor(t *testing.T) {
	t.Parallel()
	for name, condition := range pluginOutputRefusals {
		condition := condition
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ce, ok := familyFailureEnvelope(fmt.Errorf("wrapped: %w", condition))
			if !ok || ce.Category() != cerrors.PolicyError {
				t.Fatalf("category = %v (matched %v), want %s", ce, ok, cerrors.PolicyError)
			}
		})
	}
	if _, ok := familyFailureEnvelope(fmt.Errorf("no condition")); ok {
		t.Error("an error naming no policy condition was matched")
	}
}
