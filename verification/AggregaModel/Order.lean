-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import Lean.Data.Json
import AggregaModel.Emission
import AggregaModel.Record
import AggregaModel.Wiring

/-!
# Orders the input does not fix

A Lean function gives one result for one input. What can still differ between two builds of one
input is an order the input does not fix: the order a Go `map` enumerates its entries in, or the
order a dispatch group's producers place their files in. This module states the computations whose
results must not depend on such an order, and the encoding that carries author order into the
capture record.

- `graph`: the composition's nodes and edges (`nodesOf`, `edgeLoop`), with every finite map the
  edge pass reads by key given as an enumeration in an arbitrary order (`Lookups`). `readThrough`
  rebuilds the record's connection entries through lookups into those enumerations, so the edges
  are computed from them. The node set reads no map by key: it is the authored list, in the order
  flattening met it, filtered by `active`.
- `resolve`: a dispatch group's placements resolved into the file kept at each path and the
  producers named at each path. It models `assembledFileSet.resolve`.
- `encode`: an ordered map written as an array of `[key, value]` pairs in author order, the
  encoding the capture record uses for every ordered map, because a JSON object held as `Lean.Json`
  is a map sorted by key and cannot carry author order. `RecordReader.omap` reads it back.
-/

open Lean (Json)

namespace Order

/-! ## The graph build's lookups -/

/-- What a component's placement yields for the edge pass: the connection entries of the
attachments the Release's boundaries holding the component apply, and the Release's own entries
for the component. -/
structure Placed where
  /-- The connection entries of the attachments the Release's boundaries apply to the component. -/
  boundary : List FU
  /-- The Release's own entries for the component, by socket and then alias. -/
  release : OMap (OMap ReleaseEntry)

/-- The finite maps the composition's edge pass reads by key, each as an enumeration in an
arbitrary order: an `OMap` whose order is any order its entries may come in. Two of them are Go
`map`s, whose enumeration order Go leaves unspecified, and the other two are ordered maps the edge
pass reads only by key, so the order of none of them is assumed.

- `attachments`: by component identity, the connection entries of the component's attachments, as
  the edge pass reads `FeatureAttachments`, a Go `map`.
- `placement`: by component identity, what the component's placement yields, as the edge pass reads
  the boundary placement (`BoundaryInfra`, a Go `map`) and walks the Release's boundaries along
  it.
- `exports`: the alias table the export retarget reads, an ordered map.
- `pruned`: the components a false `active` removed, whose aliases the retarget drops, an ordered
  map read for membership. -/
structure Lookups where
  /-- The attachments' connection entries, by component identity. -/
  attachments : OMap (List FU)
  /-- What each component's placement yields, by component identity. -/
  placement : OMap Placed
  /-- The alias table. -/
  exports : OMap String
  /-- The components a false `active` removed. -/
  pruned : List String

/-- Component `n` with the entries the lookups give for its identity: its attachments' connection
entries, the boundary attachments' and the Release's own entries, none where the lookup finds no
entry. -/
def readNode (L : Lookups) (n : ConnectionNode) : ConnectionNode :=
  let placed := L.placement.get? n.id
  { n with attachments := (L.attachments.get? n.id).getD [],
           boundary := (placed.map (·.boundary)).getD [],
           release := (placed.map (·.release)).getD OMap.empty }

/-- The record's connection entries as the edge pass reads them through the lookups: every
component in the composition's order, each with what the lookups give for its identity, and the
alias table and removed components the lookups enumerate. -/
def readThrough (L : Lookups) (C : Connections) : Connections :=
  { nodes := C.nodes.map (readNode L), exports := L.exports, pruned := L.pruned }

/-- The composition's graph, its nodes and its edges, with the edge pass reading every finite map
through the lookups `L`. The edges are `edgeLoop` over the connection entries `readThrough` reads;
the nodes are `nodesOf`, which reads no map by key. -/
def graph (L : Lookups) (A : List AuthoredNode) (C : Connections) : List String × List Edge :=
  (Emission.nodesOf A, Emission.edgeLoop (readThrough L C))

