-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.Flatten
import AggregaModel.Record

/-!
# The attachment cascade

`ofNode` assembles one component's attachments as `collectNodeFeatures` does: the contributions
its tiers write (`contributions`), each folded in turn into the attachment of its name through one
merge (`mergeContribution`), then the defaults the attached Feature's schema declares
(`fillDefaults`), then each attachment's origin (`finalizeOrigin`). `ofComposition` does it for
every component of a composition `Flatten.compose` builds, in the composition's order. Leaves carry
their values, so the result is the attachments the build's graph carries, with each leaf's
provenance. `connections` derives, whole, the connection entries the edge pass reads: the
composition's half through `Flatten.connectionsOf`, and the Release's half from its boundary tree
and each component's boundary path.

## The tiers

The cascade reads the component's declaration in the document that declares it, as flattening
recorded it, the Release's boundary tree, the annotation side table, and the boundary path the
component is placed under. In order:

1. The component's own attachments (`ownContributions`): those its declaration writes, in the order
   written, then those its connections carry, named by the connection's alias and the slot, which
   carry no inject block. A component of the root Aggregate is looked up in the side table under the
   path the Aggregate's annotation expansion files it under (`canonicalPath`) and the empty
   component; a module's component is never looked up. The rank is a component's in the composing
   document, or in a composed one for a module's component.
2. The attachments the subsystems on the component's path declare in that same document, outer to
   inner and each subsystem's in the order written (`scopeContributions`), explicit, at a
   subsystem's rank in the composing or in a composed document.
3. The attachments the Release's boundaries on the component's boundary path declare, outer to
   inner (`boundaryContributions`), infrastructure only, explicit, at a boundary's rank.
4. Every boundary's entry for the component, the whole boundary tree in order
   (`releaseContributions`): the entry's attachments, then those it puts on the component's
   connections, infrastructure only, looked up in the side table under the component's boundary
   path and its identity, at a component's rank.

A side-table entry makes a contribution an annotation's expansion only where its annotation key is
not empty: an entry holding only what a plugin injected leaves an attachment its author wrote
explicit.

A contribution's inject block is the block as written, converted (`convertInject`): per mechanism,
each entry's value where it writes one, else the provides key it names, a key written twice taking
the later entry where the first stands, and a mechanism holding no key dropped.

## The merge

The first contribution of a name opens its attachment with a copy of its trees, a provenance for
each of its leaves, its inject block and its origin. A later one halts the build as
`feature-type-mismatch` (E0013) where the attachment and the contribution each name a Feature type,
and different ones; otherwise each of its leaves merges (`mergeLeaf`), its inject block merges per
mechanism and key with its entry winning, and a type it names replaces the attachment's.

A leaf is ranked against every leaf it would replace: the one at its own segments, each one whose
segments begin its own, and each one beneath it. Explicit authoring beats an expansion, and between
two of one kind the scope decides (`outranks`): authority first, then reach. The leaf is taken only
where none of those beats it; taking it drops the provenance of the leaves it replaces and keeps one
expansion it replaced, the one at its own segments, else the first in the order the pillar holds its
leaves. A leaf's provenance is keyed by its segments joined by `.`.

## What is outside

- Placement: each component's boundary path is an input the record carries. The model does not
  derive which boundary a component sits under.
- Annotation expansion and transforms: the model reads what they wrote, the documents and the side
  table, as the build hands them to the cascade. The side table is an input.
- The facts the catalog gives: each Feature type's declared defaults, the type a contribution
  names, and the components each Component exports, are inputs the record carries.
- The checks over the merged attachments: after the cascade the build checks each merged
  attachment's values and infrastructure against the schema its Feature declares
  (`validateNodeAttachments`), the slot-shape rule over the fills a broader scope contributed
  (`validateContributedFillSlots`), and the attachment socket rule over the dependency blocks an
  entry with no type wrote (`validateInheritedAttachmentSockets`). The model gives the attachments
  and does not ask these rules.
-/

namespace Cascade

open Emission (qualified)
open Flatten (Instance Walked)

/-! ## Surfaces and ranks -/

/-- The surface of a component's own attachment: `constraint.ContributionAggregateComponent`. -/
def componentSurface : String := Flatten.componentSurface

/-- The surface of a subsystem's attachment: `constraint.ContributionSubsystem`. -/
def subsystemSurface : String := Flatten.subsystemSurface

/-- The surface of a boundary's attachment: `constraint.ContributionReleaseBoundary`. -/
def boundarySurface : String := "release-boundary"

/-- The surface of a boundary's entry for a component: `constraint.ContributionReleaseComponent`. -/
def releaseSurface : String := "release-component"

/-- A component's own attachment in a module's document. -/
def composedComponent : ContributionScope := ⟨0, 1⟩

/-- A subsystem's attachment in a module's document. -/
def composedShared : ContributionScope := ⟨0, 0⟩

/-- A subsystem's attachment in the root Aggregate, or a boundary's in the Release. -/
def sharedScope : ContributionScope := ⟨1, 0⟩

/-- A component's own attachment in the root Aggregate, or a boundary's entry for the component. -/
def componentScope : ContributionScope := ⟨1, 1⟩

/-- Whether scope `s` outranks scope `o` for one leaf: the authority decides, and the reach where the
authorities are equal. Equal scopes do not outrank each other. It models
`attachmentScope.outranks`. -/
def outranks (s o : ContributionScope) : Bool :=
  if s.authority = o.authority then decide (o.reach < s.reach)
  else decide (o.authority < s.authority)

/-- Contribution `d` beats contribution `c` at a leaf they contest: an explicit one beats an
expansion, and between two of one kind the one whose scope outranks the other's. -/
def Beats (d c : Contribution) : Prop :=
  (d.source = .explicit ∧ c.source ≠ .explicit) ∨
    ((d.source = .explicit ↔ c.source = .explicit) ∧ outranks d.scope c.scope = true)

/-- Two contributions rank alike: both explicit or both expansions, at one scope. -/
def SameRank (d c : Contribution) : Prop :=
  (d.source = .explicit ↔ c.source = .explicit) ∧ d.scope = c.scope

/-! ## The inject block -/

/-- One mechanism's entries as the merge reads them: each entry's value where it writes one, else
the provides key it names, by delivery key; a key written twice takes the later entry where the
first stands. -/
def convertEntries (es : List InjectEntry) : OMap String :=
  es.foldl (fun m e => match e.value, e.from_ with
    | some v, _ => m.set e.in_ v
    | none, some f => m.set e.in_ f
    | none, none => m) OMap.empty

/-- An inject block as written, converted to the mapping the merge reads: each mechanism in the
order written, a mechanism holding no key dropped. It models `ir.convertInjectBlock`. -/
def convertInject (b : InjectBlock) : Mapping :=
  b.entries.foldl (fun acc me =>
    if (convertEntries me.2).keys.isEmpty then acc else acc.set me.1 (convertEntries me.2)) OMap.empty

/-! ## The side table and the paths it is keyed by -/

/-- The side-table entry under a key. -/
def sideLookup (side : List (ProvenanceKey × ProvenanceRecord)) (k : ProvenanceKey) :
    Option ProvenanceRecord :=
  (side.find? (fun e => e.1 == k)).map (·.2)

/-- What a contribution looked up under `k` is: the expansion of the annotation its side-table entry
names, on the side `sideName`, where the entry names an annotation key, and explicit otherwise. It
models the `ok && record.Expanded()` test. -/
def sourceAt (side : List (ProvenanceKey × ProvenanceRecord)) (k : ProvenanceKey)
    (sideName : String) : ContributionSource :=
  match sideLookup side k with
  | some r => if r.annotationKey = "" then .explicit
    else .expansion sideName r.annotationKey r.annotationSource
  | none => .explicit

/-- The path of a subsystem scope in the Aggregate's annotation keys: `subsystems.<s>` at the top
and `<parent>.subsystems.<s>` below it. -/
def annotationScopePath (parent name : String) : String :=
  if parent = "" then "subsystems." ++ name else parent ++ ".subsystems." ++ name

/-- The path the Aggregate's annotation expansion files a component's entries under, from the
component's subsystem path split on `.` and its name: `<scope>.components.<name>`. It models
`resolver.AggregateAnnotationComponentPath`. -/
def annotationComponentPath (subsystemPath name : String) : String :=
  (subsystemPath.splitOn ".").foldl annotationScopePath "" ++ ".components." ++ name

/-- The path a component's own attachments are looked up under in the side table: none for a
module's component, `components.<id>` for one in no subsystem, else the path the expansion files
it under. It models `aggregateCanonicalPath`. -/
def canonicalPath (module : Bool) (subsystemPath id : String) : String :=
  if module then ""
  else if subsystemPath = "" then "components." ++ id
  else annotationComponentPath subsystemPath id

/-- A boundary path's boundary names, outermost first, split on `/`; the empty path has none. It
models `resolver.SplitBoundaryPath`. -/
def splitBoundaryPath (p : String) : List String := if p = "" then [] else p.splitOn "/"

/-- A scope path's segments, split on `/` and `.`, empty segments dropped. It models
`topology.splitScopePath`. -/
def splitScopePath (p : String) : List String :=
  ((p.splitOn "/").flatMap (·.splitOn ".")).filter (· ≠ "")

/-! ## The tiers -/

