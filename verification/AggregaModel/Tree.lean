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

/-! ## Leaves, writes and defaults

A pillar of an attachment is a mapping, and the compiler reads and writes it leaf by leaf. A leaf is
a value that is not a mapping, or an empty mapping, which is a leaf of its own; it sits at the keys
leading to it from the top of the mapping, its segments. `flattenLeafSegments` lists the leaves in
the order the mapping holds them, and `flattenLeaves` spells each one's segments joined by `.`, as
the compiler keys a leaf's provenance. `setLeafAtSegments` writes one leaf, and `mergeDefaults`
fills the defaults a Feature's schema declares into what an author wrote.

Two leaves are `Related` where the segments of one begin the segments of the other: a write at one
replaces the other. A key holding a dot is one segment, so the leaf `{"a.b": v}` and the leaf
`{a: {b: v}}` are not related, though `flattenLeaves` spells both `a.b`. -/

namespace Tree

/-- The entries of a mapping, in order; a leaf holds none. -/
def entriesOf : Tree → List (String × Tree)
  | .mapping es => es
  | .leaf _ => []

/-- Whether a value is a leaf as the leaf walk reads one: a value that is not a mapping, or the
empty mapping. -/
def isLeafValue : Tree → Bool
  | .leaf _ => true
  | .mapping es => es.isEmpty

mutual

/-- The leaves of a mapping's entries, in the order it holds them, each with its segments. -/
def entriesLeaves : List (String × Tree) → List (List String × Tree)
  | [] => []
  | (k, v) :: rest => valueLeaves k v ++ entriesLeaves rest

/-- The leaves under the key `k` holding `v`: `v` itself where it is a leaf or the empty mapping,
else the leaves of the mapping `v`, behind `k`. -/
def valueLeaves (k : String) : Tree → List (List String × Tree)
  | .leaf j => [([k], .leaf j)]
  | .mapping [] => [([k], .mapping [])]
  | .mapping (e :: es) => (entriesLeaves (e :: es)).map (fun l => (k :: l.1, l.2))

end

/-- The leaves of a mapping with their segments, in the order the mapping holds them; a leaf at the
top holds none. It models `types.FlattenLeafSegments`. -/
def flattenLeafSegments (t : Tree) : List (List String × Tree) := entriesLeaves (entriesOf t)

/-- Segments joined by `.`, as a leaf's provenance is keyed: the empty key under a key `x` gives
`.x` behind it, and a key holding a dot spells the nested path it reads as. -/
def joinPath (segments : List String) : String := ".".intercalate segments

/-- The leaves of a mapping, each with its segments joined by `.`, in the order the mapping holds
them. It models `types.FlattenLeaves`, which is `types.FlattenLeafSegments` with the segments
joined. -/
def flattenLeaves (t : Tree) : List (String × Tree) :=
  (flattenLeafSegments t).map (fun l => (joinPath l.1, l.2))

/-- The entries a write descends into below a key: those of the mapping the key holds, and none
where it holds a leaf or nothing. -/
def childEntries : Option Tree → List (String × Tree)
  | some (.mapping es) => es
  | _ => []

