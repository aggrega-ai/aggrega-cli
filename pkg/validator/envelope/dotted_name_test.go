// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package envelope

import (
	"errors"
	"testing"
)

// TestEnvelopeRefusesANameHoldingADot pins the gate every Aggregate and Release
// passes as it is read: a component, subsystem or module import named with a dot,
// and a boundary named with one, are refused before any build stage reads them.
//
// The build joins a module's prefix and a component's name with a dot into the
// component's identity, joins subsystem names with a dot into a component's
// subsystem path, and reads a boundary path back into the boundaries it names by
// splitting it; each of those is exact only because no such name holds a dot.
//
// Each refused row differs from the accepted row of its document kind only in the
// one name it spells with a dot. The last accepted row is a boundary's component
// entry addressing a module's component by its dotted identity, which the Release
// schema admits: the gate refuses a dot where a name cannot hold one, not
// wherever one is written.
func TestEnvelopeRefusesANameHoldingADot(t *testing.T) {
	t.Parallel()

	aggregate := func(subsystem, component, module string) []byte {
		return []byte(`apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: dotted-names
  version: "1.0.0"
spec:
  subsystems:
    ` + subsystem + `:
      components:
        ` + component + `:
          type: core/api
  aggregates:
    ` + module + `:
      type: store-module
`)
	}
	rootComponent := func(component string) []byte {
		return []byte(`apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: dotted-names
  version: "1.0.0"
spec:
  components:
    ` + component + `:
      type: core/api
`)
	}
	release := func(boundary, nested, entry string) []byte {
		return []byte(`apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: dotted-names
  environment: local
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    ` + boundary + `:
      directory: ./dist/cluster
      boundaries:
        ` + nested + `:
          components:
            ` + entry + `: {}
`)
	}

	cases := []struct {
		name    string
		kind    Kind
		doc     []byte
		refused bool
	}{
		{name: "names without a dot", kind: KindAggregate, doc: aggregate("tier", "api", "data")},
		{name: "a subsystem named with a dot", kind: KindAggregate, doc: aggregate("ti.er", "api", "data"), refused: true},
		{name: "a subsystem's component named with a dot", kind: KindAggregate, doc: aggregate("tier", "a.pi", "data"), refused: true},
		{name: "a module import named with a dot", kind: KindAggregate, doc: aggregate("tier", "api", "da.ta"), refused: true},
		{name: "a top-level component without a dot", kind: KindAggregate, doc: rootComponent("api")},
		{name: "a top-level component named with a dot", kind: KindAggregate, doc: rootComponent("a.pi"), refused: true},
		{name: "boundaries without a dot", kind: KindRelease, doc: release("cluster", "apps", "api")},
		{name: "a boundary named with a dot", kind: KindRelease, doc: release("clu.ster", "apps", "api"), refused: true},
		{name: "a nested boundary named with a dot", kind: KindRelease, doc: release("cluster", "ap.ps", "api"), refused: true},
		{name: "a component entry addressing a module's component", kind: KindRelease, doc: release("cluster", "apps", "data.store")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var err error
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("validation panicked: %v", r)
					}
				}()
				_, err = ValidateBytes(tc.kind, tc.doc, "document.yaml")
			}()
			if !tc.refused {
				if err != nil {
					t.Fatalf("the document must pass its envelope; got %v\n%s", err, tc.doc)
				}
				return
			}
			if !errors.Is(err, ErrEntityEnvelope()) {
				t.Fatalf("want errors.Is(err, ErrEntityEnvelope()); got %v\n%s", err, tc.doc)
			}
			var refusal *Error
			if !errors.As(err, &refusal) {
				t.Fatalf("want the refusal to carry its findings; got %T", err)
			}
			if len(refusal.Findings) != 1 || refusal.Findings[0].Keyword != "additionalProperties" {
				t.Fatalf("want one finding, an undeclared property, the dotted name; got %+v", refusal.Findings)
			}
		})
	}
}