/-- Whether a module contributes the component the cascade folds for: its declaring document has a
prefix. It models `moduleContributed`. -/
def isModule (d : Document) : Bool := d.prefix_ != ""

/-- A component's own attachments as the cascade reads them: each attachment its declaration
writes, with its name, type, values and converted inject block, then each attachment its
connections carry, named by the alias and the slot, with no inject block. It models what
`collectAttachments` records for the component. -/
def ownAttachments (c : ComponentDecl) : List (String × String × Tree × Mapping) :=
  c.features.entries.map (fun e => (e.1, e.2.type, e.2.values, convertInject e.2.inject)) ++
    c.connectionAttachments.map (fun a =>
      (Flatten.connectionAttachmentName a.alias a.slot, a.type, a.values, OMap.empty))

/-- The contributions of a component's own attachments: values, at a component's rank, each an
expansion where the side table says so under the component's canonical path. -/
def ownContributions (side : List (ProvenanceKey × ProvenanceRecord)) (d : Document) (id : String)
    (i : Instance) : List Contribution :=
  (ownAttachments i.decl).map (fun a =>
    { surface := componentSurface, name := a.1, type := a.2.1, values := a.2.2.1,
      infra := .mapping [], inject := a.2.2.2,
      source := if canonicalPath (isModule d) i.subsystemPath id = "" then .explicit
        else sourceAt side ⟨canonicalPath (isModule d) i.subsystemPath id, "", a.1⟩ "aggregate",
      scope := if isModule d then composedComponent else componentScope })

/-- The subsystems a list of segments names, walked down from `subs`, outer first: each segment's
subsystem among the current ones, until a segment names none. -/
def subsystemsAlong : List (String × Subsystem) → List String → List Subsystem
  | _, [] => []
  | subs, p :: ps =>
    match OMap.lookup p subs with
    | none => []
    | some s => s :: subsystemsAlong s.subsystems ps

/-- The subsystems on a component's subsystem path in the document that declares it, outer to
inner: the path split on `.` and walked down from the document's top. A component in no subsystem
has none. -/
def subsystemsOnPath (d : Document) (i : Instance) : List Subsystem :=
  if i.subsystemPath = "" then [] else subsystemsAlong d.subsystems (i.subsystemPath.splitOn ".")

/-- The contributions of the attachments the subsystems on the component's path declare, outer to
inner, each subsystem's in the order written: values, explicit, at a subsystem's rank in the
composing document, or in a composed one for a module's component. It models `scopeAttachments`
and `collectSubsystemFeatures`. -/
def scopeContributions (d : Document) (i : Instance) : List Contribution :=
  (subsystemsOnPath d i).flatMap (fun s => s.features.entries.map (fun e =>
    { surface := subsystemSurface, name := e.1, type := e.2.type, values := e.2.values,
      infra := .mapping [], inject := convertInject e.2.inject, source := .explicit,
      scope := if isModule d then composedShared else sharedScope }))

/-- The boundaries a list of names names, walked down from `bs`, outer first: each name's boundary
among the current ones, until a name names none. -/
def boundariesAlong : List (String × Boundary) → List String → List Boundary
  | _, [] => []
  | bs, p :: ps =>
    match OMap.lookup p bs with
    | none => []
    | some b => b :: boundariesAlong b.boundaries ps

/-- The boundaries on a boundary path, outer to inner. -/
def boundariesOnPath (R : ReleaseTree) (bp : String) : List Boundary :=
  boundariesAlong R.boundaries (splitBoundaryPath bp)

/-- The contributions of the attachments the boundaries on the component's boundary path declare,
outer to inner, each boundary's in the order written: infrastructure, explicit, at a boundary's
rank. A component placed under no boundary has none. It models `collectBoundaryWideFeatures`. -/
def boundaryContributions (R : ReleaseTree) (bp : String) : List Contribution :=
  (boundariesOnPath R bp).flatMap (fun b => b.features.entries.map (fun e =>
    { surface := boundarySurface, name := e.1, type := e.2.type, values := .mapping [],
      infra := e.2.infra, inject := OMap.empty, source := .explicit, scope := sharedScope }))

mutual

/-- Every boundary of a list and the boundaries nested in each, each before those nested in it, in
the order written. It models the descent `types.WalkInstanceTree` makes for
`collectReleaseComponentFeatures`. -/
def allBoundaries : List (String × Boundary) → List Boundary
  | [] => []
  | (_, b) :: rest => boundaryAndBelow b ++ allBoundaries rest

/-- A boundary, then every boundary nested in it. -/
def boundaryAndBelow : Boundary → List Boundary
  | ⟨syn, f, c, subs⟩ => ⟨syn, f, c, subs⟩ :: allBoundaries subs

end

/-- What a boundary's entry for a component declares as attachments: its own, then those on the
component's connections, named by the alias and the slot; each with its name, type and
infrastructure. -/
def entryAttachments (bc : BoundaryComponent) : List (String × String × Tree) :=
  bc.features.entries.map (fun e => (e.1, e.2.type, e.2.infra)) ++
    bc.connectionAttachments.map (fun a =>
      (Flatten.connectionAttachmentName a.alias a.slot, a.type, a.infra))

/-- The contributions of every boundary's entry for the component `id`, the whole tree in order:
infrastructure, at a component's rank, each an expansion where the side table says so under the
component's boundary path `bp` and its identity. It models `collectReleaseComponentFeatures`. -/
def releaseContributions (side : List (ProvenanceKey × ProvenanceRecord)) (R : ReleaseTree)
    (bp id : String) : List Contribution :=
  (allBoundaries R.boundaries).flatMap (fun b =>
    match b.components.get? id with
    | none => []
    | some bc => (entryAttachments bc).map (fun a =>
      { surface := releaseSurface, name := a.1, type := a.2.1, values := .mapping [],
        infra := a.2.2, inject := OMap.empty, source := sourceAt side ⟨bp, id, a.1⟩ "release",
        scope := componentScope }))

/-- What the cascade reads besides the documents: the Release's boundary tree, the side table, the
Feature defaults by type, and each component's boundary path. -/
structure Inputs where
  /-- The Release's boundary tree. -/
  release : ReleaseTree
  /-- The side table, by key. -/
  sideTable : List (ProvenanceKey × ProvenanceRecord)
  /-- The defaults each Feature type declares. -/
  defaults : OMap FeatureDefaults
  /-- The boundary path each component is placed under. -/
  boundaryPath : String → String

/-- Every contribution to the component `id`, declared by `i` in document `d`, in the cascade's
order: its own attachments, its subsystems', its boundaries', and every boundary's entry for it. It
models the tier walk of `collectNodeFeatures`. -/
def contributions (I : Inputs) (id : String) (d : Document) (i : Instance) : List Contribution :=
  ownContributions I.sideTable d id i ++ scopeContributions d i ++
    boundaryContributions I.release (I.boundaryPath id) ++
    releaseContributions I.sideTable I.release (I.boundaryPath id) id

/-! ## The merge -/

/-- The provenance a contribution stamps on each leaf it writes: explicit, or the expansion with its
side, key and source; it records no leaf it replaced. It models `featureProvenance.toFieldProvenance`. -/
def provenanceOf : ContributionSource → Provenance
  | .explicit =>
    { origin := "explicit", side := "", annotationKey := "", annotationSource := "",
      overridden := none }
  | .expansion side key source =>
    { origin := "annotation", side, annotationKey := key, annotationSource := source,
      overridden := none }

/-- One pillar of an attachment as the merge builds it: its mapping, the provenance of each leaf by
its segments joined by `.`, and the scope of the contribution owning each leaf by its segments. -/
structure PillarState where
  /-- The pillar's mapping. -/
  tree : List (String × Tree)
  /-- Each leaf's provenance, by its segments joined by `.`. -/
  prov : OMap Provenance
  /-- The scope of the contribution owning each leaf, by its segments. -/
  owners : List String → Option ContributionScope

/-- How the merge settles the leaves a write contests, in order: `none` where one of them beats the
incoming contribution, else the first expansion an explicit write replaces, if any. A leaf with no
provenance is passed over, and one with no owner ranks as the zero scope. -/
def contest (P : PillarState) (π : Provenance) (σ : ContributionScope) :
    List (List String) → Option (Option Provenance)
  | [] => some none
  | h :: hs =>
    match P.prov.get? (Tree.joinPath h) with
    | none => contest P π σ hs
    | some hp =>
      if hp.origin = "explicit" ∧ π.origin = "annotation" then none
      else if hp.origin = "annotation" ∧ π.origin = "explicit" then
        (contest P π σ hs).map (fun _ => some hp)
      else if outranks ((P.owners h).getD ⟨0, 0⟩) σ then none
      else contest P π σ hs

/-- The leaves a write at `q` replaces besides the one at `q`, in the order the pillar holds them:
those whose segments begin `q`'s and those whose segments `q`'s begin. It models
`overlappingLeaves`. -/
def overlapping (held : List (List String)) (q : List String) : List (List String) :=
  held.filter (fun h => h.length != q.length && (h.isPrefixOf q || q.isPrefixOf h))

/-- The segments of every leaf a pillar holds, in the order it holds them. -/
def heldPaths (P : PillarState) : List (List String) := (Tree.entriesLeaves P.tree).map Prod.fst

