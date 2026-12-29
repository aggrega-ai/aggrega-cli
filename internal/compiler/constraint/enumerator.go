// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import "github.com/aggrega-ai/aggrega-cli/pkg/entitykind"

// The enumerator surface: what the framework needs enumerated, declared here and
// supplied by the caller.
//
// The framework owns the traversal of each declared subject kind's coordinate: a
// check is invoked once per instance of its subject, and a check never writes
// that loop over the coordinate. Iteration nested inside one instance, over a
// second axis the kind does not name, belongs to the predicate. An axis that
// needs its own traversal is a second subject kind, carrying a declared fact that
// a check reads.
//
// The framework does not reach into the compilation to obtain an instance set. Each traversable
// coordinate is an interface declared here and implemented by the caller that
// holds the compilation product, so this package depends on nothing but the
// shared type layer and the caller supplies the how. That is the same shape the
// views already take, which is why there is one pattern here rather than two.
//
// # An enumerator speaks in coordinate values, never in a compilation product
//
// Every fact is keyed by strings — a node identifier, a socket name, a pillar
// name — so an enumerator hands back those strings and the product carrying
// them stays on the implementor's side of the interface. That is what lets one
// traversal serve a coordinate whose product is a different type at different
// points in the compilation: the traversal never names the product.
//
// No enumerator takes or returns an authoring document, and none may be given
// one. A view exposes named facts and never a raw document, and an enumerator
// handing out a document would reopen from the traversal side exactly what the
// view closes from the check side.
//
// # Order is the implementor's declared promise, and it is load-bearing
//
// Output is byte-identical for identical input, and enumeration order reaches
// output: a check invoked once per instance raises in the order it is invoked,
// so the order instances arrive in is the order diagnostics appear in.
//
// The accessor layer avoids this obligation by refusing to enumerate at all —
// a keyed lookup iterates nothing. An enumerator cannot avoid it, so it carries
// it explicitly: every implementation returns instances in an order derived
// from something ordered. Author order, taken from an ordered map, is the
// right answer wherever the authored document has one, because several facts
// declare author order as the fact itself rather than as an incidental property
// of it. A name sort is acceptable where the carrier genuinely holds no order.
// Ranging a plain Go map is never acceptable: it randomises per run, and the
// result is output that differs between two builds of the same input.
//
// The framework does not sort. It preserves the order each enumerator returns
// and nests outer coordinates before inner ones, which is stated per traversal.
// Sorting here would discard the author order the facts declare.
//
// # Where an axis is also named by a fact
//
// Six axes are named by a fact as well as by an enumerator — the attachment
// names, an attachment's own socket names, the injection mechanisms, one
// mechanism's delivery keys, the declared locals keys, and the emitted path
// set. The two are not two routes to one question from a check's point of view:
// a check reads the fact to decide its predicate and cannot reach an enumerator
// at all. They are two suppliers on the *implementor's* side, and the near
// duplication is deliberate rather than an oversight, so nobody should
// "unify" it by routing a check at an enumerator. Implement such an enumerator
// *from* the fact rather than beside it, and the two cannot drift.

// NodeInstance is one node the framework enumerates, together with the
// provenance of the component instance it stands for.
//
// The identifier and the authored name are different values and the difference
// is load-bearing. ID is what the keyed facts take, and it records how the node
// was reached — a node flattened out of a sub-aggregate carries a qualified
// identifier. AuthoredName is what the author typed. A locator is built from
// what the author typed, so the two cannot be collapsed.
type NodeInstance struct {
	// ID identifies the node to every keyed fact.
	ID string

	// SourceFile is the workspace-relative file the component instance was
	// authored in, empty when it has no single-file origin.
	SourceFile string

	// AuthoredName is the component name the author wrote.
	AuthoredName string

	// SubsystemPath is the subsystem path the node was reached through, empty
	// for a node authored at the top level of its document.
	SubsystemPath string

	// SynthesizedSubsystem reports whether that subsystem was synthesized by
	// normalization rather than declared by the author. It discriminates the
	// two cases the locator rule turns on, so a subsystem the author declares
	// and happens to name the same as the synthesized one is not mistaken for
	// it.
	SynthesizedSubsystem bool
}

// EdgeInstance is one connection: which node's which socket, under which alias.
//
// The triple is the edge's identity rather than a nesting. The derived kind
// carries one coordinate, and the fact keyed by it takes the node, the socket
// and the alias together as its key — so an edge is enumerated as one instance,
// and the enumerator promises one order over the whole edge set rather than an
// order per node or per socket.
//
// The alias is part of the identity because a socket carries many connections,
// each with its own target and its own configuration. Were the identity the node
// and the socket alone, two connections on one socket would key one fact between
// them: a rule would be invoked once for what the author wrote twice, would read
// one connection's content for both, and could name only the socket in what it
// raised.
//
// The node arrives whole rather than as an identifier because an edge's
// authored site sits inside its consumer's block, so building the edge's
// locator needs the node's provenance.
type EdgeInstance struct {
	// Node is the consumer the edge is authored in.
	Node NodeInstance

	// Socket is the dependency socket the edge wires.
	Socket string

	// Alias names the connection within its socket. It is what every keyed fact
	// takes as the third element of the edge's key, and it is carried whether or
	// not the author wrote it as a key.
	Alias string

	// SynthesizedAlias reports whether that alias was derived by normalization
	// rather than written by the author as a key. The short authoring form lists
	// targets directly and gives each connection the target's own name as its
	// alias, so no key in the file spells it; the long form names an alias per
	// connection. It discriminates the two cases the locator rule turns on, so an
	// alias the author declares and happens to name the same as a derived one is
	// not mistaken for it.
	SynthesizedAlias bool

	// Origin is the surface that drew the connection, with the site that
	// surface's own block was written at. It positions the finding and never
	// keys anything: the facts a rule over this kind reads are keyed by the
	// triple above, and the origin is not among their key.
	//
	// The zero value is an enumeration that does not track origins, and it
	// leaves the locator at the consuming component's own dependency block —
	// which is the right answer exactly when every connection the enumeration
	// yields was drawn there. An enumeration that yields connections drawn
	// elsewhere fills it, or it names a `uses` block those components do not
	// have.
	//
	// The edge axis of the resolver's normalized view is such an enumeration: it
	// holds the connections written in a component's own `uses` and in the
	// Release's `uses`, one per triple, and no connection an attachment draws.
	// The originated-connection axis of [GraphView] holds those, with Origin set.
	Origin ConnectionOrigin
}

// ConnectionOrigin names the surface that drew a connection into the graph — a
// component's own dependency block, an attachment's, or the Release's edge
// surface — together with where that surface's own block was written.
//
// The identity half is carried because the edge triple does not identify a
// connection. Two attachments on one node may each write one socket and one
// alias, and the component itself may write the same pair, so a key of node,
// socket and alias names up to three separately authored connections at once. A
// rule keyed that way reads one of them for all of them and reports the others
// as approved.
//
// The kind and the attachment name are two fields rather than one, because the
// three kinds are a closed vocabulary while the attachment name is whatever the
// author typed. Folding the Release into the name field would need a reserved
// spelling no author may use, and a reserved spelling is a rule nothing enforces.
//
// # Why the provenance half travels with the origin
//
// A connection an attachment drew is authored inside that attachment's block,
// and that block sits at one of four sites: a component's own attachment block,
// a scope's block in the Aggregate, a scope's block in the Release, or a
// component's entry inside the Release. The consuming node's own segments
// name none of those. Naming them anyway spells a path the file does not
// contain, and an author sent to a `uses` block their component does not have
// cannot act on the finding.
//
// The site is settled where the connection is drawn and is gone afterwards: the
// finalised graph records which attachment instance drew an edge and never which
// surface declared that attachment. So it travels here, from the reading that
// settled it, rather than being recovered by matching an edge against the
// authoring documents a second time.
//
// The zero value is an origin nothing recorded. It names no site and no
// document, which routes a finding to file-level positioning rather than to an
// invented path, and it is what an enumeration that does not track origins
// leaves behind.
//
// 🔴 This is not the attachment-provenance axis, and the two are never merged
// into one field. A Feature attachment carries its own origin — whether it was
// authored explicitly, contributed by the annotation-driven expansion, or a mix
// of both — as a distinct string type in the IR's own package. Both axes answer
// "which surface produced this", at different scopes, so they share the word;
// they do not share a field. Their subjects differ: one reports on an attachment
// filling a Component's declared slot, this one on an edge wired into a declared
// socket. Different construction sites, different consumers, and a single field
// would report on two unrelated declarations under one name with no way for a
// reader to tell which.
type ConnectionOrigin struct {
	// Kind is which surface drew the connection: one of [OriginComponent],
	// [OriginAttachment] or [OriginRelease], and empty when nothing
	// recorded it.
	Kind string

	// Attachment is the attachment instance name the connection was drawn from,
	// empty for every kind but [OriginAttachment].
	//
	// It is the instance name and not the Feature type. Two attachments of one
	// Feature type on one node are two origins, each with its own dependency
	// block, so the type would name both.
	Attachment string

	// Site names where the origin's own block was written. The zero site names
	// no scope and no component, which is what an origin nothing recorded has to
	// read as.
	Site AuthoredSite

	// Document is which authoring document that block sits in, one of
	// [AuthoringDocumentAggregate] or [AuthoringDocumentRelease]. It selects the
	// scope nesting the site path is spelled with, and it is carried rather than
	// derived because the kind does not settle it: an attachment's dependency
	// block is written in the Aggregate's scope tree when the developer
	// declared it and in the Release's when the operator did.
	Document string

	// SourceFile is the workspace-relative file the origin's block was written
	// in, empty when it has no single file it came from. It is the origin's own
	// file and not the consuming node's, because a connection an operator drew is
	// written on a document the node was not.
	SourceFile string
}

