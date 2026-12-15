// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/diffcapture"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	"github.com/aggrega-ai/aggrega-cli/pkg/compactform"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// featureResult holds the normalized attachments for one node.
type featureResult struct {
	Features     types.OrderedMap[types.IRFeatureEntry]
	FeatureOrder []string // deterministic order following Onion Model

	// leafOwners records what is known about the contribution that currently
	// owns each merged leaf. It is merge-time bookkeeping: the emitted IR
	// carries the winning value and its provenance, never the contest that
	// produced them. Addressed by key only and never iterated, so it has no
	// bearing on output order.
	//
	// Its two halves answer two questions and are held together because they
	// have one lifetime: both are written when a leaf is first taken and
	// rewritten whenever it changes hands, so separate maps would be two
	// copies of one bookkeeping with nothing keeping them in step.
	leafOwners map[scopeKey]leafOwner

	// contributedFills records each fill this node received from a scope
	// broader than the node — with the scope it was authored at — so a rule
	// asked of the merged attachment can still name the edit that produced
	// it. Merge-time bookkeeping like leafScope: none of it is emitted.
	//
	// It exists because the merged entry cannot answer the question. An
	// entry's provenance maps are keyed by values and infra leaves and carry
	// an authoring path only for the annotation-expansion route, so an
	// explicitly authored delivery arriving from a broader scope leaves no
	// trace of where it was written. Recorded in cascade order, which is
	// outer scope before inner, so several offending scopes are reported in
	// the order an author reads their own document.
	contributedFills []contributedFill

	// inheritedUses records each dependency block written for this node on an
	// attachment entry whose type is empty — a Release entry for the node, or a
	// subsystem attachment reaching it — with the block it was written in.
	// Merge-time bookkeeping like contributedFills: none of it is emitted.
	//
	// It exists because the Feature such a block wires is known only once the
	// cascade has folded: the entry carries the type of the attachment of the
	// same name another block declares, and which block that is, and what type
	// it names, is settled by the merge and recorded nowhere before it. For a
	// subsystem attachment the answer is per node: one block reaches every
	// component the subsystem holds, and each may declare the attachment with a
	// different type, or not at all.
	inheritedUses []inheritedUses

	// places records, per attachment instance, every place the cascade took a
	// contribution to it from, in cascade order and without repeats — each with
	// the block it was written in. It is merge-time bookkeeping of the same kind as
	// leafOwners and is kept for the same reason: which tiers wrote an attachment,
	// and in which document, file and block each did, is known while they fold and
	// nowhere afterwards. Addressed by key only and never iterated for output, so
	// it has no bearing on the order anything is emitted in.
	//
	// It is the one record of where an attachment was written. The places the
	// graph's presentation reports are projected from it, and so is the site every
	// diagnostic about the attachment is positioned at, so the two cannot come to
	// describe one attachment's authorship differently.
	places map[string][]attachmentPlace

	// spellings records, per leaf of each attachment's pillars, the first spelling
	// it was written under and the block that wrote it, so a later contribution
	// writing the same leaf another way is found. Merge-time bookkeeping like
	// leafOwners: addressed by key only, never iterated, and none of it is emitted.
	spellings map[scopeKey]writtenSpelling

	// capture is, under the verification build tag, what the build's capture
	// records of this node's cascade, a *nodeCapture; nothing in the cascade
	// reads it. It is nil without the tag, and it is held as an interface value
	// so that a build without the tag, which never sets it, links none of the
	// capture's types.
	capture any
}

// nodeCapture is what the build's capture records of one node's cascade: every
// contribution the merge received, in the order it received them, and the
// declared defaults the fill read for each Feature type, at the type's first
// lookup.
type nodeCapture struct {
	contributions diffcapture.List[diffcapture.Contribution]
	defaults      diffcapture.Pairs[string, diffcapture.FeatureDefaults]
}

// captureOf returns the node's capture, starting an empty one on first use.
func captureOf(r *featureResult) *nodeCapture {
	c, _ := r.capture.(*nodeCapture)
	if c == nil {
		c = &nodeCapture{}
		r.capture = c
	}
	return c
}

// inheritedUses is one dependency block written on an attachment entry naming
// no type: the attachment it is written on, the block, and the attachment block
// it sits in.
type inheritedUses struct {
	attachment string
	uses       types.OrderedMap[types.FeatureUsesSocketValue]
	site       constraint.AttachmentSite
}

// recordInheritedUses notes the dependency block an attachment entry carries
// when the entry's type is empty, so the post-cascade socket rule can measure it
// against the type the attachment carries once merged. An entry naming its type
// is measured against that type before the documents are flattened, and an entry
// with no dependency block wires nothing, so neither is recorded.
func (r *featureResult) recordInheritedUses(
	attachment, featureType string,
	uses types.OrderedMap[types.FeatureUsesSocketValue],
	site constraint.AttachmentSite,
) {
	if featureType != "" || uses.Len() == 0 {
		return
	}
	r.inheritedUses = append(r.inheritedUses, inheritedUses{attachment: attachment, uses: uses, site: site})
}

// attachmentPlace is one place the cascade took a contribution to an attachment
// from: the place as the graph reports it, the block it was written in, and
// whether it named the attachment's Feature type.
type attachmentPlace struct {
	contribution constraint.AttachmentContribution

	// site is the block the contribution was written in, or for a contribution
	// annotation-driven expansion produced, which is named by its annotation
	// rather than by a block, the annotation entry the expansion recorded. It is
	// the zero site — no document — where the expansion recorded no entry, and
	// for a block the cascade could not locate.
	site constraint.AttachmentSite

	// namesType reports whether the contribution named the attachment's Feature
	// type. Every contribution naming one names the same type — a disagreement
	// halts the merge — so the places that named it are where the attachment's
	// type was written.
	namesType bool
}

// contributedFill is one fill a node received from a scope broader than
// itself, paired with the locator of the scope that declared it.
type contributedFill struct {
	instance string
	// authoredLocator names the authoring scope, never the node. It is what
	// makes this record worth keeping: a diagnostic about the merged
	// attachment has to point at an edit that exists in the document.
	authoredLocator string
	// contribution is the fill exactly as authored. The merged entry is not a
	// substitute: the merge folds the contribution together with every other
	// tier's, so a rule reading the merged entry could not tell which scope
	// contributed the part it objects to.
	contribution types.FeatureInstance
}

// leafOwner is what the merge knows about the contribution that currently owns
// one leaf.
//
// scope ranks that contribution against a later one, so a broader scope cannot
// take a narrower scope's leaf merely by arriving later in the cascade. site
// names where it was written, which is what a diagnostic about the leaf can
// point at — and the two are different questions about one contribution: a rank
// orders, a site locates, and neither can be recovered from the other.
type leafOwner struct {
	scope attachmentScope
	site  constraint.AuthoredSite
}

// componentOwnSite returns the site of a node's own component block, which is
// where an attachment the developer wrote in that block was written.
//
// It delegates to the framework's component-site rule rather than assembling
// the answer, because the same rule decides where the component itself is
// named: an attachment written inside a component's block has to be located
// under exactly the segments that component is located under, and a second
// derivation of them would be free to drift from the first.
//
// The rule's two scope inputs are the same values the node axis is built from,
// which is what makes the agreement structural rather than coincidental: the
// graph node this stage's enumeration reads them off carries them copied
// verbatim from the topology node read here, so there is one origin and no
// point at which the two could come to differ.
func componentOwnSite(topoNode *topology.TopologyNode, nodeID string) constraint.AuthoredSite {
	node := cascadeNode(topoNode, nodeID)
	return constraint.ComponentSite(node.AuthoredName, node.SubsystemPath, node.SynthesizedSubsystem)
}

// newFeatureResult is the one construction site for a per-node result, so
// no caller can produce one whose merge bookkeeping is unallocated.
func newFeatureResult() *featureResult {
	return &featureResult{
		Features:   types.OrderedMap[types.IRFeatureEntry]{},
		leafOwners: map[scopeKey]leafOwner{},
		places:     map[string][]attachmentPlace{},
	}
}

// recordContribution notes one place the cascade is about to take a
// contribution to an attachment from, with the block it was written in. The
// same place reached twice is recorded once, because a reader asking where an
// attachment was written is asking for places and not for how many passes of the
// cascade reached each.
func (r *featureResult) recordContribution(instance string, place attachmentPlace) {
	if slices.ContainsFunc(r.places[instance], func(p attachmentPlace) bool {
		return p.contribution == place.contribution
	}) {
		return
	}
	r.places[instance] = append(r.places[instance], place)
}

// contributionsOf is the places the cascade took contributions to one
// attachment from, as the graph reports them: in cascade order, each once.
func contributionsOf(places []attachmentPlace) []constraint.AttachmentContribution {
	out := make([]constraint.AttachmentContribution, 0, len(places))
	for _, p := range places {
		out = append(out, p.contribution)
	}
	return out
}

// placeFrom is one place a contribution with the given provenance was written
// at: the place as the graph reports it, the block it was written in, and
// whether it named the attachment's Feature type.
//
// A contribution annotation-driven expansion produced is named by its
// annotation and records the annotation entry rather than any block, whatever
// block the expansion wrote it onto: the author changes the annotation, not that
// block, to remove what it produced, so pointing a diagnostic at the block would
// send them to the wrong edit. Where the expansion recorded no entry, the place
// records no site at all.
func placeFrom(
	surface string,
	prov featureProvenance,
	site constraint.AuthoredSite,
	connection *types.AttachmentConnection,
	written constraint.AttachmentSite,
	featureType string,
) attachmentPlace {
	place := attachmentPlace{
		contribution: contributionFrom(surface, prov, site, connection),
		namesType:    featureType != "",
	}
	place.site = written
	if prov.Origin == types.OriginAnnotation {
		place.site = prov.Site
	}
	return place
}

// cascadeNode is the framework node instance of the node a cascade folds for,
// read off the topology node: the values the graph's own node instance is built
// from, which the build copies verbatim from this same topology node.
func cascadeNode(topoNode *topology.TopologyNode, nodeID string) constraint.NodeInstance {
	node := constraint.NodeInstance{ID: nodeID, AuthoredName: constraint.AuthoredComponentName(nodeID)}
	if topoNode != nil {
		node.SourceFile = topoNode.SourceFile
		node.SubsystemPath = topoNode.SubsystemPath
		node.SynthesizedSubsystem = topoNode.SynthesizedSubsystem
	}
	return node
}

// aggregateComponentSite is the block an attachment the Aggregate wrote for one
// component was written in: the component's own attachment block, or the
// connection entry the attachment was written on.
func aggregateComponentSite(
	node constraint.NodeInstance,
	componentSite constraint.AuthoredSite,
	name string,
	connection *types.AttachmentConnection,
) constraint.AttachmentSite {
	if connection != nil {
		return constraint.ConnectionAttachmentSiteInAggregate(
			node, connection.Socket, connection.Alias, connection.Attachment)
	}
	return constraint.AttachmentSiteInBlock(constraint.AuthoringDocumentAggregate, componentSite, name, node.SourceFile)
}

// releaseComponentSite is the block an attachment the Release wrote for one
// component was written in: the Release's entry for the component, or the
// per-edge entry of the connection the attachment was written on.
//
// A connection's entry is read through the same fold the rules over the
// Release's per-edge surface are positioned by, so a finding about the
// attachment and a finding about the entry name one entry. An entry that fold
// does not hold is a block this cascade cannot locate, and it records none.
func releaseComponentSite(
	res *resolver.ResolveResult,
	nodeID string,
	entrySite constraint.AuthoredSite,
	name string,
	connection *types.AttachmentConnection,
) constraint.AttachmentSite {
	if connection == nil {
		return constraint.AttachmentSiteInBlock(constraint.AuthoringDocumentRelease, entrySite, name, res.ReleasePath)
	}
	site, found := topology.ReleaseConnectionAttachmentSite(
		res.Release, res.ReleasePath, nodeID, connection.Socket, connection.Alias, connection.Attachment)
	if !found {
		return constraint.AttachmentSite{}
	}
	return site
}

// contributionFrom is the place a contribution with the given provenance and site
// was written, named for the surface a reader would edit to remove it.
//
// A contribution annotation-driven expansion produced is named by its annotation
// rather than by the block the expansion wrote it onto, whatever that block is:
// the author changes the annotation, not the block, to remove what it produced.
// Every other contribution is named by the surface it was written on and the
// site within it — and, for one written on a connection entry, by that
// connection, which travels as data from where the contribution was collected
// and is never read out of the attachment's composed name.
func contributionFrom(
	surface string,
	prov featureProvenance,
	site constraint.AuthoredSite,
	connection *types.AttachmentConnection,
) constraint.AttachmentContribution {
	if prov.Origin == types.OriginAnnotation {
		return constraint.AttachmentContribution{
			Surface:          constraint.ContributionAnnotation,
			AnnotationKey:    prov.AnnotationKey,
			AnnotationSource: prov.AnnotationSource,
		}
	}
	place := constraint.AttachmentContribution{
		Surface:   surface,
		ScopePath: site.ScopePath,
		Component: site.Component,
	}
	if connection != nil {
		place.Socket = connection.Socket
		place.Alias = connection.Alias
	}
	return place
}

