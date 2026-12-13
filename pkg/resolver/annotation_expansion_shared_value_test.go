// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// subkeyAt reads the text at tree.<parent>.<leaf> and whether the path holds a
// value, failing the test where tree.<parent> is not a mapping.
func subkeyAt(t *testing.T, at string, tree types.OrderedMap[any], parent, leaf string) (string, bool) {
	t.Helper()
	v, _ := tree.Get(parent)
	var nested types.OrderedMap[any]
	switch n := v.(type) {
	case types.OrderedMap[any]:
		nested = n
	case *types.OrderedMap[any]:
		if n != nil {
			nested = *n
		}
	default:
		t.Fatalf("%s.%s holds %#v, not a mapping", at, parent, v)
	}
	value, present := nested.Get(leaf)
	text, _ := value.(string)
	return text, present
}

func decodeInto[T any](t *testing.T, document string) *T {
	t.Helper()
	var v T
	if err := yaml.Unmarshal([]byte(document), &v); err != nil {
		t.Fatalf("decode: %v\n%s", err, document)
	}
	return &v
}

// TestStructuredAnnotationValueReachesOnlyTheComponentThatWritesIt holds that a
// structured annotation whose subkey holds a mapping, inherited by several
// components, expands for each into a value of its own: a subkey one component
// writes beneath that mapping reaches neither the other components' attachments
// nor the annotation as its document wrote it.
func TestStructuredAnnotationValueReachesOnlyTheComponentThatWritesIt(t *testing.T) {
	t.Parallel()

	t.Run("a Release boundary's annotation", func(t *testing.T) {
		t.Parallel()
		manifest := decodeInto[types.Manifest](t, `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata: {name: shared, version: "1.0.0"}
spec:
  mappings:
    features:
      annotations:
        k: {feature: core/logging, maps: {infra: [n, n.x]}}
`)
		release := decodeInto[types.Release](t, `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata: {name: shared, version: "1.0.0"}
spec:
  boundaries:
    b:
      annotations:
        k: {n: {y: boundary}, n.x: boundary}
      components:
        c1:
          annotations:
            k: {n.x: c1-own}
        c2: {}
`)
		rr := &ResolveResult{Manifest: manifest, Release: release}
		if err := ExpandAnnotations(rr, CatalogLookup{}); err != nil {
			t.Fatalf("ExpandAnnotations: %v", err)
		}
		b, _ := rr.Release.Spec.Boundaries.Get("b")
		for name, want := range map[string]string{"c1": "c1-own", "c2": "boundary"} {
			comp, _ := b.Components.Get(name)
			k, ok := comp.Features.Get("k")
			if !ok {
				t.Fatalf("component %q holds no attachment k", name)
			}
			if got, _ := subkeyAt(t, name+"'s k infra", k.Infra, "n", "x"); got != want {
				t.Errorf("component %q's attachment k has infra n.x %q, want %q", name, got, want)
			}
		}
		written, _ := b.Annotations.Get("k")
		if got, present := subkeyAt(t, "the boundary's annotation k", written.Structured, "n", "x"); present {
			t.Errorf("the boundary's annotation k gained n.x %q, which it was not written with", got)
		}
	})

	t.Run("an Aggregate subsystem's annotation", func(t *testing.T) {
		t.Parallel()
		manifest := decodeInto[types.Manifest](t, `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata: {name: shared, version: "1.0.0"}
spec:
  mappings:
    features:
      annotations:
        k: {feature: core/logging, maps: {values: [n, n.x]}}
`)
		aggregate := decodeInto[types.Aggregate](t, `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata: {name: shared, version: "1.0.0"}
spec:
  subsystems:
    s:
      annotations:
        k: {n: {y: subsystem}, n.x: subsystem}
      components:
        c1:
          type: "app/db:1.0.0"
          annotations:
            k: {n.x: c1-own}
        c2: {type: "app/db:1.0.0"}
`)
		rr := &ResolveResult{Manifest: manifest, Aggregate: aggregate}
		if err := ExpandAnnotations(rr, CatalogLookup{}); err != nil {
			t.Fatalf("ExpandAnnotations: %v", err)
		}
		s, _ := rr.Aggregate.Spec.Subsystems.Get("s")
		for name, want := range map[string]string{"c1": "c1-own", "c2": "subsystem"} {
			comp, _ := s.Components.Get(name)
			k, ok := comp.Features.Get("k")
			if !ok {
				t.Fatalf("component %q holds no attachment k", name)
			}
			if got, _ := subkeyAt(t, name+"'s k values", k.Values, "n", "x"); got != want {
				t.Errorf("component %q's attachment k has values n.x %q, want %q", name, got, want)
			}
		}
		written, _ := s.Annotations.Get("k")
		if got, present := subkeyAt(t, "the subsystem's annotation k", written.Structured, "n", "x"); present {
			t.Errorf("the subsystem's annotation k gained n.x %q, which it was not written with", got)
		}
	})
}
