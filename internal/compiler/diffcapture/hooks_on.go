// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build verification

package diffcapture

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// Enabled reports whether this build records. It is true under the
// verification build tag.
const Enabled = true

// Sink collects one build's record. A build records into the sink its context
// carries ([WithSink]); a build whose context carries none records nothing.
//
// Every hook stores a copy that shares no storage with the build, because the
// render keeps writing to the values a hook is handed. A hook handed a value
// built from this package's own constructors stores that value, which those
// constructors copied out of the build.
//
// A hook that reaches one coordinate twice — a node, an edge, a path — writes
// over what the first reach recorded there and keeps its position.
type Sink struct {
	mu  sync.Mutex
	rec Record
	// stampBefore holds each node's pipe as the stamp found it, until the stamp
	// returns. Read by node only.
	stampBefore map[string]PipeSnapshot
	// placed holds the producers that placed a file at each output path. Read by
	// path only.
	placed map[string][]Producer
}

// NewSink returns an empty sink.
func NewSink() *Sink {
	return &Sink{stampBefore: map[string]PipeSnapshot{}, placed: map[string][]Producer{}}
}

type sinkKey struct{}

// WithSink returns a context carrying s, for a build to record into.
func WithSink(ctx context.Context, s *Sink) context.Context {
	return context.WithValue(ctx, sinkKey{}, s)
}

// Record returns what the build recorded, in [Format]. Its ID is empty for the
// caller to name. It is read once the build has returned.
func (s *Sink) Record() Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.rec
	r.Format = Format
	return r
}

// record runs write against the record of the sink ctx carries, if any.
func record(ctx context.Context, write func(s *Sink)) {
	s, _ := ctx.Value(sinkKey{}).(*Sink)
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	write(s)
}

// Document records one Aggregate document as flattening read it, after the
// documents read before it. The root Aggregate's document, whose prefix is
// empty, starts a new composition, holding no flattened result until flattening
// returns: a build that runs flattening more than once records the last run.
func Document(ctx context.Context, document AggregateDocument) {
	record(ctx, func(s *Sink) {
		if document.Prefix == "" {
			s.rec.Composition = &Composition{Documents: List[AggregateDocument]{document}}
			return
		}
		c := compositionOf(&s.rec)
		c.Documents = append(c.Documents, document)
	})
}

// Flattened records the composition flattening returned, in the run whose root
// document was recorded last.
func Flattened(ctx context.Context, flattened FlattenResult) {
	record(ctx, func(s *Sink) {
		compositionOf(&s.rec).Flattened = &flattened
	})
}

// BeforeExpansion records the attachment names every component
// annotation-driven expansion visits held before it ran. It starts a new record
// of the attachment cascade: the placement, the Release tree, the side table,
// the defaults and every node's cascade recorded before it are dropped, so a
// build that runs the expansion more than once records the last run.
func BeforeExpansion(ctx context.Context, held Pairs[Couple, List[string]]) {
	record(ctx, func(s *Sink) {
		s.rec.BeforeExpansion = &held
		s.rec.Placement = nil
		s.rec.Release = nil
		s.rec.SideTable = nil
		s.rec.Defaults = nil
		s.rec.Cascade = nil
	})
}

// Release records the Release's boundary tree the attachment cascade reads, as
// the graph build starts. It drops the placement and the side table recorded
// before, which [NodePlacement] and [SideTable] record next, and the defaults
// and the cascade start empty: like the composition, the cascade's sections
// hold the last graph build.
func Release(ctx context.Context, tree ReleaseTree) {
	record(ctx, func(s *Sink) {
		s.rec.Release = &tree
		s.rec.Placement = nil
		s.rec.SideTable = nil
		s.rec.Defaults = &Pairs[string, FeatureDefaults]{}
		s.rec.Cascade = &Pairs[string, CascadeNode]{}
	})
}

// NodePlacement records the boundary path each node of the graph is placed
// under, for every node, as the graph build starts. It stores a copy.
func NodePlacement(ctx context.Context, placement Pairs[string, string]) {
	record(ctx, func(s *Sink) {
		copied := slices.Clone(placement)
		s.rec.Placement = &copied
	})
}

// SideTable records the annotation side table the attachment cascade reads.
func SideTable(ctx context.Context, table Pairs[ProvenanceKey, ProvenanceRecord]) {
	record(ctx, func(s *Sink) {
		s.rec.SideTable = &table
	})
}