// The origin kinds. The set is closed: a connection is drawn by a component's
// own dependency block, by an attachment's, or by the Release's edge surface,
// and there is no fourth surface that draws one.
//
// 🔴 The three values are stable comparison tokens carried in fact coordinates
// and compared across the constraint framework. They are not the identifiers'
// to follow: renaming a constant here is safe, and changing the string it holds
// is a behaviour change.
const (
	// OriginComponent is a connection the consuming component's own dependency
	// block drew.
	OriginComponent = "component"

	// OriginAttachment is a connection an attachment's own dependency block
	// drew, wherever that attachment was declared.
	OriginAttachment = "attachment"

	// OriginRelease is a connection the Release's edge surface drew into
	// a declared-but-unbound socket.
	OriginRelease = "deployment"
)

// The authoring documents an origin's own block can be written in.
const (
	// AuthoringDocumentAggregate is the Aggregate's own document, whose scopes
	// nest as subsystems.
	AuthoringDocumentAggregate = "aggregate"

	// AuthoringDocumentRelease is the Release's document, whose scopes nest as
	// boundaries.
	AuthoringDocumentRelease = "release"
)

// AuthoringDocumentKind returns the entity kind an authoring document holds,
// and reports whether the document is one of the two this package names.
//
// It is the one correspondence between the two vocabularies, for a reader that
// holds a document coordinate and has to ask a question keyed by entity kind —
// which authoring surface a finding is filed under, say. A document outside the
// pair is reported as uncovered rather than given a kind, so a caller cannot
// acquire one by omission.
func AuthoringDocumentKind(document string) (entitykind.Kind, bool) {
	switch document {
	case AuthoringDocumentAggregate:
		return entitykind.Aggregate, true
	case AuthoringDocumentRelease:
		return entitykind.Release, true
	default:
		return "", false
	}
}

// OriginatedConnectionInstance is one connection together with the origin that
// drew it: which node's which socket, under which alias, from which surface.
//
// It is the edge's identity with the origin added, and the addition is what
// makes it an identity at all — see [ConnectionOrigin] for the collision it
// closes. The kind carries one coordinate, whose key is the whole of node,
// origin kind, origin attachment, socket, alias, resolved target and exported
// component, so a connection is enumerated as one instance and the enumerator
// promises one order over the whole set.
type OriginatedConnectionInstance struct {
	// Node is the consumer the connection is drawn from.
	Node NodeInstance

	// Origin is the surface that drew the connection, with the site that
	// surface's own block was written at.
	Origin ConnectionOrigin

	// Socket is the dependency socket the connection wires.
	Socket string

	// Alias names the connection within its socket, carried whether or not the
	// author wrote it as a key.
	Alias string

	// Target is the node the connection resolves to, by the identity every keyed
	// fact takes.
	//
	// It is part of the identity because two origins writing one socket and one
	// alias may name different targets, and each delivers against the target it
	// named. A key without it would answer one origin's question with the
	// other's target — measured, not hypothetical: a component's own connection
	// and an attachment's on the same socket and alias reach the graph as two
	// connections pointing at two components.
	Target string

	// ExportedComponent is the name, among what the target's component type
	// exports, that the connection names, empty where it reaches the whole
	// component. It is part of the identity for the reason Target is: two origins
	// may name two components of one node.
	ExportedComponent string

	// SynthesizedAlias reports whether that alias was derived by normalization
	// rather than written by the author as a key, exactly as it does on
	// [EdgeInstance].
	SynthesizedAlias bool
}

// AuthoredCoordinate is one enumerated coordinate value together with the
// workspace-relative file the author wrote it in.
//
// Only an axis authored in a *different* document from its outer coordinate
// needs one. An axis authored in the same document inherits that document, and
// supplying the file again would be a second answer to one question — two
// answers that can disagree. So a node's sockets, its attachments and its own
// configuration pillars enumerate as plain names, while the entries of a node's
// Recipe, the boundaries of a Release and an attachment's configuration pillars
// carry their own file.
//
// An attachment's pillars are on the second list for a reason worth stating
// where the type is declared, because the axis reads at first sight like the
// node's own: the two pillars of an attachment are authored on two different
// documents. The developer writes an attachment's values in the Aggregate that
// declares the component, and the operator writes its infrastructure
// configuration on the Release — which is the only surface whose attachment
// block admits one. So the pillar names them, not the node.
type AuthoredCoordinate struct {
	// Value is the coordinate value.
	//
	// On most axes it is also the name the author wrote. Where an axis enumerates
	// something a build produced rather than something a document declares — an
	// artifact, named by the output the entry resolves to — the two diverge, and
	// this carries the produced name.
	Value string

	// SourceFile is the workspace-relative file the value was authored in,
	// empty when it has no single-file origin.
	SourceFile string
}

// AuthoredSite names the place inside a document where something was written:
// the scope it sits in, and the component it was keyed under, if any.
//
// It exists because a file is not a position. An axis whose entries can be
// written at more than one site in one document — a scope-wide entry reaching
// every component the scope holds, or an entry naming one of them — needs the
// site as well, or a locator can only spell whichever of the two shapes it was
// written against and will spell that one for both.
//
// It carries no axis. Which nesting a scope path belongs to is settled by what
// is being named rather than by the site: an attachment's values are the
// developer's and are written in the Aggregate's own scope tree, while its
// infrastructure configuration is the operator's and is written in the
// Release's. A field here would be a second answer to a question already
// settled, and two answers can disagree.
type AuthoredSite struct {
	// ScopePath is the scope the entry was written in, joined the way that
	// axis joins its levels.
	//
	// Empty means there is no scope to name — the entry was written at its
	// document's top level, or inside a scope normalization synthesized to
	// hold entries the author wrote at the top level. Neither is a scope any
	// file spells, so both name the top-level shape rather than a generated
	// one. The two collapse to one value deliberately: a locator's question is
	// which key the file contains, and the answer is the same for both.
	ScopePath string

	// Component is the component name the entry was keyed under, empty when
	// the entry was written scope-wide and names no component at all.
	//
	// The empty case is the one a component-shaped path cannot express rather
	// than an edge of it. A scope-wide entry takes effect on every component
	// the scope holds, and none of those is a place anyone can edit: the one
	// editable site is the scope's own block, which names no component.
	Component string
}

// The surfaces one attachment a node carries can be contributed from, as an
// [AttachmentContribution] names them. The set is closed: they are the tiers the
// attachment cascade folds, with annotation-driven expansion named apart from
// the block it expanded onto, because an author changes an annotation rather
// than that block to remove what it produced.
//
// 🔴 The values are stable comparison tokens carried in a fact and compared by
// the rules reading it. Renaming a constant here is safe, and changing the string
// it holds is a behaviour change.
const (
	// ContributionAggregateComponent is an attachment written in a component's
	// own block in the Aggregate, or in a sub-Aggregate it composes.
	ContributionAggregateComponent = "aggregate-component"

	// ContributionSubsystem is an attachment written on an Aggregate subsystem,
	// reaching every component that subsystem holds.
	ContributionSubsystem = "subsystem"

	// ContributionReleaseBoundary is an attachment written on a Release boundary,
	// reaching every component that boundary holds, nested boundaries included.
	ContributionReleaseBoundary = "release-boundary"

	// ContributionReleaseComponent is an attachment written on a Release's entry
	// for one component.
	ContributionReleaseComponent = "release-component"

	// ContributionAnnotation is an attachment annotation-driven expansion
	// produced from an annotation, wherever that annotation was declared.
	ContributionAnnotation = "annotation"
)

// AttachmentLeaf is one leaf of one pillar of one attachment's configuration:
// the leaf's own path, and the site the entry that supplied it was written at.
//
// The site is carried per leaf rather than per attachment because ownership is
// settled leaf by leaf. A scope-wide entry and a component-scoped one on the
// same attachment each keep the leaves the other does not mention, so two
// leaves of one pillar are routinely written in two different places, and a
// site taken once for the attachment would name the wrong one for whichever
// leaf it did not come from.
type AttachmentLeaf struct {
	// Value is the leaf's dotted path inside the pillar, which is the
	// coordinate every fact keyed at this leaf takes.
	Value string

	// Site names where the entry that supplied this leaf was written.
	Site AuthoredSite
}

