-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.Order
import AggregaModel.Theorems.Emission

/-!
# Identical input gives identical output

`build_enumeration_independent` states that the composition's graph does not depend on the order
any finite map the edge pass reads by key is enumerated in. `edge_order` states the order of the
composition's edges as one explicit concatenation. `resolve_perm_invariant` states that the file
kept at each path of a dispatch group, and the producers named there, do not depend on the order
the placements arrived in, where no two placements of one path, producer and format differ in
content. `encode_eq`, `encode_injective` and `read_encode` state that the pairs encoding of an
ordered map depends on its keys, their order and their values alone, tells two maps apart, and
reads back as the map it wrote.
-/

open Lean (Json)

namespace Order

open Emission (ComponentsOnce nodesOf edgeLoop normalizeUses compactEdge verboseEdge qualify
  configures releaseEdge retarget blockEdges)

/-! ## The graph build -/

/-- The edge pass reads the alias table only by key. -/
private theorem edgeLoop_congr {C₁ C₂ : Connections} (hn : C₁.nodes = C₂.nodes)
    (he : ∀ k, C₁.exports.get? k = C₂.exports.get? k) (hp : C₁.pruned = C₂.pruned)
    (hw : C₁.exportWriters = C₂.exportWriters)
    (hx : C₁.exportedComponents = C₂.exportedComponents) : edgeLoop C₁ = edgeLoop C₂ := by
  have hnode : Emission.isNode C₁ = Emission.isNode C₂ := by
    funext t
    simp only [Emission.isNode, hn]
  have hcomp : Emission.isComponent C₁ = Emission.isComponent C₂ := by
    funext t
    simp only [Emission.isComponent, hnode, hp]
  have hres : Emission.resolve C₁ = Emission.resolve C₂ := by
    funext t
    simp only [Emission.resolve, hnode, he]
  have hexp : Emission.exportsOf C₁ = Emission.exportsOf C₂ := by
    funext t
    simp only [Emission.exportsOf, hx]
  have howner : Emission.exportingOwner C₁ = Emission.exportingOwner C₂ := by
    funext m t
    simp only [Emission.exportingOwner, hcomp, hres]
  have hwriter : Emission.writer C₁ = Emission.writer C₂ := by
    funext m t
    simp only [Emission.writer, hnode, he, hw]
  have hscope : Emission.scope C₁ = Emission.scope C₂ := by
    funext e
    simp only [Emission.scope, hn]
  have htarget : Emission.resolveTarget C₁ = Emission.resolveTarget C₂ := by
    funext m t
    simp only [Emission.resolveTarget, howner, hwriter, hres, hnode, hexp]
  have haddressed : Emission.addressed C₁ = Emission.addressed C₂ := by
    funext m t
    unfold Emission.addressed
    rw [howner, hwriter, hres]
  have hr : retarget C₁ = retarget C₂ := by
    funext e
    simp only [retarget, hscope, htarget, haddressed]
  unfold edgeLoop
  rw [hn, hr]

private theorem edgeLoop_readThrough_perm {L₁ L₂ : Lookups} (h : L₁.Perm L₂) (C : Connections) :
    edgeLoop (readThrough L₁ C) = edgeLoop (readThrough L₂ C) := by
  apply edgeLoop_congr
  · show C.nodes.map (readNode L₁) = C.nodes.map (readNode L₂)
    congr 1
    funext n
    have ha : L₁.attachments.get? n.id = L₂.attachments.get? n.id :=
      OMap.lookup_perm h.attachments L₁.attachments.distinct
    have hp : L₁.placement.get? n.id = L₂.placement.get? n.id :=
      OMap.lookup_perm h.placement L₁.placement.distinct
    simp only [readNode, ha, hp]
  · exact fun k => OMap.lookup_perm h.exports L₁.exports.distinct
  · rfl
  · rfl
  · rfl

