// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// ConnectionOriginKey addresses one origin's connection: the consuming node,
// the surface that drew the connection, and the socket and alias it wires.
//
// The origin is in the key because the node, socket and alias are not an
// identity. Two attachments on one node may each write one socket and one alias,
// and the component itself may write the same pair, so a key without the origin
// names up to three separately authored blocks at once — and a rule keyed that
// way reads one of them for all three and reports the other two as approved.
type ConnectionOriginKey struct {
	Node       string
	Kind       string
	Attachment string
	Socket     string
	Alias      string

	// Target is the node the connection resolves to. It is in the key because
	// two origins writing one socket and one alias may name different targets,
	// and each delivers against the one it named — so a key without it would
	// answer one origin's question with the other's target.
	Target string

	// ExportedComponent is the name the connection adds for a component the
	// target's type exports, empty where it reaches the whole component. It is in
	// the key for the reason Target is.
	ExportedComponent string
}

// OriginatedConnections is the compilation product the originated-connection
// axis and its fact are both read from: every connection the composition drew,
// paired with the surface that drew it and with the delivery that connection
// dictates as the author wrote it.
//
// # Why it is held rather than derived at each reader
//
// Two of the three things it carries are gone by the time anything downstream
// could ask for them.
//
// The delivery AS AUTHORED is dropped in the conversion into the finalised
// graph: an edge's delivery is stored there as one string per delivery key, so a
// literal and a reference to a published key become the same shape. A rule
// refusing a reference to a key nothing publishes, read off the converted form,
// would refuse every literal as well.
//
// The site an origin's own block was written at is settled while the authoring
// tiers are read and is recorded nowhere afterwards. The finalised graph records
// which attachment instance drew an edge; which surface DECLARED that attachment
// — the component's own block, a scope in either document, or a component entry
// in the Release — it does not record at all. Recovering it later would mean
// re-walking the authoring documents and matching an edge back to a block, which
// is an elimination over the surfaces that can draw a connection, and an
// elimination is only ever as complete as that enumeration.
//
// # What it holds, and what bounds it
//
// One entry per distinct origin key, in the order the composition drew the
// connections, plus the authored delivery payloads under each key, plus one
// record per connection drawn on each node with the file and key path its entry
// was written at. It holds no authoring document and no edge: the entries and
// records are coordinate values and small sites, and the payloads are the
// delivery blocks alone.
//
// A key naming more than one connection is possible and is answered completely
// rather than partially. One attachment instance name declared at two scopes
// draws one connection from each, and where the two wire one socket and one
// alias to one target the key names them alike and cannot separate them — but
// every payload under it is retained, so a rule over the fact examines both.
type OriginatedConnections struct {
	// entries is the enumeration, one per distinct origin key, in the order
	// the composition drew the connections. It is the order the connections
	// reach the rules in, so it is the order their findings are reported in.
	entries []OriginatedConnectionEntry

	// delivery is every authored delivery payload each origin key names, in
	// the same order. Addressed by key only and never iterated, so no order it
	// holds reaches the output.
	delivery map[ConnectionOriginKey][]types.OrderedMap[any]

	// byEdge is the origin recorded for each connection, keyed by the node,
	// the origin's kind and attachment, and the socket and alias the
	// connection wires. It serves the edge axis, which holds no target and so
	// cannot address the key above. The socket and alias are in the key
	// because one attachment name may be written in two blocks that each draw
	// connections — the Aggregate's entry and the Release's entry for the
	// same component — and each connection is positioned at its own block.
	// Addressed by key only and never iterated.
	byEdge map[edgeOrigin]constraint.ConnectionOrigin

	// drawn is every connection drawn on each node, one record per connection
	// rather than one per origin key, in the order the composition drew them.
	// It is held beside the enumeration because the enumeration collapses two
	// connections sharing an origin key into one entry — a list naming one
	// target twice is two connections and one key — and a rule counting the
	// connections a node holds under one alias has to see both. Addressed by
	// the node only and never iterated.
	drawn map[string][]constraint.NodeConnection
}

// blockSocket is one drawing block's socket on one node: the connections an
// origin's block wires on that socket, in the order the block lists them.
type blockSocket struct {
	node       string
	kind       string
	attachment string
	socket     string
}

