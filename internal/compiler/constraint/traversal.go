// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import (
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// One traversal per enumerated subject kind.
//
// A check declares what it is invoked once per and never writes the loop. These
// functions are that loop: each walks the coordinates of one derived kind, hands
// the check a subject carrying provenance the check did not assemble, and
// collects what the check raised.
//
// Every one of them takes a Check value rather than a bare predicate, so a check
// reaching a traversal has necessarily declared the rule it enforces and what a
// violation does to the build. There is no way to run a predicate through here
// without a declaration.
//
// # Order
//
// Each traversal preserves the order its enumerators return and nests the outer
// coordinate before the inner one. Nothing here sorts, and nothing here ranges a
// map: every loop walks a slice. Enumeration order reaches the diagnostics a
// check raises, so the order each enumerator promises is what makes output
// byte-identical across runs of the same input; the enumerator interfaces carry
// that obligation.
//
// # Cancellation
//
// Every traversal takes a Cancellation and reads it as the first statement of
// its outermost loop body, so a long walk stops within one outer iteration
// rather than at the end of the enumeration. A stopped walk returns no
// objections and the reason the signal gave: a partial set handed back as though
// it were complete would report a subset of the violations as all of them.
//
// The read sits in the loop because there is nowhere else it can be. An
// enumerator hands back a materialised slice, so a signal offered to one could
// only decline to *build* the slice and would do nothing at all once it exists —
// and the walk is where the time goes.
//
// # Provenance
//
// A subject's locator is assembled here and never by a check. The shapes below
// cover every kind, and they are left uncounted here on purpose: a number beside
// the list is a second statement of the list's own length, and it is the number
// that goes stale when a shape is added.
//
//   - A coordinate authored inside a component instance's block nests under the
//     component's own segments. Its locator is empty when the component's is —
//     see componentInnerSegments.
//   - A coordinate authored at a document's spec level names that block
//     directly, whatever subsystem the node was reached through.
//   - A coordinate authored inside a nesting scope names every level of that
//     nesting, with the container's own key repeated between the levels — see
//     nestedScopeSegments. Both authoring documents declare such a scope, so both
//     go through that shape.
//   - A coordinate that is not authored at all — a provider, an emitted output
//     path — contributes no segment, and the coordinate it sits within is what
//     the locator names.
//   - A coordinate whose authoring site is not fixed by the coordinates above it
//     carries that site itself, and the locator is built from what it carries —
//     see authoredSiteSegments. An attachment's configuration leaf is the case:
//     it is assembled from every scope reaching its node, so which of them wrote
//     any one leaf is settled by the fold and by nothing the traversal can see.
//     So is an attachment a node carries, which reaches it from a block in
//     either document — see [AttachmentSite].
//
// Each shape below states the locator it builds as a template, and every one of
// them is bounded by the same rule: a segment has to be a key the dialect can
// address, so an authored key that itself contains the separator ends the locator
// at its container. The rule and what it costs a reader live with the assembly, at
// authoredLocator, rather than being restated per shape — the shapes whose names
// the authoring surface constrains to separator-free text are exact as written,
// and the two that name a filename or a mount path say so where they are declared.

// The authoring keys the locator dialect names. They are the keys the author
// actually writes, so they are declared once here rather than spelled at each
// use. Which keys a component's own site takes, and when, is the
// component-locator rule's question and is decided there; the key itself is
// declared here with the rest, because an author writes it on both of the
// documents that declare components.
const (
	authoredKeySpec       = "spec"
	authoredKeyUses       = "uses"
	authoredKeyFeatures   = "features"
	authoredKeyInject     = "inject"
	authoredKeyValues     = types.PillarValues
	authoredKeyInfra      = types.PillarInfra
	authoredKeyParameters = "parameters"
	authoredKeyLocals     = "locals"
	authoredKeyProvides   = "provides"
	authoredKeyPipeline   = "pipeline"
	authoredKeyArtifacts  = "artifacts"
	authoredKeyBoundaries = "boundaries"
	authoredKeySubsystems = "subsystems"
	authoredKeyComponents = "components"
	authoredKeyAggregates = "aggregates"
	authoredKeyAssertions = "assertions"
	authoredKeySchema     = "schema"
	authoredKeySource     = "source"

	// authoredKeyOutputLabels and authoredKeyOutputComponentLabels are the two
	// keys a Recipe writes its output-label declarations under. They sit here
	// with the rest, and they are the second place in this block whose values
	// are also carried as a coordinate: the exported block vocabulary below is
	// declared from them rather than beside them, so the word a rule reports and
	// the segment a finding is positioned at cannot come to disagree.
	authoredKeyOutputLabels          = "outputLabels"
	authoredKeyOutputComponentLabels = "outputComponentLabels"

	// authoredKeyMappings and authoredKeyAnnotations are the two keys a
	// Manifest's annotation registry is written under. They sit here with the
	// rest rather than beside the one traversal that spells them, because the
	// block is where an authoring key is declared once and the alternative is a
	// second spelling of the same key appearing the first time a second rule
	// names it.
	authoredKeyMappings    = "mappings"
	authoredKeyAnnotations = "annotations"

	// authoredKeyType and authoredKeyName are the two keys a Manifest's
	// mapping tier writes its entries under. They sit here with the rest for
	// the reason the pair above does, and they are the one place in this block
	// whose values are also read back OUT of a locator: the exported tier and
	// axis vocabulary below is declared from these constants rather than
	// beside them, so the words a rule reads off a subject and the segments a
	// locator is assembled from cannot come to disagree.
	authoredKeyType = "type"
	authoredKeyName = "name"
)

// The mapping tiers a Manifest's mapping table is written under, and the axes
// each tier keys on. A rule reading [DocumentMappingEntrySubject.MappingTier] or
// [DocumentMappingEntrySubject.MappingAxis] compares against these rather than
// against a literal of its own.
//
// The sets are closed, and closed because the authoring surface closes them: a
// Manifest's mappings block accepts the two tier keys and no other, and a tier
// accepts the two axis keys and no other. A third of either would be a change to
// what a Manifest may say.
//
// Each is declared from the authoring key the locator is assembled from rather
// than spelled again, so the word a rule branches on and the segment a finding is
// positioned at are one value. Two spellings would agree the day they were
// written and be free to drift afterwards, with nothing comparing them.
const (
	// MappingTierComponents is the tier whose entries map component types and
	// component instance names onto Recipes.
	MappingTierComponents = authoredKeyComponents

	// MappingTierFeatures is the tier whose entries map feature types and
	// feature instance names onto FeatureRecipes.
	MappingTierFeatures = authoredKeyFeatures

	// MappingAxisType is the axis whose keys are types, which routes every
	// instance of the type it names.
	MappingAxisType = authoredKeyType

	// MappingAxisName is the axis whose keys are instance names, which routes
	// the one instance it names.
	MappingAxisName = authoredKeyName
)

// AuthoredKeyInject is the authored key of a component's own injection block.
// A rule that positions a finding at that block takes the key from here, so the
// word the rule names and the segment the finding is positioned at are one value.
const AuthoredKeyInject = authoredKeyInject

// The two blocks a Recipe declares output-label keys in. A rule reading
// [DocumentOutputLabelSubject.OutputLabelBlock] compares against these rather
// than against a literal of its own, and a caller presenting a block names one
// of them rather than spelling it.
//
// The set is closed, and closed because the authoring surface closes it: a
// Recipe declares label keys destined for its rendered output at these two keys
// and no other. A third would be a change to what a Recipe may say.
//
// Each is declared from the authoring key the locator is assembled from rather
// than spelled again, so the word a diagnostic names the block by and the
// segment a finding is positioned at are one value. Two spellings would agree
// the day they were written and be free to drift afterwards, with nothing
// comparing them.
const (
	// OutputLabelBlockLiteral is the block whose entries are label keys with
	// the values written in place beside them.
	OutputLabelBlockLiteral = authoredKeyOutputLabels

	// OutputLabelBlockPromoted is the block whose entries name label keys whose
	// values are taken from the component instance being rendered.
	OutputLabelBlockPromoted = authoredKeyOutputComponentLabels
)

// scopeNesting describes one authoring axis whose scopes nest: the key the
// author writes each level under, and the separator the compiler joins that
// axis's path with.
//
// The two travel together because they are two facts about one axis, and a call
// site free to pair them itself could name one axis's key alongside the other's
// separator. That mistake does not fail: splitting a path on a separator it does
// not contain yields the whole path as one level, so the locator would carry a
// single flattened segment — the exact shape nestedScopeSegments exists to
// avoid, arrived at through the helper meant to prevent it.
type scopeNesting struct {
	containerKey string
	separator    string
}

// The nesting axes. Each separator is the one the compiler composes that axis's
// path with, so a value handed to a traversal splits back into the levels the
// author wrote.
//
// The first two are the two authoring documents' own scopes, and both are
// assembled by nestedScopeSegments. The third is the composition axis, and it is
// paired here for the reason the type exists — so no call site pairs one axis's
// key with another's separator — while being assembled differently, by
// moduleAuthoredSegments. The difference is not a variant of one rule: a scope of
// the first two nests inside ONE document, so every level of its path is a key in
// that one file, whereas a module's levels are spread across one document per
// level and only the last of them is a key in the file the locator names.
var (
	boundaryNesting  = scopeNesting{containerKey: authoredKeyBoundaries, separator: "/"}
	subsystemNesting = scopeNesting{containerKey: authoredKeySubsystems, separator: "."}
	moduleNesting    = scopeNesting{containerKey: authoredKeyAggregates, separator: "."}
)

// JoinBoundaryScope composes the scope path of one boundary from its parent's
// path and its own name, in the spelling [AuthoredSite.ScopePath] takes on the
// Release's nesting axis.
//
// It is exported because an enumerator supplying a site on that axis has to
// compose the path the locator assembly will split back apart, and the separator
// belongs to the axis rather than to any one producer: a caller spelling it
// itself would be free to pick a different character from the one this package
// splits on, and nothing would compare the two.
//
// A boundary the compiler synthesized contributes no level and collapses the path
// to empty, which is the rule [AuthoredSite.ScopePath] declares: such a boundary
// is not a scope any file spells, so an entry inside one is named at the
// top-level shape the author did write. That collapse is what makes this a
// different question from the boundary path a Release's OUTPUT is routed by,
// which names the synthesized boundary like any other because it is routing
// artifacts rather than naming a key. The two must be free to answer differently,
// and they do.
func JoinBoundaryScope(parentPath, name string, synthesized bool) string {
	if synthesized {
		return ""
	}
	if parentPath == "" {
		return name
	}
	return parentPath + boundaryNesting.separator + name
}

// componentInnerSegments returns the segments naming an element authored inside
// a component instance's block: the component's own segments followed by tail.
//
// It returns no segments when the component has none, and that propagation is
// the point of the helper rather than a detail of it: an element authored inside
// a block is named relative to that block, so without the block there is nothing
// to name it relative to and emitting the tail alone would produce a path —
// ".uses.database" — that no file contains. An empty locator routes a consumer to
// file-level positioning instead, which is the mechanical form of not inventing
// a locator.
//
// Both arms of the component rule name an authored site, so an empty base does
// not arise from it as things stand. The guard is what keeps that from being a
// property callers rely on: it belongs to the composition rather than to any one
// producer, and a producer that could not name its component would otherwise
// have its tail emitted rootless.
func componentInnerSegments(node NodeInstance, tail ...string) []string {
	base := componentAuthoredSegments(node.AuthoredName, node.SubsystemPath, node.SynthesizedSubsystem)
	if len(base) == 0 {
		return nil
	}
	out := make([]string, 0, len(base)+len(tail))
	out = append(out, base...)
	return append(out, tail...)
}

// documentSpecSegments returns the segments naming an element authored at a
// document's spec level: the spec, the block that holds it, and the name the
// author wrote.
//
// A coordinate reached this way is not affected by how its node was reached,
// because it is not authored inside the node at all. A node's resolved
// parameters are the resolution of the contract its document declares, and a
// node's locals, provides, pipeline steps and artifacts are authored in its
// Recipe.
func documentSpecSegments(block string, tail ...string) []string {
	out := make([]string, 0, 2+len(tail))
	out = append(out, authoredKeySpec, block)
	return append(out, tail...)
}

// nestedScopeSegments returns the segments naming an element authored inside a
// scope that nests: the spec, then the container's key and one path part for
// every level of the nesting, then tail.
//
// A nesting scope's path is one joined string — "a.b" for the subsystem named b
// inside the subsystem named a, "a/b" for the boundary named b inside the
// boundary named a — and neither authoring document spells it that way: each
// level sits under the container's own key again, so the site of the element
// inside that scope is .spec.<container>.a.<container>.b.<tail>. Joining the
// path in as a single segment would name .spec.<container>.a.b.<tail> — worse,
// .spec.<container>.a/b.<tail> on the axis whose separator is a slash — a key no
// file contains, so the container's key is repeated between the levels here.
//
// It serves both authoring documents, which is why the axis arrives as a value
// rather than as a hard-coded key and separator. The two axes nest identically
// and differ only in what they are spelled with, so one rule covers both and a
// second copy of it could not drift from this one.
//
// scopePath is the coordinate value the enumerator handed over, and an empty one
// yields no segments at all — the mechanical form of not inventing a locator. A
// scope with no path is a scope this rule cannot name, and an empty locator
// routes a consumer to file-level positioning instead of to a key that is not
// there.
func nestedScopeSegments(nesting scopeNesting, scopePath string, tail ...string) []string {
	if scopePath == "" {
		return nil
	}
	levels := strings.Split(scopePath, nesting.separator)
	out := make([]string, 0, 1+2*len(levels)+len(tail))
	out = append(out, authoredKeySpec)
	for _, level := range levels {
		out = append(out, nesting.containerKey, level)
	}
	return append(out, tail...)
}

// pillarLeafPathSeparator is what a configuration pillar's leaf path is composed
// with: the dialect the pillar tree is read and written through keys a leaf by a
// flat dotted path, with one part per level of the pillar's nesting.
//
// It is spelled here rather than taken from the locator's own separator. The two
// agree on a character and answer different questions — one is how a leaf path
// was composed, the other how a locator is written — so a change to either must
// be free to leave the other alone.
const pillarLeafPathSeparator = "."

