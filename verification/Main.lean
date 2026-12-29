-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import Lean.Data.Json
import AggregaModel

/-!
# The model's executable

`aggrega-model <records.jsonl>` reads a file of capture records, one JSON object per line, and
prints one line per record: the model's own answer for each section the record's inputs allow. It
reads through `parseRecord`, computes through the definitions of the library and writes every
ordered map through `Order.encode`, the encoding the capture uses, so a reader of a capture record
reads an answer. It computes nothing itself: each section is a call into the library.

A line of output is `{"id", "composition"?, "connections"?, "cascade"?, "verdict"?, "nodes"?, "edges"?, "irEdges"?, "pipes"?,
"uses"?, "stamp"?, "outputs"?}`, and a section is printed exactly when the record holds the inputs it
needs:

- `composition`: the composition `Flatten.flatten` builds from `composition.documents`, in the layout
  of the record's `composition.flattened` (`nodes`, `pruned`, `declaring`, `exports`, `modules`). It
  is printed where flattening returns a composition, and absent where flattening halts.
- `verdict`: what the build meets in flattening, from `composition.documents`: `"clean"` where
  `Flatten.verdict` finds no halt, `{"halt": code}` with the halt's short code where it finds one,
  and `{"unfollowed": reason}` where the documents do not follow the walk.
- `connections`: `Cascade.connections`, the connection entries derived from `composition.documents`
  and the Release's boundary tree, with each component's boundary path as `Cascade.inputsOf` reads
  it, in the layout of the record's `connections` (`nodes`, `exports`, `pruned`,
  `exportedComponents`). What each component's Component exports is no part of any document, so it is
  the record's own, carried through, and left out where nothing is exported. The `edges` section
  stays computed from the record's own `connections`. It needs `composition.documents`, `release`,
  `sideTable`, `defaults`, `cascade` and the boundary paths, and a composition flattening returns.
- `cascade`: `Cascade.ofComposition` from the same inputs, for each component in the order the build
  visits them, `{boundaryPath, contributions, attachments, order}` in the layout of the record's
  `cascade`. A component whose cascade halts has no entry, and no component after it has one.
  Where flattening is clean and a component's cascade halts, `verdict` is the cascade's halt,
  `feature-type-mismatch` (E0013).
- `nodes`: from `composition.documents`, the identities of the nodes `Flatten.flatten` builds, in
  the composition's order, printed where the verdict is clean; they are exactly the component
  declarations whose own toggle keeps them (`Flatten.nodes_exactly_active_authored`). Without
  documents, the identities `Emission.nodesOf` keeps, from `nodes.authored`.
- `edges`: `Emission.edgeLoop`, from `connections`, with the module that wrote each export alias read
  off `composition.documents`. An edge reaching an exported component carries its
  name as `exportedComponent`; one reaching a whole component has no such member. It is left out for
  a record with no `composition` whose export aliases publish a dotted name: which document wrote
  that name decides whether it is cut.
- `irEdges`: the graph's edges as `irGraphEdge` writes them from the composition's, from
  `topologyEdges`.
- `pipes`: `Wiring.nodePipes` for each node of `nodes.ir`, in that order, from `nodes.ir`, `irEdges`
  (the edges the pipes read, in graph order), `provides`, `selfInject` and `attachmentInject`. A node
  `selfInject` or `attachmentInject` holds no entry for has no block. The `augment` section, where
  the record holds one, adds the bags it names; without it nothing is added.
- `uses`: `Wiring.uses` for each node of `nodes.ir`, in that order, from `nodes.ir`, `irEdges`,
  `provides` and the exported components `connections` holds. A node `declared` holds no entry for is
  not narrowed, and without a `declared` section no node is. A connection to an exported component
  carries its name and reads the keys that one lists.
- `stamp`: for each node of the record's `stamp`, in its order, the record's snapshot with `after`
  computed by `Wiring.stamp` from `before`, over `irEdges`, with the edges `firing` names and the
  placeholders the snapshot gives. It needs `stamp` and `irEdges`.
