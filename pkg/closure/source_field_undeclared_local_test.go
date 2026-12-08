// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package closure_test

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// descendUndeclaredLocalField resolves a Recipe whose source.version reads
// `.locals.nope` while the block declares only `base`.
func descendUndeclaredLocalField(t *testing.T) error {
	t.Helper()
	uri := "x:1.0.0"
	r := makeRecipe(uri, helmSource(`{{ .locals.nope }}`))
	r.Spec.Locals.Set("base", "svc")
	loader := &fakeRecipeLoader{recipes: map[string]*types.Recipe{uri: r}}
	cl := closure.Closure{Entities: []closure.ResolvedRef{{URI: uri, KindHint: "recipe"}}}
	_, err := closure.DescendRecipeSources(usedFromClosure(cl), cl, loader, &fakeSourceResolver{}, "/ws", ".aggrega/cache")
	return err
}

// TestSourceFieldReadingAnUndeclaredLocalHaltsWithTheNamingCondition: a source
// field that reads a key the locals block does not declare halts with the
// condition a build gives for the same read, and still answers the umbrella
// lock-time condition.
func TestSourceFieldReadingAnUndeclaredLocalHaltsWithTheNamingCondition(t *testing.T) {
	t.Parallel()
	err := descendUndeclaredLocalField(t)
	if !errors.Is(err, closure.ErrLocalsUnknownReference()) {
		t.Fatalf("an undeclared local read by a source field should halt with the naming condition; got %v", err)
	}
	if !errors.Is(err, closure.ErrSourceTemplateAtLockTime()) {
		t.Fatalf("the halt should still answer the lock-time umbrella condition; got %v", err)
	}
}

// TestSourceFieldUndeclaredLocalMessageNamesKeyAndField: the diagnostic names the
// key read, the field reading it and the declared keys.
func TestSourceFieldUndeclaredLocalMessageNamesKeyAndField(t *testing.T) {
	t.Parallel()
	msg := descendUndeclaredLocalField(t).Error()
	for _, want := range []string{`".locals.nope"`, "x:1.0.0.spec.source.version", `declares no "nope"`, ".locals.base"} {
		if !contains(msg, want) {
			t.Errorf("the diagnostic omits %q; got %v", want, msg)
		}
	}
}
