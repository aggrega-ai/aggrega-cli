// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package propgen

import (
	"slices"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"pgregory.net/rapid"
)

// WiringCase is one drawn graph of connections together with each id's provides
// bag and declared provides set: the inputs a consumer's inject pipe and its uses
// projection are assembled from.
type WiringCase struct {
	// Graph holds the drawn nodes, in the order they were drawn, and the drawn
	// edges, in author order. Every edge's source is a node; its target is a node
	// or, sometimes, an id the graph does not hold.
	Graph *types.IRGraph
	// Provides holds an id's resolved provides bag, keyed by the id. An id may
	// have no entry, an empty bag, or a bag holding keys the edges reference and
	// keys none of them does. An id outside the graph that an edge targets may
	// have a bag too.
	Provides map[string]types.OrderedMap[string]
	// Declared holds the provides keys an id's Component declares, keyed by the
	// id. An id with no entry has no declaration read, which is not a declaration
	// of nothing; an entry may be empty.
	Declared map[string]map[string]bool
}

// coreMechanisms are the mechanisms an inject pipe carries in fields of its own.
var coreMechanisms = []string{"env", "file", "arg"}

// Wiring draws a WiringCase.
//
// It draws one to six nodes and up to ten edges. Each edge carries a socket, an
// alias and an inject mapping, keyed by mechanism to each local key and the
// provides key it reads. The aliases are unique per source, an empty alias
// counting as its target, because that is the key a consumer reads the
// connection by and the build refuses a second connection under one
// (topology.ConnectionAliasNamesOneConnection).
//
// A mapping names env, file, arg and custom mechanisms in any order, a custom
// name never one of the three; it may name no mechanism, and a mechanism it names
// may hold no entry. No two connections of one source deliver one local key under
// one mechanism, which the build refuses
// (resolver.ConnectionInjectKeyNotDeliveredByAnotherConnection); one local key
// may stand under two mechanisms. A provides key is often one some bag holds and
// sometimes one none does.
//
// No edge carries an attachment origin, so no edge reads provides through a
// boundary-scope FeatureRecipe.
//
// Ids, aliases, sockets, mechanism names, local keys and provides keys come from
// Key; provides values are any string. A local or provides key may be empty,
// which the build refuses on a connection (inject-entry-names-no-key,
// invalid-inject-key), so the draws cover more than a build delivers.
func Wiring() *rapid.Generator[WiringCase] {
	return rapid.Custom(func(t *rapid.T) WiringCase {
		ids := rapid.SliceOfNDistinct(Key(), 1, 6, rapid.ID[string]).Draw(t, "node ids")
		nodes := types.OrderedMap[types.IRNode]{}
		for _, id := range ids {
			nodes.Set(id, types.IRNode{})
		}
		providesKeys := rapid.SliceOfNDistinct(Key(), 1, 5, rapid.ID[string]).Draw(t, "provides keys")
		localKeys := rapid.SliceOfNDistinct(Key(), 1, 3, rapid.ID[string]).Draw(t, "local keys")
		custom := rapid.SliceOfNDistinct(Key().Filter(isCustomMechanism), 1, 3, rapid.ID[string]).Draw(t, "custom mechanisms")
		mechanisms := append(slices.Clone(coreMechanisms), custom...)

		edges, outside := drawEdges(t, ids, &nodes, mechanisms, localKeys, providesKeys)

		provides := map[string]types.OrderedMap[string]{}
		declared := map[string]map[string]bool{}
		for _, id := range append(slices.Clone(ids), outside...) {
			switch rapid.IntRange(0, 5).Draw(t, "bag") {
			case 0:
				// No bag for this id.
			case 1:
				provides[id] = types.OrderedMap[string]{}
			default:
				bag := types.OrderedMap[string]{}
				for _, key := range drawKeySet(t, "bag keys", providesKeys, 3) {
					bag.Set(key, rapid.String().Draw(t, "provides value"))
				}
				provides[id] = bag
			}
			if rapid.Bool().Draw(t, "declaration read") {
				set := map[string]bool{}
				for _, key := range drawKeySet(t, "declared keys", providesKeys, 1) {
					set[key] = true
				}
				declared[id] = set
			}
		}

		return WiringCase{
			Graph: &types.IRGraph{
				APIVersion: types.IRAPIVersion,
				Kind:       types.IRKind,
				Spec:       types.IRSpec{Nodes: nodes, Edges: edges},
			},
			Provides: provides,
			Declared: declared,
		}
	})
}

