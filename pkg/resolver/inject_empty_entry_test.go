// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// emptyFromDelivery is a delivery entry whose `from:` is written and empty.
func emptyFromDelivery(deliveryKey string) map[string]any {
	return map[string]any{"in": deliveryKey, "from": ""}
}

// TestAnEmptyFromOnAConnectionHalts: a connection's entry reading from the empty
// key names a key its target does not publish, so the build halts under the
// invalid-inject-key condition with the empty key in the detail, instead of the
// consumer being built without the delivery it wrote.
func TestAnEmptyFromOnAConnectionHalts(t *testing.T) {
	t.Parallel()

	agg := connectionAggregate([]namedConnection{
		{alias: "primary", target: "cache", block: deliveryBlock{env: []any{emptyFromDelivery("DB_HOST")}}},
	})
	errs, err := RunGuards(nil, normalized(t, agg), nil, "release.yaml", injectCatalog(t), nil, nil)
	if err != nil {
		t.Fatalf("the suite returned an error: %v", err)
	}
	var found *ResolverError
	for _, e := range errs {
		if errors.Is(e, ErrInvalidInjectKey()) {
			found = e
		}
	}
	if found == nil {
		t.Fatalf("an empty from: on a connection must halt under invalid-inject-key; findings: %v", errs)
	}
	if short, _ := cerrors.ShortCodeOf(found); short == "" || short != shortCodeOf(t, ErrInvalidInjectKey()) {
		t.Errorf("short code = %q, want the invalid-inject-key condition's", short)
	}

	view := newNormalizedView(normalized(t, agg), nil, injectCatalog(t), nil)
	objections, err := constraint.RunOnEdges[constraint.NormalizedView](
		nil, newCoordinateSet(view), view, connectionInjectReferenceIsPublished)
	if err != nil {
		t.Fatalf("the connection walk returned an error: %v", err)
	}
	if len(objections) != 1 {
		t.Fatalf("objections = %d, want 1", len(objections))
	}
	if detail := objections[0].Detail(); len(detail) < 3 || detail[0] != "env" || detail[1] != "DB_HOST" || detail[2] != "" {
		t.Errorf("the detail must name the mechanism, the delivery key and the empty key; got %q", detail)
	}
}

// TestAnEmptyFromInAComponentsOwnInjectBlockStaysNoReference is the unchanged
// half: the component's own injection block reads an empty from: as no reference
// to a published key, as it always has.
func TestAnEmptyFromInAComponentsOwnInjectBlockStaysNoReference(t *testing.T) {
	t.Parallel()

	agg := selfInjectAggregate(socketWebType, deliveryBlock{env: []any{emptyFromDelivery("DB_HOST")}})
	view := newNormalizedView(normalized(t, agg), nil, injectCatalog(t), nil)
	if key, isReference := view.AuthoredInjectProvidesReference("web", "env", "DB_HOST"); isReference {
		t.Errorf("an empty from: in a component's own block must read as no reference; got %q", key)
	}
	objections, err := constraint.RunOnNodeMechanismDeliveryKeys[constraint.NormalizedView](
		nil, newCoordinateSet(view), newCoordinateSet(view), newCoordinateSet(view), view, selfInjectReferenceIsPublished)
	if err != nil {
		t.Fatalf("the delivery-key walk returned an error: %v", err)
	}
	if len(objections) != 0 {
		t.Errorf("the self-delivery rule must report nothing for an empty from:; got %d", len(objections))
	}
}
