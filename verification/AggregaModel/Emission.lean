-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.IR

/-!
# The composition's nodes, edges, attachments and output files

The composition's nodes and the edges between them, computed from what the build's capture records
about the composition; each node's attachments, as the cascade assembles them; and the verdict on
where the build's output files came from.

- `nodesOf`: the component instances flattening met whose `active` kept them.
- `edgeLoop`: the edges the composition's edge pass draws from the connection entries the capture
  records for each component (`Connections`). Per component, in the composition's order, it draws
  the edges of the component's own dependency block, of its attachments' blocks, of the blocks of
  the attachments its subsystems apply to it, and of the blocks of the attachments the Release's
  boundaries apply to it, each block through `normalizeUses` (`blockEdges`). The targets of the
  first three are local to the module the component comes from and are qualified with its prefix
  (`qualified`); a boundary's targets name graph identities as written. Then the Release's own
  entries run (`releasePass`), and last the export retarget (`retarget`), which records each edge's
  addressed target before it resolves the target.

`authoredEntries` lists every connection entry the record holds, each with the block it is written
in, and `draws` says which of them draws an edge. Precisely:

- An entry of a component's own block, an attachment's, a subsystem's or a boundary's draws one
  edge, also where its target names a component a false `active` removed or no component at all:
  the edge is drawn, and the rules over the finalised graph refuse it, as `uses-target-not-active`
  (E0077) and `dangling-uses-target` (E0066). An entry of a target list takes its target as its
  alias; a verbose entry that names no target draws its edge to its alias.
- A Release entry for a connection an authored block draws (the same component, socket and alias)
  configures that edge and draws none. Configuring merges the entry's infrastructure into the edge,
  which the record does not carry, and never changes the edge's target; a Release entry naming a
  different target is refused by `release-edge-retarget` (E0071). A Release entry for a connection
  that no authored block draws creates an edge where it names a target. One that names none draws
  nothing; where it carries configuration, `unbound-release-edge-config` (E0074) refuses it, and one
  carrying none is inert.
- The record holds the entries of every component flattening kept, and those are the entries the
  edge pass reads. A component a false `active` removed takes its connections with it, its Release
  entries included. Where two declarations take one identity, flattening keeps the later, and
  `subsystem-component-identity-collision` (E0294) refuses the pair. A Release entry for a component
  the composition does not hold is refused by `unresolved-boundary-component` (E0261).

## Attachments

`cascade` assembles one node's attachments as `collectNodeFeatures` does: one fold of every
contribution to the node, in the order of the cascade's tiers (`Tier`), through one merge
(`mergeContribution`). A contribution is an attachment a tier writes (`explicitAt`), or the
expansion of an annotation the component carries by the binding the Manifest declares for its key
(`expand`). An annotation a transform-role plugin wrote is read as one an author wrote: transform
output is an input of the cascade, as the documents are. The capture records nothing of the
cascade, so `cascade` is read from no record; it states the cascade's shape, and its theorem holds
of every input.

- A contribution merges leaf by leaf (`mergeLeaf`). Explicit authoring beats an expansion at a
  contested leaf, whatever scope either came from; between two of one kind the incoming one takes
  the leaf unless the owner's scope outranks it (`Scope.outranks`), so equal scopes resolve by
  author order, the later winning.
- Two contributions of one name that each write a Feature type, and different ones, halt the build
  as `feature-type-mismatch` (E0013); `cascade` is `none` there.
- An attachment's origin (`Attachment.origin`) is `explicit` where every leaf is explicit,
  `annotation` where every leaf comes from one expansion (one side, key and place written), and
  `mixed` otherwise: explicit leaves beside expanded ones, or the leaves of two expansions, as an
  Aggregate's and a Release's annotation of one key on one component give. An attachment with no
  leaf keeps the origin of the contribution that first named it.

The model leaves out what does not decide where an attachment comes from: the leaves' values, the
inject blocks, the record of an expansion an explicit leaf replaced, and the defaults a Feature's
schema declares, which fill only the leaves nothing wrote and record no provenance.

## Output files

`producersVerdict` judges the output paths the capture records against the producers the build's
declarations admit (`admits`): a node bound to a Recipe, a node's attachment bound to a
FeatureRecipe rendering with its component, a boundary's attachment bound to one rendering once for
its boundary, a provider's assembly of the boundaries whose contributors render through it, and a
file contributors declared for their boundary's shared output. A component's attachment bound to a
FeatureRecipe rendering once for its boundary renders as the attachment of the nearest boundary
holding the component that declares it, and its files carry that boundary's coordinates; where no
boundary holding the component declares it, `boundary-scope-attachment-not-declared-at-a-boundary`
(E0259) refuses the attachment.

Two facts bound what the verdict is about:

- The provenance labels the compiler stamps on a resource are metadata on a resource a producer
  declared, not resources of their own, so they add no output and need no producer.
- The names of the files a producer's guest writes are an opaque function of that producer: the
  verdict asks who placed each path, never what a path is called.

`linkPass` models the cross-boundary link pass as a rewrite of file contents: each link patch
rewrites the file it names, and a patch naming a file the dispatch group did not emit halts the
build as `link-patch-file-not-emitted` (E0270). `outputsVerdict` adds to the verdict whether the
path set the record holds after the link pass differs from the one before it.
-/

namespace Emission

/-! ## Nodes -/

/-- The composition's nodes: the identities of the component instances flattening met whose
`active` kept them, in the order flattening met them. It models the node set `flattenAggregate`
builds, which the graph carries. -/
def nodesOf (authored : List AuthoredNode) : List String :=
  (authored.filter (·.active)).map (·.id)

/-! ## The edges one dependency block draws -/

/-- A name as the graph spells it: a component's local name with the prefix of the module that
contributes the component ahead of it, joined by a dot, and the name alone for the root Aggregate.
It models `types.JoinQualifiedID`. -/
def qualified (prefix_ name : String) : String :=
  if prefix_ = "" then name else prefix_ ++ "." ++ name

/-- The edge one entry of a target list draws from `source`: to the target, under the target as its
alias, with no inject mapping. -/
def compactEdge (source socket originFeature originFeatureInstance target : String) : Edge :=
  { source, target, authoredTarget := target, addressedTarget := "", socket, alias := target,
    originFeature, originFeatureInstance, originSurface := "", originRelease := false,
    inject := none }