// edgeOrigin is one connection on one node as the edge axis can address it:
// the origin's kind and attachment, and the socket and alias it wires.
type edgeOrigin struct {
	Node       string
	Kind       string
	Attachment string
	Socket     string
	Alias      string
}

// OriginatedConnectionEntry is one origin's connection as this product records
// it: the coordinate values a rule is invoked for, and the provenance a locator
// is built from.
type OriginatedConnectionEntry struct {
	// Node is the consuming node, by the identity every keyed fact takes.
	Node string

	// Origin is the surface that drew the connection, with the site that
	// surface's own block was written at.
	Origin constraint.ConnectionOrigin

	// Socket and Alias are the connection within its consumer, Target is the node
	// it resolves to, and ExportedComponent the name of the one that node's type
	// exports, empty where the connection reaches the whole component.
	Socket            string
	Alias             string
	Target            string
	ExportedComponent string

	// SynthesizedAlias reports whether the alias was composed by the compiler
	// rather than written by the author as a key.
	SynthesizedAlias bool
}

// Entries is the enumeration this product holds, in the order the composition
// drew the connections.
func (c *OriginatedConnections) Entries() []OriginatedConnectionEntry {
	if c == nil {
		return nil
	}
	return c.entries
}

// deliveryOf is every authored delivery payload one origin key names, in the
// order the composition drew them, and nil when the product holds none for it.
//
// Every reader addresses the product through here rather than composing the key
// where it reads, for the reason [AttachmentSites.siteOf] gives: the key is a
// composite, and a field added to it is silently defaulted in whatever keyed
// literal does not set it, so a second reader spelling its own key would go on
// compiling while addressing a different entry than the writer wrote.
func (c *OriginatedConnections) deliveryOf(node, kind, attachment, socket, alias, target, exported string) []types.OrderedMap[any] {
	if c == nil {
		return nil
	}
	return c.delivery[ConnectionOriginKey{
		Node:              node,
		Kind:              kind,
		Attachment:        attachment,
		Socket:            socket,
		Alias:             alias,
		Target:            target,
		ExportedComponent: exported,
	}]
}

// drawnOn is every connection drawn on one node, in the order the composition
// drew them, and nil for a node the product holds none for.
func (c *OriginatedConnections) drawnOn(node string) []constraint.NodeConnection {
	if c == nil {
		return nil
	}
	return c.drawn[node]
}

// originOfEdge is the origin recorded for one finalised edge, addressed by the
// coordinates that edge carries.
//
// It exists so the edge axis and the originated-connection axis position their
// findings from ONE record of where each origin's block was written. The edge
// axis carries no target and cannot address this product's own key, so it asks
// by the origin together with the socket and alias it wires.
//
// An origin the product holds no entry for yields the zero origin, which names
// no site and leaves the locator at the consuming component's own dependency
// block.
func (c *OriginatedConnections) originOfEdge(node, kind, attachment, socket, alias string) constraint.ConnectionOrigin {
	if c == nil {
		return constraint.ConnectionOrigin{}
	}
	return c.byEdge[edgeOrigin{Node: node, Kind: kind, Attachment: attachment, Socket: socket, Alias: alias}]
}

