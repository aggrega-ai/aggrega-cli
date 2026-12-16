// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir_test

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The properties here hold where a graph's Feature attachments come from, and
// that the graph a build assembles does not depend on the order a Go map is
// enumerated in. Each drawn case is built from its documents through the steps
// a build takes once the documents are resolved: the rules over the
// annotations the documents write, the annotation expansion, the topology build
// and the graph assembly. A case whose composition has a module's export list
// that loops is held to the halt the topology build makes of it instead, since
// it draws no graph.

// buildAttachmentCase builds a case's documents into a graph and reports
// whether the case built. Every drawn case is one each step accepts, but one
// whose composition's expected graph records a module's export list that
// loops, which the topology build refuses as it merges that module. The
// property fails where a step halts on a case it accepts, and where the
// topology build ends otherwise than with reexport-cycle on one it refuses.
// before, when set, is handed the resolved documents after the annotation
// expansion and before the topology build.
func buildAttachmentCase(t *rapid.T, a propgen.AttachmentCase, before func(*resolver.ResolveResult)) (*types.IRGraph, bool) {
	t.Helper()
	c := a.Composition
	res, release := propgen.DocumentInputs(t, c.Aggregate, c.Release)
	// The per-boundary annotations a resolve carries beside the boundary
	// contexts, read off the same Release.
	_, res.BoundaryAnnotations, _ = resolver.WireBoundaryContexts(release)
	res.Manifest = propgen.MustManifest(t, a.Manifest)
	lookup := resolver.CatalogLookup{Component: propgen.CompositionCatalog()}
	if err := resolver.ValidateAuthoredAnnotations(t.Context().Err, res, lookup); err != nil {
		t.Fatalf("the rules over authored annotations refused a case they accept: %v\n%s", err, caseDocuments(a))
	}
	if err := resolver.ExpandAnnotations(res, lookup); err != nil {
		t.Fatalf("the annotation expansion halted on a case it accepts: %v\n%s", err, caseDocuments(a))
	}
	if before != nil {
		before(res)
	}
	topo, err := topology.Build(topology.BuildConfig{
		ResolveResult:    res,
		Release:          types.NormalizeRelease(res.Release),
		CatalogLookup:    lookup,
		LoadSubAggregate: moduleLoader(t, c),
	})
	if c.Expected.ExportsLoop {
		if !errors.Is(err, topology.ErrReexportCycle()) {
			t.Fatalf("the topology build ended with %v on a case whose module's export list loops, want reexport-cycle\n%s", err, caseDocuments(a))
		}
		return nil, false
	}
	if err != nil {
		t.Fatalf("the topology build halted on a case it accepts: %v\n%s", err, caseDocuments(a))
	}
	graph, _, _, err := ir.BuildIRContext(t.Context(), ir.BuildIRConfig{
		Topology:      topo,
		ResolveResult: res,
		CatalogLookup: lookup,
	})
	if err != nil {
		t.Fatalf("the graph assembly halted on a case it accepts: %v\n%s", err, caseDocuments(a))
	}
	return graph, true
}

// moduleLoader serves each module a composition imports by the reference the
// import names.
func moduleLoader(t *rapid.T, c propgen.Composition) topology.SubAggregateLoader {
	return func(ref string, _ map[string]any) (*types.Aggregate, string, map[string]any, error) {
		for _, m := range c.Modules {
			if m.Type == ref {
				return propgen.MustAggregate(t, m.Document), ref, nil, nil
			}
		}
		return nil, "", nil, errors.New("the composition imports no module " + ref)
	}
}

// caseDocuments prints a case's documents for a failure message.
func caseDocuments(a propgen.AttachmentCase) string {
	return documents(a.Composition) + "Manifest:\n" + a.Manifest
}

// graphLeaves lists the leaves of an attachment's pillar by dotted path, each
// with the provenance the graph records for it, failing the property where a
// leaf has no record, a record names no leaf, or a leaf is not text. A nested
// mapping with entries is not a leaf; an empty one is.
func graphLeaves(t *rapid.T, at string, pillar types.OrderedMap[any], provenance types.OrderedMap[types.FieldProvenance]) map[string]propgen.ExpectedLeaf {
	t.Helper()
	out := map[string]propgen.ExpectedLeaf{}
	var walk func(prefix string, m types.OrderedMap[any])
	walk = func(prefix string, m types.OrderedMap[any]) {
		for k, v := range m.All() {
			path := k
			if prefix != "" {
				path = prefix + "." + k
			}
			switch n := v.(type) {
			case types.OrderedMap[any]:
				if n.Len() > 0 {
					walk(path, n)
					continue
				}
			case *types.OrderedMap[any]:
				if n != nil && n.Len() > 0 {
					walk(path, *n)
					continue
				}
			}
			value, isText := v.(string)
			if !isText {
				t.Fatalf("%s leaf %q holds %#v, which no document writes", at, path, v)
			}
			p, recorded := provenance.Get(path)
			if !recorded {
				t.Fatalf("%s leaf %q carries no provenance", at, path)
			}
			out[path] = propgen.ExpectedLeaf{Value: value, Origin: p.Origin, Side: p.Side, AnnotationKey: p.AnnotationKey}
		}
	}
	walk("", pillar)
	for path := range provenance.All() {
		if _, isLeaf := out[path]; !isLeaf {
			t.Fatalf("%s records provenance for %q, which is no leaf it holds", at, path)
		}
	}
	return out
}