/-- The leaves a write at `q` is ranked against: the one at `q`, where the pillar holds one, then
each leaf it overlaps, in the order the pillar holds them. -/
def contested (P : PillarState) (q : List String) : List (List String) :=
  if (heldPaths P).contains q then q :: overlapping (heldPaths P) q
  else overlapping (heldPaths P) q

/-- A leaf written into a pillar: the leaves it overlaps lose their provenance and owners, and it
takes its contribution's provenance, recording the expansion it replaced, if any, and its scope. -/
def take (π : Provenance) (σ : ContributionScope) (P : PillarState) (leaf : List String × Tree)
    (suppressed : Option Provenance) : PillarState :=
  { tree := Tree.setAt leaf.1 leaf.2 P.tree,
    prov := ((overlapping (heldPaths P) leaf.1).foldl (fun m h => m.delete (Tree.joinPath h))
      P.prov).set (Tree.joinPath leaf.1) { π with overridden := suppressed },
    owners := fun r => if r = leaf.1 then some σ
      else if r ∈ overlapping (heldPaths P) leaf.1 then none else P.owners r }

/-- One leaf of a contribution with provenance `π` and scope `σ` merged into a pillar. It is ranked
against the leaf at its own segments, where the pillar holds one, and each leaf it overlaps; where
none beats it, it is written (`take`). It models `mergeLeaf`. -/
def mergeLeaf (π : Provenance) (σ : ContributionScope) (P : PillarState)
    (leaf : List String × Tree) : PillarState :=
  match contest P π σ (contested P leaf.1) with
  | none => P
  | some suppressed => take π σ P leaf suppressed

/-- The pillar a first contribution opens: its tree, its provenance at each leaf, and its scope
owning each leaf. It models the pillar half of `newAttachmentEntry` and `recordLeafOwners`. -/
def freshPillar (π : Provenance) (σ : ContributionScope) (t : Tree) : PillarState :=
  { tree := Tree.entriesOf t,
    prov := (Tree.flattenLeaves t).foldl (fun m l => m.set l.1 π) OMap.empty,
    owners := fun r => if (Tree.flattenLeafSegments t).any (fun l => l.1 == r) then some σ
      else none }

/-- A contribution's leaves of one pillar merged in turn, in the order its tree holds them. -/
def mergePillar (π : Provenance) (σ : ContributionScope) (P : PillarState) (t : Tree) :
    PillarState :=
  (Tree.flattenLeafSegments t).foldl (mergeLeaf π σ) P

/-- An inject mapping merged into another, per mechanism and key, the incoming entry winning; a
mechanism the attachment does not hold is appended. -/
def mergeInject (acc inc : Mapping) : Mapping :=
  inc.entries.foldl (fun a me =>
    a.set me.1 (me.2.entries.foldl (fun m kv => m.set kv.1 kv.2) ((a.get? me.1).getD OMap.empty)))
    acc

/-- One attachment as the merge builds it: its Feature type, its two pillars, its inject mapping,
and the origin, annotation key and annotation source of the contribution that opened it. -/
structure Held where
  /-- The Feature type. -/
  type : String
  /-- The `values` pillar. -/
  values : PillarState
  /-- The `infra` pillar. -/
  infra : PillarState
  /-- The inject mapping. -/
  inject : Mapping
  /-- The origin of the contribution that opened it. -/
  origin : String
  /-- The annotation key of the contribution that opened it. -/
  annotationKey : String
  /-- The annotation source of the contribution that opened it. -/
  annotationSource : String

/-- The attachment a contribution opens. It models `newAttachmentEntry`. -/
def fresh (c : Contribution) : Held :=
  { type := c.type,
    values := freshPillar (provenanceOf c.source) c.scope c.values,
    infra := freshPillar (provenanceOf c.source) c.scope c.infra,
    inject := c.inject, origin := (provenanceOf c.source).origin,
    annotationKey := (provenanceOf c.source).annotationKey,
    annotationSource := (provenanceOf c.source).annotationSource }

/-- Whether a contribution's Feature type clashes with its attachment's: both name one, and
different ones. -/
def clashes (h : Held) (c : Contribution) : Bool := h.type != "" && c.type != "" && h.type != c.type

/-- A contribution merged into the attachment it names: its leaves pillar by pillar, its inject
block per mechanism and key, and its Feature type where it names one. -/
def mergeInto (h : Held) (c : Contribution) : Held :=
  { h with
    type := if c.type = "" then h.type else c.type,
    values := mergePillar (provenanceOf c.source) c.scope h.values c.values,
    infra := mergePillar (provenanceOf c.source) c.scope h.infra c.infra,
    inject := mergeInject h.inject c.inject }

/-- One contribution folded into a component's attachments: the first of its name opens one, and a
later one merges into it, or halts the build as `feature-type-mismatch` (E0013), `none`, where the
two name different Feature types. It models `mergeContribution`. -/
def mergeContribution (m : OMap Held) (c : Contribution) : Option (OMap Held) :=
  match m.get? c.name with
  | none => some (m.set c.name (fresh c))
  | some h => if clashes h c then none else some (m.set c.name (mergeInto h c))

/-- The defaults a Feature type declares, two empty trees for a type the table does not hold. -/
def defaultsOf (D : OMap FeatureDefaults) (t : String) : FeatureDefaults :=
  (D.get? t).getD { values := .mapping [], infra := .mapping [] }

/-- One pillar with its defaults filled, where the defaults hold a leaf at all. -/
def fillPillar (tree : List (String × Tree)) (defaults : Tree) : Tree :=
  if (Tree.entriesOf defaults).isEmpty then .mapping tree
  else Tree.mergeDefaults (.mapping tree) defaults

/-- An attachment's two pillars with the defaults its Feature type declares filled into the leaves
nothing wrote. It models `fillAttachmentSchemaDefaults`. -/
def fillDefaults (D : OMap FeatureDefaults) (h : Held) : Tree × Tree :=
  (fillPillar h.values.tree (defaultsOf D h.type).values,
    fillPillar h.infra.tree (defaultsOf D h.type).infra)

/-- The origin, annotation key and annotation source the provenance of an attachment's leaves
gives, values then infrastructure: explicit where every leaf is, the expansion where every leaf
comes from one (one side, key and source), mixed otherwise. It models `deriveTopLevelOrigin`. -/
def deriveOrigin : List Provenance → String × String × String
  | [] => ("", "", "")
  | p :: ps =>
    if (p :: ps).all (fun q => q.origin == "explicit") then ("explicit", "", "")
    else if (p :: ps).all (fun q => q.origin == "annotation" && q.side == p.side &&
        q.annotationKey == p.annotationKey && q.annotationSource == p.annotationSource) then
      ("annotation", p.annotationKey, p.annotationSource)
    else ("mixed", "", "")

/-- The provenance of an attachment's leaves, values then infrastructure, each in the order its map
holds them. -/
def Held.provenances (h : Held) : List Provenance :=
  h.values.prov.entries.map (·.2) ++ h.infra.prov.entries.map (·.2)

/-- An attachment's origin, annotation key and annotation source: derived from its leaves'
provenance, or the opening contribution's where it has no leaf provenance. It models
`finalizeTopLevelOrigin`. -/
def finalizeOrigin (h : Held) : String × String × String :=
  if h.provenances.isEmpty then (h.origin, h.annotationKey, h.annotationSource)
  else deriveOrigin h.provenances

/-- An attachment as the cascade leaves it, in the record's layout. -/
def entryOf (D : OMap FeatureDefaults) (h : Held) : CascadeEntry :=
  { type := h.type, values := (fillDefaults D h).1, infra := (fillDefaults D h).2,
    inject := h.inject, valuesProvenance := h.values.prov, infraProvenance := h.infra.prov,
    origin := (finalizeOrigin h).1, annotationKey := (finalizeOrigin h).2.1,
    annotationSource := (finalizeOrigin h).2.2 }

/-- A component's attachments from its contributions, in the order given, or `none` where the fold
halts with `feature-type-mismatch` (E0013). -/
def run (cs : List Contribution) (D : OMap FeatureDefaults) : Option (OMap CascadeEntry) :=
  (cs.foldlM mergeContribution OMap.empty).map (fun m => m.map (fun _ h => entryOf D h))

/-- Names in the order they are first seen, each once: the order `mergeContribution` appends an
attachment's name to `FeatureOrder` in, on its first contribution. -/
def firstSight (names : List String) : List String :=
  names.foldl (fun acc n => if n ∈ acc then acc else acc ++ [n]) []

/-- What the cascade does for the component `id`, declared by `i` in document `d`: its boundary
path, every contribution, the attachments, and the order their names were first seen in; `none`
where the cascade halts with `feature-type-mismatch` (E0013). It models `collectNodeFeatures`. -/
def ofNode (I : Inputs) (id : String) (d : Document) (i : Instance) : Option CascadeNode :=
  (run (contributions I id d i) I.defaults).map (fun A =>
    { boundaryPath := I.boundaryPath id, contributions := contributions I id d i, attachments := A,
      order := firstSight ((contributions I id d i).map (·.name)) })

/-- What the cascade does for every component of a composition, in the composition's order. -/
def ofComposition (w : Walked) (I : Inputs) : List (String × Option CascadeNode) :=
  w.nodes.entries.map (fun e => (e.1, ofNode I e.1 e.2.1 e.2.2))

/-! ## What the theorems speak of -/