// Defaults records the declared defaults the cascade read for each Feature
// type, after the types recorded before.
func Defaults(ctx context.Context, defaults Pairs[string, FeatureDefaults]) {
	record(ctx, func(s *Sink) {
		for _, d := range defaults {
			setIn(&s.rec.Defaults, d.Key, d.Value)
		}
	})
}

// Cascade records one node's attachment cascade.
func Cascade(ctx context.Context, node string, cascade CascadeNode) {
	record(ctx, func(s *Sink) {
		setIn(&s.rec.Cascade, node, cascade)
	})
}

// AuthoredNodes records the component instances flattening met.
func AuthoredNodes(ctx context.Context, nodes List[AuthoredNode]) {
	record(ctx, func(s *Sink) {
		nodesOf(&s.rec).Authored = &nodes
	})
}

// AuthoredConnections records the connection entries the edge pass reads.
func AuthoredConnections(ctx context.Context, connections Connections) {
	record(ctx, func(s *Sink) {
		s.rec.Connections = &connections
	})
}

// TopologyEdges records the edges the composition drew.
func TopologyEdges(ctx context.Context, edges List[Edge]) {
	record(ctx, func(s *Sink) {
		s.rec.TopologyEdges = &edges
	})
}

// Graph records the graph's node identities and edges.
func Graph(ctx context.Context, graph *types.IRGraph) {
	if graph == nil {
		return
	}
	record(ctx, func(s *Sink) {
		ir := List[string](slices.Clone(graph.Spec.Nodes.Keys()))
		identities := make(Pairs[string, Identity], 0, graph.Spec.Nodes.Len())
		for id, node := range graph.Spec.Nodes.All() {
			identities = append(identities, Pair[string, Identity]{Key: id, Value: IdentityOf(node)})
		}
		nodes := nodesOf(&s.rec)
		nodes.IR = &ir
		nodes.Identities = &identities
		edges := make(List[Edge], 0, len(graph.Spec.Edges))
		for _, e := range graph.Spec.Edges {
			edges = append(edges, GraphEdgeOf(e))
		}
		s.rec.IREdges = &edges
	})
}

// Provides records every node's evaluated provides and, for the nodes whose
// declaration was read, the provides keys its Component declares, both in the
// order given.
func Provides(ctx context.Context, order []string, provides map[string]types.OrderedMap[string], declared map[string]map[string]bool) {
	record(ctx, func(s *Sink) {
		bags := Pairs[string, Bag]{}
		keys := Pairs[string, List[string]]{}
		for _, node := range order {
			if bag, ok := provides[node]; ok {
				bags.Set(node, BagOf(bag))
			}
			if set, ok := declared[node]; ok {
				// A declaration is a set of keys with no order of its own, so it is
				// written sorted.
				names := make(List[string], 0, len(set))
				for key := range set {
					names = append(names, key)
				}
				slices.Sort(names)
				keys.Set(node, names)
			}
		}
		s.rec.Provides = &bags
		s.rec.Declared = &keys
	})
}

// SelfInjectEntries records a component's own injection block as its delivery
// read it.
func SelfInjectEntries(ctx context.Context, node string, entries SelfEntries) {
	record(ctx, func(s *Sink) {
		setIn(&s.rec.SelfInject, node, entries)
	})
}

// Pipe records a node's pipe at one stage.
func Pipe(ctx context.Context, node string, stage Stage, pipe types.InjectPipe) {
	record(ctx, func(s *Sink) {
		if s.rec.Pipes == nil {
			s.rec.Pipes = &Pairs[string, NodePipes]{}
		}
		pipes, _ := s.rec.Pipes.Get(node)
		copied := PipeOf(pipe)
		switch stage {
		case StageSelf:
			pipes.Self = &copied
		case StageEdges:
			pipes.Edges = &copied
		case StageAttachments:
			pipes.Attachments = &copied
		}
		s.rec.Pipes.Set(node, pipes)
	})
}

// Augment records the bag a boundary-scope FeatureRecipe's evaluation adds
// over the target bag of the edge at edgeIndex, whose source is node.
func Augment(ctx context.Context, node string, edgeIndex int, bag types.OrderedMap[string]) {
	record(ctx, func(s *Sink) {
		setIn(&s.rec.Augment, edgeIndex, BagOf(bag))
	})
}

// AttachmentInject records the attachment inject blocks a node's attachment
// delivery read.
func AttachmentInject(ctx context.Context, node string, entries List[AttachmentInjectBlock]) {
	record(ctx, func(s *Sink) {
		setIn(&s.rec.AttachmentInject, node, entries)
	})
}

