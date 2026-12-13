// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package diffcapture_test

import (
	"bytes"
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/diffcapture"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
)

// TestCaptureRecordRoundTripsEveryEncodedKey draws records over every section,
// with keys from the shared key alphabet — the empty key, "/", "~", "." and
// letters beyond ASCII among them — and each container drawn absent, empty or
// filled. Every record encodes, decodes and encodes again to the same bytes, so
// the encoding keeps every key, every order and every absence apart. It runs
// rapid's default of 100 checks.
func TestCaptureRecordRoundTripsEveryEncodedKey(t *testing.T) {
	// The keys a draw may miss, pinned: each stress key in one bag, and one
	// local key delivered under two mechanisms.
	stress := diffcapture.Bag{{Key: ""}, {Key: "/", Value: "/"}, {Key: "~", Value: "~1"}, {Key: ".", Value: ".."}, {Key: "日", Value: "é"}}
	pinned := diffcapture.PipeSnapshot{
		Env:        diffcapture.Bag{{Key: "K", Value: "from-env"}},
		File:       stress,
		Arg:        diffcapture.Bag{},
		Additional: diffcapture.Pairs[string, diffcapture.Bag]{{Key: "custom", Value: diffcapture.Bag{{Key: "K", Value: "from-custom"}}}},
		All:        diffcapture.Bag{{Key: "K", Value: "from-custom"}},
	}
	assertRoundTrip(t, diffcapture.Record{
		Format: diffcapture.Format, ID: "pinned",
		Provides: &diffcapture.Pairs[string, diffcapture.Bag]{{Key: "", Value: stress}},
		Pipes:    &diffcapture.Pairs[string, diffcapture.NodePipes]{{Key: "~", Value: diffcapture.NodePipes{Edges: &pinned}}},
	})

	rapid.Check(t, func(t *rapid.T) {
		assertRoundTrip(t, drawRecord(t))
	})
}

// assertRoundTrip encodes r, decodes it and encodes it again, and fails unless
// both encodings are the same bytes.
func assertRoundTrip(t interface {
	Helper()
	Fatalf(string, ...any)
}, r diffcapture.Record) {
	t.Helper()
	first, err := r.Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := diffcapture.DecodeRecord(first)
	if err != nil {
		t.Fatalf("decode of %s: %v", first, err)
	}
	second, err := decoded.Encode()
	if err != nil {
		t.Fatalf("re-encode: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("the record changed through a decode:\nfirst:  %s\nsecond: %s", first, second)
	}
}

// TestDecodeRecordRefusesAKeyWrittenTwice plants one provides key twice in one
// node's bag, and the decode refuses it naming that key.
func TestDecodeRecordRefusesAKeyWrittenTwice(t *testing.T) {
	_, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r","provides":[["n",[["k","1"],["k","2"]]]]}`))
	var dup *diffcapture.DuplicateKeyError
	if !errors.As(err, &dup) {
		t.Fatalf("a bag naming one key twice decoded with %v; want a duplicate-key refusal", err)
	}
	if dup.Key != "k" {
		t.Errorf("the refusal names %#v; want the key written twice, %q", dup.Key, "k")
	}
}

// TestDecodeRecordRefusesAMemberWrittenTwice plants one object member twice,
// which a plain struct decoding would settle by keeping the last.
func TestDecodeRecordRefusesAMemberWrittenTwice(t *testing.T) {
	_, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"a","id":"b"}`))
	var dup *diffcapture.DuplicateKeyError
	if !errors.As(err, &dup) {
		t.Fatalf("an object naming one member twice decoded with %v; want a duplicate-key refusal", err)
	}
	if dup.Key != "id" {
		t.Errorf("the refusal names %#v; want the member written twice, %q", dup.Key, "id")
	}
}

// TestDecodeRecordRefusesAnotherFormat plants format 2.
func TestDecodeRecordRefusesAnotherFormat(t *testing.T) {
	_, err := diffcapture.DecodeRecord([]byte(`{"format":2,"id":"r"}`))
	var format *diffcapture.FormatError
	if !errors.As(err, &format) {
		t.Fatalf("a record in format 2 decoded with %v; want a format refusal", err)
	}
	if format.Format != 2 {
		t.Errorf("the refusal names format %d; want 2", format.Format)
	}
}

// TestDecodeRecordKeepsAnAbsentSectionApartFromAnEmptyOne decodes one record
// carrying an empty provides section and one carrying none.
func TestDecodeRecordKeepsAnAbsentSectionApartFromAnEmptyOne(t *testing.T) {
	empty, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r","provides":[],"pipes":[["n",{}]]}`))
	if err != nil {
		t.Fatal(err)
	}
	absent, err := diffcapture.DecodeRecord([]byte(`{"format":1,"id":"r"}`))
	if err != nil {
		t.Fatal(err)
	}
	if empty.Provides == nil || len(*empty.Provides) != 0 {
		t.Errorf("an empty provides section decoded as %v; want present and empty", empty.Provides)
	}
	if absent.Provides != nil {
		t.Errorf("an absent provides section decoded as %v; want absent", *absent.Provides)
	}
	pipes, ok := empty.Pipes.Get("n")
	if !ok || pipes.Self != nil || pipes.Edges != nil || pipes.Attachments != nil {
		t.Errorf("a node whose pipe reached no stage decoded as %+v; want every stage absent", pipes)
	}
}