// pillarLeafSegments returns the segments one configuration leaf contributes:
// one per level of the leaf's own path.
//
// A leaf names a path into its pillar and not a single key, so handing it over
// whole would offer the locator assembly one segment standing for several keys —
// and that assembly refuses a segment it cannot tell from several, because a
// locator has to have exactly one reading. Splitting it here is what keeps the
// depth the leaf genuinely names: every level is a key the document spells, one
// under the next, so the locator stays a path the document can be walked by.
//
// This is the one place a value reaching locator assembly is a path rather than a
// key. Every other coordinate the traversals contribute is a single authored key,
// which is why the split belongs at this site instead of in the assembly: only
// the site that knows which of the two it holds can say so.
func pillarLeafSegments(leafPath string) []string {
	return strings.Split(leafPath, pillarLeafPathSeparator)
}

// runOverNodes is the one place the node nesting lives. Most enumerated kinds
// are reached within a node, and the outer walk is identical for all of them:
// node order outermost, the per-node subjects in the order their own enumerator
// returned, everything raised accumulated in that order.
//
// subjects yields the subjects of one node rather than running the check itself,
// so a traversal contributes only how a kind's coordinates and provenance are
// built and never how invocation works.
//
// The cancellation read is here for the same reason the nesting is: every kind
// reached within a node would otherwise carry its own copy of it, and copies of
// one rule are chances for one of them to drift. Neither the share of kinds nor
// the number of copies avoided is counted here, because both move whenever a
// kind is declared and a stale count reads as a fact about the tree.
//
// # A finding several nodes raise identically is accumulated once
//
// A kind whose site is in a document several nodes share — the Recipe every
// component of one type binds, the FeatureRecipe several components attach, a
// block written once on a scope that reaches every component in it — is still
// invoked once per node, because the node is the context a rule judges the site
// in. Where the judgement does not depend on the node, every node raises the same
// finding: the same rule, the same message, the same position, filed under the
// same document. The repeats tell the author nothing the first did not, so a
// finding the same as one an earlier node raised is not accumulated again
// ([Objection.sameFinding] says what "the same" means). The first stays where it
// was raised, so the order a reader meets the findings in is unchanged, and the
// earlier findings are compared one by one rather than looked up in a map, so
// identical input still accumulates in one order. A rule whose finding does
// depend on the node says so in the finding — it names the component, captioned
// — and those findings differ and are all kept.
//
// The comparison is across nodes and never within one. Two subjects of one node
// are two authored things even where they share a position — two artifacts
// entries whose keys the locator cannot address both stop at the artifacts block
// — so what is raised over them is kept however alike it reads. The check is
// invoked exactly as often either way: only what is accumulated changes.
func runOverNodes[V any, S Subject](
	cancelled Cancellation,
	nodes NodeEnumerator,
	view V,
	run func(V, S) []Objection,
	subjects func(NodeInstance) []S,
) ([]Objection, error) {
	var out []Objection
	for _, node := range nodes.Nodes() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		earlier := len(out)
		for _, subject := range subjects(node) {
			for _, raised := range run(view, subject) {
				if raisedByAnEarlierNode(out[:earlier], raised) {
					continue
				}
				out = append(out, raised)
			}
		}
	}
	return out, nil
}

// raisedByAnEarlierNode reports whether raised is the same finding as one of
// the findings earlier nodes accumulated.
func raisedByAnEarlierNode(earlier []Objection, raised Objection) bool {
	for _, finding := range earlier {
		if finding.sameFinding(raised) {
			return true
		}
	}
	return false
}

// runOverAuthoredScopes is the one place the authored-scope nesting lives, and it
// is the sibling of runOverNodes for the kinds rooted at a scope rather than at a
// node: scope order outermost, the per-scope subjects in the order their own
// enumerators returned, everything raised accumulated in that order.
//
// It accumulates every finding, one several scopes raise identically included,
// where runOverNodes accumulates such a finding once across nodes. So a kind
// whose position names a document several scopes share — the FeatureRecipe a
// boundary-scope attachment binds, positioned at its locals, template fields,
// pipeline steps, artifacts or emitted paths — reports one fault in that document
// once for every boundary attaching it, wherever the finding names no boundary.
//
// It exists for the same reason runOverNodes does rather than because several
// callers happen to share a loop. The cancellation contract — read the signal as
// the first statement of the outermost loop body, and hand back no objections
// when it turns — is one rule, and a second copy of it would agree on the day it
// was written and be free to drift afterwards with nothing comparing them.
//
// It takes the enumerated scopes rather than an enumerator, which is what lets
// one loop serve both authoring documents. A boundary and a subsystem are
// separate axes with separate enumerators, because each enumerator names the axis
// it supplies and one covering both would hand the framework scopes from two
// documents under a single key — but the walk over either is the same walk, and it
// is written once here.
func runOverAuthoredScopes[V any, S Subject](
	cancelled Cancellation,
	scopes []AuthoredCoordinate,
	view V,
	run func(V, S) []Objection,
	subjects func(AuthoredCoordinate) []S,
) ([]Objection, error) {
	var out []Objection
	for _, scope := range scopes {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		for _, subject := range subjects(scope) {
			out = append(out, run(view, subject)...)
		}
	}
	return out, nil
}

// RunOnNodes invokes check once per node, in the order nodes returns them.
//
// A node's locator follows the component-instance provenance rule: a component
// the author wrote at the top level of its document names .spec.components.<name>
// even when normalization reached it through a synthesized subsystem, while a
// component in a subsystem the author declared names that subsystem level by
// level under the container's own key before naming the component.
func RunOnNodes[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	view V,
	check Check[V, NodeSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeSubject {
		return []NodeSubject{newComponentNodeSubject(
			node.SourceFile, node.ID, node.AuthoredName, node.SubsystemPath, node.SynthesizedSubsystem,
		)}
	})
}

// RunOnNodeSockets invokes check once per dependency socket of each node, in
// node order and then socket order.
//
// A socket's locator is .spec.components.<name>.uses.<socket>, the entry in the
// component's dependency block.
func RunOnNodeSockets[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	sockets NodeSocketEnumerator,
	view V,
	check Check[V, NodeSocketSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeSocketSubject {
		names := sockets.NodeSockets(node.ID)
		out := make([]NodeSocketSubject, 0, len(names))
		for _, socket := range names {
			out = append(out, newNodeSocketSubject(
				node.SourceFile, nodeSocketCoordinates{node: node.ID, socket: socket},
				componentInnerSegments(node, authoredKeyUses, socket),
			))
		}
		return out
	})
}

// RunOnEdges invokes check once per connection, in the order edges returns them.
//
// The edge set is walked flat rather than per node or per socket, because the
// derived kind carries one coordinate and the fact keyed by it takes the node,
// the socket and the alias together: one order over the whole set, promised by
// one enumerator.
//
// An edge's locator follows the authoring form the alias came from, and the two
// forms name different depths because they are different text. The long form
// writes an alias per connection as a key, so the locator names it:
// .spec.components.<name>.uses.<socket>.<alias>. The short form lists targets as
// array elements and the alias is the target's own name, which no key in the file
// spells — so the alias contributes no segment and the locator stays
// .spec.components.<name>.uses.<socket>, which is what the author wrote. The
// coordinate is carried in full either way: a locator names an authored site and
// a coordinate keys a fact, so a segment the file does not contain is dropped
// while the alias itself still reaches the check.
//
// Which BLOCK the locator is rooted at comes from the edge's origin, through the
// rule [connectionSite] states. An enumeration whose edges were all drawn by the
// consuming component's own dependency block records no origin and gets the
// shape above; an enumeration that yields edges an attachment or the Release
// drew records one, and those name the block their author wrote rather than a
// `uses` block the consuming component does not have.
func RunOnEdges[V View](
	cancelled Cancellation,
	edges EdgeEnumerator,
	view V,
	check Check[V, EdgeSubject],
) ([]Objection, error) {
	var out []Objection
	for _, edge := range edges.Edges() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		file, document, segments := connectionSite(
			edge.Node, edge.Origin, edge.Socket, edge.Alias, edge.SynthesizedAlias)
		subject := newEdgeSubjectWrittenIn(
			document, file,
			edgeCoordinates{node: edge.Node.ID, socket: edge.Socket, alias: edge.Alias},
			segments,
		)
		out = append(out, check.Run(view, subject)...)
	}
	return out, nil
}

// originNesting is the scope nesting an origin's site path is spelled with,
// and whether the document is one this rule can name at all.
//
// It is the sibling of [pillarNesting] and exists for the same reason: the axis
// a scope path belongs to is settled by what is being named, and for an origin
// that is which document its block sits in. A document this rule does not know
// yields no nesting, which routes the finding to file-level positioning rather
// than to a path spelled with the wrong container key.
func originNesting(document string) (scopeNesting, bool) {
	switch document {
	case AuthoringDocumentAggregate:
		return subsystemNesting, true
	case AuthoringDocumentRelease:
		return boundaryNesting, true
	default:
		return scopeNesting{}, false
	}
}

// connectionSite is the file and the locator segments naming where a connection
// was authored, given the origin that drew it.
//
// It is one rule shared by the two traversals that walk connections, because
// both name the same authored site and a second copy would be free to spell it
// differently. Which of the two a rule declares turns on what the rule reads,
// not on where its finding points.
//
// Three shapes, and the first is the one every connection had before origins
// were tracked. An origin nothing recorded, and an origin that is the consuming
// component's own dependency block, both name that block — which is the site the
// author wrote in both cases, since a component's own connection is written
// there and an untracked one is not known to be written anywhere else. They take
// the node's own segments rather than the recorded origin's site, so the two
// share one path instead of two that agree: a recorded component origin's site
// is [ComponentSite] over the same three values the node instance carries, and
// reading it here would be a second route to one answer for no gain. An
// enumeration that records no origin has no other route in any case.
//
// A
// connection an attachment drew names that attachment's own block, at the site
// the attachment was declared: a component's own attachment block, a scope's
// block in either document, or a component's entry inside the Release. A
// connection the Release's edge surface drew names that surface.
//
// The alias contributes a segment only when the author wrote it as a key, which
// is the rule [RunOnEdges] states in full: the short authoring form lists targets
// as array elements and gives each connection the target's own name, so no key in
// the file spells it.
//
// An origin whose site the enumeration could not record yields no segments,
// which is the mechanical form of not inventing a locator.
//
// The authoring document comes back beside the file whenever the origin's own
// site is the one named, because that site is where the document was settled —
// a connection an attachment drew is written in whichever document declared
// the attachment, and one the Release's edge surface drew in the Release. The
// first shape names the node's own block and records none.
func connectionSite(
	node NodeInstance,
	origin ConnectionOrigin,
	socket, alias string,
	synthesizedAlias bool,
) (file, document string, segments []string) {
	aliasSegment := alias
	if synthesizedAlias {
		aliasSegment = ""
	}
	if origin.Kind == "" || origin.Kind == OriginComponent {
		return node.SourceFile, "",
			componentInnerSegments(node, authoredKeyUses, socket, aliasSegment)
	}
	nesting, named := originNesting(origin.Document)
	if !named {
		return origin.SourceFile, origin.Document, nil
	}
	var tail []string
	if origin.Kind == OriginAttachment {
		tail = append(tail, authoredKeyFeatures, origin.Attachment)
	}
	tail = append(tail, authoredKeyUses, socket, aliasSegment)
	return origin.SourceFile, origin.Document, authoredSiteSegments(nesting, origin.Site, tail...)
}

// ConnectionLocation returns the file and the locator a connection's own entry
// is positioned at — the ones a check raised over that connection carries — for
// a producer that records the place beside the connection rather than presenting
// the connection as a subject.
//
// It is assembled by the rule [connectionSite] states and by the one locator
// assembly, so a place a fact records and the position a subject over the same
// connection carries cannot come to spell one entry two ways. A finding naming a
// second connection beside the one it is positioned at names that second one by
// this, which is what lets a reader find both entries the same way.
func ConnectionLocation(
	node NodeInstance,
	origin ConnectionOrigin,
	socket, alias string,
	synthesizedAlias bool,
) (file, locator string) {
	file, _, segments := connectionSite(node, origin, socket, alias, synthesizedAlias)
	return file, authoredLocator(segments...)
}

// RunOnOriginatedConnections invokes check once per connection together with the
// origin that drew it, in the order the enumerator returns them.
//
// The set is walked flat rather than per node or per origin, because the derived
// kind carries one coordinate whose key is the whole of the node, the origin and
// the connection: one order over the whole set, promised by one enumerator.
//
// The locator names the origin's own block and not the consuming component's,
// through the rule [connectionSite] states — which is why this traversal exists
// alongside [RunOnEdges] rather than instead of it. A rule reading what an author
// WROTE on a connection has to be invoked once per authored connection, and two
// connections sharing a node, a socket and an alias are two authored blocks.
func RunOnOriginatedConnections[V View](
	cancelled Cancellation,
	connections OriginatedConnectionEnumerator,
	view V,
	check Check[V, OriginatedConnectionSubject],
) ([]Objection, error) {
	var out []Objection
	for _, connection := range connections.OriginatedConnections() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		file, document, segments := connectionSite(
			connection.Node, connection.Origin,
			connection.Socket, connection.Alias, connection.SynthesizedAlias,
		)
		subject := newOriginatedConnectionSubjectWrittenIn(
			document, file,
			originatedConnectionCoordinates{
				node:       connection.Node.ID,
				kind:       connection.Origin.Kind,
				attachment: connection.Origin.Attachment,
				socket:     connection.Socket,
				alias:      connection.Alias,
				target:     connection.Target,
				exported:   connection.ExportedComponent,
			},
			segments,
		)
		out = append(out, check.Run(view, subject)...)
	}
	return out, nil
}

// attachmentSitesOf returns the site enumerator an enumeration also supplies,
// nil where it supplies none.
//
// It is one reading because three traversals ask it of the value they are
// handed — the attachments a node carries, the slots its component type
// declares, and the sockets its attachments wire — and the question is the same
// one each time: where did the author write this attachment.
func attachmentSitesOf(enumeration any) AttachmentSiteEnumerator {
	sites, _ := enumeration.(AttachmentSiteEnumerator)
	return sites
}

