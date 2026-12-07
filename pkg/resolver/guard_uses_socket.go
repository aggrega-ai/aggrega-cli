// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// ReleaseEdgeEntry is one operator-authored per-edge connection collected from a
// Release: the consuming node ID, the socket and alias the entry sits under, the
// entry itself, and where in the document the author wrote it.
//
// It exists because the same Release edge surface is read at several points —
// once for every consuming node whose component type is knowable before
// flattening, once after flattening for the nodes that only exist then, and once
// as the axis a rule over an authored entry is invoked along. All of them read
// the entries through [ReleaseEdgeEntries], so none can disagree with the others
// about which entries a Release declares or in what order.
//
// The authoring site travels with the entry rather than being recovered by a
// second walk of the same tree. It is settled where the walk reaches the entry —
// which boundary held it, and which keys the author typed to reach the component
// — and a consumer matching an entry back against the document afterwards would
// be deriving a second answer to a question this walk already answered.
type ReleaseEdgeEntry struct {
	NodeID string
	Socket string
	Alias  string

	// BoundaryScopePath is the boundary the entry was written in, joined the way
	// that axis joins its levels.
	//
	// It is empty for an entry inside the boundary normalization synthesizes to
	// hold the components an author wrote at the document's top level. That is
	// not a boundary any file spells, so an entry under one is named at the
	// top-level shape the author did write, and the empty path is what says so.
	BoundaryScopePath string

	// ComponentKeys are the authoring keys reaching the consuming component's
	// own block from inside its boundary: the component container and the key
	// the author wrote when the boundary named the component directly, and the
	// routing container, the module, the component container and the local name
	// when a routing entry named it.
	ComponentKeys []string

	Entry types.ReleaseUsesEntry
}

// ReleaseComponentEntry is one component entry a Release's boundaries write: the
// node it names, where in the document the author wrote it, and the entry itself.
//
// It is the unit [ReleaseEdgeEntries] is folded from. A reader asking where a
// per-edge entry for a component belongs — whether or not the Release writes one
// yet — reads the component entry here rather than walking the boundary tree a
// second time, so the entry it names and the entries the guards judge are found
// by one walk.
type ReleaseComponentEntry struct {
	NodeID string

	// BoundaryScopePath is the boundary the entry was written in, joined the way
	// that axis joins its levels, and empty for the boundary normalization
	// synthesizes — exactly as on [ReleaseEdgeEntry].
	BoundaryScopePath string

	// ComponentKeys are the authoring keys reaching the component's own block from
	// inside its boundary, exactly as on [ReleaseEdgeEntry].
	ComponentKeys []string

	Component types.BoundaryComponent
}

// ReleaseComponentEntries walks the Release boundary tree (outer to inner, author
// order) and returns every component entry each boundary writes, whether or not
// it carries a per-edge `uses` block.
//
// The boundary each entry sits in is composed through the one rule that composes
// a boundary's scope path, so the value splits back into the levels a locator
// names rather than resting on a separator spelled here.
//
// The components of one boundary are read through the reconciled per-boundary
// map, which folds an entry a routing entry names together with one the boundary
// names directly. Nothing is lost to that fold: a Release placing one component
// twice is refused when the document loads, so by the time anything walks this
// the two entries cannot both exist.
func ReleaseComponentEntries(release *types.Release) []ReleaseComponentEntry {
	if release == nil {
		return nil
	}
	var out []ReleaseComponentEntry
	// The accumulator is the boundary a component sits in, which its locator is
	// read from. The visitor has no callback that fails, so the walk cannot.
	_ = types.WalkInstanceTree(release.Spec.Boundaries, types.BoundaryTree(), "", types.Boundary{},
		types.InstanceTreeVisitor[types.Boundary, types.BoundaryComponent, types.Boundary]{
			Path: constraint.JoinBoundaryScope,
			Enter: func(b types.Boundary, _, _ string, _ types.Boundary) types.Boundary {
				return b
			},
			Visit: func(bc types.BoundaryComponent, nodeID, scopePath string, _ bool, b types.Boundary) error {
				out = append(out, ReleaseComponentEntry{
					NodeID:            nodeID,
					BoundaryScopePath: scopePath,
					ComponentKeys:     types.BoundaryComponentLocator(b, nodeID),
					Component:         bc,
				})
				return nil
			},
		})
	return out
}