func drawRecord(t *rapid.T) diffcapture.Record {
	r := diffcapture.Record{Format: diffcapture.Format, ID: propgen.Key().Draw(t, "id")}
	if present(t, "nodes") {
		r.Nodes = &diffcapture.Nodes{
			Authored: optional(t, "authored", func(t *rapid.T, label string) diffcapture.List[diffcapture.AuthoredNode] {
				return listOf(t, label, func(t *rapid.T, label string) diffcapture.AuthoredNode {
					return diffcapture.AuthoredNode{ID: propgen.Key().Draw(t, label+".id"), Active: rapid.Bool().Draw(t, label+".active")}
				})
			}),
			IR: optional(t, "ir", keyList),
		}
	}
	r.Connections = optional(t, "connections", drawConnections)
	r.TopologyEdges = optional(t, "topologyEdges", edges)
	r.IREdges = optional(t, "irEdges", edges)
	r.Provides = optional(t, "provides", bags)
	r.Declared = optional(t, "declared", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.List[string]] {
		return pairsOf(t, label, keyList)
	})
	r.Augment = optional(t, "augment", func(t *rapid.T, label string) diffcapture.Pairs[int, diffcapture.Bag] {
		positions := rapid.SliceOfNDistinct(rapid.IntRange(0, 50), 0, 4, rapid.ID[int]).Draw(t, label+".positions")
		out := diffcapture.Pairs[int, diffcapture.Bag]{}
		for i, at := range positions {
			out.Set(at, bag(t, label+"."+string(rune('a'+i))))
		}
		return out
	})
	r.SelfInject = optional(t, "selfInject", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.SelfEntries] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.SelfEntries {
			return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.SelfEntry] {
				return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.SelfEntry {
					text := propgen.Key().Draw(t, label+".text")
					if rapid.Bool().Draw(t, label+".from") {
						return diffcapture.SelfFrom(text)
					}
					return diffcapture.SelfValue(text)
				})
			})
		})
	})
	r.AttachmentInject = optional(t, "attachmentInject", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.List[diffcapture.AttachmentInjectBlock]] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.List[diffcapture.AttachmentInjectBlock] {
			return listOf(t, label, func(t *rapid.T, label string) diffcapture.AttachmentInjectBlock {
				return diffcapture.AttachmentInjectBlock{
					Attachment: propgen.Key().Draw(t, label+".attachment"),
					Mapping:    mapping(t, label+".mapping"),
					Provides:   optional(t, label+".provides", bag),
				}
			})
		})
	})
	r.Pipes = optional(t, "pipes", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.NodePipes] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.NodePipes {
			return diffcapture.NodePipes{
				Self:        optional(t, label+".self", pipe),
				Edges:       optional(t, label+".edges", pipe),
				Attachments: optional(t, label+".attachments", pipe),
			}
		})
	})
	r.Uses = optional(t, "uses", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.Pairs[string, diffcapture.UsesEntry]] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.UsesEntry] {
			return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.UsesEntry {
				return diffcapture.UsesEntry{
					Target:   propgen.Key().Draw(t, label+".target"),
					Socket:   propgen.Key().Draw(t, label+".socket"),
					Provides: bag(t, label+".provides"),
				}
			})
		})
	})
	r.Stamp = optional(t, "stamp", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.StampSnapshot] {
		return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.StampSnapshot {
			placeholders := diffcapture.Pairs[diffcapture.LinkKey, string]{}
			for i := range rapid.IntRange(0, 3).Draw(t, label+".placeholders") {
				at := label + ".placeholder" + string(rune('a'+i))
				placeholders.Set(diffcapture.LinkKey{
					Source:      propgen.Key().Draw(t, at+".source"),
					Target:      propgen.Key().Draw(t, at+".target"),
					Socket:      propgen.Key().Draw(t, at+".socket"),
					ProvidesKey: propgen.Key().Draw(t, at+".key"),
				}, propgen.Key().Draw(t, at+".text"))
			}
			return diffcapture.StampSnapshot{
				Before:       pipe(t, label+".before"),
				After:        pipe(t, label+".after"),
				Firing:       listOf(t, label+".firing", func(t *rapid.T, label string) int { return rapid.IntRange(0, 50).Draw(t, label) }),
				Placeholders: placeholders,
			}
		})
	})
	if present(t, "outputs") {
		r.Outputs = &diffcapture.OutputRecord{
			Paths: optional(t, "paths", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.List[diffcapture.Producer]] {
				return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.List[diffcapture.Producer] {
					return listOf(t, label, func(t *rapid.T, label string) diffcapture.Producer { return producer(t, label, 1) })
				})
			}),
			BeforeLink: optional(t, "beforeLink", keyList),
			Universe: optional(t, "universe", func(t *rapid.T, label string) diffcapture.ProducerUniverse {
				return diffcapture.ProducerUniverse{
					Recipes:          keyList(t, label+".recipes"),
					FeatureRecipes:   listOf(t, label+".featureRecipes", couple),
					BoundaryFeatures: listOf(t, label+".boundaryFeatures", couple),
					Assemblies:       pairsOf(t, label+".assemblies", keyList),
				}
			}),
		}
	}
	return r
}