/-- The pillar of an attachment a statement is about. -/
inductive Pillar where
  /-- The `values` pillar, which the Aggregate's tiers write. -/
  | values
  /-- The `infra` pillar, which the Release's tiers write. -/
  | infra

/-- A contribution's tree in the pillar. -/
def Pillar.of : Pillar → Contribution → Tree
  | .values, c => c.values
  | .infra, c => c.infra

/-- A merged attachment's tree in the pillar. -/
def Pillar.merged : Pillar → CascadeEntry → Tree
  | .values, e => e.values
  | .infra, e => e.infra

/-- A merged attachment's leaf provenance in the pillar. -/
def Pillar.provenance : Pillar → CascadeEntry → OMap Provenance
  | .values, e => e.valuesProvenance
  | .infra, e => e.infraProvenance

/-- A Feature's declared defaults in the pillar. -/
def Pillar.defaults : Pillar → FeatureDefaults → Tree
  | .values, d => d.values
  | .infra, d => d.infra

/-- The contributions to the attachment `name`, in order. -/
def toName (cs : List Contribution) (name : String) : List Contribution :=
  cs.filter (fun c => c.name == name)

/-- The segments of a tree's leaves. -/
def paths (t : Tree) : List (List String) := (Tree.flattenLeafSegments t).map Prod.fst

/-- The segments of every leaf the contributions to the attachment `name` write in the pillar. -/
def written (cs : List Contribution) (name : String) (p : Pillar) : List (List String) :=
  (toName cs name).flatMap (fun c => paths (p.of c))

/-- The entry for a mechanism and delivery key that the last of `L` writing one holds. -/
def lastInject (L : List Contribution) (mech key : String) : Option String :=
  L.foldl (fun acc c => ((c.inject.get? mech).bind (·.get? key)).or acc) none

/-- A contribution is an annotation's expansion only where the side table holds, under `key`, an
entry naming an annotation key, and then it is that annotation's expansion on the side
`sideName`. -/
def ExpandedOnlyAt (side : List (ProvenanceKey × ProvenanceRecord)) (c : Contribution)
    (key : ProvenanceKey) (sideName : String) : Prop :=
  ∀ s k src, c.source = .expansion s k src →
    s = sideName ∧ ∃ r, sideLookup side key = some r ∧ r.annotationKey = k ∧ k ≠ "" ∧
      r.annotationSource = src

/-- A contribution to the component `id`, declared by `i` in document `d`, is declared for it: an
attachment of its own block; one a subsystem on its path in that document declares; one a boundary
on its boundary path declares; or one a boundary's entry keyed by its identity declares. Each
carries what the declaration writes, at its tier's surface and rank, and is an annotation's
expansion only where the side table holds its key: the component's canonical path for its own
block, never for a module's component, and its boundary path and identity for a boundary's
entry. -/
def Declared (I : Inputs) (id : String) (d : Document) (i : Instance) (c : Contribution) : Prop :=
  (c.surface = componentSurface ∧ c.infra = .mapping [] ∧
    c.scope = (if isModule d then composedComponent else componentScope) ∧
    (∃ a ∈ ownAttachments i.decl,
      c.name = a.1 ∧ c.type = a.2.1 ∧ c.values = a.2.2.1 ∧ c.inject = a.2.2.2) ∧
    ExpandedOnlyAt I.sideTable c ⟨canonicalPath (isModule d) i.subsystemPath id, "", c.name⟩
      "aggregate" ∧
    (isModule d = true → c.source = .explicit)) ∨
  (c.surface = subsystemSurface ∧ c.source = .explicit ∧ c.infra = .mapping [] ∧
    c.scope = (if isModule d then composedShared else sharedScope) ∧
    ∃ s ∈ subsystemsOnPath d i, ∃ a ∈ s.features.entries,
      c.name = a.1 ∧ c.type = a.2.type ∧ c.values = a.2.values ∧
        c.inject = convertInject a.2.inject) ∨
  (c.surface = boundarySurface ∧ c.source = .explicit ∧ c.values = .mapping [] ∧
    c.inject = OMap.empty ∧ c.scope = sharedScope ∧
    ∃ b ∈ boundariesOnPath I.release (I.boundaryPath id), ∃ a ∈ b.features.entries,
      c.name = a.1 ∧ c.type = a.2.type ∧ c.infra = a.2.infra) ∨
  (c.surface = releaseSurface ∧ c.values = .mapping [] ∧ c.inject = OMap.empty ∧
    c.scope = componentScope ∧
    (∃ b ∈ allBoundaries I.release.boundaries, ∃ bc, b.components.get? id = some bc ∧
      ∃ a ∈ entryAttachments bc, c.name = a.1 ∧ c.type = a.2.1 ∧ c.infra = a.2.2) ∧
    ExpandedOnlyAt I.sideTable c ⟨I.boundaryPath id, id, c.name⟩ "release")

/-! ## The connections the Release declares -/

/-- The connection entries of the attachments the Release declares along a component's boundary
path, outer to inner: at each boundary, its attachments, then those of its entry for the component.
It models `topology.boundaryFeatureUses`. -/
def boundaryUses (R : ReleaseTree) (bp id : String) : List FU :=
  (boundariesAlong R.boundaries (splitScopePath bp)).flatMap (fun b =>
    b.features.entries.map (fun e =>
      ({ type := e.2.type, instance_ := e.1, surface := boundarySurface, uses := e.2.uses } : FU)) ++
    match b.components.get? id with
    | none => []
    | some bc => bc.features.entries.map (fun e =>
      ({ type := e.2.type, instance_ := e.1, surface := releaseSurface, uses := e.2.uses } : FU)))

/-- The Release's own connection entries for a component: those of the outermost boundary on its
boundary path whose entry for the component declares any, and none where no entry does. It models
`topology.releaseComponentUses`. -/
def releaseUses (R : ReleaseTree) (bp id : String) : OMap (OMap ReleaseEntry) :=
  ((boundariesAlong R.boundaries (splitScopePath bp)).filterMap (fun b =>
    match b.components.get? id with
    | some bc => if bc.uses.keys.isEmpty then none else some bc.uses
    | none => none)).headD OMap.empty

/-- The Release's half of each component's connection entries, by identity: the entries of the
attachments its boundaries apply to the component, and its own entries for it; beside them
`exported`, what each component's Component exports. -/
def releaseHalves (w : Walked) (R : ReleaseTree) (bp : String → String)
    (exported : OMap (OMap ExportedComponent)) : Connections :=
  { nodes := w.nodes.keys.map (fun id =>
      { id, prefix_ := "", component := OMap.empty, attachments := [], scope := [],
        boundary := boundaryUses R (bp id) id, release := releaseUses R (bp id) id }),
    exports := OMap.empty, exportWriters := OMap.empty, pruned := [],
    exportedComponents := exported }

/-- The connection entries the edge pass reads, derived whole: the composition's half from the
documents and the Release's half from its boundary tree and each component's boundary path. What each
component's Component exports is an input, `exported`: the catalog gives it. -/
def connections (w : Walked) (R : ReleaseTree) (bp : String → String)
    (exported : OMap (OMap ExportedComponent)) : Connections :=
  Flatten.connectionsOf w (releaseHalves w R bp exported)

/-! ## Examples

Each check computes over literal inputs; they run during the build. -/

/-- A text leaf. -/
private def txt (s : String) : Tree := .leaf (Lean.Json.str s)

/-- A mapping of text leaves. -/
private def leaves (pairs : List (String × String)) : Tree :=
  .mapping (pairs.map (fun kv => (kv.1, txt kv.2)))

/-- The Feature type the examples attach. -/
private def backupType : String := "f/backup:1.0.0"

/-- A contribution to the attachment `backup` from a surface, at a rank, with a source, writing the
given values and infrastructure. -/
private def backupAt (surface : String) (scope : ContributionScope) (source : ContributionSource)
    (values infra : Tree) : Contribution :=
  { surface, name := "backup", type := backupType, values, infra, inject := OMap.empty, source,
    scope }

/-- An expansion of the annotation `backup` on a side. -/
private def expandedOn (side : String) : ContributionSource := .expansion side "backup" "doc.yaml"

/-- The attachment `backup` the cascade leaves, with no defaults declared. -/
private def backupOf (cs : List Contribution) : Option CascadeEntry :=
  (run cs OMap.empty).bind (·.get? "backup")

-- An expansion alone: the attachment's origin is the annotation's, with its key and source.
#guard (backupOf [backupAt componentSurface componentScope (expandedOn "aggregate")
    (leaves [("schedule", "daily")]) (.mapping [])]).map
    (fun e => (e.origin, e.annotationKey, e.annotationSource)) =
  some ("annotation", "backup", "doc.yaml")

-- An authored attachment alone is explicit.
#guard (backupOf [backupAt componentSurface componentScope .explicit (leaves [("schedule", "daily")])
    (.mapping [])]).map (·.origin) = some "explicit"

-- Both on one attachment: the Aggregate writes its values, and the Release's expansion of the key
-- writes its infrastructure, so it is mixed.
#guard (backupOf [backupAt componentSurface componentScope .explicit (leaves [("schedule", "daily")])
      (.mapping []),
    backupAt releaseSurface componentScope (expandedOn "release") (.mapping [])
      (leaves [("retention", "7d")])]).map (·.origin) = some "mixed"