- `outputs`: the verdict `Emission.outputsVerdict` gives, from `outputs.paths`, `outputs.beforeLink`
  and `outputs.universe`.

Exit status: 0 when every record was read, 1 when a line is not a record the reader accepts (the
refusal names the line and why, on standard error, and nothing is printed), 2 on a usage error: other
than one argument, or a file that cannot be read.

A JSON object's members are written in key order, as `Lean.Json` holds them; only the arrays carry
an author's order.
-/

open Lean (Json)

namespace AggregaModelExe

/-- An array of the given values. -/
def arr (l : List Json) : Json := Json.arr l.toArray

/-- An array of text. -/
def strs (l : List String) : Json := arr (l.map Json.str)

/-- A provides bag, or any map of text. -/
def bag (b : Bag) : Json := Order.encode Json.str b

/-- An inject mapping. -/
def mapping (m : Mapping) : Json := Order.encode bag m

/-- An inject pipe. -/
def pipe (p : Pipe) : Json :=
  Json.mkObj [("env", bag p.env), ("file", bag p.file), ("arg", bag p.arg),
    ("additional", mapping p.additional), ("all", bag p.all)]

/-- A verbose socket entry; the inject mapping is written where the entry holds one. -/
def verboseEntry (v : VerboseEntry) : Json :=
  Json.mkObj ([("target", .str v.target)] ++
    (v.inject.map fun m => [("inject", mapping m)]).getD [])

/-- A socket: a target list or alias-keyed entries. -/
def socket : Socket → Json
  | .compact ts => Json.mkObj [("compact", strs ts)]
  | .verbose es => Json.mkObj [("verbose", Order.encode verboseEntry es)]

/-- A dependency block. -/
def uses (u : Uses) : Json := Order.encode socket u

/-- One attachment's connection entries. -/
def featureUses (f : FU) : Json :=
  Json.mkObj [("type", .str f.type), ("instance", .str f.instance_), ("surface", .str f.surface),
    ("uses", uses f.uses)]

/-- One component flattening kept. -/
def flatNode (n : FlatNode) : Json :=
  Json.mkObj [("id", .str n.id), ("type", .str n.type), ("subsystemPath", .str n.subsystemPath),
    ("synthesizedSubsystem", .bool n.synthesizedSubsystem), ("source", .str n.source),
    ("sourceFile", .str n.sourceFile), ("scope", arr (n.scope.map featureUses))]

/-- The composition flattening returned. -/
def flattened (f : Flattened) : Json :=
  Json.mkObj [("nodes", arr (f.nodes.map flatNode)), ("pruned", strs f.pruned),
    ("declaring", Order.encode strs f.declaring), ("exports", bag f.exports),
    ("modules", bag f.modules)]

/-- What the build meets in flattening: `"clean"`, a halt by its short code, or the reason the
documents do not follow the walk. -/
def haltVerdict : Option Flatten.Halt → Json
  | none => .str "clean"
  | some (.unfollowed reason) => Json.mkObj [("unfollowed", .str reason)]
  | some h => Json.mkObj [("halt", .str (h.code.getD ""))]

/-- A Release entry for a connection. -/
def releaseEntry (e : ReleaseEntry) : Json :=
  Json.mkObj [("target", .str e.target), ("creates", .bool e.creates)]

/-- One component's connection entries. -/
def connectionNode (n : ConnectionNode) : Json :=
  Json.mkObj [("id", .str n.id), ("prefix", .str n.prefix_), ("component", uses n.component),
    ("attachments", arr (n.attachments.map featureUses)), ("scope", arr (n.scope.map featureUses)),
    ("boundary", arr (n.boundary.map featureUses)),
    ("release", Order.encode (Order.encode releaseEntry) n.release)]

/-- One component a Component exports; its key list is written where the Component writes one. -/
def exportedComponent (x : ExportedComponent) : Json :=
  Json.mkObj ((x.provides.map fun ks => [("provides", strs ks)]).getD [])

