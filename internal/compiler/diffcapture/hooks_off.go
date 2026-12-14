// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build !verification

package diffcapture

import (
	"context"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// Enabled reports whether this build records. It is false without the
// verification build tag, so every call site guarded by it is removed by the
// compiler, and every hook below does nothing.
const Enabled = false

// Document records one Aggregate document as flattening read it, after the
// documents read before it. The root Aggregate's document, whose prefix is
// empty, starts a new composition, holding no flattened result until flattening
// returns: a build that runs flattening more than once records the last run.
func Document(ctx context.Context, document AggregateDocument) {}

// Flattened records the composition flattening returned, in the run whose root
// document was recorded last.
func Flattened(ctx context.Context, flattened FlattenResult) {}

// BeforeExpansion records the attachment names every component
// annotation-driven expansion visits held before it ran. It starts a new record
// of the attachment cascade: the placement, the Release tree, the side table,
// the defaults and every node's cascade recorded before it are dropped, so a
// build that runs the expansion more than once records the last run.
func BeforeExpansion(ctx context.Context, held Pairs[Couple, List[string]]) {}

// Release records the Release's boundary tree the attachment cascade reads, as
// the graph build starts. It drops the placement and the side table recorded
// before, which [NodePlacement] and [SideTable] record next, and the defaults
// and the cascade start empty: like the composition, the cascade's sections
// hold the last graph build.
func Release(ctx context.Context, tree ReleaseTree) {}

// NodePlacement records the boundary path each node of the graph is placed
// under, for every node, as the graph build starts. It stores a copy.
func NodePlacement(ctx context.Context, placement Pairs[string, string]) {}

// SideTable records the annotation side table the attachment cascade reads.
func SideTable(ctx context.Context, table Pairs[ProvenanceKey, ProvenanceRecord]) {}

// Defaults records the declared defaults the cascade read for each Feature
// type, after the types recorded before.
func Defaults(ctx context.Context, defaults Pairs[string, FeatureDefaults]) {}

// Cascade records one node's attachment cascade.
func Cascade(ctx context.Context, node string, cascade CascadeNode) {}

// AuthoredNodes records the component instances flattening met.
func AuthoredNodes(ctx context.Context, nodes List[AuthoredNode]) {}

// AuthoredConnections records the connection entries the edge pass reads.
func AuthoredConnections(ctx context.Context, connections Connections) {}

// TopologyEdges records the edges the composition drew.
func TopologyEdges(ctx context.Context, edges List[Edge]) {}

// Graph records the graph's node identities and edges.
func Graph(ctx context.Context, graph *types.IRGraph) {}

// Provides records every node's evaluated provides and, for the nodes whose
// declaration was read, the provides keys its Component declares, both in the
// order given.
func Provides(ctx context.Context, order []string, provides map[string]types.OrderedMap[string], declared map[string]map[string]bool) {
}

// SelfInjectEntries records a component's own injection block as its delivery
// read it.
func SelfInjectEntries(ctx context.Context, node string, entries SelfEntries) {}

// Pipe records a node's pipe at one stage.
func Pipe(ctx context.Context, node string, stage Stage, pipe types.InjectPipe) {}

// Augment records the bag a boundary-scope FeatureRecipe's evaluation adds
// over the target bag of the edge at edgeIndex, whose source is node.
func Augment(ctx context.Context, node string, edgeIndex int, bag types.OrderedMap[string]) {}

// AttachmentInject records the attachment inject blocks a node's attachment
// delivery read.
func AttachmentInject(ctx context.Context, node string, entries List[AttachmentInjectBlock]) {}

// Uses records a node's connection view.
func Uses(ctx context.Context, node string, uses types.OrderedMap[types.EnrichedEdge]) {}

// StampBefore records a node's pipe as the cross-boundary placeholder stamp
// finds it.
func StampBefore(ctx context.Context, node string, pipe types.InjectPipe) {}

// Stamp records a node's pipe as the stamp left it, the positions of the edges
// it fired for, and the placeholders those edges' provides keys are written as.
func Stamp(ctx context.Context, node string, pipe types.InjectPipe, firing List[int], placeholders Pairs[LinkKey, string]) {
}

// Placement records that producer placed a file at an output path.
func Placement(ctx context.Context, path string, producer Producer) {}

// BeforeLink records the output paths before the cross-boundary link pass.
func BeforeLink(ctx context.Context, paths []string) {}

// Outputs records the build's output paths, sorted as the build lists its
// output, each with the producers placed there: each producer once, in the order
// of its coordinates, since placements arrive in no order of their own.
func Outputs(ctx context.Context, paths []string) {}

// Universe records every producer the build's declarations admit.
func Universe(ctx context.Context, universe ProducerUniverse) {}