// markConnection records, on a merged attachment, the connection it was written
// on, when the contribution just folded in came from one. A contribution from a
// component's own attachment block carries none and leaves the entry as it is,
// so the mark is set by whichever contribution knows the connection and never
// cleared by one that does not.
//
// The connection travels as data from where the contribution was collected —
// the topology's lowering of the Aggregate's connection entries, and the
// Release collection of its own — and nothing here derives it from the
// attachment's name.
func (r *featureResult) markConnection(instance string, connection *types.AttachmentConnection) {
	if connection == nil {
		return
	}
	entry, ok := r.Features.Get(instance)
	if !ok || entry.Connection != nil {
		return
	}
	c := *connection
	entry.Connection = &c
	r.Features.Set(instance, entry)
}

// recordContributedFill notes a fill that arrived from a scope broader than the
// node, so the post-cascade slot-shape rule can name the scope it was authored
// at. Only fills carrying a delivery block are recorded, because a slot's shape
// closes the delivery and permits every other pillar a fill may carry — so a
// contribution with no delivery has nothing for that rule to object to.
func (r *featureResult) recordContributedFill(instance, authoredLocator string, contribution types.FeatureInstance) {
	if contribution.Inject == nil {
		return
	}
	r.contributedFills = append(r.contributedFills, contributedFill{
		instance:        instance,
		authoredLocator: authoredLocator,
		contribution:    contribution,
	})
}

// projectAttachmentSites writes this node's per-leaf sites and per-attachment
// contributions into the shared projection, under the coordinates a rule over
// such a leaf or attachment is invoked at.
//
// It is written for every leaf and every attachment the node holds rather than
// for the ones some rule might ask about, because a condition deciding which to
// retain has to be right and a wrong one produces no answer rather than a wrong
// one — and a rule handed no site reports the same silence as a rule that ran
// and approved.
//
// The walks range Go maps, whose order is randomised, and that is sound here
// because each writes into another map addressed by key. Nothing downstream
// reads either in iteration order, so no order these walks take reaches the
// output; the order WITHIN one attachment's list of contributions is the
// cascade's, carried over whole.
func (r *featureResult) projectAttachmentSites(nodeID string, into AttachmentSites) {
	for key, owner := range r.leafOwners {
		into.leaves[AttachmentLeafKey{
			Node:       nodeID,
			Attachment: key.instance,
			Pillar:     key.pillar,
			Leaf:       key.path,
		}] = owner.site
	}
	for instance, places := range r.places {
		into.contributions[attachmentKey{node: nodeID, attachment: instance}] = contributionsOf(places)
	}
}

// scopeKey addresses one contested leaf: the attachment's instance name, the
// pillar, and the leaf's key segments. Instance names are unique per node, so
// the name plus pillar plus leaf addresses a leaf outright.
//
// leaf is an encoding of the segments that two different segment lists never
// share, so a key an author wrote with a dot in it and a nested path spelled
// with the same characters are different leaves. path is the dotted spelling
// the provenance and the graph name the leaf by; it is carried for them, and
// is derived from the same segments. Build one with leafKey.
type scopeKey struct {
	instance string
	pillar   string
	leaf     string
	path     string
}

// leafKey returns the key of the leaf at segments in one attachment's pillar.
func leafKey(instance, pillar string, segments []string) scopeKey {
	quoted := make([]string, len(segments))
	for i, segment := range segments {
		quoted[i] = strconv.Quote(segment)
	}
	return scopeKey{instance: instance, pillar: pillar, leaf: strings.Join(quoted, "."), path: strings.Join(segments, ".")}
}

// attachmentScope is the authoring scope one attachment contribution came
// from. The per-node merge compares scopes so a same-instance-name contest
// at one leaf resolves by where the contribution was authored rather than
// by the order in which the cascade happens to visit the tiers.
//
// The scope has two ranked axes, and the order in which they are compared
// is the contract:
//
//   - authority — a declaration on the composing document outranks one made
//     inside a document that composing document pulls in.
//   - reach — a declaration naming one component instance is narrower than
//     one made subsystem-wide or boundary-wide.
//
// authority is compared first. A composing Aggregate's subsystem-wide
// declaration therefore beats a composed sub-Aggregate's component-level
// one: a composed document must not be able to defeat its composer merely
// by declaring at a narrower scope, or composition would stop being
// authoritative.
type attachmentScope struct {
	authority uint8
	reach     uint8
}

const (
	authorityComposed  uint8 = 0
	authorityComposing uint8 = 1

	reachShared    uint8 = 0
	reachComponent uint8 = 1
)

var (
	// scopeComposedComponent is a component-level attachment declared inside
	// a sub-Aggregate the build composes.
	scopeComposedComponent = attachmentScope{authority: authorityComposed, reach: reachComponent}

	// scopeComposedShared is a subsystem-wide attachment declared inside a
	// sub-Aggregate the build composes, on one of that sub-Aggregate's own
	// subsystems.
	scopeComposedShared = attachmentScope{authority: authorityComposed, reach: reachShared}

	// scopeShared is a subsystem-wide (Aggregate) or boundary-wide (Release)
	// attachment on the composing document.
	scopeShared = attachmentScope{authority: authorityComposing, reach: reachShared}

	// scopeComponent is a component-scoped attachment on the composing
	// document — an Aggregate component features: block, or a Release
	// boundary's per-component features entry.
	scopeComponent = attachmentScope{authority: authorityComposing, reach: reachComponent}
)

// outranks reports whether s beats other for ownership of one leaf. The
// comparison order — authority, then reach — IS the precedence rule order
// collectNodeFeatures states as its contract.
//
// Equal scopes do not outrank each other, so two contributions from the
// same scope fall through to author order and the later one wins; that is
// what keeps an inner subsystem beating an outer one and a deeper boundary
// beating a shallower one.
//
// The developer scopes and the operator scopes are never compared against
// each other, because each authoring side supplies only its own pillar: a
// values leaf is contested among Aggregate scopes alone and an infra leaf
// among Release scopes alone.
func (s attachmentScope) outranks(other attachmentScope) bool {
	if s.authority != other.authority {
		return s.authority > other.authority
	}
	return s.reach > other.reach
}

// moduleContributed reports whether a node is one an imported Aggregate
// contributed to the composition, rather than one the root Aggregate declares.
//
// It is this package's one reading of that distinction. Flattening stamps every
// component with the prefix of the import that brought its document in and walks
// the root Aggregate with none, so the prefix is empty exactly for a component
// the root Aggregate declares. Every question this package answers differently
// for a module's component — the scope its own attachments rank at, whether the
// resolver's annotation side-table can hold an entry for it, the document its
// connection attachments are measured in, and whether the root Aggregate's
// subsystems reach it — asks it here, so no two of those answers can come to
// disagree about which nodes are a module's.
func moduleContributed(topoNode *topology.TopologyNode) bool {
	return topoNode != nil && topoNode.SourceAggregate != ""
}

// componentAttachmentScope reports the scope of a node's own
// component-level features: block. The attachments a node receives at that
// scope come from exactly ONE aggregate — the one that declares the
// component — because a node ID colliding between a composed document and
// its composer halts topology construction. So the node's source aggregate
// decides the scope outright rather than approximating it.
func componentAttachmentScope(topoNode *topology.TopologyNode) attachmentScope {
	if moduleContributed(topoNode) {
		return scopeComposedComponent
	}
	return scopeComponent
}

// featureProvenance carries the per-contribution provenance facts that
// the per-leaf merge stamps onto every leaf this contribution emits.
// Origin is "explicit" for author-declared features and "annotation"
// for synthetic attachments produced by the annotation-driven expansion
// pass. Side is "aggregate" or "release" when Origin is "annotation"
// (naming the authoring surface the annotation came from) and empty
// when Origin is "explicit". AnnotationKey + AnnotationSource populate
// only on the annotation path; all three of those fields are empty for
// "explicit".
//
// Site is the annotation entry an annotation-origin contribution was declared
// by, as the expansion recorded it, and is what the contribution's place records
// in place of a block. It is the zero site for every other contribution, and for
// an annotation the expansion recorded no entry for. Unlike the other fields it
// is not stamped onto leaves: it positions the attachment, not a leaf of it.
type featureProvenance struct {
	Origin           types.AttachmentOrigin
	Side             string
	AnnotationKey    string
	AnnotationSource string
	Site             constraint.AttachmentSite
}

// toFieldProvenance converts the per-contribution provenance into the
// per-leaf wire-shape struct stored on IRFeatureEntry. The conversion
// is direct — fields map 1:1; OverriddenAnnotation stays nil at this
// point and the merge step populates it when an explicit contribution
// suppresses an existing annotation leaf.
func (p featureProvenance) toFieldProvenance() types.FieldProvenance {
	return types.FieldProvenance{
		Origin:           p.Origin,
		Side:             p.Side,
		AnnotationKey:    p.AnnotationKey,
		AnnotationSource: p.AnnotationSource,
	}
}

// explicitProvenance is the sentinel value passed to mergeContribution
// from tiers that produce author-declared attachments — root-Aggregate
// + sub-aggregate components without a side-table match (Tiers 1/2),
// Aggregate subsystem features (Tier 3), and Release boundary-wide
// features (Tier 4). Tier 5 callers compute provenance per-attachment
// to distinguish explicit from annotation per the side-table lookup.
var explicitProvenance = featureProvenance{Origin: types.OriginExplicit}

// aggregateCanonicalPath reconstructs the canonical Aggregate-rooted
// dotted path for a topology node so the IR builder can consult the
// resolver's per-component AnnotationProvenance side-table. The path
// shape matches what the resolver's Aggregate-side expansion uses as
// the first slot of AnnotationProvenanceKey.
//
// Shapes returned:
//
//   - Sub-aggregate component (topoNode.SourceAggregate != "") → empty
//     string. The resolver's Aggregate-side expansion does not walk
//     sub-aggregates, so no side-table entry can exist for these
//     components; the caller treats the empty path as "skip lookup".
//   - Top-level root-Aggregate component (SubsystemPath == "") →
//     "components." + InstanceID. The expansion of a normalized Aggregate
//     files no entry under this key; it is the spelling a side-table
//     built by hand for a component in no subsystem uses.
//   - Subsystem-contained root-Aggregate component → the path the
//     resolver composes, resolver.AggregateAnnotationComponentPath, the
//     one home of that spelling.
func aggregateCanonicalPath(topoNode *topology.TopologyNode) string {
	if topoNode == nil || moduleContributed(topoNode) {
		return ""
	}
	if topoNode.SubsystemPath == "" {
		return "components." + topoNode.InstanceID
	}
	return resolver.AggregateAnnotationComponentPath(topoNode.SubsystemPath, topoNode.InstanceID)
}

