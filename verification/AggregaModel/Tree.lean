-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import Lean.Data.Json
import AggregaModel.OMap

/-!
# Value trees

A `Tree` is a value tree as a document holds it: a mapping from text keys to values, in the order
the document wrote them, where a value is itself a mapping or a leaf. A nested mapping stays nested;
it is not spelled as dotted paths. A leaf holds any other value as opaque JSON: a scalar, a list,
an object of another kind, or `null`. It models `diffcapture.Tree` and `diffcapture.TreeValue`.

The layout writes a mapping as an array of `[key, value]` pairs, so `[]` is the empty mapping, and a
leaf as `{"leaf": value}`. The reader refuses a key written twice in one mapping, naming it, and
a leaf object that holds anything beside its `leaf` member.

`Tree.ofJson` reads one tree. A `null` is the leaf's own value where a leaf holds it; the record
reader refuses a `null` everywhere else.
-/

open Lean (Json)

/-- A value tree: a mapping, each key with its value in the order written, or a leaf. The keys of
one mapping are distinct; `Tree.ofJson` refuses a mapping that writes one twice. -/
inductive Tree where
  /-- A leaf: any value other than a mapping, as JSON. -/
  | leaf (value : Json)
  /-- A mapping, in the order written; the empty mapping holds no entry. -/
  | mapping (entries : List (String × Tree))
  deriving Inhabited

namespace Tree

/-- The keys of a mapping, in order; a leaf holds none. -/
def keys : Tree → List String
  | .mapping es => es.map Prod.fst
  | .leaf _ => []

mutual

/-- Whether two trees are equal: mappings entry by entry in order, leaves as JSON. -/
def beq : Tree → Tree → Bool
  | .leaf a, .leaf b => a == b
  | .mapping a, .mapping b => beqEntries a b
  | _, _ => false

/-- Whether two entry lists are equal, key and tree one by one. -/
def beqEntries : List (String × Tree) → List (String × Tree) → Bool
  | [], [] => true
  | (k, a) :: as, (l, b) :: bs => k == l && beq a b && beqEntries as bs
  | _, _ => false

end

instance : BEq Tree := ⟨beq⟩

/-- Reads one tree. -/
partial def ofJson (j : Json) : Except String Tree :=
  match j with
  | .arr xs => do
    let entries ← xs.toList.mapM entry
    let _ ← OMap.ofPairs entries
    return .mapping entries
  | .obj kvs =>
    match kvs.toList with
    | [("leaf", v)] => return .leaf v
    | _ => throw "a leaf is an object holding its value under leaf and nothing else"
  | _ => throw "a tree value is a mapping, written as an array, or a leaf, written as an object"
where
  /-- One `[key, value]` entry of a mapping. -/
  entry (e : Json) : Except String (String × Tree) := do
    match (← e.getArr?).toList with
    | [k, v] =>
      let key ← (k.getStr?).mapError fun m => s!"key: {m}"
      let tree ← (ofJson v).mapError fun m => s!"{key.quote}: {m}"
      return (key, tree)
    | l => throw s!"an ordered entry holds {l.length} elements; it is written as [key, value]"

end Tree