// TestGraphAttachmentsComeFromAuthoredTiersOrBindings holds that every
// attachment a node of the graph holds is one its documents declare: written in
// an attachment block of one of the tiers that reach the component (origin
// explicit), expanded from an annotation through a Manifest binding
// (annotation, naming the annotation), or with leaves from more than one such
// source (mixed); and that the graph holds no attachment the documents do not
// declare. Each attachment's Feature type, and each leaf's value and the
// authoring act it traces to, are the ones the documents give.
//
// The expected attachments are written from the documents by the generator,
// which calls none of the code that builds them.
//
// No case attaches an annotation-transform plugin, so no annotation here is one
// a plugin injected. What such a plugin writes counts as declared input: its
// attachment is declared under the governance role that runs it, and the
// annotations it injects enter the documents before the rules over the
// annotations and the expansion read them.
func TestGraphAttachmentsComeFromAuthoredTiersOrBindings(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		a := propgen.Attachments().Draw(t, "case")
		graph, built := buildAttachmentCase(t, a, nil)
		if !built {
			return
		}
		for node := range graph.Spec.FeatureValuesMapping.All() {
			if _, declared := a.Expected[node]; !declared {
				t.Fatalf("the graph holds attachments for %q, which is no node of the documents\n%s", node, caseDocuments(a))
			}
		}
		for _, node := range a.Composition.Expected.Nodes {
			want := a.Expected[node]
			got, _ := graph.Spec.FeatureValuesMapping.Get(node)
			if names, wantNames := got.Keys(), slices.Sorted(maps.Keys(want)); !slices.Equal(slices.Sorted(slices.Values(names)), wantNames) {
				t.Fatalf("node %q holds the attachments %q, want %q\n%s", node, names, wantNames, caseDocuments(a))
			}
			for name, entry := range got.All() {
				w := want[name]
				at := "node " + node + " attachment " + name
				if entry.Type != w.Type || entry.Origin != w.Origin || entry.AnnotationKey != w.AnnotationKey {
					t.Fatalf("%s is type %q origin %q annotation %q, want type %q origin %q annotation %q\n%s",
						at, entry.Type, entry.Origin, entry.AnnotationKey, w.Type, w.Origin, w.AnnotationKey, caseDocuments(a))
				}
				if values := graphLeaves(t, at+" values", entry.Values, entry.ValuesProvenance); !maps.Equal(values, w.Values) {
					t.Fatalf("%s values %+v, want %+v\n%s", at, values, w.Values, caseDocuments(a))
				}
				if infra := graphLeaves(t, at+" infra", entry.Infra, entry.InfraProvenance); !maps.Equal(infra, w.Infra) {
					t.Fatalf("%s infra %+v, want %+v\n%s", at, infra, w.Infra, caseDocuments(a))
				}
			}
		}
	})
}

// reinserted is m rebuilt with its keys inserted in a drawn order, nil for nil.
func reinserted[V any](t *rapid.T, m map[string]V, label string) map[string]V {
	if m == nil {
		return nil
	}
	order := rapid.Permutation(slices.Sorted(maps.Keys(m))).Draw(t, label)
	out := make(map[string]V, len(m))
	for _, k := range order {
		out[k] = m[k]
	}
	return out
}

// TestGraphBuildIgnoresMapEnumeration holds that a graph's bytes do not depend
// on the order a Go map is enumerated in: each drawn case is built five times,
// and the JSON of every graph is the same.
//
// Before each build, every Go map of the resolved documents is rebuilt with its
// keys inserted in a drawn order: the per-component boundary contexts
// (BoundaryInfra), the routed modules' contexts (RoutedAggregateInfra), the
// parameters (Parameters, nil here, since no drawn document declares one) and
// the annotation provenance (AnnotationProvenance), which the topology build and
// the graph assembly read, and the per-boundary annotations
// (BoundaryAnnotations), which neither reads. Go already enumerates
// a map in a different order on every range; a rebuilt map adds a different
// insertion order, and with it a different layout, to that.
func TestGraphBuildIgnoresMapEnumeration(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		a := propgen.Attachments().Draw(t, "case")
		var first []byte
		for build := range 5 {
			graph, built := buildAttachmentCase(t, a, func(res *resolver.ResolveResult) {
				res.BoundaryInfra = reinserted(t, res.BoundaryInfra, "boundary contexts")
				res.RoutedAggregateInfra = reinserted(t, res.RoutedAggregateInfra, "routed contexts")
				res.BoundaryAnnotations = reinserted(t, res.BoundaryAnnotations, "boundary annotations")
				res.Parameters = reinserted(t, res.Parameters, "parameters")
				res.AnnotationProvenance = reinserted(t, res.AnnotationProvenance, "annotation provenance")
			})
			if !built {
				continue
			}
			got, err := json.Marshal(graph)
			if err != nil {
				t.Fatalf("encode the graph: %v", err)
			}
			if build == 0 {
				first = got
				continue
			}
			if string(got) != string(first) {
				t.Fatalf("build %d's graph differs from the first build's:\n%s\nfirst:\n%s\n%s", build, got, first, caseDocuments(a))
			}
		}
	})
}
