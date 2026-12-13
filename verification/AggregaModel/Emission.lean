-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.IR

/-!
# The composition's nodes and edges

The composition's nodes and the edges between them, computed from what the build's capture records
about the composition.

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

end Emission