// Uses records a node's connection view.
func Uses(ctx context.Context, node string, uses types.OrderedMap[types.EnrichedEdge]) {
	record(ctx, func(s *Sink) {
		view := make(Pairs[string, UsesEntry], 0, uses.Len())
		for alias, edge := range uses.All() {
			view = append(view, Pair[string, UsesEntry]{
				Key: alias,
				Value: UsesEntry{
					Target: edge.Target, Socket: edge.Socket,
					ExportedComponent: edge.ExportedComponent, Provides: BagOf(edge.Provides),
				},
			})
		}
		setIn(&s.rec.Uses, node, view)
	})
}

// StampBefore records a node's pipe as the cross-boundary placeholder stamp
// finds it.
func StampBefore(ctx context.Context, node string, pipe types.InjectPipe) {
	record(ctx, func(s *Sink) {
		s.stampBefore[node] = PipeOf(pipe)
	})
}

// Stamp records a node's pipe as the stamp left it, the positions of the edges
// it fired for, and the placeholders those edges' provides keys are written as.
func Stamp(ctx context.Context, node string, pipe types.InjectPipe, firing List[int], placeholders Pairs[LinkKey, string]) {
	record(ctx, func(s *Sink) {
		before := s.stampBefore[node]
		delete(s.stampBefore, node)
		setIn(&s.rec.Stamp, node, StampSnapshot{Before: before, After: PipeOf(pipe), Firing: firing, Placeholders: placeholders})
	})
}

// Placement records that producer placed a file at an output path.
func Placement(ctx context.Context, path string, producer Producer) {
	record(ctx, func(s *Sink) {
		s.placed[path] = append(s.placed[path], producer)
	})
}

// BeforeLink records the output paths before the cross-boundary link pass.
func BeforeLink(ctx context.Context, paths []string) {
	record(ctx, func(s *Sink) {
		sorted := List[string](slices.Sorted(slices.Values(paths)))
		outputsOf(&s.rec).BeforeLink = &sorted
	})
}

// Outputs records the build's output paths, sorted as the build lists its
// output, each with the producers placed there: each producer once, in the order
// of its coordinates, since placements arrive in no order of their own.
func Outputs(ctx context.Context, paths []string) {
	record(ctx, func(s *Sink) {
		out := Pairs[string, List[Producer]]{}
		for _, path := range slices.Sorted(slices.Values(paths)) {
			producers := List[Producer]{}
			for _, p := range s.placed[path] {
				if !slices.ContainsFunc(producers, func(q Producer) bool { return producerOrder(p) == producerOrder(q) }) {
					producers = append(producers, p)
				}
			}
			slices.SortFunc(producers, func(a, b Producer) int { return strings.Compare(producerOrder(a), producerOrder(b)) })
			out.Set(path, producers)
		}
		outputsOf(&s.rec).Paths = &out
	})
}

// Universe records every producer the build's declarations admit.
func Universe(ctx context.Context, universe ProducerUniverse) {
	record(ctx, func(s *Sink) {
		outputsOf(&s.rec).Universe = &universe
	})
}

// producerOrder spells a producer's coordinates as one string that two
// producers share exactly when every coordinate is equal: each coordinate is
// length-prefixed, so no coordinate can run into the next.
func producerOrder(p Producer) string {
	var b strings.Builder
	field := func(s string) {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	field(p.Kind)
	field(p.Name)
	field(p.Scope)
	field(p.Provider)
	field(strconv.Itoa(len(p.Boundaries)))
	for _, boundary := range p.Boundaries {
		field(boundary)
	}
	field(strconv.Itoa(len(p.Contributors)))
	for _, c := range p.Contributors {
		field(producerOrder(c))
	}
	return b.String()
}

func compositionOf(r *Record) *Composition {
	if r.Composition == nil {
		r.Composition = &Composition{Documents: List[AggregateDocument]{}}
	}
	return r.Composition
}

func nodesOf(r *Record) *Nodes {
	if r.Nodes == nil {
		r.Nodes = &Nodes{}
	}
	return r.Nodes
}

func outputsOf(r *Record) *OutputRecord {
	if r.Outputs == nil {
		r.Outputs = &OutputRecord{}
	}
	return r.Outputs
}

func setIn[K comparable, V any](section **Pairs[K, V], k K, v V) {
	if *section == nil {
		*section = &Pairs[K, V]{}
	}
	(*section).Set(k, v)
}