private theorem readNode_recorded {C : Connections} (h : (C.nodes.map (·.id)).Nodup)
    {n : ConnectionNode} (hn : n ∈ C.nodes) : readNode (recorded C h) n = n := by
  have ha : (recorded C h).attachments.get? n.id = some n.attachments :=
    OMap.get?_eq_some_iff.mpr (List.mem_map.mpr ⟨n, hn, rfl⟩)
  have hp : (recorded C h).placement.get? n.id =
      some { boundary := n.boundary, release := n.release } :=
    OMap.get?_eq_some_iff.mpr (List.mem_map.mpr ⟨n, hn, rfl⟩)
  simp only [readNode, ha, hp, Option.map_some, Option.getD_some]

private theorem readThrough_recorded {C : Connections} (h : (C.nodes.map (·.id)).Nodup) :
    readThrough (recorded C h) C = C := by
  have hn : C.nodes.map (readNode (recorded C h)) = C.nodes.map id :=
    List.map_congr_left (fun n hn => readNode_recorded h hn)
  rw [List.map_id] at hn
  show { nodes := C.nodes.map (readNode (recorded C h)), exports := C.exports,
         exportWriters := C.exportWriters, pruned := C.pruned,
         exportedComponents := C.exportedComponents } = C
  rw [hn]

/-- The composition's graph does not depend on the order in which any finite map the edge pass
reads by key is enumerated: lookups that enumerate the same maps, each in any order, give one graph,
and lookups that enumerate the record's own entries, in any order, give the model's nodes and edges,
`nodesOf` and `edgeLoop`. The edges read the maps of `Lookups` through `readThrough`; the node set
reads no map by key. -/
theorem build_enumeration_independent (A : List AuthoredNode) (C : Connections) :
    (∀ L₁ L₂ : Lookups, L₁.Perm L₂ → graph L₁ A C = graph L₂ A C) ∧
    ∀ (hC : ComponentsOnce C) (L : Lookups), L.Perm (recorded C hC.ids_distinct) →
      graph L A C = (nodesOf A, edgeLoop C) := by
  have hperm : ∀ L₁ L₂ : Lookups, L₁.Perm L₂ → graph L₁ A C = graph L₂ A C := fun L₁ L₂ h => by
    unfold graph
    rw [edgeLoop_readThrough_perm h C]
  refine ⟨hperm, fun hC L hL => ?_⟩
  rw [hperm L _ hL]
  unfold graph
  rw [readThrough_recorded]

/-! ## The order of the edges -/

/-- The Release's own entries that draw an edge draw, in order, the edges the Release creates. -/
private theorem releaseEntries_drawing (C : Connections) :
    ((Emission.releaseEntries C).filter (Emission.draws C)).map Emission.drawn =
      C.nodes.flatMap (fun (n : ConnectionNode) => n.release.entries.flatMap
        (fun (sa : String × OMap ReleaseEntry) =>
          (sa.2.entries.filter (fun (ae : String × ReleaseEntry) =>
              ae.2.creates && !configures (C.nodes.flatMap blockEdges) n.id sa.1 ae.1)).map
            (fun (ae : String × ReleaseEntry) => releaseEdge n.id sa.1 ae.1 ae.2))) := by
  have hany : ∀ (a : Emission.Entry), (Emission.blockEntries C).any (Emission.sameConnection a) =
      configures (C.nodes.flatMap blockEdges) a.block.source a.socket a.alias := by
    intro a
    rw [← Emission.blockEntries_map_drawn, configures, List.any_map]
    rfl
  generalize C.nodes.flatMap blockEdges = B at hany ⊢
  unfold Emission.releaseEntries Emission.releaseEntriesOf
  rw [List.filter_flatMap, List.map_flatMap]
  conv => rhs; rw [← List.zipIdx_map_fst 0 C.nodes, List.flatMap_map]
  congr 1
  funext nk
  rw [List.filter_flatMap, List.map_flatMap]
  congr 1
  funext sa
  rw [List.filter_map, List.map_map]
  conv => rhs; rw [← List.zipIdx_map_fst 0 sa.2.entries, List.filter_map, List.map_map]
  congr 1
  refine List.filter_congr (fun ak _ => ?_)
  simp only [Function.comp, Emission.draws, Emission.releaseBlock, Emission.Place.isRelease,
    ite_true, hany]

