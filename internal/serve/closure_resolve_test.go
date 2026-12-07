// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
)

// refusedRecipeFixture is a Recipe whose header declares an identity and whose
// spec carries no output-bearing block, so the catalog refuses it at load.
func refusedRecipeFixture(name string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: ` + name + `
  version: "1.0.0"
spec:
  capability: helm
  implements: demo/server
`
}

// TestReleaseClosureDiagnosticPromotesSoleRefusal drives the closure-level
// failure the editor's Release-scope diagnostics carry: the Manifest maps the
// placed component to a Recipe whose only declaration the catalog refused, so the
// walk fails on that reference. Where exactly one refused document declares the
// identity the reference asks for, the one-line message leads with that refusal
// and lists the other refusals after it; where two declare it, none is singled
// out and the message is the plain list.
func TestReleaseClosureDiagnosticPromotesSoleRefusal(t *testing.T) {
	t.Run("one refused document declares the reference", func(t *testing.T) {
		srv, releasePath := unheldKindWorkspace(t, "local/nightly-backup")
		ws := filepath.Dir(releasePath)
		writeFixtureFile(t, filepath.Join(ws, "catalog", "recipes", "server.yaml"), refusedRecipeFixture("demo-server"))
		writeFixtureFile(t, filepath.Join(ws, "catalog", "recipes", "another.yaml"), refusedRecipeFixture("another"))

		_, jerr := srv.resolveReleaseClosure(context.Background(), srv.lazyCatalog, releasePath)
		if jerr == nil {
			t.Fatal("the closure resolved a Recipe the catalog refused")
		}
		if !errors.Is(jerr.cause, closure.ErrUnresolvableURI()) {
			t.Fatalf("precondition: the failure lost the unresolvable-reference condition: %v", jerr.cause)
		}
		msg := jerr.Message
		lead := "[CATALOG_ERROR E0"
		if !strings.HasPrefix(msg, lead) || !strings.Contains(msg, "catalog/recipes/server.yaml") {
			t.Fatalf("the message does not lead with the refusal of the document declaring the reference:\n  %s", msg)
		}
		if !strings.Contains(msg, `and "demo-server`) || !strings.Contains(msg, "resolved to no entity") {
			t.Errorf("the message does not say what the refusal explains:\n  %s", msg)
		}
		other := strings.Index(msg, "catalog/recipes/another.yaml")
		if other < 0 || other < strings.Index(msg, "resolved to no entity") {
			t.Errorf("the other refusal is not listed after the promoted one:\n  %s", msg)
		}
		if strings.Count(msg, "catalog/recipes/server.yaml") != 1 {
			t.Errorf("the promoted refusal is named more than once:\n  %s", msg)
		}
	})

	t.Run("two refused documents declare the reference", func(t *testing.T) {
		srv, releasePath := unheldKindWorkspace(t, "local/nightly-backup")
		ws := filepath.Dir(releasePath)
		writeFixtureFile(t, filepath.Join(ws, "catalog", "recipes", "server.yaml"), refusedRecipeFixture("demo-server"))
		writeFixtureFile(t, filepath.Join(ws, "catalog", "recipes", "twin.yaml"), refusedRecipeFixture("demo-server"))

		_, jerr := srv.resolveReleaseClosure(context.Background(), srv.lazyCatalog, releasePath)
		if jerr == nil {
			t.Fatal("the closure resolved a Recipe the catalog refused")
		}
		want := srv.skipContext(srv.lazyCatalog, jerr.cause.Error())
		if jerr.Message != want {
			t.Errorf("two matching refusals must give the plain list:\n  got:  %s\n  want: %s", jerr.Message, want)
		}
		if strings.HasPrefix(jerr.Message, "[CATALOG_ERROR") {
			t.Errorf("a refusal was promoted though two declare the reference:\n  %s", jerr.Message)
		}
	})
}