// collectNodeFeatures assembles the merged attachment set for one node by
// processing five ordered cascade tiers in sequence, folding every
// contribution through the single mergeContribution body.
//
// Tier order, with the data sources each tier reads from:
//
//   - Tier 1 — Sub-aggregate features: a module component's own features,
//     then the features the module's own subsystems attach (outer-to-inner).
//     The component's own are already collected into
//     topoResult.FeatureAttachments by the topology builder's
//     flattenAggregate and iterated here in attachment order; the subsystem
//     ones are read by scopeAttachments from the module's own document, in
//     the loop the root's subsystem features are read in below. Nothing the
//     composing Aggregate declares reaches a module's component at tiers 2 or
//     3, so reading them there keeps them directly after the component's own,
//     within the module's tier.
//   - Tier 2 — Root Aggregate component features. Same source and the same
//     loop as a module component's own. A node's component-level attachments
//     come from exactly one aggregate — the one that declares the component —
//     so a given node is a Tier 1 node or a Tier 2 node, never both.
//   - Tier 3 — Root Aggregate subsystem features (outer-to-inner).
//     scopeAttachments walks the node's subsystem path on the root Aggregate,
//     emitting features at each level in author order, for a node the root
//     Aggregate declares.
//   - Tier 4 — Release boundary-wide features (outer-to-inner).
//     collectBoundaryWideFeatures walks the boundary path on the Release
//     and reads boundary-level Features. Release contributions to a
//     same-named instance are infra-only — values come from the Aggregate
//     side, infra from the Release side.
//   - Tier 5 — Release component-specific features.
//     collectReleaseComponentFeatures recursively scans every boundary's
//     per-component Features map for entries keyed by nodeID.
//
// # Precedence contract
//
// The tier sequence above is the MECHANISM, not the precedence rule. That
// same sequence fixes the order in which the rendering pass executes each
// attachment's injectMapping, so it cannot double as the answer to "which
// contribution owns a contested leaf". Ownership is decided by four rules,
// and the ORDER OF THE RULES is the contract:
//
//		R1 (origin)  >  R3 (composition authority)  >  R4 (specificity)
//
//	  - R1 — ORIGIN. Explicit authoring beats annotation-driven expansion,
//	    independent of the scope either came from. R1 is resolved in
//	    mergeLeaf, which documents its three cases; it outranks every scope
//	    rule below.
//	  - R2 — PILLAR OWNERSHIP. Each authoring domain fills its own pillar —
//	    the Aggregate tiers contribute values, the Release tiers contribute
//	    infra — so the two never contest the same leaf. That is why there is
//	    no developer-versus-operator precedence question to answer.
//	  - R3 — COMPOSITION AUTHORITY. A declaration on the composing Aggregate
//	    outranks one made inside an Aggregate it composes, even when the
//	    composed document declared at the narrower scope. Otherwise a
//	    composed document could defeat its composer simply by choosing a
//	    narrower scope, and composition would stop being authoritative.
//	  - R4 — SPECIFICITY. Within one authoring level and one pillar, the
//	    narrower scope refines the broader one, per leaf: a component-scoped
//	    attachment overrides a subsystem-wide or boundary-wide attachment of
//	    the same instance name leaf by leaf, and the leaves the narrower
//	    scope does not mention keep the broader scope's values.
//
// R3 is compared before R4 deliberately; attachmentScope.outranks is where
// that rule order lives, as the order in which it compares the two axes.
//
// Precedence governs value and fill resolution only. An attachment's
// authored inject block merges per-mechanism-per-key with the incoming
// contribution winning at the delivery key, because the tier sequence also
// orders the pre-render injection mapping — ranking inject by scope would
// put two different orderings on one attachment.
//
// Every attachment a node holds routes through these five tiers and the one
// mergeContribution body, whatever the attachment produces. There is no
// second construction path for a credential to drift down, and no second
// precedence semantic for one to be governed by.
//
// # Declared defaults
//
// Once every tier has folded, each attachment's schema-declared pillar defaults
// fill the leaves the cascade left absent, so a declared default reaches the
// rendered output instead of being read only by the conformance gate. It runs
// after the cascade rather than as a tier of its own, and fillAttachmentSchemaDefaults
// states why that ordering is the contract rather than an implementation detail.
func collectNodeFeatures(
	nodeID string,
	topoNode *topology.TopologyNode,
	topoResult *topology.TopologyResult,
	resolveResult *resolver.ResolveResult,
	catalogLookup resolver.CatalogLookup,
) (*featureResult, error) {
	result := newFeatureResult()

	// Every tier records, beside the place a contribution came from, the block it
	// was written in: the document, the file, the scope and the component key are
	// all in hand here, as the tier reads the document, and nowhere once the
	// contributions have folded into one attachment.
	node := cascadeNode(topoNode, nodeID)

	// Collect features in Onion Model order.
	// Each tier appends FeatureAttachments; we process them in order.

	// Tier 1: Sub-aggregate component features (from topology attachments of sub-agg origin)
	// Tier 2: Root Aggregate component features (from topology attachments of root origin)
	// These are already collected in topology.FeatureAttachments by flattenAggregate.
	// Aggregate-side annotation-driven synthetic attachments (produced by
	// resolver.ExpandAnnotations during Step 1) land on
	// ComponentInstance.Features and reach this tier indistinguishable
	// from explicit author-declared attachments. The IR layer recovers
	// the distinction by consulting resolveResult.AnnotationProvenance
	// keyed by the canonical Aggregate-rooted path for the topology node.
	if attachments, ok := topoResult.FeatureAttachments[nodeID]; ok {
		canonicalPath := aggregateCanonicalPath(topoNode)
		componentOwner := leafOwner{
			scope: componentAttachmentScope(topoNode),
			site:  componentOwnSite(topoNode, nodeID),
		}
		for _, fa := range attachments {
			prov := explicitProvenance
			if canonicalPath != "" {
				if record, ok := resolveResult.AnnotationProvenance[resolver.AnnotationProvenanceKey(canonicalPath, "", fa.InstanceName)]; ok && record.Expanded() {
					prov = featureProvenance{
						Origin:           types.OriginAnnotation,
						Side:             "aggregate",
						AnnotationKey:    record.AnnotationKey,
						AnnotationSource: record.AnnotationSource,
						Site:             record.Site,
					}
				}
			}
			place := placeFrom(
				constraint.ContributionAggregateComponent, prov, componentOwner.site, fa.Connection,
				aggregateComponentSite(node, componentOwner.site, fa.InstanceName, fa.Connection),
				fa.Feature.Type)
			result.recordContribution(fa.InstanceName, place)
			if err := result.foldContribution(constraint.ContributionAggregateComponent, fa.InstanceName, fa.Feature.Type, fa.Feature.Values, types.OrderedMap[any]{}, fa.Feature.Inject, catalogLookup, nodeID, prov, componentOwner, place.site); err != nil {
				return nil, err
			}
			result.markConnection(fa.InstanceName, fa.Connection)
		}
	}

	// Tier 3: Root Aggregate subsystem features (outer-to-inner) — or, for a
	// module's component, the module's own subsystem features, which complete
	// tier 1 (see the tier list above for why this slot is that position).
	// Subsystem.Features carries explicit author-declared feature
	// attachments only; annotation cascade from a subsystem propagates
	// to the subsystem's components, not to the subsystem's own Features
	// map. The scope tier stays explicit-only.
	scoped, scopeRank := scopeAttachments(topoNode, topoResult, resolveResult.Aggregate)
	for _, sf := range scoped {
		// Recorded before the merge, from the contribution as authored. Each
		// level of the chain is recorded separately even where two levels
		// declare the same instance name: the delivery merge adds and replaces
		// per delivery key and removes no mechanism, so a mechanism any level
		// contributed survives into the merged attachment, and every level that
		// contributed an out-of-shape one is a separate edit to make.
		result.recordContributedFill(sf.name, resolver.ScopeAttachmentFieldPath(sf.scopePath, sf.name), sf.feat)
		owner := leafOwner{scope: scopeRank, site: constraint.AuthoredSite{ScopePath: sf.scopePath}}
		site := constraint.AttachmentSiteInBlock(constraint.AuthoringDocumentAggregate, owner.site, sf.name, node.SourceFile)
		place := placeFrom(
			constraint.ContributionSubsystem, explicitProvenance, owner.site, nil, site, sf.feat.Type)
		result.recordContribution(sf.name, place)
		result.recordInheritedUses(sf.name, sf.feat.Type, sf.feat.Uses, site)
		if err := result.foldContribution(constraint.ContributionSubsystem, sf.name, sf.feat.Type, sf.feat.Values, types.OrderedMap[any]{}, sf.feat.Inject, catalogLookup, nodeID, explicitProvenance, owner, place.site); err != nil {
			return nil, err
		}
	}

	// Tier 4: Release boundary-wide features (outer-to-inner). Release
	// boundary-wide attachments carry infra only and are explicit-only
	// at this scope; annotation synthesis on a boundary writes to the
	// boundary's contained components (consumed at Tier 5), not to the
	// boundary's Features map.
	if topoNode.BoundaryPath != "" && resolveResult.Release != nil {
		boundaryFeatures := collectBoundaryWideFeatures(resolveResult.Release.Spec.Boundaries, topoNode.BoundaryPath)
		for _, bf := range boundaryFeatures {
			// The site names the boundary and no component, because that is what
			// the operator wrote: a boundary-wide attachment reaches every
			// component the boundary holds, so there is no component entry to
			// point at and the boundary's own block is the one place it can be
			// changed.
			//
			// Its dependency block is not recorded for the post-cascade socket
			// rule, whatever type it writes. A boundary's own attachment names its
			// Feature itself, and one whose type is empty is refused by name when
			// recipes resolve, so the type a component it reaches carries is never
			// the Feature that block wires.
			owner := leafOwner{scope: scopeShared, site: constraint.AuthoredSite{ScopePath: bf.scopePath}}
			place := placeFrom(
				constraint.ContributionReleaseBoundary, explicitProvenance, owner.site, nil,
				constraint.AttachmentSiteInBlock(
					constraint.AuthoringDocumentRelease, owner.site, bf.name, resolveResult.ReleasePath),
				bf.feat.Type)
			result.recordContribution(bf.name, place)
			if err := result.foldContribution(constraint.ContributionReleaseBoundary, bf.name, bf.feat.Type, types.OrderedMap[any]{}, bf.feat.Infra, nil, catalogLookup, nodeID, explicitProvenance, owner, place.site); err != nil {
				return nil, err
			}
		}
	}

	// Tier 5: Release component-specific features. Annotation-driven
	// synthetic attachments (produced by resolver.ExpandAnnotations during
	// Step 1) live in BoundaryComponent.Features alongside author-declared
	// explicit attachments and are indistinguishable here. The IR layer
	// recovers the distinction by consulting
	// resolveResult.AnnotationProvenance: an entry the expansion wrote
	// (Expanded) signals an annotation-driven attachment; absence, or an
	// entry holding only a plugin's injection, signals explicit.
	if resolveResult.Release != nil {
		compFeatures := collectReleaseComponentFeatures(resolveResult.Release.Spec.Boundaries, nodeID)
		for _, cf := range compFeatures {
			prov := explicitProvenance
			if record, ok := resolveResult.AnnotationProvenance[resolver.AnnotationProvenanceKey(topoNode.BoundaryPath, nodeID, cf.name)]; ok && record.Expanded() {
				prov = featureProvenance{
					Origin:           types.OriginAnnotation,
					Side:             "release",
					AnnotationKey:    record.AnnotationKey,
					AnnotationSource: record.AnnotationSource,
					Site:             record.Site,
				}
			}
			// The component segment is the node's own identifier and not the name
			// its Aggregate wrote, because that is the key the Release uses:
			// a Release addresses a component the composition contributed by
			// the qualified identifier the composition gave it. Which spelling a
			// document uses is a property of the document, which is why the site
			// is recorded where the document is read rather than derived later
			// from one naming rule applied to both.
			owner := leafOwner{
				scope: scopeComponent,
				site:  constraint.AuthoredSite{ScopePath: cf.scopePath, Component: nodeID},
			}
			site := releaseComponentSite(resolveResult, nodeID, owner.site, cf.name, cf.connection)
			place := placeFrom(
				constraint.ContributionReleaseComponent, prov, owner.site, cf.connection, site, cf.feat.Type)
			result.recordContribution(cf.name, place)
			result.recordInheritedUses(cf.name, cf.feat.Type, cf.feat.Uses, site)
			if err := result.foldContribution(constraint.ContributionReleaseComponent, cf.name, cf.feat.Type, types.OrderedMap[any]{}, cf.feat.Infra, nil, catalogLookup, nodeID, prov, owner, place.site); err != nil {
				return nil, err
			}
			result.markConnection(cf.name, cf.connection)
		}
	}

	// One compiled Feature schema per attachment type, for the whole of this
	// node's post-cascade work. Both passes below read what an attachment's
	// Feature declares, so compiling once is what makes it structural rather
	// than incidental that they cannot hold different answers for one type: a
	// materialised default and the sensitivity marking over it are read off the
	// same schema, and a second compile could in principle answer differently.
	schemaCache := map[string]compactform.Schema{}
	schemaMiss := map[string]bool{}
	compiledFor := func(featureType string) (compactform.Schema, bool) {
		if c, cached := schemaCache[featureType]; cached {
			return c, true
		}
		if schemaMiss[featureType] {
			return nil, false
		}
		compiled, ok := resolver.CompileFeatureSchema(catalogLookup, featureType)
		if !ok {
			schemaMiss[featureType] = true
			return nil, false
		}
		schemaCache[featureType] = compiled
		return compiled, true
	}

	// Materialise each attachment's schema-declared pillar defaults. Both
	// halves of where this sits are the contract rather than an ordering
	// convenience: after the whole cascade, and before the two derivations
	// below. fillAttachmentSchemaDefaults states why for each half.
	if err := fillAttachmentSchemaDefaults(nodeID, result, compiledFor); err != nil {
		return nil, err
	}

	// Derive top-level Origin / AnnotationKey / AnnotationSource per
	// IRFeatureEntry from the per-leaf provenance maps.
	finalizeTopLevelOrigin(result)

	// Complete the declaration-derived per-attachment facts — the attached
	// Feature's labels, the declared slot the attachment fills, and the two
	// sensitivity facts — over the merged attachments.
	finalizeAttachmentFacts(result, topoNode, catalogLookup, compiledFor)

	return result, nil
}