/-- Every connection entry the composition's edge pass reads. The exported components are written
where any component's Component exports one. -/
def connections (c : Connections) : Json :=
  Json.mkObj ([("nodes", arr (c.nodes.map connectionNode)), ("exports", bag c.exports),
    ("pruned", strs c.pruned)] ++
    (if c.exportedComponents.keys.isEmpty then []
     else [("exportedComponents", Order.encode (Order.encode exportedComponent)
      c.exportedComponents)]))

/-- A value tree: a mapping as `[key, tree]` pairs, a leaf as `{"leaf": value}`. -/
partial def tree : Tree → Json
  | .leaf v => Json.mkObj [("leaf", v)]
  | .mapping es => arr (es.map fun e => arr [.str e.1, tree e.2])

/-- Where a contribution came from: `"explicit"`, or the expansion with its side, key and source. -/
def contributionSource : ContributionSource → Json
  | .explicit => .str "explicit"
  | .expansion side key source =>
    Json.mkObj [("side", .str side), ("key", .str key), ("source", .str source)]

/-- One contribution the cascade received. -/
def contribution (c : Contribution) : Json :=
  Json.mkObj [("surface", .str c.surface), ("name", .str c.name), ("type", .str c.type),
    ("values", tree c.values), ("infra", tree c.infra), ("inject", mapping c.inject),
    ("source", contributionSource c.source),
    ("scope", arr [Lean.toJson c.scope.authority, Lean.toJson c.scope.reach])]

/-- A leaf's provenance, with the one it replaced where there is one. -/
partial def provenance (p : Provenance) : Json :=
  Json.mkObj ([("origin", .str p.origin), ("side", .str p.side),
    ("annotationKey", .str p.annotationKey), ("annotationSource", .str p.annotationSource)] ++
    (p.overridden.map fun o => [("overridden", provenance o)]).getD [])

/-- One attachment the cascade built. -/
def cascadeEntry (e : CascadeEntry) : Json :=
  Json.mkObj [("type", .str e.type), ("values", tree e.values), ("infra", tree e.infra),
    ("inject", mapping e.inject), ("valuesProvenance", Order.encode provenance e.valuesProvenance),
    ("infraProvenance", Order.encode provenance e.infraProvenance), ("origin", .str e.origin),
    ("annotationKey", .str e.annotationKey), ("annotationSource", .str e.annotationSource)]

/-- What the cascade did for one component. -/
def cascadeNode (n : CascadeNode) : Json :=
  Json.mkObj [("boundaryPath", .str n.boundaryPath),
    ("contributions", arr (n.contributions.map contribution)),
    ("attachments", Order.encode cascadeEntry n.attachments), ("order", strs n.order)]

/-- The member naming the exported component a connection reaches, where it reaches one. -/
def exportedMember (name : Option String) : List (String × Json) :=
  (name.map fun n => [("exportedComponent", .str n)]).getD []

/-- A connection edge; the exported component and the inject mapping are written where the edge holds
one. -/
def edge (e : Edge) : Json :=
  Json.mkObj ([("source", .str e.source), ("target", .str e.target),
    ("authoredTarget", .str e.authoredTarget), ("addressedTarget", .str e.addressedTarget),
    ("socket", .str e.socket), ("alias", .str e.alias), ("originFeature", .str e.originFeature),
    ("originFeatureInstance", .str e.originFeatureInstance),
    ("originSurface", .str e.originSurface), ("originRelease", .bool e.originRelease)] ++
    exportedMember e.exportedComponent ++
    (e.inject.map fun m => [("inject", mapping m)]).getD [])

/-- A composition edge as the graph carries it: the authored and addressed targets and the origin
surface are not kept, and the inject mapping is always present, empty where the edge wrote none. It
models the copy `BuildIRContext` makes of each of the composition's edges. The compiler may replace
`originFeature` by the Feature type its attachment resolves to, which an edge alone does not say, so
the field is carried as the composition wrote it. -/
def irGraphEdge (e : Edge) : Edge :=
  { e with authoredTarget := "", addressedTarget := "", originSurface := "",
           inject := some (e.inject.getD OMap.empty) }