-- Two expansions of one key, one on each side, are mixed, though no leaf is explicit.
#guard (backupOf [backupAt componentSurface componentScope (expandedOn "aggregate")
      (leaves [("schedule", "daily")]) (.mapping []),
    backupAt releaseSurface componentScope (expandedOn "release") (.mapping [])
      (leaves [("retention", "7d")])]).map (·.origin) = some "mixed"

-- Explicit authoring takes a leaf from an expansion whatever its scope: a subsystem writes the leaf
-- an expansion on the component wrote, and the expansion it replaced is recorded.
#guard (backupOf [backupAt componentSurface componentScope (expandedOn "aggregate")
      (leaves [("schedule", "daily")]) (.mapping []),
    backupAt subsystemSurface sharedScope .explicit (leaves [("schedule", "weekly")])
      (.mapping [])]).map (fun e => (e.values == leaves [("schedule", "weekly")], e.origin,
        Option.map (·.origin) ((e.valuesProvenance.get? "schedule").bind (·.overridden)))) =
  some (true, "explicit", some "annotation")

-- An expansion takes no leaf an explicit attachment wrote, whatever its scope.
#guard (backupOf [backupAt boundarySurface sharedScope .explicit (.mapping [])
      (leaves [("retention", "7d")]),
    backupAt releaseSurface componentScope (expandedOn "release") (.mapping [])
      (leaves [("retention", "30d")])]).map (fun e => (e.infra == leaves [("retention", "7d")], e.origin)) =
  some (true, "explicit")

-- An attachment with no leaf keeps the origin of the contribution that first named it.
#guard (backupOf [backupAt componentSurface componentScope (expandedOn "aggregate") (.mapping [])
    (.mapping [])]).map (·.origin) = some "annotation"

-- Two contributions of one name writing different Feature types halt; one writing none does not.
#guard (run [backupAt componentSurface componentScope .explicit (.mapping []) (.mapping []),
    { backupAt boundarySurface sharedScope .explicit (.mapping []) (.mapping []) with
      type := "f/other:1.0.0" }] OMap.empty).isNone
#guard (backupOf [backupAt componentSurface componentScope .explicit (.mapping []) (.mapping []),
    { backupAt boundarySurface sharedScope .explicit (.mapping []) (.mapping []) with type := "" }]).map
    (fun e => (e.type, e.origin)) = some (backupType, "explicit")

-- Between two explicit contributions the scope decides: the root Aggregate's component scope keeps
-- a leaf from its subsystems', and the Release's entry for the component takes a leaf from a
-- boundary's.
#guard (backupOf [backupAt componentSurface componentScope .explicit (leaves [("schedule", "daily")])
      (.mapping []),
    backupAt subsystemSurface sharedScope .explicit (leaves [("schedule", "weekly")])
      (.mapping [])]).map (·.values == leaves [("schedule", "daily")]) = some true
#guard (backupOf [backupAt boundarySurface sharedScope .explicit (.mapping [])
      (leaves [("retention", "7d")]),
    backupAt releaseSurface componentScope .explicit (.mapping []) (leaves [("retention", "30d")])]).map
    (·.infra == leaves [("retention", "30d")]) = some true

-- No leaf of a lower rank displaces a higher one of another shape: a subsystem's `n` against the
-- component's `n.x`, its `n.x` against the component's `n`, and its `n.x` against the component's
-- empty mapping `n`.
#guard (backupOf [backupAt componentSurface componentScope .explicit
      (.mapping [("n", leaves [("x", "own")])]) (.mapping []),
    backupAt subsystemSurface sharedScope .explicit (leaves [("n", "scope")]) (.mapping [])]).map
    (·.values == .mapping [("n", leaves [("x", "own")])]) = some true
#guard (backupOf [backupAt componentSurface componentScope .explicit (leaves [("n", "own")])
      (.mapping []),
    backupAt subsystemSurface sharedScope .explicit (.mapping [("n", leaves [("x", "scope")])])
      (.mapping [])]).map (·.values == leaves [("n", "own")]) = some true
#guard (backupOf [backupAt componentSurface componentScope .explicit (.mapping [("n", .mapping [])])
      (.mapping []),
    backupAt subsystemSurface sharedScope .explicit (.mapping [("n", leaves [("x", "scope")])])
      (.mapping [])]).map (fun e => (e.values == .mapping [("n", .mapping [])],
        e.valuesProvenance.keys)) = some (true, ["n"])

-- A narrower scope of equal authority fills an empty mapping a broader one wrote, and the empty
-- mapping's provenance goes with it.
#guard (backupOf [backupAt subsystemSurface sharedScope .explicit (.mapping [("n", .mapping [])])
      (.mapping []),
    backupAt subsystemSurface sharedScope .explicit (.mapping [("n", leaves [("x", "inner")])])
      (.mapping [])]).map (fun e => (e.values == .mapping [("n", leaves [("x", "inner")])],
        e.valuesProvenance.keys)) = some (true, ["n.x"])

-- A key holding a dot is one key: beside the nested path it spells, both leaves are carried, under
-- the one provenance entry their spelling shares.
#guard (backupOf [backupAt componentSurface componentScope .explicit (leaves [("a.b", "flat")])
      (.mapping []),
    backupAt subsystemSurface sharedScope .explicit (.mapping [("a", leaves [("b", "nested")])])
      (.mapping [])]).map (fun e => (e.values == .mapping [("a.b", txt "flat"),
        ("a", leaves [("b", "nested")])], e.valuesProvenance.keys)) = some (true, ["a.b"])

-- The inject block merges per mechanism and key, the later contribution's entry winning; a
-- mechanism only the earlier wrote stays.
#guard (backupOf [{ backupAt componentSurface componentScope .explicit (.mapping []) (.mapping []) with
      inject := ((OMap.empty : Mapping).set "env" ((OMap.empty.set "A" "a1").set "B" "b1")).set "file"
        (OMap.empty.set "F" "f1") },
    { backupAt subsystemSurface sharedScope .explicit (.mapping []) (.mapping []) with
      inject := (OMap.empty : Mapping).set "env" ((OMap.empty.set "B" "b2").set "C" "c2") }]).map
    (fun e => e.inject.entries.map (fun me => (me.1, me.2.entries))) =
  some [("env", [("A", "a1"), ("B", "b2"), ("C", "c2")]), ("file", [("F", "f1")])]

-- An inject block as written converts with each entry's value over the provides key it names, a key
-- written twice taking the later entry where the first stands, and a mechanism holding no key
-- dropped.
#guard (convertInject ((((OMap.empty : InjectBlock).set "env"
      [{ in_ := "A", value := some "v", from_ := some "p" },
       { in_ := "B", value := none, from_ := some "q" },
       { in_ := "A", value := some "w", from_ := none }]).set "file" []).set
      "arg" [{ in_ := "C", value := none, from_ := none }])).entries.map
    (fun me => (me.1, me.2.entries)) = [("env", [("A", "w"), ("B", "q")])]

-- The defaults fill the leaves nothing wrote: an omitted key takes its default, a value the author
-- wrote wins, and an empty mapping the author wrote stays empty.
#guard Option.map
    (fun e => (e.values == .mapping [("a", txt "mine"), ("e", .mapping []), ("d", txt "dflt")],
      e.valuesProvenance.keys))
    ((run [backupAt componentSurface componentScope .explicit
      (.mapping [("a", txt "mine"), ("e", .mapping [])]) (.mapping [])]
    ((OMap.empty : OMap FeatureDefaults).set backupType
      { values := .mapping [("a", txt "dflt"), ("d", txt "dflt"), ("e", leaves [("x", "dflt")])],
        infra := .mapping [] })).bind (·.get? "backup")) = some (true, ["a", "e"])

/-! ### Through the tiers -/

/-- The root Aggregate's document, with the subsystem `s` holding the component `api`, which
writes the attachment `backup`. -/
private def rootDoc : Document :=
  { prefix_ := "", type := "", importedBy := "", sourceFile := "aggregate.yaml",
    exports := OMap.empty,
    subsystems := [("s",
      { synthesized := false, features := OMap.empty,
        components := OMap.empty.set "api"
          { type := "core/api", active := .absent, uses := OMap.empty,
            features := OMap.empty.set "backup"
              { type := backupType, values := leaves [("schedule", "daily")],
                inject := OMap.empty, uses := OMap.empty },
            connectionAttachments := [] },
        subsystems := [] })],
    imports := OMap.empty }

/-- The component `api` as the walk of the root document meets it. -/
private def apiInstance : Instance :=
  { name := "api", subsystemPath := "s", synthesized := false,
    decl := (((rootDoc.subsystems.head?.map (·.2.components)).bind (·.get? "api")).getD
      { type := "", active := .absent, uses := OMap.empty, features := OMap.empty,
        connectionAttachments := [] }),
    scope := [] }

/-- A side-table entry naming the given annotation key. -/
private def sideEntry (key : String) : ProvenanceRecord :=
  { annotationKey := key, annotationSource := "doc.yaml",
    site :=
      { document := "", scopePath := "", component := "", componentKeys := [], socket := "",
        alias := "", name := "", annotation := "", sourceFile := "" } }

/-- The inputs with no Release, the given side table and no defaults. -/
private def withSide (side : List (ProvenanceKey × ProvenanceRecord)) : Inputs :=
  { release := ⟨[]⟩, sideTable := side, defaults := OMap.empty, boundaryPath := fun _ => "" }