// validateNodeAttachments validates a node's merged attachment pillars against
// each attachment's declared catalog schema, closed and default-aware, via the
// shared resolver.ValidatePillarConformance entry point — the same validator the
// Step-1 component gate uses, so an authored schema is interpreted identically
// across surfaces.
//
// What is validated is the EFFECTIVE merged result of the 5-Tier Onion Model
// (the values/infra after collectNodeFeatures folds every tier), not a single
// pre-merge fragment — so a value made conformant in one tier and illegal by a
// later tier's override is caught.
//
// Every attachment resolves its schema through the Feature catalog lookup — a
// credential is a Feature carrying the credential-kind label, so one lookup
// serves them all. An attachment whose type has no catalog schema, or whose
// schema does not declare the pillar, contributes nothing.
//
// Attachment infra is closed against the attachment's own
// schema.infra — there is NO provider union (the component-gate construction):
// an attachment is an overlay and does not own a rendering provider, so its
// schema.infra is its complete infra contract. Errors are returned unsorted;
// joinAttachmentViolations canonicalises the combined set.
//
// Each pillar is measured at the block the attachment's site rule names for it,
// in the document whose author wrote that pillar, and the finding carries that
// document's entity and file — so an attachment the Release wrote is reported at
// the Release's block and filed under the operator, and a surface placing the
// finding inside an open document places it in the one the author wrote. An
// attachment the rule records no site for is measured at the component's own
// block under the entity the caller names, and so is every attachment when siteOf
// is nil, which is what a caller holding no authoring documents can name.
func validateNodeAttachments(
	nodeID string,
	feats types.OrderedMap[types.IRFeatureEntry],
	parameters map[string]any,
	entity string,
	compiledFor func(featureType string) (compactform.Schema, bool),
	siteOf attachmentSiteRule,
) []*resolver.ResolverError {
	var errs []*resolver.ResolverError
	for name, entry := range feats.All() {
		compiled, ok := compiledFor(entry.Type)
		if !ok {
			continue
		}
		for _, pillar := range []string{types.PillarValues, types.PillarInfra} {
			pillarEntity, prefix := entity, fmt.Sprintf(".spec.components.%s.features.%s", nodeID, name)
			file := ""
			onAnnotation := false
			if siteOf != nil {
				if writtenBy, site, recorded := siteOf(name, pillar); recorded {
					pillarEntity, prefix, file = writtenBy, site.Locator(), site.SourceFile
					onAnnotation = site.OnAnnotation()
				}
			}
			payload := entry.Values
			if pillar == types.PillarInfra {
				payload = entry.Infra
			}
			found := resolver.ValidatePillarConformance(
				compiled, pillar, payload, parameters, pillarEntity, prefix, "the Feature schema")
			for _, f := range found {
				f.File = file
				if onAnnotation {
					// An annotation entry holds no block for the leaf to sit
					// under, so the finding names the entry itself.
					f.Field = prefix
				}
			}
			errs = append(errs, found...)
		}
	}
	return errs
}

// attachmentSiteRule names where one attachment a node carries is positioned:
// for one pillar of its configuration, or — for the empty pillar — the
// attachment as a whole. It returns the entity of the document that block sits
// in, the block itself, and whether any block was recorded for the attachment.
type attachmentSiteRule func(attachment, pillar string) (entity string, site constraint.AttachmentSite, recorded bool)

// positioningOrder is the order an attachment's contributing blocks are
// preferred in when one of them has to position it: the developer's before the
// operator's, and on each side the component's own block before the scope that
// reaches it.
//
// The developer's comes first because that is where an attachment's type is
// named wherever the developer wrote one — the Aggregate requires a type on
// every attachment it writes — and the operator's only for an attachment the
// Release alone makes. The narrower block comes first on each side because it is
// the one written for this component; a scope's block is written once for every
// component the scope holds. The annotation entry an expansion produced the
// attachment from comes last: it positions the attachment only where no block an
// author wrote does.
var positioningOrder = []string{
	constraint.ContributionAggregateComponent,
	constraint.ContributionSubsystem,
	constraint.ContributionReleaseComponent,
	constraint.ContributionReleaseBoundary,
	constraint.ContributionAnnotation,
}

// pillarDocument is the document whose author writes one pillar of an
// attachment's configuration: the values are the developer's and are written in
// the Aggregate, the infrastructure configuration is the operator's and is
// written in the Release. Any other pillar — the empty one, for the attachment
// as a whole — names no document.
func pillarDocument(pillar string) string {
	switch pillar {
	case types.PillarValues:
		return constraint.AuthoringDocumentAggregate
	case types.PillarInfra:
		return constraint.AuthoringDocumentRelease
	default:
		return ""
	}
}

// positionedPlace is the place one attachment is positioned at, chosen from the
// places the cascade recorded it was written at, and whether any of them names a
// block.
//
// The attachment as a whole is positioned where its type was written: among the
// places that named the type, the first in [positioningOrder]. Every place
// naming one names the same type, so this is a choice among equals and the
// order is what makes it one answer. Where no place named a type, the same
// order is read over every place.
//
// A pillar is positioned where that pillar's own author wrote it — the
// narrowest block of the pillar's document, in the same order — and where that
// document wrote no block for the attachment, where the attachment as a whole
// is: the other document is then the only one holding a block, so a Release-only
// attachment's missing values are reported at the Release's block rather than at
// an Aggregate path that does not exist.
//
// A place annotation-driven expansion produced names the annotation entry rather
// than a block. It positions the attachment as a whole last in
// [positioningOrder]. A pillar's position is the block its leaves are written
// under and an annotation holds no such block, so a pillar is positioned at the
// annotation entry only where no block any author wrote positions it: the entry
// is then the one edit that changes the attachment's configuration. An
// attachment nothing positions reports none.
func positionedPlace(places []attachmentPlace, pillar string) (attachmentPlace, bool) {
	if pillar != "" {
		var blocks []attachmentPlace
		for _, p := range places {
			if !p.site.OnAnnotation() {
				blocks = append(blocks, p)
			}
		}
		if p, found := positionedAmong(blocks, pillar); found {
			return p, true
		}
	}
	return positionedAmong(places, pillar)
}

// positionedAmong is [positionedPlace] over the given places alone.
func positionedAmong(places []attachmentPlace, pillar string) (attachmentPlace, bool) {
	var written []attachmentPlace
	for _, p := range places {
		if p.site.Document == "" {
			continue
		}
		written = append(written, p)
	}
	if document := pillarDocument(pillar); document != "" {
		var own []attachmentPlace
		for _, p := range written {
			if p.site.Document == document {
				own = append(own, p)
			}
		}
		if p, found := firstInPositioningOrder(own); found {
			return p, true
		}
	}
	var typed []attachmentPlace
	for _, p := range written {
		if p.namesType {
			typed = append(typed, p)
		}
	}
	if len(typed) > 0 {
		written = typed
	}
	return firstInPositioningOrder(written)
}

// firstInPositioningOrder returns the place whose surface comes first in
// [positioningOrder]. Within one surface the innermost place is taken — the
// cascade records the levels of one scope chain outer before inner, so that is
// the last of them — because it is the block written closest to the component.
func firstInPositioningOrder(places []attachmentPlace) (attachmentPlace, bool) {
	for _, surface := range positioningOrder {
		chosen, found := attachmentPlace{}, false
		for _, p := range places {
			if p.contribution.Surface == surface {
				chosen, found = p, true
			}
		}
		if found {
			return chosen, true
		}
	}
	return attachmentPlace{}, false
}

// attachmentSiteRuleFor returns the site rule for the attachments one node
// carries, read from the places the cascade recorded while it folded.
//
// Nothing is derived here: the block each contribution was written in was
// recorded where the cascade took the contribution, and this rule only chooses
// among those blocks. The entity a finding names is the chosen block's, by
// blockEntity.
func attachmentSiteRuleFor(
	topoNode *topology.TopologyNode,
	places map[string][]attachmentPlace,
	res *resolver.ResolveResult,
	aggregateEntity string,
) attachmentSiteRule {
	return func(attachment, pillar string) (string, constraint.AttachmentSite, bool) {
		place, found := positionedPlace(places[attachment], pillar)
		if !found {
			return "", constraint.AttachmentSite{}, false
		}
		return blockEntity(place.site, topoNode, res, aggregateEntity), place.site, true
	}
}

// blockEntity is the entity a finding about a block one node's cascade recorded
// names: the block's document. That is the Release under its own name, and the
// Aggregate the component was written in, which for a component a sub-module
// contributed is that module's document — so a block a module's subsystem wrote
// names the module too.
func blockEntity(
	site constraint.AttachmentSite,
	topoNode *topology.TopologyNode,
	res *resolver.ResolveResult,
	aggregateEntity string,
) string {
	if site.Document == constraint.AuthoringDocumentRelease {
		var release *types.Release
		if res != nil {
			release = res.Release
		}
		return topology.ReleaseEntity(release)
	}
	if moduleContributed(topoNode) {
		return resolver.DocumentEntity("Aggregate", topoNode.SourceFile, aggregateEntity)
	}
	return aggregateEntity
}

// validateInheritedAttachmentSockets asks the attachment socket rule of every
// dependency block written for this node on an attachment entry whose type is
// empty — a Release entry for the node, or a subsystem attachment reaching it —
// against the type the attachment carries once the cascade has folded.
//
// It is that rule's post-cascade half. An entry naming its type is measured
// against the type it names, which the merge holds every other block to: by the
// rules over the Release's component entries and over the Aggregate's
// subsystems, or, for a component a module contributes, as the composition is
// flattened. An entry naming none carries the type another block declares for
// the attachment of the same name, and the cascade is the one place that
// settles it, so the sockets the entry wires are measured here against the
// merged attachment, through the resolver's own validator.
//
// A subsystem attachment reaches every component the subsystem holds, and each
// may give it a different type, so it is measured on each node it reaches
// against that node's type, and a finding names the component whose Feature
// was read. Every finding is positioned at the socket in the block that wired
// it, in that block's document: for a subsystem attachment, the subsystem's
// block, never the block of a component it reached.
//
// An attachment still carrying no type is passed over: nothing names its
// Feature, and it is refused by name when recipes resolve.
func validateInheritedAttachmentSockets(
	nodeID string,
	topoNode *topology.TopologyNode,
	res *resolver.ResolveResult,
	aggregateEntity string,
	result *featureResult,
	catalogLookup resolver.CatalogLookup,
) []*resolver.ResolverError {
	if len(result.inheritedUses) == 0 || catalogLookup.Feature == nil {
		return nil
	}
	var errs []*resolver.ResolverError
	for _, block := range result.inheritedUses {
		merged, held := result.Features.Get(block.attachment)
		if !held || merged.Type == "" {
			continue
		}
		entity := blockEntity(block.site, topoNode, res, aggregateEntity)
		errs = append(errs, resolver.ValidateFeatureUsesAgainstSchema(entity, resolver.FeatureUsesSite{
			File:       block.site.SourceFile,
			Locate:     block.site.SocketLocator,
			Component:  nodeID,
			Attachment: block.attachment,
		}, block.uses, merged.Type, catalogLookup)...)
	}
	return errs
}

// validateContributedFillSlots asks the slot-shape rule of every fill this node
// received from a broader scope, against the slot set the NODE's Component
// declares.
//
// This is the rule's post-cascade half, and the placement is the point. Which
// slot closes a fill is a property of the component the fill reached, so one
// subsystem-wide fill can be legal on one component in the scope and out of
// shape on another — a question the authored block cannot answer, because the
// block is identical and well-formed in both cases. It therefore runs where a
// node's attachment set is complete, beside the conformance gate and for the
// same reason: the subject is the effective merged attachment, never a
// pre-merge fragment.
//
// The decision comes from the resolver's compiled slot shape — the same
// validator the flattened-module guard over an authored block uses — so the two
// routes cannot diverge on what a slot permits. What differs is only the
// diagnostic: this one names the component and the slot and points at the scope
// the attachment was authored at.
//
// Free attachments are skipped, because Binding carries the answer the merge
// already computed: an instance name the node's Component declares no slot for
// is unconstrained, and an unresolved Component leaves Binding empty rather than
// claiming the slot set is known. An attachment a connection carries is skipped
// too: its Binding names a slot its connection's socket declares, which the
// Component's own slot shape does not govern.
func validateContributedFillSlots(
	nodeID, entity string,
	result *featureResult,
	topoNode *topology.TopologyNode,
	catalogLookup resolver.CatalogLookup,
) []*resolver.ResolverError {
	if len(result.contributedFills) == 0 || topoNode == nil || catalogLookup.Component == nil {
		return nil
	}
	comp, found := catalogLookup.Component(topoNode.ComponentType)
	if !found || comp.Spec.FeaturesSchema.Len() == 0 {
		return nil
	}
	shape, ok := resolver.CompileAttachmentSlotShape(comp)
	if !ok {
		return nil
	}

	var errs []*resolver.ResolverError
	for _, fill := range result.contributedFills {
		// Binding is read rather than the slot map re-consulted: it is the
		// post-cascade answer to "which declared slot does this attachment fill",
		// and asking the map again here would be a second home for that lookup.
		entry, merged := result.Features.Get(fill.instance)
		if !merged || entry.Binding == "" || entry.Binding == types.AttachmentBindingFree || entry.Connection != nil {
			continue
		}
		if verr := shape.ValidateContributedFill(
			fill.instance, fill.contribution, true, entity, nodeID, fill.authoredLocator,
		); verr != nil {
			errs = append(errs, verr)
		}
	}
	return errs
}

