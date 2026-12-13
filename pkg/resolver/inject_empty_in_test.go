// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAnInjectEntryWithAnEmptyInHalts: an entry written with `in: ""` names
// nothing to deliver under, so the build halts under the condition naming it, on a
// component's own block and on a connection alike, instead of the delivery being
// dropped. The entry is named in the detail by its position in the list.
func TestAnInjectEntryWithAnEmptyInHalts(t *testing.T) {
	t.Parallel()

	emptyIn := map[string]any{"in": "", "value": "x"}
	own := aggregateWithOwnBlock(&types.InjectBlock{Env: []any{deliveryEntry("OK", "v", ""), emptyIn}})
	connection := connectionAggregate([]namedConnection{
		{alias: "primary", target: "cache", block: deliveryBlock{env: []any{
			map[string]any{"in": "", "from": "password"},
		}}},
	})
	for name, agg := range map[string]*types.Aggregate{"a component's own block": own, "a connection": connection} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			errs, err := RunGuards(nil, normalized(t, agg), nil, "release.yaml", injectCatalog(t), nil, nil)
			if err != nil {
				t.Fatalf("the suite returned an error: %v", err)
			}
			var found *ResolverError
			for _, e := range errs {
				if errors.Is(e, ErrInjectEntryNamesNoKey()) {
					found = e
				}
			}
			if found == nil {
				t.Fatalf("an empty in: must halt under inject-entry-names-no-key; findings: %v", errs)
			}
			if short, _ := cerrors.ShortCodeOf(found); short == "" || short != shortCodeOf(t, ErrInjectEntryNamesNoKey()) {
				t.Errorf("short code = %q", short)
			}
		})
	}

	objections := deliveryObjections(t, own, nil, injectDeliveryEntryNamesAKey)
	if len(objections) != 1 {
		t.Fatalf("objections = %d, want 1", len(objections))
	}
	if detail := objections[0].Detail(); len(detail) != 2 || detail[0] != "env" || detail[1] != "entry 2" {
		t.Errorf("detail = %q, want the mechanism and the entry's position", detail)
	}

	control := aggregateWithOwnBlock(&types.InjectBlock{Env: []any{deliveryEntry("OK", "v", "")}})
	if got := deliveryObjections(t, control, nil, injectDeliveryEntryNamesAKey); len(got) != 0 {
		t.Errorf("an entry with a key must not be reported; got %d", len(got))
	}
}

func shortCodeOf(t *testing.T, condition error) string {
	t.Helper()
	short, ok := cerrors.ShortCodeOf(condition)
	if !ok {
		t.Fatal("the condition carries no short code")
	}
	return short
}