// BoundaryComponentReferenceInstance is one component entry a Release's
// boundary declares: the id the entry addresses in the flattened composition,
// and where the entry itself was written.
//
// The id is the identity rather than a nesting under a boundary, and that rests
// on a rule rather than on the authoring surface: the rule over
// [BoundaryPlacementInstance] refuses a document that places one component twice,
// and it is asked when the Release document loads, so by the time this axis is
// enumerated no two entries share an id and the id names exactly one entry across
// the whole document. A reader needing the entries a document DECLARES,
// collisions and all, enumerates the placements instead — the two axes are
// separate for exactly that reason. The
// boundary therefore reaches the locator as provenance and keys nothing, the same
// division [ConnectionOrigin] draws for a connection's origin.
//
// # Why the entry's own keys travel with it
//
// A boundary names a component on two axes, and the key an author would edit is
// spelled differently on each. One names the component under the id it carries
// once the composition is flattened. The other routes a sub-module and names a
// component inside it under the LOCAL name it carries within that module, because
// inside the module that is the only name it has — so the id the entry addresses
// appears nowhere in the file, and a locator built from the id alone would spell a
// key the document does not contain.
//
// The keys are settled where the two axes are reconciled and cannot be recovered
// from the id afterwards: an id qualified by a module prefix could have been
// written either way, and guessing would send an author to a key that is not
// there.
type BoundaryComponentReferenceInstance struct {
	// ID is the id the entry addresses in the flattened composition, which is
	// the coordinate every fact keyed at this entry takes.
	ID string

	// SourceFile is the workspace-relative Release document the entry was
	// written in, empty when it has no single-file origin.
	SourceFile string

	// Site names the boundary the entry sits in, and the component key it was
	// written under when the boundary named the component directly.
	//
	// An empty scope path is a boundary the compiler synthesized to hold the
	// entries an author wrote at the document's top level. That is not a scope
	// any file spells, so an entry under one names the top-level shape the
	// author did write — the collapse [AuthoredSite] already declares.
	//
	// Component is empty for an entry written inside a routing entry, because
	// such an entry is not keyed under a component of the boundary at all: it is
	// keyed under the module, and [BoundaryComponentReferenceInstance.RoutedKeys]
	// names the rest of the path.
	Site AuthoredSite

	// RoutedKeys are the authoring keys reaching the entry from inside its
	// boundary when a routing entry declared it — the routing container, the
	// module, the component container and the local name — and nothing at all
	// when the boundary named the component directly.
	//
	// They are taken from the reconciliation that resolved the entry's id rather
	// than derived beside it, so the id and the keys cannot come to disagree
	// about which entry they describe.
	RoutedKeys []string
}

// AuthoredAnnotationInstance is one annotation entry an author wrote: which
// document, which site inside it, which key, and which subkey of the value.
//
// It is the authored site paired with the entry's own keys, and the pairing is
// what makes it an identity. One annotation key is legitimately written at a
// scope and again on a component inside that scope, in either document, so a key
// alone names several entries; and a structured value carries a contribution per
// subkey, each written on its own line and each judged on its own.
//
// The set is what the two documents SAY and not what the cascade computes. An
// entry written at a scope appears here once, at the scope, however many
// components inherit it — and an entry a nearer scope overrides appears here too,
// because the author wrote it and a rule over what was written is asked about it.
type AuthoredAnnotationInstance struct {
	// Document is which authoring document the entry sits in, one of
	// [AuthoringDocumentAggregate] or [AuthoringDocumentRelease]. It selects the
	// scope nesting the site path is spelled with, and it is what a rule about
	// the authoring side reads.
	Document string

	// Component is the component the entry was written on, by the identity every
	// keyed fact takes, and empty for an entry written scope-wide.
	//
	// It is carried apart from the site's own component key, which the site
	// populates only where the scope named the component directly. A Release
	// names components on two axes and spells the key differently on each: one
	// names the component under the id it carries once the composition is
	// flattened, the other routes a sub-module and names a component inside it
	// under the LOCAL name it carries there. So the id and the authored key are
	// two values on the routed axis, and a coordinate derived from the locator
	// would key the entry by a name that is not the one facts are keyed by.
	Component string

	// Site names the scope the entry was written in, and the component it was
	// keyed under when the scope named the component directly. The zero site
	// names the document's top-level shape, which is what an entry under a scope
	// normalization synthesized has to read as.
	Site AuthoredSite

	// RoutedKeys are the authoring keys reaching the entry from inside its scope
	// when a routing entry declared its component — the routing container, the
	// module, the component container and the local name — and nothing at all
	// when the scope named the component directly or when the entry is
	// scope-wide.
	//
	// They are the same keys [BoundaryComponentReferenceInstance] carries and
	// exist for the same reason: the id the entry's component addresses appears
	// nowhere in the file, so a locator built from it would spell a key the
	// document does not contain.
	RoutedKeys []string

	// Key is the annotation key the author wrote the entry under.
	Key string

	// Subkey is the key written inside a structured value, empty for a value
	// written bare. An entry whose value carries several subkeys is enumerated
	// once per subkey, because each is a separate authored contribution routed
	// to its own destination.
	Subkey string

	// SourceFile is the workspace-relative document the entry was written in,
	// empty when it has no single-file origin.
	SourceFile string
}

// AuthoredAnnotationEnumerator supplies the authored-annotation set: every
// annotation entry either authoring document declares, at every site that can
// declare one, each carrying the site it was written at.
//
// It is a flat axis rather than one nested under the scope axes, and for the
// reason [BoundaryComponentReferenceEnumerator] is flat: the entry's identity is
// the whole of its document, site and keys, so nesting it under a scope axis
// would key it by something that does not distinguish it — and it would inherit
// that axis's exclusion of the scope the compiler synthesizes, which is where
// every entry of a document written without named scopes lives.
//
// One enumerator covers both documents because the entries are one axis: a rule
// over what an author wrote in an annotation is asked the same question of
// either document, and the document is carried on each instance rather than
// splitting the axis in two. That is the opposite of the scope axes, which are
// two enumerators because a scope of one document is not a scope of the other.
type AuthoredAnnotationEnumerator interface {
	// AuthoredAnnotations returns every authored annotation entry, in a
	// deterministic order the implementation declares.
	AuthoredAnnotations() []AuthoredAnnotationInstance
}

// The axes a Release's boundary places something on. The set is closed: a
// boundary names a component in its own component block, names one inside a
// routing entry under the local name it carries there, or routes a whole
// sub-module without naming any component at all. There is no fourth block an
// author writes a placement in.
//
// The axis is part of a placement's identity rather than a label describing it.
// One boundary can name a component directly under the id it carries once the
// composition is flattened AND reach the same component through a routing entry,
// which is two entries the author wrote at two keys; and a sub-module's dotted
// prefix can equal a component's id. So a placement is identified by its boundary,
// its reference and the block it was written in, and any two of the three leave
// pairs a rule could not tell apart.
const (
	// PlacementNamedComponent is a component the boundary names in its own
	// components block, under the id it carries once the composition is
	// flattened.
	PlacementNamedComponent = "named-component"

	// PlacementRoutedComponent is a component named inside a routing entry,
	// under the local name it carries within the sub-module that holds it.
	PlacementRoutedComponent = "routed-component"

	// PlacementRoutedModule is a routing entry itself: a whole sub-module routed
	// into the boundary, which places every component that module contains
	// whether or not the entry names any of them.
	PlacementRoutedModule = "routed-module"
)

// BoundaryPlacementInstance is one placement together with where it was written:
// the coordinates that identify it, and the authoring keys a locator is built
// from.
//
// The site and the keys are provenance and key nothing, the division
// [BoundaryComponentReferenceInstance] already draws. They are taken from the
// reconciliation that resolved the entry rather than derived beside it, so the
// reference and the keys cannot come to disagree about which entry they describe.
type BoundaryPlacementInstance struct {
	// Placement is the coordinate tuple, and it is [BoundaryPlacement] itself
	// rather than a copy of its fields: the fact reports that record and a rule
	// over this axis is invoked once per one of them, so the entry a rule is
	// invoked for and the set it reads back are spelled by one type and cannot
	// come to describe an entry differently.
	Placement BoundaryPlacement

	// Site names the boundary the entry sits in, and the component key it was
	// written under when the boundary named the component directly.
	//
	// An empty scope path is the boundary the compiler synthesized to hold the
	// entries an author wrote at the document's top level. That is not a scope
	// any file spells, so an entry under one names the top-level shape the author
	// did write — the collapse [AuthoredSite] already declares.
	Site AuthoredSite

	// RoutedKeys are the authoring keys reaching the entry from inside its
	// boundary — the routing container and the module for a routed sub-module,
	// and those plus the component container and the local name for a component
	// named inside one — and nothing at all when the boundary named the
	// component directly.
	RoutedKeys []string

	// SourceFile is the workspace-relative Release document the entry was
	// written in, empty when it has no single-file origin.
	SourceFile string
}

// BoundaryPlacementEnumerator supplies the placement set: everything a
// Release's boundaries place, on every axis they place on, each carrying the
// site it was written at.
//
// It is a flat axis rather than one nested under the boundary set, and for the
// reason [BoundaryComponentReferenceEnumerator] is flat: a placement's identity
// is the whole of its boundary, its reference and its axis, so nesting it under
// the boundary axis would key it by something that does not distinguish it — and
// it would inherit that axis's exclusion of the boundary the compiler synthesizes
// to hold entries written at a document's top level, which is where every
// placement of a Release written without named boundaries lives.
//
// Collisions are NOT reconciled: two entries placing one component are both
// enumerated, which is the whole point of the axis. A reader wanting the
// reconciled set asks the flattened node set instead.
type BoundaryPlacementEnumerator interface {
	// BoundaryPlacements returns every placement the Release's boundaries
	// declare, in a deterministic order the implementation declares.
	BoundaryPlacements() []BoundaryPlacementInstance
}

