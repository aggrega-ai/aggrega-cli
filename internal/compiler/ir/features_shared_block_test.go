// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir_test

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// nestedText reads the text at tree.<parent>.<leaf>, failing the test where the
// path holds none.
func nestedText(t *testing.T, at string, tree types.OrderedMap[any], parent, leaf string) string {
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
	if !present {
		t.Fatalf("%s.%s.%s is absent", at, parent, leaf)
	}
	text, isText := value.(string)
	if !isText {
		t.Fatalf("%s.%s.%s holds %#v, not text", at, parent, leaf, value)
	}
	return text
}

// buildDocuments builds an Aggregate and a Release, the second empty for none,
// through the topology build and the graph assembly.
func buildDocuments(t *testing.T, aggregate, release string) (*types.IRGraph, *resolver.ResolveResult) {
	t.Helper()
	res, normalized := propgen.DocumentInputs(t, aggregate, release)
	lookup := resolver.CatalogLookup{Component: propgen.CompositionCatalog()}
	topo, err := topology.Build(topology.BuildConfig{ResolveResult: res, Release: normalized, CatalogLookup: lookup})
	if err != nil {
		t.Fatalf("topology build: %v", err)
	}
	graph, _, _, err := ir.BuildIRContext(t.Context(), ir.BuildIRConfig{Topology: topo, ResolveResult: res, CatalogLookup: lookup})
	if err != nil {
		t.Fatalf("graph assembly: %v", err)
	}
	return graph, res
}

func attachmentOf(t *testing.T, graph *types.IRGraph, node, name string) types.IRFeatureEntry {
	t.Helper()
	feats, _ := graph.Spec.FeatureValuesMapping.Get(node)
	entry, ok := feats.Get(name)
	if !ok {
		t.Fatalf("node %q holds no attachment %q; it holds %q", node, name, feats.Keys())
	}
	return entry
}