// recordedAttachmentSite returns where an attachment of a node was written, and
// whether the enumeration recorded a site for it. A nil enumerator records none.
func recordedAttachmentSite(sites AttachmentSiteEnumerator, node, attachment string) (AttachmentSite, bool) {
	if sites == nil {
		return AttachmentSite{}, false
	}
	return sites.AttachmentSite(node, attachment)
}

// RunOnNodeAttachments invokes check once per attachment each node carries, in
// node order and then attachment order.
//
// An attachment's locator is the block it was written in, in the file of the
// document whose author wrote it, and the subject carries that document: where
// the enumerator also supplies [AttachmentSiteEnumerator] and reports a site, the
// attachment is positioned there. So an attachment the component's own block in
// the Aggregate wrote is .spec.components.<name>.features.<attachment>; one an
// Aggregate subsystem wrote is that subsystem's own block,
// .spec.subsystems.<subsystem>.features.<attachment>; one the Release wrote is
// its boundary's block or its entry for the component,
// .spec.boundaries.<boundary>.components.<name>.features.<attachment>; and one
// written on a connection is the connection entry,
// .spec.components.<name>.uses.<socket>.<alias>.features.<slot> in the
// Aggregate or the Release's own per-edge entry. Which of several contributing
// blocks positions an attachment as a whole is the producer's to state.
//
// An attachment annotation-driven expansion produced, where the enumerator
// reports the site of the annotation entry that declared it, is positioned at
// that entry rather than at any attachment block, because the annotation is the
// one edit that changes or removes the attachment: an annotation a Release
// boundary declares is .spec.boundaries.<boundary>.annotations.<key>, and one a
// Release entry declares for the component is
// .spec.boundaries.<boundary>.components.<name>.annotations.<key>, or the
// routing keys reaching the local name where a routing entry declares the
// component. An annotation key ordinarily carries the locator's separator, and
// the locator then names the annotation block and stops.
//
// An attachment the enumerator reports no site for is positioned at the node's
// own attachment block, .spec.components.<name>.features.<attachment>, in the
// node's file and with no document — the shape for an enumeration that knows
// only the component's own block, and the one an attachment keeps where no site
// was recorded for the annotation that produced it.
//
// A Release names its attachments as its author chooses, and the name may carry
// the locator dialect's separator; so may the key a Release writes for a component
// a composition contributed. Either way the locator names the block holding the
// key and stops, and the attachment is named in every finding about it, captioned
// by this kind, unless the rule named it already — see [provenance.naming]. The
// kinds reached through the same site, over the sockets an attachment wires, the
// slot it fills and the leaves of its configuration, name what their positions
// give up the same way.
func RunOnNodeAttachments[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	attachments AttachmentEnumerator,
	view V,
	check Check[V, NodeAttachmentSubject],
) ([]Objection, error) {
	sites := attachmentSitesOf(attachments)
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeAttachmentSubject {
		names := attachments.Attachments(node.ID)
		out := make([]NodeAttachmentSubject, 0, len(names))
		for _, attachment := range names {
			if site, written := recordedAttachmentSite(sites, node.ID, attachment); written {
				out = append(out, newNodeAttachmentSubjectWrittenIn(
					site.Document, site.SourceFile,
					nodeAttachmentCoordinates{node: node.ID, attachment: attachment},
					attachmentSiteSegments(site),
				))
				continue
			}
			out = append(out, newNodeAttachmentSubject(
				node.SourceFile, nodeAttachmentCoordinates{node: node.ID, attachment: attachment},
				componentInnerSegments(node, authoredKeyFeatures, attachment),
			))
		}
		return out
	})
}

// RunOnNodeAttachmentSockets invokes check once per socket an attachment WIRES,
// in node order, then attachment order, then socket order.
//
// The axis is the wired set and never the set the attached Feature declares —
// the enumerator's own contract, stated there and not restated here. An
// attachment wired in both the Aggregate and the Release has one merged axis:
// the Aggregate's sockets in its order, then the sockets only the Release
// wires in the Release's order; a socket written in both is visited once, in
// the Aggregate's position. The site the traversal is given decides which
// document locates a finding, so a rule that must object only to the sockets
// of one document narrows to that document itself. What the
// Feature declares is a fact keyed by its type, which a rule over one of these
// sockets reads and compares the socket it was invoked for against.
//
// The locator is the entry the author wrote inside the attachment's own
// dependency block: the attachment's site, then .uses.<socket>. The site is the
// one [RunOnNodeAttachments] names the attachment by, read the same way from an
// enumerator also supplying [AttachmentSiteEnumerator], so a finding about a
// socket and a finding about the attachment wiring it name one block; with no
// site reported it is .spec.components.<name>.features.<attachment>.uses.<socket>.
// An attachment annotation-driven expansion produced has no dependency block of
// its own, and a socket it wires is positioned at the annotation entry the
// attachment is.
// The socket names come from the attached Feature, which is a separate authoring
// surface from the component's own dependency block — that is what makes the axis
// keyed per attachment as well as per node, since the same socket name means
// different things under two attachments of different Features.
func RunOnNodeAttachmentSockets[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	attachments AttachmentEnumerator,
	sockets AttachmentSocketEnumerator,
	view V,
	check Check[V, NodeAttachmentSocketSubject],
) ([]Objection, error) {
	sites := attachmentSitesOf(attachments)
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeAttachmentSocketSubject {
		var out []NodeAttachmentSocketSubject
		for _, attachment := range attachments.Attachments(node.ID) {
			site, written := recordedAttachmentSite(sites, node.ID, attachment)
			for _, socket := range sockets.AttachmentSockets(node.ID, attachment) {
				if written {
					out = append(out, newNodeAttachmentSocketSubjectWrittenIn(
						site.Document, site.SourceFile,
						nodeAttachmentSocketCoordinates{
							node:       node.ID,
							attachment: attachment,
							socket:     socket,
						},
						attachmentSiteSegments(site, authoredKeyUses, socket),
					))
					continue
				}
				out = append(out, newNodeAttachmentSocketSubject(
					node.SourceFile,
					nodeAttachmentSocketCoordinates{node: node.ID, attachment: attachment, socket: socket},
					componentInnerSegments(
						node, authoredKeyFeatures, attachment, authoredKeyUses, socket,
					),
				))
			}
		}
		return out
	})
}

// RunOnNodeSlots invokes check once per attachment slot each node's component
// type declares, in node order and then slot order.
//
// A slot something fills is positioned at the fill: the attachment of the
// slot's name, at the block the enumerator reports it was written in, read the
// same way [RunOnNodeAttachments] reads it — so a finding about the slot and a
// finding about the attachment filling it name one block, in the document whose
// author wrote it, or the annotation entry for a fill annotation-driven
// expansion produced.
//
// A slot nothing fills has no attachment and so no author, and no key of its own
// in any document: its locator is the component's own entry,
// .spec.components.<name> in the node's file, the nearest key the author wrote
// and the one whose attachment block a fill belongs in. A locator names a key the
// document holds, so the entry that would fill the slot is not named here; the
// finding's detail carries it instead. A slot the enumeration reports as carrying
// an attachment but records no site for was written in the component's own block,
// and is positioned at .spec.components.<name>.features.<slot>. An enumeration
// that does not report its attachments positions every slot without a recorded
// site at the component.
func RunOnNodeSlots[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	slots SlotEnumerator,
	view V,
	check Check[V, NodeSlotSubject],
) ([]Objection, error) {
	sites := attachmentSitesOf(slots)
	attached, _ := slots.(AttachmentEnumerator)
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeSlotSubject {
		names := slots.Slots(node.ID)
		var carried []string
		if attached != nil {
			carried = attached.Attachments(node.ID)
		}
		out := make([]NodeSlotSubject, 0, len(names))
		for _, slot := range names {
			if site, written := recordedAttachmentSite(sites, node.ID, slot); written {
				out = append(out, newNodeSlotSubjectWrittenIn(
					site.Document, site.SourceFile,
					nodeSlotCoordinates{node: node.ID, slot: slot},
					attachmentSiteSegments(site),
				))
				continue
			}
			if slices.Contains(carried, slot) {
				out = append(out, newNodeSlotSubject(
					node.SourceFile, nodeSlotCoordinates{node: node.ID, slot: slot},
					componentInnerSegments(node, authoredKeyFeatures, slot),
				))
				continue
			}
			out = append(out, newNodeSlotSubject(
				node.SourceFile, nodeSlotCoordinates{node: node.ID, slot: slot}, componentInnerSegments(node),
			))
		}
		return out
	})
}

// RunOnNodeMechanisms invokes check once per delivery mechanism each node's
// injection block declares, in node order and then mechanism order.
//
// A mechanism's locator is .spec.components.<name>.inject.<mechanism>.
func RunOnNodeMechanisms[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	mechanisms MechanismEnumerator,
	view V,
	check Check[V, NodeMechanismSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeMechanismSubject {
		names := mechanisms.Mechanisms(node.ID)
		out := make([]NodeMechanismSubject, 0, len(names))
		for _, mechanism := range names {
			out = append(out, newNodeMechanismSubject(
				node.SourceFile, nodeMechanismCoordinates{node: node.ID, mechanism: mechanism},
				componentInnerSegments(node, authoredKeyInject, mechanism),
			))
		}
		return out
	})
}

// RunOnNodeMechanismDeliveryKeys invokes check once per key a node delivers
// through one injection mechanism, in node order, then mechanism order, then key
// order.
//
// The locator is .spec.components.<name>.inject.<mechanism>.<key>.
//
// What <key> spells is the mechanism's own business — an environment variable
// name under one, a mount path under another — so it is one of the two coordinates
// that can carry the dialect's separator. A key that does carries it as ONE
// authored key, which the dialect cannot address, so the locator names the
// mechanism's block and stops. The key still reaches the author, as the subject's
// coordinate and in every finding about it: a locator naming the block is a
// position an author can follow, and the key is what says which entry inside it.
// Where the locator gave the key up and the rule did not name it, the framework
// names it, captioned by this kind — see [provenance.naming] — so a rule names the
// key only where its own wording needs it.
func RunOnNodeMechanismDeliveryKeys[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	mechanisms MechanismEnumerator,
	keys DeliveryKeyEnumerator,
	view V,
	check Check[V, NodeMechanismDeliveryKeySubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeMechanismDeliveryKeySubject {
		var out []NodeMechanismDeliveryKeySubject
		for _, mechanism := range mechanisms.Mechanisms(node.ID) {
			for _, key := range keys.DeliveryKeys(node.ID, mechanism) {
				out = append(out, newNodeMechanismDeliveryKeySubject(
					node.SourceFile,
					nodeMechanismDeliveryKeyCoordinates{node: node.ID, mechanism: mechanism, key: key},
					componentInnerSegments(
						node, authoredKeyInject, mechanism, key,
					),
				))
			}
		}
		return out
	})
}

// RunOnNodePillarLeaves invokes check once per leaf of each configuration pillar
// a node's author wrote, in node order, then pillar order, then leaf order.
//
// The locator is .spec.components.<name>.values.<pillar>.<leaf>.
//
// No production path invokes it, and the reason is granularity rather than an
// omission. The kind exists because a fact is keyed by it — one configuration
// pillar as the author wrote it — and the rule reading that fact declares the
// node kind and asks for a whole named pillar at once, so it decides per node
// and never per leaf. This entry is what keeps the kind reachable: a kind with
// no traversal is a kind a check can declare and nothing will ever invoke.
func RunOnNodePillarLeaves[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	pillars NodePillarEnumerator,
	leaves NodePillarLeafEnumerator,
	view V,
	check Check[V, NodePillarLeafSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodePillarLeafSubject {
		var out []NodePillarLeafSubject
		for _, pillar := range pillars.NodePillars(node.ID) {
			for _, leaf := range leaves.NodePillarLeaves(node.ID, pillar) {
				out = append(out, newNodePillarLeafSubject(
					node.SourceFile, nodePillarLeafCoordinates{node: node.ID, pillar: pillar, leaf: leaf},
					componentInnerSegments(
						node, authoredKeyValues, pillar, leaf,
					),
				))
			}
		}
		return out
	})
}

// RunOnNodeParameters invokes check once per parameter each node resolved, in
// node order and then parameter order.
//
// The locator is .spec.parameters.<name> in the node's own file, and it is
// deliberately not nested under the component. A parameter is declared at its
// document's spec level and resolved per node, so the authored site is that
// declaration — and for a node flattened out of a sub-aggregate the node's file
// is the sub-aggregate that declares its parameters. A component instance has no
// parameter block for a locator to name.
//
// No production path invokes it, and the kind's fact is nonetheless read: the
// corpus the view-narrowing read is proven against declares a check over this
// kind, reading a parameter a node resolved through the narrowest view that
// suffices for it. That check is the control which keeps the narrowing read from
// reporting every check it inspects, so the fact and the kind both have a reader
// and this entry is what keeps the kind reachable.
func RunOnNodeParameters[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	parameters ParameterEnumerator,
	view V,
	check Check[V, NodeParameterSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeParameterSubject {
		names := parameters.Parameters(node.ID)
		out := make([]NodeParameterSubject, 0, len(names))
		for _, name := range names {
			out = append(out, newNodeParameterSubject(
				node.SourceFile, nodeParameterCoordinates{node: node.ID, parameter: name},
				documentSpecSegments(authoredKeyParameters, name),
			))
		}
		return out
	})
}

// pillarNesting reports the axis an attachment pillar's document nests its
// scopes with, and whether the pillar is one this rule can name at all.
//
// This is the one place the mapping lives. An attachment's two pillars are
// written on two different documents, and each document nests with its own
// container key: the values the developer wrote sit in the Aggregate, which
// nests subsystems, and the infrastructure configuration the operator wrote
// sits on the Release, which nests boundaries. The file each pillar carries
// says the same thing about the same pillar, so the two are one fact read twice
// and a disagreement between them would be a locator naming a key in a document
// that does not contain it.
//
// A pillar this rule does not know yields no axis rather than a default one,
// and the difference is not defensive. A zero axis would join a scope path with
// an empty separator, which splits that path into one level per character and
// produces a locator of nonsense segments — a shape a reader would follow. No
// axis produces no locator, which routes a consumer to file-level positioning
// instead.
func pillarNesting(pillar string) (scopeNesting, bool) {
	switch pillar {
	case authoredKeyValues:
		return subsystemNesting, true
	case authoredKeyInfra:
		return boundaryNesting, true
	default:
		return scopeNesting{}, false
	}
}

