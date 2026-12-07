// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/entitykind"
)

// handWrittenKinds names the kinds whose Go type is not generated from a
// schema, each with its reason. Every kind is generated today, so it is empty.
var handWrittenKinds = map[string]string{}

// TestEveryEntityKindHasAGeneratedTypeOrIsDeclaredHandWritten binds kindSources
// to the entity-kind vocabulary: every generated type name is a kind, and every
// kind is generated or named in handWrittenKinds with a reason.
func TestEveryEntityKindHasAGeneratedTypeOrIsDeclaredHandWritten(t *testing.T) {
	kinds := map[string]bool{}
	for _, k := range entitykind.Kinds() {
		kinds[string(k)] = true
	}
	if len(kinds) == 0 {
		t.Fatal("entitykind.Kinds() is empty")
	}

	generated := map[string]bool{}
	for outFile, src := range kindSources {
		if !kinds[src.typeName] {
			t.Errorf("kindSources[%q] generates type %q, which is not an entity kind", outFile, src.typeName)
		}
		generated[src.typeName] = true
	}
	for k := range kinds {
		reason, handWritten := handWrittenKinds[k]
		switch {
		case generated[k] && handWritten:
			t.Errorf("kind %q is generated and also declared hand-written", k)
		case !generated[k] && !handWritten:
			t.Errorf("kind %q has no kindSources entry and is not declared hand-written; add one", k)
		case handWritten && reason == "":
			t.Errorf("kind %q is declared hand-written without a reason", k)
		}
	}
	for k := range handWrittenKinds {
		if !kinds[k] {
			t.Errorf("handWrittenKinds key %q is not an entity kind", k)
		}
	}
}