func drawConnections(t *rapid.T, label string) diffcapture.Connections {
	return diffcapture.Connections{
		Nodes: listOf(t, label+".nodes", func(t *rapid.T, label string) diffcapture.ConnectionNode {
			return diffcapture.ConnectionNode{
				ID:          propgen.Key().Draw(t, label+".id"),
				Prefix:      propgen.Key().Draw(t, label+".prefix"),
				Component:   uses(t, label+".component"),
				Attachments: listOf(t, label+".attachments", featureUses),
				Scope:       listOf(t, label+".scope", featureUses),
				Boundary:    listOf(t, label+".boundary", featureUses),
				Release: pairsOf(t, label+".release", func(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.ReleaseEntry] {
					return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.ReleaseEntry {
						return diffcapture.ReleaseEntry{Target: propgen.Key().Draw(t, label+".target"), Creates: rapid.Bool().Draw(t, label+".creates")}
					})
				}),
			}
		}),
		Exports: pairsOf(t, label+".exports", func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) }),
		Pruned:  keyList(t, label+".pruned"),
	}
}

func featureUses(t *rapid.T, label string) diffcapture.FeatureUses {
	return diffcapture.FeatureUses{
		Type:     propgen.Key().Draw(t, label+".type"),
		Instance: propgen.Key().Draw(t, label+".instance"),
		Surface:  propgen.Key().Draw(t, label+".surface"),
		Uses:     uses(t, label+".uses"),
	}
}

func uses(t *rapid.T, label string) diffcapture.UsesBlock {
	return pairsOf(t, label, func(t *rapid.T, label string) diffcapture.Socket {
		if rapid.Bool().Draw(t, label+".compact") {
			compact := keyList(t, label+".targets")
			return diffcapture.Socket{Compact: &compact}
		}
		verbose := pairsOf(t, label+".verbose", func(t *rapid.T, label string) diffcapture.VerboseEntry {
			return diffcapture.VerboseEntry{Target: propgen.Key().Draw(t, label+".target"), Inject: optional(t, label+".inject", mapping)}
		})
		return diffcapture.Socket{Verbose: &verbose}
	})
}