// joinAttachmentViolations canonicalises the collected per-node attachment
// violations by (Entity, Field) — byte-identical across runs of the same input,
// matching the resolution-time gate's ordering — and joins them into one error.
// The joined error wraps every violation, so errors.Is holds against whichever
// sentinel each one carries.
//
// The set is joined rather than returned per rule so an author fixing a node's
// attachments sees every finding in one build. Two rules feed it — pillar
// conformance against each attachment's own Feature schema, and slot shape for a
// fill contributed from a broader scope — and both are questions about the same
// subject at the same moment, which is what makes one halt the honest shape for
// them.
func joinAttachmentViolations(errs []*resolver.ResolverError) error {
	sort.SliceStable(errs, func(i, j int) bool {
		if errs[i].Entity != errs[j].Entity {
			return errs[i].Entity < errs[j].Entity
		}
		return errs[i].Field < errs[j].Field
	})
	wrapped := make([]error, len(errs))
	for i, e := range errs {
		wrapped[i] = e
	}
	return errors.Join(wrapped...)
}

// newAttachmentEntry builds a fresh IR attachment entry from one contribution.
// It is the ONLY site that constructs one, so there is no lossier construction
// path for any attachment family to drift down.
//
// The first-sight stamp on top-level Origin/AnnotationKey/AnnotationSource
// preserves per-attachment provenance for contributions carrying no Values/Infra
// leaves; the leaf-derived top-level Origin computed by finalizeTopLevelOrigin
// overwrites these when per-leaf detail exists. The contribution's nested
// OrderedMap structure copies into entry.Values / entry.Infra verbatim; the
// provenance maps record one FieldProvenance per primitive leaf, keyed by the
// dotted path flattened from the nested tree.
func newAttachmentEntry(featType, resolvedVersion string, values, infra types.OrderedMap[any], inject types.OrderedMap[types.OrderedMap[string]], provenance featureProvenance) types.IRFeatureEntry {
	entry := types.IRFeatureEntry{
		Type:             featType,
		ResolvedVersion:  resolvedVersion,
		Values:           types.OrderedMap[any]{},
		Infra:            types.OrderedMap[any]{},
		Inject:           inject,
		ValuesProvenance: types.OrderedMap[types.FieldProvenance]{},
		InfraProvenance:  types.OrderedMap[types.FieldProvenance]{},
		Origin:           provenance.Origin,
		AnnotationKey:    provenance.AnnotationKey,
		AnnotationSource: provenance.AnnotationSource,
	}
	// The pillars are copied rather than kept: the merge writes each later
	// contribution's leaves into the entry's mappings in place, and a mapping
	// shared with the block this contribution was read from would carry that
	// write into the block, and into every other component's attachment opened
	// from it.
	entry.Values = types.CopyTree(values)
	entry.Infra = types.CopyTree(infra)
	fp := provenance.toFieldProvenance()
	for _, leaf := range types.FlattenLeaves(values) {
		entry.ValuesProvenance.Set(leaf.Path, fp)
	}
	for _, leaf := range types.FlattenLeaves(infra) {
		entry.InfraProvenance.Set(leaf.Path, fp)
	}
	return entry
}

// featureVersion resolves the catalog version of a Feature/credential type — the
// attachment's OWN resolved version (NOT the host component's version). The entry's
// resolved_version reflects the feature, so a node carrying components at one version
// and features at another reports each accurately. Returns "" when the type is
// absent (the IR keeps the empty string rather than borrowing a wrong version).
func featureVersion(catalogLookup resolver.CatalogLookup, featType string) string {
	if catalogLookup.Feature == nil || featType == "" {
		return ""
	}
	feat, found := catalogLookup.Feature(featType)
	if !found {
		return ""
	}
	return feat.Metadata.Version
}

// foldContribution folds one tier's contribution into the node's result
// through mergeContribution, which receives exactly the arguments given. Under
// the verification build tag it first copies the contribution as the merge
// receives it, with surface, the place the tier read it from, into the node's
// capture; without the tag it is mergeContribution itself.
func (r *featureResult) foldContribution(
	surface string,
	instanceName string,
	featType string,
	values, infra types.OrderedMap[any],
	inject *types.InjectBlock,
	catalogLookup resolver.CatalogLookup,
	nodeID string,
	provenance featureProvenance,
	owner leafOwner,
	block constraint.AttachmentSite,
) error {
	if err := r.admitSpellings(nodeID, instanceName, block, values, infra); err != nil {
		return err
	}
	if diffcapture.Enabled {
		c := captureOf(r)
		c.contributions = append(c.contributions, capturedContribution(surface, instanceName, featType, values, infra, inject, provenance, owner))
	}
	return mergeContribution(r, instanceName, featType, values, infra, inject, catalogLookup, nodeID, provenance, owner)
}

// capturedContribution copies one contribution as mergeContribution receives
// it: its trees as they stand before the merge writes any of them, its inject
// block as the merge converts it, how it came to be, and its scope's two axes.
func capturedContribution(
	surface, instanceName, featType string,
	values, infra types.OrderedMap[any],
	inject *types.InjectBlock,
	provenance featureProvenance,
	owner leafOwner,
) diffcapture.Contribution {
	var source diffcapture.ContributionSource
	if provenance.Origin == types.OriginAnnotation {
		source.Expansion = &diffcapture.Expansion{
			Side:   provenance.Side,
			Key:    provenance.AnnotationKey,
			Source: provenance.AnnotationSource,
		}
	}
	return diffcapture.Contribution{
		Surface: surface,
		Name:    instanceName,
		Type:    featType,
		Values:  diffcapture.TreeOf(values),
		Infra:   diffcapture.TreeOf(infra),
		Inject:  diffcapture.MappingOf(convertInjectBlock(inject)),
		Source:  source,
		Scope:   diffcapture.Scope{Authority: int(owner.scope.authority), Reach: int(owner.scope.reach)},
	}
}

// mergeContribution folds one attachment contribution into the per-node
// featureResult through a per-pillar per-leaf merge that records
// FieldProvenance for every leaf in both pillars.
//
// One body serves every attachment family. A credential — a Feature whose
// catalog entity carries the feature.aggrega.ai/kind: secret label — lands in
// the same bucket as any other attachment and is merged by the same rules, so
// there is no second precedence semantic for it to drift behind and its
// FeatureRecipe reads .infra and per-leaf provenance exactly as another's
// does. Nothing here reads that label.
//
// Rules:
//
//   - Type-match fatal halt. When an existing entry for instanceName
//     carries a non-empty Type that disagrees with the incoming Type, the
//     merge halts with ErrFeatureTypeMismatch. One instance name across
//     tiers must describe one attachment.
//   - Per-leaf merge per pillar. Every leaf of the incoming values and
//     infra contribution is resolved by mergeLeaf, which applies the
//     origin rule first and the authoring-scope rank second — see the
//     precedence contract on collectNodeFeatures for the rule order and
//     mergeLeaf for each case.
//   - Authored inject merges per-mechanism-per-key with the incoming
//     contribution winning at the delivery key. Scope does not rank
//     inject: the tier sequence also orders the pre-render injection
//     mapping, so a scope-ranked inject would put two orderings on one
//     attachment.
//
// FeatureOrder is appended only on first sight of an attachment instance
// name, so the order vector stays stable across re-merges of the same
// instance. It is the one execution order Phase A and Phase B.6 both follow.
func mergeContribution(
	result *featureResult,
	instanceName string,
	featType string,
	values, infra types.OrderedMap[any],
	inject *types.InjectBlock,
	catalogLookup resolver.CatalogLookup,
	nodeID string,
	provenance featureProvenance,
	owner leafOwner,
) error {
	// resolved_version is the attachment's OWN feature/credential version, not the
	// host component's — resolved once here from the catalog.
	version := featureVersion(catalogLookup, featType)
	// Authored attachment-level inject (the developer's delivery declaration,
	// a provides-key reference resolved against the attachment's own provides)
	// projects into the IR entry; the topology layer carries it only on the
	// Aggregate-side tiers (Release boundary tiers pass nil).
	injectMap := convertInjectBlock(inject)

	existing, exists := result.Features.Get(instanceName)
	if !exists {
		entry := newAttachmentEntry(featType, version, values, infra, injectMap, provenance)
		result.Features.Set(instanceName, entry)
		result.FeatureOrder = append(result.FeatureOrder, instanceName)
		recordLeafOwners(result.leafOwners, instanceName, values, infra, owner)
		return nil
	}

	if existing.Type != "" && featType != "" && existing.Type != featType {
		return cerrors.Wrap(
			ErrFeatureTypeMismatch(),
			cerrors.OpsError,
			cerrors.SourceLocation{Instance: nodeID},
			cerrors.ComposeMessage(ErrFeatureTypeMismatch(), []string{
				fmt.Sprintf("node %q", nodeID),
				fmt.Sprintf("attachment %q", instanceName),
				fmt.Sprintf("existing type %q conflicts with %q", existing.Type, featType),
			}, ""),
		)
	}

	for _, leaf := range types.FlattenLeafSegments(values) {
		mergeLeaf(&existing.Values, &existing.ValuesProvenance, result.leafOwners, instanceName, types.PillarValues, leaf.Segments, leaf.Value, provenance, owner)
	}
	for _, leaf := range types.FlattenLeafSegments(infra) {
		mergeLeaf(&existing.Infra, &existing.InfraProvenance, result.leafOwners, instanceName, types.PillarInfra, leaf.Segments, leaf.Value, provenance, owner)
	}

	// Merge the authored attachment inject per-mechanism-per-key (incoming wins
	// at the delivery key). Only Aggregate-side tiers carry inject; Release tiers
	// pass nil, so this preserves the Aggregate-declared delivery on those merges.
	for mech, keys := range injectMap.All() {
		dst, ok := existing.Inject.Get(mech)
		if !ok {
			dst = types.OrderedMap[string]{}
		}
		for k, v := range keys.All() {
			dst.Set(k, v)
		}
		existing.Inject.Set(mech, dst)
	}

	if featType != "" {
		existing.Type = featType
		if existing.ResolvedVersion == "" {
			existing.ResolvedVersion = version
		}
	}
	result.Features.Set(instanceName, existing)
	return nil
}

// recordLeafOwners stamps the owning contribution onto every leaf of a
// first-sight contribution, so a later broader-scope contribution to the same
// instance can be ranked against it and so a rule asked about the leaf can name
// where it was written. The traversal delegates to types.FlattenLeafSegments — the one
// home for "which leaves does this pillar have" — so it cannot disagree with the
// provenance newAttachmentEntry records over the same leaves.
func recordLeafOwners(
	owners map[scopeKey]leafOwner,
	instance string,
	values, infra types.OrderedMap[any],
	owner leafOwner,
) {
	for _, leaf := range types.FlattenLeafSegments(values) {
		owners[leafKey(instance, types.PillarValues, leaf.Segments)] = owner
	}
	for _, leaf := range types.FlattenLeafSegments(infra) {
		owners[leafKey(instance, types.PillarInfra, leaf.Segments)] = owner
	}
}