// ReleaseEdgeConfigurationInstance is one entry the Release's per-edge `uses`
// surface writes, together with where it was written: the coordinates that
// identify it, and the authoring keys a locator is built from.
//
// The site and the keys are provenance and key nothing, the division
// [BoundaryComponentReferenceInstance] already draws. They are taken from the
// walk that reached the entry rather than recovered by matching it back against
// the document, so the coordinates and the keys cannot come to disagree about
// which entry they describe.
type ReleaseEdgeConfigurationInstance struct {
	// Configuration is the coordinate tuple, and it is
	// [ReleaseEdgeConfiguration] itself rather than a copy of its fields: the
	// fact reports that record and a rule over this axis is invoked once per one
	// of them, so the entry a rule is invoked for and the set it reads back are
	// spelled by one type and cannot come to describe an entry differently.
	Configuration ReleaseEdgeConfiguration

	// Site names the boundary the entry sits in, and the component key it was
	// written under when the entry sits in the boundary normalization
	// synthesized.
	//
	// An empty scope path is that synthesized boundary. It is not a scope any
	// file spells, so an entry under one names the top-level shape the author did
	// write — the collapse [AuthoredSite] already declares.
	Site AuthoredSite

	// ComponentKeys are the authoring keys reaching the consuming component's own
	// block from inside its boundary — the component container and the key the
	// author wrote, or the routing container, the module, the component container
	// and the local name for a component a routing entry names — and nothing at
	// all for an entry in the synthesized boundary, where the component travels
	// on the site instead.
	ComponentKeys []string

	// SourceFile is the workspace-relative Release document the entry was written
	// in, empty when it has no single-file origin.
	SourceFile string
}

// ReleaseEdgeConfigurationEnumerator supplies the authored per-edge set: every
// entry the Release's edge surface writes, each carrying the site it was written
// at.
//
// It is a flat axis rather than one nested under the node set, and the reason is
// the one that makes the axis exist at all: an entry may name a consuming
// component the composition does not hold, so nesting it under the nodes would
// drop exactly the entries a rule over this axis has to be invoked for.
//
// Entries that drew no connection are enumerated exactly as entries that drew one
// are. The connection set holds one instance per connection DRAWN, so this is the
// only axis on which an entry that drew none is reachable.
type ReleaseEdgeConfigurationEnumerator interface {
	// ReleaseEdgeConfigurations returns every entry the Release's per-edge `uses`
	// surface writes, in a deterministic order the implementation declares.
	ReleaseEdgeConfigurations() []ReleaseEdgeConfigurationInstance
}

// InjectDeliveryInstance is one delivery mechanism of one injection block,
// together with where the block was written: the coordinates that identify the
// delivery, and the site and keys a locator is built from.
//
// The site and the keys are provenance and key nothing, the division
// [BoundaryComponentReferenceInstance] already draws. They are taken from the
// walk that reached the block rather than recovered by matching it back against
// the document, so the coordinates and the position cannot come to disagree about
// which block they describe.
type InjectDeliveryInstance struct {
	// Document is the authoring document the block was written in, one of
	// [AuthoringDocumentAggregate] or [AuthoringDocumentRelease]. It selects the
	// scope nesting the site path is spelled with.
	Document string

	// Block identifies the block within its document, as the fact keyed by this
	// axis takes it. It is an identity and never a position.
	Block string

	// Mechanism is the delivery mechanism, as the block names it.
	Mechanism string

	// Site names the scope the block's owner sits in, and the component key it was
	// written under where the owner is a component the scope names directly. A
	// scope-wide attachment's block names no component.
	//
	// An empty scope path is a scope normalization synthesized to hold what an
	// author wrote at the document's top level, and the owner is then named at
	// that top-level shape — the collapse [AuthoredSite] already declares.
	Site AuthoredSite

	// ComponentKeys are the authoring keys reaching a component's own block from
	// a site that names no component — the routing container, the module, the
	// component container and the local name, for a component a Release names
	// inside a routing entry — and nothing where the site names the component.
	ComponentKeys []string

	// Attachment is the name of the attachment the block is written on, or whose
	// connection carries it, and empty for a block written on a component or on
	// one of the component's own connections.
	Attachment string

	// Socket and Alias are the keys of the connection the block is written on,
	// and empty for a block written on a component or an attachment itself.
	Socket string
	Alias  string

	// SourceFile is the workspace-relative document the block was written in,
	// empty when it has no single-file origin.
	SourceFile string
}

// InjectDeliveryEnumerator supplies the delivery set: every mechanism of every
// injection block either authoring document writes, each carrying the site its
// block was written at.
//
// It is a flat axis rather than one nested under the node set, because a block is
// written on more than a component — on an attachment, on a connection, and in the
// Release on a component a routing entry names, which no node of the normalized
// documents names — so nesting it under the nodes would drop exactly the blocks a
// rule over this axis has to be invoked for.
//
// One enumerator covers both documents for the reason
// [AuthoredAnnotationEnumerator] does: a rule over what an author wrote under a
// mechanism asks one question of either document, and the document travels on
// each instance.
type InjectDeliveryEnumerator interface {
	// InjectDeliveries returns every delivery, in a deterministic order the
	// implementation declares.
	InjectDeliveries() []InjectDeliveryInstance
}

// AttachmentSite names where one attachment a node carries was written: the
// block holding it, in the document whose author wrote it, and the key it is
// written under there.
//
// It exists because the node an attachment lands on does not say where the
// attachment came from. An attachment reaches a node from the component's own
// block in the Aggregate, from an Aggregate subsystem, from a Release boundary,
// from the Release's entry for the component, or from a connection entry in
// either document — and only the first of those is a key inside the
// component's own block. A locator built from the node and the attachment's
// name names that block whatever wrote the attachment, which sends a reader to
// a key the document does not contain, in a document its author did not write.
//
// Two shapes of block, told apart by Socket. An attachment written in a
// component's or a scope's own attachment block names that block: the scope,
// the component key where the block is a component's, then the attachment
// container and the attachment's name. An attachment written on a connection
// entry names the entry instead, because it reaches the node under a composed
// name — the connection's alias, a dot, and the slot — that no key in either
// document spells, and the composed name's dot would cut a locator short
// besides.
//
// An attachment annotation-driven expansion produced was written in no block at
// all, and its site names the annotation entry that produced it instead, told
// apart by Annotation: the scope the entry was written on, the component key
// where it was written on a component, then the annotation block and the
// annotation's key. That entry is the one edit that changes or removes the
// attachment, so it is the place a finding about the attachment names.
//
// The document is carried rather than derived because either may hold the
// block, and a finding names the block whose author wrote what the finding is
// about — which is also what the finding is filed under.
type AttachmentSite struct {
	// Document is the authoring document the block sits in, one of
	// [AuthoringDocumentAggregate] or [AuthoringDocumentRelease]. It selects the
	// scope nesting the site path is spelled with.
	Document string

	// Site names the block's place in that document: the scope it sits in, and
	// the component key it was written under where the block is a component's.
	// A scope-wide block names no component.
	Site AuthoredSite

	// ComponentKeys are the authoring keys reaching the component's own block
	// from inside the site's scope where the scope does not name the component
	// under its own key — the routing keys a Release writes for a component a
	// sub-module contributes — and nothing where it does.
	ComponentKeys []string

	// Socket and Alias are the keys a connection entry is written under in the
	// component's dependency block, for an attachment written on one, and empty
	// for an attachment written in an attachment block.
	Socket string
	Alias  string

	// Name is the key the attachment is written under in its block's attachment
	// container: the attachment's own name in a component's or a scope's block,
	// and the slot of the socket it fills on a connection entry.
	Name string

	// Annotation is the key of the annotation entry the site names, for an
	// attachment annotation-driven expansion produced, and empty for an
	// attachment a block wrote.
	Annotation string

	// SourceFile is the workspace-relative file the block was written in, empty
	// when it has no single-file origin.
	SourceFile string
}

// OnConnection reports whether the site names a connection entry rather than an
// attachment block.
func (s AttachmentSite) OnConnection() bool { return s.Socket != "" }

// OnAnnotation reports whether the site names the annotation entry an
// attachment annotation-driven expansion produced was declared by, rather than a
// block an author wrote the attachment in.
func (s AttachmentSite) OnAnnotation() bool { return s.Annotation != "" }

// AttachmentSiteInBlock is the site of an attachment written in a component's
// or a scope's own attachment block, in the given document.
//
// site is the block's own place: the scope, and the component key where the
// block is a component's. A component's block in the Aggregate is named by the
// site [ComponentSite] gives the component, so the attachment and the component
// holding it cannot come to be located differently.
func AttachmentSiteInBlock(document string, site AuthoredSite, name, sourceFile string) AttachmentSite {
	return AttachmentSite{
		Document:   document,
		Site:       site,
		Name:       name,
		SourceFile: sourceFile,
	}
}

// AnnotationAttachmentSite is the site of an attachment annotation-driven
// expansion produced: the annotation entry declaring it, in the given document,
// under the given key.
//
// site is the entry's own place: the scope the annotation was written on, and
// the component key where it was written on a component rather than scope-wide.
// An annotation inherited from a scope is named at that scope, where it was
// written, and not at the component it took effect on.
func AnnotationAttachmentSite(document string, site AuthoredSite, key, sourceFile string) AttachmentSite {
	return AttachmentSite{
		Document:   document,
		Site:       site,
		Annotation: key,
		SourceFile: sourceFile,
	}
}

// ConnectionAttachmentSiteInAggregate is the site of an attachment the developer
// wrote on one of a component's connection entries, in the document the
// component was written in.
//
// The component's site is the one the framework names the component itself by,
// so the entry and the component it sits in cannot come to be located
// differently. A connection carrying attachments is always written in the long
// form, whose alias is a key the author typed, so the alias is always a segment.
func ConnectionAttachmentSiteInAggregate(node NodeInstance, socket, alias, slot string) AttachmentSite {
	return AttachmentSite{
		Document:   AuthoringDocumentAggregate,
		Site:       ComponentSite(node.AuthoredName, node.SubsystemPath, node.SynthesizedSubsystem),
		Socket:     socket,
		Alias:      alias,
		Name:       slot,
		SourceFile: node.SourceFile,
	}
}