-- A root component's own attachment is looked up under the path the Aggregate's expansion files it
-- under: an entry naming an annotation key there makes it the annotation's expansion, whoever
-- wrote the annotation, a transform-role plugin included.
#guard (ofNode (withSide [(⟨"subsystems.s.components.api", "", "backup"⟩, sideEntry "backup")]) "api"
    rootDoc apiInstance).map (fun N => (N.contributions.map (·.source),
      (N.attachments.get? "backup").map (·.origin))) =
  some ([.expansion "aggregate" "backup" "doc.yaml"], some "annotation")

-- An entry holding no annotation key, which a plugin's injection alone leaves, keeps the attachment
-- its author wrote explicit; so does an entry under another path.
#guard (ofNode (withSide [(⟨"subsystems.s.components.api", "", "backup"⟩, sideEntry "")]) "api"
    rootDoc apiInstance).map (fun N => (N.attachments.get? "backup").map (·.origin)) =
  some (some "explicit")
#guard (ofNode (withSide [(⟨"components.api", "", "backup"⟩, sideEntry "backup")]) "api"
    rootDoc apiInstance).map (fun N => (N.attachments.get? "backup").map (·.origin)) =
  some (some "explicit")

-- A side-table entry for a name no tier writes adds no attachment.
#guard (ofNode (withSide [(⟨"subsystems.s.components.api", "", "restore"⟩, sideEntry "restore")])
    "api" rootDoc apiInstance).map (·.attachments.keys) = some ["backup"]

-- A module's component is never looked up: the same document under a prefix stays explicit.
#guard (ofNode (withSide [(⟨"subsystems.s.components.api", "", "backup"⟩, sideEntry "backup")])
    "m.api" { rootDoc with prefix_ := "m" } apiInstance).map (fun N =>
      (N.contributions.map (fun c => (c.source, c.scope.authority, c.scope.reach)))) =
  some [(.explicit, 0, 1)]

/-- A boundary declaring `backup` for every component under it, with the given infrastructure and
nested boundaries, and the given entries for components. -/
private def boundaryWith (infra : Tree) (components : OMap BoundaryComponent)
    (inner : List (String × Boundary)) : Boundary :=
  { synthesized := false,
    features := OMap.empty.set "backup" { type := backupType, infra, uses := OMap.empty },
    components, boundaries := inner }

/-- Three nested boundaries writing `backup` in alternating shapes, the innermost holding `api`,
whose entry the Release's expansion of `backup` wrote. -/
private def nested : ReleaseTree :=
  ⟨[("outer", boundaryWith (.mapping [("n", leaves [("x", "outer")])]) OMap.empty
    [("middle", boundaryWith (leaves [("n", "middle")]) OMap.empty
      [("inner", boundaryWith (.mapping [("n", leaves [("y", "inner")])])
        (OMap.empty.set "api"
          { features := OMap.empty.set "backup"
              { type := backupType, infra := .mapping [("n", leaves [("x", "expanded")])],
                uses := OMap.empty },
            connectionAttachments := [], uses := OMap.empty })
        [])])])]⟩

-- Each boundary on the path writes over the one before it, at one rank; the expansion then takes the
-- path no held leaf occupies, though an explicit boundary wrote that path first. No leaf of a lower
-- rank displaces a higher one; the last of the greatest rank writing the path does not hold it.
#guard (ofNode
    { release := nested,
      sideTable := [(⟨"outer/middle/inner", "api", "backup"⟩, sideEntry "backup")],
      defaults := OMap.empty, boundaryPath := fun _ => "outer/middle/inner" }
    "api" rootDoc { apiInstance with decl := { apiInstance.decl with features := OMap.empty } }).map
    (fun N => ((N.attachments.get? "backup").map (fun e =>
      (e.infra == .mapping [("n", leaves [("y", "inner"), ("x", "expanded")])],
        e.infraProvenance.keys, (e.infraProvenance.get? "n.x").map (·.origin), e.origin)),
      N.contributions.map (·.surface))) ==
  some (some (true, ["n.y", "n.x"], some "annotation", "mixed"),
    [boundarySurface, boundarySurface, boundarySurface, releaseSurface])

/-! ### Against a build's record

The record below is one the build-tagged capture wrote for the attachment-cascade fixture: the
components `api`, with seven contributions over three attachments, and `db`, with none. A second
build of it, whose Release names another Feature type for one attachment, halts with
`feature-type-mismatch` (E0013) at `api` and records no cascade entry. -/

/-- Whether two provenances are the same, with the provenance each replaced. -/
private def provBeq : Provenance → Provenance → Bool
  | ⟨o, s, k, src, none⟩, ⟨o', s', k', src', none⟩ => o == o' && s == s' && k == k' && src == src'
  | ⟨o, s, k, src, some x⟩, ⟨o', s', k', src', some y⟩ =>
    o == o' && s == s' && k == k' && src == src' && provBeq x y
  | _, _ => false

/-- Whether two maps hold the same keys in the same order, with values `f` calls equal. -/
private def omapBeq {V : Type} (f : V → V → Bool) (a b : OMap V) : Bool :=
  a.entries.length == b.entries.length &&
    (a.entries.zip b.entries).all (fun xy => xy.1.1 == xy.2.1 && f xy.1.2 xy.2.2)

/-- Whether two lists are the same, element by element as `f` calls them equal. -/
private def listBeq {V : Type} (f : V → V → Bool) (a b : List V) : Bool :=
  a.length == b.length && (a.zip b).all (fun xy => f xy.1 xy.2)

/-- Whether two contributions are the same. -/
private def contributionBeq (a b : Contribution) : Bool :=
  a.surface == b.surface && a.name == b.name && a.type == b.type && a.values == b.values &&
    a.infra == b.infra && a.inject == b.inject && a.source == b.source && a.scope == b.scope

/-- Whether two merged attachments are the same. -/
private def entryBeq (a b : CascadeEntry) : Bool :=
  a.type == b.type && a.values == b.values && a.infra == b.infra && a.inject == b.inject &&
    omapBeq provBeq a.valuesProvenance b.valuesProvenance &&
    omapBeq provBeq a.infraProvenance b.infraProvenance && a.origin == b.origin &&
    a.annotationKey == b.annotationKey && a.annotationSource == b.annotationSource

/-- Whether two components' cascades are the same: boundary path, contributions, attachments and
order. -/
private def nodeBeq (a b : CascadeNode) : Bool :=
  a.boundaryPath == b.boundaryPath && listBeq contributionBeq a.contributions b.contributions &&
    omapBeq entryBeq a.attachments b.attachments && a.order == b.order

/-- Whether two sockets hold the same entries. -/
private def socketBeq : Socket → Socket → Bool
  | .compact a, .compact b => a == b
  | .verbose a, .verbose b => omapBeq (fun x y => x.target == y.target && x.inject == y.inject) a b
  | _, _ => false

/-- Whether two attachments' connection entries are the same. -/
private def fuBeq (a b : FU) : Bool :=
  a.type == b.type && a.instance_ == b.instance_ && a.surface == b.surface &&
    omapBeq socketBeq a.uses b.uses

/-- Whether two components' connection entries are the same, on every surface. -/
private def connectionNodeBeq (a b : ConnectionNode) : Bool :=
  a.id == b.id && a.prefix_ == b.prefix_ && omapBeq socketBeq a.component b.component &&
    listBeq fuBeq a.attachments b.attachments && listBeq fuBeq a.scope b.scope &&
    listBeq fuBeq a.boundary b.boundary &&
    omapBeq (omapBeq (fun x y => x.target == y.target && x.creates == y.creates)) a.release b.release

/-- What the cascade reads of a record: its Release's boundary tree, side table and Feature
defaults, and the boundary path each component is placed under. A component's path is the one the
record's `placement` holds; for a record without `placement`, the one in the component's cascade
entry; and where the record holds neither, `placed`, which defaults to no boundary. -/
def inputsOf (r : Record) (placed : String → String := fun _ => "") : Option Inputs := do
  let R ← r.release
  let side ← r.sideTable
  let D ← r.defaults
  let casc ← r.cascade
  let fromEntry := fun id => ((casc.get? id).map (·.boundaryPath)).getD (placed id)
  return { release := R, sideTable := side, defaults := D,
           boundaryPath := fun id => match r.placement with
             | some p => (p.get? id).getD (fromEntry id)
             | none => fromEntry id }

/-- The model's cascade for every component of a record's cascade, beside the record's own, or
`none` where the record lacks an input or the model meets no such component. -/
private def cascadesOf (line : String) : Option (List (Option CascadeNode × CascadeNode)) := do
  let r ← (parseRecord line).toOption
  let comp ← r.composition
  let w ← (Flatten.compose comp.documents).toOption
  let I ← inputsOf r
  let casc ← r.cascade
  casc.entries.mapM (fun e => (w.nodes.get? e.1).map (fun di => (ofNode I e.1 di.1 di.2, e.2)))