/-- The lookups the record's own entries give, each map enumerated in the composition's order.
`h` says no two components share an identity, so each identity is a key once. -/
def recorded (C : Connections) (h : (C.nodes.map (·.id)).Nodup) : Lookups :=
  { attachments := ⟨C.nodes.map (fun n => (n.id, n.attachments)), by rw [List.map_map]; exact h⟩
    placement := ⟨C.nodes.map (fun n => (n.id, { boundary := n.boundary, release := n.release })),
      by rw [List.map_map]; exact h⟩
    exports := C.exports
    pruned := C.pruned }

/-- Two lookups enumerate the same maps, each perhaps in another order. -/
structure Lookups.Perm (L₁ L₂ : Lookups) : Prop where
  /-- The attachments' entries, in another order. -/
  attachments : L₁.attachments.entries.Perm L₂.attachments.entries
  /-- The placements' entries, in another order. -/
  placement : L₁.placement.entries.Perm L₂.placement.entries
  /-- The alias table's entries, in another order. -/
  exports : L₁.exports.entries.Perm L₂.exports.entries
  /-- The removed components, in another order. -/
  pruned : L₁.pruned.Perm L₂.pruned

/-! ## The assembled output -/

/-- A file as a dispatch group writes it. It models `AssembledFile`. -/
structure File where
  /-- The file's format. -/
  format : String
  /-- The file's content. -/
  content : String
  deriving DecidableEq

/-- One placement of a file into a dispatch group: the path it lands at, the label of the producer
that placed it, and the file. It models `assembledFileEntry`. -/
structure Placement where
  /-- The path the file lands at. -/
  path : String
  /-- The label of the producer that placed the file. -/
  producer : String
  /-- The file's format. -/
  format : String
  /-- The file's content. -/
  content : String
  deriving DecidableEq

/-- The file a placement places. -/
def Placement.file (p : Placement) : File := ⟨p.format, p.content⟩

/-- A placement's producer and format: what `resolve` sorts a path's placements by. -/
def Placement.sortKey (p : Placement) : String × String := (p.producer, p.format)

/-- Whether the producer and format `x` sort strictly before `y`: by producer, and by format
between two of one producer. It models the comparison `assembledFileSet.resolve` sorts a path's
placements by. Text compares as Go compares strings, byte by byte; over UTF-8 that is the order of
code points, Lean's order on text. -/
def sortsBefore (x y : String × String) : Bool :=
  if x.1 = y.1 then decide (x.2 < y.2) else decide (x.1 < y.1)

/-- The placements at `path`, in the order `resolve` reads them: sorted by producer, then format,
by a stable sort, so two placements equal in both keep the order they arrived in. It models the
grouping by path and the `sort.SliceStable` of `assembledFileSet.resolve`. -/
def ordered (ps : List Placement) (path : String) : List Placement :=
  (ps.filter (·.path == path)).mergeSort (fun a b => !sortsBefore b.sortKey a.sortKey)

/-- The two maps `assembledFileSet.resolve` returns: the file kept at each path, the first of the
path's placements in `ordered`'s order; and the producers named at each path, each once, in that
order. A path no placement names is in neither. -/
def resolve (ps : List Placement) : (String → Option File) × (String → Option (List String)) :=
  (fun path => (ordered ps path).head?.map Placement.file,
   fun path => match ordered ps path with
     | [] => none
     | l => some (Wiring.firstPositions [] (l.map (·.producer))))

/-- No two placements share a path, a producer and a format and differ in content. -/
def ContentsAgree (ps : List Placement) : Prop :=
  ∀ a ∈ ps, ∀ b ∈ ps, a.path = b.path → a.producer = b.producer → a.format = b.format →
    a.content = b.content

/-! ## The pairs encoding -/