// ConnectionAttachmentSiteInRelease is the site of an attachment a Release
// per-edge entry carries, taken from that entry's own site so a finding about
// the attachment and a finding about the entry name the same entry.
func ConnectionAttachmentSiteInRelease(entry ReleaseEdgeConfigurationInstance, slot string) AttachmentSite {
	return AttachmentSite{
		Document:      entry.Configuration.Document,
		Site:          entry.Site,
		ComponentKeys: entry.ComponentKeys,
		Socket:        entry.Configuration.Socket,
		Alias:         entry.Configuration.Alias,
		Name:          slot,
		SourceFile:    entry.SourceFile,
	}
}

// AttachmentSiteEnumerator supplies, for an attachment a node carries, the
// block it was written in.
//
// It is an optional companion of [AttachmentEnumerator] rather than a method of
// it. The traversals over a node's attachments, its slots and the sockets its
// attachments wire ask it of the enumerator they are handed, and an enumerator
// that does not implement it — or that reports no site for an attachment —
// leaves that attachment positioned at the node's own attachment block. That is
// the answer an enumeration over a stage that knows only one document's
// attachments can give, and the one an attachment keeps where no site was
// recorded for the annotation that produced it.
//
// An enumerator that does report a site reports the one place the attachment as
// a whole is positioned, even where several blocks contributed to it; which of
// them that is, is the producer's to state.
type AttachmentSiteEnumerator interface {
	// AttachmentSite returns where one attachment of one node was written, and
	// whether a site was recorded for it.
	AttachmentSite(node, attachment string) (AttachmentSite, bool)
}

// NodeEnumerator supplies the node set: every component instance in the
// flattened set, a sub-aggregate's nodes included.
//
// It is the root of every node-keyed traversal, so its order is the outermost
// order for most of the enumerated kinds. The share is deliberately not counted
// here: it moves whenever a kind is declared, and a stale count beside the
// interface would keep reading as a fact about the tree.
type NodeEnumerator interface {
	// Nodes returns every node, in a deterministic order the implementation
	// declares.
	Nodes() []NodeInstance
}

// EdgeEnumerator supplies the edge set: every connection wiring a consumer's
// socket to a target, one instance per connection rather than one per socket.
type EdgeEnumerator interface {
	// Edges returns every edge, in a deterministic order the implementation
	// declares.
	Edges() []EdgeInstance
}

// OriginatedConnectionEnumerator supplies the originated-connection set: every
// connection the graph holds, each paired with the origin that drew it.
//
// It is a separate axis from [EdgeEnumerator] rather than a replacement for it,
// and the two answer different questions. The edge axis is keyed by node, socket
// and alias, which is the key the facts about a connection's resolved shape are
// keyed by; this axis is keyed by that triple plus the origin, which is what a
// rule reading a connection's AUTHORED content needs, because the authored
// content of two connections sharing the triple is two different payloads.
//
// An origin key naming more than one connection is possible and is the
// implementor's to state: one attachment instance name declared at two scopes
// draws one connection from each, and the graph records the two identically. The
// fact keyed here answers for all of them rather than for the first, so no
// authored payload goes unexamined.
type OriginatedConnectionEnumerator interface {
	// OriginatedConnections returns every connection with its origin, in a
	// deterministic order the implementation declares.
	OriginatedConnections() []OriginatedConnectionInstance
}

// BoundaryEnumerator supplies the boundary set.
type BoundaryEnumerator interface {
	// Boundaries returns every boundary, in a deterministic order the
	// implementation declares.
	Boundaries() []AuthoredCoordinate
}

// BoundaryComponentReferenceEnumerator supplies the component entries the
// Release's boundaries declare: every entry, on both of the axes a boundary
// names components on, each carrying the id it addresses and the site it was
// written at.
//
// It is a flat axis rather than one nested under [BoundaryEnumerator], and the
// reason is that the boundary is not part of the entry's identity: an id names
// exactly one entry across the whole document, because one declared twice is
// refused when the document loads. Nesting it under the boundary axis would key
// the entries by something that does not distinguish them, and it would inherit
// that axis's exclusion of the boundary the compiler synthesizes — which is where
// every entry of a document written without named boundaries lives, so a whole
// authoring form would go unenumerated with nothing saying so.
//
// The set is what the Release ASKED FOR and not what the composition holds. An
// entry addressing an id nothing answers to is enumerated exactly as one that
// resolves is: a rule over such an entry is asked about it precisely because the
// Release wrote it.
type BoundaryComponentReferenceEnumerator interface {
	// BoundaryComponentReferences returns every component entry the Release's
	// boundaries declare, in a deterministic order the implementation declares.
	BoundaryComponentReferences() []BoundaryComponentReferenceInstance
}

// SubsystemEnumerator supplies the subsystem set: every scope the Aggregate's
// author declared, at every depth.
//
// Each value is the scope's path from the document's own scope set rather than a
// bare name, because subsystems nest and two scopes at different depths may carry
// one name. An implementation handing back bare names would present two distinct
// scopes under one key.
//
// It is the sibling of [BoundaryEnumerator] on the other authoring document and
// not a generalisation of it: the two scopes are declared in separate documents,
// so one enumerator covering both would hand the framework scopes from two
// documents under one axis.
type SubsystemEnumerator interface {
	// Subsystems returns every subsystem, in a deterministic order the
	// implementation declares.
	Subsystems() []AuthoredCoordinate
}

// ModuleEnumerator supplies the sub-module set: every module the composition
// brought in, at every depth.
//
// Each value is the module's dotted prefix rather than a bare name, because
// modules nest and two modules at different depths may carry one name. The
// prefix is also the identity the module's own components carry in the flattened
// set, which is what lets a rule keyed here read a fact about what the module
// contributed.
//
// The coordinate carries the file that DECLARES the module, which is the
// importing document rather than the module's own: a module is written as an
// entry in its parent, so that is the site a rule about the module can name. It
// is therefore an axis whose file genuinely differs from its outer coordinate's,
// which is the case [AuthoredCoordinate] exists for.
//
// A module the composition did not bring in is absent, and the two ways that
// happens are both deliberate. A module a false activation toggle removed was
// never composed, so nothing it declares reached the build and no rule over the
// build has anything to say about it. A module nothing loaded contributed
// nothing for the same reason.
type ModuleEnumerator interface {
	// Modules returns every sub-module the composition brought in, in a
	// deterministic order the implementation declares.
	Modules() []AuthoredCoordinate
}

// NodeSocketEnumerator supplies the dependency sockets of one node: the set the
// node's component type DECLARES, never the set the node populates.
//
// Which of the two the axis means is the axis's contract rather than a detail of
// it, because the two sets genuinely differ and a rule needs whichever it needs.
// A rule over a socket that must carry a connection has to be asked about a
// socket the node wrote nothing for — that is the case it exists to catch — so
// an axis enumerating what the node populated would never present that rule its
// own subject. The set a node actually authored is a fact on the view instead,
// and a rule comparing the two reads the fact against this enumeration.
//
// A socket the node authored that its type declares no entry for is therefore
// absent from this axis. Such a socket is authoring the product accepts, so its
// absence here is the axis holding its meaning rather than a gap: a rule over
// such a socket reads the authored set, which reaches every socket the node
// wrote whether or not the type declares one.
type NodeSocketEnumerator interface {
	// NodeSockets returns the socket names a node's component type declares, in
	// a deterministic order the implementation declares.
	NodeSockets(node string) []string
}

// AttachmentEnumerator supplies the attachments one node carries.
type AttachmentEnumerator interface {
	// Attachments returns a node's attachment names, in a deterministic order
	// the implementation declares.
	Attachments(node string) []string
}

// AttachmentSocketEnumerator supplies the sockets one attachment WIRES in its own
// dependency block: the set the attachment populates, never the set the Feature
// it attaches declares.
//
// Which of the two the axis means is the axis's contract rather than a detail of
// it, and this axis is the mirror image of [NodeSocketEnumerator] above — so
// neither can be inferred from the other and both say which they are. A rule over
// what an attachment wires reports a socket the attached Feature declares no
// entry for, and that socket is by construction absent from the declared set, so
// an axis enumerating the declared set would never present such a rule its own
// subject. What the Feature declares is a fact keyed by the Feature type instead,
// which the rule reads and compares the socket it was invoked for against.
//
// The socket names are drawn from the attached Feature, a separate authoring
// surface from the component's own sockets, which is why the axis is keyed per
// attachment as well as per node: one socket name means different things under
// two attachments of different Features.
type AttachmentSocketEnumerator interface {
	// AttachmentSockets returns the socket names an attachment wires, in a
	// deterministic order the implementation declares.
	AttachmentSockets(node string, attachment string) []string
}

// SlotEnumerator supplies the attachment slots one node's component type
// declares.
//
// A slot is a binding point and not a dependency socket: separate authoring
// surfaces with separate rules over them, hence a separate axis.
type SlotEnumerator interface {
	// Slots returns a node's slot names, in a deterministic order the
	// implementation declares.
	Slots(node string) []string
}

// MechanismEnumerator supplies the delivery mechanisms one node's injection
// block declares.
type MechanismEnumerator interface {
	// Mechanisms returns a node's mechanism names, in a deterministic order the
	// implementation declares.
	Mechanisms(node string) []string
}