/-- The composition's edges in their order, as one concatenation: the components in the
composition's order, and for each its own dependency block, then its attachments' blocks, then the
blocks of the attachments its subsystems apply, then those of the attachments the Release's
boundaries apply, each attachment's in order; then the edges the Release creates, for each
component in the composition's order, socket by socket and alias by alias in author order, where an
entry creates one and no authored block draws its connection; every edge through the
retarget. Within a block, `normalizeUses` takes the sockets in author order and each socket's
entries in author order. -/
theorem edge_order {C : Connections} (hC : ComponentsOnce C) :
    edgeLoop C =
      (C.nodes.flatMap (fun (n : ConnectionNode) =>
          (normalizeUses n.component n.id "" "").map (qualify n.prefix_) ++
          n.attachments.flatMap (fun (fu : FU) =>
            (normalizeUses fu.uses n.id fu.type fu.instance_).map
              (fun (e : Edge) => { qualify n.prefix_ e with originSurface := fu.surface })) ++
          n.scope.flatMap (fun (fu : FU) =>
            (normalizeUses fu.uses n.id fu.type fu.instance_).map
              (fun (e : Edge) => { qualify n.prefix_ e with originSurface := fu.surface })) ++
          n.boundary.flatMap (fun (fu : FU) =>
            (normalizeUses fu.uses n.id fu.type fu.instance_).map
              (fun (e : Edge) => { e with originSurface := fu.surface }))) ++
        C.nodes.flatMap (fun (n : ConnectionNode) => n.release.entries.flatMap
          (fun (sa : String × OMap ReleaseEntry) =>
            (sa.2.entries.filter (fun (ae : String × ReleaseEntry) =>
                ae.2.creates && !configures (C.nodes.flatMap blockEdges) n.id sa.1 ae.1)).map
              (fun (ae : String × ReleaseEntry) => releaseEdge n.id sa.1 ae.1 ae.2)))).map
        (retarget C) ∧
    ∀ (uses : Uses) (source feature instance_ : String),
      normalizeUses uses source feature instance_ = uses.entries.flatMap
        (fun (se : String × Socket) => match se.2 with
          | .compact targets => targets.map (compactEdge source se.1 feature instance_)
          | .verbose entries => entries.entries.map (fun (ae : String × VerboseEntry) =>
              verboseEdge source se.1 feature instance_ ae.1 ae.2)) := by
  refine ⟨?_, fun _ _ _ _ => rfl⟩
  have hd : Emission.drawing C =
      Emission.blockEntries C ++ (Emission.releaseEntries C).filter (Emission.draws C) := by
    unfold Emission.drawing Emission.authoredEntries
    rw [List.filter_append, List.filter_eq_self.mpr (fun a ha => by
      simp [Emission.draws, Emission.isRelease_of_mem_blockEntries ha])]
  have hm : ∀ l : List Emission.Entry, l.map (fun a => retarget C (Emission.drawn a)) =
      (l.map Emission.drawn).map (retarget C) := fun l => by rw [List.map_map]; rfl
  rw [Emission.edgeLoop_eq hC, hd, hm, List.map_append, Emission.blockEntries_map_drawn,
    releaseEntries_drawing]
  rfl

/-! ## The assembled output -/

private theorem sortsBefore_asymm {x y : String × String} (h : sortsBefore x y = true) :
    sortsBefore y x = false := by
  unfold sortsBefore at h ⊢
  by_cases hp : x.1 = y.1
  · rw [ite_eq_left hp] at h
    rw [ite_eq_left hp.symm]
    simp only [decide_eq_true_eq] at h
    simpa using Std.not_gt_of_lt h
  · rw [ite_eq_right hp] at h
    rw [ite_eq_right (Ne.symm hp)]
    simp only [decide_eq_true_eq] at h
    simpa using Std.not_gt_of_lt h