// NewOriginatedConnections pairs every connection the composition drew with the
// surface that drew it and with the delivery that connection dictates as
// authored.
//
// The connection set is the composition's own, taken whole rather than re-read
// from the authoring documents: every surface that draws a connection has
// contributed to it by the time the composition finishes, and a second reading
// of those documents could name connections the composition does not hold.
//
// The origin's site is read from the tiers that declare attachments, through
// the same collectors the attachment cascade reads them with, so a site recorded
// here and a site recorded for one of that attachment's configuration leaves
// come from one reading of one document.
//
// It returns nil when the composition or the graph is absent. A product built
// from nothing would enumerate no connection at all, and a rule invoked zero
// times reports exactly what a rule invoked and satisfied reports.
func NewOriginatedConnections(
	graph *types.IRGraph,
	topo *topology.TopologyResult,
	res *resolver.ResolveResult,
) *OriginatedConnections {
	if graph == nil || topo == nil {
		return nil
	}
	out := &OriginatedConnections{
		delivery: map[ConnectionOriginKey][]types.OrderedMap[any]{},
		byEdge:   map[edgeOrigin]constraint.ConnectionOrigin{},
		drawn:    map[string][]constraint.NodeConnection{},
	}
	// One site table per node, folded on first sight, because the edge walk
	// below reaches a node's connections in composition order and several of
	// them routinely share an origin.
	tiers := map[string]attachmentTierSites{}
	seen := map[ConnectionOriginKey]bool{}
	positions := map[blockSocket]int{}

	for _, edge := range topo.Edges {
		topoNode, held := topo.Nodes.Get(edge.Source)
		if !held || topoNode == nil {
			// A connection whose consumer is not in the node set has no block
			// for its locator to be named relative to. The composition does not
			// produce that shape; the guard keeps a rule from being handed a
			// coordinate whose provenance would have to be invented.
			continue
		}
		if _, folded := tiers[edge.Source]; !folded {
			tiers[edge.Source] = attachmentTiers(edge.Source, topoNode, topo, res)
		}
		origin := originOf(edge, edge.Source, topoNode, tiers[edge.Source], res)
		key := ConnectionOriginKey{
			Node:              edge.Source,
			Kind:              origin.Kind,
			Attachment:        origin.Attachment,
			Socket:            edge.Socket,
			Alias:             edge.Alias,
			Target:            edge.Target,
			ExportedComponent: edge.ExportedComponent,
		}
		out.byEdge[edgeOrigin{
			Node:       edge.Source,
			Kind:       origin.Kind,
			Attachment: origin.Attachment,
			Socket:     edge.Socket,
			Alias:      edge.Alias,
		}] = origin
		synthesized := aliasIsDerived(graph, edge.Source, edge.Socket, origin.Kind)
		if !seen[key] {
			seen[key] = true
			out.entries = append(out.entries, OriginatedConnectionEntry{
				Node:              edge.Source,
				Origin:            origin,
				Socket:            edge.Socket,
				Alias:             edge.Alias,
				Target:            edge.Target,
				ExportedComponent: edge.ExportedComponent,
				SynthesizedAlias:  synthesized,
			})
		}
		out.delivery[key] = append(out.delivery[key], resolver.InjectMechanismPayloads(edge.Inject))

		// Every connection is counted against its block's socket whether or not a
		// record is kept for it, so a position is the entry's place among
		// everything that block drew rather than among what this product kept.
		block := blockSocket{node: edge.Source, kind: origin.Kind, attachment: origin.Attachment, socket: edge.Socket}
		positions[block]++
		irNode, inGraph := graph.Spec.Nodes.Get(edge.Source)
		if !inGraph {
			// The place an entry was written is named relative to the node's own
			// block in the graph, for the reason the enumeration over the graph
			// skips such an edge: there is nothing to name it relative to.
			continue
		}
		file, locator := constraint.ConnectionLocation(
			NodeInstanceOf(edge.Source, irNode), origin, edge.Socket, edge.Alias, synthesized)
		out.drawn[edge.Source] = append(out.drawn[edge.Source], constraint.NodeConnection{
			Socket:            edge.Socket,
			Alias:             edge.Alias,
			Target:            edge.Target,
			ExportedComponent: edge.ExportedComponent,
			Origin:            origin.Kind,
			Attachment:        origin.Attachment,
			SourceFile:        file,
			Locator:           locator,
			Position:          blockPosition(origin, tiers[edge.Source].shared, positions[block]),
		})
	}
	return out
}

// blockPosition is a connection's place among the connections its drawing block
// wires on its socket, given its count so far, or zero where that count does not
// name a place in one block.
//
// Two origins are the zero case, and each for a reason of its own. The Release's
// edge surface draws a connection only for an entry naming a target at a
// coordinate nothing else drew, so its count skips the entries that configure
// rather than draw and is no entry's place. And an attachment instance name
// declared at more than one tier is counted under the name across every block
// declaring it, so the count runs on across blocks and is no one block's place.
func blockPosition(origin constraint.ConnectionOrigin, shared map[string]bool, count int) int {
	switch {
	case origin.Kind == constraint.OriginRelease:
		return 0
	case origin.Kind == constraint.OriginAttachment && shared[origin.Attachment]:
		return 0
	default:
		return count
	}
}