// DeliveryKeyEnumerator supplies the keys one node delivers through one
// injection mechanism.
type DeliveryKeyEnumerator interface {
	// DeliveryKeys returns the keys delivered through one mechanism, in a
	// deterministic order the implementation declares.
	DeliveryKeys(node string, mechanism string) []string
}

// NodePillarEnumerator supplies the configuration pillars one node's author
// wrote.
type NodePillarEnumerator interface {
	// NodePillars returns a node's pillar names, in a deterministic order the
	// implementation declares.
	NodePillars(node string) []string
}

// NodePillarLeafEnumerator supplies the leaves of one configuration pillar of
// one node.
type NodePillarLeafEnumerator interface {
	// NodePillarLeaves returns the leaf names of one pillar, in a deterministic
	// order the implementation declares.
	NodePillarLeaves(node string, pillar string) []string
}

// ParameterEnumerator supplies the parameters one node resolved.
//
// The parameter fact is keyed rather than enumerating, deliberately: a
// flattened sub-aggregate node carries its resolved set in a shape that holds
// no order, so an accessor handing back the whole set would put byte-identical
// output at the mercy of map iteration. That obligation does not disappear
// here — it moves, and this is where it lands. An implementation over an
// unordered carrier owes a defensible sort.
type ParameterEnumerator interface {
	// Parameters returns the parameter names a node resolved, in a
	// deterministic order the implementation declares.
	Parameters(node string) []string
}

// AttachmentPillarEnumerator supplies the configuration pillars of one
// attachment.
//
// Each entry carries its own file, because the two pillars are written on two
// different authoring documents: an attachment's values are the developer's and
// are written in the Aggregate that declares the component, while its
// infrastructure configuration is the operator's and is written on the Release.
// Attributing both to the node's document would name, for one of them, a file
// whose attachment block cannot hold the key the locator spells.
type AttachmentPillarEnumerator interface {
	// AttachmentPillars returns one attachment's pillars, each with the file it
	// was authored in, in a deterministic order the implementation declares.
	AttachmentPillars(node string, attachment string) []AuthoredCoordinate
}

// AttachmentPillarLeafEnumerator supplies the leaves of one pillar of one
// attachment's configuration.
//
// A leaf carries no file of its own: it is a path inside the pillar, so it is
// written wherever that pillar is written and inherits the pillar's document. A
// file here would be a second answer to a question the pillar already answers.
//
// It does carry its own site, and that is not the same question. The pillar
// says which document; the site says where inside it, and the two differ per
// leaf: an attachment's configuration is assembled from every scope that
// reaches the node, so one pillar's leaves can come from a scope's own block
// and from a component's entry under that scope at once. The document is
// common to them and the site is not, which is why one sits on the pillar and
// the other on the leaf.
type AttachmentPillarLeafEnumerator interface {
	// AttachmentPillarLeaves returns the leaves of one attachment pillar, each
	// with the site it was written at, in a deterministic order the
	// implementation declares.
	AttachmentPillarLeaves(node string, attachment string, pillar string) []AttachmentLeaf
}

// LocalsKeyEnumerator supplies the locals one node's Recipe declares.
//
// Each entry carries its own file, because a Recipe is a different document
// from the Aggregate the node was authored in.
type LocalsKeyEnumerator interface {
	// LocalsKeys returns a node's declared locals, in the order they are
	// declared — which is the order they are evaluated in, so a rule about
	// what a local may reference is a rule about this order.
	LocalsKeys(node string) []AuthoredCoordinate
}

// AttachmentLocalsKeyEnumerator supplies the locals the FeatureRecipe one
// attachment binds on a node declares.
//
// The block an attachment carries is supplied here and never through
// [LocalsKeyEnumerator]: an implementation folding an attachment's keys into a
// node's own answer would present two independently authored blocks under one
// key, and the author-order prefix a rule reads off that answer would then span
// two documents.
//
// Each entry carries its own file, because a FeatureRecipe is a different
// document from the Aggregate the attachment was written in.
type AttachmentLocalsKeyEnumerator interface {
	// AttachmentLocalsKeys returns the locals one attachment's FeatureRecipe
	// declares on a node, in the order they are declared — which is the order
	// they are evaluated in, so a rule about what one of them may reference is a
	// rule about this order.
	AttachmentLocalsKeys(node string, attachment string) []AuthoredCoordinate
}

// BoundaryAttachmentLocalsKeyEnumerator supplies the locals the FeatureRecipe one
// boundary-scope attachment binds declares.
//
// The axis is keyed per boundary and not per node for the reason the boundary's
// own attachment axis is: such an attachment is declared once at the boundary and
// reaches every component the boundary holds, so enumerating its locals per
// component would present one authored block many times over.
type BoundaryAttachmentLocalsKeyEnumerator interface {
	// BoundaryAttachmentLocalsKeys returns the locals one boundary-scope
	// attachment's FeatureRecipe declares, in the order they are declared.
	BoundaryAttachmentLocalsKeys(boundary string, attachment string) []AuthoredCoordinate
}

// TemplateFieldCoordinate is one authored template field on a carrier: the label
// it is named by, the file it was written in, and the keys beneath that
// document's spec that locate it.
//
// It carries its own authored keys rather than reusing [AuthoredCoordinate]
// because a template field is not named by one key. The blocks a carrier's
// template fields sit in differ from one another — one is a scalar at the spec's
// top level, another an entry inside a keyed block, another a field of a step —
// so a single value cannot both read back as a label and spell a path. Deriving
// the path from the label instead would mean parsing the label's grammar in a
// second place, and that grammar joins an authored key to its block with
// characters an authored key is not constrained to exclude: a key containing one
// would not survive the round trip, and the locator would spell a path the file
// does not contain.
//
// An axis declaring its own coordinate shape is the established form where the
// axis needs more than a value and a file; see [AttachmentLeaf], which carries a
// site for its own reason.
type TemplateFieldCoordinate struct {
	// Value is the field's label, the way an author reads it back.
	Value string

	// SourceFile is the workspace-relative file the field was authored in, empty
	// when it has no single-file origin.
	SourceFile string

	// AuthoredKeys are the keys beneath the document's spec that name this field,
	// one segment per key, outermost first.
	AuthoredKeys []string
}

// NodeTemplateFieldEnumerator supplies the inline template fields one node's own
// Recipe writes.
//
// It is a separate axis from the boundary-rooted one below rather than the same
// axis reached at a different key: the two blocks are authored on two different
// documents, a Recipe and a FeatureRecipe, and the field labels inside them are
// chosen independently — so an axis covering both would hand the framework fields
// from two documents under one key, and a fact keyed that way would answer with
// whichever document was asked last.
//
// It enumerates what the DOCUMENT declares and never what some rule is about. An
// implementation narrowing the set to the fields one rule cares for would make the
// axis mean that rule rather than the document, and the coverage a caller reads off
// the axis would then be a claim about the rule's own selection — which is the
// unenumerable shape a field-keyed axis exists to remove. A rule with something to
// select on reads a fact and selects.
type NodeTemplateFieldEnumerator interface {
	// NodeTemplateFields returns the inline template fields one node's own Recipe
	// writes, in a deterministic order the implementation declares.
	NodeTemplateFields(node string) []TemplateFieldCoordinate
}

// AttachmentTemplateFieldEnumerator supplies the inline template fields the
// FeatureRecipe one attachment binds on a node writes.
//
// The fields an attachment carries are supplied here and never through
// [NodeTemplateFieldEnumerator], for the reason the attachment locals axis is its
// own: an implementation folding an attachment's fields into a node's answer would
// present two independently authored documents under one key, and a rule reading
// the authored text off that answer would be handed whichever document was asked
// last. The labels inside the two are chosen independently, so no node-rooted key
// can name a field authored in a FeatureRecipe.
//
// The axis is keyed per node as well as per attachment, and that is what tells it
// from the boundary-rooted axis below rather than a preference: a per-component
// attachment is evaluated once for each component it reaches, against that
// component's own render context, so the node is what selects the context the
// fields are judged against.
//
// It enumerates what the DOCUMENT declares and never what some rule is about. An
// implementation narrowing the set to the fields one rule cares for would make the
// axis mean that rule rather than the document, and the coverage a caller reads off
// the axis would then be a claim about the rule's own selection — which is the
// unenumerable shape a field-keyed axis exists to remove. A rule with something to
// select on reads a fact and selects.
type AttachmentTemplateFieldEnumerator interface {
	// AttachmentTemplateFields returns the inline template fields one attachment's
	// FeatureRecipe writes on a node, in a deterministic order the implementation
	// declares.
	AttachmentTemplateFields(node string, attachment string) []TemplateFieldCoordinate
}

// BoundaryAttachmentTemplateFieldEnumerator supplies the inline template fields
// the FeatureRecipe one attachment declared on a boundary writes.
//
// The axis is keyed per boundary and not per node for the reason the boundary's
// own attachment axis is: such an attachment is declared once and reaches every
// component the boundary holds, so enumerating its fields per component would
// present one authored document many times over, and not at all for a boundary
// holding none.
//
// It enumerates what the DOCUMENT declares and never what some rule is about. An
// implementation narrowing the set to the fields one rule cares for would make
// the axis mean that rule rather than the document, and the coverage a caller
// reads off the axis would then be a claim about the rule's own selection — which
// is the unenumerable shape a field-keyed axis exists to remove. A rule with
// something to select on reads a fact and selects.
type BoundaryAttachmentTemplateFieldEnumerator interface {
	// BoundaryAttachmentTemplateFields returns the inline template fields one
	// boundary-declared attachment's FeatureRecipe writes, in a deterministic
	// order the implementation declares.
	BoundaryAttachmentTemplateFields(boundary string, attachment string) []TemplateFieldCoordinate
}