/-- Writes `v` at the segments, one key per segment, into a mapping's entries. The last segment's
key takes `v` where it stands, or is appended. Each segment before it descends into the mapping its
key holds; a key missing there is appended holding a new mapping, and a key holding a leaf, a value
of any other kind or the empty mapping, has the leaf replaced by a mapping, where it stands. No
segment writes nothing. -/
def setAt : List String → Tree → List (String × Tree) → List (String × Tree)
  | [], _, es => es
  | [k], v, es => OMap.setEntries k v es
  | k :: k' :: rest, v, es =>
    OMap.setEntries k (.mapping (setAt (k' :: rest) v (childEntries (OMap.lookup k es)))) es

/-- Writes `v` at the segments into a mapping (`setAt`). It models `types.SetLeafAtSegments`. -/
def setLeafAtSegments (t : Tree) (segments : List String) (v : Tree) : Tree :=
  .mapping (setAt segments v (entriesOf t))

/-- Writes `v` at a path split on `.` into segments, so a key holding a dot cannot be written as
one key. It models `types.SetLeafAtPath`, which is `types.SetLeafAtSegments` over the split path. -/
def setLeafAtPath (t : Tree) (path : String) (v : Tree) : Tree :=
  setLeafAtSegments t (path.splitOn ".") v

mutual

/-- The author's entries with the defaults filled beneath each: where both hold a mapping at a key
and the author's is not empty, the defaults fill it; any other value the author wrote stays. -/
def mergeDefaultsEntries : List (String × Tree) → List (String × Tree) → List (String × Tree)
  | [], _ => []
  | (k, v) :: rest, ds => (k, mergeDefaultsValue v (OMap.lookup k ds)) :: mergeDefaultsEntries rest ds

/-- One value the author wrote, with the default declared at its key: a non-empty mapping takes the
defaults of a default mapping beneath it, and every other value stays as written. -/
def mergeDefaultsValue : Tree → Option Tree → Tree
  | .mapping (e :: es), some (.mapping dm) =>
    .mapping (mergeDefaultsEntries (e :: es) dm ++
      dm.filter (fun d => (OMap.lookup d.1 (e :: es)).isNone))
  | v, _ => v

end

/-- The defaults a Feature's schema declares filled into what an author wrote: the author's keys
in the author's order, each value filled as `mergeDefaultsValue` says, then each default key the
author omitted, in the defaults' order. An empty mapping the author wrote stays empty, and a value
the author wrote that is not a mapping wins. It models `compactform.MergeSchemaDefaults`, whose
defaults are the mappings `compactform.SchemaDefaults` builds. -/
def mergeDefaults (author defaults : Tree) : Tree :=
  .mapping (mergeDefaultsEntries (entriesOf author) (entriesOf defaults) ++
    (entriesOf defaults).filter (fun d => (OMap.lookup d.1 (entriesOf author)).isNone))

mutual

/-- Whether a mapping's entries hold each key once, and each value is well formed. -/
def WFEntries : List (String × Tree) → Prop
  | [] => True
  | (k, v) :: rest => k ∉ rest.map Prod.fst ∧ WFValue v ∧ WFEntries rest

/-- Whether a value is well formed: every mapping in it holds each key once. -/
def WFValue : Tree → Prop
  | .leaf _ => True
  | .mapping es => WFEntries es

end

/-- Whether a tree's mappings hold each key once, at every level, as every tree the record reader
accepts does and as an ordered map holds its keys. -/
def WellFormed (t : Tree) : Prop := WFEntries (entriesOf t)

/-- Two segment lists are related where one begins the other: a write at one replaces the leaf at
the other. -/
def Related (p q : List String) : Prop := p <+: q ∨ q <+: p

/-! ### Lemmas -/

theorem related_comm {p q : List String} : Related p q ↔ Related q p := Or.comm

theorem related_refl (p : List String) : Related p p := Or.inl (List.prefix_refl p)

theorem related_cons_cons {k k' : String} {p q : List String} :
    Related (k :: p) (k' :: q) ↔ k = k' ∧ Related p q := by
  unfold Related
  simp only [List.cons_prefix_cons]
  constructor
  · rintro (⟨h, h'⟩ | ⟨h, h'⟩)
    · exact ⟨h, Or.inl h'⟩
    · exact ⟨h.symm, Or.inr h'⟩
  · rintro ⟨h, h' | h'⟩
    · exact Or.inl ⟨h, h'⟩
    · exact Or.inr ⟨h.symm, h'⟩

theorem not_related_of_head_ne {k k' : String} {p q : List String} (h : k ≠ k') :
    ¬ Related (k :: p) (k' :: q) := fun hr => h (related_cons_cons.mp hr).1

private theorem lookup_mem {k : String} {v : Tree} :
    ∀ {es : List (String × Tree)}, OMap.lookup k es = some v → (k, v) ∈ es
  | [], h => by cases h
  | (k', v') :: rest, h => by
    unfold OMap.lookup at h
    split at h
    · next hk => cases h; subst hk; exact List.mem_cons_self
    · exact List.mem_cons_of_mem _ (lookup_mem h)

private theorem lookup_none {k : String} :
    ∀ {es : List (String × Tree)}, OMap.lookup k es = none → k ∉ es.map Prod.fst
  | [], _ => by simp
  | (k', v') :: rest, h => by
    unfold OMap.lookup at h
    split at h
    · cases h
    · next hk =>
      simp only [List.map_cons, List.mem_cons, not_or]
      exact ⟨fun e => hk e.symm, lookup_none h⟩

private theorem lookup_of_mem {k : String} {v : Tree} :
    ∀ {es : List (String × Tree)}, WFEntries es → (k, v) ∈ es → OMap.lookup k es = some v
  | [], _, h => by cases h
  | (k', v') :: rest, hw, h => by
    obtain ⟨hk, _, hr⟩ := hw
    unfold OMap.lookup
    rcases List.mem_cons.mp h with h | h
    · cases h; simp
    · have : k' ≠ k := fun e => hk (e ▸ List.mem_map_of_mem (f := Prod.fst) h)
      simp only [this, ↓reduceIte]
      exact lookup_of_mem hr h

private theorem mem_keys_setEntries {k x : String} {v : Tree} :
    ∀ {es : List (String × Tree)}, x ∈ (OMap.setEntries k v es).map Prod.fst →
      x = k ∨ x ∈ es.map Prod.fst
  | [], h => by simp [OMap.setEntries] at h; exact Or.inl h
  | (k', v') :: rest, h => by
    unfold OMap.setEntries at h
    split at h
    · next hk =>
      simp only [List.map_cons, List.mem_cons] at h ⊢
      rcases h with h | h
      · exact Or.inr (Or.inl h)
      · exact Or.inr (Or.inr h)
    · simp only [List.map_cons, List.mem_cons] at h ⊢
      rcases h with h | h
      · exact Or.inr (Or.inl h)
      · rcases mem_keys_setEntries h with h | h
        · exact Or.inl h
        · exact Or.inr (Or.inr h)

private theorem mem_setEntries {k : String} {v : Tree} {e : String × Tree} :
    ∀ {es : List (String × Tree)}, WFEntries es →
      (e ∈ OMap.setEntries k v es ↔ (e = (k, v)) ∨ (e ∈ es ∧ e.1 ≠ k))
  | [], _ => by simp [OMap.setEntries]
  | (k', v') :: rest, hw => by
    obtain ⟨hk, _, hr⟩ := hw
    unfold OMap.setEntries
    split
    · next he =>
      subst he
      constructor
      · intro h
        rcases List.mem_cons.mp h with h | h
        · exact Or.inl h
        · refine Or.inr ⟨List.mem_cons_of_mem _ h, fun e1 => hk ?_⟩
          rw [← e1]; exact List.mem_map_of_mem h
      · rintro (h | ⟨h, hne⟩)
        · exact h ▸ List.mem_cons_self
        · rcases List.mem_cons.mp h with h | h
          · exact absurd (by rw [h]) hne
          · exact List.mem_cons_of_mem _ h
    · next he =>
      rw [List.mem_cons, mem_setEntries hr, List.mem_cons]
      constructor
      · rintro (h | h | ⟨h, hne⟩)
        · exact Or.inr ⟨Or.inl h, by rw [h]; exact he⟩
        · exact Or.inl h
        · exact Or.inr ⟨Or.inr h, hne⟩
      · rintro (h | ⟨h | h, hne⟩)
        · exact Or.inr (Or.inl h)
        · exact Or.inl h
        · exact Or.inr (Or.inr ⟨h, hne⟩)

theorem wf_of_isLeafValue {v : Tree} (h : isLeafValue v = true) : WFValue v := by
  cases v with
  | leaf j => trivial
  | mapping es =>
    cases es with
    | nil => trivial
    | cons e es => simp [isLeafValue] at h

private theorem wf_setEntries {k : String} {v : Tree} (hv : WFValue v) :
    ∀ {es : List (String × Tree)}, WFEntries es → WFEntries (OMap.setEntries k v es)
  | [], _ => ⟨by simp, hv, trivial⟩
  | (k', v') :: rest, hw => by
    obtain ⟨hk, hv', hr⟩ := hw
    unfold OMap.setEntries
    split
    · exact ⟨hk, hv, hr⟩
    · next he =>
      refine ⟨fun hm => ?_, hv', wf_setEntries hv hr⟩
      rcases mem_keys_setEntries hm with h | h
      · exact he h
      · exact hk h

private theorem wf_childEntries {o : Option Tree} (h : ∀ t, o = some t → WFValue t) :
    WFEntries (childEntries o) := by
  match o, h with
  | some (.mapping es), h => exact h _ rfl
  | some (.leaf _), _ => trivial
  | none, _ => trivial

private theorem wf_lookup {k : String} {es : List (String × Tree)} (hw : WFEntries es) :
    ∀ t, OMap.lookup k es = some t → WFValue t := by
  intro t ht
  have hm := lookup_mem ht
  induction es with
  | nil => cases hm
  | cons e rest ih =>
    obtain ⟨k', v'⟩ := e
    obtain ⟨_, hv', hr⟩ := hw
    rcases List.mem_cons.mp hm with h | h
    · cases h; exact hv'
    · unfold OMap.lookup at ht
      split at ht
      · next he => cases ht; subst he; exact hv'
      · exact ih hr ht h

/-- A write keeps every mapping holding each key once. -/
theorem wf_setAt {v : Tree} (hv : WFValue v) :
    ∀ (q : List String) {es : List (String × Tree)}, WFEntries es → WFEntries (setAt q v es)
  | [], _, hw => hw
  | [_], _, hw => wf_setEntries hv hw
  | k :: k' :: rest, es, hw =>
    wf_setEntries (k := k) (v := .mapping (setAt (k' :: rest) v (childEntries (OMap.lookup k es))))
      (wf_setAt hv (k' :: rest) (wf_childEntries (wf_lookup hw))) hw

theorem setAt_ne_nil {v : Tree} :
    ∀ (q : List String) (es : List (String × Tree)), q ≠ [] → setAt q v es ≠ []
  | [], _, h => absurd rfl h
  | [k], es, _ => by
    unfold setAt
    cases es with
    | nil => simp [OMap.setEntries]
    | cons e rest => unfold OMap.setEntries; split <;> simp
  | k :: k' :: rest, es, _ => by
    unfold setAt
    cases es with
    | nil => simp [OMap.setEntries]
    | cons e rest => unfold OMap.setEntries; split <;> simp

theorem valueLeaves_of_isLeafValue {k : String} {v : Tree} (h : isLeafValue v = true) :
    valueLeaves k v = [([k], v)] := by
  cases v with
  | leaf j => rfl
  | mapping es =>
    cases es with
    | nil => rfl
    | cons e es => simp [isLeafValue] at h

theorem valueLeaves_mapping {k : String} {es : List (String × Tree)} (h : es ≠ []) :
    valueLeaves k (.mapping es) = (entriesLeaves es).map (fun l => (k :: l.1, l.2)) := by
  cases es with
  | nil => exact absurd rfl h
  | cons e es => rfl

theorem entriesLeaves_append (a b : List (String × Tree)) :
    entriesLeaves (a ++ b) = entriesLeaves a ++ entriesLeaves b := by
  induction a with
  | nil => rfl
  | cons e rest ih =>
    obtain ⟨k, v⟩ := e
    simp only [List.cons_append, entriesLeaves, ih, List.append_assoc]

theorem mem_entriesLeaves {l : List String × Tree} {es : List (String × Tree)} :
    l ∈ entriesLeaves es ↔ ∃ e ∈ es, l ∈ valueLeaves e.1 e.2 := by
  induction es with
  | nil => simp [entriesLeaves]
  | cons e rest ih =>
    obtain ⟨k, v⟩ := e
    simp only [entriesLeaves, List.mem_append, ih, List.mem_cons]
    constructor
    · rintro (h | ⟨e, he, h⟩)
      · exact ⟨(k, v), Or.inl rfl, h⟩
      · exact ⟨e, Or.inr he, h⟩
    · rintro ⟨e, he | he, h⟩
      · subst he; exact Or.inl h
      · exact Or.inr ⟨e, he, h⟩

mutual

/-- Every leaf under a key has that key as its first segment. -/
theorem head_of_mem_valueLeaves {k : String} {l : List String × Tree} :
    ∀ (v : Tree), l ∈ valueLeaves k v → ∃ r, l.1 = k :: r
  | .leaf j, h => by simp [valueLeaves] at h; subst h; exact ⟨[], rfl⟩
  | .mapping [], h => by simp [valueLeaves] at h; subst h; exact ⟨[], rfl⟩
  | .mapping (e :: es), h => by
    rw [valueLeaves, List.mem_map] at h
    obtain ⟨l', _, rfl⟩ := h
    exact ⟨l'.1, rfl⟩

/-- Every leaf is a value that is not a mapping, or the empty mapping. -/
theorem isLeafValue_of_mem_entriesLeaves :
    ∀ (es : List (String × Tree)) {l : List String × Tree}, l ∈ entriesLeaves es →
      isLeafValue l.2 = true
  | [], _, h => by cases h
  | (k, v) :: rest, _, h => by
    rw [entriesLeaves, List.mem_append] at h
    rcases h with h | h
    · exact isLeafValue_of_mem_valueLeaves v h
    · exact isLeafValue_of_mem_entriesLeaves rest h

theorem isLeafValue_of_mem_valueLeaves {k : String} :
    ∀ (v : Tree) {l : List String × Tree}, l ∈ valueLeaves k v → isLeafValue l.2 = true
  | .leaf j, _, h => by simp [valueLeaves] at h; subst h; rfl
  | .mapping [], _, h => by simp [valueLeaves] at h; subst h; rfl
  | .mapping (e :: es), _, h => by
    rw [valueLeaves, List.mem_map] at h
    obtain ⟨l', hl', rfl⟩ := h
    exact isLeafValue_of_mem_entriesLeaves (e :: es) (l := l') hl'

end

/-- No leaf sits at no segment. -/
theorem ne_nil_of_mem_entriesLeaves {l : List String × Tree} {es : List (String × Tree)}
    (h : l ∈ entriesLeaves es) : l.1 ≠ [] := by
  obtain ⟨e, _, he⟩ := mem_entriesLeaves.mp h
  obtain ⟨r, hr⟩ := head_of_mem_valueLeaves e.2 he
  rw [hr]; exact List.cons_ne_nil _ _

mutual

/-- No two leaves of a well-formed mapping are related: no leaf's segments begin another's, and no
segments are held twice. -/
theorem pairwise_entriesLeaves :
    ∀ (es : List (String × Tree)), WFEntries es →
      (entriesLeaves es).Pairwise (fun a b => ¬ Related a.1 b.1)
  | [], _ => List.Pairwise.nil
  | (k, v) :: rest, hw => by
    obtain ⟨hk, hv, hr⟩ := hw
    rw [entriesLeaves, List.pairwise_append]
    refine ⟨pairwise_valueLeaves k v hv, pairwise_entriesLeaves rest hr, ?_⟩
    intro a ha b hb
    obtain ⟨ra, hra⟩ := head_of_mem_valueLeaves v ha
    obtain ⟨e, he, hbe⟩ := mem_entriesLeaves.mp hb
    obtain ⟨rb, hrb⟩ := head_of_mem_valueLeaves e.2 hbe
    rw [hra, hrb]
    exact not_related_of_head_ne (fun h => hk (h ▸ List.mem_map_of_mem he))

theorem pairwise_valueLeaves :
    ∀ (k : String) (v : Tree), WFValue v →
      (valueLeaves k v).Pairwise (fun a b => ¬ Related a.1 b.1)
  | k, .leaf j, _ => List.pairwise_singleton _ _
  | k, .mapping [], _ => List.pairwise_singleton _ _
  | k, .mapping (e :: es), hw => by
    rw [valueLeaves, List.pairwise_map]
    exact (pairwise_entriesLeaves (e :: es) hw).imp
      (fun h hr => h (related_cons_cons.mp hr).2)

end

/-- In a list of leaves no two of which are related, two leaves at related segments are one. -/
theorem eq_of_related {L : List (List String × Tree)} (hL : L.Pairwise (fun a b => ¬ Related a.1 b.1))
    {a b : List String × Tree} (ha : a ∈ L) (hb : b ∈ L) (h : Related a.1 b.1) : a = b := by
  induction L with
  | nil => cases ha
  | cons x rest ih =>
    rw [List.pairwise_cons] at hL
    rw [List.mem_cons] at ha hb
    rcases ha with rfl | ha <;> rcases hb with rfl | hb
    · rfl
    · exact absurd h (hL.1 b hb)
    · exact absurd (related_comm.mp h) (hL.1 a ha)
    · exact ih hL.2 ha hb

/-- A write of a leaf value at non-empty segments into a well-formed mapping: the mapping then holds
the written leaf, and every leaf it held that is not related to the segments, and no other. -/
theorem mem_setAt {v : Tree} (hv : isLeafValue v = true) :
    ∀ (q : List String) {es : List (String × Tree)} {l : List String × Tree}, q ≠ [] →
      WFEntries es →
      (l ∈ entriesLeaves (setAt q v es) ↔ l = (q, v) ∨ (l ∈ entriesLeaves es ∧ ¬ Related l.1 q))
  | [], _, _, h, _ => absurd rfl h
  | [k], es, l, _, hw => by
    rw [setAt, mem_entriesLeaves]
    constructor
    · rintro ⟨e, he, hl⟩
      rcases (mem_setEntries hw).mp he with he | ⟨he, hne⟩
      · subst he
        rw [valueLeaves_of_isLeafValue hv, List.mem_singleton] at hl
        exact Or.inl hl
      · refine Or.inr ⟨mem_entriesLeaves.mpr ⟨e, he, hl⟩, ?_⟩
        obtain ⟨r, hr⟩ := head_of_mem_valueLeaves e.2 hl
        rw [hr]; exact not_related_of_head_ne hne
    · rintro (rfl | ⟨hl, hnr⟩)
      · exact ⟨(k, v), (mem_setEntries hw).mpr (Or.inl rfl), by
          rw [valueLeaves_of_isLeafValue hv]; exact List.mem_singleton_self _⟩
      · obtain ⟨e, he, hle⟩ := mem_entriesLeaves.mp hl
        obtain ⟨r, hr⟩ := head_of_mem_valueLeaves e.2 hle
        refine ⟨e, (mem_setEntries hw).mpr (Or.inr ⟨he, fun hk => hnr ?_⟩), hle⟩
        rw [hr, hk]
        exact Or.inr (List.cons_prefix_cons.mpr ⟨rfl, List.nil_prefix⟩)
  | k :: k' :: rest, es, l, _, hw => by
    have hc : WFEntries (childEntries (OMap.lookup k es)) := wf_childEntries (wf_lookup hw)
    have hne : setAt (k' :: rest) v (childEntries (OMap.lookup k es)) ≠ [] :=
      setAt_ne_nil _ _ (List.cons_ne_nil _ _)
    have ih := fun (l' : List String × Tree) =>
      mem_setAt hv (k' :: rest) (l := l') (List.cons_ne_nil _ _) hc
    rw [setAt, mem_entriesLeaves]
    -- the leaves the entries held under `k`
    have hunder : ∀ l', l' ∈ entriesLeaves es → (∃ r, l'.1 = k :: r) →
        (∃ r, l'.1 = k :: r ∧ (r, l'.2) ∈ entriesLeaves (childEntries (OMap.lookup k es))) ∨
          l'.1 = [k] := by
      intro l' hl' ⟨r, hr⟩
      obtain ⟨e, he, hle⟩ := mem_entriesLeaves.mp hl'
      obtain ⟨r', hr'⟩ := head_of_mem_valueLeaves e.2 hle
      have hek : e.1 = k := by rw [hr] at hr'; exact (List.cons.inj hr').1.symm
      obtain ⟨ek, ev⟩ := e
      simp only at hek hle
      subst hek
      rw [lookup_of_mem hw he]
      match ev, hle with
      | .leaf j, hle => simp [valueLeaves] at hle; subst hle; exact Or.inr rfl
      | .mapping [], hle => simp [valueLeaves] at hle; subst hle; exact Or.inr rfl
      | .mapping (x :: xs), hle =>
        rw [valueLeaves, List.mem_map] at hle
        obtain ⟨m, hm, rfl⟩ := hle
        exact Or.inl ⟨m.1, rfl, hm⟩
    have hover : ∀ r w, (r, w) ∈ entriesLeaves (childEntries (OMap.lookup k es)) →
        (k :: r, w) ∈ entriesLeaves es := by
      intro r w hm
      cases hlk : OMap.lookup k es with
      | none => rw [hlk] at hm; simp [childEntries, entriesLeaves] at hm
      | some t =>
        rw [hlk] at hm
        match t, hm with
        | .leaf _, hm => simp [childEntries, entriesLeaves] at hm
        | .mapping [], hm => simp [childEntries, entriesLeaves] at hm
        | .mapping (x :: xs), hm =>
          exact mem_entriesLeaves.mpr ⟨(k, .mapping (x :: xs)), lookup_mem hlk, by
            rw [valueLeaves, List.mem_map]; exact ⟨(r, w), hm, rfl⟩⟩
    constructor
    · rintro ⟨e, he, hl⟩
      rcases (mem_setEntries hw).mp he with he | ⟨he, hne'⟩
      · subst he
        rw [valueLeaves_mapping hne, List.mem_map] at hl
        obtain ⟨m, hm, rfl⟩ := hl
        rcases (ih m).mp hm with hm | ⟨hm, hnr⟩
        · subst hm; exact Or.inl rfl
        · refine Or.inr ⟨hover _ _ hm, fun hr => hnr ?_⟩
          exact (related_cons_cons.mp hr).2
      · refine Or.inr ⟨mem_entriesLeaves.mpr ⟨e, he, hl⟩, ?_⟩
        obtain ⟨r, hr⟩ := head_of_mem_valueLeaves e.2 hl
        rw [hr]; exact not_related_of_head_ne hne'
    · rintro (rfl | ⟨hl, hnr⟩)
      · refine ⟨_, (mem_setEntries hw).mpr (Or.inl rfl), ?_⟩
        rw [valueLeaves_mapping hne, List.mem_map]
        exact ⟨(k' :: rest, v), (ih _).mpr (Or.inl rfl), rfl⟩
      · obtain ⟨e, he, hle⟩ := mem_entriesLeaves.mp hl
        by_cases hek : e.1 = k
        · obtain ⟨r, hr⟩ := head_of_mem_valueLeaves e.2 hle
          rw [hek] at hr
          rcases hunder l hl ⟨r, hr⟩ with ⟨r', hr', hm⟩ | hk
          · refine ⟨_, (mem_setEntries hw).mpr (Or.inl rfl), ?_⟩
            rw [valueLeaves_mapping hne, List.mem_map]
            refine ⟨(r', l.2), (ih _).mpr (Or.inr ⟨hm, fun h => hnr ?_⟩), ?_⟩
            · rw [hr']; exact related_cons_cons.mpr ⟨rfl, h⟩
            · rw [← hr']
          · exact absurd (by rw [hk]; exact Or.inl (List.cons_prefix_cons.mpr ⟨rfl, List.nil_prefix⟩))
              hnr
        · exact ⟨e, (mem_setEntries hw).mpr (Or.inr ⟨he, hek⟩), hle⟩

/-- The leaves of a mapping's entries whose keys the author omitted are the defaults' own leaves, and
none is related to a leaf the author wrote. -/
private theorem mem_omitted {a ds : List (String × Tree)} {l : List String × Tree}
    (h : l ∈ entriesLeaves (ds.filter (fun d => (OMap.lookup d.1 a).isNone))) :
    l ∈ entriesLeaves ds ∧ ∀ s ∈ (entriesLeaves a).map Prod.fst, ¬ Related l.1 s := by
  obtain ⟨e, he, hl⟩ := mem_entriesLeaves.mp h
  obtain ⟨he, hn⟩ := List.mem_filter.mp he
  refine ⟨mem_entriesLeaves.mpr ⟨e, he, hl⟩, fun s hs => ?_⟩
  obtain ⟨m, hm, rfl⟩ := List.mem_map.mp hs
  obtain ⟨x, hx, hmx⟩ := mem_entriesLeaves.mp hm
  obtain ⟨r, hr⟩ := head_of_mem_valueLeaves e.2 hl
  obtain ⟨r', hr'⟩ := head_of_mem_valueLeaves x.2 hmx
  rw [hr, hr']
  refine not_related_of_head_ne (fun hk => ?_)
  have hnone : OMap.lookup e.1 a = none := by simpa using hn
  exact lookup_none hnone (hk ▸ List.mem_map_of_mem hx)

mutual

private theorem mem_mergeDefaultsEntries :
    ∀ (a ds : List (String × Tree)) {l : List String × Tree}, WFEntries a →
      l ∈ entriesLeaves (mergeDefaultsEntries a ds) →
      l ∈ entriesLeaves a ∨ (l ∈ entriesLeaves ds ∧ ∀ s ∈ (entriesLeaves a).map Prod.fst, ¬ Related l.1 s)
  | [], _, _, _, h => by simp [mergeDefaultsEntries, entriesLeaves] at h
  | (k, v) :: rest, ds, l, hw, h => by
    obtain ⟨hk, hv, hr⟩ := hw
    rw [mergeDefaultsEntries, entriesLeaves, List.mem_append] at h
    rcases h with h | h
    · rcases mem_mergeDefaultsValue k v (OMap.lookup k ds) hv h with h | ⟨dv, hd, hl, hnr⟩
      · exact Or.inl (by rw [entriesLeaves, List.mem_append]; exact Or.inl h)
      · refine Or.inr ⟨mem_entriesLeaves.mpr ⟨(k, dv), lookup_mem hd, hl⟩, fun s hs => ?_⟩
        rw [entriesLeaves, List.map_append, List.mem_append] at hs
        rcases hs with hs | hs
        · exact hnr s hs
        · obtain ⟨m, hm, rfl⟩ := List.mem_map.mp hs
          obtain ⟨x, hx, hmx⟩ := mem_entriesLeaves.mp hm
          obtain ⟨r, hrl⟩ := head_of_mem_valueLeaves dv hl
          obtain ⟨r', hr'⟩ := head_of_mem_valueLeaves x.2 hmx
          rw [hrl, hr']
          exact not_related_of_head_ne (fun e => hk (e ▸ List.mem_map_of_mem hx))
    · rcases mem_mergeDefaultsEntries rest ds hr h with h | ⟨hl, hnr⟩
      · exact Or.inl (by rw [entriesLeaves, List.mem_append]; exact Or.inr h)
      · refine Or.inr ⟨hl, fun s hs => ?_⟩
        rw [entriesLeaves, List.map_append, List.mem_append] at hs
        rcases hs with hs | hs
        · obtain ⟨m, hm, rfl⟩ := List.mem_map.mp hs
          obtain ⟨e, he, hle⟩ := mem_entriesLeaves.mp
            (show l ∈ entriesLeaves (mergeDefaultsEntries rest ds) from h)
          -- the leaf sits under a key of `rest`, which is not `k`
          have hkey : ∀ x ∈ mergeDefaultsEntries rest ds, x.1 ∈ rest.map Prod.fst := by
            intro x hx
            exact keys_mergeDefaultsEntries rest ds x hx
          obtain ⟨r, hrl⟩ := head_of_mem_valueLeaves e.2 hle
          obtain ⟨r', hr'⟩ := head_of_mem_valueLeaves v hm
          rw [hrl, hr']
          exact not_related_of_head_ne (fun e' => hk (e' ▸ hkey e he))
        · exact hnr s hs

private theorem mem_mergeDefaultsValue :
    ∀ (k : String) (v : Tree) (d : Option Tree) {l : List String × Tree}, WFValue v →
      l ∈ valueLeaves k (mergeDefaultsValue v d) →
      l ∈ valueLeaves k v ∨ ∃ dv, d = some dv ∧ l ∈ valueLeaves k dv ∧
        ∀ s ∈ (valueLeaves k v).map Prod.fst, ¬ Related l.1 s
  | k, .mapping (e :: es), some (.mapping dm), l, hw, h => by
    rw [mergeDefaultsValue, valueLeaves_mapping (by simp [mergeDefaultsEntries]), List.mem_map] at h
    obtain ⟨m, hm, rfl⟩ := h
    rw [entriesLeaves_append, List.mem_append] at hm
    have hdm : ∀ m, m ∈ entriesLeaves dm → (k :: m.1, m.2) ∈ valueLeaves k (.mapping dm) := by
      intro m hm
      have : dm ≠ [] := by rintro rfl; simp [entriesLeaves] at hm
      rw [valueLeaves_mapping this, List.mem_map]; exact ⟨m, hm, rfl⟩
    have hrel : ∀ (r : List String), (∀ s ∈ (entriesLeaves (e :: es)).map Prod.fst, ¬ Related r s) →
        ∀ s ∈ (valueLeaves k (.mapping (e :: es))).map Prod.fst, ¬ Related (k :: r) s := by
      intro r hr s hs
      rw [valueLeaves, List.map_map, List.mem_map] at hs
      obtain ⟨x, hx, rfl⟩ := hs
      intro h
      exact hr x.1 (List.mem_map_of_mem hx) (related_cons_cons.mp h).2
    rcases hm with hm | hm
    · rcases mem_mergeDefaultsEntries (e :: es) dm hw hm with hm | ⟨hm, hnr⟩
      · exact Or.inl (by rw [valueLeaves, List.mem_map]; exact ⟨m, hm, rfl⟩)
      · exact Or.inr ⟨_, rfl, hdm m hm, hrel m.1 hnr⟩
    · obtain ⟨hm, hnr⟩ := mem_omitted hm
      exact Or.inr ⟨_, rfl, hdm m hm, hrel m.1 hnr⟩
  | k, .mapping [], _, _, _, h => Or.inl (by simpa [mergeDefaultsValue] using h)
  | k, .leaf j, _, _, _, h => Or.inl (by simpa [mergeDefaultsValue] using h)
  | k, .mapping (e :: es), some (.leaf j), _, _, h => Or.inl (by simpa [mergeDefaultsValue] using h)
  | k, .mapping (e :: es), none, _, _, h => Or.inl (by simpa [mergeDefaultsValue] using h)

private theorem keys_mergeDefaultsEntries :
    ∀ (a ds : List (String × Tree)) (x : String × Tree), x ∈ mergeDefaultsEntries a ds →
      x.1 ∈ a.map Prod.fst
  | [], _, _, h => by simp [mergeDefaultsEntries] at h
  | (k, v) :: rest, ds, x, h => by
    rw [mergeDefaultsEntries, List.mem_cons] at h
    rcases h with h | h
    · subst h; exact List.mem_cons_self
    · exact List.mem_cons_of_mem _ (keys_mergeDefaultsEntries rest ds x h)

end

mutual

private theorem mergeDefaultsEntries_keeps :
    ∀ (a ds : List (String × Tree)) {l : List String × Tree}, l ∈ entriesLeaves a →
      l ∈ entriesLeaves (mergeDefaultsEntries a ds)
  | [], _, _, h => by cases h
  | (k, v) :: rest, ds, l, h => by
    rw [entriesLeaves, List.mem_append] at h
    rw [mergeDefaultsEntries, entriesLeaves, List.mem_append]
    rcases h with h | h
    · exact Or.inl (mergeDefaultsValue_keeps k v (OMap.lookup k ds) h)
    · exact Or.inr (mergeDefaultsEntries_keeps rest ds h)

private theorem mergeDefaultsValue_keeps :
    ∀ (k : String) (v : Tree) (d : Option Tree) {l : List String × Tree}, l ∈ valueLeaves k v →
      l ∈ valueLeaves k (mergeDefaultsValue v d)
  | k, .mapping (e :: es), some (.mapping dm), l, h => by
    rw [mergeDefaultsValue, valueLeaves_mapping (by simp [mergeDefaultsEntries]), List.mem_map]
    rw [valueLeaves, List.mem_map] at h
    obtain ⟨m, hm, rfl⟩ := h
    refine ⟨m, ?_, rfl⟩
    rw [entriesLeaves_append, List.mem_append]
    exact Or.inl (mergeDefaultsEntries_keeps (e :: es) dm hm)
  | k, .mapping [], _, _, h => by simpa [mergeDefaultsValue] using h
  | k, .leaf j, _, _, h => by simpa [mergeDefaultsValue] using h
  | k, .mapping (e :: es), some (.leaf j), _, h => by simpa [mergeDefaultsValue] using h
  | k, .mapping (e :: es), none, _, h => by simpa [mergeDefaultsValue] using h

end

/-- Filling defaults keeps every leaf the author wrote. -/
theorem mergeDefaults_keeps {author defaults : Tree} {l : List String × Tree}
    (h : l ∈ flattenLeafSegments author) : l ∈ flattenLeafSegments (mergeDefaults author defaults) := by
  unfold flattenLeafSegments mergeDefaults
  rw [entriesOf, entriesLeaves_append, List.mem_append]
  exact Or.inl (mergeDefaultsEntries_keeps _ _ h)

/-- Every leaf of a well-formed tree with defaults filled is a leaf the author wrote, or a leaf of
the defaults related to no leaf the author wrote. -/
theorem mem_mergeDefaults {author defaults : Tree} {l : List String × Tree}
    (hw : WellFormed author) (h : l ∈ flattenLeafSegments (mergeDefaults author defaults)) :
    l ∈ flattenLeafSegments author ∨
      (l ∈ flattenLeafSegments defaults ∧
        ∀ s ∈ (flattenLeafSegments author).map Prod.fst, ¬ Related l.1 s) := by
  unfold flattenLeafSegments mergeDefaults at *
  rw [entriesOf, entriesLeaves_append, List.mem_append] at h
  rcases h with h | h
  · exact mem_mergeDefaultsEntries _ _ hw h
  · exact Or.inr (mem_omitted h)

end Tree