// RunOnNodeAttachmentPillarLeaves invokes check once per leaf of each pillar of
// each attachment's configuration, in node order, then attachment order, then
// pillar order, then leaf order.
//
// A pillar is itself one of the keys an attachment's block is written under, so
// it contributes that segment directly and no further key is spelled ahead of
// it. The pillar is a coordinate here and the slot is a coordinate in its own
// right elsewhere: the two are not the same axis.
//
// The file comes from the enumerated pillar and not from the node, because an
// attachment's two pillars are written on two different documents: the values
// the developer wrote sit in the Aggregate that declares the component, and the
// infrastructure configuration the operator wrote sits on the Release, whose
// attachment block is the only one that admits it. Taking the node's file would
// pair one of the two with a document that cannot hold the key the locator
// names.
//
// # The path comes from the leaf's own site, and not from the node
//
// A node's own segments name one shape — a component's block, in the scope the
// node was reached through — and an attachment's configuration is assembled
// from every scope that reaches that node, so the shape is wrong for most of
// what lands there. Three sites reach one leaf and only the first of them is
// the node's own: a component's own attachment block; a component's entry
// inside a scope, which the Release keys by the identifier the composition
// gave the node rather than by the name its own document wrote; and a scope's
// own block, which names no component at all and whose leaves therefore have no
// component segment to sit under. Naming the node's shape for the second spells
// a component key under no scope, and for the third invents a component the
// entry never mentioned — both of them paths that read plausibly and resolve
// nowhere, which is worse than no path at all.
//
// So the site travels with the leaf, from the fold that settled which entry won
// it. It is settled there and nowhere else: the fold merges every scope's
// contribution into one entry, leaf by leaf, so a scope-wide entry and a
// component-scoped one on the same attachment each keep the leaves the other
// did not mention. Recovering that afterwards would mean re-running the
// precedence over the documents, which is a second answer to a question already
// answered.
//
// # A composed component key costs the locator every segment under it
//
// One of the shapes above spells the component with a key a Release wrote,
// and a Release addresses a component a composition contributed by the
// qualified identifier the composition gave it — which carries the separator the
// locator dialect divides its segments with. The dialect cannot address such a
// key, so the locator stops at the components block and gives up that segment
// and every segment after it: the attachment, the pillar and the leaf go with
// it, however ordinary each of those is on its own. The other two shapes lose
// nothing — a component's own block is keyed by the short name its own document
// wrote, and an entry written scope-wide names no component at all.
//
// So a finding on that shape names the attachment, the pillar and the leaf,
// captioned by this kind, because the locator carries none of them and the block
// alone cannot say which entry under it is at fault. The framework names them
// wherever the locator gave them up and the rule did not name them itself — see
// [provenance.naming] — and a dotted attachment name a Release wrote costs the
// position the same coordinates and is completed the same way.
//
// The component key itself is not among what the framework can name here. It is
// not a coordinate this kind carries — the coordinates are the node, the
// attachment, the pillar and the leaf — and a kind exposes one accessor per
// coordinate and no more, so the authored key the entry sits under is read as a
// fact keyed by those coordinates or not at all, by a rule that names it.
func RunOnNodeAttachmentPillarLeaves[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	attachments AttachmentEnumerator,
	pillars AttachmentPillarEnumerator,
	leaves AttachmentPillarLeafEnumerator,
	view V,
	check Check[V, NodeAttachmentPillarLeafSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeAttachmentPillarLeafSubject {
		var out []NodeAttachmentPillarLeafSubject
		for _, attachment := range attachments.Attachments(node.ID) {
			for _, pillar := range pillars.AttachmentPillars(node.ID, attachment) {
				nesting, named := pillarNesting(pillar.Value)
				for _, leaf := range leaves.AttachmentPillarLeaves(node.ID, attachment, pillar.Value) {
					var segments []string
					if named {
						tail := append(
							[]string{authoredKeyFeatures, attachment, pillar.Value},
							pillarLeafSegments(leaf.Value)...,
						)
						segments = authoredSiteSegments(nesting, leaf.Site, tail...)
					}
					out = append(out, newNodeAttachmentPillarLeafSubject(
						pillar.SourceFile,
						nodeAttachmentPillarLeafCoordinates{
							node:       node.ID,
							attachment: attachment,
							pillar:     pillar.Value,
							leaf:       leaf.Value,
						},
						segments,
					))
				}
			}
		}
		return out
	})
}

// RunOnNodeLocalsKeys invokes check once per local each node's Recipe declares,
// in node order and then declaration order.
//
// Declaration order is the contract rather than a convenience: locals are
// evaluated in the order they are written, so a check about what a local may
// reference is invoked in the order that question is decided.
//
// The locator is .spec.locals.<key> in the Recipe's own file, which is a
// different document from the Aggregate the node was authored in — so the file
// comes from the enumerated entry and not from the node.
//
// # The order is what the two faults over this axis are decided from
//
// A locals key can carry two faults — a reference to a name declared later in the
// block, and a reference to a name the block does not declare at all — and both are
// decided from the declared order plus the entry's own authored text. The prefix of
// this enumeration above a given entry IS the set that entry may read, because the
// evaluation refuses before it evaluates and any refusal aborts the block. So the
// question is answerable from declarations, which is what makes it answerable at
// all: a template either fault refuses is exactly one whose value is never
// produced.
//
// Two facts carry those inputs at the stage the Recipe binding is known — the keys
// in author order, and the text standing at each — and the rules reading them are
// invoked over this entry from the render's own described-stage reading.
func RunOnNodeLocalsKeys[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	locals LocalsKeyEnumerator,
	view V,
	check Check[V, NodeLocalsKeySubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeLocalsKeySubject {
		entries := locals.LocalsKeys(node.ID)
		out := make([]NodeLocalsKeySubject, 0, len(entries))
		for _, entry := range entries {
			out = append(out, newNodeLocalsKeySubject(
				entry.SourceFile, nodeLocalsKeyCoordinates{node: node.ID, key: entry.Value},
				documentSpecSegments(authoredKeyLocals, entry.Value),
			))
		}
		return out
	})
}

// RunOnNodeAttachmentLocalsKeys invokes check once per local the FeatureRecipe
// each attachment binds on a node declares, in node order, then attachment order,
// then the order that FeatureRecipe declares its locals.
//
// The locator is .spec.locals.<key> in the FeatureRecipe's own file, on the same
// reading the node-carried attachment's artifacts axis states: the entry is
// authored in the FeatureRecipe, which is the document an author edits to change
// it, and that document is neither the Aggregate the attachment was written in nor
// the node's own Recipe. So the attachment reaches the subject as a coordinate
// without reaching the locator — the coordinate is what tells this locals block
// from the node's own and from another attachment's when a fact is keyed.
//
// # The order is what the two faults over this axis are decided from
//
// The prefix of this enumeration above a given entry IS the set that entry may
// read, exactly as it is on the node's own block: the evaluation refuses before it
// evaluates and any refusal aborts the block. The prefix is the attachment's OWN
// block and stops there — the node's resolved locals are merged over it after it
// has resolved, so an attachment local naming a base-Recipe key is reading a key
// that does not exist at the point it runs.
func RunOnNodeAttachmentLocalsKeys[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	attachments AttachmentEnumerator,
	locals AttachmentLocalsKeyEnumerator,
	view V,
	check Check[V, NodeAttachmentLocalsKeySubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeAttachmentLocalsKeySubject {
		var out []NodeAttachmentLocalsKeySubject
		for _, attachment := range attachments.Attachments(node.ID) {
			for _, entry := range locals.AttachmentLocalsKeys(node.ID, attachment) {
				out = append(out, newNodeAttachmentLocalsKeySubject(
					entry.SourceFile,
					nodeAttachmentLocalsKeyCoordinates{
						node:       node.ID,
						attachment: attachment,
						key:        entry.Value,
					},
					documentSpecSegments(authoredKeyLocals, entry.Value),
				))
			}
		}
		return out
	})
}

// RunOnBoundaryAttachmentLocalsKeys invokes check once per local the FeatureRecipe
// each boundary-scope attachment binds declares, in boundary order, then
// attachment order, then the order that FeatureRecipe declares its locals.
//
// The locator is .spec.locals.<key> in the FeatureRecipe's own file, so the
// boundary contributes no locator segment — the reading the other boundary-rooted
// kinds whose locator names a FeatureRecipe state: a boundary key spliced onto a
// FeatureRecipe-rooted locator would name a path that document does not have. The
// boundary remains a coordinate, because that is what tells this locals block from
// another boundary's when a fact is keyed.
//
// The boundary set is walked rather than the node set: such an attachment is
// declared once and reaches every component the boundary holds, so a node-rooted
// walk would ask about one authored block once per component.
func RunOnBoundaryAttachmentLocalsKeys[V View](
	cancelled Cancellation,
	boundaries BoundaryEnumerator,
	attachments BoundaryAttachmentEnumerator,
	locals BoundaryAttachmentLocalsKeyEnumerator,
	view V,
	check Check[V, BoundaryAttachmentLocalsKeySubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, boundaries.Boundaries(), view, check.Run,
		func(boundary AuthoredCoordinate) []BoundaryAttachmentLocalsKeySubject {
			var out []BoundaryAttachmentLocalsKeySubject
			for _, attachment := range attachments.BoundaryAttachments(boundary.Value) {
				for _, entry := range locals.BoundaryAttachmentLocalsKeys(boundary.Value, attachment) {
					out = append(out, newBoundaryAttachmentLocalsKeySubject(
						entry.SourceFile,
						boundaryAttachmentLocalsKeyCoordinates{
							boundary:   boundary.Value,
							attachment: attachment,
							key:        entry.Value,
						},
						documentSpecSegments(authoredKeyLocals, entry.Value),
					))
				}
			}
			return out
		})
}

// authoredFieldSegments returns the segments naming a template field inside its
// own document: the spec, then the authored keys the enumerator supplied.
//
// The keys arrive from the enumerator rather than being derived from the field's
// label, because the blocks a carrier's template fields sit in differ from one
// another and no single reading of a label spells all of them. An enumerator
// supplying none leaves the locator at the spec, which routes a consumer to the
// document rather than to a plausible-looking path the file does not contain.
func authoredFieldSegments(authoredKeys []string) []string {
	if len(authoredKeys) == 0 {
		return []string{authoredKeySpec}
	}
	return documentSpecSegments(authoredKeys[0], authoredKeys[1:]...)
}

// RunOnNodeTemplateFields invokes check once per inline template field each
// node's own Recipe writes, in node order and then in the order that Recipe's
// fields are enumerated in.
//
// The locator is the authored field inside the Recipe's own file, spelled from the
// keys the enumerator supplied — .spec.valuesMapping for the values mapping,
// .spec.artifacts.<key> for an artifacts entry, and so on. The node contributes no
// segment, on the reading every node-rooted kind whose locator names a Recipe
// carries: the fault is in the Recipe's text rather than in any one node that binds
// it, so a node key spliced onto a Recipe-rooted locator would point an author at an
// instance when the edit is in the entry every instance shares. The node remains a
// coordinate, because that is what selects which Recipe's text is being asked about
// and what the facts a rule over this kind reads are keyed by.
//
// # The field is enumerated, which is what makes coverage assertable
//
// The innermost coordinate is the authored field label, so a Recipe gaining a
// template field gains a subject with no kind, fact, traversal entry or declaration
// moving. That is the property the family is for: what a rule over this kind covers
// is read off the enumeration rather than counted from how many declarations
// somebody remembered to write.
func RunOnNodeTemplateFields[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	fields NodeTemplateFieldEnumerator,
	view V,
	check Check[V, NodeTemplateFieldSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeTemplateFieldSubject {
		entries := fields.NodeTemplateFields(node.ID)
		out := make([]NodeTemplateFieldSubject, 0, len(entries))
		for _, entry := range entries {
			out = append(out, newNodeTemplateFieldSubject(
				entry.SourceFile, nodeTemplateFieldCoordinates{node: node.ID, field: entry.Value},
				authoredFieldSegments(entry.AuthoredKeys),
			))
		}
		return out
	})
}

// RunOnNodeAttachmentTemplateFields invokes check once per inline template field
// the FeatureRecipe each attachment binds on a node writes, in node order, then
// attachment order, then the order that FeatureRecipe's fields are enumerated in.
//
// The locator is the authored field inside the FeatureRecipe's own file, spelled
// from the keys the enumerator supplied. Neither the node nor the attachment
// contributes a locator segment, on the reading every kind whose locator names a
// FeatureRecipe carries: the fault is in that document's text rather than in any
// one node or attachment that binds it, so a node or attachment key spliced onto a
// FeatureRecipe-rooted locator would spell a path the file does not contain and
// would point an author at an instance when the edit is in the entry every instance
// shares. Both remain coordinates — the attachment selects the document, the node
// selects the render context its text is judged against, and together they are what
// the facts a rule over this kind reads are keyed by.
//
// # The field is enumerated, which is what makes coverage assertable
//
// The innermost coordinate is the authored field label, so a FeatureRecipe gaining
// a template field gains a subject with no kind, fact, traversal entry or
// declaration moving. That is the property the family is for: what a rule over this
// kind covers is read off the enumeration rather than counted from how many
// declarations somebody remembered to write.
func RunOnNodeAttachmentTemplateFields[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	attachments AttachmentEnumerator,
	fields AttachmentTemplateFieldEnumerator,
	view V,
	check Check[V, NodeAttachmentTemplateFieldSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeAttachmentTemplateFieldSubject {
		var out []NodeAttachmentTemplateFieldSubject
		for _, attachment := range attachments.Attachments(node.ID) {
			for _, entry := range fields.AttachmentTemplateFields(node.ID, attachment) {
				out = append(out, newNodeAttachmentTemplateFieldSubject(
					entry.SourceFile,
					nodeAttachmentTemplateFieldCoordinates{
						node:       node.ID,
						attachment: attachment,
						field:      entry.Value,
					},
					authoredFieldSegments(entry.AuthoredKeys),
				))
			}
		}
		return out
	})
}