// BoundaryPathTemplateFieldEnumerator supplies the path templates one boundary of
// a Release declares.
//
// The axis is keyed per boundary and not per node for the reason the boundary's
// own attachment axis is: such a template is written once on the scope and
// reaches every component the scope holds, so enumerating it per component would
// present one authored field many times over, and not at all for a scope holding
// none.
//
// It yields bare names, where the template-field axis beside it yields a
// coordinate carrying a file and its own authored keys, and both differences are
// properties of this carrier rather than an inconsistency. That axis needs the
// keys because a template field there is not named by one key — its label spells
// a keyed block whose own key travels inside the label — and it needs the file
// because the field is authored in a FeatureRecipe rather than in the document
// the scope was declared in. Here the name IS the authored key, one segment at
// the scope's own level, and it is written in the same document as the scope, so
// both extra fields would be copies of something the scope coordinate already
// carries. This is the shape the boundary's own attachment axis takes, for the
// same two reasons.
//
// It enumerates what the DOCUMENT declares and never what some rule is about. An
// implementation narrowing the set to the fields one rule cares for would make
// the axis mean that rule rather than the document, and the coverage a caller
// reads off the axis would then be a claim about the rule's own selection — which
// is the unenumerable shape a field-keyed axis exists to remove.
type BoundaryPathTemplateFieldEnumerator interface {
	// BoundaryPathTemplateFields returns the authored fields one boundary writes a
	// path template under, in a deterministic order the implementation declares.
	BoundaryPathTemplateFields(boundary string) []string
}

// BoundaryComponentPathTemplateFieldInstance is one path template a Release writes
// on a component entry: the entry it was written on, the field it was written
// under, and where the entry sits in the document.
//
// The site and the keys are provenance and key nothing, the division
// [BoundaryComponentReferenceInstance] already draws, and they are spelled as
// [ReleaseEdgeConfigurationInstance] spells them: both reach an element written
// inside a component entry's own block, so the entry is located by one rule
// whichever element of it a finding is about, and the element's own key follows
// the entry's keys.
type BoundaryComponentPathTemplateFieldInstance struct {
	// Reference is the id the entry addresses in the flattened composition,
	// which is the coordinate every fact keyed at this entry takes.
	Reference string

	// Field is the authored key the template was written under, one segment at
	// the entry's own level.
	Field string

	// Site names the boundary the entry sits in, and the component key it was
	// written under when the entry sits in the boundary normalization
	// synthesized.
	//
	// An empty scope path is that synthesized boundary. It is not a scope any
	// file spells, so an entry under one names the top-level shape the author did
	// write — the collapse [AuthoredSite] already declares.
	Site AuthoredSite

	// ComponentKeys are the authoring keys reaching the entry's own block from
	// inside its boundary — the component container and the key the author
	// wrote, or the routing container, the module, the component container and
	// the local name for a component a routing entry names — and nothing at all
	// for an entry in the synthesized boundary, where the component travels on
	// the site instead.
	ComponentKeys []string

	// SourceFile is the workspace-relative Release document the entry was written
	// in, empty when it has no single-file origin.
	SourceFile string
}

// BoundaryComponentPathTemplateFieldEnumerator supplies the path templates the
// component entries of a Release write on the entries themselves.
//
// It is a flat axis rather than one nested under the boundary set, for the reason
// [BoundaryComponentReferenceEnumerator] is flat: the entry's id is its identity
// across the whole Release, so the boundary positions a finding and keys nothing.
// Nesting it under the boundary axis would also inherit that axis's exclusion of
// the scope the compiler synthesizes, which is where every entry of a Release
// naming no scope lives.
//
// It enumerates what the DOCUMENT writes and never what some rule is about, for
// the reason the scope's own path-template axis states. An entry writing no path
// template contributes nothing.
type BoundaryComponentPathTemplateFieldEnumerator interface {
	// BoundaryComponentPathTemplateFields returns every path template the
	// Release's component entries write, in a deterministic order the
	// implementation declares.
	BoundaryComponentPathTemplateFields() []BoundaryComponentPathTemplateFieldInstance
}

// ProvidesKeyEnumerator supplies the keys one node's Recipe provides.
type ProvidesKeyEnumerator interface {
	// ProvidesKeys returns a node's provides keys, in a deterministic order the
	// implementation declares.
	ProvidesKeys(node string) []AuthoredCoordinate
}

// The pipeline-step axis is supplied by three enumerators, one per authored
// pipeline, and the split is a property of the authoring rather than a
// convenience.
//
// A pipeline is authored on the entity that carries it, and three entities carry
// one: a component's Recipe, the FeatureRecipe an attachment binds on a node,
// and the FeatureRecipe an operator attaches at a boundary. Those are three
// separate documents, and the identifiers inside them are chosen independently —
// nothing declares them unique across documents, and a step identifier is
// therefore meaningful only together with the pipeline it was written in.
//
// So the coordinates that identify a step are the coordinates that identify its
// pipeline plus the step's own, and each of the three gets its own enumerator
// and its own subject kind. Widening one enumerator to cover all three would
// hand the framework steps from several documents under one key, and a fact
// keyed that way would answer with whichever pipeline was asked last.

// PipelineStepEnumerator supplies the steps of one node's own Recipe pipeline,
// and only those.
//
// The pipelines an attachment carries are supplied by
// [AttachmentPipelineStepEnumerator] and
// [BoundaryAttachmentPipelineStepEnumerator], never here: an implementation
// folding an attachment's steps into this answer would present them under a key
// that cannot tell them from the node's own.
type PipelineStepEnumerator interface {
	// PipelineSteps returns the steps of a node's own Recipe pipeline,
	// identified by the identifier each step declares, in pipeline order.
	PipelineSteps(node string) []AuthoredCoordinate
}

// AttachmentPipelineStepEnumerator supplies the steps of the pipeline one
// attachment's FeatureRecipe carries on a node.
//
// Each entry carries its own file, because a FeatureRecipe is a different
// document from the Aggregate the attachment was written in.
type AttachmentPipelineStepEnumerator interface {
	// AttachmentPipelineSteps returns the steps of one attachment's pipeline,
	// identified by the identifier each step declares, in pipeline order.
	AttachmentPipelineSteps(node string, attachment string) []AuthoredCoordinate
}

// BoundaryAttachmentPipelineStepEnumerator supplies the steps of the pipeline
// one boundary-scope attachment's FeatureRecipe carries.
//
// The axis is keyed per boundary and not per node for the same reason the
// boundary's own attachment axis is: such an attachment is declared once at the
// boundary and reaches every component the boundary holds, so enumerating its
// pipeline per component would present one authored pipeline many times over.
type BoundaryAttachmentPipelineStepEnumerator interface {
	// BoundaryAttachmentPipelineSteps returns the steps of one boundary-scope
	// attachment's pipeline, identified by the identifier each step declares, in
	// pipeline order.
	BoundaryAttachmentPipelineSteps(boundary string, attachment string) []AuthoredCoordinate
}

// The artifact axis is supplied by three enumerators, one per authored artifacts
// block, and the split is a property of the authoring rather than a convenience.
//
// An artifacts block is authored on the entity that carries it, and three
// entities carry one: a component's Recipe, the FeatureRecipe an attachment binds
// on a node, and the FeatureRecipe an operator attaches at a boundary. Those are
// three separate documents, and the output names inside them are chosen
// independently — nothing declares them unique across documents, and an artifact
// name is therefore meaningful only together with the block it was written in.
//
// So the coordinates that identify an artifact are the coordinates that identify
// its block plus the artifact's own name, and each of the three gets its own
// enumerator and its own subject kind. Widening one enumerator to cover all three
// would hand the framework entries from several documents under one key, and a
// fact keyed that way would answer with whichever block was asked last.

// ArtifactsEntryEnumerator supplies the entries one node's own Recipe WRITES in
// its artifacts block, named by the keys the author typed.
//
// It is a separate axis from [ArtifactEnumerator] beside it, and the pair is not
// two readings of one set. That one enumerates the outputs a node projects, which
// an entry importing a library bundle contributes one of per file the bundle
// holds — so an entry whose import failed contributes none at all, and a rule
// about the import itself would be invoked zero times for exactly the entries it
// exists to refuse. This one enumerates what the author wrote, which is there
// whether the reference resolves or not.
//
// The two coincide for an entry written inline and for one supplied by a file of
// the workspace, and unifying them on the strength of that would narrow this axis
// to whatever the render managed to produce.
type ArtifactsEntryEnumerator interface {
	// ArtifactsEntries returns the keys a node's own Recipe writes in its
	// artifacts block, in the order that Recipe declares them.
	ArtifactsEntries(node string) []AuthoredCoordinate
}

