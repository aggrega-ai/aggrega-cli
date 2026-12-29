-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.IR

/-!
# The composition's nodes, edges and output files

The composition's nodes and the edges between them, computed from what the build's capture records
about the composition, and the verdict on where the build's output files came from. Each node's
attachments, as the cascade assembles them, are modelled in `AggregaModel.Cascade`.

- `nodesOf`: the component instances flattening met whose `active` kept them.
- `edgeLoop`: the edges the composition's edge pass draws from the connection entries the capture
  records for each component (`Connections`). Per component, in the composition's order, it draws
  the edges of the component's own dependency block, of its attachments' blocks, of the blocks of
  the attachments its subsystems apply to it, and of the blocks of the attachments the Release's
  boundaries apply to it, each block through `normalizeUses` (`blockEdges`). The targets of the
  first three are local to the module the component comes from and are qualified with its prefix
  (`qualified`); a boundary's targets name graph identities as written. Then the Release's own
  entries run (`releasePass`), and last the retarget (`retarget`), which resolves each edge's target
  (`resolveTarget`) and records the target it addressed.

## What a target reaches

`resolveTarget` answers a target in two steps. A name that is a component's identity stays, and one
that is an export alias becomes what the alias publishes (`resolve`); where that reaches a
component, held or removed by a false `active`, it is the whole component. Only a name left over is
cut, once, at its last dot (`cut`): what precedes the dot is looked up the same way, and what follows
it must be a name that component's Component exports (`exportsOf`). A module's alias therefore wins
over the exported component of the same spelling, and a module may publish one, because the alias's
own value is cut in its place.

A name is cut only as its document wrote it. A name written in a module is looked up behind the
module's prefix, so the prefix's own dot is no part of it: what precedes the last dot must lie inside
the module whose document wrote the name (`inside`). That is the component's module for a target in
the module's document, the root for a target the Release writes (`scope`), and, for an alias, the
module that wrote the name the alias comes to stand for (`writer`). `api` written in a module `suite`
is `suite.api` to the composition, and never the `api` a component `suite` beside the module exports;
`suite.api` written at the root is.

A name that reaches no exported component is left as `resolve` gives it, and the rules over the
finalised graph refuse it: `uses-target-not-exported` (E0358) where the component exports nothing of
that name, `uses-target-not-active` (E0077) where a false `active` removed the component,
`dangling-uses-target` (E0066) where the name reaches no component at all.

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

`Cascade.ofNode` assembles each node's attachments, with their values and origins, from the
documents flattening read, the Release's boundary tree and the annotation side table; its module,
`AggregaModel.Cascade`, states the cascade's tiers and merge, and `attachments_declared` is proved
over it.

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
  { source, target, authoredTarget := target, addressedTarget := "", exportedComponent := none,
    socket, alias := target,
    originFeature, originFeatureInstance, originSurface := "", originRelease := false,
    inject := none }