/-- A node's pipes, each stage that was reached. -/
def nodePipes (n : NodePipes) : Json :=
  Json.mkObj ((n.self.map fun p => [("self", pipe p)]).getD [] ++
    (n.edges.map fun p => [("edges", pipe p)]).getD [] ++
    (n.attachments.map fun p => [("attachments", pipe p)]).getD [])

/-- A connection as a node's templates read it. -/
def usesEntry (u : UsesEntry) : Json :=
  Json.mkObj ([("target", .str u.target), ("socket", .str u.socket), ("provides", bag u.provides)] ++
    exportedMember u.exportedComponent)

/-- A placeholder's coordinates. -/
def linkKey (k : LinkKey) : Json := strs [k.source, k.target, k.socket, k.providesKey]

/-- A node's pipe around the stamp. -/
def stamp (s : Stamp) : Json :=
  Json.mkObj [("before", pipe s.before), ("after", pipe s.after),
    ("firing", arr (s.firing.map fun i => Lean.toJson i)),
    ("placeholders", arr (s.placeholders.map fun p => arr [linkKey p.1, .str p.2]))]

/-- Whatever placed an output file, by the coordinates its kind carries. -/
partial def producer : Producer → Json
  | .component name scope => Json.mkObj [("kind", "component"), ("name", name), ("scope", scope)]
  | .feature name scope => Json.mkObj [("kind", "feature"), ("name", name), ("scope", scope)]
  | .assembly p bs => Json.mkObj [("kind", "assembly"), ("provider", p), ("boundaries", strs bs)]
  | .boundaryFile cs => Json.mkObj [("kind", "boundary-file"), ("contributors", arr (cs.map producer))]

/-- The verdict on a record's output files. -/
def verdict (v : Emission.Verdict) : Json :=
  Json.mkObj [("unproduced", strs v.unproduced),
    ("foreign", arr (v.foreign.map fun f => arr [.str f.1, producer f.2])),
    ("linkChangedPaths", .bool v.linkChangedPaths)]

/-- The map from each node, in the order given, to what `f` computes for it. -/
def perNode {V : Type} (nodes : List String) (f : String → V) : OMap V :=
  nodes.foldl (fun m c => m.set c (f c)) OMap.empty