// drawEdges draws the edges of a WiringCase, in author order, and returns them
// with the ids outside the graph that they target, in the order first targeted.
func drawEdges(
	t *rapid.T,
	ids []string,
	nodes *types.OrderedMap[types.IRNode],
	mechanisms, localKeys, providesKeys []string,
) ([]types.IREdge, []string) {
	type delivery struct{ source, mechanism, localKey string }
	readAs := map[[2]string]bool{}
	delivered := map[delivery]bool{}
	var edges []types.IREdge
	var outside []string
	for range rapid.IntRange(0, 10).Draw(t, "edges") {
		source := rapid.SampledFrom(ids).Draw(t, "source")
		var target string
		if rapid.IntRange(0, 4).Draw(t, "target outside the graph") == 0 {
			target = Key().Filter(func(id string) bool {
				_, isNode := nodes.Get(id)
				return !isNode
			}).Draw(t, "outside target")
		} else {
			target = rapid.SampledFrom(ids).Draw(t, "target")
		}
		alias := Key().Draw(t, "alias")
		key := alias
		if key == "" {
			key = target
		}
		if readAs[[2]string{source, key}] {
			continue
		}
		readAs[[2]string{source, key}] = true

		named := rapid.Permutation(mechanisms).Draw(t, "mechanism order")
		named = named[:rapid.IntRange(0, len(named)).Draw(t, "mechanisms named")]
		inject := types.OrderedMap[types.OrderedMap[string]]{}
		for _, mechanism := range named {
			entries := types.OrderedMap[string]{}
			for range rapid.IntRange(0, 3).Draw(t, "entries") {
				localKey := drawMostlyFrom(t, "local key", localKeys)
				providesKey := drawMostlyFrom(t, "from", providesKeys)
				at := delivery{source, mechanism, localKey}
				if delivered[at] {
					continue
				}
				delivered[at] = true
				entries.Set(localKey, providesKey)
			}
			inject.Set(mechanism, entries)
		}

		edges = append(edges, types.IREdge{
			Source:            source,
			Target:            target,
			Socket:            Key().Draw(t, "socket"),
			Alias:             alias,
			SocketDeclaration: types.SocketDeclarationDeclared,
			Inject:            inject,
		})
		if _, isNode := nodes.Get(target); !isNode && !slices.Contains(outside, target) {
			outside = append(outside, target)
		}
	}
	return edges, outside
}

// drawMostlyFrom draws a key of pool three times in four, and otherwise a key
// from Key, which pool may not hold.
func drawMostlyFrom(t *rapid.T, label string, pool []string) string {
	if rapid.IntRange(0, 3).Draw(t, label+" outside the pool") == 0 {
		return Key().Draw(t, label)
	}
	return rapid.SampledFrom(pool).Draw(t, label)
}

// drawKeySet draws distinct keys: the keys of pool in a drawn order, each kept
// with probability keep/(keep+1), then up to two keys from Key.
func drawKeySet(t *rapid.T, label string, pool []string, keep int) []string {
	var keys []string
	for _, key := range rapid.Permutation(pool).Draw(t, label+" order") {
		if rapid.IntRange(0, keep).Draw(t, label+" keeps a pool key") > 0 {
			keys = append(keys, key)
		}
	}
	for _, key := range rapid.SliceOfN(Key(), 0, 2).Draw(t, label+" outside the pool") {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// isCustomMechanism reports whether a drawn name is free to name a custom
// mechanism: any name but the three core ones.
func isCustomMechanism(name string) bool {
	return !slices.Contains(coreMechanisms, name)
}