// originOf is the surface one connection was drawn from, with the site that
// surface's own block was written at.
//
// The three kinds are read off the marks the composition stamped on the
// connection and never inferred from its content: the Release's edge surface
// stamps its own origin, an attachment's block stamps the attachment instance it
// came from, and a connection carrying neither mark was drawn by the consuming
// component's own dependency block. So the kind is a reading of what the
// composition recorded rather than an elimination over the surfaces that could
// have drawn it.
//
// A connection an attachment drew is positioned at the block the composition
// stamped as the one that drew it, read from the site table under that block's
// surface: one attachment name may be written in several blocks, and only the one
// holding the dependency block drew the connection. A connection whose block the
// table holds no entry for keeps the origin's identity and carries no site. That
// is the mechanical form of not inventing a locator: the coordinate still reaches
// the rule, and the finding lands at file level rather than at a path the file
// does not contain.
func originOf(
	edge topology.NormalizedEdge,
	nodeID string,
	topoNode *topology.TopologyNode,
	tiers attachmentTierSites,
	res *resolver.ResolveResult,
) constraint.ConnectionOrigin {
	switch {
	case edge.OriginRelease:
		// A boundary normalization synthesized is not one any file spells: it
		// holds the components a Release wrote at its top level, so an entry
		// placed in one was written at that top level and its site names no
		// scope.
		scope := topoNode.BoundaryPath
		if topoNode.SynthesizedBoundary {
			scope = ""
		}
		return constraint.ConnectionOrigin{
			Kind:       constraint.OriginRelease,
			Site:       constraint.AuthoredSite{ScopePath: scope, Component: nodeID},
			Document:   constraint.AuthoringDocumentRelease,
			SourceFile: releasePathOf(res),
		}
	case types.EdgeDrawnByAttachment(edge.OriginFeature, edge.OriginFeatureInstance):
		origin, recorded := tiers.drawnBy(edge.OriginSurface, edge.OriginFeatureInstance)
		if !recorded {
			return constraint.ConnectionOrigin{
				Kind:       constraint.OriginAttachment,
				Attachment: edge.OriginFeatureInstance,
			}
		}
		return origin
	default:
		return constraint.ConnectionOrigin{
			Kind:       constraint.OriginComponent,
			Site:       componentOwnSite(topoNode, nodeID),
			Document:   constraint.AuthoringDocumentAggregate,
			SourceFile: topoNode.SourceFile,
		}
	}
}

// attachmentOrigins is, per attachment instance name a node carries, where that
// attachment's own block was written.
//
// It walks the same four declaring tiers the attachment cascade walks, through
// the same collectors, in the same order — a component's own attachment block,
// then the scopes of the document declaring the component outward-in, then the
// Release's scopes, then
// the Release's own entry for the component. Reading them through the same
// collectors is what keeps this answer and the cascade's per-leaf answer from
// being two readings free to disagree.
//
// The FIRST tier to declare an instance name wins the entry, which mirrors the
// order the cascade appends an attachment's name in. Where two tiers declare one
// name the cascade folds them into a single attachment, and either tier's site
// is a real place that attachment is declared. A connection is not positioned by
// this answer: the composition stamps each connection with the surface of the
// block that drew it, and [attachmentTierSites.drawnBy] reads the site recorded
// for that surface.
func attachmentOrigins(
	nodeID string,
	topoNode *topology.TopologyNode,
	topo *topology.TopologyResult,
	res *resolver.ResolveResult,
) map[string]constraint.ConnectionOrigin {
	return attachmentTiers(nodeID, topoNode, topo, res).first
}

// attachmentTierSites is one node's reading of the tiers that declare
// attachments: per instance name, the site of the first tier declaring it and of
// the first block of each surface declaring it, and the names more than one tier
// declares.
type attachmentTierSites struct {
	// first is [attachmentOrigins]: the site of the first tier declaring each
	// name.
	first map[string]constraint.ConnectionOrigin

	// bySurface is the site of the first block of one surface declaring each
	// name, which is the block a connection stamped with that surface was drawn
	// by wherever the surface holds one block for the name.
	bySurface map[surfaceAttachment]constraint.ConnectionOrigin

	// shared names the instance names more than one tier declares — the names
	// whose first site is one of several real declaring blocks rather than the
	// only one.
	shared map[string]bool
}

// surfaceAttachment is one attachment name as one surface declares it.
type surfaceAttachment struct {
	surface    string
	attachment string
}