// mergeLeaf resolves ownership of one leaf in a pillar tree. segments are the
// leaf's keys from the root of the pillar (["pool"] for a top-level leaf,
// ["ingress", "host"] for a nested one); the pillar values map carries the
// nested OrderedMap tree, and types.SetLeafAtSegments writes the leaf value at
// the terminal position, creating intermediate OrderedMap nodes as needed. A key
// holding a dot is one segment, so it is never mistaken for a nested path. The
// pillar provenance map is keyed by the segments joined on ".", so every leaf
// carries its own FieldProvenance regardless of nesting depth.
//
// # R1 — ORIGIN, and why it outranks every scope rule
//
// Explicit authoring beats annotation-driven expansion at a contested
// leaf, whatever scope either contribution came from. An author who wrote
// the leaf down means it; an annotation is a convenience expansion over
// the same surface, and letting an expansion at a narrower scope silently
// beat an explicit declaration would make the authored file untrustworthy.
// The three cases:
//
//   - Existing explicit, incoming annotation → the explicit leaf stays and
//     the annotation contribution is suppressed silently.
//   - Existing annotation, incoming explicit → the explicit contribution
//     wins, and the suppressed annotation provenance is retained on the
//     winner as OverriddenAnnotation so the advisory lint and the inspect
//     rendering can name what was replaced. Only ONE suppressed
//     contribution is ever retained: a same-origin replacement replaces
//     the provenance wholesale rather than chaining.
//   - Same origin → falls through to the authoring-scope rank below.
//
// # Scope rank — R3 then R4
//
// For a same-origin contest the owning scope decides: the incoming
// contribution takes the leaf unless the scope that already owns it
// outranks the incoming scope, per attachmentScope.outranks. Equal scopes
// do not outrank each other, so same-scope contributions still resolve by
// author order with the later one winning.
//
// The contest is held against every leaf the incoming one would replace, not
// only the one at its own path: a scalar arriving where a mapping holds a leaf
// beneath the same name, or a mapping arriving over a scalar, is ranked against
// that leaf by the same two rules, and takes it only when none of them beats it.
// Where it takes, the leaves it replaced lose their provenance and owners, and
// one suppressed annotation is retained: the one at its own path, else the first
// in the order the pillar's tree holds the leaves.
//
// A leaf with provenance but no recorded owner falls back to the zero
// leafOwner, whose scope outranks nothing — so the incoming contribution
// wins rather than a missing record silently pinning a leaf.
//
// # The site moves with the value, always
//
// Whenever the leaf changes hands the incoming contribution's site replaces the
// outgoing one, and whenever it does not the recorded site is left alone. That
// is not bookkeeping symmetry: the site names the edit that produced what the
// leaf now holds, so a site left behind by a value that moved would point a
// reader at a document whose text does not appear in the build.
func mergeLeaf(
	pillarTree *types.OrderedMap[any],
	pillarProv *types.OrderedMap[types.FieldProvenance],
	owners map[scopeKey]leafOwner,
	instance, pillar string,
	segments []string,
	incomingValue any,
	incomingProv featureProvenance,
	incoming leafOwner,
) {
	if pillarTree.Len() == 0 {
		*pillarTree = types.OrderedMap[any]{}
	}
	if pillarProv.Len() == 0 {
		*pillarProv = types.OrderedMap[types.FieldProvenance]{}
	}
	key := leafKey(instance, pillar, segments)
	heldLeaves := types.FlattenLeafSegments(*pillarTree)
	overlaps := overlappingLeaves(heldLeaves, segments)
	take := func(prov types.FieldProvenance) {
		// A leaf can be a mapping, an empty one being a leaf of its own, and a
		// later contribution writes beneath it in place; kept as it is, it would
		// stay shared with the block it was read from, and that write would reach
		// the block and every other component's attachment taking the leaf from it.
		//
		// Writing a leaf also settles the leaves it overlaps in the tree: a leaf
		// beneath an empty mapping, or beneath a scalar, replaces it with a
		// mapping holding the new leaf, and a mapping arriving over leaves
		// replaces them. The provenance and owner records follow the tree, so
		// every entry pairs with a leaf the pillar holds.
		for _, held := range overlaps {
			pillarProv.Delete(strings.Join(held, "."))
			delete(owners, leafKey(instance, pillar, held))
		}
		types.SetLeafAtSegments(pillarTree, segments, types.CopyTree(incomingValue))
		pillarProv.Set(key.path, prov)
		owners[key] = incoming
	}

	// The incoming leaf is ranked against every leaf it would replace: the one
	// at its own path, then each one it overlaps, so a leaf of another shape
	// holds its place against a lower-ranked contribution exactly as a leaf at
	// the same path does. It takes the leaf only when none of them beats it.
	contested := overlaps
	if slices.ContainsFunc(heldLeaves, func(l types.SegmentLeaf) bool { return slices.Equal(l.Segments, segments) }) {
		contested = slices.Concat([][]string{segments}, overlaps)
	}
	var suppressed *types.FieldProvenance
	for _, held := range contested {
		heldProv, exists := pillarProv.Get(strings.Join(held, "."))
		if !exists {
			continue
		}
		switch {
		case heldProv.Origin == types.OriginExplicit && incomingProv.Origin == types.OriginAnnotation:
			return
		case heldProv.Origin == types.OriginAnnotation && incomingProv.Origin == types.OriginExplicit:
			if suppressed == nil {
				kept := heldProv
				suppressed = &kept
			}
		default:
			if owners[leafKey(instance, pillar, held)].scope.outranks(incoming.scope) {
				return
			}
		}
	}
	newProv := incomingProv.toFieldProvenance()
	newProv.OverriddenAnnotation = suppressed
	take(newProv)
}

// overlappingLeaves returns the segments of the leaves held that a write at
// segments would replace besides the one at segments itself: each ancestor,
// which a write beneath it turns from a leaf into a mapping, and each leaf
// beneath it, which a write over it replaces. They come in tree order. A leaf is
// an ancestor when its segments are a proper prefix of the written ones, whole
// segment by whole segment, so `n` overlaps `n.x` and not `nx`, and the key
// `a.b` overlaps neither `a` nor `a.b` written as two segments.
func overlappingLeaves(held []types.SegmentLeaf, segments []string) [][]string {
	var out [][]string
	for _, leaf := range held {
		if len(leaf.Segments) == len(segments) {
			continue
		}
		shorter, longer := leaf.Segments, segments
		if len(shorter) > len(longer) {
			shorter, longer = longer, shorter
		}
		if slices.Equal(shorter, longer[:len(shorter)]) {
			out = append(out, leaf.Segments)
		}
	}
	return out
}

// fillAttachmentSchemaDefaults materialises every merged attachment's
// schema-declared pillar defaults into that attachment's values and infra, for
// the leaves nothing authored. An authored value always wins and the default
// fills only its omitted siblings, which is the same contract a Component's own
// pillars and a socket's per-edge pillars are filled under — a declared default
// reaches the rendered output rather than being read only by the gate that
// validates against it.
//
// # Why this runs at graph build rather than at rendering
//
// The three inputs converge here and nowhere later: the attachment's resolved
// Feature, that Feature's compiled schema, and the merged pillar maps. The
// rendering side is deliberately free of catalog knowledge, so reaching a
// Feature's schema there would mean carrying the catalog into the render
// context — and then a default would arrive by a route no other pillar's does.
//
// # Why it runs AFTER the whole cascade, and not as a tier
//
// A default is not an authoring act competing for a leaf; it is what stands
// where no authoring act reached. Folded in as a contribution it would enter
// the precedence contest, where mergeLeaf hands a first-sight contribution the
// leaf and lets a later contribution of equal or higher scope take it — so the
// default would be displaceable by scope rank, and worse, could itself displace
// a tier that had not yet been visited. Running it once over the completed
// merge means the question it answers is exactly "did anything supply this
// leaf", which is the question a default is for.
//
// # Why it runs BEFORE the two derivations that follow it
//
// The per-attachment facts derived after this pass include which leaves the
// attachment holds at a path its Feature declares sensitive. A materialised
// default is a datum the graph carries, so a marking read off the pre-fill
// payload would leave a default sitting at a declared-sensitive leaf unnamed —
// the same reasoning that makes a node's own marking read its filled pillars
// rather than the blocks they were built from.
//
// # Why a filled leaf records no provenance
//
// The provenance maps answer which authoring act produced a leaf, and their
// vocabulary is explicit authoring versus annotation-driven expansion. A
// schema default is neither, so stamping either onto a filled leaf would assert
// something nobody wrote — and an attachment whose every leaf came from a
// default would then report itself as explicitly authored. Leaving the record
// absent is the honest answer and is the one every reader of these maps already
// handles: a leaf they hold nothing for reads as naming no authoring act and no
// site, which is what a default is.
//
// # What it refuses
//
// A default declared at a path spelled differently from a leaf written to the
// attachment — the nested path the Feature declares against a key holding a dot
// an author wrote — halts under [ErrAttachmentLeafSpelledTwoWays], because the
// fill would carry both under the one key the dotted spelling names. It is read
// before the fill writes, so no attachment is filled over such a leaf.
func fillAttachmentSchemaDefaults(
	nodeID string,
	result *featureResult,
	compiledFor func(featureType string) (compactform.Schema, bool),
) error {
	for name, entry := range result.Features.All() {
		compiled, ok := compiledFor(entry.Type)
		if !ok {
			if diffcapture.Enabled {
				captureDefaults(result, entry.Type, types.OrderedMap[any]{}, types.OrderedMap[any]{})
			}
			continue
		}
		valueDefaults := compactform.PillarDefaults(compiled, types.PillarValues)
		infraDefaults := compactform.PillarDefaults(compiled, types.PillarInfra)
		if err := result.admitDefaultSpellings(nodeID, name, types.PillarValues, valueDefaults); err != nil {
			return err
		}
		if err := result.admitDefaultSpellings(nodeID, name, types.PillarInfra, infraDefaults); err != nil {
			return err
		}
		if diffcapture.Enabled {
			captureDefaults(result, entry.Type, valueDefaults, infraDefaults)
		}
		changed := false
		if valueDefaults.Len() > 0 {
			entry.Values = mergeSchemaDefaults(entry.Values, valueDefaults)
			changed = true
		}
		if infraDefaults.Len() > 0 {
			entry.Infra = mergeSchemaDefaults(entry.Infra, infraDefaults)
			changed = true
		}
		if changed {
			result.Features.Set(name, entry)
		}
	}
	return nil
}

// captureDefaults copies, into the node's capture, the declared defaults the
// fill read for one Feature type, at the type's first lookup.
func captureDefaults(r *featureResult, featureType string, values, infra types.OrderedMap[any]) {
	c := captureOf(r)
	if _, seen := c.defaults.Get(featureType); seen {
		return
	}
	c.defaults = append(c.defaults, diffcapture.Pair[string, diffcapture.FeatureDefaults]{
		Key:   featureType,
		Value: diffcapture.FeatureDefaults{Values: diffcapture.TreeOf(values), Infra: diffcapture.TreeOf(infra)},
	})
}

// finalizeTopLevelOrigin walks every IRFeatureEntry in the per-node
// result and derives the top-level Origin / AnnotationKey /
// AnnotationSource fields from per-leaf FieldProvenance across both
// pillars. The derivation rule:
//
//   - Every populated leaf has Origin == "explicit" → top-level
//     Origin = "explicit"; AnnotationKey / AnnotationSource empty.
//   - Every populated leaf has Origin == "annotation", same Side,
//     same AnnotationKey, same AnnotationSource → top-level Origin =
//     "annotation"; AnnotationKey + AnnotationSource = that singular
//     value.
//   - Otherwise → top-level Origin = "mixed"; AnnotationKey +
//     AnnotationSource empty (consumers read per-leaf detail from
//     ValuesProvenance / InfraProvenance).
//
// An attachment with no populated leaves keeps the first-sight stamp
// mergeContribution wrote.
func finalizeTopLevelOrigin(result *featureResult) {
	for name, entry := range result.Features.All() {
		if entry.ValuesProvenance.Len() == 0 && entry.InfraProvenance.Len() == 0 {
			// No per-leaf detail to derive from; the first-sight stamp
			// from mergeContribution stands.
			continue
		}
		origin, key, source := deriveTopLevelOrigin(entry.ValuesProvenance, entry.InfraProvenance)
		entry.Origin = origin
		entry.AnnotationKey = key
		entry.AnnotationSource = source
		result.Features.Set(name, entry)
	}
}

// deriveTopLevelOrigin computes the top-level Origin tuple for one
// IRFeatureEntry from its per-leaf provenance maps.
func deriveTopLevelOrigin(values, infra types.OrderedMap[types.FieldProvenance]) (origin types.AttachmentOrigin, key, source string) {
	hasLeaf := false
	var firstAnnotation types.FieldProvenance
	allExplicit := true
	allAnnotation := true
	sameAnnotation := true
	walk := func(m types.OrderedMap[types.FieldProvenance]) {
		for _, fp := range m.All() {
			hasLeaf = true
			if fp.Origin != types.OriginExplicit {
				allExplicit = false
			}
			if fp.Origin != types.OriginAnnotation {
				allAnnotation = false
				sameAnnotation = false
				continue
			}
			if firstAnnotation.Origin == "" {
				firstAnnotation = fp
				continue
			}
			if fp.Side != firstAnnotation.Side ||
				fp.AnnotationKey != firstAnnotation.AnnotationKey ||
				fp.AnnotationSource != firstAnnotation.AnnotationSource {
				sameAnnotation = false
			}
		}
	}
	walk(values)
	walk(infra)
	if !hasLeaf {
		return "", "", ""
	}
	if allExplicit {
		return types.OriginExplicit, "", ""
	}
	if allAnnotation && sameAnnotation {
		return types.OriginAnnotation, firstAnnotation.AnnotationKey, firstAnnotation.AnnotationSource
	}
	return types.OriginMixed, "", ""
}