// RunOnBoundaryAttachmentTemplateFields invokes check once per inline template
// field the FeatureRecipe each attachment declared on a boundary writes, in
// boundary order, then attachment order, then the order that FeatureRecipe's
// fields are enumerated in.
//
// The locator is the authored field inside the FeatureRecipe's own file, spelled
// from the keys the enumerator supplied — .spec.provides.<key> for a provides
// entry, .spec.valuesMapping for the values mapping, and so on. The boundary
// contributes no segment, on the reading every boundary-rooted kind whose locator
// names a FeatureRecipe carries: a boundary key spliced onto a
// FeatureRecipe-rooted locator would name a path that document does not have. The
// boundary remains a coordinate, because that is what tells one attachment's
// fields from another boundary's when a fact is keyed.
//
// The boundary set is walked rather than the node set: such an attachment is
// declared once and reaches every component the boundary holds, so a node-rooted
// walk would ask about one authored document once per component.
//
// # The field is enumerated, which is what makes coverage assertable
//
// The innermost coordinate is the authored field label, so a carrier gaining a
// template field gains a subject with no kind, fact, traversal entry or
// declaration moving. That is the property the family is for: what a rule over
// this kind covers is read off the enumeration rather than counted from how many
// declarations somebody remembered to write.
func RunOnBoundaryAttachmentTemplateFields[V View](
	cancelled Cancellation,
	boundaries BoundaryEnumerator,
	attachments BoundaryAttachmentEnumerator,
	fields BoundaryAttachmentTemplateFieldEnumerator,
	view V,
	check Check[V, BoundaryAttachmentTemplateFieldSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, boundaries.Boundaries(), view, check.Run,
		func(boundary AuthoredCoordinate) []BoundaryAttachmentTemplateFieldSubject {
			var out []BoundaryAttachmentTemplateFieldSubject
			for _, attachment := range attachments.BoundaryAttachments(boundary.Value) {
				for _, entry := range fields.BoundaryAttachmentTemplateFields(boundary.Value, attachment) {
					out = append(out, newBoundaryAttachmentTemplateFieldSubject(
						entry.SourceFile,
						boundaryAttachmentTemplateFieldCoordinates{
							boundary:   boundary.Value,
							attachment: attachment,
							field:      entry.Value,
						},
						authoredFieldSegments(entry.AuthoredKeys),
					))
				}
			}
			return out
		})
}

// RunOnBoundaryPathTemplateFields invokes check once per path template each
// boundary of a Release declares, in boundary order and then in the order that
// boundary's fields are enumerated in.
//
// The locator is .spec.boundaries.<boundary>.<field>, with the container's key
// repeated for each level of a nested boundary, which is the site the operator
// wrote. The boundary DOES contribute segments here, where a boundary-rooted kind
// whose locator names a FeatureRecipe contributes none: the difference is which
// document the finding is positioned at. A path template is authored in the
// Release document itself, under the scope's own key, so the scope path is
// exactly what walks the reader to it — and the file is the scope's own for the
// same reason, rather than something the field enumerator restates.
//
// # The field is enumerated, which is what makes coverage assertable
//
// The innermost coordinate is the authored field, so a boundary gaining a path
// template gains a subject with no kind, fact, traversal entry or declaration
// moving. That is the property the family is for: what a rule over this kind
// covers is read off the enumeration rather than counted from how many
// declarations somebody remembered to write.
//
// # What this axis does NOT reach, stated because an unstated bound reads as coverage
//
// The scope set is the boundaries the Release declares. The same field written
// on a component entry inside a scope rather than on the scope is a site of its
// own, under the entry's key, and [RunOnBoundaryComponentPathTemplateFields] walks
// it; a rule over this kind is not invoked over it.
func RunOnBoundaryPathTemplateFields[V View](
	cancelled Cancellation,
	boundaries BoundaryEnumerator,
	fields BoundaryPathTemplateFieldEnumerator,
	view V,
	check Check[V, BoundaryPathTemplateFieldSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, boundaries.Boundaries(), view, check.Run,
		func(boundary AuthoredCoordinate) []BoundaryPathTemplateFieldSubject {
			names := fields.BoundaryPathTemplateFields(boundary.Value)
			out := make([]BoundaryPathTemplateFieldSubject, 0, len(names))
			for _, field := range names {
				out = append(out, newBoundaryPathTemplateFieldSubject(
					boundary.SourceFile,
					boundaryPathTemplateFieldCoordinates{boundary: boundary.Value, field: field},
					nestedScopeSegments(boundaryNesting, boundary.Value, field),
				))
			}
			return out
		})
}

// RunOnBoundaryComponentPathTemplateFields invokes check once per path template
// the component entries of a Release write on the entries themselves, in the
// order the enumerator returns them.
//
// The set is walked flat rather than per boundary, for the reason
// [BoundaryComponentPathTemplateFieldEnumerator] states: the entry's id is its
// identity, and a walk rooted at the declared scopes would never reach the
// entries of a Release naming no scope.
//
// The locator is the entry's own, assembled through the shared authored-site rule
// as [RunOnReleaseEdgeConfigurations] assembles it, with the field's key after
// it: .spec.boundaries.<a>.components.<c>.<field> for an entry a boundary names
// directly, .spec.boundaries.<a>.aggregates.<m>.components.<local>.<field> for one
// a routing entry names, and .spec.components.<c>.<field> for an entry in the
// boundary normalization synthesized. The container's key is repeated for each
// level of a nested boundary, because that is how the document spells one. An id
// carrying the locator dialect's separator stops the locator at the component
// block, so the field reaches the author through the rule's detail there.
func RunOnBoundaryComponentPathTemplateFields[V View](
	cancelled Cancellation,
	fields BoundaryComponentPathTemplateFieldEnumerator,
	view V,
	check Check[V, BoundaryComponentReferencePathTemplateFieldSubject],
) ([]Objection, error) {
	var out []Objection
	for _, instance := range fields.BoundaryComponentPathTemplateFields() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		keys := append(slices.Clone(instance.ComponentKeys), instance.Field)
		out = append(out, check.Run(view, newBoundaryComponentReferencePathTemplateFieldSubject(
			instance.SourceFile,
			boundaryComponentReferencePathTemplateFieldCoordinates{
				reference: instance.Reference,
				field:     instance.Field,
			},
			authoredSiteSegments(boundaryNesting, instance.Site, keys...),
		))...)
	}
	return out, nil
}

// RunOnNodeProvidesKeys invokes check once per key the provides enumerator offers
// for each node, in node order and then provides order. The axis carries whatever
// the caller-supplied enumeration carries: the published side (the keys a Recipe
// provides) for the Recipe-keys enumerators, or the declared side (the keys a
// contract expects) for the contract enumerator.
//
// The locator is .spec.provides.<key> in the Recipe's own file.
func RunOnNodeProvidesKeys[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	provides ProvidesKeyEnumerator,
	view V,
	check Check[V, NodeProvidesKeySubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeProvidesKeySubject {
		entries := provides.ProvidesKeys(node.ID)
		out := make([]NodeProvidesKeySubject, 0, len(entries))
		for _, entry := range entries {
			out = append(out, newNodeProvidesKeySubject(
				entry.SourceFile, nodeProvidesKeyCoordinates{node: node.ID, key: entry.Value},
				documentSpecSegments(authoredKeyProvides, entry.Value),
			))
		}
		return out
	})
}

// RunOnNodePipelineSteps invokes check once per step of each node's Recipe
// pipeline, in node order and then pipeline order.
//
// The locator is .spec.pipeline.<id> in the Recipe's own file. The pipeline is
// an ordered list whose entries carry an identifier, so the segment names that
// identifier rather than a position: a position moves when a step is inserted
// above it, and the identifier does not.
func RunOnNodePipelineSteps[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	steps PipelineStepEnumerator,
	view V,
	check Check[V, NodePipelineStepSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodePipelineStepSubject {
		entries := steps.PipelineSteps(node.ID)
		out := make([]NodePipelineStepSubject, 0, len(entries))
		for _, entry := range entries {
			out = append(out, newNodePipelineStepSubject(
				entry.SourceFile, nodePipelineStepCoordinates{node: node.ID, stepID: entry.Value},
				documentSpecSegments(authoredKeyPipeline, entry.Value),
			))
		}
		return out
	})
}

// RunOnNodeAttachmentPipelineSteps invokes check once per step of the pipeline
// each attachment's FeatureRecipe carries, in node order, then attachment order,
// then pipeline order.
//
// The locator is .spec.pipeline.<id> in the FeatureRecipe's own file, which is a
// different document from the Aggregate the attachment was written in — so the
// file comes from the enumerated entry and not from the node, exactly as it does
// for the coordinates a node's Recipe authors. The segment names the step's
// declared identifier rather than a position, because a position moves when a
// step is inserted above it.
//
// The attachment reaches the subject as a coordinate without reaching the
// locator, and that is not an inconsistency: the locator names the document the
// author edits to change the step, while the coordinate is what tells this
// pipeline from the node's own and from another attachment's when a fact is
// keyed.
func RunOnNodeAttachmentPipelineSteps[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	attachments AttachmentEnumerator,
	steps AttachmentPipelineStepEnumerator,
	view V,
	check Check[V, NodeAttachmentPipelineStepSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeAttachmentPipelineStepSubject {
		var out []NodeAttachmentPipelineStepSubject
		for _, attachment := range attachments.Attachments(node.ID) {
			for _, entry := range steps.AttachmentPipelineSteps(node.ID, attachment) {
				out = append(out, newNodeAttachmentPipelineStepSubject(
					entry.SourceFile,
					nodeAttachmentPipelineStepCoordinates{
						node:       node.ID,
						attachment: attachment,
						stepID:     entry.Value,
					},
					documentSpecSegments(authoredKeyPipeline, entry.Value),
				))
			}
		}
		return out
	})
}

// RunOnBoundaryAttachmentPipelineSteps invokes check once per step of the
// pipeline each boundary-scope attachment's FeatureRecipe carries, in boundary
// order, then attachment order, then pipeline order.
//
// The locator is .spec.pipeline.<id> in the FeatureRecipe's own file, on the same
// reasoning as the node-carried attachment pipeline: the step is authored in the
// FeatureRecipe, which is the document an author edits to change it, and that
// document is neither the Release the attachment was declared in nor any
// component's Recipe.
//
// So the boundary contributes no locator segment here, and that is the point
// rather than an omission. It is the one boundary-rooted kind whose locator names
// a different document from the one the boundary is written in, which is why it
// carries no counterpart to the nesting the other two express: a boundary key
// spliced onto a FeatureRecipe-rooted locator would name a path that document
// does not have. The boundary remains a coordinate, because that is what tells
// this pipeline from another boundary's when a fact is keyed.
func RunOnBoundaryAttachmentPipelineSteps[V View](
	cancelled Cancellation,
	boundaries BoundaryEnumerator,
	attachments BoundaryAttachmentEnumerator,
	steps BoundaryAttachmentPipelineStepEnumerator,
	view V,
	check Check[V, BoundaryAttachmentPipelineStepSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, boundaries.Boundaries(), view, check.Run,
		func(boundary AuthoredCoordinate) []BoundaryAttachmentPipelineStepSubject {
			var out []BoundaryAttachmentPipelineStepSubject
			for _, attachment := range attachments.BoundaryAttachments(boundary.Value) {
				for _, entry := range steps.BoundaryAttachmentPipelineSteps(boundary.Value, attachment) {
					out = append(out, newBoundaryAttachmentPipelineStepSubject(
						entry.SourceFile,
						boundaryAttachmentPipelineStepCoordinates{
							boundary:   boundary.Value,
							attachment: attachment,
							stepID:     entry.Value,
						},
						documentSpecSegments(authoredKeyPipeline, entry.Value),
					))
				}
			}
			return out
		})
}

// RunOnNodeArtifactsEntries invokes check once per entry each node's own Recipe
// writes in its artifacts block, in node order and then the order that Recipe
// declares its entries.
//
// The locator is .spec.artifacts.<key> in the Recipe's own file, where <key> is
// the key the author typed — which is the coordinate the subject carries, before
// anything resolves what the entry stands for.
//
// An authored artifacts key is the output's filename, so on this axis the key
// ordinarily carries the locator dialect's separator, and it carries it as ONE
// authored key the dialect cannot address. The locator then names the artifacts
// block and stops. That bound is [RunOnNodeArtifacts]'s and is inherited here
// unchanged, because it follows from what an artifacts key IS and not from when
// the key is read: an inline entry's key is already the output filename, so the
// authored key carries the separator exactly as the composed output name does.
// A finding over this kind is therefore completed exactly as one over that kind
// is: it names the entry, captioned, because the block says where to look and
// only the detail can say which entry inside it, and a filename standing bare
// beside another quoted value is not something a reader can tell apart from it.
// The framework names it where the rule did not — see [provenance.naming].
//
// The axis is the authored block and not the projected outputs, and that is the
// whole reason this entry stands beside [RunOnNodeArtifacts] rather than being
// reached through it. The outputs of an entry importing a library bundle exist
// only once the import has succeeded, so a rule about the import would be invoked
// no times for an entry whose import failed — which is the one outcome
// indistinguishable from a rule that ran and approved.
func RunOnNodeArtifactsEntries[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	entries ArtifactsEntryEnumerator,
	view V,
	check Check[V, NodeArtifactsEntrySubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeArtifactsEntrySubject {
		declared := entries.ArtifactsEntries(node.ID)
		out := make([]NodeArtifactsEntrySubject, 0, len(declared))
		for _, entry := range declared {
			out = append(out, newNodeArtifactsEntrySubject(
				entry.SourceFile, nodeArtifactsEntryCoordinates{node: node.ID, entry: entry.Value},
				documentSpecSegments(authoredKeyArtifacts, entry.Value),
			))
		}
		return out
	})
}