/-- The edge one alias's entry of a verbose socket draws from `source`: to the target the entry
names, or to the alias where it names none, with the entry's inject mapping. It models
`buildVerboseEdge`. -/
def verboseEdge (source socket originFeature originFeatureInstance alias : String)
    (entry : VerboseEntry) : Edge :=
  let target := if entry.target = "" then alias else entry.target
  { source, target, authoredTarget := target, addressedTarget := "", exportedComponent := none,
    socket, alias,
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
  { source, target := entry.target, authoredTarget := entry.target, addressedTarget := "",
    exportedComponent := none, socket, alias, originFeature := "", originFeatureInstance := "",
    originSurface := "",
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

/-- Whether `t` is the identity of a component flattening met: one the composition holds, or one a
false `active` removed. -/
def isComponent (C : Connections) (t : String) : Bool := isNode C t || C.pruned.contains t

/-- What a name stands for before anything is cut from it: the name itself where it is a component's
identity, else what the export alias of that name publishes, whether the composition kept that
component or a false `active` removed it, else the name as it stands. The alias table is read as
flattening returned it, before the aliases of removed components are dropped from what the
composition publishes, so a connection through an alias of a removed component reaches that
component, and `uses-target-not-active` (E0077) refuses it. It models `resolveAlias`. -/
def resolve (C : Connections) (t : String) : String :=
  if isNode C t then t else (C.exports.get? t).getD t

/-- Whether `name` lies inside the module of prefix `module`: every name does in the root's, whose
prefix is empty, and in another's a name behind its prefix. The module's own name does not. -/
def inside (module name : String) : Bool :=
  decide (module = "") || (module ++ ".").toList.isPrefixOf name.toList

/-- The module whose document wrote what the name `t` stands for: where `t` is an export alias, the
one that wrote the name the alias comes to stand for; else `module`, whose document wrote `t`. -/
def writer (C : Connections) (module t : String) : String :=
  if isNode C t then module
  else if (C.exports.get? t).isSome then (C.exportWriters.get? t).getD "" else module

/-- A name cut once, at its last dot: what precedes the dot and what follows it. None for a name
holding no dot. It models `types.CutExportedComponent`. -/
def cut (t : String) : Option (String × String) :=
  match t.toList.reverse.dropWhile (· != '.') with
  | [] => none
  | _ :: before => some (String.ofList before.reverse,
      String.ofList (t.toList.reverse.takeWhile (· != '.')).reverse)

/-- The names of the components that component `n`'s Component exports, in the order it declares
them; empty where it exports none. -/
def exportsOf (C : Connections) (n : String) : List String :=
  ((C.exportedComponents.get? n).map OMap.keys).getD []

/-- A name read as a component and one that component may export, `module` being the module whose
document wrote it: what precedes its last dot must lie inside that module and, looked up through the
alias table once, be a component, held or removed, and what follows the dot is given beside that
component's identity. None for a name that is itself a component's, and for one whose first part
reaches none. What the first part stands for is tried before the first part as written, so the
removed component is found where an alias of its name publishes something else that is no component.
It models `exportingOwner`. -/
def exportingOwner (C : Connections) (module t : String) : Option (String × String) :=
  if isComponent C t then none
  else match cut t with
    | none => none
    | some (first, name) =>
      if inside module first then
        ([resolve C first, first].find? (isComponent C)).map (fun owner => (owner, name))
      else none

/-- What the target `t`, written in the document of `module`, reaches: a component of the composition
and, where the target names one of those its Component exports, that one's name. A target that
reaches no exported component is what `resolve` gives, with no name. It models `resolveTarget`. -/
def resolveTarget (C : Connections) (module t : String) : String × Option String :=
  match exportingOwner C (writer C module t) (resolve C t) with
  | some (owner, name) =>
    if isNode C owner && (exportsOf C owner).contains name then (owner, some name)
    else (resolve C t, none)
  | none => (resolve C t, none)

/-- The target an edge records as the one it addressed: the target it was looked up by, less the
name of an exported component the target itself writes. A target that is an alias keeps its name,
since what the alias publishes is the module's to write, an alias naming itself included. The name is
left out whether the component exports it or not. It models what `resolveEdgeTarget` records. -/
def addressed (C : Connections) (module t : String) : String :=
  match exportingOwner C (writer C module t) (resolve C t) with
  | some (_, name) =>
    if name ≠ "" ∧ resolve C t = t ∧ writer C module t = module then
      ((cut t).map Prod.fst).getD t
    else t
  | none => t

/-- The prefix of the module whose document wrote edge `e`'s target. A target the edge names as it is
written is the root's: one written in the root Aggregate, or by the Release, whose targets name graph
identities. Any other is written in the document of the module `e`'s source comes from, and stands
behind its prefix. -/
def scope (C : Connections) (e : Edge) : String :=
  if e.target = e.authoredTarget then ""
  else ((C.nodes.find? (fun n => n.id == e.source)).map (·.prefix_)).getD ""

/-- An edge with the target it addressed recorded and its target resolved, with the name of the
exported component it reaches. It models `resolveEdgeTarget`, which `topology.BuildContext` asks of
every edge. -/
def retarget (C : Connections) (e : Edge) : Edge :=
  { e with addressedTarget := addressed C (scope C e) e.target,
           target := (resolveTarget C (scope C e) e.target).1,
           exportedComponent := (resolveTarget C (scope C e) e.target).2 }

/-- The composition's edges: every component's authored blocks in the composition's order, then the
Release's own entries, then the retarget. It models the edge pass of `topology.BuildContext`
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

/-- The prefix of the module whose document writes the block: the component's own module for its own
block, its attachments' and its subsystems', and the root for a boundary's block and the Release's
entries. -/
def Block.scope (b : Block) : String :=
  match b.place with
  | .boundary _ | .release => ""
  | .component | .attachment _ | .scope _ => b.prefix_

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

/-- The edge an entry draws, before the retarget. -/
def drawn (a : Entry) : Edge :=
  { source := a.block.source, target := address a, authoredTarget := a.target,
    addressedTarget := "", exportedComponent := none, socket := a.socket, alias := a.alias,
    originFeature := a.block.feature, originFeatureInstance := a.block.instance_,
    originSurface := a.block.surface,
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
      pruned := []
      exportWriters := OMap.empty
      exportedComponents := OMap.empty }).map coordinates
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
      pruned := []
      exportWriters := OMap.empty
      exportedComponents := OMap.empty }).map (fun e => (coordinates e, e.originRelease))
  = [(("c", "a", "a", "a", "a"), false), (("c", "b", "b", "b", "b"), true)]

