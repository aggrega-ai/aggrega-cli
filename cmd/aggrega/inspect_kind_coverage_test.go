// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/entitykind"
)

// TestEveryEntityKindIsRenderedOrNamedNonStandalone binds the inspect dispatch
// tables to the entity-kind vocabulary: every kind is a key of kindRenderers or
// of nonStandalone and never of both, and every key of either table is a kind.
func TestEveryEntityKindIsRenderedOrNamedNonStandalone(t *testing.T) {
	kinds := map[string]bool{}
	for _, k := range entitykind.Kinds() {
		kinds[string(k)] = true
	}
	if len(kinds) == 0 {
		t.Fatal("entitykind.Kinds() is empty")
	}

	matched := 0
	for k := range kinds {
		_, rendered := kindRenderers[k]
		_, embedded := nonStandalone[k]
		switch {
		case rendered && embedded:
			t.Errorf("kind %q is in both kindRenderers and nonStandalone", k)
		case !rendered && !embedded:
			t.Errorf("kind %q is in neither kindRenderers nor nonStandalone; add a renderer or name it non-standalone", k)
		default:
			matched++
		}
	}
	for k := range kindRenderers {
		if !kinds[k] {
			t.Errorf("kindRenderers key %q is not an entity kind", k)
		}
	}
	for k := range nonStandalone {
		if !kinds[k] {
			t.Errorf("nonStandalone key %q is not an entity kind", k)
		}
	}
	if want := len(kindRenderers) + len(nonStandalone); matched != want {
		t.Errorf("matched %d kinds, but the two tables hold %d keys", matched, want)
	}
}
