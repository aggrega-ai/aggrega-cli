// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"fmt"
	"strings"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// eachPolicyCondition runs body as a parallel subtest, named by its registered
// code, for every condition refusing the output an attached transform plugin
// returned. It walks the policy set itself rather than a transcription of it, so
// a condition added to the set is covered with nothing to remember.
func eachPolicyCondition(t *testing.T, body func(t *testing.T, condition error)) {
	t.Helper()
	conditions := policyConditions()
	if len(conditions) == 0 {
		t.Fatal("the policy set is empty, so every row would be vacuous")
	}
	for _, condition := range conditions {
		condition := condition
		code, ok := cerrors.CodeOf(condition)
		if !ok {
			t.Errorf("a policy-set entry carries no registered code, so nothing can resolve it: %v", condition)
			continue
		}
		t.Run(code, func(t *testing.T) {
			t.Parallel()
			body(t, condition)
		})
	}
}

// A refusal of a transform plugin's returned output names the plugin's policy as
// the concern, because whoever maintains the attached plugin or its policy is
// who must act; the printed head carries the policy category and the
// condition's own short code. Each condition is raised through a plain wrap, the
// way the annotation and label transform stages raise it.
func TestRefusedPluginOutputPrintsThePolicyHead(t *testing.T) {
	t.Parallel()
	eachPolicyCondition(t, func(t *testing.T, condition error) {
		short, ok := cerrors.ShortCodeOf(condition)
		if !ok {
			t.Fatalf("condition %v carries no short code", condition)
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

// The envelope a refused plugin output is rendered from carries the policy
// category through the category accessor, and an unrelated error gets none.
func TestPolicyEnvelopeCategoryThroughAccessor(t *testing.T) {
	t.Parallel()
	eachPolicyCondition(t, func(t *testing.T, condition error) {
		ce, ok := familyFailureEnvelope(fmt.Errorf("wrapped: %w", condition))
		if !ok || ce.Category() != cerrors.PolicyError {
			t.Fatalf("category = %v (matched %v), want %s", ce, ok, cerrors.PolicyError)
		}
	})
	if _, ok := familyFailureEnvelope(fmt.Errorf("no condition")); ok {
		t.Error("an error naming no policy condition was matched")
	}
}