-- The export retarget: an alias resolves to the component it publishes, with the addressed target
-- recorded; an alias whose component was removed resolves to that component; a component's
-- identity wins over an alias of the same name.
#guard (edgeLoop
    { nodes := [component "c" "" (OMap.empty.set "s" (.compact ["pub", "gone", "d"])),
                component "d" "" OMap.empty]
      exports := ((OMap.empty.set "pub" "m.store").set "gone" "m.old").set "d" "m.store"
      pruned := ["m.old"]
      exportWriters := OMap.empty
      exportedComponents := OMap.empty }).map coordinates
  = [("c", "m.store", "pub", "pub", "pub"), ("c", "m.old", "gone", "gone", "gone"),
     ("c", "d", "d", "d", "d")]

-- Through a module re-exporting an alias whose component was removed (`d: m.db` over `db: db`), the
-- connection reaches the removed component, as one naming the module's own alias does; an alias
-- named as a removed component (`db: other`) leads on to the component it publishes.
#guard (edgeLoop
    { nodes := [component "c" "" (OMap.empty.set "s" (.compact ["q.d", "q.m.db", "m.db"]))]
      exports := ((OMap.empty.set "q.d" "q.m.db").set "q.m.db" "q.m.db").set "m.db" "m.other"
      pruned := ["q.m.db", "m.db"]
      exportWriters := OMap.empty
      exportedComponents := OMap.empty }).map coordinates
  = [("c", "q.m.db", "q.d", "q.d", "q.d"), ("c", "q.m.db", "q.m.db", "q.m.db", "q.m.db"),
     ("c", "m.other", "m.db", "m.db", "m.db")]

/-- The composition the target examples resolve in: `dify`, whose Component exports `api` and
`console`; `db`, whose Component exports nothing; the module `m`, which holds a `dify` of its own and
publishes it whole as `suite`, its `api` as `front`, a name it does not export as `wrong` and its
removed component `off` as `gone`; and the module `dify`, which publishes its `front` as `web`, the
spelling of an exported component, and as `leak` the name `api`, which nothing in it has. A module
`dify` inside `m` publishes the same `leak`, which `m` publishes as `relay`. -/
private def exporting : Connections :=
  { nodes := ["dify", "db", "m.dify", "dify.front"].map (fun id => component id "" OMap.empty)
    exports := [("m.suite", "m.dify"), ("m.front", "m.dify.api"), ("m.wrong", "m.dify.apii"),
      ("m.gone", "m.off"), ("dify.web", "dify.front"), ("dify.leak", "dify.api"),
      ("m.dify.leak", "m.dify.api"), ("m.relay", "m.dify.api")].foldl
        (fun m e => m.set e.1 e.2) OMap.empty
    exportWriters := [("m.suite", "m"), ("m.front", "m"), ("m.wrong", "m"), ("m.gone", "m"),
      ("dify.web", "dify"), ("dify.leak", "dify"), ("m.dify.leak", "m.dify"),
      ("m.relay", "m.dify")].foldl (fun m e => m.set e.1 e.2) OMap.empty
    pruned := ["m.off", "off"]
    exportedComponents :=
      let suite := ["api", "console", "web"].foldl (fun m k => m.set k ⟨none⟩) OMap.empty
      (OMap.empty.set "dify" suite).set "m.dify" suite }

-- What each target written at the root reaches. A component's identity and an alias of a component
-- are the whole component; what is left names a component, or an alias of one, and one its Component
-- exports, or is an alias publishing that; and an alias wins over the exported component of its
-- spelling.
#guard ["dify", "dify.api", "m.suite", "m.suite.console", "m.front", "dify.web"].map
    (resolveTarget exporting "")
  = [("dify", none), ("dify", some "api"), ("m.dify", none), ("m.dify", some "console"),
     ("m.dify", some "api"), ("dify.front", none)]

-- A target that reaches no exported component is left as the alias table gives it: a name the
-- Component does not export, a component exporting nothing, a name no component has, an alias
-- publishing a name the Component does not export, one written on an alias that already names an
-- exported component, one of a removed component, written or through its alias, and an empty name.
#guard ["dify.apii", "db.api", "nope.api", "m.wrong", "m.front.api", "off.api", "m.gone.api",
    "dify.", ".api", "nope"].map (resolveTarget exporting "")
  = [("dify.apii", none), ("db.api", none), ("nope.api", none), ("m.dify.apii", none),
     ("m.front.api", none), ("off.api", none), ("m.gone.api", none), ("dify.", none),
     (".api", none), ("nope", none)]