/-- An ordered map as the capture record writes one: an array of `[key, value]` pairs in author
order, each value written by `value`. `RecordReader.omap` reads it back as the map. -/
def encode {V : Type} (value : V → Json) (m : OMap V) : Json :=
  Json.arr (m.entries.map (fun e => Json.arr #[Json.str e.1, value e.2])).toArray

/-! ## Examples

Each check computes over literal inputs; they run during the build. -/

/-- A component with the given identity and own block, and no attachment. -/
private def node (id : String) (uses : Uses) : ConnectionNode :=
  { id, prefix_ := "", component := uses, attachments := [], scope := [], boundary := [],
    release := OMap.empty }

/-- One attachment's block holding one socket's target list. -/
private def attachment (name socket : String) (targets : List String) : FU :=
  { type := "f", instance_ := name, surface := "component",
    uses := OMap.empty.set socket (.compact targets) }

/-- A map written from a list of pairs, each key once. -/
private def ofList {V : Type} (pairs : List (String × V)) : OMap V :=
  pairs.foldl (fun m e => m.set e.1 e.2) OMap.empty

/-- What the placement of `b` yields in the examples: a boundary attachment naming the alias `pub`,
and a Release entry creating an edge to `a`. -/
private def placedB : Placed :=
  { boundary := [attachment "bnd" "s" ["pub"]]
    release := OMap.empty.set "s" (OMap.empty.set "r" ⟨"a", true⟩) }

/-- The lookups of the examples: the given attachments map, alias table and removed components,
and the placement of `b`. -/
private def lookupsIn (attachments : List (String × List FU)) (exports : List (String × String))
    (pruned : List String) : Lookups :=
  { attachments := ofList attachments
    placement := ofList [("b", placedB)]
    exports := ofList exports
    pruned }

/-- The composition the lookup examples read: `a` and `b`, the first naming the alias `pub`. -/
private def twoNodes : Connections :=
  { nodes := [node "a" (OMap.empty.set "s" (.compact ["pub"])), node "b" OMap.empty]
    exports := OMap.empty
    pruned := [] }

/-- An edge's source, target, socket, alias and the surface it was written on. -/
private def coords (e : Edge) : String × String × String × String × String :=
  (e.source, e.target, e.socket, e.alias, e.originSurface)

-- The edges are computed from the lookups: what the attachments map holds for `a`, the boundary
-- attachment and the Release entry the placement map holds for `b`, and the alias the table
-- resolves `pub` to all reach them.
#guard ((graph (lookupsIn [("a", [attachment "x" "t" ["b"]])] [("pub", "b")] []) [] twoNodes).2.map
    coords)
  = [("a", "b", "s", "pub", ""), ("a", "b", "t", "b", "component"),
     ("b", "b", "s", "pub", "component"), ("b", "a", "s", "r", "")]

-- Another map gives other edges: no attachment for `a`, and `pub` left as written once the
-- component it publishes is removed.
#guard ((graph (lookupsIn [] [("pub", "b")] ["b"]) [] twoNodes).2.map coords)
  = [("a", "pub", "s", "pub", ""), ("b", "pub", "s", "pub", "component"), ("b", "a", "s", "r", "")]

-- The same maps enumerated in another order give the same graph, keys that stress the encodings
-- included.
#guard ((graph (lookupsIn [("", []), ("a", [attachment "x" "t" ["/"]]), ("é", []), ("~", [])]
      [("pub", "b"), (".", "~")] ["/", "."]) [] twoNodes).2.map coords)
  = ((graph (lookupsIn [("~", []), ("é", []), ("a", [attachment "x" "t" ["/"]]), ("", [])]
      [(".", "~"), ("pub", "b")] [".", "/"]) [] twoNodes).2.map coords)

-- The record's own lookups give the record's edges.
#guard ((graph (recorded twoNodes (by decide)) [] twoNodes).2.map coords) =
  (Emission.edgeLoop twoNodes).map coords

