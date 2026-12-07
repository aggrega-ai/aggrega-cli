// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compilerops

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// placementGroup is the failure a pull's topology construction raises when
// components are placed in no boundary: a group whose own text is a header and a
// count, over findings that each carry the remedy.
func placementGroup() *resolver.MultiResolverError {
	finding := func(entity string) *resolver.ResolverError {
		return &resolver.ResolverError{
			Entity: entity, Field: ".spec.components",
			Message: "named in no boundary",
			Advice:  "Name it under a boundary's `components`.",
			Err:     topology.ErrUnplacedComponent(),
		}
	}
	return &resolver.MultiResolverError{
		Entity: "component placement", Summary: "2 placement violation(s)",
		Sentinel:   topology.ErrUnplacedComponent(),
		Violations: []*resolver.ResolverError{finding("Aggregate a"), finding("Aggregate b")},
	}
}

// TestFailureTextStatesEachFindingOfAGroupWithItsRemedy pins that a failure
// leading with a group answers with every finding as it is composed, remedy
// included, and not with the group's header and count alone.
func TestFailureTextStatesEachFindingOfAGroupWithItsRemedy(t *testing.T) {
	t.Parallel()
	group := placementGroup()
	wrapped := cerrors.Wrap(group, cerrors.OpsError, cerrors.SourceLocation{}, "topology construction")
	for name, failure := range map[string]error{"bare": group, "under a frame": wrapped} {
		got := FailureText(failure)
		if name == "under a frame" {
			// A join beneath an envelope is that envelope's detail, as the
			// terminal prints it, so only the chain is promised here.
			if !strings.Contains(got, "topology construction") {
				t.Errorf("%s: %q lacks the frame", name, got)
			}
			continue
		}
		for _, v := range group.Violations {
			if !strings.Contains(got, v.Error()) || !strings.Contains(got, v.Advice) {
				t.Errorf("%s: %q lacks the finding %q with its remedy", name, got, v.Error())
			}
		}
		if strings.Count(got, "\n") != 2 {
			t.Errorf("%s: want the header and one line per finding, got %q", name, got)
		}
	}
}

// TestFailureTextCarriesTheCauseChainOfASingleFailure pins that a failure
// leading with no join answers with every link, not the outer frame alone.
func TestFailureTextCarriesTheCauseChainOfASingleFailure(t *testing.T) {
	t.Parallel()
	cause := errors.New("the specific fault")
	failure := cerrors.Wrap(cause, cerrors.OpsError, cerrors.SourceLocation{}, "outer frame")
	if got, want := FailureText(failure), cerrors.CauseChain(failure); got != want || !strings.Contains(got, cause.Error()) {
		t.Errorf("FailureText = %q; want the chain %q", got, want)
	}
	if FailureText(nil) != "" || FailureAnswer(nil) != nil {
		t.Error("a nil failure must stay nil")
	}
}

// TestFailureAnswerCarriesTheComposedText pins that the answer's text is the
// composition of the failure it was made from.
func TestFailureAnswerCarriesTheComposedText(t *testing.T) {
	t.Parallel()
	group := placementGroup()
	if got, want := FailureAnswer(group).Error(), FailureText(group); got != want {
		t.Errorf("answer text %q differs from FailureText %q", got, want)
	}
}

// TestFailureAnswerKeepsTheConditionReachable pins that the condition the
// original failure names stays reachable through the answer's chain.
func TestFailureAnswerKeepsTheConditionReachable(t *testing.T) {
	t.Parallel()
	if !errors.Is(FailureAnswer(placementGroup()), topology.ErrUnplacedComponent()) {
		t.Error("the condition is not reachable through the answer")
	}
}