// RecipeImportFieldEnumerator supplies the spec-root fields one node's own
// Recipe supplies by `$import:` rather than by writing the content itself,
// named by the keys the author typed.
//
// It is a separate axis from [NodeTemplateFieldEnumerator] beside it, and the
// pair is not two readings of one set. That one enumerates the fields carrying
// text the author wrote in this document, which is the whole of what a rule over
// authored text can parse. A field supplied by an import carries no such text —
// the content arrives when the render resolves the reference — so it is absent
// from that axis by construction, and a rule about the reference itself would be
// invoked zero times for exactly the fields it exists to refuse.
//
// The two axes are disjoint rather than overlapping: a field is written inline or
// it is imported, and the authoring surface admits no third state. So a Recipe
// contributes each of its spec-root template-bearing fields to exactly one of
// them, and unifying the two would hand one coordinate two contents whose
// accessors would answer for whichever reading was asked last.
type RecipeImportFieldEnumerator interface {
	// RecipeImportFields returns the spec-root fields a node's own Recipe
	// supplies by `$import:`, in the fixed order the enumeration declares them.
	RecipeImportFields(node string) []AuthoredCoordinate
}

// RecipeBoundaryBlockEnumerator supplies the position one node's own Recipe
// writes its boundary block at — the files it contributes to the shared output of
// the boundary it renders in — named by the spec-root key that position is.
//
// It presents one coordinate per node with a bound Recipe, whether or not the
// Recipe declares the block. That is the whole reason it is an axis rather than a
// narrowing of one: an enumeration yielding only the Recipes that declare the block
// would be invoked zero times for a Recipe that does not, which reports what a rule
// that ran and approved reports. Whether the block was declared is a declared fact
// over this coordinate and never a property of the enumeration, where a reader of
// the rule can see it.
//
// It is a separate axis from the template-field one because that enumerates the
// block's inline entries one by one, and a rule about the block as a whole — about
// whether the provider rendering the Recipe accepts such files at all — is asked
// once per Recipe a node binds, whatever forms its entries take.
type RecipeBoundaryBlockEnumerator interface {
	// RecipeBoundaryBlocks returns the position a node's own Recipe writes its
	// boundary block at — one coordinate for a node with a bound Recipe, and none
	// for a node with no Recipe to write one.
	RecipeBoundaryBlocks(node string) []AuthoredCoordinate
}

// ArtifactEnumerator supplies the artifacts one node's own Recipe projects, and
// only those.
//
// The artifacts an attachment projects are supplied by
// [AttachmentArtifactEnumerator] and [BoundaryAttachmentArtifactEnumerator],
// never here: an implementation folding an attachment's entries into this answer
// would present them under a key that cannot tell them from the node's own.
type ArtifactEnumerator interface {
	// Artifacts returns a node's artifact names, in a deterministic order the
	// implementation declares.
	Artifacts(node string) []AuthoredCoordinate
}

// AttachmentArtifactEnumerator supplies the artifacts the FeatureRecipe one
// attachment binds on a node projects.
//
// Each entry carries its own file, because a FeatureRecipe is a different
// document from the Aggregate the attachment was written in.
type AttachmentArtifactEnumerator interface {
	// AttachmentArtifacts returns the artifacts one attachment projects, named by
	// the output name each entry resolves to, in a deterministic order the
	// implementation declares.
	AttachmentArtifacts(node string, attachment string) []AuthoredCoordinate
}

// BoundaryAttachmentArtifactEnumerator supplies the artifacts the FeatureRecipe
// one boundary-scope attachment binds projects.
//
// The axis is keyed per boundary and not per node for the reason the boundary's
// own attachment axis is: such an attachment is declared once at the boundary and
// reaches every component the boundary holds, so enumerating its artifacts per
// component would present one authored block many times over.
type BoundaryAttachmentArtifactEnumerator interface {
	// BoundaryAttachmentArtifacts returns the artifacts one boundary-scope
	// attachment projects, named by the output name each entry resolves to, in a
	// deterministic order the implementation declares.
	BoundaryAttachmentArtifacts(boundary string, attachment string) []AuthoredCoordinate
}

// AssemblyPathEnumerator supplies the evaluated assembly paths a build's nodes
// were grouped at.
//
// Each value is the path a group assembles at, which is output rather than
// something an author wrote — so the coordinate carries the Release document
// as its source file and the path contributes no locator segment. It is an
// [AuthoredCoordinate] all the same, because that is how the file travels with
// the value, and a subject that knows the file positions a finding at it rather
// than nowhere.
//
// It is the sibling of [BoundaryEnumerator] on the produced side rather than a
// generalisation of it: a boundary is a site an operator edits, an assembly path
// is what several of those sites can evaluate to together, and one axis covering
// both would present a rule with two different kinds of thing under one key.
type AssemblyPathEnumerator interface {
	// AssemblyPaths returns every evaluated assembly path, deduplicated, in a
	// deterministic order the implementation declares.
	AssemblyPaths() []AuthoredCoordinate
}

// AssemblyGroupProviderEnumerator supplies the providers that assembled at one
// evaluated assembly path.
//
// It answers for the group rather than within a boundary, and the difference is
// what the axis exists for. Several boundaries can evaluate to one assembly path,
// so the provider set at a path is not the provider set of any one boundary that
// fed it — and it is exactly that difference that makes a path reached by two
// providers visible.
type AssemblyGroupProviderEnumerator interface {
	// AssemblyGroupProviders returns the provider names that assembled at one
	// assembly path, in a deterministic order the implementation declares.
	AssemblyGroupProviders(assemblyPath string) []string
}

// NodeEmittedPathEnumerator supplies the output names one node's own render
// emitted, before anything is grouped for assembly.
//
// It is distinct from the output paths an assembly group wrote, which the rules
// over assembled output read as a fact of the group. A node's own emission is
// complete earlier and under the names that node chose, and an assembly is free
// to rename, nest or merge those away — so neither is the other read at a
// different moment, and the names one returns are not a subset of the other's.
type NodeEmittedPathEnumerator interface {
	// NodeEmittedPaths returns the output names one node's own render emitted,
	// deduplicated, in name order.
	//
	// The sibling node-rooted axes leave their order to the implementation to
	// declare; this one fixes it, for the reason the assembled axis fixes its
	// own. The order in which a render's passes place files is not a property of
	// the input in the way an authored block's order is, and a name two passes
	// both emitted would otherwise appear at whichever position the first pass to
	// reach it happened to run at. Name order is derived from something ordered
	// and is therefore the same on every run.
	NodeEmittedPaths(node string) []string
}

// NodeAttachmentEmittedPathEnumerator supplies the output names the render one
// attachment carries on a node emitted, before anything is grouped for assembly.
//
// It is the carrier-keyed sibling of [NodeEmittedPathEnumerator]. The two are
// separate axes rather than one read at two keys: an attachment's render runs under
// the host component's node identity, so folding its names into the node's own
// answer would present them under a key that cannot tell them from the node's — and
// a collision rule reading that answer would attribute one document's fault to
// another.
type NodeAttachmentEmittedPathEnumerator interface {
	// NodeAttachmentEmittedPaths returns the output names the render one
	// attachment carries on a node emitted, deduplicated, in name order.
	//
	// The order is fixed here rather than left to the implementation, for the
	// reason [NodeEmittedPathEnumerator.NodeEmittedPaths] states once for both axes.
	//
	// Each name carries its own file, and that is the difference from the
	// node-rooted axis rather than an inconsistency with it. The blocks that met on
	// one of these names are authored in the FeatureRecipe the attachment binds,
	// which is a different document from the one the node was written in — so the
	// document an author edits travels with the entry, exactly as it does on the
	// attachment's artifact axis. The name itself contributes no locator segment,
	// because it is output.
	NodeAttachmentEmittedPaths(node string, attachment string) []AuthoredCoordinate
}

// BoundaryAttachmentEmittedPathEnumerator supplies the output names the render one
// boundary-scope attachment carries emitted, before anything is grouped for
// assembly.
//
// The axis is keyed per boundary and not per node for the reason every
// boundary-scope axis is: such an attachment is declared once at the boundary and
// reaches every component it holds, so enumerating per component would present one
// render's names many times over and none at all for a boundary holding no
// components.
type BoundaryAttachmentEmittedPathEnumerator interface {
	// BoundaryAttachmentEmittedPaths returns the output names the render one
	// boundary-scope attachment carries emitted, deduplicated, in name order.
	//
	// The order is fixed here rather than left to the implementation, on the
	// reading its two sibling emitted axes carry.
	//
	// Each name carries its own file, the FeatureRecipe the attachment binds, for
	// the reason the node-carried attachment axis gives: that is the document an
	// author edits, and it is neither the Release the attachment was declared in
	// nor any component's Recipe.
	BoundaryAttachmentEmittedPaths(boundary string, attachment string) []AuthoredCoordinate
}

// BoundaryAttachmentEnumerator supplies the Feature attachments declared on one
// boundary itself.
//
// Those attachments are declared at the boundary rather than against a named
// component, which is why the axis is keyed per boundary and not per node: one
// of them reaches every component the boundary holds, so enumerating it per
// component would present one authored attachment many times over.
type BoundaryAttachmentEnumerator interface {
	// BoundaryAttachments returns a boundary's own attachment names, in a
	// deterministic order the implementation declares.
	BoundaryAttachments(boundary string) []string
}

// SubsystemAttachmentEnumerator supplies the Feature attachments declared on one
// subsystem itself.
//
// The axis is keyed per subsystem and not per node for the reason the boundary's
// own attachment axis is: such an attachment is declared at the scope rather than
// against a named component, and it reaches every component that scope holds, so
// enumerating it per component would present one authored attachment many times
// over and would present it not at all for a scope holding none.
type SubsystemAttachmentEnumerator interface {
	// SubsystemAttachments returns a subsystem's own attachment names, in a
	// deterministic order the implementation declares.
	SubsystemAttachments(subsystem string) []string
}