// RunOnNodeRecipeImportFields invokes check once per spec-root field each node's
// own Recipe supplies by `$import:`, in node order and then the fixed order the
// enumeration declares its fields in.
//
// The locator is .spec.<field> in the Recipe's own file, where <field> is the key
// the author wrote the `$import:` under — which is the coordinate the subject
// carries, before anything resolves what the reference stands for. The field names
// are the Recipe's own spec-root keys, fixed by the authoring surface and free of
// the locator dialect's separator, so the locator is exact and a rule over this
// kind owes no captioned stand-in for a position it could not reach.
//
// The node contributes no segment, on the reading every node-rooted kind whose
// locator names a Recipe carries: the fault is in the Recipe's text rather than in
// any one node that binds it, so a node key spliced onto a Recipe-rooted locator
// would point an author at an instance when the edit is in the entry every
// instance shares.
//
// The axis is what the author WROTE and not what the reference resolved to, which
// is the whole reason it stands beside [RunOnNodeTemplateFields] rather than being
// reached through it. An imported field's content exists only once the import has
// succeeded, so a rule about the import would be invoked no times for a field whose
// import failed — which is the one outcome indistinguishable from a rule that ran
// and approved.
func RunOnNodeRecipeImportFields[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	fields RecipeImportFieldEnumerator,
	view V,
	check Check[V, NodeRecipeImportFieldSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeRecipeImportFieldSubject {
		declared := fields.RecipeImportFields(node.ID)
		out := make([]NodeRecipeImportFieldSubject, 0, len(declared))
		for _, field := range declared {
			out = append(out, newNodeRecipeImportFieldSubject(
				field.SourceFile, nodeRecipeImportFieldCoordinates{node: node.ID, field: field.Value},
				documentSpecSegments(field.Value),
			))
		}
		return out
	})
}

// RunOnNodeRecipeBoundaryBlocks invokes check once per boundary block each node's
// own Recipe has a position for, in node order.
//
// The locator is .spec.boundary in the Recipe's own file, where the key is the
// coordinate the subject carries. It is the authoring surface's own spec-root key
// and free of the locator dialect's separator, so the locator is exact. The node
// contributes no segment, on the reading every node-rooted kind whose locator names
// a Recipe carries: the fault is in the Recipe's text rather than in any one node
// that binds it, so a node key spliced onto the locator would point an author at an
// instance when the edit is in the block every instance shares.
func RunOnNodeRecipeBoundaryBlocks[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	blocks RecipeBoundaryBlockEnumerator,
	view V,
	check Check[V, NodeRecipeBoundaryBlockSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeRecipeBoundaryBlockSubject {
		declared := blocks.RecipeBoundaryBlocks(node.ID)
		out := make([]NodeRecipeBoundaryBlockSubject, 0, len(declared))
		for _, block := range declared {
			out = append(out, newNodeRecipeBoundaryBlockSubject(
				block.SourceFile, nodeRecipeBoundaryBlockCoordinates{node: node.ID, block: block.Value},
				documentSpecSegments(block.Value),
			))
		}
		return out
	})
}

// RunOnNodeArtifacts invokes check once per artifact each node projects, in node
// order and then artifact order.
//
// The locator is .spec.artifacts.<name> in the Recipe's own file, where <name>
// is the output name the entry resolves to — the same value the subject carries
// as its artifact coordinate. An entry written inline and one supplied by an
// imported file each resolve to their own authored key, so for those forms the
// two are one value; one supplied by a library bundle resolves to a name per file
// the bundle holds, each nested under that key.
//
// An output name is a filename, so on this axis the name ordinarily carries the
// dialect's separator — and it carries it as ONE authored key, which the dialect
// cannot address. The locator then names the artifacts block and stops, and the
// finding makes up for it: it names the artifact, because the block says where to
// look and only the detail can say which artifact inside it, since the position
// is a path and a filename is a name. It names it CAPTIONED, because a filename
// standing bare beside another quoted value is not something a reader can tell
// apart from it — see [DetailValue] for which of a rule's values carries a
// caption.
//
// The framework names the artifact, captioned by this kind, wherever the locator
// gave it up and the rule did not name it itself — see [provenance.naming]. What
// a rule's registered wording already names is the rule's own, so which of its
// values still needs saying is too.
func RunOnNodeArtifacts[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	artifacts ArtifactEnumerator,
	view V,
	check Check[V, NodeArtifactSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeArtifactSubject {
		entries := artifacts.Artifacts(node.ID)
		out := make([]NodeArtifactSubject, 0, len(entries))
		for _, entry := range entries {
			out = append(out, newNodeArtifactSubject(
				entry.SourceFile, nodeArtifactCoordinates{node: node.ID, artifact: entry.Value},
				documentSpecSegments(authoredKeyArtifacts, entry.Value),
			))
		}
		return out
	})
}

// RunOnNodeAttachmentArtifacts invokes check once per artifact the FeatureRecipe
// each attachment binds on a node projects, in node order, then attachment order,
// then artifact order.
//
// The locator is .spec.artifacts.<name> in the FeatureRecipe's own file, which is
// a different document from the Aggregate the attachment was written in — so the
// file comes from the enumerated entry and not from the node, exactly as it does
// for the coordinates a node's Recipe authors.
//
// The name is the output name the entry resolves to, so on this axis it ordinarily
// carries the locator dialect's separator, and it carries it as ONE authored key
// the dialect cannot address. The locator then names the artifacts block and stops
// — the same constraint [RunOnNodeArtifacts] carries and for the same reason, and
// this kind inherits it rather than reaching for a deeper path. So a finding over
// this kind is completed as one over the node's own artifacts is: it names the
// artifact, captioned, because the block says where to look and only the detail
// can say which artifact inside it, and the framework names it where the rule did
// not.
//
// The attachment reaches the subject as a coordinate without reaching the locator,
// and that is not an inconsistency: the locator names the document the author
// edits to change the entry, while the coordinate is what tells this artifacts
// block from the node's own and from another attachment's when a fact is keyed.
func RunOnNodeAttachmentArtifacts[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	attachments AttachmentEnumerator,
	artifacts AttachmentArtifactEnumerator,
	view V,
	check Check[V, NodeAttachmentArtifactSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeAttachmentArtifactSubject {
		var out []NodeAttachmentArtifactSubject
		for _, attachment := range attachments.Attachments(node.ID) {
			for _, entry := range artifacts.AttachmentArtifacts(node.ID, attachment) {
				out = append(out, newNodeAttachmentArtifactSubject(
					entry.SourceFile,
					nodeAttachmentArtifactCoordinates{
						node:       node.ID,
						attachment: attachment,
						artifact:   entry.Value,
					},
					documentSpecSegments(authoredKeyArtifacts, entry.Value),
				))
			}
		}
		return out
	})
}

// RunOnBoundaryAttachmentArtifacts invokes check once per artifact the
// FeatureRecipe each boundary-scope attachment binds projects, in boundary order,
// then attachment order, then artifact order.
//
// The locator is .spec.artifacts.<name> in the FeatureRecipe's own file, on the
// same reasoning as the node-carried attachment's artifacts: the entry is authored
// in the FeatureRecipe, which is the document an author edits to change it, and
// that document is neither the Release the attachment was declared in nor any
// component's Recipe.
//
// So the boundary contributes no locator segment here, and that is the point
// rather than an omission — the reading [RunOnBoundaryAttachmentPipelineSteps]
// states for the other boundary-rooted kind whose locator names a FeatureRecipe: a
// boundary key spliced onto a FeatureRecipe-rooted locator would name a path that
// document does not have. The boundary remains a coordinate, because that is what
// tells this artifacts block from another boundary's when a fact is keyed.
//
// The name is the output name the entry resolves to, so the locator names the
// artifacts block and stops, exactly as it does on the two node-rooted artifact
// kinds. A finding over this kind therefore names the artifact, captioned, for
// the reason set out at [RunOnNodeArtifacts], and the framework names it where the
// rule did not.
func RunOnBoundaryAttachmentArtifacts[V View](
	cancelled Cancellation,
	boundaries BoundaryEnumerator,
	attachments BoundaryAttachmentEnumerator,
	artifacts BoundaryAttachmentArtifactEnumerator,
	view V,
	check Check[V, BoundaryAttachmentArtifactSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, boundaries.Boundaries(), view, check.Run,
		func(boundary AuthoredCoordinate) []BoundaryAttachmentArtifactSubject {
			var out []BoundaryAttachmentArtifactSubject
			for _, attachment := range attachments.BoundaryAttachments(boundary.Value) {
				for _, entry := range artifacts.BoundaryAttachmentArtifacts(boundary.Value, attachment) {
					out = append(out, newBoundaryAttachmentArtifactSubject(
						entry.SourceFile,
						boundaryAttachmentArtifactCoordinates{
							boundary:   boundary.Value,
							attachment: attachment,
							artifact:   entry.Value,
						},
						documentSpecSegments(authoredKeyArtifacts, entry.Value),
					))
				}
			}
			return out
		})
}

// RunOnNodeEmittedPaths invokes check once per output name one node's own render
// emitted, in node order and then name order.
//
// The locator is .spec.components.<name>, the component instance itself, spelled
// level by level for a component reached through a subsystem — the same site the
// node kind's own subjects carry, and for the same reason: a component instance
// is what an author wrote and what a reader is sent to.
//
// The emitted name contributes no segment, and that is the point rather than an
// omission. A name is output: it is produced by whichever of the node's blocks
// emitted it, and no document holds it as a key — so a segment naming it would
// spell a path the file does not contain. It remains a coordinate, because that
// is what tells one of a node's emissions from another when a fact is keyed.
//
// The locator therefore stops one level short of the block that emitted the file,
// and a rule over this kind makes that up in its detail: it names the emitted
// name, CAPTIONED, because a filename standing bare beside another quoted value
// is not something a reader can tell apart from it — see [DetailValue] for which
// of a rule's values carries a caption. Naming the block is a rule's own job too,
// and it reads that from the fact rather than from the subject: the subject knows
// which file, and only the origin set knows which blocks put it there.
func RunOnNodeEmittedPaths[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	paths NodeEmittedPathEnumerator,
	view V,
	check Check[V, NodePathSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodePathSubject {
		segments := componentAuthoredSegments(
			node.AuthoredName, node.SubsystemPath, node.SynthesizedSubsystem,
		)
		names := paths.NodeEmittedPaths(node.ID)
		out := make([]NodePathSubject, 0, len(names))
		for _, name := range names {
			out = append(out, newNodePathSubject(
				node.SourceFile,
				nodePathCoordinates{node: node.ID, path: name},
				segments,
			))
		}
		return out
	})
}

// RunOnNodeAttachmentEmittedPaths invokes check once per output name the render each
// attachment carries on a node emitted, in node order, then attachment order, then
// name order.
//
// The locator names the FeatureRecipe's own file and stops at its spec, which is the
// document an author edits to rename one of the colliding blocks. It is neither the
// Aggregate the attachment was written in nor the node's own Recipe, on the reading
// [RunOnNodeAttachmentArtifacts] states: the file comes from the enumerated entry
// rather than from the node.
//
// The emitted name contributes no segment, for the reason [RunOnNodeEmittedPaths]
// gives: a name is output, produced by whichever block emitted it, and no document
// holds it as a key — so a segment naming it would spell a path the file does not
// contain. It remains a coordinate, because that is what tells one of a render's
// emissions from another when a fact is keyed.
//
// The attachment likewise reaches the subject as a coordinate without reaching the
// locator, which is not an inconsistency: the locator names the document to edit,
// while the coordinate is what tells this render's emission from the host node's own
// and from another attachment's on the same node.
//
// So a rule over this kind owes the emitted name in its detail, CAPTIONED, exactly
// as the node-rooted form does — see [DetailValue] for which of a rule's values
// carries a caption — and it names the blocks from the fact rather than from the
// subject, because the subject knows which file and only the origin set knows which
// blocks put it there.
func RunOnNodeAttachmentEmittedPaths[V View](
	cancelled Cancellation,
	nodes NodeEnumerator,
	attachments AttachmentEnumerator,
	paths NodeAttachmentEmittedPathEnumerator,
	view V,
	check Check[V, NodeAttachmentPathSubject],
) ([]Objection, error) {
	return runOverNodes(cancelled, nodes, view, check.Run, func(node NodeInstance) []NodeAttachmentPathSubject {
		var out []NodeAttachmentPathSubject
		for _, attachment := range attachments.Attachments(node.ID) {
			for _, entry := range paths.NodeAttachmentEmittedPaths(node.ID, attachment) {
				out = append(out, newNodeAttachmentPathSubject(
					entry.SourceFile,
					nodeAttachmentPathCoordinates{node: node.ID, attachment: attachment, path: entry.Value},
					nil,
				))
			}
		}
		return out
	})
}

// RunOnBoundaryAttachmentEmittedPaths invokes check once per output name the render
// each boundary-scope attachment carries emitted, in boundary order, then attachment
// order, then name order.
//
// The locator names the FeatureRecipe's own file, which is the document an author
// edits to rename one of the colliding blocks, and the boundary contributes no
// segment — the reading [RunOnBoundaryAttachmentArtifacts] states for the other
// boundary-rooted kind whose locator names a FeatureRecipe: a boundary key spliced
// onto a FeatureRecipe-rooted locator would name a path that document does not have.
// The boundary remains a coordinate, because that is what tells this render's
// emission from another boundary's when a fact is keyed.
//
// The emitted name contributes no segment either, for the reason every emitted axis
// gives: a name is output and no document holds it as a key. So a rule over this
// kind owes the emitted name in its detail, captioned, and reads the blocks from the
// fact rather than from the subject.
func RunOnBoundaryAttachmentEmittedPaths[V View](
	cancelled Cancellation,
	boundaries BoundaryEnumerator,
	attachments BoundaryAttachmentEnumerator,
	paths BoundaryAttachmentEmittedPathEnumerator,
	view V,
	check Check[V, BoundaryAttachmentPathSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, boundaries.Boundaries(), view, check.Run,
		func(boundary AuthoredCoordinate) []BoundaryAttachmentPathSubject {
			var out []BoundaryAttachmentPathSubject
			for _, attachment := range attachments.BoundaryAttachments(boundary.Value) {
				for _, entry := range paths.BoundaryAttachmentEmittedPaths(boundary.Value, attachment) {
					out = append(out, newBoundaryAttachmentPathSubject(
						entry.SourceFile,
						boundaryAttachmentPathCoordinates{
							boundary:   boundary.Value,
							attachment: attachment,
							path:       entry.Value,
						},
						nil,
					))
				}
			}
			return out
		})
}