/-- The edge one alias's entry of a verbose socket draws from `source`: to the target the entry
names, or to the alias where it names none, with the entry's inject mapping. It models
`buildVerboseEdge`. -/
def verboseEdge (source socket originFeature originFeatureInstance alias : String)
    (entry : VerboseEntry) : Edge :=
  let target := if entry.target = "" then alias else entry.target
  { source, target, authoredTarget := target, addressedTarget := "", socket, alias,
    originFeature, originFeatureInstance, originSurface := "", originRelease := false,
    inject := entry.inject }

/-- The edges one socket draws from `source`: one per entry, in author order. -/
def socketEdges (source originFeature originFeatureInstance socket : String) : Socket → List Edge
  | .compact targets => targets.map (compactEdge source socket originFeature originFeatureInstance)
  | .verbose entries => entries.entries.map
    (fun ae => verboseEdge source socket originFeature originFeatureInstance ae.1 ae.2)

/-- The edges a dependency block draws from `source`: its sockets in author order, and within each
socket its entries in author order, one edge per entry. `originFeature` and `originFeatureInstance`
name the attachment the block belongs to, and are empty for the component's own block. It models
`normalizeUses`. -/
def normalizeUses (uses : Uses) (source originFeature originFeatureInstance : String) : List Edge :=
  uses.entries.flatMap (fun se => socketEdges source originFeature originFeatureInstance se.1 se.2)

/-! ## The edge pass -/

/-- An edge with its target qualified by a module prefix. -/
def qualify (prefix_ : String) (e : Edge) : Edge := { e with target := qualified prefix_ e.target }

/-- The edges the authored blocks of component `n` draw, in the edge pass's order: its own block,
its attachments' blocks, the blocks of the attachments its subsystems apply to it, and the blocks of
the attachments the Release's boundaries apply to it. The targets of the first three are qualified
with the component's module prefix, and each attachment's edges are stamped with the surface its
block is written on. It models one turn of the edge pass's loop over the components in
`topology.BuildContext`. -/
def blockEdges (n : ConnectionNode) : List Edge :=
  (normalizeUses n.component n.id "" "").map (qualify n.prefix_) ++
  n.attachments.flatMap (fun fu => (normalizeUses fu.uses n.id fu.type fu.instance_).map
    (fun e => { qualify n.prefix_ e with originSurface := fu.surface })) ++
  n.scope.flatMap (fun fu => (normalizeUses fu.uses n.id fu.type fu.instance_).map
    (fun e => { qualify n.prefix_ e with originSurface := fu.surface })) ++
  n.boundary.flatMap (fun fu => (normalizeUses fu.uses n.id fu.type fu.instance_).map
    (fun e => { e with originSurface := fu.surface }))

/-- Whether an edge of `edges` connects `source` on `socket` under `alias`. -/
def configures (edges : List Edge) (source socket alias : String) : Bool :=
  edges.any (fun e => e.source == source && e.socket == socket && e.alias == alias)

/-- The edge a Release entry creates: from `source` to the target the entry names, stamped as the
Release's. -/
def releaseEdge (source socket alias : String) (entry : ReleaseEntry) : Edge :=
  { source, target := entry.target, authoredTarget := entry.target, addressedTarget := "", socket,
    alias, originFeature := "", originFeatureInstance := "", originSurface := "",
    originRelease := true, inject := none }

/-- One Release entry of component `source` on `socket`, under its alias. Where an edge drawn so far
connects the component on the socket under the alias, the entry configures it: it merges the entry's
infrastructure into the edge, which the record does not carry, and leaves the edge as it stands,
whatever target the entry names. Otherwise the entry appends the edge it creates, where it creates
one. -/
def releaseStep (source socket : String) (edges : List Edge) (ae : String × ReleaseEntry) :
    List Edge :=
  if configures edges source socket ae.1 then edges
  else if ae.2.creates then edges ++ [releaseEdge source socket ae.1 ae.2]
  else edges

/-- The Release's own entries for component `n`, by socket and then by alias, in author order. -/
def releaseNode (edges : List Edge) (n : ConnectionNode) : List Edge :=
  n.release.entries.foldl (fun acc sa => sa.2.entries.foldl (releaseStep n.id sa.1) acc) edges

/-- The Release's own entries for every component, in the composition's order, run over the edges
the authored blocks drew. It models the Release pass of `topology.BuildContext`. -/
def releasePass (nodes : List ConnectionNode) (edges : List Edge) : List Edge :=
  nodes.foldl releaseNode edges

/-- Whether `t` is the identity of a component the composition holds. -/
def isNode (C : Connections) (t : String) : Bool := C.nodes.any (fun n => n.id == t)

/-- The component the export alias `alias` publishes, where a false `active` did not remove it: a
lookup in the alias table once the aliases of removed components are dropped. -/
def liveExport (C : Connections) (alias : String) : Option String :=
  match C.exports.get? alias with
  | some target => if C.pruned.contains target then none else some target
  | none => none

/-- The node a target resolves to: the target itself where it is a component's identity, else the
component a live export alias of that name publishes, else the target as it stands. -/
def resolve (C : Connections) (t : String) : String :=
  if isNode C t then t else (liveExport C t).getD t

/-- An edge with its addressed target recorded and its target resolved through the exports. It
models the export retarget of `topology.BuildContext`. -/
def retarget (C : Connections) (e : Edge) : Edge :=
  { e with addressedTarget := e.target, target := resolve C e.target }

/-- The composition's edges: every component's authored blocks in the composition's order, then the
Release's own entries, then the export retarget. It models the edge pass of `topology.BuildContext`
up to the point where the capture records the edges it drew. -/
def edgeLoop (C : Connections) : List Edge :=
  (releasePass C.nodes (C.nodes.flatMap blockEdges)).map (retarget C)

/-! ## The authored entries -/

/-- Where on a component a connection entry is written: the component's own dependency block, the
block of its attachment at a position, of the attachment its subsystems apply at a position, of the
attachment the Release's boundaries apply at a position, or the Release's own entries. -/
inductive Place where
  /-- The component's own dependency block. -/
  | component
  /-- The block of the component's attachment at this position. -/
  | attachment (index : Nat)
  /-- The block of the attachment the component's subsystems apply at this position. -/
  | scope (index : Nat)
  /-- The block of the attachment the Release's boundaries apply at this position. -/
  | boundary (index : Nat)
  /-- The Release's own entries for the component. -/
  | release
  deriving Inhabited