// ReleaseEdgeEntries flattens every per-edge `uses` entry on every component
// entry a Release's boundaries write into a deterministic slice: the component
// entries in the order [ReleaseComponentEntries] walks them, and each one's
// entries in author order.
func ReleaseEdgeEntries(release *types.Release) []ReleaseEdgeEntry {
	var out []ReleaseEdgeEntry
	for _, c := range ReleaseComponentEntries(release) {
		for socket, aliases := range c.Component.Uses.All() {
			for alias, e := range aliases.All() {
				out = append(out, ReleaseEdgeEntry{
					NodeID:            c.NodeID,
					Socket:            socket,
					Alias:             alias,
					BoundaryScopePath: c.BoundaryScopePath,
					ComponentKeys:     c.ComponentKeys,
					Entry:             e,
				})
			}
		}
	}
	return out
}

// ReleaseEntryCreatesEdge reports whether a Release per-edge `uses` entry draws
// a new edge, rather than configuring one that already exists.
//
// An entry naming a target creates an edge into a declared-but-unbound socket,
// pointing at an existing component. A targetless entry carries per-edge `infra`
// only and configures an edge some other authoring document already drew, so it
// draws nothing itself.
//
// The rule has one home because two readers ask it and must not disagree: the
// graph-build pass asks it to decide whether to draw the edge, and the
// Release-authored connection count (ReleaseAuthoredUsesSocketConnections),
// which the declared required-socket rule reads, asks it to decide whether a
// socket counts as bound. Were the two to answer differently, a socket the
// count omitted would be reported as missing its required binding while the
// graph that gets rendered wires it — a document rejected for a connection the
// build itself makes.
func ReleaseEntryCreatesEdge(entry types.ReleaseUsesEntry) bool {
	return entry.Target != ""
}

// ValidateFeatureUsesAgainstSchema validates an attachment's `uses` block against
// the attached catalog Feature's usesSchema: a socket the schema does not
// declare is refused, and a Feature declaring no usesSchema declares none, so no
// socket may be named. An unknown catalog Feature type is skipped silently. Used for every attachment on the one `features` surface,
// whatever the attachment produces: they all resolve through the Feature catalog
// kind.
//
// It is exported because it serves the stages the pre-flatten rules cannot
// reach: an attachment authored inside a sub-aggregate module, whose document is
// loaded only as the graph is flattened, and a dependency block written on an
// attachment entry whose type is empty — a Release entry for one component, or a
// subsystem attachment — whose Feature is the one the attachment carries on each
// component once the attachment cascade has folded. Every attachment
// surface an Aggregate or a Release declares while those documents are still in
// view, with the Feature it attaches named on it, is measured by the rules
// declared for those surfaces instead, so the coverage boundary between them is
// a division of labour rather than a hole.
//
// Both halts survive the relaxation on the component's own `uses` surface, and
// their survival is deliberate. An attachment does not author the Aggregate's
// topology; it participates in the topology the attached Feature declares, so the
// Feature's usesSchema is the whole of what its sockets may be. An author naming
// a socket their own component's type declares no entry for is authoring the
// product accepts, and the asymmetry between the two surfaces is what lets one
// relax without the other.
//
// Where each finding is positioned is the caller's, because only the caller
// knows which block wrote the attachment: at names the document's file and
// assembles the locator of one socket's entry. Where at names a component, every
// finding also names the component and the attachment in its detail, because a
// locator through a key holding the dialect's separator stops at the container
// that key sits in, and the detail is then the only place either appears.
func ValidateFeatureUsesAgainstSchema(entity string, at FeatureUsesSite, uses types.OrderedMap[types.FeatureUsesSocketValue], featType string, catalog CatalogLookup) []*ResolverError {
	catFeat, found := catalog.Feature(featType)
	if !found {
		return nil
	}

	// A Feature declaring no usesSchema is the most constrained answer, not an
	// absent one: its declared set is empty, so every socket is refused through
	// the same comparison as any other.
	declared := catFeat.Spec.UsesSchema.Keys()
	var errs []*ResolverError
	for socket := range uses.All() {
		if finding := UnknownUsesSocketFinding(entity, at.Locate(socket), at.File, featType, socket, declared, at.context()...); finding != nil {
			errs = append(errs, finding)
		}
	}
	return errs
}