// RunOnAssemblyPathProviders invokes check once per assembly group — one
// provider's contribution at one evaluated assembly path — in assembly-path
// order and then provider order.
//
// The locator is empty and the source file is the Release document. An
// assembly path is evaluated output and a provider is selected rather than
// written, so neither is a key any document holds and neither contributes a
// segment; naming one would name a path the file does not contain. Both are
// still coordinates the subject carries, which is what lets a rule name the group
// it objects about in its detail. A rule that has to send an operator somewhere
// editable reads the boundaries that fed the group as a fact and names those.
func RunOnAssemblyPathProviders[V View](
	cancelled Cancellation,
	paths AssemblyPathEnumerator,
	providers AssemblyGroupProviderEnumerator,
	view V,
	check Check[V, AssemblyPathProviderSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, paths.AssemblyPaths(), view, check.Run,
		func(path AuthoredCoordinate) []AssemblyPathProviderSubject {
			names := providers.AssemblyGroupProviders(path.Value)
			out := make([]AssemblyPathProviderSubject, 0, len(names))
			for _, provider := range names {
				out = append(out, newAssemblyPathProviderSubject(
					path.SourceFile,
					assemblyPathProviderCoordinates{assemblyPath: path.Value, provider: provider},
				))
			}
			return out
		})
}

// RunOnBoundaryAttachments invokes check once per Feature attachment declared on
// a boundary itself, in boundary order and then attachment order.
//
// The locator is .spec.boundaries.<boundary>.features.<attachment>, with the
// container's key repeated for each level of a nested boundary, which is the site
// the operator wrote. It deliberately names the attachment rather than the
// components the attachment reaches: those are the many places it takes effect,
// and only one of them is a place anyone can edit.
func RunOnBoundaryAttachments[V View](
	cancelled Cancellation,
	boundaries BoundaryEnumerator,
	attachments BoundaryAttachmentEnumerator,
	view V,
	check Check[V, BoundaryAttachmentSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, boundaries.Boundaries(), view, check.Run,
		func(boundary AuthoredCoordinate) []BoundaryAttachmentSubject {
			names := attachments.BoundaryAttachments(boundary.Value)
			out := make([]BoundaryAttachmentSubject, 0, len(names))
			for _, attachment := range names {
				out = append(out, newBoundaryAttachmentSubject(
					boundary.SourceFile,
					boundaryAttachmentCoordinates{boundary: boundary.Value, attachment: attachment},
					nestedScopeSegments(
						boundaryNesting, boundary.Value, authoredKeyFeatures, attachment,
					),
				))
			}
			return out
		})
}

// RunOnModules invokes check once per sub-module the composition brought in, in
// the order modules returns them.
//
// The locator is .spec.aggregates.<name> in the document that DECLARES the
// module, under the LOCAL name written there — the last segment of the dotted
// prefix, because a nested module is an entry in its importing module's own
// document and that document spells it with the one name it has inside that
// scope. Spelling it with the dotted prefix would name a key no file contains.
//
// It is not the nested-scope shape the two authoring documents' own scopes take,
// and the difference is the reason it does not go through that helper: a
// subsystem and a boundary nest INSIDE one document, so every level of the path
// is a key in that one file, while a module's levels are spread across one
// document per level. Repeating the container key here would name
// .spec.aggregates.data.aggregates.inner in a file that contains only the inner
// half.
func RunOnModules[V View](
	cancelled Cancellation,
	modules ModuleEnumerator,
	view V,
	check Check[V, ModuleSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, modules.Modules(), view, check.Run,
		func(module AuthoredCoordinate) []ModuleSubject {
			return []ModuleSubject{newModuleSubject(
				module.SourceFile, moduleCoordinates{modulePath: module.Value},
				moduleAuthoredSegments(module.Value),
			)}
		})
}

// RunOnBoundaryComponentReferences invokes check once per component entry the
// Release's boundaries declare, in the order the enumerator returns them.
//
// The axis is flat rather than nested under the boundary set, for the reason
// [BoundaryComponentReferenceEnumerator] states: the id is the entry's identity,
// so the boundary positions the finding and keys nothing.
//
// The locator is assembled through the shared authored-site rule rather than a
// spelling of its own, and the two shapes it covers are exactly the two axes a
// boundary names components on. An entry the boundary named directly carries its
// component key on the site, so the site alone names it — .spec.components.<name>
// for an entry in the boundary the compiler synthesized, and the boundary level by
// level under its own key then the component for every other. An entry a routing
// entry declared names no component of the boundary at all, so the site names the
// boundary and the entry's own routing keys follow it.
//
// A rule over this kind owes the id in its detail whichever shape it was invoked
// for. On the direct axis the id the author typed carries the locator dialect's
// separator whenever a sub-module contributed the component, so the locator names
// the component block and stops — the division [RunOnAssemblyPathProviders] draws
// for a value legitimate as a coordinate and refused as a segment. On the routed
// axis the locator reaches the local name, which is not the id the entry
// addresses, so the detail is the only place the id appears.
func RunOnBoundaryComponentReferences[V View](
	cancelled Cancellation,
	references BoundaryComponentReferenceEnumerator,
	view V,
	check Check[V, BoundaryComponentReferenceSubject],
) ([]Objection, error) {
	var out []Objection
	for _, reference := range references.BoundaryComponentReferences() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		out = append(out, check.Run(view, newBoundaryComponentReferenceSubject(
			reference.SourceFile, boundaryComponentReferenceCoordinates{reference: reference.ID},
			authoredSiteSegments(boundaryNesting, reference.Site, reference.RoutedKeys...),
		))...)
	}
	return out, nil
}

// moduleAuthoredSegments returns the segments naming where a sub-module was
// declared: the `aggregates` entry in its importing document, under the local
// name that document wrote.
//
// An empty path yields no segments, the mechanical form of not inventing a
// locator: a module with no path is one this rule cannot name, and an empty
// locator routes a consumer to file-level positioning rather than to a key that
// is not there.
func moduleAuthoredSegments(modulePath string) []string {
	if modulePath == "" {
		return nil
	}
	levels := strings.Split(modulePath, moduleNesting.separator)
	return documentSpecSegments(moduleNesting.containerKey, levels[len(levels)-1])
}

// RunOnSubsystemAttachments invokes check once per Feature attachment declared on
// a subsystem itself, in subsystem order and then attachment order.
//
// The locator is .spec.subsystems.<subsystem>.features.<attachment>, with the
// container's key repeated for each level of a nested scope, which is the site the
// author wrote. It deliberately names the attachment rather than the components
// the attachment reaches: those are the many places it takes effect, and only one
// of them is a place anyone can edit. Keying it after that projection would drop
// the scope from the locator and would ask nothing at all of a scope holding no
// components.
//
// Unlike a component instance, a scope reached here always has an expressible
// authored site, so this traversal carries no counterpart to the component
// locator's synthesized-container rule. Normalization synthesizes a scope to hold
// an Aggregate's top-level components and gives it no attachment surface of its
// own, and the authoring surface declares attachments on a component or on a scope
// and nowhere else — so every attachment this traversal reaches was written inside
// a scope the author named.
func RunOnSubsystemAttachments[V View](
	cancelled Cancellation,
	subsystems SubsystemEnumerator,
	attachments SubsystemAttachmentEnumerator,
	view V,
	check Check[V, SubsystemAttachmentSubject],
) ([]Objection, error) {
	return runOverAuthoredScopes(cancelled, subsystems.Subsystems(), view, check.Run,
		func(subsystem AuthoredCoordinate) []SubsystemAttachmentSubject {
			names := attachments.SubsystemAttachments(subsystem.Value)
			out := make([]SubsystemAttachmentSubject, 0, len(names))
			for _, attachment := range names {
				out = append(out, newSubsystemAttachmentSubject(
					subsystem.SourceFile,
					subsystemAttachmentCoordinates{subsystem: subsystem.Value, attachment: attachment},
					nestedScopeSegments(
						subsystemNesting, subsystem.Value, authoredKeyFeatures, attachment,
					),
				))
			}
			return out
		})
}

// RunOnAuthoredAnnotations invokes check once per annotation entry an author
// wrote, in the order the enumerator returns them.
//
// The set is walked flat rather than per document or per scope, because the
// derived kind carries one coordinate whose identity is the whole of the
// document, the site and the entry's keys: one order over the whole set,
// promised by one enumerator. Walking it per scope would need one walk per
// document and would leave an entry written at a document's top level outside
// both, since that shape sits in a scope the compiler synthesized and the scope
// axes exclude.
//
// The locator is the site the author wrote, then the annotation block, then the
// key: .spec.boundaries.<a>.boundaries.<b>.components.<c>.annotations.<key> for
// an entry on a component of a nested Release scope, and
// .spec.subsystems.<s>.annotations.<key> for one written on an Aggregate scope
// itself. The container's key is repeated for each level of a nested scope,
// because that is how both documents spell one, and a scope-wide entry names the
// scope and stops — there is no component to name, and naming one would point at
// an edit that would not fix the finding. It is assembled through the shared
// authored-site rule rather than a spelling of its own, so an entry written
// inside a Release's routing entry names the keys that entry spells, exactly
// as a rule over the routed component itself does.
//
// The subkey contributes no segment. It is a dotted route into the Feature the
// binding targets rather than a key of the document the locator names, and it may
// be one authored key carrying the dialect's own separator — so a locator built
// from it would name a path no file contains. It reaches the check as the
// subject's own coordinate instead, which is the division [authoredLocator] draws
// for every value that is legitimate as a coordinate and refused as a segment.
//
// An entry whose document this rule cannot name gets no segments, which is the
// mechanical form of not inventing a locator: the scope nesting is selected by
// the document, and a document outside the closed pair selects none.
func RunOnAuthoredAnnotations[V View](
	cancelled Cancellation,
	annotations AuthoredAnnotationEnumerator,
	view V,
	check Check[V, AuthoredAnnotationSubject],
) ([]Objection, error) {
	var out []Objection
	for _, entry := range annotations.AuthoredAnnotations() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		subject := newAuthoredAnnotationSubject(
			entry.SourceFile,
			authoredAnnotationCoordinates{
				document:  entry.Document,
				scope:     entry.Site.ScopePath,
				component: entry.Component,
				key:       entry.Key,
				subkey:    entry.Subkey,
			},
			annotationEntrySegments(entry.Document, entry.Site, entry.RoutedKeys, entry.Key),
		)
		out = append(out, check.Run(view, subject)...)
	}
	return out, nil
}

// RunOnBoundaryPlacements invokes check once per thing a Release's boundaries
// place, in the order the enumerator returns them.
//
// The set is walked flat rather than per boundary, because the derived kind
// carries one coordinate whose identity is the whole of the document, the
// boundary, the reference and the axis: one order over the whole set, promised by
// one enumerator. Walking it per boundary would leave every placement of a
// Release written without named boundaries outside the walk, since that shape
// sits in a boundary the compiler synthesized and the boundary axis excludes.
//
// The locator is the site the entry was written at, then whatever routing keys
// reach it: .spec.boundaries.<a>.boundaries.<b>.components.<c> for a component a
// nested boundary names directly, .spec.components.<c> for one in the boundary
// normalization synthesized, .spec.boundaries.<a>.aggregates.<m>.components.<local>
// for a component named inside a routing entry, and .spec.boundaries.<a>.aggregates.<m>
// for the routing entry itself. The container's key is repeated for each level of
// a nested boundary, because that is how the document spells one — joining the
// boundary path in as a single segment would name a key no file contains. It is
// assembled through the shared authored-site rule rather than a spelling of its
// own, so a routed placement names the keys its routing entry spells, exactly as
// a rule over the routed component itself does.
//
// A component the boundary names directly carries the id it holds once the
// composition is flattened as its own authoring key, and that id carries the
// locator dialect's separator whenever a sub-module contributed the component —
// so the locator names the component block and stops, and the id reaches the
// author as the value the rule raises. That is the division [authoredLocator]
// draws for a value legitimate as a coordinate and refused as a segment, and it
// is the standing trade rather than this rule's loss.
//
// A placement whose document this rule cannot name gets no segments, which is the
// mechanical form of not inventing a locator: the scope nesting is selected by the
// document, and a document outside the closed pair selects none.
func RunOnBoundaryPlacements[V View](
	cancelled Cancellation,
	placements BoundaryPlacementEnumerator,
	view V,
	check Check[V, BoundaryPlacementSubject],
) ([]Objection, error) {
	var out []Objection
	for _, entry := range placements.BoundaryPlacements() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		var segments []string
		if nesting, named := originNesting(entry.Placement.Document); named {
			segments = authoredSiteSegments(nesting, entry.Site, entry.RoutedKeys...)
		}
		out = append(out, check.Run(view, newBoundaryPlacementSubject(
			entry.SourceFile,
			boundaryPlacementCoordinates{
				document:  entry.Placement.Document,
				boundary:  entry.Placement.BoundaryPath,
				reference: entry.Placement.Reference,
				axis:      entry.Placement.Axis,
			},
			segments,
		))...)
	}
	return out, nil
}

// RunOnReleaseEdgeConfigurations invokes check once per entry the Release's
// per-edge `uses` surface writes, in the order the enumerator returns them.
//
// The set is walked flat rather than per node, because an entry may name a
// consuming component the composition does not hold: a walk rooted at the node
// set would drop exactly the entries a rule over this axis has to be invoked for,
// and its silence on them would read as a Release that wrote nothing there.
//
// The locator is the boundary the entry sits in, then the keys reaching the
// consuming component's own block, then the `uses` container, the socket and the
// alias: .spec.boundaries.<a>.components.<c>.uses.<socket>.<alias> for a
// component a boundary names directly,
// .spec.boundaries.<a>.aggregates.<m>.components.<local>.uses.<socket>.<alias>
// for one named inside a routing entry, and .spec.components.<c>.uses.<socket>.<alias>
// for an entry in the boundary normalization synthesized. The container's key is
// repeated for each level of a nested boundary, because that is how the document
// spells one. It is assembled through the shared authored-site rule rather than a
// spelling of its own, so an entry on a routed component names the keys its
// routing entry spells, exactly as a rule over that component itself does.
//
// A component the boundary names directly carries the id it holds once the
// composition is flattened as its own authoring key, and that id carries the
// locator dialect's separator whenever a sub-module contributed the component —
// so the locator names the component block and stops there, and the id reaches
// the author as the value the rule raises. That is the division [authoredLocator]
// draws for a value legitimate as a coordinate and refused as a segment, and it
// is the standing trade rather than this rule's loss.
//
// An entry whose document this rule cannot name gets no segments, which is the
// mechanical form of not inventing a locator: the scope nesting is selected by
// the document, and a document outside the closed pair selects none.
func RunOnReleaseEdgeConfigurations[V View](
	cancelled Cancellation,
	configurations ReleaseEdgeConfigurationEnumerator,
	view V,
	check Check[V, ReleaseEdgeConfigurationSubject],
) ([]Objection, error) {
	var out []Objection
	for _, entry := range configurations.ReleaseEdgeConfigurations() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		out = append(out, check.Run(view, newReleaseEdgeConfigurationSubject(
			entry.SourceFile,
			releaseEdgeConfigurationCoordinates{
				document: entry.Configuration.Document,
				boundary: entry.Configuration.BoundaryPath,
				node:     entry.Configuration.Node,
				socket:   entry.Configuration.Socket,
				alias:    entry.Configuration.Alias,
			},
			releaseEdgeConfigurationSegments(entry),
		))...)
	}
	return out, nil
}