/-- Whether entries written at the place are the Release's own. -/
def Place.isRelease : Place → Bool
  | .release => true
  | _ => false

/-- The block a connection entry is written in. -/
structure Block where
  /-- The component's position among the record's components. -/
  node : Nat
  /-- The component's identity. -/
  source : String
  /-- The component's module prefix. -/
  prefix_ : String
  /-- Where on the component the block is written. -/
  place : Place
  /-- The attachment's Feature type; empty for the component's own block and the Release's
  entries. -/
  feature : String
  /-- The attachment's instance name; empty for the component's own block and the Release's
  entries. -/
  instance_ : String
  /-- The surface the attachment's block is written on; empty for the component's own block and the
  Release's entries. -/
  surface : String
  deriving Inhabited

/-- How a target written in the block names a node: qualified with the module prefix in the
component's own block, its attachments' and its subsystems', which the module's document writes; as
written in a boundary's block and in the Release's entries, which name graph identities. -/
def Block.address (b : Block) (t : String) : String :=
  match b.place with
  | .boundary _ | .release => t
  | .component | .attachment _ | .scope _ => qualified b.prefix_ t

/-- One authored connection entry: the block it is written in, where in the block, and what it
says. -/
structure Entry where
  /-- The block the entry is written in. -/
  block : Block
  /-- The socket. -/
  socket : String
  /-- The entry's position among the socket's entries. -/
  slot : Nat
  /-- The alias: the target, for an entry of a target list; the key, for a verbose entry and a
  Release entry. -/
  alias : String
  /-- The target as written; a verbose entry that names none takes its alias. -/
  target : String
  /-- The inject mapping; absent for an entry of a target list and for a Release entry. -/
  inject : Option Mapping
  /-- Whether a Release entry creates an edge where no authored one matches it; false for every
  other entry. -/
  creates : Bool
  deriving Inhabited

/-- The target an entry addresses: its target as its block names nodes. -/
def address (a : Entry) : String := a.block.address a.target

/-- The edge an entry draws, before the export retarget. -/
def drawn (a : Entry) : Edge :=
  { source := a.block.source, target := address a, authoredTarget := a.target,
    addressedTarget := "", socket := a.socket, alias := a.alias, originFeature := a.block.feature,
    originFeatureInstance := a.block.instance_, originSurface := a.block.surface,
    originRelease := a.block.place.isRelease, inject := a.inject }

/-- The entries one socket of block `b` holds, in author order, each at its position. -/
def socketEntries (b : Block) (socket : String) : Socket → List Entry
  | .compact targets => targets.zipIdx.map (fun tk =>
    { block := b, socket, slot := tk.2, alias := tk.1, target := tk.1, inject := none,
      creates := false })
  | .verbose entries => entries.entries.zipIdx.map (fun ek =>
    { block := b, socket, slot := ek.2, alias := ek.1.1,
      target := if ek.1.2.target = "" then ek.1.1 else ek.1.2.target, inject := ek.1.2.inject,
      creates := false })

/-- The entries a dependency block holds, socket by socket, in author order. -/
def usesEntries (b : Block) (uses : Uses) : List Entry :=
  uses.entries.flatMap (fun se => socketEntries b se.1 se.2)

/-- The block of component `n`'s own dependency block; `ni` is the component's position. -/
def ownBlock (n : ConnectionNode) (ni : Nat) : Block :=
  { node := ni, source := n.id, prefix_ := n.prefix_, place := .component, feature := "",
    instance_ := "", surface := "" }

/-- The block of an attachment `fu` of component `n`, written at `place`. -/
def featureBlock (n : ConnectionNode) (ni : Nat) (place : Place) (fu : FU) : Block :=
  { node := ni, source := n.id, prefix_ := n.prefix_, place, feature := fu.type,
    instance_ := fu.instance_, surface := fu.surface }

/-- The block of the Release's own entries for component `n`. -/
def releaseBlock (n : ConnectionNode) (ni : Nat) : Block :=
  { node := ni, source := n.id, prefix_ := n.prefix_, place := .release, feature := "",
    instance_ := "", surface := "" }

/-- The entries of component `n`'s authored blocks, in the edge pass's order. -/
def componentEntries (n : ConnectionNode) (ni : Nat) : List Entry :=
  usesEntries (ownBlock n ni) n.component ++
  n.attachments.zipIdx.flatMap
    (fun fj => usesEntries (featureBlock n ni (.attachment fj.2) fj.1) fj.1.uses) ++
  n.scope.zipIdx.flatMap
    (fun fj => usesEntries (featureBlock n ni (.scope fj.2) fj.1) fj.1.uses) ++
  n.boundary.zipIdx.flatMap
    (fun fj => usesEntries (featureBlock n ni (.boundary fj.2) fj.1) fj.1.uses)

/-- The Release's own entries for component `n`, by socket and then by alias, in author order. -/
def releaseEntriesOf (n : ConnectionNode) (ni : Nat) : List Entry :=
  n.release.entries.flatMap (fun sa => sa.2.entries.zipIdx.map (fun ak =>
    { block := releaseBlock n ni, socket := sa.1, slot := ak.2, alias := ak.1.1,
      target := ak.1.2.target, inject := none, creates := ak.1.2.creates }))

/-- The entries of every component's authored blocks, in the composition's order. -/
def blockEntries (C : Connections) : List Entry :=
  C.nodes.zipIdx.flatMap (fun nk => componentEntries nk.1 nk.2)

/-- The Release's own entries for every component, in the composition's order. -/
def releaseEntries (C : Connections) : List Entry :=
  C.nodes.zipIdx.flatMap (fun nk => releaseEntriesOf nk.1 nk.2)

/-- Every connection entry the record holds: the authored blocks' entries, then the Release's. -/
def authoredEntries (C : Connections) : List Entry := blockEntries C ++ releaseEntries C

/-- Whether entry `b` is for the connection entry `a` names: the same component, socket and
alias. -/
def sameConnection (a b : Entry) : Bool :=
  b.block.source == a.block.source && b.socket == a.socket && b.alias == a.alias