// unknownUsesSocketAdvice is the remedy every refusal of an undeclared uses
// socket carries, whichever surface wrote the socket.
const unknownUsesSocketAdvice = "Name a socket the entity's usesSchema declares, or add this one to its usesSchema."

// socketDeclared is the comparison every refusal of an undeclared uses socket is
// made by: a socket is declared when the entity's declared set names it.
func socketDeclared(declared []string, socket string) bool {
	return slices.Contains(declared, socket)
}

// unknownUsesSocketDetail is the detail of every refusal of an undeclared uses
// socket: the entity that owns the surface (a Feature type or a component type),
// the socket the author wrote, then the sockets that entity declares in author
// order, the alternatives an author picks from. An entity declaring none leaves
// the list empty.
func unknownUsesSocketDetail(owner, socket string, declared []string) []constraint.DetailValue {
	detail := make([]constraint.DetailValue, 0, 2+len(declared))
	detail = append(detail, constraint.Uncaptioned(owner), constraint.Uncaptioned(socket))
	for _, name := range declared {
		detail = append(detail, constraint.Uncaptioned(name))
	}
	return detail
}

// UnknownUsesSocketFinding is the refusal of one uses socket for a caller that
// reports outside a rule's invocation, or nil when the owner declares the
// socket. It makes the comparison and builds the finding through the same
// functions the rules over authored documents use, so the one condition reads
// the same detail and advice whichever stage finds it.
//
// field and file place the finding; extra values follow the common detail and
// name what only the caller knows, such as the attachment the socket was
// written under.
func UnknownUsesSocketFinding(entity, field, file, owner, socket string, declared []string, extra ...constraint.DetailValue) *ResolverError {
	if socketDeclared(declared, socket) {
		return nil
	}
	detail := append(unknownUsesSocketDetail(owner, socket, declared), extra...)
	return &ResolverError{
		Entity:  entity,
		Field:   field,
		File:    file,
		Message: strings.Join(constraint.RenderDetail(detail...), ", "),
		Advice:  unknownUsesSocketAdvice,
		Err:     ErrUnknownUsesSocket(),
	}
}

// FeatureUsesSite says where an attachment's `uses` block was written, for the
// findings [ValidateFeatureUsesAgainstSchema] raises about its sockets.
type FeatureUsesSite struct {
	// File is the document the locators are paths inside, empty where the caller
	// holds none.
	File string

	// Locate returns the locator of one socket's entry in the block.
	Locate func(socket string) string

	// Component and Attachment name the attachment in each finding's detail;
	// both empty leaves the detail to the socket alone.
	Component  string
	Attachment string
}

// context is the detail naming the attachment a finding is about, appended to
// the common detail; empty where the site names no component. A locator through
// a key holding the dialect's separator stops at the container that key sits in,
// so this is then the only place the component and the attachment appear.
func (s FeatureUsesSite) context() []constraint.DetailValue {
	if s.Component == "" {
		return nil
	}
	return []constraint.DetailValue{
		constraint.Captioned("component", s.Component),
		constraint.Captioned("attachment", s.Attachment),
	}
}
