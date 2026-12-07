// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestContestedDiagnosticPairsFireInTheirDeclaredOrder holds the order of every
// contested pair the resolve continuation decides by the order it asks its
// rules in: two conditions that one fault in the input makes both fire, of which
// only the one asked first reaches the author. The order is stated where the
// rules are asked, and this table is what fails when the two are reordered.
//
// A row carries one fault, and it is the fault both conditions claim. Each row
// asserts the condition the author is told about through its accessor, and that
// the other condition is not the one told, beside a control the same documents
// without the fault compile clean.
//
// A pair whose later rule stands down on the input the earlier one owns holds in
// either order and owes no row here: the rules over what an author wrote in an
// annotation pass over one whose binding names a Feature the catalog does not
// hold, so the binding rule names that Feature whichever is asked first.
func TestContestedDiagnosticPairsFireInTheirDeclaredOrder(t *testing.T) {
	t.Parallel()

	// annotated is the fixture Aggregate with the backend component carrying the
	// one annotation the binding below routes.
	annotated := func(t *testing.T) string {
		t.Helper()
		const backend = "    backend:\n      type: core/compute/api-server\n"
		aggregate := fixtureAggregate(t)
		if !strings.Contains(aggregate, backend) {
			t.Fatal("the fixture Aggregate no longer declares the backend component this table annotates; " +
				"the edit would be silently inert")
		}
		return strings.Replace(aggregate, backend, backend+"      annotations:\n        db-pool: \"orders\"\n", 1)
	}
	// bindingTo is the fixture's mapping table with the db-pool Feature mapped and
	// an annotation binding routing a bare value to path in that Feature's values.
	bindingTo := func(path string) string {
		return manifestMapping(mapEvery()...) +
			"        feature.myco/db-pool: db-pool-patcher:1.0.0\n" +
			"      annotations:\n" +
			"        db-pool:\n" +
			"          feature: \"feature.myco/db-pool\"\n" +
			"          maps:\n" +
			"            values:\n" +
			"              - " + path + "\n"
	}

	cases := []struct {
		name string
		// fault and control are the Manifest with the fault and without it.
		fault, control string
		// told is the condition the author meets; withheld is the condition the
		// same fault raises when its rule is asked first.
		told, withheld error
	}{
		{
			// The binding is what is wrong, and it is written in the Manifest. Read
			// from the annotation, the same fault is a subkey the Feature refuses,
			// reported against the Aggregate whose author wrote a valid value.
			name:     "a binding routing to a path its Feature does not declare, carrying an annotation",
			fault:    bindingTo("no_such_key"),
			control:  bindingTo("db_name"),
			told:     resolver.ErrAnnotationBindingTargetUnresolved(),
			withheld: resolver.ErrAnnotationSubkeyNotConforming(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			aggregate := annotated(t)
			if _, err := compileWithManifest(t, aggregate, tc.control); err != nil {
				t.Fatalf("the documents without the fault must compile, or the row does not show which "+
					"fault was told: %v", err)
			}
			_, err := compileWithManifest(t, aggregate, tc.fault)
			if err == nil {
				t.Fatal("the fault must halt")
			}
			if !errors.Is(err, tc.told) {
				t.Errorf("the author must be told %v; got %v", tc.told, err)
			}
			if errors.Is(err, tc.withheld) {
				t.Errorf("the author is told %v, which the same fault raises only when its rule is "+
					"asked first; got %v", tc.withheld, err)
			}
		})
	}
}