/-- Whether an entry draws an edge. An authored block's entry always does. A Release entry does
where it creates one and no authored block's entry is for its connection. -/
def draws (C : Connections) (a : Entry) : Bool :=
  if a.block.place.isRelease then a.creates && !(blockEntries C).any (sameConnection a) else true

/-- The entries that draw an edge, in order. -/
def drawing (C : Connections) : List Entry := (authoredEntries C).filter (draws C)

/-- The authored entry the edge at position `i` of `edgeLoop C` comes from: the `i`th entry that
draws an edge. -/
def origin (C : Connections) (i : Nat) : Entry := (drawing C).getD i default

/-! ## The attachment cascade -/

/-- The tiers of the cascade that assembles a node's attachments, in the order it runs them. It
models the tiers of `collectNodeFeatures`. A node is a module's or the root Aggregate's, so its
own attachments are at `module` or at `component`, never both. -/
inductive Tier where
  /-- A component a module contributes: the attachments the module's document writes on it, then
  those the module's own subsystems apply to it, outer to inner. -/
  | module
  /-- A component the root Aggregate declares: the attachments its document writes on it, then the
  expansions of its annotations on the Aggregate's side. -/
  | component
  /-- The attachments the root Aggregate's subsystems holding the component apply, outer to
  inner. -/
  | subsystem
  /-- The attachments the Release's boundaries holding the component apply, outer to inner. -/
  | boundary
  /-- The attachments the Release writes for the component, then the expansions of its annotations
  on the Release's side. -/
  | release
  deriving DecidableEq

/-- The document an annotation is expanded for: the Aggregate, whose expansions write values, or
the Release, whose expansions write infrastructure. -/
inductive Side where
  /-- The Aggregate's side. -/
  | aggregate
  /-- The Release's side. -/
  | release
  deriving DecidableEq

/-- What the cascade compares of one annotation's expansion: the side, the annotation's key and
where the annotation was written. -/
structure Expansion where
  /-- The side the annotation was expanded for. -/
  side : Side
  /-- The annotation's key. -/
  key : String
  /-- Where the annotation was written. -/
  source : String
  deriving DecidableEq

/-- What a contribution, and each leaf it writes, is traced to: an attachment written explicitly,
or an annotation's expansion. It models the provenance the cascade stamps (`featureProvenance`). -/
inductive Source where
  /-- An attachment a tier writes. -/
  | explicit
  /-- An annotation's expansion by its binding. -/
  | annotation (e : Expansion)
  deriving DecidableEq

/-- The authoring scope a contribution comes from: its authority (1 for the composing document, 0
for a module it composes), then its reach (1 for one component, 0 for a scope holding several). It
models `attachmentScope`. -/
structure Scope where
  /-- The authority of the document the contribution is written in. -/
  authority : Nat
  /-- How many components the contribution reaches. -/
  reach : Nat
  deriving DecidableEq

/-- Whether scope `s` outranks scope `o` for one leaf: the authority decides, and the reach where
the authorities are equal. Equal scopes do not outrank each other. It models
`attachmentScope.outranks`. -/
def Scope.outranks (s o : Scope) : Bool :=
  if s.authority = o.authority then decide (o.reach < s.reach)
  else decide (o.authority < s.authority)

/-- A component's own attachment in a module's document. -/
def composedComponent : Scope := ⟨0, 1⟩

/-- A subsystem's attachment in a module's document. -/
def composedShared : Scope := ⟨0, 0⟩

/-- A subsystem's attachment in the root Aggregate, or a boundary's in the Release. -/
def sharedScope : Scope := ⟨1, 0⟩

/-- A component's own attachment in the root Aggregate, or the Release's for the component. -/
def componentScope : Scope := ⟨1, 1⟩

/-- One attachment as a tier writes it: its instance name, its Feature type (empty where it writes
none) and the paths of the leaves it writes in each pillar. -/
structure Authored where
  /-- The instance name. -/
  name : String
  /-- The Feature type; empty where the attachment writes none. -/
  type_ : String
  /-- The leaves it writes under `values`. -/
  values : List String
  /-- The leaves it writes under `infra`. -/
  infra : List String

/-- An annotation the component carries, as the expansion reads it: once the annotations of the
scopes holding the component have cascaded onto it, with a whole-value opt-out (`null`) removed.
`transform` names the transform-role plugin that wrote it, and is `none` for one an author
wrote. -/
structure Annotation where
  /-- The annotation's key. -/
  key : String
  /-- Where the annotation was written. -/
  source : String
  /-- The transform-role plugin that wrote the annotation, if one did. -/
  transform : Option String
  /-- The leaves the annotation's binding routes its value to, in the side's pillar. -/
  routed : List String

/-- An annotation binding the Manifest declares: the annotation key it reacts to and the Feature it
attaches. -/
structure Binding where
  /-- The annotation key. -/
  key : String
  /-- The Feature type the expansion attaches. -/
  feature : String

/-- One contribution to a node's attachment of its name, as the merge reads it. -/
structure Contribution where
  /-- The tier the contribution comes from. -/
  tier : Tier
  /-- The attachment's instance name. -/
  name : String
  /-- The Feature type; empty where the contribution writes none. -/
  type_ : String
  /-- The leaves it writes under `values`. -/
  values : List String
  /-- The leaves it writes under `infra`. -/
  infra : List String
  /-- The authoring scope it comes from. -/
  scope : Scope
  /-- What it is traced to. -/
  source : Source

/-- What the cascade reads for one node. -/
structure CascadeInput where
  /-- Whether a module contributes the node's component. -/
  module : Bool
  /-- The attachments the component's own document writes on it. -/
  own : List Authored
  /-- The attachments the subsystems holding the component apply, outer to inner: the module's own
  subsystems for a module's component, the root Aggregate's for the root's. -/
  subsystems : List Authored
  /-- The attachments the Release's boundaries holding the component apply, outer to inner. -/
  boundary : List Authored
  /-- The attachments the Release writes for the component. -/
  release : List Authored
  /-- The annotations the component carries on the Aggregate's side; the expansion reads none for
  a module's component. -/
  aggregateAnnotations : List Annotation
  /-- The annotations the component carries on the Release's side, an annotation a transform-role
  plugin injected included. -/
  releaseAnnotations : List Annotation
  /-- The annotation bindings the Manifest declares. -/
  bindings : List Binding