// drawnBy is the site of the block that drew a connection stamped with the
// given surface and attachment name: that surface's block for the name where
// the table holds one, and otherwise the first tier declaring the name.
func (t attachmentTierSites) drawnBy(surface, attachment string) (constraint.ConnectionOrigin, bool) {
	if origin, held := t.bySurface[surfaceAttachment{surface: surface, attachment: attachment}]; held {
		return origin, true
	}
	origin, held := t.first[attachment]
	return origin, held
}

// attachmentTiers is the one walk of the tiers: [attachmentOrigins] and the
// per-surface sites a connection is positioned by both read it, so the site
// recorded for a name, the site recorded for each block writing it and the
// report that the name was declared more than once come from one reading and
// cannot disagree about which tiers were read.
func attachmentTiers(
	nodeID string,
	topoNode *topology.TopologyNode,
	topo *topology.TopologyResult,
	res *resolver.ResolveResult,
) attachmentTierSites {
	out := attachmentTierSites{
		first:     map[string]constraint.ConnectionOrigin{},
		bySurface: map[surfaceAttachment]constraint.ConnectionOrigin{},
		shared:    map[string]bool{},
	}
	record := func(surface, instance string, origin constraint.ConnectionOrigin) {
		if instance == "" {
			return
		}
		key := surfaceAttachment{surface: surface, attachment: instance}
		if _, held := out.bySurface[key]; !held {
			out.bySurface[key] = origin
		}
		if _, held := out.first[instance]; held {
			out.shared[instance] = true
			return
		}
		out.first[instance] = origin
	}

	for _, fa := range topo.FeatureAttachments[nodeID] {
		record(constraint.ContributionAggregateComponent, fa.InstanceName, constraint.ConnectionOrigin{
			Kind:       constraint.OriginAttachment,
			Attachment: fa.InstanceName,
			Site:       componentOwnSite(topoNode, nodeID),
			Document:   constraint.AuthoringDocumentAggregate,
			SourceFile: topoNode.SourceFile,
		})
	}
	if res == nil {
		return out
	}
	// A scope attachment was written in the document declaring the node: the
	// Aggregate's own file for a component it declares, and the module's file for
	// a component a module contributed.
	scopeFile := res.AggregatePath
	if moduleContributed(topoNode) {
		scopeFile = topoNode.SourceFile
	}
	scoped, _ := scopeAttachments(topoNode, topo, res.Aggregate)
	for _, sf := range scoped {
		record(constraint.ContributionSubsystem, sf.name, constraint.ConnectionOrigin{
			Kind:       constraint.OriginAttachment,
			Attachment: sf.name,
			Site:       constraint.AuthoredSite{ScopePath: sf.scopePath},
			Document:   constraint.AuthoringDocumentAggregate,
			SourceFile: scopeFile,
		})
	}
	if res.Release == nil {
		return out
	}
	if topoNode.BoundaryPath != "" {
		for _, bf := range collectBoundaryWideFeatures(res.Release.Spec.Boundaries, topoNode.BoundaryPath) {
			record(constraint.ContributionReleaseBoundary, bf.name, constraint.ConnectionOrigin{
				Kind:       constraint.OriginAttachment,
				Attachment: bf.name,
				Site:       constraint.AuthoredSite{ScopePath: bf.scopePath},
				Document:   constraint.AuthoringDocumentRelease,
				SourceFile: res.ReleasePath,
			})
		}
	}
	for _, cf := range collectReleaseComponentFeatures(res.Release.Spec.Boundaries, nodeID) {
		record(constraint.ContributionReleaseComponent, cf.name, constraint.ConnectionOrigin{
			Kind:       constraint.OriginAttachment,
			Attachment: cf.name,
			Site:       constraint.AuthoredSite{ScopePath: cf.scopePath, Component: nodeID},
			Document:   constraint.AuthoringDocumentRelease,
			SourceFile: res.ReleasePath,
		})
	}
	return out
}

// releasePathOf is the Release's file, empty when no resolve result is in
// hand. An empty one leaves a Release-drawn connection unpositioned rather
// than positioned in a document it was not written in.
func releasePathOf(res *resolver.ResolveResult) string {
	if res == nil {
		return ""
	}
	return res.ReleasePath
}