/-- Two producer-and-format pairs neither of which sorts before the other are one pair. -/
private theorem eq_of_not_before {x y : String × String} (h₁ : sortsBefore x y = false)
    (h₂ : sortsBefore y x = false) : x = y := by
  obtain ⟨px, fx⟩ := x
  obtain ⟨py, fy⟩ := y
  unfold sortsBefore at h₁ h₂
  dsimp only at h₁ h₂
  by_cases hp : px = py
  · subst hp
    rw [ite_eq_left rfl, decide_eq_false_iff_not] at h₁ h₂
    rw [Std.eq_of_not_lt_of_not_gt h₁ h₂]
  · rw [ite_eq_right hp, decide_eq_false_iff_not] at h₁
    rw [ite_eq_right (Ne.symm hp), decide_eq_false_iff_not] at h₂
    exact absurd (Std.eq_of_not_lt_of_not_gt h₁ h₂) hp

/-- Not sorting before is transitive. -/
private theorem not_before_trans {x y z : String × String} (h₁ : sortsBefore y x = false)
    (h₂ : sortsBefore z y = false) : sortsBefore z x = false := by
  obtain ⟨pa, fa⟩ := x
  obtain ⟨pb, fb⟩ := y
  obtain ⟨pc, fc⟩ := z
  unfold sortsBefore at h₁ h₂ ⊢
  dsimp only at h₁ h₂ ⊢
  by_cases hba : pb = pa
  · subst hba
    by_cases hcb : pc = pb
    · subst hcb
      rw [ite_eq_left rfl, decide_eq_false_iff_not, Std.not_lt] at h₁ h₂ ⊢
      exact Std.le_trans h₁ h₂
    · rw [ite_eq_left rfl] at h₁
      rw [ite_eq_right hcb] at h₂ ⊢
      exact h₂
  · by_cases hcb : pc = pb
    · subst hcb
      rw [ite_eq_right hba] at h₁ ⊢
      exact h₁
    · rw [ite_eq_right hba, decide_eq_false_iff_not] at h₁
      rw [ite_eq_right hcb, decide_eq_false_iff_not] at h₂
      by_cases hca : pc = pa
      · subst hca
        exact absurd (Std.eq_of_not_lt_of_not_gt h₁ h₂) hba
      · rw [ite_eq_right hca, decide_eq_false_iff_not, Std.not_lt]
        rw [Std.not_lt] at h₁ h₂
        exact Std.le_trans h₁ h₂

/-- The placements at a path are sorted: none sorts before one ahead of it. -/
private theorem ordered_sorted (ps : List Placement) (path : String) :
    ((ordered ps path).map Placement.sortKey).Pairwise (fun x y => sortsBefore y x = false) := by
  refine List.pairwise_map.mpr ((List.pairwise_mergeSort ?_ ?_ _).imp (fun h => ?_))
  · intro a b c h₁ h₂
    simp only [Bool.not_eq_eq_eq_not, Bool.not_true] at h₁ h₂ ⊢
    exact not_before_trans h₁ h₂
  · intro a b
    cases h : sortsBefore b.sortKey a.sortKey
    · simp
    · simp [sortsBefore_asymm h]
  · simpa using h

/-- Two orderings of one set of placements sort each path's placements to one sequence of
producer and format pairs. -/
private theorem ordered_keys {ps qs : List Placement} (hp : ps.Perm qs) (path : String) :
    (ordered ps path).map Placement.sortKey = (ordered qs path).map Placement.sortKey :=
  List.Perm.eq_of_pairwise (fun _ _ _ _ h₁ h₂ => eq_of_not_before h₂ h₁) (ordered_sorted ps path)
    (ordered_sorted qs path)
    ((((List.mergeSort_perm _ _).trans (hp.filter _)).trans (List.mergeSort_perm _ _).symm).map _)

private theorem mem_ordered {ps : List Placement} {path : String} {a : Placement}
    (h : a ∈ ordered ps path) : a ∈ ps ∧ a.path = path := by
  have h' := List.mem_filter.mp (List.mem_mergeSort.mp h)
  exact ⟨h'.1, by simpa using h'.2⟩

