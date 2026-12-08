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

// TestSelfInjectRulesCaptionEveryValue runs each self-delivery rule on a document
// with one fault and reads the finding as a message does: every value carries the
// caption that says what it is, and the mechanisms the other rules list are one
// captioned value rather than a run of bare words.
func TestSelfInjectRulesCaptionEveryValue(t *testing.T) {
	t.Parallel()

	catalog := selfDeliveryRuleCatalog()
	claimed := func(key string) deliveryBlock {
		return deliveryBlock{env: []any{verboseDelivery(key, "")}}
	}

	for _, tc := range []struct {
		name       string
		components []selfDeliveryComponent
		run        func(constraint.NormalizedView, *coordinateSet) ([]constraint.Objection, error)
		want       []string
	}{
		{
			name: "the permitted-mechanism rule",
			components: []selfDeliveryComponent{{
				name: "web", typ: selfDeliveryFileOnlyType,
				block: writtenBlock(mechanismDelivery{name: "env", keys: []string{"A"}}),
			}},
			run: func(v constraint.NormalizedView, c *coordinateSet) ([]constraint.Objection, error) {
				return constraint.RunOnNodeMechanisms[constraint.NormalizedView](nil, c, c, v, selfInjectMechanismAllowed)
			},
			want: []string{`of type "` + selfDeliveryFileOnlyType + `"`, `mechanism "env"`, `permitted "file"`},
		},
		{
			name: "the key-written-once rule",
			components: []selfDeliveryComponent{{
				name: "web", typ: selfDeliveryOpenType,
				block: writtenBlock(mechanismDelivery{name: "env", keys: []string{"A", "A"}}),
			}},
			run: func(v constraint.NormalizedView, c *coordinateSet) ([]constraint.Objection, error) {
				return constraint.RunOnNodeMechanisms[constraint.NormalizedView](nil, c, c, v, selfInjectKeyWrittenOnce)
			},
			want: []string{`mechanism "env"`, `key "A"`},
		},
		{
			name: "the key-also-on-a-connection rule",
			components: []selfDeliveryComponent{{
				name: "web", typ: selfDeliveryOpenType, socket: "db",
				block:       writtenBlock(mechanismDelivery{name: "env", keys: []string{"SHARED"}}),
				connections: []namedConnection{{alias: "primary", target: "cache", block: claimed("SHARED")}},
			}},
			run: func(v constraint.NormalizedView, c *coordinateSet) ([]constraint.Objection, error) {
				return constraint.RunOnNodeMechanismDeliveryKeys[constraint.NormalizedView](
					nil, c, c, c, v, selfInjectKeyNotAlsoOnAConnection)
			},
			want: []string{`mechanism "env"`, `key "SHARED"`, `socket "db"`, `alias "primary"`},
		},
		{
			name: "the key-on-two-mechanisms rule",
			components: []selfDeliveryComponent{{
				name: "web", typ: selfDeliveryOpenType,
				block: writtenBlock(
					mechanismDelivery{name: "env", keys: []string{"SHARED"}},
					mechanismDelivery{name: "arg", keys: []string{"SHARED"}}),
			}},
			run: func(v constraint.NormalizedView, c *coordinateSet) ([]constraint.Objection, error) {
				return constraint.RunOnNodeMechanismDeliveryKeys[constraint.NormalizedView](
					nil, c, c, c, v, selfInjectKeyNotOnTwoMechanisms)
			},
			want: []string{`mechanism "env"`, `key "SHARED"`, `other mechanisms "arg"`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			na := normalized(t, selfDeliveryAggregate(tc.components...))
			view := newNormalizedView(na, nil, catalog, nil)
			objections, err := tc.run(view, newCoordinateSet(view))
			if err != nil {
				t.Fatalf("the rule's walk returned an error: %v", err)
			}
			if len(objections) == 0 {
				t.Fatal("the rule raised nothing on a document with its fault")
			}
			if got := objections[0].RenderedDetail(); !equalStrings(got, tc.want) {
				t.Errorf("rendered detail = %q; want %q", got, tc.want)
			}
		})
	}
}

// TestSelfInjectLocatorEndsAtTheNamedMechanism holds each self-delivery finding
// to the authored element it is about: the mechanism's block for the rules about
// a mechanism, and the key under it for the rules about a key.
func TestSelfInjectLocatorEndsAtTheNamedMechanism(t *testing.T) {
	t.Parallel()

	catalog := selfDeliveryRuleCatalog()
	na := normalized(t, selfDeliveryAggregate(selfDeliveryComponent{
		name: "web", typ: selfDeliveryFileOnlyType,
		block: writtenBlock(mechanismDelivery{name: "env", keys: []string{"A", "A"}}),
	}))
	view := newNormalizedView(na, nil, catalog, nil)
	c := newCoordinateSet(view)

	allowed, err := constraint.RunOnNodeMechanisms[constraint.NormalizedView](nil, c, c, view, selfInjectMechanismAllowed)
	if err != nil {
		t.Fatalf("the mechanism walk returned an error: %v", err)
	}
	if got := locatorsOf(allowed); !equalStrings(got, []string{".spec.components.web.inject.env"}) {
		t.Errorf("permitted-mechanism locators = %v; want the mechanism as authored", got)
	}
	once, err := constraint.RunOnNodeMechanisms[constraint.NormalizedView](nil, c, c, view, selfInjectKeyWrittenOnce)
	if err != nil {
		t.Fatalf("the mechanism walk returned an error: %v", err)
	}
	if got := locatorsOf(once); !equalStrings(got, []string{".spec.components.web.inject.env"}) {
		t.Errorf("key-written-once locators = %v; want the mechanism's block, which holds the key", got)
	}
}