/-- The annotations a node carries on one side. -/
def CascadeInput.annotations (I : CascadeInput) : Side → List Annotation
  | .aggregate => I.aggregateAnnotations
  | .release => I.releaseAnnotations

/-- An authored attachment as a contribution of a tier and scope. -/
def explicitAt (tier : Tier) (scope : Scope) (x : Authored) : Contribution :=
  { tier, name := x.name, type_ := x.type_, values := x.values, infra := x.infra, scope,
    source := .explicit }

/-- The binding the Manifest declares for an annotation key, if it declares one. -/
def bindingFor (bindings : List Binding) (key : String) : Option Binding :=
  bindings.find? (·.key == key)

/-- The attachment an annotation's binding expands it to: named by the annotation's key, of the
binding's Feature, writing the leaves the binding routes the value to in the side's pillar. -/
def expansionOf (side : Side) (tier : Tier) (scope : Scope) (an : Annotation) (b : Binding) :
    Contribution :=
  { tier, name := an.key, type_ := b.feature,
    values := match side with | .aggregate => an.routed | .release => []
    infra := match side with | .aggregate => [] | .release => an.routed
    scope, source := .annotation { side, key := an.key, source := an.source } }

/-- The expansions of a component's annotations on one side, in their order: each annotation the
Manifest binds expands, unless the component's attachments on that side already hold its key's
name (`taken`). It models `ExpandAnnotations`. -/
def expand (side : Side) (tier : Tier) (scope : Scope) (bindings : List Binding)
    (taken : List String) (anns : List Annotation) : List Contribution :=
  anns.filterMap (fun an =>
    if taken.contains an.key then none
    else (bindingFor bindings an.key).map (expansionOf side tier scope an))

/-- Every contribution to a node, in the cascade's order: the component's own attachments and the
expansions of its Aggregate-side annotations, the subsystems', the boundaries', and the Release's
attachments for the component and the expansions of its Release-side annotations. -/
def contributions (I : CascadeInput) : List Contribution :=
  let ownTier := if I.module then Tier.module else Tier.component
  let ownScope := if I.module then composedComponent else componentScope
  I.own.map (explicitAt ownTier ownScope) ++
  expand .aggregate ownTier ownScope I.bindings (I.own.map (·.name)) I.aggregateAnnotations ++
  I.subsystems.map (explicitAt (if I.module then .module else .subsystem)
    (if I.module then composedShared else sharedScope)) ++
  I.boundary.map (explicitAt .boundary sharedScope) ++
  I.release.map (explicitAt .release componentScope) ++
  expand .release .release componentScope I.bindings (I.release.map (·.name)) I.releaseAnnotations

/-- Who owns one leaf: the source and scope of the contribution that wrote what it holds. -/
structure Owner where
  /-- What the leaf is traced to. -/
  source : Source
  /-- The scope of the contribution that wrote it. -/
  scope : Scope

/-- A node's attachment of one name as the cascade leaves it: its Feature type, the source of the
contribution that first named it, and the owner of each leaf, by pillar. It models the type and
the provenance of `types.IRFeatureEntry`. -/
structure Attachment where
  /-- The Feature type. -/
  type_ : String
  /-- The source of the contribution that first named the attachment. -/
  stamp : Source
  /-- The owner of each leaf under `values`. -/
  values : OMap Owner
  /-- The owner of each leaf under `infra`. -/
  infra : OMap Owner

/-- Whether a contribution takes a leaf from its owner: an explicit one from an expansion always,
an expansion from an explicit one never, and otherwise unless the owner's scope outranks the
contribution's. It models the rule of `mergeLeaf`. -/
def takesLeaf (old : Owner) (c : Contribution) : Bool :=
  match old.source, c.source with
  | .explicit, .annotation _ => false
  | .annotation _, .explicit => true
  | _, _ => !old.scope.outranks c.scope

/-- One leaf of contribution `c` merged into a pillar's owners. It models `mergeLeaf`. -/
def mergeLeaf (c : Contribution) (owners : OMap Owner) (leaf : String) : OMap Owner :=
  match owners.get? leaf with
  | some old => if takesLeaf old c then owners.set leaf ⟨c.source, c.scope⟩ else owners
  | none => owners.set leaf ⟨c.source, c.scope⟩

/-- The attachment a contribution names first, before its leaves merge. -/
def fresh (c : Contribution) : Attachment :=
  { type_ := c.type_, stamp := c.source, values := OMap.empty, infra := OMap.empty }

/-- One contribution merged into a node's attachments: its leaves merge into the attachment of its
name, and a Feature type it writes replaces the attachment's. Where the attachment and the
contribution each name a Feature type, and different ones, the build halts as
`feature-type-mismatch` (E0013), and the merge is `none`. It models `mergeContribution`. -/
def mergeContribution (m : OMap Attachment) (c : Contribution) : Option (OMap Attachment) :=
  let a := (m.get? c.name).getD (fresh c)
  if a.type_ ≠ "" ∧ c.type_ ≠ "" ∧ a.type_ ≠ c.type_ then none
  else some (m.set c.name
    { a with type_ := if c.type_ = "" then a.type_ else c.type_,
             values := c.values.foldl (mergeLeaf c) a.values,
             infra := c.infra.foldl (mergeLeaf c) a.infra })

/-- A node's attachments: every contribution, in the cascade's order, merged into none. It models
`collectNodeFeatures` up to the defaults a Feature's schema declares. -/
def cascade (I : CascadeInput) : Option (OMap Attachment) :=
  (contributions I).foldlM mergeContribution OMap.empty

/-- Where an attachment comes from, as the compiler states it. It models
`types.AttachmentOrigin`. -/
inductive AttachmentOrigin where
  /-- Every leaf is written explicitly. -/
  | explicit
  /-- Every leaf comes from one annotation's expansion. -/
  | annotation
  /-- The leaves come from more than one source. -/
  | mixed
  deriving DecidableEq

/-- The origin a source alone gives. -/
def Source.origin : Source → AttachmentOrigin
  | .explicit => .explicit
  | .annotation _ => .annotation

