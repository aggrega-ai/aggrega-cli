// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestSelfInjectForbiddenLocatesTheKeyTheFrameworkNames pins the locator of the
// forbidden self-injection finding to the authored key the framework declares.
//
// The instance is of a type that permits no delivery and writes an injection
// block, so the rule raises. The finding is positioned at the block's key; that
// segment must be the key the framework names, so a rule that branches on the
// same word and a finding that points at it cannot drift apart.
func TestSelfInjectForbiddenLocatesTheKeyTheFrameworkNames(t *testing.T) {
	t.Parallel()

	instance := types.ComponentInstance{
		Type:   "core/datastore/postgres", // declares no injection allowlist
		Inject: &types.InjectBlock{},
	}

	objections, err := constraint.RunOnNodes[constraint.NormalizedView](
		nil,
		selfInjectNodes{node: constraint.NodeInstance{ID: "db", AuthoredName: "db"}},
		selfInjectView{node: "db", instance: instance, catalog: selfInjectCatalog()},
		selfInjectBlockAllowed,
	)
	if err != nil {
		t.Fatalf("the declared rule's traversal returned an error: %v", err)
	}
	if len(objections) != 1 {
		t.Fatalf("the declared rule raised %d objection(s); want exactly 1", len(objections))
	}
	if !errors.Is(objections[0].Sentinel(), ErrSelfInjectForbidden()) {
		t.Fatalf("the objection carries %v; want the forbidden-self-injection rule", objections[0].Sentinel())
	}

	want := ".spec.components.db." + constraint.AuthoredKeyInject
	if got := objections[0].Locator(); got != want {
		t.Errorf("the locator = %q; want %q.\n"+
			"INVARIANT: the finding is positioned at the authored key the framework declares.\n"+
			"CONSEQUENCE: a finding positioned at a spelling of its own can drift from the key the rule reads.", got, want)
	}
}