func edges(t *rapid.T, label string) diffcapture.List[diffcapture.Edge] {
	return listOf(t, label, func(t *rapid.T, label string) diffcapture.Edge {
		key := func(field string) string { return propgen.Key().Draw(t, label+"."+field) }
		return diffcapture.Edge{
			Source: key("source"), Target: key("target"), AuthoredTarget: key("authoredTarget"),
			AddressedTarget: key("addressedTarget"), Socket: key("socket"), Alias: key("alias"),
			OriginFeature: key("originFeature"), OriginFeatureInstance: key("originFeatureInstance"),
			OriginSurface: key("originSurface"), OriginRelease: rapid.Bool().Draw(t, label+".originRelease"),
			Inject: optional(t, label+".inject", mapping),
		}
	})
}

func producer(t *rapid.T, label string, depth int) diffcapture.Producer {
	kinds := []string{diffcapture.ProducerComponent, diffcapture.ProducerFeature, diffcapture.ProducerAssembly}
	if depth > 0 {
		kinds = append(kinds, diffcapture.ProducerBoundaryFile)
	}
	switch kind := rapid.SampledFrom(kinds).Draw(t, label+".kind"); kind {
	case diffcapture.ProducerAssembly:
		return diffcapture.Producer{Kind: kind, Provider: propgen.Key().Draw(t, label+".provider"), Boundaries: keyList(t, label+".boundaries")}
	case diffcapture.ProducerBoundaryFile:
		return diffcapture.Producer{Kind: kind, Contributors: listOf(t, label+".contributors", func(t *rapid.T, label string) diffcapture.Producer {
			return producer(t, label, depth-1)
		})}
	default:
		return diffcapture.Producer{Kind: kind, Name: propgen.Key().Draw(t, label+".name"), Scope: propgen.Key().Draw(t, label+".scope")}
	}
}

func couple(t *rapid.T, label string) diffcapture.Couple {
	return diffcapture.Couple{propgen.Key().Draw(t, label+".first"), propgen.Key().Draw(t, label+".second")}
}

func pipe(t *rapid.T, label string) diffcapture.PipeSnapshot {
	return diffcapture.PipeSnapshot{
		Env:        bag(t, label+".env"),
		File:       bag(t, label+".file"),
		Arg:        bag(t, label+".arg"),
		Additional: bags(t, label+".additional"),
		All:        bag(t, label+".all"),
	}
}

func mapping(t *rapid.T, label string) diffcapture.Mapping {
	return pairsOf(t, label, bag)
}

func bags(t *rapid.T, label string) diffcapture.Pairs[string, diffcapture.Bag] {
	return pairsOf(t, label, bag)
}

func bag(t *rapid.T, label string) diffcapture.Bag {
	return pairsOf(t, label, func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) })
}

func keyList(t *rapid.T, label string) diffcapture.List[string] {
	return listOf(t, label, func(t *rapid.T, label string) string { return propgen.Key().Draw(t, label) })
}

// pairsOf draws an ordered map of up to three entries over distinct keys.
func pairsOf[V any](t *rapid.T, label string, value func(*rapid.T, string) V) diffcapture.Pairs[string, V] {
	keys := rapid.SliceOfNDistinct(propgen.Key(), 0, 3, rapid.ID[string]).Draw(t, label+".keys")
	out := diffcapture.Pairs[string, V]{}
	for i, k := range keys {
		out.Set(k, value(t, label+"."+string(rune('a'+i))))
	}
	return out
}

// listOf draws a list of up to three elements.
func listOf[V any](t *rapid.T, label string, value func(*rapid.T, string) V) diffcapture.List[V] {
	out := diffcapture.List[V]{}
	for i := range rapid.IntRange(0, 3).Draw(t, label+".length") {
		out = append(out, value(t, label+"."+string(rune('a'+i))))
	}
	return out
}

// optional draws a section absent or present, a present one empty or filled as
// value draws it.
func optional[V any](t *rapid.T, label string, value func(*rapid.T, string) V) *V {
	if !present(t, label) {
		return nil
	}
	v := value(t, label)
	return &v
}

func present(t *rapid.T, label string) bool {
	return rapid.Bool().Draw(t, label+".present")
}