/-- The record of the fixture's build. -/
private def recorded : String := r#"{"format":1,"id":"attachment-cascade/release.yaml","composition":{"documents":[{"prefix":"","type":"","importedBy":"","sourceFile":"aggregate.yaml","exports":[],"subsystems":[["tier",{"synthesized":false,"features":[["settings",{"type":"feature.test/probe","values":[["x",{"leaf":"subsystem"}],["y",{"leaf":"subsystem"}]],"inject":[],"uses":[]}]],"components":[["api",{"type":"core/api","active":"absent","uses":[],"features":[["settings",{"type":"feature.test/probe","values":[["x",{"leaf":"component"}]],"inject":[],"uses":[]}],["probe.test/pool",{"type":"feature.test/probe","values":[["v",{"leaf":"from-the-aggregate"}]],"inject":[],"uses":[]}]],"connectionAttachments":[]}]],"subsystems":[]}],["store",{"synthesized":false,"features":[],"components":[["db",{"type":"core/db","active":"absent","uses":[],"features":[],"connectionAttachments":[]}]],"subsystems":[]}]],"imports":[]}],"flattened":{"nodes":[{"id":"api","type":"core/api","subsystemPath":"tier","synthesizedSubsystem":false,"source":"","sourceFile":"aggregate.yaml","scope":[{"type":"feature.test/probe","instance":"settings","surface":"subsystem","uses":[]}]},{"id":"db","type":"core/db","subsystemPath":"store","synthesizedSubsystem":false,"source":"","sourceFile":"aggregate.yaml","scope":[]}],"pruned":[],"declaring":[["api",["tier"]],["db",["store"]]],"exports":[],"modules":[]}},"nodes":{"authored":[{"id":"api","active":true},{"id":"db","active":true}],"ir":["api","db"],"identities":[["api",{"type":"core/api","subsystemPath":"tier","synthesizedSubsystem":false,"sourceFile":"aggregate.yaml"}],["db",{"type":"core/db","subsystemPath":"store","synthesizedSubsystem":false,"sourceFile":"aggregate.yaml"}]]},"connections":{"nodes":[{"id":"api","prefix":"","component":[],"attachments":[{"type":"feature.test/probe","instance":"settings","surface":"aggregate-component","uses":[]},{"type":"feature.test/probe","instance":"probe.test/pool","surface":"aggregate-component","uses":[]}],"scope":[{"type":"feature.test/probe","instance":"settings","surface":"subsystem","uses":[]}],"boundary":[{"type":"feature.test/probe","instance":"settings","surface":"release-boundary","uses":[["databases",{"compact":["db"]}]]},{"type":"feature.test/probe","instance":"probe.test/host","surface":"release-boundary","uses":[]},{"type":"","instance":"settings","surface":"release-component","uses":[]},{"type":"feature.test/probe","instance":"probe.test/host","surface":"release-component","uses":[]}],"release":[["databases",[["main",{"target":"db","creates":true}]]]]},{"id":"db","prefix":"","component":[],"attachments":[],"scope":[],"boundary":[],"release":[]}],"exports":[],"pruned":[]},"topologyEdges":[{"source":"api","target":"db","authoredTarget":"db","addressedTarget":"db","socket":"databases","alias":"db","originFeature":"feature.test/probe","originFeatureInstance":"settings","originSurface":"release-boundary","originRelease":false},{"source":"api","target":"db","authoredTarget":"db","addressedTarget":"db","socket":"databases","alias":"main","originFeature":"","originFeatureInstance":"","originSurface":"","originRelease":true}],"irEdges":[{"source":"api","target":"db","authoredTarget":"","addressedTarget":"","socket":"databases","alias":"db","originFeature":"feature.test/probe","originFeatureInstance":"settings","originSurface":"","originRelease":false,"inject":[]},{"source":"api","target":"db","authoredTarget":"","addressedTarget":"","socket":"databases","alias":"main","originFeature":"","originFeatureInstance":"","originSurface":"","originRelease":true,"inject":[]}],"beforeExpansion":[[["cluster","api"],["settings"]],[["data","db"],[]],[["subsystems.tier.components.api",""],["settings"]],[["subsystems.store.components.db",""],[]]],"placement":[["api","cluster"],["db","data"]],"release":{"boundaries":[["cluster",{"synthesized":false,"features":[["settings",{"type":"feature.test/probe","infra":[["i",{"leaf":"boundary"}],["j",{"leaf":"boundary"}]],"uses":[["databases",{"compact":["db"]}]]}],["probe.test/host",{"type":"feature.test/probe","infra":[["w",{"leaf":"boundary"}]],"uses":[]}]],"components":[["api",{"features":[["settings",{"type":"","infra":[["i",{"leaf":"component"}]],"uses":[]}],["probe.test/host",{"type":"feature.test/probe","infra":[["w",{"leaf":"from-the-release"}]],"uses":[]}]],"connectionAttachments":[],"uses":[["databases",[["main",{"target":"db","creates":true}]]]]}]],"boundaries":[]}],["data",{"synthesized":false,"features":[],"components":[["db",{"features":[],"connectionAttachments":[],"uses":[]}]],"boundaries":[]}]]},"sideTable":[[["cluster","api","probe.test/host"],{"annotationKey":"probe.test/host","annotationSource":"release.yaml:boundaries.cluster.components.api.annotations.probe.test/host","site":{"document":"release","scopePath":"cluster","component":"api","componentKeys":[],"socket":"","alias":"","name":"","annotation":"probe.test/host","sourceFile":"release.yaml"}}],[["subsystems.tier.components.api","","probe.test/pool"],{"annotationKey":"probe.test/pool","annotationSource":"aggregate.yaml:subsystems.tier.components.api.annotations.probe.test/pool","site":{"document":"","scopePath":"","component":"","componentKeys":[],"socket":"","alias":"","name":"","annotation":"","sourceFile":""}}]],"defaults":[["feature.test/probe",{"values":[["d",{"leaf":"declared"}]],"infra":[["e",{"leaf":"declared"}]]}]],"cascade":[["api",{"boundaryPath":"cluster","contributions":[{"surface":"aggregate-component","name":"settings","type":"feature.test/probe","values":[["x",{"leaf":"component"}]],"infra":[],"inject":[],"source":"explicit","scope":[1,1]},{"surface":"aggregate-component","name":"probe.test/pool","type":"feature.test/probe","values":[["v",{"leaf":"from-the-aggregate"}]],"infra":[],"inject":[],"source":{"side":"aggregate","key":"probe.test/pool","source":"aggregate.yaml:subsystems.tier.components.api.annotations.probe.test/pool"},"scope":[1,1]},{"surface":"subsystem","name":"settings","type":"feature.test/probe","values":[["x",{"leaf":"subsystem"}],["y",{"leaf":"subsystem"}]],"infra":[],"inject":[],"source":"explicit","scope":[1,0]},{"surface":"release-boundary","name":"settings","type":"feature.test/probe","values":[],"infra":[["i",{"leaf":"boundary"}],["j",{"leaf":"boundary"}]],"inject":[],"source":"explicit","scope":[1,0]},{"surface":"release-boundary","name":"probe.test/host","type":"feature.test/probe","values":[],"infra":[["w",{"leaf":"boundary"}]],"inject":[],"source":"explicit","scope":[1,0]},{"surface":"release-component","name":"settings","type":"","values":[],"infra":[["i",{"leaf":"component"}]],"inject":[],"source":"explicit","scope":[1,1]},{"surface":"release-component","name":"probe.test/host","type":"feature.test/probe","values":[],"infra":[["w",{"leaf":"from-the-release"}]],"inject":[],"source":{"side":"release","key":"probe.test/host","source":"release.yaml:boundaries.cluster.components.api.annotations.probe.test/host"},"scope":[1,1]}],"attachments":[["settings",{"type":"feature.test/probe","values":[["x",{"leaf":"component"}],["y",{"leaf":"subsystem"}],["d",{"leaf":"declared"}]],"infra":[["i",{"leaf":"component"}],["j",{"leaf":"boundary"}],["e",{"leaf":"declared"}]],"inject":[],"valuesProvenance":[["x",{"origin":"explicit","side":"","annotationKey":"","annotationSource":""}],["y",{"origin":"explicit","side":"","annotationKey":"","annotationSource":""}]],"infraProvenance":[["i",{"origin":"explicit","side":"","annotationKey":"","annotationSource":""}],["j",{"origin":"explicit","side":"","annotationKey":"","annotationSource":""}]],"origin":"explicit","annotationKey":"","annotationSource":""}],["probe.test/pool",{"type":"feature.test/probe","values":[["v",{"leaf":"from-the-aggregate"}],["d",{"leaf":"declared"}]],"infra":[["e",{"leaf":"declared"}]],"inject":[],"valuesProvenance":[["v",{"origin":"annotation","side":"aggregate","annotationKey":"probe.test/pool","annotationSource":"aggregate.yaml:subsystems.tier.components.api.annotations.probe.test/pool"}]],"infraProvenance":[],"origin":"annotation","annotationKey":"probe.test/pool","annotationSource":"aggregate.yaml:subsystems.tier.components.api.annotations.probe.test/pool"}],["probe.test/host",{"type":"feature.test/probe","values":[["d",{"leaf":"declared"}]],"infra":[["w",{"leaf":"boundary"}],["e",{"leaf":"declared"}]],"inject":[],"valuesProvenance":[],"infraProvenance":[["w",{"origin":"explicit","side":"","annotationKey":"","annotationSource":""}]],"origin":"explicit","annotationKey":"","annotationSource":""}]],"order":["settings","probe.test/pool","probe.test/host"]}],["db",{"boundaryPath":"data","contributions":[],"attachments":[],"order":[]}]],"provides":[["api",[["host","api"]]],["db",[["host","db"]]]],"declared":[["api",["host"]],["db",["host"]]],"selfInject":[["api",[]],["db",[]]],"attachmentInject":[["api",[]],["db",[]]],"pipes":[["api",{"self":{"env":[],"file":[],"arg":[],"additional":[],"all":[]},"edges":{"env":[],"file":[],"arg":[],"additional":[],"all":[]},"attachments":{"env":[],"file":[],"arg":[],"additional":[],"all":[]}}],["db",{"self":{"env":[],"file":[],"arg":[],"additional":[],"all":[]},"edges":{"env":[],"file":[],"arg":[],"additional":[],"all":[]},"attachments":{"env":[],"file":[],"arg":[],"additional":[],"all":[]}}]],"uses":[["api",[["db",{"target":"db","socket":"databases","provides":[["host","db"]]}],["main",{"target":"db","socket":"databases","provides":[["host","db"]]}]]],["db",[]]],"stamp":[["api",{"before":{"env":[],"file":[],"arg":[],"additional":[],"all":[]},"after":{"env":[],"file":[],"arg":[],"additional":[],"all":[]},"firing":[],"placeholders":[]}],["db",{"before":{"env":[],"file":[],"arg":[],"additional":[],"all":[]},"after":{"env":[],"file":[],"arg":[],"additional":[],"all":[]},"firing":[],"placeholders":[]}]],"outputs":{"paths":[["dist/cluster/compose/docker-compose.yaml",[{"kind":"assembly","provider":"compose","boundaries":["cluster"]}]],["dist/data/compose/docker-compose.yaml",[{"kind":"assembly","provider":"compose","boundaries":["data"]}]]],"beforeLink":["dist/cluster/compose/docker-compose.yaml","dist/data/compose/docker-compose.yaml"],"universe":{"recipes":["api","db"],"featureRecipes":[["api","settings"],["api","probe.test/pool"],["api","probe.test/host"]],"boundaryFeatures":[],"assemblies":[["compose",["cluster","data"]]]}}}"#