/-- The origin of an attachment whose leaves are traced to `sources` and which was first named by
`stamp`: explicit where every leaf is explicit, an annotation where every leaf comes from one
expansion, mixed otherwise, and the stamp's where no leaf is. It models `deriveTopLevelOrigin`
together with the first-sight stamp `finalizeTopLevelOrigin` keeps. -/
def originOf (stamp : Source) : List Source → AttachmentOrigin
  | [] => stamp.origin
  | s :: rest =>
    if (s :: rest).all (· == .explicit) then .explicit
    else match s with
      | .annotation e => if rest.all (· == .annotation e) then .annotation else .mixed
      | .explicit => .mixed

/-- The sources of an attachment's leaves: those under `values`, then those under `infra`, each in
the order the leaves were first written. -/
def Attachment.sources (a : Attachment) : List Source :=
  a.values.entries.map (·.2.source) ++ a.infra.entries.map (·.2.source)

/-- Where an attachment comes from. -/
def Attachment.origin (a : Attachment) : AttachmentOrigin := originOf a.stamp a.sources

/-- A contribution is declared for the node: an attachment one of the node's tiers writes, with its
name, type and leaves, or the expansion, by the binding the Manifest declares for its key, of an
annotation the component carries, writing the leaves the binding routes the annotation to. -/
def Declared (I : CascadeInput) (c : Contribution) : Prop :=
  (c.source = .explicit ∧ ∃ x, (x ∈ I.own ∨ x ∈ I.subsystems ∨ x ∈ I.boundary ∨ x ∈ I.release) ∧
    x.name = c.name ∧ x.type_ = c.type_ ∧ x.values = c.values ∧ x.infra = c.infra) ∨
  (∃ side, ∃ an ∈ I.annotations side, ∃ b ∈ I.bindings, b.key = an.key ∧ c.name = an.key ∧
    c.type_ = b.feature ∧ c.values ++ c.infra = an.routed ∧
    c.source = .annotation { side, key := an.key, source := an.source })

/-! ## The output files -/

/-- Whether a producer named by a name and a scope is one the declarations admit: a component's own
render where a Recipe is bound to the component, an attachment rendered with its component where a
FeatureRecipe is bound to that node and attachment, and an attachment rendered once for its
boundary where one is bound to that boundary and attachment. A component's own render carries an
empty scope, as an attachment with an empty name would, so either declaration admits it. -/
def admitsNamed (U : Universe) : Producer → Bool
  | .component name scope =>
    (scope == "" && U.recipes.contains name) || U.featureRecipes.contains (name, scope)
  | .feature name scope => U.boundaryFeatures.contains (scope, name)
  | _ => false

/-- Whether a producer is one the declarations admit: a named producer as `admitsNamed` says, a
provider's assembly of boundaries where every boundary it lists holds a contributor rendering
through that provider and it lists one at least, and a file declared for a boundary's shared output
where every contributor that declared it is admitted as a named producer and one at least did. -/
def admits (U : Universe) : Producer → Bool
  | .assembly provider boundaries =>
    match U.assemblies.get? provider with
    | some held => !boundaries.isEmpty && boundaries.all held.contains
    | none => false
  | .boundaryFile contributors => !contributors.isEmpty && contributors.all (admitsNamed U)
  | p => admitsNamed U p

/-- The verdict on a build's output files, in the fields of a record's `outputs` section: the paths
no producer placed, each path with each producer there the declarations do not admit, and whether
the link pass changed the path set. -/
structure Verdict where
  /-- The paths no producer placed, in the record's order. -/
  unproduced : List String
  /-- Each path with each producer there the declarations do not admit, in the record's order. -/
  foreign : List (String × Producer)
  /-- Whether the path set after the link pass differs from the one before it. -/
  linkChangedPaths : Bool

/-- A verdict is clean where every path has a producer and every producer is admitted. -/
def Verdict.clean (v : Verdict) : Bool := v.unproduced.isEmpty && v.foreign.isEmpty

/-- The verdict on output paths and the producers placed at each, against the producers the
declarations admit. It says nothing of the link pass. -/
def producersVerdict (U : Universe) (paths : OMap (List Producer)) : Verdict :=
  { unproduced := (paths.entries.filter (·.2.isEmpty)).map (·.1),
    foreign := paths.entries.flatMap (fun e => (e.2.filter (fun p => !admits U p)).map (e.1, ·)),
    linkChangedPaths := false }

/-- The verdict on a record's output section, where it holds the paths, the paths before the link
pass and the universe; both path lists are sorted as the build lists its output. -/
def outputsVerdict (o : Outputs) : Option Verdict :=
  match o.paths, o.beforeLink, o.universe_ with
  | some paths, some before, some U =>
    some { producersVerdict U paths with linkChangedPaths := before != paths.keys }
  | _, _, _ => none

/-- One link patch: the file it names and the rewrite of that file's content it applies. -/
structure LinkPatch (C : Type) where
  /-- The file the patch names. -/
  file : String
  /-- The rewrite of the file's content. -/
  rewrite : C → C

/-- The link pass over a dispatch group's files: each patch rewrites the content of the file it
names, in order. A patch naming a file the group did not emit halts the build as
`link-patch-file-not-emitted` (E0270), and the pass is `none`. It models `applyLinkPatches`. -/
def linkPass {C : Type} (files : OMap C) : List (LinkPatch C) → Option (OMap C)
  | [] => some files
  | p :: ps =>
    match files.get? p.file with
    | some content => linkPass (files.set p.file (p.rewrite content)) ps
    | none => none

/-! ## Examples

Each check computes over literal inputs; they run during the build. -/

/-- A component with the given identity, prefix, own block and Release entries, and no
attachment. -/
private def component (id prefix_ : String) (uses : Uses)
    (release : OMap (OMap ReleaseEntry) := OMap.empty) : ConnectionNode :=
  { id, prefix_, component := uses, attachments := [], scope := [], boundary := [], release }

/-- An edge's source, target, authored target, addressed target and alias. -/
private def coordinates (e : Edge) : String × String × String × String × String :=
  (e.source, e.target, e.authoredTarget, e.addressedTarget, e.alias)