-- A name is cut only as its document wrote it. Written in a module, a name with no dot is not cut at
-- the module's prefix, whose spelling a component beside the module has; the same holds of the name
-- an alias publishes, and of one that alias is published again by. A name the module writes with a
-- dot is cut, and so is `dify.api` written at the root.
#guard [("dify", "dify.api"), ("", "dify.leak"), ("m", "m.dify.leak"), ("", "m.relay"),
    ("m.dify", "m.dify.api"), ("m", "m.dify.api"), ("m", "m.suite.console"), ("", "dify.api")].map
      (fun e => resolveTarget exporting e.1 e.2)
  = [("dify.api", none), ("dify.api", none), ("m.dify.api", none), ("m.dify.api", none),
     ("m.dify.api", none), ("m.dify", some "api"), ("m.dify", some "console"), ("dify", some "api")]

-- A module's prefix is inside no name but one behind it.
#guard [("", "x"), ("m", "m.x"), ("m", "m"), ("m", "mx.y"), ("m.q", "m.x"), ("é", "é.x")].map
    (fun e => inside e.1 e.2)
  = [true, true, false, false, false, true]

-- The target an edge records as addressed leaves out the name written on a component, whether the
-- component exports it or not, and keeps an alias as written.
#guard ["dify", "dify.api", "m.suite.console", "m.front", "dify.web", "dify.apii", "db.api",
    "nope.api", "m.wrong", "off.api", "dify."].map (addressed exporting "")
  = ["dify", "dify", "m.suite", "m.front", "dify.web", "dify", "db", "nope.api", "m.wrong", "off",
     "dify."]
#guard addressed exporting "dify" "dify.api" = "dify.api"

-- A name is cut once, at its last dot.
#guard ["a.b.c", "a", "", ".", "a.", ".b", "é.ключ"].map cut
  = [some ("a.b", "c"), none, none, some ("", ""), some ("a", ""), some ("", "b"),
     some ("é", "ключ")]

-- An edge to an exported component reaches the component, with the name beside it, whichever of the
-- three ways its target was written; a list's alias is the target as written.
#guard (edgeLoop { exporting with
    nodes := exporting.nodes ++
      [component "app" "" (OMap.empty.set "s" (.compact ["dify.api", "m.front", "dify"]))] }).map
      (fun e => (coordinates e, e.exportedComponent))
  = [(("app", "dify", "dify.api", "dify", "dify.api"), some "api"),
     (("app", "m.dify", "m.front", "m.front", "m.front"), some "api"),
     (("app", "dify", "dify", "dify", "dify"), none)]

-- The module `dify`'s own component writes `api` and reaches nothing; the Release writes `dify.api`
-- on the same component and reaches what the component `dify` exports.
#guard (edgeLoop { exporting with
    nodes := exporting.nodes ++
      [{ component "dify.user" "dify" (OMap.empty.set "s" (.compact ["api"])) with
         release := OMap.empty.set "r"
          (OMap.empty.set "a" { target := "dify.api", creates := true }) }] }).map
      (fun e => (coordinates e, e.exportedComponent))
  = [(("dify.user", "dify.api", "api", "dify.api", "api"), none),
     (("dify.user", "dify", "dify.api", "dify", "a"), some "api")]

-- Keys that stress the encodings reach the edges as written: the empty target, `/`, `~`, `.` and
-- non-ASCII letters, in targets, aliases, sockets and a module prefix.
#guard (edgeLoop
    { nodes := [component "m.é" "m" ((OMap.empty.set "" (.compact [""])).set "/~"
        (.verbose (OMap.empty.set "ключ.x" { target := "", inject := none })))]
      exports := OMap.empty
      pruned := []
      exportWriters := OMap.empty
      exportedComponents := OMap.empty }).map (fun e => (e.socket, coordinates e))
  = [("", ("m.é", "m.", "", "m.", "")),
     ("/~", ("m.é", "m.ключ.x", "ключ.x", "m.ключ.x", "ключ.x"))]

-- An entry that writes no inject mapping draws an edge with none, and one that writes an empty
-- mapping draws an edge with an empty one.
#guard (edgeLoop
    { nodes := [component "c" "" (OMap.empty.set "s" (.verbose
        ((OMap.empty.set "a" { target := "", inject := none }).set "b"
          { target := "", inject := some OMap.empty })))]
      exports := OMap.empty
      pruned := []
      exportWriters := OMap.empty
      exportedComponents := OMap.empty }).map (·.inject) = [none, some OMap.empty]

-- The nodes are the authored instances `active` kept, in order.
#guard nodesOf [{ id := "a", active := true }, { id := "b", active := false },
    { id := "c", active := true }] = ["a", "c"]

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