// RunOnInjectDeliveries invokes check once per delivery mechanism of every
// injection block the enumerator returns, in the order it returns them.
//
// The set is walked flat rather than per node, because a block is written on more
// than a component: a walk rooted at the node set would reach a component's own
// block and none of the others, and its silence on them would read as documents
// that wrote nothing there.
//
// The locator is the block's site on its document's nesting axis, then the keys
// reaching the block, then the `inject` key and the mechanism:
// .spec.components.<c>.inject.<mechanism> for a component's own block,
// .spec.components.<c>.uses.<socket>.<alias>.inject.<mechanism> for a
// connection's, .spec.subsystems.<s>.features.<a>.inject.<mechanism> for a
// scope-wide attachment's, and
// .spec.boundaries.<b>.aggregates.<m>.components.<local>.features.<a>.uses.<socket>.<alias>.inject.<mechanism>
// for a connection a Release attachment draws on a component a routing entry
// names. It is assembled through the shared authored-site rule rather than a
// spelling of its own, so a block and the component or scope holding it are named
// by one rule.
//
// A delivery whose document this rule cannot name gets no segments, which is the
// mechanical form of not inventing a locator: the scope nesting is selected by the
// document, and a document outside the closed pair selects none.
func RunOnInjectDeliveries[V View](
	cancelled Cancellation,
	deliveries InjectDeliveryEnumerator,
	view V,
	check Check[V, InjectDeliverySubject],
) ([]Objection, error) {
	var out []Objection
	for _, delivery := range deliveries.InjectDeliveries() {
		if err := cancelled.err(); err != nil {
			return nil, err
		}
		var segments []string
		if nesting, named := originNesting(delivery.Document); named {
			keys := make([]string, 0, len(delivery.ComponentKeys)+7)
			keys = append(keys, delivery.ComponentKeys...)
			if delivery.Attachment != "" {
				keys = append(keys, authoredKeyFeatures, delivery.Attachment)
			}
			if delivery.Socket != "" {
				keys = append(keys, authoredKeyUses, delivery.Socket, delivery.Alias)
			}
			keys = append(keys, authoredKeyInject, delivery.Mechanism)
			segments = authoredSiteSegments(nesting, delivery.Site, keys...)
		}
		out = append(out, check.Run(view, newInjectDeliverySubject(
			delivery.SourceFile,
			injectDeliveryCoordinates{
				document:  delivery.Document,
				block:     delivery.Block,
				mechanism: delivery.Mechanism,
			},
			segments,
		))...)
	}
	return out, nil
}

// releaseEdgeConfigurationSegments returns the segments naming where one entry of
// the Release's per-edge `uses` surface was written, with tail appended inside
// the entry: the boundary it sits in, the keys reaching the consuming component's
// own block, the `uses` container, the socket and the alias.
//
// It is the one spelling of that site, shared by the traversal invoking a rule
// once per entry and by the locator naming an element written inside an entry,
// so a finding about the entry and a finding about an attachment it carries
// cannot come to name two different entries.
//
// An entry whose document this rule cannot name yields no segments, which is the
// mechanical form of not inventing a locator.
func releaseEdgeConfigurationSegments(entry ReleaseEdgeConfigurationInstance, tail ...string) []string {
	return connectionEntrySegments(entry.Configuration.Document, entry.Site, entry.ComponentKeys,
		entry.Configuration.Socket, entry.Configuration.Alias, tail)
}

// connectionEntrySegments returns the segments naming one connection entry in
// the document it was written in, with tail appended inside the entry: the scope
// and component the entry's site names, the keys reaching the component's own
// block from there, the `uses` container, the socket and the alias.
//
// It is the one spelling of a connection entry's site whichever document holds
// it, shared by the traversal over the Release's per-edge entries and by the site
// of an attachment a connection carries, so a finding about an entry and a
// finding about an attachment it carries cannot come to name two different
// entries. A document this rule cannot name yields no segments, which is the
// mechanical form of not inventing a locator.
func connectionEntrySegments(
	document string,
	site AuthoredSite,
	componentKeys []string,
	socket, alias string,
	tail []string,
) []string {
	nesting, named := originNesting(document)
	if !named {
		return nil
	}
	keys := make([]string, 0, len(componentKeys)+3+len(tail))
	keys = append(keys, componentKeys...)
	keys = append(keys, authoredKeyUses, socket, alias)
	keys = append(keys, tail...)
	return authoredSiteSegments(nesting, site, keys...)
}

// ConnectionAttachmentContainerSegments returns the segments naming the container
// a connection entry's attachments are written in: the entry's own site, then the
// `features` block. The site's slot is not read — the container is the same for
// every slot the entry fills.
//
// It is exported for the reason [AttachmentContainerSegments] is: naming an
// existing attachment on a connection and naming where a new one goes are the same
// question about the same key, asked from two directions, and a surface answering
// the second has to produce what a locator over the first produces. So the
// attachment's own segments below are this container with the slot appended, and
// the two cannot come to name different entries.
//
// A site whose document this rule cannot name yields no segments, which is the
// mechanical form of not inventing a locator.
func ConnectionAttachmentContainerSegments(site AttachmentSite) []string {
	return connectionEntrySegments(site.Document, site.Site, site.ComponentKeys,
		site.Socket, site.Alias, []string{authoredKeyFeatures})
}

// ConnectionEntrySegments returns the segments naming the connection entry a site
// sits in: the entry's own key, with nothing inside it. The site's attachment
// name is not read.
//
// It is exported for the reason [ConnectionAttachmentContainerSegments] is, asked
// from the other side: naming the entry a position in a document falls inside and
// naming the container an attachment on that entry goes in are one question about
// one entry, so the two are spelled by one rule and the container is this entry
// with its attachment key appended — a position answered as being on an entry
// cannot come to name an entry whose container is somewhere else.
//
// A site whose document this rule cannot name yields no segments, which is the
// mechanical form of not inventing a locator.
func ConnectionEntrySegments(site AttachmentSite) []string {
	return connectionEntrySegments(site.Document, site.Site, site.ComponentKeys, site.Socket, site.Alias, nil)
}

// attachmentSiteSegments returns the segments naming one attachment at the block
// its site records, followed by tail inside the attachment's own entry.
//
// One rule for both block shapes, because the attachment's entry is the block's
// attachment container with the attachment's key appended whichever block it is:
// a connection entry's container is the one [ConnectionAttachmentContainerSegments]
// names, and a component's or a scope's own block is the site on its document's
// nesting axis, the routing keys reaching the component where there are any, and
// the container key. So a finding about the attachment, one about a socket it
// wires, and one about the slot it fills cannot come to name three blocks.
//
// An annotation site is the third shape and holds no block: it names the
// annotation entry and nothing beneath it, by [annotationEntrySegments], so tail
// is not appended to it.
//
// A site whose document this rule cannot name yields no segments, which is the
// mechanical form of not inventing a locator: the nesting is selected by the
// document, and a document outside the closed pair selects none.
func attachmentSiteSegments(site AttachmentSite, tail ...string) []string {
	if site.OnAnnotation() {
		return annotationEntrySegments(site.Document, site.Site, site.ComponentKeys, site.Annotation)
	}
	var container []string
	if site.OnConnection() {
		container = ConnectionAttachmentContainerSegments(site)
	} else if nesting, named := originNesting(site.Document); named {
		keys := make([]string, 0, len(site.ComponentKeys)+1)
		keys = append(keys, site.ComponentKeys...)
		keys = append(keys, authoredKeyFeatures)
		container = authoredSiteSegments(nesting, site.Site, keys...)
	}
	if len(container) == 0 {
		return nil
	}
	out := make([]string, 0, len(container)+1+len(tail))
	out = append(out, container...)
	out = append(out, site.Name)
	return append(out, tail...)
}

// annotationEntrySegments returns the segments naming one annotation entry: the
// site on its document's nesting axis, the routing keys reaching the component
// where a routing entry declared it, the annotation block, and the key.
//
// It is the one spelling of an annotation entry's position, shared by a rule over
// the entry itself and by every rule over the attachment the entry produced, so
// the two cannot come to name the entry differently. Nothing is named beneath the
// entry for the attachment: an annotation is a value the expansion read, not a
// block holding the attachment, so a socket the attachment wires and a slot it
// fills are positioned at the entry too — the one edit that changes either.
//
// A document this rule cannot name yields no segments, which is the mechanical
// form of not inventing a locator: the scope nesting is selected by the document,
// and a document outside the closed pair selects none.
func annotationEntrySegments(document string, site AuthoredSite, routedKeys []string, key string) []string {
	nesting, named := originNesting(document)
	if !named {
		return nil
	}
	tail := make([]string, 0, len(routedKeys)+2)
	tail = append(tail, routedKeys...)
	tail = append(tail, authoredKeyAnnotations, key)
	return authoredSiteSegments(nesting, site, tail...)
}

// Locator returns the locator naming the attachment the site describes, through
// the same assembly a rule over the attachment is positioned by.
//
// It is exported for the finding about an attachment that is not raised by a
// rule — the conformance of the attachment's merged configuration, measured once
// the attachment cascade has folded — so that finding and every rule's finding
// about the same attachment name one entry rather than two spellings of it.
func (s AttachmentSite) Locator() string {
	return authoredLocator(attachmentSiteSegments(s)...)
}

// SocketLocator returns the locator of the entry one socket has in the
// attachment's own dependency block: the attachment's site, then .uses.<socket>
// — the locator [RunOnNodeAttachmentSockets] positions a rule over that socket
// at, through the same assembly.
//
// It is exported for a finding about such a socket that is not raised by a rule,
// so that finding and a rule's finding about the same socket name one entry.
// Where a key on the way holds the dialect's separator — a Release entry keyed by
// the qualified identifier a composition gave its component — the locator names
// the container that key sits in and stops, for the reason [authoredLocator]
// states, and the finding names the attachment and the socket in its detail.
func (s AttachmentSite) SocketLocator(socket string) string {
	return authoredLocator(attachmentSiteSegments(s, authoredKeyUses, socket)...)
}

// Locator returns the locator of the per-edge entry the instance describes —
// the one a rule over that entry is positioned at — through the same assembly,
// for a finding about the entry that is not raised by a rule.
//
// An entry whose component is keyed by a qualified identifier stops at the
// components block, for the reason [authoredLocator] states; the finding names
// the component, the socket and the alias in its detail.
func (i ReleaseEdgeConfigurationInstance) Locator() string {
	return authoredLocator(releaseEdgeConfigurationSegments(i)...)
}

// ComponentLocator returns the locator of an element written inside a component
// instance's own block, in the document the instance was authored in: the
// component's site by the rule [RunOnNodes] names a node by, then leaf, a dotted
// path inside the block split back into the keys it names exactly as
// [Subject.RaiseAt] splits one. An empty leaf names the block itself.
//
// It is exported for a finding raised outside a rule about what a component's
// block declares — the conformance of a module component's values, say — so the
// finding is positioned by the one locator assembly and names the block a rule
// over the same node would name. It yields the empty locator where the node's own
// block has none, which positions a finding at its file.
func ComponentLocator(node NodeInstance, leaf string) string {
	segments := componentInnerSegments(node)
	if len(segments) == 0 {
		return ""
	}
	if leaf != "" {
		segments = append(segments, strings.Split(leaf, locatorSeparator)...)
	}
	return authoredLocator(segments...)
}

// ConnectionLeafLocator returns the locator of an element written inside one of
// a component's own connection entries, .uses.<socket>.<alias>, followed by
// leaf, split as [ComponentLocator] splits one — the entry the rule over that
// connection is positioned at, through the same assembly. The alias is a key the
// author wrote: an entry carrying anything inside it is written in the long form.
func ConnectionLeafLocator(node NodeInstance, socket, alias, leaf string) string {
	segments := componentInnerSegments(node, authoredKeyUses, socket, alias)
	if len(segments) == 0 {
		return ""
	}
	if leaf != "" {
		segments = append(segments, strings.Split(leaf, locatorSeparator)...)
	}
	return authoredLocator(segments...)
}

// SiteLocator returns the locator of an element written at site in document:
// the site on that document's nesting axis, then keys — each one key the author
// wrote — then leaf, a dotted path inside the element, split back into the keys
// it names exactly as [Subject.RaiseAt] splits one.
//
// It is exported for a finding raised outside a rule about a value written at a
// site — a pillar leaf the operator wrote on a Release entry, say — so its
// position is assembled by the one locator assembly rather than spelled at the
// raise site. A site whose document this rule cannot name, or that names no
// scope and no component, yields the empty locator, which positions a finding
// at its file rather than at a key the file does not hold. A key holding the
// dialect's separator ends the locator at its container, and every segment after
// it — leaf included — is dropped, for the reason [authoredLocator] states.
func SiteLocator(document string, site AuthoredSite, keys []string, leaf string) string {
	nesting, named := originNesting(document)
	if !named {
		return ""
	}
	segments := authoredSiteSegments(nesting, site, keys...)
	if len(segments) == 0 {
		return ""
	}
	if leaf != "" {
		segments = append(segments, strings.Split(leaf, locatorSeparator)...)
	}
	return authoredLocator(segments...)
}