-- A target list draws one edge per entry, a target written twice included, each under its target
-- as its alias; a verbose entry naming no target draws its edge to its alias.
#guard (normalizeUses ((OMap.empty.set "db" (Socket.compact ["a", "a"])).set "cache"
    (Socket.verbose ((OMap.empty.set "x" { target := "", inject := none }).set "y"
      { target := "t", inject := none }))) "c" "" "").map coordinates
  = [("c", "a", "a", "", "a"), ("c", "a", "a", "", "a"), ("c", "x", "x", "", "x"),
     ("c", "t", "t", "", "y")]

-- A component a module contributes has its own block's targets qualified with the module's
-- prefix; a boundary's targets are graph identities as written.
#guard (edgeLoop
    { nodes := [{ (component "data.c" "data" (OMap.empty.set "s" (.compact ["store"]))) with
                  boundary := [{ type := "f", instance_ := "i", surface := "boundary",
                                 uses := OMap.empty.set "s" (.compact ["store"]) }] }]
      exports := OMap.empty
      pruned := [] }).map coordinates
  = [("data.c", "data.store", "store", "data.store", "store"),
     ("data.c", "store", "store", "store", "store")]

-- A Release entry for a connection an authored block draws leaves it as drawn, whatever target the
-- entry names; one for another alias creates an edge; one naming no target draws nothing.
#guard (edgeLoop
    { nodes := [component "c" "" (OMap.empty.set "s" (.compact ["a"]))
                  (OMap.empty.set "s"
                    (((OMap.empty.set "a" { target := "other", creates := true }).set "b"
                      { target := "b", creates := true }).set "z"
                        { target := "", creates := false }))]
      exports := OMap.empty
      pruned := [] }).map (fun e => (coordinates e, e.originRelease))
  = [(("c", "a", "a", "a", "a"), false), (("c", "b", "b", "b", "b"), true)]

-- The export retarget: an alias resolves to the component it publishes, with the addressed target
-- recorded; an alias whose component was removed stays as written; a component's identity wins
-- over an alias of the same name.
#guard (edgeLoop
    { nodes := [component "c" "" (OMap.empty.set "s" (.compact ["pub", "gone", "d"])),
                component "d" "" OMap.empty]
      exports := ((OMap.empty.set "pub" "m.store").set "gone" "m.old").set "d" "m.store"
      pruned := ["m.old"] }).map coordinates
  = [("c", "m.store", "pub", "pub", "pub"), ("c", "gone", "gone", "gone", "gone"),
     ("c", "d", "d", "d", "d")]

-- Keys that stress the encodings reach the edges as written: the empty target, `/`, `~`, `.` and
-- non-ASCII letters, in targets, aliases, sockets and a module prefix.
#guard (edgeLoop
    { nodes := [component "m.é" "m" ((OMap.empty.set "" (.compact [""])).set "/~"
        (.verbose (OMap.empty.set "ключ.x" { target := "", inject := none })))]
      exports := OMap.empty
      pruned := [] }).map (fun e => (e.socket, coordinates e))
  = [("", ("m.é", "m.", "", "m.", "")),
     ("/~", ("m.é", "m.ключ.x", "ключ.x", "m.ключ.x", "ключ.x"))]

-- An entry that writes no inject mapping draws an edge with none, and one that writes an empty
-- mapping draws an edge with an empty one.
#guard (edgeLoop
    { nodes := [component "c" "" (OMap.empty.set "s" (.verbose
        ((OMap.empty.set "a" { target := "", inject := none }).set "b"
          { target := "", inject := some OMap.empty })))]
      exports := OMap.empty
      pruned := [] }).map (·.inject) = [none, some OMap.empty]

-- The nodes are the authored instances `active` kept, in order.
#guard nodesOf [{ id := "a", active := true }, { id := "b", active := false },
    { id := "c", active := true }] = ["a", "c"]

/-! ### Attachments -/

/-- A node of the root Aggregate with nothing written for it. -/
private def bare : CascadeInput :=
  { module := false, own := [], subsystems := [], boundary := [], release := [],
    aggregateAnnotations := [], releaseAnnotations := [], bindings := [] }

/-- The binding the examples' Manifest declares. -/
private def backupBinding : Binding := { key := "backup", feature := "f/backup:1.0.0" }

/-- An attachment named `backup`, of the bound Feature, writing the given values leaves. -/
private def backupWritten (values : List String) : Authored :=
  { name := "backup", type_ := "f/backup:1.0.0", values, infra := [] }

/-- The same attachment writing the given infrastructure leaves and no values leaf. -/
private def backupInfra (infra : List String) : Authored := { backupWritten [] with infra }

/-- An annotation `backup` an author wrote, routed to the given leaves. -/
private def backupAnnotation (routed : List String) : Annotation :=
  { key := "backup", source := "backup", transform := none, routed }

/-- The origin of the attachment `backup` the cascade leaves, where it leaves one. -/
private def backupOrigin (I : CascadeInput) : Option AttachmentOrigin :=
  (cascade I).bind (fun A => (A.get? "backup").map (·.origin))

-- A binding alone: an annotation the Manifest binds expands to an attachment of its key, whose
-- origin is the annotation's.
#guard backupOrigin
    { bare with
      aggregateAnnotations := [backupAnnotation ["schedule"]]
      bindings := [backupBinding] } = some .annotation

-- An annotation a transform-role plugin wrote expands as one an author wrote.
#guard backupOrigin
    { bare with
      releaseAnnotations := [{ backupAnnotation ["retention"] with
                               transform := some "governance/annotator" }]
      bindings := [backupBinding] } = some .annotation

-- An authored attachment alone is explicit.
#guard backupOrigin { bare with own := [backupWritten ["schedule"]] } = some .explicit

-- Both on one attachment: the Aggregate writes it, and the Release's annotation of its key expands
-- onto it, so its values are explicit and its infrastructure expanded.
#guard backupOrigin
    { bare with
      own := [backupWritten ["schedule"]]
      releaseAnnotations := [backupAnnotation ["retention"]]
      bindings := [backupBinding] } = some .mixed

-- Two expansions of one key, one on each side, are mixed, though no leaf is explicit.
#guard backupOrigin
    { bare with
      aggregateAnnotations := [backupAnnotation ["schedule"]]
      releaseAnnotations := [{ backupAnnotation ["retention"] with source := "release" }]
      bindings := [backupBinding] } = some .mixed