/-- The record of the build that halts at `api`. -/
private def recordedHalt : String := r#"{"format":1,"id":"attachment-cascade/release-type-clash.yaml","composition":{"documents":[{"prefix":"","type":"","importedBy":"","sourceFile":"aggregate-type-clash.yaml","exports":[],"subsystems":[["tier",{"synthesized":false,"features":[["settings",{"type":"feature.test/other","values":[["x",{"leaf":"subsystem"}],["y",{"leaf":"subsystem"}]],"inject":[],"uses":[]}]],"components":[["api",{"type":"core/api","active":"absent","uses":[],"features":[["settings",{"type":"feature.test/probe","values":[["x",{"leaf":"component"}]],"inject":[],"uses":[]}],["probe.test/pool",{"type":"feature.test/probe","values":[["v",{"leaf":"from-the-aggregate"}]],"inject":[],"uses":[]}]],"connectionAttachments":[]}]],"subsystems":[]}],["store",{"synthesized":false,"features":[],"components":[["db",{"type":"core/db","active":"absent","uses":[],"features":[],"connectionAttachments":[]}]],"subsystems":[]}]],"imports":[]}],"flattened":{"nodes":[{"id":"api","type":"core/api","subsystemPath":"tier","synthesizedSubsystem":false,"source":"","sourceFile":"aggregate-type-clash.yaml","scope":[{"type":"feature.test/other","instance":"settings","surface":"subsystem","uses":[]}]},{"id":"db","type":"core/db","subsystemPath":"store","synthesizedSubsystem":false,"source":"","sourceFile":"aggregate-type-clash.yaml","scope":[]}],"pruned":[],"declaring":[["api",["tier"]],["db",["store"]]],"exports":[],"modules":[]}},"nodes":{"authored":[{"id":"api","active":true},{"id":"db","active":true}]},"connections":{"nodes":[{"id":"api","prefix":"","component":[],"attachments":[{"type":"feature.test/probe","instance":"settings","surface":"aggregate-component","uses":[]},{"type":"feature.test/probe","instance":"probe.test/pool","surface":"aggregate-component","uses":[]}],"scope":[{"type":"feature.test/other","instance":"settings","surface":"subsystem","uses":[]}],"boundary":[{"type":"feature.test/probe","instance":"settings","surface":"release-boundary","uses":[["databases",{"compact":["db"]}]]},{"type":"feature.test/probe","instance":"probe.test/host","surface":"release-boundary","uses":[]},{"type":"","instance":"settings","surface":"release-component","uses":[]},{"type":"feature.test/probe","instance":"probe.test/host","surface":"release-component","uses":[]}],"release":[["databases",[["main",{"target":"db","creates":true}]]]]},{"id":"db","prefix":"","component":[],"attachments":[],"scope":[],"boundary":[],"release":[]}],"exports":[],"pruned":[]},"topologyEdges":[{"source":"api","target":"db","authoredTarget":"db","addressedTarget":"db","socket":"databases","alias":"db","originFeature":"feature.test/probe","originFeatureInstance":"settings","originSurface":"release-boundary","originRelease":false},{"source":"api","target":"db","authoredTarget":"db","addressedTarget":"db","socket":"databases","alias":"main","originFeature":"","originFeatureInstance":"","originSurface":"","originRelease":true}],"beforeExpansion":[[["cluster","api"],["settings"]],[["data","db"],[]],[["subsystems.tier.components.api",""],["settings"]],[["subsystems.store.components.db",""],[]]],"placement":[["api","cluster"],["db","data"]],"release":{"boundaries":[["cluster",{"synthesized":false,"features":[["settings",{"type":"feature.test/probe","infra":[["i",{"leaf":"boundary"}],["j",{"leaf":"boundary"}]],"uses":[["databases",{"compact":["db"]}]]}],["probe.test/host",{"type":"feature.test/probe","infra":[["w",{"leaf":"boundary"}]],"uses":[]}]],"components":[["api",{"features":[["settings",{"type":"","infra":[["i",{"leaf":"component"}]],"uses":[]}],["probe.test/host",{"type":"feature.test/probe","infra":[["w",{"leaf":"from-the-release"}]],"uses":[]}]],"connectionAttachments":[],"uses":[["databases",[["main",{"target":"db","creates":true}]]]]}]],"boundaries":[]}],["data",{"synthesized":false,"features":[],"components":[["db",{"features":[],"connectionAttachments":[],"uses":[]}]],"boundaries":[]}]]},"sideTable":[[["cluster","api","probe.test/host"],{"annotationKey":"probe.test/host","annotationSource":"release-type-clash.yaml:boundaries.cluster.components.api.annotations.probe.test/host","site":{"document":"release","scopePath":"cluster","component":"api","componentKeys":[],"socket":"","alias":"","name":"","annotation":"probe.test/host","sourceFile":"release-type-clash.yaml"}}],[["subsystems.tier.components.api","","probe.test/pool"],{"annotationKey":"probe.test/pool","annotationSource":"aggregate-type-clash.yaml:subsystems.tier.components.api.annotations.probe.test/pool","site":{"document":"","scopePath":"","component":"","componentKeys":[],"socket":"","alias":"","name":"","annotation":"","sourceFile":""}}]],"defaults":[],"cascade":[]}"#

-- For every component the record holds a cascade for, the model computes the same contributions,
-- attachments with their values, provenance, defaults and origin, and order.
#guard match cascadesOf recorded with
  | some pairs => pairs.length == 2 &&
      pairs.all (fun p => match p.1 with | some m => nodeBeq m p.2 | none => false)
  | none => false

-- The components the record holds a cascade for are the composition's, in its order.
#guard (do
    let r ← (parseRecord recorded).toOption
    let w ← (Flatten.compose (← r.composition).documents).toOption
    return ((← r.cascade).keys, w.nodes.keys)) = some (["api", "db"], ["api", "db"])

-- The connection entries the model derives whole, the composition's half from the documents and
-- the Release's half from its boundary tree and the boundary paths, are the ones the record holds.
#guard (do
    let r ← (parseRecord recorded).toOption
    let w ← (Flatten.compose (← r.composition).documents).toOption
    let I ← inputsOf r
    let held ← r.connections
    let derived := connections w I.release I.boundaryPath held.exportedComponents
    return (listBeq connectionNodeBeq derived.nodes held.nodes, derived.exports == held.exports,
      derived.pruned == held.pruned)) = some (true, true, true)

-- The halting build: the record holds where each component is placed, `api` included, and no
-- cascade entry; the model's cascade of `api`, placed as the record says, halts.
#guard (do
    let r ← (parseRecord recordedHalt).toOption
    let w ← (Flatten.compose (← r.composition).documents).toOption
    let I ← inputsOf r
    let di ← w.nodes.get? "api"
    return (I.boundaryPath "api", (ofNode I "api" di.1 di.2).isNone, (← r.cascade).keys,
      (← r.placement).keys)) = some ("cluster", true, [], ["api", "db"])

-- On the halting record the model still derives every component's connection entries whole, since
-- the record places every component: they are the ones the record holds.
#guard (do
    let r ← (parseRecord recordedHalt).toOption
    let w ← (Flatten.compose (← r.composition).documents).toOption
    let I ← inputsOf r
    let held ← r.connections
    let derived := connections w I.release I.boundaryPath held.exportedComponents
    return (listBeq connectionNodeBeq derived.nodes held.nodes, derived.exports == held.exports,
      derived.pruned == held.pruned)) = some (true, true, true)

end Cascade