/-- A placement. -/
private def placed (path producer format content : String) : Placement :=
  { path, producer, format, content }

/-- The file kept at `path` and the producers named there, as text. -/
private def resolvedAt (ps : List Placement) (path : String) :
    Option (String × String) × Option (List String) :=
  (((resolve ps).1 path).map (fun f => (f.format, f.content)), (resolve ps).2 path)

-- A path's file is the one of the producer first in text order, and of the format first among
-- that producer's; the producers are named once each, in that order. A path nothing placed at is
-- in neither map.
#guard resolvedAt [placed "p" "feature b" "yaml" "1", placed "p" "component a" "yaml" "2",
    placed "p" "component a" "json" "3", placed "p" "feature b" "json" "4"] "p"
  = (some ("json", "3"), some ["component a", "feature b"])
#guard resolvedAt [placed "p" "component a" "yaml" "1"] "q" = (none, none)

-- Keys that stress the encodings, as paths and producers: the empty text, `/`, `~`, `.` and
-- non-ASCII letters, each path resolved apart from the others.
#guard resolvedAt [placed "" "~" "yaml" "1", placed "/" "é" "yaml" "2", placed "" "." "yaml" "3",
    placed "é/~" "" "yaml" "4"] ""
  = (some ("yaml", "3"), some [".", "~"])
#guard resolvedAt [placed "" "~" "yaml" "1", placed "/" "é" "yaml" "2", placed "" "." "yaml" "3",
    placed "é/~" "" "yaml" "4"] "é/~"
  = (some ("yaml", "4"), some [""])
#guard resolvedAt [placed "/" "ключ" "yaml" "1", placed "/" "é" "yaml" "2"] "/"
  = (some ("yaml", "2"), some ["é", "ключ"])

-- The same placements arriving in another order resolve the same.
#guard resolvedAt [placed "p" "b" "yaml" "1", placed "p" "a" "yaml" "2", placed "q" "a" "x" "3"] "p"
  = resolvedAt [placed "q" "a" "x" "3", placed "p" "a" "yaml" "2", placed "p" "b" "yaml" "1"] "p"

-- The proviso is needed: two placements equal in path, producer and format and differing in
-- content keep their arrival order, so the two orders keep different files.
#guard resolvedAt [placed "p" "component a" "yaml" "one", placed "p" "component a" "yaml" "two"] "p"
  = (some ("yaml", "one"), some ["component a"])
#guard resolvedAt [placed "p" "component a" "yaml" "two", placed "p" "component a" "yaml" "one"] "p"
  = (some ("yaml", "two"), some ["component a"])

-- The encoding writes each key once, in author order, the empty key, `/`, `~`, `.` and non-ASCII
-- letters included, and the record reader reads the text back into the same map.
#guard (encode Json.str
    (ofList [("", "1"), ("/", "2"), ("~", "3"), (".", "4"), ("é", "5")])).compress
  = r#"[["","1"],["/","2"],["~","3"],[".","4"],["é","5"]]"#
#guard (match Json.parse (encode Json.str
      (ofList [("é", "5"), ("", "1"), ("~", "3"), ("/", "2"), (".", "4")])).compress with
    | .ok j => (RecordReader.bag j).toOption.map (·.entries)
    | .error _ => none)
  = some [("é", "5"), ("", "1"), ("~", "3"), ("/", "2"), (".", "4")]

-- Two maps holding the same entries in different orders encode differently: the encoding carries
-- the order.
#guard encode Json.str (ofList [("a", "1"), ("b", "2")]) !=
  encode Json.str (ofList [("b", "2"), ("a", "1")])

-- An empty map is an empty array, and a map of empty maps keeps each inner map present.
#guard (encode Json.str (OMap.empty : OMap String)).compress = "[]"
#guard (encode (encode Json.str)
    (ofList [("zeta", OMap.empty), ("alpha", ofList [("k", "v")])])).compress
  = r#"[["zeta",[]],["alpha",[["k","v"]]]]"#

end Order