-- An annotation the Manifest binds no Feature to expands to nothing.
#guard (cascade { bare with aggregateAnnotations := [backupAnnotation ["schedule"]] }).map
    (·.keys) = some []

-- A component whose own attachments already hold the key's name takes no expansion on that side:
-- the expansion's leaf would otherwise make the attachment mixed.
#guard backupOrigin
    { bare with
      own := [backupWritten ["schedule"]]
      aggregateAnnotations := [backupAnnotation ["window"]]
      bindings := [backupBinding] } = some .explicit

-- Explicit authoring takes a leaf from an expansion whatever its scope: a subsystem writes the leaf
-- an expansion on the component wrote.
#guard backupOrigin
    { bare with
      aggregateAnnotations := [backupAnnotation ["schedule"]]
      subsystems := [backupWritten ["schedule"]]
      bindings := [backupBinding] } = some .explicit

-- An expansion takes no leaf an explicit attachment wrote, whatever its scope.
#guard backupOrigin
    { bare with
      boundary := [backupInfra ["retention"]]
      releaseAnnotations := [backupAnnotation ["retention"]]
      bindings := [backupBinding] } = some .explicit

-- An attachment with no leaf keeps the origin of the contribution that first named it.
#guard backupOrigin
    { bare with
      aggregateAnnotations := [backupAnnotation []]
      bindings := [backupBinding] } = some .annotation

-- Two contributions of one name writing different Feature types halt; one writing none does not.
#guard (cascade
    { bare with
      own := [backupWritten []]
      boundary := [{ backupWritten [] with type_ := "f/other:1.0.0" }] }).isNone
#guard backupOrigin
    { bare with
      own := [backupWritten []]
      boundary := [{ backupWritten [] with type_ := "" }] } = some .explicit

/-- The scopes owning the leaves of the attachment `backup` the cascade leaves, values then
infrastructure. -/
private def backupOwners (I : CascadeInput) : Option (List Scope) :=
  ((cascade I).bind (·.get? "backup")).map
    (fun a => a.values.entries.map (·.2.scope) ++ a.infra.entries.map (·.2.scope))

-- Between two explicit contributions the scope decides: the root Aggregate's component scope keeps
-- a leaf from its subsystems', and the Release's entry for the component takes a leaf from a
-- boundary's.
#guard backupOwners
    { bare with
      own := [backupWritten ["schedule"]]
      subsystems := [backupWritten ["schedule"]] } = some [componentScope]
#guard backupOwners
    { bare with
      boundary := [backupInfra ["retention"]]
      release := [backupInfra ["retention"]] } = some [componentScope]

/-! ### Output files -/

/-- The producers the examples' declarations admit: two components bound to Recipes, one
attachment rendered with its component, one attachment rendered once for the boundary `cluster`,
which both components' boundaries sit in, and the compose provider's assembly of both
boundaries. -/
private def admitted : Universe :=
  { recipes := ["api", "db"], featureRecipes := [("api", "metrics")],
    boundaryFeatures := [("cluster", "agent")],
    assemblies := OMap.empty.set "compose" ["cluster/services", "cluster/data"] }

/-- A map of output paths written from a list of pairs, each path once. -/
private def placed (pairs : List (String × List Producer)) : OMap (List Producer) :=
  pairs.foldl (fun m e => m.set e.1 e.2) OMap.empty

-- Every kind of producer the declarations admit: clean. The attachment rendered once for its
-- boundary is carried by both components the boundary holds, and its files carry the boundary's
-- coordinates, which the declarations admit.
#guard (producersVerdict admitted (placed
    [("a/api.yaml", [.component "api" ""]),
     ("a/metrics.yaml", [.component "api" "metrics"]),
     ("a/agent.yaml", [.feature "agent" "cluster"]),
     ("a/compose.yaml", [.assembly "compose" ["cluster/services", "cluster/data"]]),
     ("a/shared.env", [.boundaryFile [.component "api" "", .component "db" ""]])])).clean

-- A path no producer placed is unproduced, and the verdict is not clean.
#guard (producersVerdict admitted (placed
    [("a/api.yaml", [.component "api" ""]), ("a/stray.yaml", [])])).unproduced
  = ["a/stray.yaml"]
#guard !(producersVerdict admitted (placed [("a/stray.yaml", [])])).clean

-- A producer the declarations do not admit is foreign, with its path: a component bound to no
-- Recipe, an attachment rendered with a component no FeatureRecipe is bound to it on, one rendered
-- once for a boundary that does not declare it, an assembly listing a boundary no contributor of
-- its provider sits in, one of a provider nothing renders through, one listing no boundary, and a
-- boundary file no contributor declared.
#guard match (producersVerdict admitted (placed [("y",
    [.component "cache" "", .component "db" "metrics", .feature "agent" "cluster/data",
     .assembly "compose" ["edge"], .assembly "helm" ["cluster"], .assembly "compose" [],
     .boundaryFile []])])).foreign with
  | [("y", .component "cache" ""), ("y", .component "db" "metrics"),
     ("y", .feature "agent" "cluster/data"), ("y", .assembly "compose" ["edge"]),
     ("y", .assembly "helm" ["cluster"]), ("y", .assembly "compose" []),
     ("y", .boundaryFile [])] => true
  | _ => false

-- The link pass rewrites the content of a file the group emitted and keeps the paths; a patch
-- naming a file the group did not emit halts it.
#guard (linkPass ((OMap.empty.set "a.yaml" "x").set "b.yaml" "z")
    [{ file := "a.yaml", rewrite := (· ++ "y") }]).map (·.entries)
  = some [("a.yaml", "xy"), ("b.yaml", "z")]
#guard (linkPass (OMap.empty.set "a.yaml" "x") [{ file := "c.yaml", rewrite := id }]).isNone

-- A record's verdict says whether the path set changed across the link pass.
#guard (outputsVerdict
    { paths := some (placed [("a", [.component "api" ""])])
      beforeLink := some ["a"]
      universe_ := some admitted }).map (fun v => (v.clean, v.linkChangedPaths))
  = some (true, false)
#guard (outputsVerdict
    { paths := some (placed [("a", [.component "api" ""])])
      beforeLink := some ["a", "b"]
      universe_ := some admitted }).map (·.linkChangedPaths) = some true

end Emission