// finalizeAttachmentFacts walks every IRFeatureEntry in the per-node result and
// completes the facts about the attachment that are properties of declarations
// rather than of the payload: the attached Feature's catalog labels and
// annotations, which declared slot the attachment fills, and the three derived
// sensitivity facts.
//
// It runs after the whole five-tier cascade has folded, for the same reason the
// attachment-conformance gate does: every one of these facts is a property of
// the EFFECTIVE merged attachment, never of a single pre-merge fragment. A
// later tier can replace the attachment's Feature type and can add or replace
// inject delivery keys, so a fact computed on first sight would describe a
// contribution that went on to lose the precedence contest — it would report
// the labels of a Feature the merged attachment no longer names.
//
// The facts:
//
//   - Labels and CatalogAnnotations — the attached Feature's catalog labels and
//     its catalog annotations, each copied verbatim in the entity's own
//     declaration order. Nothing here filters, normalises or rewrites either: a
//     transformed copy would be a second, compiler-shaped version of metadata a
//     catalog author wrote, and a consumer reasoning about that version would be
//     reasoning about something nobody declared. Both come from one resolution
//     of the entity, so the two cannot describe different Features.
//   - Binding — the declared slot the attachment fills, or
//     types.AttachmentBindingFree when it fills none. Left empty when the host
//     Component resolves to no catalog entity, because "fills no declared
//     slot" and "the declared slot set is unknown" are different answers.
//   - Sensitive — true when the merged attachment's Feature declares a sensitive
//     leaf in values, infra or provides, or when the host Component declares its
//     attachment slot of the same name sensitive.
//   - SensitiveInject — the merged inject delivery keys whose referenced
//     provides key the Feature declares sensitive.
//   - SensitivePayloadLeaves — the merged values and infra leaves the
//     attachment's payload carries whose path the Feature declares sensitive.
//
// The three sensitivity facts sit at three units — one whole attachment, one
// inject delivery key, one payload leaf — and each is computed from its own
// inputs. None is derived from another, and in particular the per-attachment
// answer is never spread down to the narrower units: it is true whenever the
// Feature declares sensitivity anywhere, which says nothing about a specific
// delivery key or a specific leaf, so spreading it would assert something false
// about a datum an author left readable.
//
// The slot pairs with the attachment by NAME for both Binding and the slot half
// of Sensitive: an author fills a slot by attaching a Feature under the
// slot's name, so the attachment's instance name IS the slot name. The slot set
// belongs to the NODE's Component, so it is the same set whichever cascade tier
// contributed the attachment.
//
// An attachment a connection carries fills a slot of a different set — the one
// the connection's socket declares on the node's Component — and pairs with it
// by the slot name its connection record carries, since its own instance name is
// the composed one no declared slot carries. Both facts are then read from that
// set exactly as they are read from the Component's own: the same lookup, the
// same reader of the slot's sensitivity declaration, the same free-versus-unknown
// distinction. The connection record is what selects the set; nothing is read
// out of the composed name.
//
// The leaf half of Sensitive reads what the Feature's schema DECLARES, not the
// subset of sensitive leaves this attachment's payload happens to carry a value
// for. Sensitivity is a property of the catalog entity plus the slot it fills,
// so a linter, a guest or a policy can reason about the entity in isolation;
// intersecting with the carried values would make the same field sensitive in
// one build and not another.
//
// SensitivePayloadLeaves does intersect, and the two are not in tension because
// they are answers to different questions. Sensitive answers what the entity is,
// which must not vary by build. SensitivePayloadLeaves answers where this
// build put data, which varies by build necessarily — a leaf is named
// there only because this attachment's payload carries a value at it. Neither
// rule belongs on the other field: intersecting inside Sensitive would make one
// entity sensitive in one build and not another, and declining to intersect
// in SensitivePayloadLeaves would name leaves that carry nothing.
//
// Every input is a declaration or a mapping the compiler itself built. No value
// is inspected, and no meaning is read out of a name: the attachment's name is
// used as an exact key against the declared slot map, nothing more.
// The compiled schema arrives through the caller's memo rather than being
// resolved here, so the declarations this pass reads are the same ones the
// default-materialisation pass filled from. Two independent compiles of one
// Feature would agree on the day they were written, and that agreement is
// exactly what would hide a divergence between a materialised default and the
// marking asked of it.
func finalizeAttachmentFacts(
	result *featureResult,
	topoNode *topology.TopologyNode,
	catalogLookup resolver.CatalogLookup,
	compiledFor func(featureType string) (compactform.Schema, bool),
) {
	if result.Features.Len() == 0 {
		return
	}

	componentType := ""
	if topoNode != nil {
		componentType = topoNode.ComponentType
	}
	ownSlots := newAttachmentSlotSet(ComponentAttachmentSlots(catalogLookup, componentType))
	socketSlots := map[string]attachmentSlotSet{}
	slotFilled := func(name string, entry types.IRFeatureEntry) (attachmentSlotSet, string) {
		if entry.Connection == nil {
			return ownSlots, name
		}
		socket := entry.Connection.Socket
		set, cached := socketSlots[socket]
		if !cached {
			set = newAttachmentSlotSet(resolver.SocketAttachmentSlots(catalogLookup, componentType, socket))
			socketSlots[socket] = set
		}
		return set, entry.Connection.Attachment
	}

	declaredCache := map[string]resolver.SensitiveLeaves{}
	declaredFor := func(featureType string) resolver.SensitiveLeaves {
		if d, cached := declaredCache[featureType]; cached {
			return d
		}
		var declared resolver.SensitiveLeaves
		if compiled, ok := compiledFor(featureType); ok {
			declared = resolver.DeclaredSensitiveLeaves(compiled)
		}
		declaredCache[featureType] = declared
		return declared
	}

	for name, entry := range result.Features.All() {
		declared := declaredFor(entry.Type)
		set, slot := slotFilled(name, entry)

		entry.Labels, entry.CatalogAnnotations = featureCatalogLabelsAndAnnotations(catalogLookup, entry.Type)
		binding, sensitive := set.facts(slot, declared)
		if binding != "" {
			entry.Binding = binding
		}

		marked := deriveInjectSensitivity(entry.Inject, declared.Provides)
		markedLeaves := derivePayloadSensitiveLeaves(entry.Values, entry.Infra, declared)
		if sensitive || marked.Len() > 0 || len(markedLeaves) > 0 {
			// A marked delivery key implies a sensitive provides declaration,
			// and a marked leaf implies a sensitive values or infra
			// declaration; either implies a sensitive attachment. So the
			// second and third terms guard cases the derivation above cannot
			// produce rather than live ones.
			entry.Sensitive = sensitive
			entry.SensitiveInject = marked
			entry.SensitivePayloadLeaves = markedLeaves
		}
		result.Features.Set(name, entry)
	}
}

// featureCatalogLabelsAndAnnotations copies the catalog labels and the catalog
// annotations of one attached Feature into fresh OrderedMaps, each preserving
// the entity's own declaration order.
//
// The two travel together because they come from ONE resolution of ONE entity.
// Resolving the Feature twice — once per map — would be two lookups of one
// entity in one build, and the second could in principle answer differently
// from the first; returning both from one resolution makes "these two maps
// describe the same Feature" structural rather than incidental.
//
// The copy is what keeps the catalog entity immutable from the IR side: an
// aliased map would let a later write to the IR reach back into the loaded
// entity. Nothing is added, dropped or rewritten in either copy — the verbatim
// contract IRFeatureEntry.Labels and IRFeatureEntry.CatalogAnnotations state is
// these two copies and nothing else. In particular there is no filter, no
// prefix rule and no normalisation: a key in an author's own namespace arrives
// exactly as authored, which is the whole point of carrying the metadata rather
// than a judgement about it.
//
// Returns empty maps when the type resolves to no catalog entity, which is the
// same answer an entity declaring neither gives.
func featureCatalogLabelsAndAnnotations(catalogLookup resolver.CatalogLookup, featType string) (labels, annotations types.OrderedMap[string]) {
	if catalogLookup.Feature == nil || featType == "" {
		return labels, annotations
	}
	feat, found := catalogLookup.Feature(featType)
	if !found {
		return labels, annotations
	}
	return copyOrderedStringMap(feat.Metadata.Labels), copyOrderedStringMap(feat.Metadata.Annotations)
}

// deriveInjectSensitivity selects the delivery keys of one merged attachment's
// inject whose referenced provides key the attachment's Feature declares
// sensitive, preserving inject's own mechanism -> delivery key shape and
// carrying the referenced provides key through as the value.
//
// The provides key a delivery key names is read exactly as the delivery pass
// reads it — the mapping's value, verbatim — so the two cannot disagree about
// which declaration a delivery key resolves against.
//
// A `from:` naming a key the Feature's schema does not declare selects nothing
// here. This derivation answers only whether a referenced key is declared
// sensitive, never whether the reference itself is legal; judging the reference
// belongs to the checks over inject references, and a second judgement here
// would be a second home for it.
//
// An attachment declaring no delivery mechanism — the shape a slot takes when
// its Recipe consumes the material internally rather than delivering it to the
// workload — has no delivery key, so the result is empty. That is the honest
// answer rather than a synthesized key: there is nothing delivered to mark.
func deriveInjectSensitivity(inject types.OrderedMap[types.OrderedMap[string]], sensitiveProvides map[string]bool) types.OrderedMap[types.OrderedMap[string]] {
	out := types.OrderedMap[types.OrderedMap[string]]{}
	if inject.Len() == 0 || len(sensitiveProvides) == 0 {
		return out
	}
	for mechanism, deliveries := range inject.All() {
		marked := types.OrderedMap[string]{}
		for deliveryKey, providesKey := range deliveries.All() {
			if sensitiveProvides[providesKey] {
				marked.Set(deliveryKey, providesKey)
			}
		}
		if marked.Len() > 0 {
			out.Set(mechanism, marked)
		}
	}
	return out
}

// derivePayloadSensitiveLeaves selects the leaves one values/infra payload pair
// holds whose path an entity's schema declares sensitive, returning each as its
// pillar-prefixed coordinate.
//
// Each caller passes the payload the graph goes on to carry rather than the
// block it was built from, so a leaf standing at a schema-declared default is
// named alongside one an author wrote.
//
// Its four subjects are the four places the graph carries pillar data: a
// merged attachment's own values and infra, a node's values and infra against
// its Component's declarations, a boundary attachment's infra against its
// Feature's, and a connection's values and infra against the per-edge contract
// the consuming component declares on the socket. The rule joining payload and
// declarations is
// [redact.DeclaredLeaves], asked through [resolver.SensitiveLeaves.Covers] — the
// same rule the label-transform input withholds a node's values by — so this
// function only adapts the declarations to it and decides nothing itself.
//
// Returns nil when the entity declares no sensitive leaf in either pillar, when
// it resolves to no schema at all, or when the payload carries nothing at the
// leaves it does declare.
func derivePayloadSensitiveLeaves(values, infra types.OrderedMap[any], declared resolver.SensitiveLeaves) []string {
	return redact.DeclaredLeaves(values, infra, declared.Covers)
}

// namedFeature pairs an instance name with a FeatureInstance for ordered
// collection, plus the dotted subsystem path of the level that declared it.
//
// scopePath is the declaring level, not the node's own path: a chain walk emits
// an outer subsystem's attachments to every node beneath it, so the two differ
// for any node deeper than the level that declared the attachment. Carried here
// because it is only knowable inside the walk — by the time a contribution has
// been folded, which level supplied it is gone.
type namedFeature struct {
	name      string
	scopePath string
	feat      types.FeatureInstance
}

// namedBoundaryFeature pairs an instance name with a BoundaryFeature, plus the
// path of the boundary that declared it.
//
// scopePath is the declaring boundary, not the node's own: a chain walk emits an
// outer boundary's attachments to every node beneath it, and the per-component
// scan reaches any boundary anywhere in the tree, so the two differ for most
// contributions. Carried here for the reason the subsystem side carries its
// own — it is only knowable inside the walk, and by the time a contribution has
// been folded, which boundary supplied it is gone.
//
// connection is set on an attachment the Release put on one of the component's
// connections — a `features` entry under a per-edge `uses` entry — and names that
// connection; it is nil for an attachment of the component entry's own
// `features` block.
type namedBoundaryFeature struct {
	name       string
	scopePath  string
	feat       types.BoundaryFeature
	connection *types.AttachmentConnection
}

// scopeAttachments is the scope-wide attachments the subsystems of the document
// declaring a node contribute to it — outer scope first, author order within each
// scope, each paired with the scope that declared it — and the rank those
// contributions take on a contested leaf.
//
// It is the one answer to which nodes those scopes reach. The attachment cascade
// reads it, and so does the record of where each attachment a connection came
// from was written, so the two cannot disagree about which nodes hold such an
// attachment.
//
// The document read is the one that declares the node, because a node's subsystem
// path is relative to that document: a module's component in the module's own
// subsystem "tier" carries the path "tier". A component the root Aggregate
// declares reads the root Aggregate's subsystems. A component a module
// contributed reads the module's own document, as flattening loaded it for that
// import, and never the root Aggregate — reading its path against the root would
// hand it whatever the root declares under the same name, an attachment no
// document declared for it.
//
// The rank follows from which document that is. The root's scopes are the
// composing document's shared reach. A module's are a composed document's shared
// reach: below the module's own component attachments, which refine them leaf by
// leaf, and below every declaration the composing document makes, which a module
// cannot defeat by choosing a scope of its own.
//
// A module whose document the composition did not record contributes nothing,
// which is the answer for a composition built without flattening a module.
func scopeAttachments(
	topoNode *topology.TopologyNode,
	topo *topology.TopologyResult,
	root *types.Aggregate,
) ([]namedFeature, attachmentScope) {
	if topoNode == nil || topoNode.SubsystemPath == "" {
		return nil, scopeShared
	}
	if moduleContributed(topoNode) {
		document, ok := topo.ModuleDocument(topoNode.SourceAggregate)
		if !ok {
			return nil, scopeComposedShared
		}
		return collectSubsystemFeatures(document, topoNode.SubsystemPath), scopeComposedShared
	}
	if root == nil {
		return nil, scopeShared
	}
	return collectSubsystemFeatures(types.Normalize(root), topoNode.SubsystemPath), scopeShared
}

