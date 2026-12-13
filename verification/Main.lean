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

A line of output is `{"id", "nodes"?, "edges"?, "irEdges"?, "pipes"?, "uses"?, "stamp"?,
"outputs"?}`, and a section is printed exactly when the record holds the inputs it needs:

- `nodes`: the identities `Emission.nodesOf` keeps, from `nodes.authored`.
- `edges`: `Emission.edgeLoop`, from `connections`.
- `irEdges`: the graph's edges as `irGraphEdge` writes them from the composition's, from
  `topologyEdges`.
- `pipes`: `Wiring.nodePipes` for each node of `nodes.ir`, in that order, from `nodes.ir`, `irEdges`
  (the edges the pipes read, in graph order), `provides`, `selfInject` and `attachmentInject`. A node
  `selfInject` or `attachmentInject` holds no entry for has no block. The `augment` section, where
  the record holds one, adds the bags it names; without it nothing is added.
- `uses`: `Wiring.uses` for each node of `nodes.ir`, in that order, from `nodes.ir`, `irEdges` and
  `provides`. A node `declared` holds no entry for is not narrowed, and without a `declared` section
  no node is.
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

/-- A connection edge; the inject mapping is written where the edge holds one. -/
def edge (e : Edge) : Json :=
  Json.mkObj ([("source", .str e.source), ("target", .str e.target),
    ("authoredTarget", .str e.authoredTarget), ("addressedTarget", .str e.addressedTarget),
    ("socket", .str e.socket), ("alias", .str e.alias), ("originFeature", .str e.originFeature),
    ("originFeatureInstance", .str e.originFeatureInstance),
    ("originSurface", .str e.originSurface), ("originRelease", .bool e.originRelease)] ++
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
  Json.mkObj [("target", .str u.target), ("socket", .str u.socket), ("provides", bag u.provides)]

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
  let augment : Nat → Option Bag := fun i => r.augment.bind fun l => (l.find? (·.1 == i)).map (·.2)
  let nodes : List (String × Json) :=
    match r.nodes.bind (·.authored) with
    | some a => [("nodes", strs (Emission.nodesOf a))]
    | none => []
  let edges : List (String × Json) :=
    match r.connections with
    | some c => [("edges", arr ((Emission.edgeLoop c).map edge))]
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
        Wiring.uses provides declared ns es c))]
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
  nodes ++ edges ++ irEdges ++ pipes ++ uses ++ stamped ++ outputs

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