/-- The sections the record's inputs allow, each from the library. -/
def sections (r : Record) : List (String × Json) :=
  let provides : String → Option Bag := fun n => r.provides.bind (·.get? n)
  let declared : String → Option (List String) := fun n => r.declared.bind (·.get? n)
  let exported : String → OMap ExportedComponent := fun n =>
    (r.connections.bind (·.exportedComponents.get? n)).getD OMap.empty
  let augment : Nat → Option Bag := fun i => r.augment.bind fun l => (l.find? (·.1 == i)).map (·.2)
  let flat : Option (Except Flatten.Halt Flattened) := r.composition.map (Flatten.flatten ·.documents)
  let writers : OMap String := ((r.composition.bind fun c =>
    (Flatten.compose c.documents).toOption).map (·.exportWriters)).getD OMap.empty
  let composition : List (String × Json) :=
    match flat with
    | some (.ok f) => [("composition", flattened f)]
    | _ => []
  -- What the cascade computes: for each component in the composition's order, its cascade up to
  -- the first that halts, and the connections.
  let cascaded : Option (Flatten.Walked × Cascade.Inputs × List (String × Option CascadeNode)) := do
    let c ← r.composition
    let w ← (Flatten.compose c.documents).toOption
    let I ← Cascade.inputsOf r
    return (w, I, Cascade.ofComposition w I)
  let cascadeHalts : Bool :=
    match cascaded with
    | some (_, _, l) => l.any (·.2.isNone)
    | none => false
  let flatVerdict : List (String × Json) :=
    match r.composition with
    | some c =>
      match Flatten.verdict c.documents with
      | none => [("verdict", if cascadeHalts then Json.mkObj [("halt", "E0013")] else "clean")]
      | h => [("verdict", haltVerdict h)]
    | none => []
  let derived : List (String × Json) :=
    match cascaded with
    | some (w, I, l) =>
      [("connections", connections (Cascade.connections w I.release I.boundaryPath
          ((r.connections.map (·.exportedComponents)).getD OMap.empty))),
       ("cascade", Order.encode cascadeNode
          (l.takeWhile (·.2.isSome) |>.foldl
            (fun m e => match e.2 with | some n => m.set e.1 n | none => m) OMap.empty))]
    | none => []
  let nodes : List (String × Json) :=
    match r.composition, r.nodes.bind (·.authored) with
    | some c, _ =>
      match flat, Flatten.verdict c.documents with
      | some (.ok f), none => [("nodes", strs (f.nodes.map (·.id)))]
      | _, _ => []
    | none, some a => [("nodes", strs (Emission.nodesOf a))]
    | none, none => []
  let edges : List (String × Json) :=
    match r.connections with
    | some c =>
      if r.composition.isNone && c.exports.entries.any (fun e => e.2.toList.contains '.') then []
      else [("edges", arr ((Emission.edgeLoop { c with exportWriters := writers }).map edge))]
    | none => []
  let irEdges : List (String × Json) :=
    match r.topologyEdges with
    | some es => [("irEdges", arr (es.map (edge ∘ irGraphEdge)))]
    | none => []
  let pipes : List (String × Json) :=
    match r.nodes.bind (·.ir), r.irEdges, r.provides, r.selfInject, r.attachmentInject with
    | some ns, some es, some _, some own, some blocks =>
      [("pipes", Order.encode nodePipes (perNode ns fun c =>
        Wiring.nodePipes ((own.get? c).getD OMap.empty) ((blocks.get? c).getD [])
          provides augment es c))]
    | _, _, _, _, _ => []
  let uses : List (String × Json) :=
    match r.nodes.bind (·.ir), r.irEdges, r.provides with
    | some ns, some es, some _ =>
      [("uses", Order.encode (Order.encode usesEntry) (perNode ns fun c =>
        Wiring.uses provides declared exported ns es c))]
    | _, _, _ => []
  let stamped : List (String × Json) :=
    match r.stamp, r.irEdges with
    | some st, some es =>
      let after (c : String) (s : Stamp) : Pipe :=
        Wiring.stamp (fun k => ((s.placeholders.find? (·.1 == k)).map (·.2)).getD "")
          (fun _ i => s.firing.contains i) es c s.before
      [("stamp", Order.encode stamp (st.map fun c s => { s with after := after c s }))]
    | _, _ => []
  let outputs : List (String × Json) :=
    match r.outputs.bind Emission.outputsVerdict with
    | some v => [("outputs", verdict v)]
    | none => []
  composition ++ derived ++ flatVerdict ++ nodes ++ edges ++ irEdges ++ pipes ++ uses ++ stamped ++ outputs

/-- The answer to one record: its identity and its sections. -/
def answer (r : Record) : Json := Json.mkObj (("id", Json.str r.id) :: sections r)

/-- Reads every line of the records file, naming the first line that is not a record and why. -/
def readAll (lines : List String) : Except String (List Record) :=
  lines.zipIdx.mapM fun (line, i) =>
    (parseRecord line).mapError fun e => s!"line {i + 1}: {e}"

end AggregaModelExe

open AggregaModelExe in
/-- Prints the model's answer to each record of the file named by the one argument. -/
def main (args : List String) : IO UInt32 := do
  let usage := "usage: aggrega-model <records.jsonl>"
  match args with
  | [path] =>
    let lines ← try pure (some (← IO.FS.lines path)) catch _ => pure none
    match lines with
    | none =>
      IO.eprintln s!"aggrega-model: cannot read {path}\n{usage}"
      return 2
    | some lines =>
      match readAll lines.toList with
      | .error e =>
        IO.eprintln s!"aggrega-model: {path}: {e}"
        return 1
      | .ok rs =>
        for r in rs do
          IO.println (answer r).compress
        return 0
  | _ =>
    IO.eprintln usage
    return 2