// collectSubsystemFeatures implements the per-subsystem cascade level:
// for a node sitting inside a subsystem path like "subsys-a.subsys-b",
// walk the Aggregate's subsystem tree from root toward the leaf, emitting
// every subsystem-level Feature attached at each level in OrderedMap
// author order. Outer subsystems are emitted before inner subsystems, and
// every level of the chain carries the same subsystem-wide scope, so the
// same Feature declared at a deeper level refines one declared at a
// shallower level through the merge's same-scope author-order fall-through.
//
// The path traversal stops short on the first missing path part so that
// a subsystem-path the topology asserts but the resolved Aggregate no
// longer contains (a defensive condition; should not happen on a clean
// pipeline) returns the partial outer-tier list rather than panicking.
func collectSubsystemFeatures(na types.NormalizedAggregate, subsystemPath string) []namedFeature {
	agg := na.Aggregate()
	if subsystemPath == "" {
		return nil
	}
	parts := strings.Split(subsystemPath, ".")

	var result []namedFeature
	current := agg.Spec.Subsystems

	var walked []string
	for _, part := range parts {
		sub, ok := current.Get(part)
		if !ok {
			break
		}
		walked = append(walked, part)
		scopePath := strings.Join(walked, ".")
		// Collect this subsystem's features (author order)
		for fname, feat := range sub.Features.All() {
			result = append(result, namedFeature{name: fname, scopePath: scopePath, feat: feat})
		}
		current = sub.Subsystems
	}

	return result
}

// collectBoundaryWideFeatures implements the per-Release-boundary cascade
// level: for a node sitting inside a Release boundary path, walk the
// boundary tree from root toward the leaf, emitting every boundary-level
// Feature attached at each level in author order. Outer boundaries are
// emitted before inner boundaries — same cascade discipline as the
// per-subsystem level.
//
// Boundary features are typed [types.BoundaryFeature] values decoded
// directly from YAML (Boundary.Features is OrderedMap[BoundaryFeature]).
// Mergeable values are NOT collected here — Release boundaries contribute
// infra-only under the pillar-split rule (values from the Aggregate, infra
// from the Release), which is what keeps the developer and operator scopes
// from ever contesting one leaf. The infra these entries carry is folded in
// by the same per-leaf merge every other tier goes through.
func collectBoundaryWideFeatures(boundaries types.OrderedMap[types.Boundary], boundaryPath string) []namedBoundaryFeature {
	parts := resolver.SplitBoundaryPath(boundaryPath)
	if len(parts) == 0 {
		return nil
	}

	var result []namedBoundaryFeature
	current := boundaries

	var scopePath string
	for _, part := range parts {
		boundary, ok := current.Get(part)
		if !ok {
			break
		}
		scopePath = constraint.JoinBoundaryScope(scopePath, part, boundary.Synthesized)
		// Collect boundary-wide features (author order)
		for fname, bf := range boundary.Features.All() {
			result = append(result, namedBoundaryFeature{name: fname, scopePath: scopePath, feat: bf})
		}
		current = boundary.Boundaries
	}

	return result
}

// collectReleaseComponentFeatures implements the most-specific cascade
// level — boundary entries that name a particular component instance
// directly (rather than cascading boundary-wide). For a given nodeID,
// recursively scan every Release boundary's per-component Features map
// and emit the entries keyed by nodeID. This is the narrowest operator
// scope, so it refines the broader boundary-wide cascade per leaf.
//
// The recursion is unconstrained by boundary path: any boundary anywhere
// in the tree may carry a per-component Features map for nodeID, and all
// of them contribute. As with the boundary-wide level, Features-instance
// payloads here arrive as the same opaque BoundaryFeature shape and
// contribute infra only.
//
// The resolver's Aggregate-versus-Release type-agreement guard runs the same
// descent over the same surface and is deliberately not shared with this one.
// Every occurrence is kept here, in encounter order, because they are merged in
// sequence and the order determines the resulting bytes; that guard folds to a
// name-keyed map because its question is per-name and single-valued. If the two
// are ever unified, the traversal is the part to share — each caller keeps its
// own fold, since collapsing them would change this cascade's output.
func collectReleaseComponentFeatures(boundaries types.OrderedMap[types.Boundary], nodeID string) []namedBoundaryFeature {
	var result []namedBoundaryFeature
	// The visitor has no callback that fails, so the walk cannot.
	_ = types.WalkInstanceTree(boundaries, types.BoundaryTree(), "", struct{}{},
		types.InstanceTreeVisitor[types.Boundary, types.BoundaryComponent, struct{}]{
			Path: constraint.JoinBoundaryScope,
			Enter: func(boundary types.Boundary, _, path string, acc struct{}) struct{} {
				appendBoundaryComponentFeatures(&result, boundary, path, nodeID)
				return acc
			},
		})
	return result
}

// appendBoundaryComponentFeatures appends, for the boundary at path, what its
// entry for nodeID contributes: the entry's own Feature block, then the
// attachments the Release puts on the component's connections, because a
// contribution's own boundary is what a diagnostic about one of its leaves points
// at and the walk is the only place it is known. The path is composed the way the
// boundary axis composes it, so a value taken from here splits back into the
// levels the operator wrote.
//
// Each attachment is an attachment of the consuming component, named by the alias
// and the slot, contributing infra only under the same pillar split, and carrying
// the connection it was written on. A name the Aggregate also lowered from the
// same connection therefore folds into that attachment by the merge every other
// same-named contribution goes through. The set and its order are read from
// [types.BoundaryComponent.ConnectionAttachments], the enumeration the lock-time
// walk reads too.
func appendBoundaryComponentFeatures(result *[]namedBoundaryFeature, boundary types.Boundary, path, nodeID string) {
	components := types.BoundaryComponents(boundary)
	bc, ok := components.Get(nodeID)
	if !ok {
		return
	}
	for fname, feat := range bc.Features.All() {
		*result = append(*result, namedBoundaryFeature{name: fname, scopePath: path, feat: feat})
	}
	for conn, att := range bc.ConnectionAttachments() {
		*result = append(*result, namedBoundaryFeature{
			name:      types.JoinConnectionAttachmentName(conn.Alias, conn.Attachment),
			scopePath: path,
			feat: types.BoundaryFeature{
				Type:        att.Type,
				Description: att.Description,
				Infra:       att.Infra,
			},
			connection: &conn,
		})
	}
}

// buildBoundaryFeaturesProjection projects every Release boundary's Feature
// attachments into the IR, keyed boundary-path -> instance-name (the path is the
// "/"-joined boundary-name chain, the same coordinate `findBoundaryAtPath` and the
// renderer's boundary-FR cascade use). This un-folded projection is the single
// source the lock-time source-descent (`irEntityInfra`) and the render-time
// boundary-FR dispatch both read, so neither re-walks the Release. The per-node
// Tier-4 fold into FeatureValuesMapping (collectBoundaryWideFeatures) is unchanged;
// this projection is additive, for boundary-scope FR source identity + bf.Infra.
//
// It also derives each attachment's per-leaf sensitivity marking, from
// the attached Feature's own declarations, through the one derivation every
// marked surface shares. The catalog is taken as a parameter rather than reached
// for inside, because that is what makes the marking a property of the
// projection: an attachment reaches the graph through this walk or not at all,
// so a boundary shape added later carries the marking without anyone having to
// remember it. A caller with no catalog gets an unmarked projection, which is
// the same answer a Feature declaring nothing gives.
//
// Only the infra pillar is offered to the derivation, because a boundary-level
// attachment authors no values — the Release pillar-split forbids a values block
// at boundary level, and [types.IRBoundaryFeature] has no field for one.
//
// # Declared defaults, and why this surface fills its own
//
// The attached Feature's schema-declared infra defaults materialise here, for
// the keys the boundary authored nothing at. It is the same contract every other
// pillar is filled under — the author wins and the default fills the omitted
// siblings — and it has to be applied here rather than inherited, because a
// boundary-level attachment does not reach the graph through the per-node
// cascade at all: it is projected by this walk and read straight from the
// projection by the boundary-scope dispatch. So the per-node fill cannot reach
// it and a surface that looked covered would render an empty value.
//
// Filling at projection time is also what keeps the two readers of this infra in
// agreement. The rendered artifact and the pinned source identity are both
// resolved against this same field, so a default introduced any later would
// leave a build resolving one source and a pin naming another.
//
// The values pillar is deliberately not filled: there is no field to hold it,
// and the boundary-scope context supplies an empty values pillar by
// construction, so a default materialised for it would be carrying a value
// nothing can read.
//
// # The realization each attachment is bound to
//
// The FeatureRecipe the Manifest binds to each attachment is recorded here too,
// from the binding the caller hands in, by the attachment's instance name and
// its Feature type — the two strings the boundary-scope dispatch binds the same
// attachment by. It is taken as a parameter for the reason the catalog is: an
// attachment reaches the graph through this walk or not at all, so recording it
// here is what keeps every boundary attachment carrying it. A nil binding
// records none.
func buildBoundaryFeaturesProjection(
	boundaries types.OrderedMap[types.Boundary],
	catalogLookup resolver.CatalogLookup,
	realizationOf RealizationBinding,
) types.OrderedMap[types.OrderedMap[types.IRBoundaryFeature]] {
	out := types.OrderedMap[types.OrderedMap[types.IRBoundaryFeature]]{}
	// Memoised per Feature type across the whole walk: the schema compile is
	// uncached, and two boundaries attaching one Feature type read the same
	// answer. The memo's lifetime is this projection, so it cannot outlive the
	// catalog it was read from.
	//
	// The compiled schema is memoised rather than the derived sensitivity,
	// because two readers now need it: the default materialisation below and the
	// marking asked of what that materialisation produced. Compiling once is
	// what makes it structural that the two cannot disagree about what one
	// Feature declares.
	schemaCache := map[string]compactform.Schema{}
	schemaMiss := map[string]bool{}
	compiledFor := func(featureType string) (compactform.Schema, bool) {
		if c, cached := schemaCache[featureType]; cached {
			return c, true
		}
		if schemaMiss[featureType] {
			return nil, false
		}
		compiled, ok := resolver.CompileFeatureSchema(catalogLookup, featureType)
		if !ok {
			schemaMiss[featureType] = true
			return nil, false
		}
		schemaCache[featureType] = compiled
		return compiled, true
	}
	declaredCache := map[string]resolver.SensitiveLeaves{}
	declaredFor := func(featureType string) resolver.SensitiveLeaves {
		if d, cached := declaredCache[featureType]; cached {
			return d
		}
		var declared resolver.SensitiveLeaves
		if compiled, ok := compiledFor(featureType); ok {
			declared = resolver.DeclaredSensitiveLeaves(compiled)
		}
		declaredCache[featureType] = declared
		return declared
	}
	// The visitor has no callback that fails, so the walk cannot.
	_ = types.WalkInstanceTree(boundaries, types.BoundaryTree(), "", struct{}{},
		types.InstanceTreeVisitor[types.Boundary, types.BoundaryComponent, struct{}]{
			Path: constraint.JoinBoundaryScope,
			Enter: func(boundary types.Boundary, _, path string, acc struct{}) struct{} {
				if boundary.Features.Len() > 0 {
					inner := types.OrderedMap[types.IRBoundaryFeature]{}
					for fname, bf := range boundary.Features.All() {
						infra := bf.Infra
						if compiled, ok := compiledFor(bf.Type); ok {
							if defs := compactform.PillarDefaults(compiled, types.PillarInfra); defs.Len() > 0 {
								infra = mergeSchemaDefaults(bf.Infra, defs)
							}
						}
						var realization string
						if realizationOf != nil {
							realization = realizationOf(fname, bf.Type)
						}
						inner.Set(fname, types.IRBoundaryFeature{
							Type:  bf.Type,
							Infra: infra,
							// Marked over the FILLED pillar, not the authored block. A
							// default the schema materialised at a declared-sensitive
							// leaf is a datum the projection carries, so a marking read
							// off the authored block alone would leave it unnamed.
							SensitivePayloadLeaves: derivePayloadSensitiveLeaves(
								types.OrderedMap[any]{}, infra, declaredFor(bf.Type),
							),
							Realization: realization,
						})
					}
					if inner.Len() > 0 {
						out.Set(path, inner)
					}
				}
				return acc
			},
		})
	return out
}