/-- The file kept at each path of a dispatch group and the producers named at each path do not
depend on the order the placements arrived in, where no two placements share a path, a producer and
a format and differ in content. Where two do, the stable sort keeps them in arrival order and the
first is kept, so the proviso is needed. -/
theorem resolve_perm_invariant {ps qs : List Placement} (hp : ps.Perm qs)
    (hc : ContentsAgree ps) : resolve ps = resolve qs := by
  unfold resolve
  refine Prod.ext (funext fun path => ?_) (funext fun path => ?_)
  all_goals
    dsimp only
    have hk := ordered_keys hp path
    have hmem : ∀ a, a ∈ ordered ps path → a ∈ ps ∧ a.path = path := fun a => mem_ordered
    have hmem' : ∀ b, b ∈ ordered qs path → b ∈ qs ∧ b.path = path := fun b => mem_ordered
    revert hk hmem hmem'
    cases ordered ps path <;> cases ordered qs path <;> intro hk hmem hmem'
  · rfl
  · cases hk
  · cases hk
  · rename_i a ra b rb
    simp only [List.map_cons, List.cons.injEq, Placement.sortKey, Prod.mk.injEq] at hk
    obtain ⟨⟨hprod, hfmt⟩, -⟩ := hk
    obtain ⟨ha, hap⟩ := hmem a List.mem_cons_self
    obtain ⟨hb, hbp⟩ := hmem' b List.mem_cons_self
    simp only [List.head?_cons, Option.map_some, Placement.file, Option.some.injEq, File.mk.injEq]
    exact ⟨hfmt, hc a ha b (hp.mem_iff.mpr hb) (hap.trans hbp.symm) hprod hfmt⟩
  · rfl
  · cases hk
  · cases hk
  · rename_i a ra b rb
    have hprod := congrArg (List.map Prod.fst) hk
    simp only [List.map_map, Function.comp_def, Placement.sortKey] at hprod
    dsimp only
    rw [hprod]

/-! ## The pairs encoding -/

/-- The encoding of an ordered map depends on its keys, their order and the value at each key
alone: two maps with the same keys in the same order and the same value at every key encode
alike. -/
theorem encode_eq {V : Type} (value : V → Json) {m₁ m₂ : OMap V} (hkeys : m₁.keys = m₂.keys)
    (hget : ∀ k, m₁.get? k = m₂.get? k) : encode value m₁ = encode value m₂ := by
  rw [OMap.ext hkeys hget]

/-- The encoding tells two maps apart where the values' encoding does: two maps that encode alike
are equal, their keys' order included. -/
theorem encode_injective {V : Type} {value : V → Json} (hv : Function.Injective value) :
    Function.Injective (encode value) := by
  intro m₁ m₂ h
  apply OMap.eq_of_entries
  have harr := congrArg Array.toList (Lean.Json.arr.inj h)
  simp only at harr
  refine (List.map_inj_right (fun x y hxy => ?_)).mp harr
  have hl := congrArg Array.toList (Lean.Json.arr.inj hxy)
  simp only [List.cons.injEq] at hl
  obtain ⟨hk, hval, -⟩ := hl
  obtain ⟨k₁, v₁⟩ := x
  obtain ⟨k₂, v₂⟩ := y
  simp only at hk hval
  rw [Lean.Json.str.inj hk, hv hval]

private theorem mapM_pair {V : Type} {value : V → Json} {read : Json → Except String V}
    (hread : ∀ v, read (value v) = .ok v) :
    ∀ l : List (String × V),
      (l.map (fun e => Json.arr #[Json.str e.1, value e.2])).mapM
        (RecordReader.pair RecordReader.str read) = .ok l
  | [] => rfl
  | (k, v) :: rest => by
    simp only [List.map_cons, List.mapM_cons, mapM_pair hread rest]
    simp [RecordReader.pair, RecordReader.at_, RecordReader.str, Lean.Json.getArr?,
      Lean.Json.getStr?, hread, Except.mapError]
    rfl

/-- The record reader reads an encoded map back as the map, its keys' order included, where it
reads each encoded value back as the value. -/
theorem read_encode {V : Type} {value : V → Json} {read : Json → Except String V}
    (hread : ∀ v, read (value v) = .ok v) (m : OMap V) :
    RecordReader.omap read (encode value m) = .ok m := by
  show ((m.entries.map (fun e => Json.arr #[Json.str e.1, value e.2])).mapM
    (RecordReader.pair RecordReader.str read) >>= OMap.ofPairs) = .ok m
  rw [mapM_pair hread m.entries]
  exact OMap.ofPairs_entries m

end Order