// TestNestedAttachmentValueReachesOnlyTheComponentThatWritesIt holds that a
// nested value one component's own attachment writes over an attachment a
// broader scope gives several components stays on that component: the other
// components keep the broader scope's value, and so does the document that
// wrote it, as the graph's boundary attachments carry it.
func TestNestedAttachmentValueReachesOnlyTheComponentThatWritesIt(t *testing.T) {
	t.Parallel()

	t.Run("a Release boundary's attachment", func(t *testing.T) {
		t.Parallel()
		const aggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata: {name: nested, version: "1.0.0"}
spec:
  components:
    p: {type: "app/db:1.0.0"}
    q: {type: "app/db:1.0.0"}
`
		const release = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata: {name: nested, version: "1.0.0"}
spec:
  boundaries:
    b:
      features:
        f: {type: core/logging, infra: {n: {x: boundary}}}
      components:
        p: {}
        q:
          features:
            f: {type: core/logging, infra: {n: {x: q-own}}}
`
		graph, res := buildDocuments(t, aggregate, release)
		if got := nestedText(t, "p's f infra", attachmentOf(t, graph, "p", "f").Infra, "n", "x"); got != "boundary" {
			t.Errorf("p's attachment f has infra n.x %q, want the boundary's %q", got, "boundary")
		}
		if got := nestedText(t, "q's f infra", attachmentOf(t, graph, "q", "f").Infra, "n", "x"); got != "q-own" {
			t.Errorf("q's attachment f has infra n.x %q, want its own %q", got, "q-own")
		}
		b, _ := res.Release.Spec.Boundaries.Get("b")
		authored, _ := b.Features.Get("f")
		if got := nestedText(t, "the Release's boundary f infra", authored.Infra, "n", "x"); got != "boundary" {
			t.Errorf("the resolved Release's boundary attachment f has infra n.x %q, want the %q it was written with", got, "boundary")
		}
		projected, _ := graph.Spec.BoundaryFeatures.Get("b")
		bf, ok := projected.Get("f")
		if !ok {
			t.Fatalf("the graph carries no boundary attachment b/f")
		}
		if got := nestedText(t, "the graph's boundary attachment b/f infra", bf.Infra, "n", "x"); got != "boundary" {
			t.Errorf("the graph's boundary attachment b/f has infra n.x %q, want %q", got, "boundary")
		}
	})

	t.Run("an Aggregate subsystem's attachment", func(t *testing.T) {
		t.Parallel()
		const aggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata: {name: nested, version: "1.0.0"}
spec:
  subsystems:
    outer:
      features:
        f: {type: core/logging, values: {n: {x: outer}}}
      components:
        p: {type: "app/db:1.0.0"}
      subsystems:
        inner:
          features:
            f: {type: core/logging, values: {n: {x: inner}}}
          components:
            q: {type: "app/db:1.0.0"}
`
		graph, res := buildDocuments(t, aggregate, "")
		if got := nestedText(t, "p's f values", attachmentOf(t, graph, "p", "f").Values, "n", "x"); got != "outer" {
			t.Errorf("p's attachment f has values n.x %q, want its subsystem's %q", got, "outer")
		}
		if got := nestedText(t, "q's f values", attachmentOf(t, graph, "q", "f").Values, "n", "x"); got != "inner" {
			t.Errorf("q's attachment f has values n.x %q, want the inner subsystem's %q", got, "inner")
		}
		outer, _ := res.Aggregate.Spec.Subsystems.Get("outer")
		authored, _ := outer.Features.Get("f")
		if got := nestedText(t, "the Aggregate's outer f values", authored.Values, "n", "x"); got != "outer" {
			t.Errorf("the resolved Aggregate's subsystem attachment outer/f has values n.x %q, want the %q it was written with", got, "outer")
		}
	})
}

// emptyMapping fails the test unless tree.<key> holds a mapping with no entry.
func emptyMapping(t *testing.T, at string, tree types.OrderedMap[any], key string) {
	t.Helper()
	v, _ := tree.Get(key)
	var n int
	switch m := v.(type) {
	case types.OrderedMap[any]:
		n = m.Len()
	case *types.OrderedMap[any]:
		if m == nil {
			t.Fatalf("%s.%s is a nil mapping, want an empty one", at, key)
		}
		n = m.Len()
	default:
		t.Fatalf("%s.%s holds %#v, want an empty mapping", at, key, v)
	}
	if n != 0 {
		t.Errorf("%s.%s holds %d entries, want the empty mapping it was written as: %#v", at, key, n, v)
	}
}

// TestEmptyAttachmentMappingStaysEmptyWhereNoScopeFillsIt holds that an empty
// mapping a broader scope gives an attachment, which a narrower scope then
// fills for one component, stays empty for the other components it reaches and
// in the document that wrote it.
func TestEmptyAttachmentMappingStaysEmptyWhereNoScopeFillsIt(t *testing.T) {
	t.Parallel()

	t.Run("an inner Release boundary's attachment", func(t *testing.T) {
		t.Parallel()
		const aggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata: {name: nested, version: "1.0.0"}
spec:
  components:
    p: {type: "app/db:1.0.0"}
    q: {type: "app/db:1.0.0"}
`
		const release = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata: {name: nested, version: "1.0.0"}
spec:
  boundaries:
    outer:
      features:
        f: {type: core/logging, infra: {a: outer}}
      boundaries:
        inner:
          features:
            f: {type: core/logging, infra: {n: {}}}
          components:
            p: {}
            q:
              features:
                f: {type: core/logging, infra: {n: {x: q-own}}}
`
		graph, res := buildDocuments(t, aggregate, release)
		emptyMapping(t, "p's f infra", attachmentOf(t, graph, "p", "f").Infra, "n")
		if got := nestedText(t, "q's f infra", attachmentOf(t, graph, "q", "f").Infra, "n", "x"); got != "q-own" {
			t.Errorf("q's attachment f has infra n.x %q, want its own %q", got, "q-own")
		}
		outer, _ := res.Release.Spec.Boundaries.Get("outer")
		inner, _ := outer.Boundaries.Get("inner")
		authored, _ := inner.Features.Get("f")
		emptyMapping(t, "the Release's inner boundary f infra", authored.Infra, "n")
		projected, _ := graph.Spec.BoundaryFeatures.Get("outer/inner")
		bf, ok := projected.Get("f")
		if !ok {
			t.Fatalf("the graph carries no boundary attachment outer/inner/f; it carries %q", graph.Spec.BoundaryFeatures.Keys())
		}
		emptyMapping(t, "the graph's boundary attachment outer/inner/f infra", bf.Infra, "n")
	})

	t.Run("an outer Aggregate subsystem's attachment", func(t *testing.T) {
		t.Parallel()
		const aggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata: {name: nested, version: "1.0.0"}
spec:
  subsystems:
    outer:
      features:
        f: {type: core/logging, values: {n: {}}}
      components:
        p:
          type: "app/db:1.0.0"
          features:
            f: {type: core/logging, values: {a: p}}
      subsystems:
        inner:
          features:
            f: {type: core/logging, values: {n: {x: inner}}}
          components:
            q:
              type: "app/db:1.0.0"
              features:
                f: {type: core/logging, values: {a: q}}
`
		graph, res := buildDocuments(t, aggregate, "")
		emptyMapping(t, "p's f values", attachmentOf(t, graph, "p", "f").Values, "n")
		if got := nestedText(t, "q's f values", attachmentOf(t, graph, "q", "f").Values, "n", "x"); got != "inner" {
			t.Errorf("q's attachment f has values n.x %q, want the inner subsystem's %q", got, "inner")
		}
		outer, _ := res.Aggregate.Spec.Subsystems.Get("outer")
		authored, _ := outer.Features.Get("f")
		emptyMapping(t, "the Aggregate's outer f values", authored.Values, "n")
	})
}
