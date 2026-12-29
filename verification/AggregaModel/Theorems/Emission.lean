-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.Emission
import AggregaModel.Theorems.Cascade

/-!
# Nothing is emitted that was not declared

`nodes_exactly_authored` states that the composition's nodes are the component instances whose
`active` kept them. `edges_bijection` states that the composition's edges and the authored
connection entries that draw an edge correspond one to one through `origin`, each edge carrying its
entry's component, socket and alias and the target the entry wrote, resolved as `resolveTarget`
resolves it. `release_never_retargets` states that a Release entry for a connection an authored block
already draws creates no edge of its own and leaves that edge's target as its author wrote it.
`edgeLoop_eq` states the edges as the edges of the entries that draw one, in order.

`resolveTarget_exported_iff` states when a target reaches an exported component, and which:
exactly where its name, looked up through the alias table, is no component, and its last dot parts a
name that stands for a component of the composition from one that component's Component exports.
`resolveTarget_exported` states that the component and the exported name a target reaches are ones
the composition and the Component hold, and that the name the component was looked up by lies inside
the module whose document wrote it, `resolveTarget_unreached` that every other target is left as
the alias table gives it, and `resolveTarget_no_exports` that where no component's Component exports
anything, every target is. `edgeLoop_no_exports` states the same of the edges, and
`addressed_of_component` that the target an edge records as addressed is the one it was written
with, wherever that is a component or an alias of one, and `addressed_of_direct_exported` that a
target written directly, no alias, which reaches an exported component addresses what precedes its
last dot.

`resolveTarget_inside` states that a name written in a module's document reaches nothing outside the
module, and `edges_inside` the same of the edges: a module's own name is never read as a component
beside it. Both ask that what a module's aliases publish lies inside the module (`ExportsInside`),
which `Flatten.exports_inside` proves of the connections the documents flatten to where no module's
export alias holds a dot.

`attachments_declared` states that every attachment the cascade (`Cascade.ofNode`) leaves a node
with comes from a declared contribution of its name, an attachment one of the node's tiers declares
in the documents, the expansion of an annotation only where the side table holds its key, that every
contribution reaches an attachment, that the attachment's Feature type is one such a contribution
writes, and that its origin tells truthfully which kinds of contribution it holds. `outputs_produced` states that the verdict on a
build's output files is clean exactly where every path has a producer and every producer is one the
declarations admit; `verdict_unproduced` and `verdict_foreign` state what each of the verdict's
lists holds. `link_keeps_paths` states that the link pass changes contents and keeps the path set.

The module doc of `AggregaModel.Emission` lists precisely which entries draw no edge, and which
condition refuses each kind where a build refuses it.
-/

namespace Emission

/-! ## What a target reaches -/

section Targets

private theorem dropWhile_ne {d : Char} :
    ∀ {l : List Char} {x : Char} {rest : List Char}, l.dropWhile (· != d) = x :: rest →
      l = l.takeWhile (· != d) ++ d :: rest
  | [], _, _, h => by simp at h
  | a :: l, x, rest, h => by
    by_cases ha : a = d
    · subst ha
      simp only [List.dropWhile_cons, bne_self_eq_false, Bool.false_eq_true, ite_false,
        List.cons.injEq] at h
      simp [h.2]
    · have hb : (a != d) = true := by simpa using ha
      simp only [List.dropWhile_cons, hb, ite_true] at h
      simp only [List.takeWhile_cons, hb, ite_true, List.cons_append]
      exact congrArg (a :: ·) (dropWhile_ne h)

private theorem not_mem_takeWhile_ne {d : Char} :
    ∀ (l : List Char), d ∉ l.takeWhile (· != d)
  | [] => by simp
  | a :: l => by
    by_cases ha : a = d
    · simp [ha]
    · have hb : (a != d) = true := by simpa using ha
      simp only [List.takeWhile_cons, hb, ite_true, List.mem_cons, not_or]
      exact ⟨Ne.symm ha, not_mem_takeWhile_ne l⟩

private theorem split_ne {d : Char} {rest : List Char} :
    ∀ {l : List Char}, d ∉ l →
      (l ++ d :: rest).takeWhile (· != d) = l ∧ (l ++ d :: rest).dropWhile (· != d) = d :: rest
  | [], _ => by simp
  | a :: l, h => by
    simp only [List.mem_cons, not_or] at h
    have hb : (a != d) = true := by simpa using Ne.symm h.1
    obtain ⟨h1, h2⟩ := split_ne (rest := rest) h.2
    simp [hb, h1, h2]

/-- A name is cut at its last dot and nowhere else: what `cut` gives, joined by a dot, is the name,
and the second piece holds no dot. -/
theorem cut_eq_some_iff {t first name : String} :
    cut t = some (first, name) ↔ t = first ++ "." ++ name ∧ '.' ∉ name.toList := by
  have hjoin : t = first ++ "." ++ name ↔ t.toList = first.toList ++ '.' :: name.toList := by
    rw [← String.toList_inj]
    simp
  rw [hjoin]
  unfold cut
  constructor
  · intro h
    split at h
    · cases h
    · next x before hd =>
      simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl⟩ := h
      have hl := congrArg List.reverse (dropWhile_ne hd)
      simp only [List.reverse_reverse, List.reverse_append, List.reverse_cons,
        List.append_assoc, List.singleton_append] at hl
      refine ⟨by simpa using hl, ?_⟩
      simpa using not_mem_takeWhile_ne t.toList.reverse
  · rintro ⟨h, hn⟩
    have hr : t.toList.reverse = name.toList.reverse ++ '.' :: first.toList.reverse := by
      rw [h]
      simp
    obtain ⟨h1, h2⟩ := split_ne (rest := first.toList.reverse)
      (show '.' ∉ name.toList.reverse by simpa using hn)
    rw [hr, h2, h1]
    simp

private theorem isComponent_of_isNode {C : Connections} {n : String} (h : isNode C n = true) :
    isComponent C n = true := by
  simp [isComponent, h]

/-- The component `exportingOwner` finds, where the composition holds it, is what the name before the
last dot stands for. -/
private theorem exportingOwner_node_iff {C : Connections} {m t n x : String}
    (hn : isNode C n = true) :
    exportingOwner C m t = some (n, x) ↔
      isComponent C t = false ∧
        ∃ first, cut t = some (first, x) ∧ inside m first = true ∧ resolve C first = n := by
  unfold exportingOwner
  cases ht : isComponent C t with
  | true => simp
  | false =>
    simp only [Bool.false_eq_true, ite_false, true_and]
    cases hc : cut t with
    | none => simp
    | some p =>
      obtain ⟨first, name⟩ := p
      simp only [Option.ite_none_right_eq_some, Option.map_eq_some_iff, Prod.mk.injEq,
        Option.some.injEq]
      constructor
      · rintro ⟨hm, owner, hf, rfl, rfl⟩
        refine ⟨first, ⟨rfl, rfl⟩, hm, ?_⟩
        rw [List.find?_cons] at hf
        split at hf
        · exact Option.some.inj hf
        · have : first = owner := by
            rw [List.find?_cons] at hf
            split at hf
            · exact Option.some.inj hf
            · simp at hf
          subst this
          simp [resolve, hn]
      · rintro ⟨f, ⟨rfl, rfl⟩, hm, hr⟩
        refine ⟨hm, n, ?_, rfl, rfl⟩
        rw [List.find?_cons, hr, isComponent_of_isNode hn]

/-- A target written in the document of the module `m` reaches the exported component `x` of `n`
exactly where the alias table takes its name to no component, held or removed, and to a name that,
cut at its last dot, is `x` after a name standing for `n`, a component of the composition whose
Component exports `x`, and lying inside the module whose document wrote it. The whole name is
therefore looked up first, as a component and as an alias, and only what is left is cut, as its
document wrote it. -/
theorem resolveTarget_exported_iff {C : Connections} {m t n x : String} :
    resolveTarget C m t = (n, some x) ↔
      isComponent C (resolve C t) = false ∧
        (∃ first, resolve C t = first ++ "." ++ x ∧ '.' ∉ x.toList ∧
          inside (writer C m t) first = true ∧ resolve C first = n) ∧
        isNode C n = true ∧ x ∈ exportsOf C n := by
  constructor
  · intro h
    unfold resolveTarget at h
    split at h
    · next owner name ho =>
      split at h
      · next hx =>
        simp only [Prod.mk.injEq, Option.some.injEq] at h
        obtain ⟨rfl, rfl⟩ := h
        simp only [Bool.and_eq_true, List.contains_iff_mem] at hx
        obtain ⟨hc, first, hcut, hm, hr⟩ := (exportingOwner_node_iff hx.1).mp ho
        obtain ⟨h1, h2⟩ := cut_eq_some_iff.mp hcut
        exact ⟨hc, ⟨first, h1, h2, hm, hr⟩, hx⟩
      · simp at h
    · simp at h
  · rintro ⟨hc, ⟨first, h1, h2, hm, hr⟩, hn, hx⟩
    have ho := (exportingOwner_node_iff (t := resolve C t) (x := x) hn).mpr
      ⟨hc, first, cut_eq_some_iff.mpr ⟨h1, h2⟩, hm, hr⟩
    unfold resolveTarget
    rw [ho]
    simp [hn, hx]

/-- A target resolved to an exported component names one that exists: the component is one the
composition holds, and its Component exports the name. The name the component is looked up by, as a
component or as an alias of one, lies inside the module whose document wrote it. -/
theorem resolveTarget_exported {C : Connections} {m t n x : String}
    (h : resolveTarget C m t = (n, some x)) : isNode C n = true ∧ x ∈ exportsOf C n ∧
      ∃ first, inside (writer C m t) first = true ∧ resolve C first = n := by
  obtain ⟨_, ⟨first, _, _, hm, hr⟩, hn, hx⟩ := resolveTarget_exported_iff.mp h
  exact ⟨hn, hx, first, hm, hr⟩

/-- A target that reaches no exported component is left as the alias table gives it. -/
theorem resolveTarget_unreached {C : Connections} {m t : String}
    (h : (resolveTarget C m t).2 = none) : resolveTarget C m t = (resolve C t, none) := by
  unfold resolveTarget at h ⊢
  split
  · next ho =>
    simp only [ho] at h
    split
    · next hx =>
      rw [ite_eq_left hx] at h
      cases h
    · rfl
  · rfl

/-- Where no component of the composition exports anything, every target resolves as it does
through the alias table alone, to a whole component or to the name as it stands, whichever module's
document wrote it. -/
theorem resolveTarget_no_exports {C : Connections}
    (hx : ∀ n, isNode C n = true → exportsOf C n = []) (m t : String) :
    resolveTarget C m t = (resolve C t, none) := by
  apply resolveTarget_unreached
  cases h : (resolveTarget C m t).2 with
  | none => rfl
  | some x =>
    obtain ⟨hn, hm, _⟩ := resolveTarget_exported (n := (resolveTarget C m t).1) (Prod.ext rfl h)
    rw [hx _ hn] at hm
    cases hm

/-- The target an edge records as addressed is the one it was looked up by, wherever the alias table
takes that to a component. -/
theorem addressed_of_component {C : Connections} {m t : String}
    (h : isComponent C (resolve C t) = true) : addressed C m t = t := by
  unfold addressed exportingOwner
  simp [h]

/-- A target that is no export alias and reaches the exported component `x` addresses what precedes
its last dot, `x` being what follows it. -/
theorem addressed_of_direct_exported {C : Connections} {m t n x : String}
    (ha : C.exports.get? t = none) (hx : x ≠ "") (h : resolveTarget C m t = (n, some x)) :
    ∃ first, t = first ++ "." ++ x ∧ addressed C m t = first := by
  have hr : resolve C t = t := by simp [resolve, ha]
  have hw : writer C m t = m := by simp [writer, ha]
  obtain ⟨hc, ⟨first, h1, h2, hm, hres⟩, hn, _⟩ := resolveTarget_exported_iff.mp h
  rw [hr] at hc h1
  rw [hw] at hm
  have hcut : cut t = some (first, x) := cut_eq_some_iff.mpr ⟨h1, h2⟩
  have ho : exportingOwner C m t = some (n, x) :=
    (exportingOwner_node_iff hn).mpr ⟨hc, first, hcut, hm, hres⟩
  refine ⟨first, h1, ?_⟩
  unfold addressed
  rw [hr, hw, ho]
  simp [hx, hcut]

/-! ### Inside a module -/

/-- A name lies inside a module exactly where it is some name behind the module's prefix. -/
theorem inside_iff {m n : String} : inside m n = true ↔ ∃ rest, n = qualified m rest := by
  unfold inside qualified
  by_cases hm : m = ""
  · simp [hm]
  · simp only [hm, decide_false, Bool.false_or, ite_false, List.isPrefixOf_iff_prefix]
    constructor
    · rintro ⟨r, hr⟩
      refine ⟨String.ofList r, ?_⟩
      rw [← String.toList_inj, String.toList_append, ← hr]
      simp
    · rintro ⟨r, rfl⟩
      exact ⟨r.toList, by simp⟩

/-- Every name lies inside the root's module. -/
theorem inside_root (n : String) : inside "" n = true := by
  simp [inside]

/-- What lies inside a module that lies inside another lies inside that one. -/
theorem inside_trans {m w n : String} (h : inside m w = true) (h' : inside w n = true) :
    inside m n = true := by
  by_cases hm : m = ""
  · rw [hm]
    exact inside_root n
  · obtain ⟨r, rfl⟩ := inside_iff.mp h
    obtain ⟨s, rfl⟩ := inside_iff.mp h'
    refine inside_iff.mpr ⟨r ++ "." ++ s, ?_⟩
    have hne : qualified m r ≠ "" := by
      unfold qualified
      simp only [hm, ite_false]
      intro he
      have := congrArg String.toList he
      simp at this
    rw [qualified, ite_eq_right hne]
    simp only [qualified, hm, ite_false, String.append_assoc]

/-- A name whose last piece holds no dot and which lies inside a module other than the root's is the
module's own name with that piece behind it, or a name inside the module with it behind. -/
theorem inside_of_join {m first x : String} (hm : m ≠ "") (hx : '.' ∉ x.toList)
    (h : inside m (first ++ "." ++ x) = true) : m = first ∨ inside m first = true := by
  obtain ⟨r, hr⟩ := inside_iff.mp h
  simp only [qualified, hm, ite_false] at hr
  have hl : first.toList ++ '.' :: x.toList = m.toList ++ '.' :: r.toList := by
    have := congrArg String.toList hr
    simpa using this
  rcases List.append_eq_append_iff.mp hl with ⟨l, h1, h2⟩ | ⟨l, h1, h2⟩
  · cases l with
    | nil => exact Or.inl (String.toList_inj.mp (by simpa using h1))
    | cons c l =>
      simp only [List.cons_append, List.cons.injEq] at h2
      exact absurd (h2.2 ▸ by simp) hx
  · cases l with
    | nil => exact Or.inl (String.toList_inj.mp (by simpa using h1.symm))
    | cons c l =>
      simp only [List.cons_append, List.cons.injEq] at h2
      refine Or.inr (inside_iff.mpr ⟨String.ofList l, ?_⟩)
      simp only [qualified, hm, ite_false]
      rw [← String.toList_inj, h1, ← h2.1]
      simp

/-- What a module publishes lies inside it. -/
structure ExportsInside (C : Connections) : Prop where
  /-- Every module an export alias lies inside holds the name the alias publishes too. -/
  value_inside : ∀ a v, C.exports.get? a = some v → ∀ m, inside m a = true → inside m v = true
  /-- Every module an export alias lies inside is the one that wrote the name the alias comes to
  stand for, or holds it. `Flatten.exports_inside` proves both of the connections the documents
  flatten to, where no module's export alias holds a dot. No rule of the compiler asks that: an alias
  `a.b` a module exports is, in the composition, also the name `b` of the module `a` inside it, and
  takes that module's connections to `b` where the exporting module says. -/
  writer_inside : ∀ a, (C.exports.get? a).isSome = true → ∀ m, inside m a = true →
    m = (C.exportWriters.get? a).getD "" ∨ inside m ((C.exportWriters.get? a).getD "") = true

private theorem resolve_inside {C : Connections} (hC : ExportsInside C) {m t : String}
    (h : inside m t = true) : inside m (resolve C t) = true := by
  unfold resolve
  split
  · exact h
  · cases hg : C.exports.get? t with
    | none => exact h
    | some v => exact hC.value_inside t v hg m h

/-- A name written in a module's document reaches nothing outside the module: whatever it resolves
to, a component, one with the exported component beside it or the name as it stands, lies inside the
module. In particular a module's own name is never read as a component beside the module. -/
theorem resolveTarget_inside {C : Connections} (hC : ExportsInside C) {m t : String}
    (h : inside m t = true) : inside m (resolveTarget C m t).1 = true := by
  cases hx : (resolveTarget C m t).2 with
  | none =>
    rw [resolveTarget_unreached hx]
    exact resolve_inside hC h
  | some x =>
    obtain ⟨_, _, first, hf, hr⟩ :=
      resolveTarget_exported (n := (resolveTarget C m t).1) (Prod.ext rfl hx)
    rw [← hr]
    apply resolve_inside hC
    have hw : m = writer C m t ∨ inside m (writer C m t) = true := by
      unfold writer
      split
      · exact Or.inl rfl
      · split
        · next ha => exact hC.writer_inside t ha m h
        · exact Or.inl rfl
    rcases hw with hw | hw
    · rw [hw]
      exact hf
    · exact inside_trans hw hf

end Targets

/-! ## Nodes -/

/-- The composition's nodes are exactly the authored instances whose `active` kept them. -/
theorem nodes_exactly_authored (A : List AuthoredNode) (x : String) :
    x ∈ nodesOf A ↔ ({ id := x, active := true } : AuthoredNode) ∈ A := by
  unfold nodesOf
  rw [List.mem_map]
  constructor
  · rintro ⟨⟨i, a⟩, h, rfl⟩
    have ha := (List.mem_filter.mp h).2
    simp only at ha
    subst ha
    exact (List.mem_filter.mp h).1
  · intro h
    exact ⟨_, List.mem_filter.mpr ⟨h, rfl⟩, rfl⟩

/-! ## Supporting lemmas on lists -/

section Lists

variable {α β γ δ : Type}

private theorem nodup_of_map {f : α → β} {l : List α} (h : (l.map f).Nodup) : l.Nodup :=
  (List.pairwise_map.mp h).imp (fun hne e => hne (congrArg f e))

private theorem nodup_map_of_injective {f : α → β} {l : List α} (hf : ∀ a b, f a = f b → a = b)
    (h : l.Nodup) : (l.map f).Nodup :=
  List.pairwise_map.mpr (h.imp (fun hne e => hne (hf _ _ e)))

/-- A list built by `flatMap` has no duplicate where each part has none and every element of a part
carries, under `proj`, the key `κ` of the element the part comes from, the keys being distinct. -/
private theorem nodup_flatMap_keyed {l : List α} {f : α → List γ} (κ : α → β) (proj : γ → β)
    (hl : (l.map κ).Nodup) (hf : ∀ x ∈ l, (f x).Nodup) (hp : ∀ x, ∀ y ∈ f x, proj y = κ x) :
    (l.flatMap f).Nodup :=
  List.pairwise_flatMap.mpr ⟨hf, (List.pairwise_map.mp hl).imp
    (fun hne a ha b hb e => hne (by rw [← hp _ a ha, ← hp _ b hb, e]))⟩

private theorem nodup_zipIdx_map {l : List α} {k : Nat} {g : α × Nat → γ} (slot : γ → Nat)
    (hs : ∀ p, slot (g p) = p.2) : ((l.zipIdx k).map g).Nodup := by
  apply nodup_of_map (f := slot)
  rw [List.map_map]
  have : slot ∘ g = Prod.snd := funext hs
  rw [this, List.zipIdx_map_snd]
  exact List.nodup_range'

private theorem map_zipIdx_eq {l : List α} {k : Nat} {g : α × Nat → γ} {H : α → γ}
    (h : ∀ p, g p = H p.1) : (l.zipIdx k).map g = l.map H := by
  have hg : g = fun p => H p.1 := funext h
  rw [hg]
  conv => rhs; rw [← List.zipIdx_map_fst k l]
  rw [List.map_map]
  rfl

private theorem flatMap_zipIdx_eq {l : List α} {k : Nat} {g : α × Nat → List γ} {H : α → List γ}
    (h : ∀ p, g p = H p.1) : (l.zipIdx k).flatMap g = l.flatMap H := by
  have hg : g = fun p => H p.1 := funext h
  rw [hg]
  conv => rhs; rw [← List.zipIdx_map_fst k l]
  rw [List.flatMap_map]

private theorem foldl_zipIdx_eq {l : List α} {k : Nat} {g : δ → α × Nat → δ} {H : δ → α → δ}
    (h : ∀ acc p, g acc p = H acc p.1) (init : δ) : (l.zipIdx k).foldl g init = l.foldl H init := by
  have hg : g = fun acc p => H acc p.1 := funext fun acc => funext fun p => h acc p
  rw [hg]
  conv => rhs; rw [← List.zipIdx_map_fst k l]
  rw [List.foldl_map]

end Lists

/-! ## The authored blocks' entries draw the authored blocks' edges -/

/-- An edge `normalizeUses` drew, as the edge pass leaves it for block `b`: its target as the block
names nodes, stamped with the block's surface. -/
private def finish (b : Block) (e : Edge) : Edge :=
  { e with target := b.address e.target, originSurface := b.surface }

private theorem mem_normalizeUses {uses : Uses} {s f i : String} {e : Edge}
    (h : e ∈ normalizeUses uses s f i) : e.originSurface = "" := by
  unfold normalizeUses at h
  obtain ⟨⟨socket, sv⟩, _, he⟩ := List.mem_flatMap.mp h
  cases sv with
  | compact ts =>
    obtain ⟨t, _, rfl⟩ := List.mem_map.mp he
    rfl
  | verbose es =>
    obtain ⟨ae, _, rfl⟩ := List.mem_map.mp he
    rfl

private theorem usesEntries_map_drawn (b : Block) (uses : Uses) (hb : b.place.isRelease = false) :
    (usesEntries b uses).map drawn =
      (normalizeUses uses b.source b.feature b.instance_).map (finish b) := by
  unfold usesEntries normalizeUses
  rw [List.map_flatMap, List.map_flatMap]
  congr 1
  funext se
  obtain ⟨socket, sv⟩ := se
  cases sv with
  | compact ts =>
    simp only [socketEntries, socketEdges, List.map_map]
    exact map_zipIdx_eq (fun p => by simp [drawn, finish, compactEdge, address, hb])
  | verbose es =>
    simp only [socketEntries, socketEdges, List.map_map]
    exact map_zipIdx_eq (fun p => by simp [drawn, finish, verboseEdge, address, hb])

private theorem componentEntries_map_drawn (n : ConnectionNode) (ni : Nat) :
    (componentEntries n ni).map drawn = blockEdges n := by
  unfold componentEntries blockEdges
  simp only [List.map_append, List.map_flatMap]
  congr 1
  congr 1
  congr 1
  · rw [usesEntries_map_drawn _ _ rfl]
    apply List.map_congr_left
    intro e he
    have hs := mem_normalizeUses he
    cases e
    simp only at hs
    subst hs
    rfl
  · exact flatMap_zipIdx_eq (fun p => by rw [usesEntries_map_drawn _ _ rfl]; rfl)
  · exact flatMap_zipIdx_eq (fun p => by rw [usesEntries_map_drawn _ _ rfl]; rfl)
  · exact flatMap_zipIdx_eq (fun p => by rw [usesEntries_map_drawn _ _ rfl]; rfl)

/-- The authored blocks' entries draw, in order, the edges the authored blocks draw. -/
theorem blockEntries_map_drawn (C : Connections) :
    (blockEntries C).map drawn = C.nodes.flatMap blockEdges := by
  unfold blockEntries
  rw [List.map_flatMap]
  exact flatMap_zipIdx_eq (fun p => componentEntries_map_drawn p.1 p.2)

/-! ## The Release pass over the Release's entries -/

/-- One Release entry over the edges drawn so far, read from the entry. -/
private def entryStep (acc : List Edge) (a : Entry) : List Edge :=
  if configures acc a.block.source a.socket a.alias then acc
  else if a.creates then acc ++ [drawn a] else acc

private theorem releasePass_eq (C : Connections) (pre : List Edge) :
    releasePass C.nodes pre = (releaseEntries C).foldl entryStep pre := by
  unfold releasePass releaseEntries
  rw [List.foldl_flatMap]
  symm
  apply foldl_zipIdx_eq
  intro acc p
  unfold releaseEntriesOf releaseNode
  rw [List.foldl_flatMap]
  congr 1
  funext acc' sa
  rw [List.foldl_map]
  apply foldl_zipIdx_eq
  intro _ _
  rfl

/-- The component, socket and alias of the connection an entry is for. -/
private def key (a : Entry) : String × String × String := (a.block.source, a.socket, a.alias)

/-- Whether a Release entry creates an edge over the edges `pre`: it creates one, and no edge of
`pre` is for its connection. -/
private def createsOver (pre : List Edge) (a : Entry) : Bool :=
  a.creates && !configures pre a.block.source a.socket a.alias

private theorem configures_eq_false {X : List Edge} {a : Entry}
    (h : ∀ e ∈ X, (e.source, e.socket, e.alias) ≠ key a) :
    configures X a.block.source a.socket a.alias = false := by
  unfold configures
  rw [List.any_eq_false]
  intro e he hc
  apply h e he
  simp only [Bool.and_eq_true, beq_iff_eq] at hc
  obtain ⟨⟨h1, h2⟩, h3⟩ := hc
  simp [key, h1, h2, h3]

/-- Over the edges `pre` and the edges `X` created so far, where no entry still to run is for the
connection of an edge of `X`, each entry still to run creates its edge exactly where it creates one
and no edge of `pre` is for its connection. -/
private theorem foldl_entryStep (pre : List Edge) :
    ∀ (L : List Entry) (X : List Edge), (L.map key).Nodup →
      (∀ e ∈ X, ∀ a ∈ L, (e.source, e.socket, e.alias) ≠ key a) →
      L.foldl entryStep (pre ++ X) = pre ++ X ++ (L.filter (createsOver pre)).map drawn
  | [], X, _, _ => by simp
  | a :: rest, X, hnd, hX => by
    simp only [List.map_cons, List.nodup_cons] at hnd
    have hXa : configures X a.block.source a.socket a.alias = false :=
      configures_eq_false (fun e he => hX e he a List.mem_cons_self)
    have hXrest : ∀ e ∈ X, ∀ b ∈ rest, (e.source, e.socket, e.alias) ≠ key b :=
      fun e he b hb => hX e he b (List.mem_cons_of_mem _ hb)
    have happ : configures (pre ++ X) a.block.source a.socket a.alias =
        configures pre a.block.source a.socket a.alias := by
      unfold configures at hXa ⊢
      rw [List.any_append, hXa, Bool.or_false]
    rw [List.foldl_cons]
    cases hp : configures pre a.block.source a.socket a.alias with
    | true =>
      have hstep : entryStep (pre ++ X) a = pre ++ X := by
        unfold entryStep
        rw [happ, hp]
        rfl
      rw [hstep, foldl_entryStep pre rest X hnd.2 hXrest]
      simp [createsOver, hp]
    | false =>
      cases hc : a.creates with
      | true =>
        have hstep : entryStep (pre ++ X) a = pre ++ (X ++ [drawn a]) := by
          unfold entryStep
          rw [happ, hp, hc]
          simp
        have hX' : ∀ e ∈ X ++ [drawn a], ∀ b ∈ rest, (e.source, e.socket, e.alias) ≠ key b := by
          intro e he b hb
          rcases List.mem_append.mp he with he | he
          · exact hXrest e he b hb
          · rw [List.mem_singleton] at he
            subst he
            intro hk
            exact hnd.1 (List.mem_map.mpr ⟨b, hb, hk.symm⟩)
        rw [hstep, foldl_entryStep pre rest (X ++ [drawn a]) hnd.2 hX']
        simp [createsOver, hp, hc]
      | false =>
        have hstep : entryStep (pre ++ X) a = pre ++ X := by
          unfold entryStep
          rw [happ, hp, hc]
          rfl
        rw [hstep, foldl_entryStep pre rest X hnd.2 hXrest]
        simp [createsOver, hp, hc]

/-! ## Where the entries are written -/

private theorem mem_socketEntries {b : Block} {s : String} {sv : Socket} {a : Entry}
    (h : a ∈ socketEntries b s sv) : a.block = b ∧ a.socket = s := by
  cases sv with
  | compact ts =>
    obtain ⟨p, _, rfl⟩ := List.mem_map.mp h
    exact ⟨rfl, rfl⟩
  | verbose es =>
    obtain ⟨p, _, rfl⟩ := List.mem_map.mp h
    exact ⟨rfl, rfl⟩

private theorem mem_usesEntries {b : Block} {u : Uses} {a : Entry} (h : a ∈ usesEntries b u) :
    a.block = b := by
  obtain ⟨se, _, ha⟩ := List.mem_flatMap.mp h
  exact (mem_socketEntries ha).1

/-- The four kinds of block a component's own entries are written in, and the Release's, in the
edge pass's order. -/
private def Place.rank : Place → Nat
  | .component => 0
  | .attachment _ => 1
  | .scope _ => 2
  | .boundary _ => 3
  | .release => 4

private theorem mem_parts {n : ConnectionNode} {ni : Nat} {a : Entry} :
    (a ∈ usesEntries (ownBlock n ni) n.component → a.block.node = ni ∧ a.block.place.rank = 0) ∧
    (a ∈ n.attachments.zipIdx.flatMap
        (fun fj => usesEntries (featureBlock n ni (.attachment fj.2) fj.1) fj.1.uses) →
      a.block.node = ni ∧ a.block.place.rank = 1) ∧
    (a ∈ n.scope.zipIdx.flatMap
        (fun fj => usesEntries (featureBlock n ni (.scope fj.2) fj.1) fj.1.uses) →
      a.block.node = ni ∧ a.block.place.rank = 2) ∧
    (a ∈ n.boundary.zipIdx.flatMap
        (fun fj => usesEntries (featureBlock n ni (.boundary fj.2) fj.1) fj.1.uses) →
      a.block.node = ni ∧ a.block.place.rank = 3) := by
  refine ⟨fun h => ?_, fun h => ?_, fun h => ?_, fun h => ?_⟩
  · rw [mem_usesEntries h]
    exact ⟨rfl, rfl⟩
  all_goals
    obtain ⟨fj, _, ha⟩ := List.mem_flatMap.mp h
    rw [mem_usesEntries ha]
    exact ⟨rfl, rfl⟩

private theorem mem_componentEntries {n : ConnectionNode} {ni : Nat} {a : Entry}
    (h : a ∈ componentEntries n ni) : a.block.node = ni ∧ a.block.place.rank < 4 := by
  unfold componentEntries at h
  simp only [List.mem_append] at h
  rcases h with ((h | h) | h) | h
  · have := mem_parts.1 h; omega
  · have := mem_parts.2.1 h; omega
  · have := mem_parts.2.2.1 h; omega
  · have := mem_parts.2.2.2 h; omega

private theorem mem_releaseEntriesOf {n : ConnectionNode} {ni : Nat} {a : Entry}
    (h : a ∈ releaseEntriesOf n ni) : a.block = releaseBlock n ni := by
  obtain ⟨sa, _, ha⟩ := List.mem_flatMap.mp h
  obtain ⟨p, _, rfl⟩ := List.mem_map.mp ha
  rfl

private theorem isRelease_of_rank {p : Place} (h : p.rank < 4) : p.isRelease = false := by
  cases p <;> first | rfl | (simp [Place.rank] at h)

/-- An entry of an authored block is not one of the Release's own entries. -/
theorem isRelease_of_mem_blockEntries {C : Connections} {a : Entry}
    (h : a ∈ blockEntries C) : a.block.place.isRelease = false := by
  obtain ⟨nk, _, ha⟩ := List.mem_flatMap.mp h
  exact isRelease_of_rank (mem_componentEntries ha).2

private theorem isRelease_of_mem_releaseEntries {C : Connections} {a : Entry}
    (h : a ∈ releaseEntries C) : a.block.place.isRelease = true := by
  obtain ⟨nk, _, ha⟩ := List.mem_flatMap.mp h
  rw [mem_releaseEntriesOf ha]
  rfl

/-! ## No entry is listed twice -/

private theorem socketEntries_nodup (b : Block) (s : String) (sv : Socket) :
    (socketEntries b s sv).Nodup := by
  cases sv with
  | compact ts => exact nodup_zipIdx_map Entry.slot (fun _ => rfl)
  | verbose es => exact nodup_zipIdx_map Entry.slot (fun _ => rfl)

private theorem usesEntries_nodup (b : Block) (u : Uses) : (usesEntries b u).Nodup :=
  nodup_flatMap_keyed Prod.fst Entry.socket u.distinct
    (fun se _ => socketEntries_nodup b se.1 se.2) (fun _ _ ha => (mem_socketEntries ha).2)

private theorem nodup_append_ranked {X Y : List Entry} {k : Nat} (hX : X.Nodup) (hY : Y.Nodup)
    (hx : ∀ a ∈ X, a.block.place.rank < k) (hy : ∀ b ∈ Y, b.block.place.rank = k) :
    (X ++ Y).Nodup := by
  rw [List.nodup_append]
  refine ⟨hX, hY, fun a ha b hb e => ?_⟩
  have h1 := hx a ha
  have h2 := hy b hb
  rw [e] at h1
  omega

private theorem featureEntries_nodup (n : ConnectionNode) (ni : Nat) (mk : Nat → Place)
    (hmk : ∀ j j', mk j = mk j' → j = j') (fus : List FU) :
    (fus.zipIdx.flatMap
      (fun fj => usesEntries (featureBlock n ni (mk fj.2) fj.1) fj.1.uses)).Nodup :=
  nodup_flatMap_keyed (fun fj => mk fj.2) (fun a => a.block.place)
    (by
      have hc : (fun fj : FU × Nat => mk fj.2) = mk ∘ Prod.snd := rfl
      rw [hc, ← List.map_map, List.zipIdx_map_snd]
      exact nodup_map_of_injective hmk List.nodup_range')
    (fun fj _ => usesEntries_nodup _ _)
    (fun fj a ha => by rw [mem_usesEntries ha]; rfl)

private theorem componentEntries_nodup (n : ConnectionNode) (ni : Nat) :
    (componentEntries n ni).Nodup := by
  unfold componentEntries
  refine nodup_append_ranked (k := 3) ?_ (featureEntries_nodup n ni .boundary
      (fun _ _ h => Place.boundary.inj h) n.boundary) ?_ (fun b hb => (mem_parts.2.2.2 hb).2)
  · refine nodup_append_ranked (k := 2) ?_ (featureEntries_nodup n ni .scope
        (fun _ _ h => Place.scope.inj h) n.scope) ?_ (fun b hb => (mem_parts.2.2.1 hb).2)
    · refine nodup_append_ranked (k := 1) (usesEntries_nodup _ _) (featureEntries_nodup n ni
          .attachment (fun _ _ h => Place.attachment.inj h) n.attachments) ?_
          (fun b hb => (mem_parts.2.1 hb).2)
      intro a ha
      have := (mem_parts.1 ha).2
      omega
    · intro a ha
      rcases List.mem_append.mp ha with ha | ha
      · have := (mem_parts.1 ha).2; omega
      · have := (mem_parts.2.1 ha).2; omega
  · intro a ha
    rcases List.mem_append.mp ha with ha | ha
    · rcases List.mem_append.mp ha with ha | ha
      · have := (mem_parts.1 ha).2; omega
      · have := (mem_parts.2.1 ha).2; omega
    · have := (mem_parts.2.2.1 ha).2; omega

private theorem blockEntries_nodup (C : Connections) : (blockEntries C).Nodup :=
  nodup_flatMap_keyed Prod.snd (fun a => a.block.node)
    (by rw [List.zipIdx_map_snd]; exact List.nodup_range')
    (fun nk _ => componentEntries_nodup nk.1 nk.2)
    (fun nk _ ha => (mem_componentEntries ha).1)

/-! ## The precondition -/

/-- The record lists each component once. -/
structure ComponentsOnce (C : Connections) : Prop where
  /-- No two of the record's components share an identity. `Flatten.components_once` proves it of
  the connections the model derives from the documents the build read, and the comparison with the
  compiler holds the captured connections to them. Where two declarations would take one identity,
  flattening keeps the later, and `subsystem-component-identity-collision` (E0294) refuses the
  pair; flattening halts where a module's component meets another under one identity, as
  `sub-aggregate-name-collision` (E0073). -/
  ids_distinct : (C.nodes.map (·.id)).Nodup

private theorem releaseKeys_nodup {C : Connections} (hC : ComponentsOnce C) :
    ((releaseEntries C).map key).Nodup := by
  unfold releaseEntries
  rw [List.map_flatMap]
  refine nodup_flatMap_keyed (fun nk => nk.1.id) (fun t => t.1) ?_ ?_ ?_
  · rw [map_zipIdx_eq (H := fun n : ConnectionNode => n.id) (fun _ => rfl)]
    exact hC.ids_distinct
  · intro nk _
    unfold releaseEntriesOf
    rw [List.map_flatMap]
    refine nodup_flatMap_keyed Prod.fst (fun t => t.2.1) nk.1.release.distinct ?_ ?_
    · intro sa _
      have hk : ((sa.2.entries.zipIdx.map (fun ak =>
          ({ block := releaseBlock nk.1 nk.2, socket := sa.1, slot := ak.2, alias := ak.1.1,
             target := ak.1.2.target, inject := none, creates := ak.1.2.creates } : Entry))).map
            key) = (sa.2.entries.map Prod.fst).map (fun x => (nk.1.id, sa.1, x)) := by
        rw [List.map_map, List.map_map]
        exact map_zipIdx_eq (fun _ => rfl)
      rw [hk]
      exact nodup_map_of_injective
        (fun x y h => (Prod.mk.inj (Prod.mk.inj h).2).2) sa.2.distinct
    · intro sa t ht
      obtain ⟨a, ha, rfl⟩ := List.mem_map.mp ht
      obtain ⟨p, _, rfl⟩ := List.mem_map.mp ha
      rfl
  · intro nk t ht
    obtain ⟨a, ha, rfl⟩ := List.mem_map.mp ht
    rw [key, mem_releaseEntriesOf ha]
    rfl

/-- An entry's block names the component it is written on by its identity and its module's prefix. -/
private theorem block_of_mem {C : Connections} {a : Entry} (h : a ∈ authoredEntries C) :
    ∃ n ∈ C.nodes, a.block.source = n.id ∧ a.block.prefix_ = n.prefix_ := by
  rcases List.mem_append.mp h with h | h
  · obtain ⟨nk, hn, ha⟩ := List.mem_flatMap.mp h
    refine ⟨nk.1, List.fst_mem_of_mem_zipIdx hn, ?_⟩
    unfold componentEntries at ha
    simp only [List.mem_append] at ha
    rcases ha with ((ha | ha) | ha) | ha
    · rw [mem_usesEntries ha]
      exact ⟨rfl, rfl⟩
    all_goals
      obtain ⟨fj, _, ha⟩ := List.mem_flatMap.mp ha
      rw [mem_usesEntries ha]
      exact ⟨rfl, rfl⟩
  · obtain ⟨nk, hn, ha⟩ := List.mem_flatMap.mp h
    refine ⟨nk.1, List.fst_mem_of_mem_zipIdx hn, ?_⟩
    rw [mem_releaseEntriesOf ha]
    exact ⟨rfl, rfl⟩

private theorem find?_of_ids_distinct {n : ConnectionNode} :
    ∀ {l : List ConnectionNode}, (l.map (·.id)).Nodup → n ∈ l →
      l.find? (fun k => k.id == n.id) = some n
  | k :: l, hnd, h => by
    rw [List.map_cons, List.nodup_cons] at hnd
    rw [List.find?_cons]
    rcases List.mem_cons.mp h with rfl | h
    · simp
    · have hne : (k.id == n.id) = false := by
        rw [beq_eq_false_iff_ne]
        exact fun he => hnd.1 (he ▸ List.mem_map.mpr ⟨n, h, rfl⟩)
      rw [hne]
      exact find?_of_ids_distinct hnd.2 h

private theorem qualified_ne {m t : String} (hm : m ≠ "") : qualified m t ≠ t := by
  intro h
  have := congrArg (fun s => s.toList.length) h
  simp only [qualified, hm, ite_false, String.toList_append, List.length_append] at this
  simp at this

/-- The module whose document wrote the target of the edge an entry draws, as the edge pass reads it
off the edge, is the one whose document writes the entry's block. -/
private theorem scope_drawn {C : Connections} (hC : ComponentsOnce C) {a : Entry}
    (ha : a ∈ authoredEntries C) : scope C (drawn a) = a.block.scope := by
  obtain ⟨n, hn, hs, hp⟩ := block_of_mem ha
  have hinner : (if qualified a.block.prefix_ a.target = a.target then ""
      else ((C.nodes.find? (fun k => k.id == a.block.source)).map (·.prefix_)).getD "") =
      a.block.prefix_ := by
    by_cases hm : a.block.prefix_ = ""
    · simp [qualified, hm]
    · rw [ite_eq_right (qualified_ne hm), hs, find?_of_ids_distinct hC.ids_distinct hn, hp]
      rfl
  cases hpl : a.block.place <;>
    simp only [scope, drawn, address, Block.address, Block.scope, hpl] <;>
    first | exact hinner | simp

/-- The edge an entry draws after the retarget: its target resolved, and its addressed target
recorded, as a name written in the document of the module that writes the entry's block. -/
private theorem retarget_drawn {C : Connections} (hC : ComponentsOnce C) {a : Entry}
    (ha : a ∈ authoredEntries C) :
    retarget C (drawn a) =
      { drawn a with addressedTarget := addressed C a.block.scope (address a),
                     target := (resolveTarget C a.block.scope (address a)).1,
                     exportedComponent := (resolveTarget C a.block.scope (address a)).2 } := by
  unfold retarget
  rw [scope_drawn hC ha]
  rfl

private theorem authoredEntries_nodup {C : Connections} (hC : ComponentsOnce C) :
    (authoredEntries C).Nodup := by
  unfold authoredEntries
  rw [List.nodup_append]
  refine ⟨blockEntries_nodup C, nodup_of_map (releaseKeys_nodup hC), fun a ha b hb e => ?_⟩
  have h1 := isRelease_of_mem_blockEntries ha
  have h2 := isRelease_of_mem_releaseEntries hb
  rw [e, h2] at h1
  cases h1

/-! ## The edges are the drawing entries' edges -/

/-- The composition's edges are the edges the entries that draw one draw, in the order of the
entries, each through the retarget. -/
theorem edgeLoop_eq {C : Connections} (hC : ComponentsOnce C) :
    edgeLoop C = (drawing C).map (fun a => retarget C (drawn a)) := by
  have hrel := foldl_entryStep ((blockEntries C).map drawn) (releaseEntries C) []
    (releaseKeys_nodup hC) (by simp)
  rw [List.append_nil] at hrel
  have h1 : (blockEntries C).filter (draws C) = blockEntries C :=
    List.filter_eq_self.mpr (fun a ha => by simp [draws, isRelease_of_mem_blockEntries ha])
  have h2 : (releaseEntries C).filter (draws C) =
      (releaseEntries C).filter (createsOver ((blockEntries C).map drawn)) :=
    List.filter_congr (fun a ha => by
      simp only [draws, createsOver, isRelease_of_mem_releaseEntries ha, configures, List.any_map]
      rfl)
  unfold edgeLoop drawing authoredEntries
  rw [← blockEntries_map_drawn, releasePass_eq, hrel, List.filter_append, h1, h2]
  simp only [List.map_append, List.map_map]
  rfl

private theorem length_edgeLoop {C : Connections} (hC : ComponentsOnce C) :
    (edgeLoop C).length = (drawing C).length := by
  rw [edgeLoop_eq hC, List.length_map]

private theorem origin_eq {C : Connections} {i : Nat} (hi : i < (drawing C).length) :
    origin C i = (drawing C)[i] := by
  unfold origin
  rw [List.getD_eq_getElem?_getD, List.getElem?_eq_getElem hi]
  rfl

private theorem getElem_edgeLoop {C : Connections} (hC : ComponentsOnce C) (i : Nat)
    (hi : i < (edgeLoop C).length) :
    (edgeLoop C)[i] = retarget C (drawn (origin C i)) := by
  have hi' : i < (drawing C).length := length_edgeLoop hC ▸ hi
  rw [List.getElem_of_eq (edgeLoop_eq hC) hi, List.getElem_map, origin_eq hi']

/-- Where no component of the composition exports anything, the edges are those the entries that draw
one draw, each with its target resolved through the alias table alone and reaching a whole
component, and with the target it was looked up by as its addressed target wherever that is a
component or an alias of one. A build whose target is neither halts: `dangling-uses-target`
(E0066). -/
theorem edgeLoop_no_exports {C : Connections} (hC : ComponentsOnce C)
    (hx : ∀ n, isNode C n = true → exportsOf C n = [])
    (hr : ∀ a ∈ drawing C, isComponent C (resolve C (address a)) = true) :
    edgeLoop C = (drawing C).map (fun a =>
      { drawn a with addressedTarget := address a, target := resolve C (address a),
                     exportedComponent := none }) := by
  rw [edgeLoop_eq hC]
  apply List.map_congr_left
  intro a ha
  rw [retarget_drawn hC (List.mem_filter.mp ha).1, resolveTarget_no_exports hx,
    addressed_of_component (hr a ha)]

/-! ## The edges correspond one to one to the entries that draw one -/

/-- The composition's edges and the authored connection entries that draw an edge correspond one to
one through `origin`: no two edges come from one entry, every entry that draws an edge is some
edge's origin, and every edge's origin is an authored entry that draws one. Each edge has its
origin's component as its source, its socket and its alias, and the target its origin wrote as its
authored target. That target, as its origin's block names nodes and as a name the document of the
block's module wrote (`Block.scope`), gives the rest: `resolveTarget` of it is the edge's target and
the exported component it reaches, and `addressed` of it the edge's addressed target. -/
theorem edges_bijection {C : Connections} (hC : ComponentsOnce C) :
    Function.Injective (fun i : Fin (edgeLoop C).length => origin C i) ∧
    (∀ a ∈ authoredEntries C, draws C a = true →
      ∃ i : Fin (edgeLoop C).length, origin C i = a) ∧
    ∀ i : Fin (edgeLoop C).length,
      origin C i ∈ authoredEntries C ∧ draws C (origin C i) = true ∧
      (edgeLoop C)[i].source = (origin C i).block.source ∧
      (edgeLoop C)[i].socket = (origin C i).socket ∧
      (edgeLoop C)[i].alias = (origin C i).alias ∧
      (edgeLoop C)[i].authoredTarget = (origin C i).target ∧
      (edgeLoop C)[i].addressedTarget =
        addressed C (origin C i).block.scope (address (origin C i)) ∧
      ((edgeLoop C)[i].target, (edgeLoop C)[i].exportedComponent) =
        resolveTarget C (origin C i).block.scope (address (origin C i)) := by
  have hlen := length_edgeLoop hC
  have hnd : (drawing C).Nodup := List.Nodup.sublist List.filter_sublist (authoredEntries_nodup hC)
  refine ⟨fun i j hij => ?_, fun a ha hd => ?_, fun i => ?_⟩
  · have hi : i.val < (drawing C).length := hlen ▸ i.isLt
    have hj : j.val < (drawing C).length := hlen ▸ j.isLt
    exact Fin.ext ((List.Nodup.getD_inj hi hj hnd).mp hij)
  · obtain ⟨k, hk, hka⟩ := List.getElem_of_mem (List.mem_filter.mpr ⟨ha, hd⟩ : a ∈ drawing C)
    exact ⟨⟨k, hlen ▸ hk⟩, by rw [origin_eq hk]; exact hka⟩
  · have hi : i.val < (drawing C).length := hlen ▸ i.isLt
    have hmem : origin C i ∈ drawing C := by rw [origin_eq hi]; exact List.getElem_mem hi
    have he := getElem_edgeLoop hC i.val i.isLt
    refine ⟨(List.mem_filter.mp hmem).1, (List.mem_filter.mp hmem).2, ?_⟩
    simp only [Fin.getElem_fin, he]
    rw [← scope_drawn hC (List.mem_filter.mp hmem).1]
    exact ⟨rfl, rfl, rfl, rfl, rfl, rfl⟩

/-- An edge drawn in a module's document stays inside the module: its target, a component or a name
that reaches none, lies inside the module whose document writes its origin's block. -/
theorem edges_inside {C : Connections} (hC : ComponentsOnce C) (hx : ExportsInside C)
    (i : Fin (edgeLoop C).length) :
    inside (origin C i).block.scope (edgeLoop C)[i].target = true := by
  obtain ⟨_, _, fields⟩ := edges_bijection hC
  obtain ⟨_, _, _, _, _, _, _, ht⟩ := fields i
  have h : (edgeLoop C)[i].target =
      (resolveTarget C (origin C i).block.scope (address (origin C i))).1 := congrArg Prod.fst ht
  rw [h]
  apply resolveTarget_inside hx
  unfold address Block.address Block.scope
  cases (origin C i).block.place <;>
    first | exact inside_root _ | exact inside_iff.mpr ⟨_, rfl⟩

/-- A Release entry for a connection an authored block's entry draws (the same component, socket and
alias) draws no edge, and the edge that entry draws keeps the target its author wrote, resolved as
`resolveTarget` resolves it, the exported component it reaches included, and stays the authored
block's, whatever target the Release entry names. A build halts where the Release entry names a
different target: `release-edge-retarget` (E0071). -/
theorem release_never_retargets {C : Connections} (hC : ComponentsOnce C) {r b : Entry}
    (hr : r ∈ releaseEntries C) (hb : b ∈ blockEntries C) (hm : sameConnection r b = true) :
    draws C r = false ∧
      ∃ i : Fin (edgeLoop C).length, origin C i = b ∧
        (edgeLoop C)[i].authoredTarget = b.target ∧
        ((edgeLoop C)[i].target, (edgeLoop C)[i].exportedComponent) =
          resolveTarget C b.block.scope (address b) ∧
        (edgeLoop C)[i].originRelease = false := by
  have hany : (blockEntries C).any (sameConnection r) = true := List.any_eq_true.mpr ⟨b, hb, hm⟩
  refine ⟨by simp [draws, isRelease_of_mem_releaseEntries hr, hany], ?_⟩
  have hbd : draws C b = true := by simp [draws, isRelease_of_mem_blockEntries hb]
  obtain ⟨inj, onto, fields⟩ := edges_bijection hC
  obtain ⟨i, hi⟩ := onto b (List.mem_append_left _ hb) hbd
  obtain ⟨_, _, _, _, _, ha, _, ht⟩ := fields i
  refine ⟨i, hi, by rw [ha, hi], by rw [ht, hi], ?_⟩
  have he := getElem_edgeLoop hC i.val i.isLt
  simp only [Fin.getElem_fin, he, hi]
  exact isRelease_of_mem_blockEntries hb

/-! ## Every attachment is declared -/

section Attachments

open Cascade (Declared Inputs ofNode contributions provenanceOf toName run)

/-- A leaf provenance a contribution stamped names its source: explicit, or the expansion with its
side, key and source. -/
private theorem source_of_prov {c : Contribution} {pr : Provenance}
    (h : pr = { provenanceOf c.source with overridden := pr.overridden }) :
    (pr.origin = "explicit" ∧ c.source = .explicit) ∨
      (pr.origin = "annotation" ∧
        c.source = .expansion pr.side pr.annotationKey pr.annotationSource) := by
  have ho := congrArg Provenance.origin h
  have hs := congrArg Provenance.side h
  have hk := congrArg Provenance.annotationKey h
  have hr := congrArg Provenance.annotationSource h
  cases hc : c.source with
  | explicit =>
    rw [hc] at ho
    exact Or.inl ⟨ho, rfl⟩
  | expansion side key source =>
    rw [hc] at ho hs hk hr
    refine Or.inr ⟨ho, ?_⟩
    simp only [provenanceOf] at hs hk hr
    rw [hs, hk, hr]

/-- Every leaf provenance a merged attachment carries names the source of a contribution to it. -/
private theorem prov_traced {cs : List Contribution} {D : OMap FeatureDefaults}
    {A : OMap CascadeEntry} {name : String} {e : CascadeEntry} (h : run cs D = some A)
    (he : A.get? name = some e) :
    ∀ p ∈ (e.valuesProvenance.entries ++ e.infraProvenance.entries).map (·.2),
      ∃ c ∈ toName cs name, (p.origin = "explicit" ∧ c.source = .explicit) ∨
        (p.origin = "annotation" ∧ c.source = .expansion p.side p.annotationKey p.annotationSource) := by
  intro p hp
  obtain ⟨⟨k, q⟩, hm, rfl⟩ := List.mem_map.mp hp
  rcases List.mem_append.mp hm with hm | hm
  · obtain ⟨c, hc, he'⟩ :=
      (Cascade.leaf_traces h he .values).1 k q (OMap.get?_eq_some_iff.mpr hm)
    exact ⟨c, hc, source_of_prov he'⟩
  · obtain ⟨c, hc, he'⟩ :=
      (Cascade.leaf_traces h he .infra).1 k q (OMap.get?_eq_some_iff.mpr hm)
    exact ⟨c, hc, source_of_prov he'⟩

private theorem mem_of_toName {cs : List Contribution} {name : String} {c : Contribution}
    (h : c ∈ toName cs name) : c ∈ cs ∧ c.name = name := by
  unfold toName at h
  rw [List.mem_filter, beq_iff_eq] at h
  exact h

end Attachments

/-- Every attachment the cascade leaves a node with is declared. Its name is the name of a
contribution, and every contribution's name is an attachment's. Its Feature type is one a declared
contribution of its name writes. Its origin is truthful: `explicit` only where a declared explicit
contribution of its name exists, `annotation` only where an annotation's expansion contributes to
it, and `mixed` only where two declared contributions of its name come from different sources. A
contribution is declared where one of the node's tiers declares it in the documents flattening read
or the Release's boundary tree, and is an expansion only where the side table holds its key
(`Cascade.Declared`). -/
theorem attachments_declared {I : Cascade.Inputs} {id : String} {d : Document}
    {i : Flatten.Instance} {N : CascadeNode} (h : Cascade.ofNode I id d i = some N) :
    (∀ name, name ∈ N.attachments.keys ↔ ∃ c ∈ N.contributions, c.name = name) ∧
    ∀ name e, N.attachments.get? name = some e →
      (∃ c ∈ N.contributions, Cascade.Declared I id d i c ∧ c.name = name ∧ c.type = e.type) ∧
      (e.origin = "explicit" →
        ∃ c ∈ N.contributions, Cascade.Declared I id d i c ∧ c.name = name ∧
          c.source = .explicit) ∧
      (e.origin = "annotation" →
        ∃ c ∈ N.contributions, Cascade.Declared I id d i c ∧ c.name = name ∧
          ∃ side key source, c.source = .expansion side key source) ∧
      (e.origin = "mixed" →
        ∃ c₁ ∈ N.contributions, ∃ c₂ ∈ N.contributions, Cascade.Declared I id d i c₁ ∧
          Cascade.Declared I id d i c₂ ∧ c₁.name = name ∧ c₂.name = name ∧
            c₁.source ≠ c₂.source) := by
  obtain ⟨_, hkeys, _, hmem⟩ := Cascade.order_first_sight h
  have hdecl := Cascade.contributions_declared I id d i
  unfold Cascade.ofNode at h
  cases hr : Cascade.run (Cascade.contributions I id d i) I.defaults with
  | none => rw [hr] at h; cases h
  | some A =>
    rw [hr] at h
    cases h
    refine ⟨fun name => by rw [hkeys, hmem], fun name e he => ?_⟩
    have hd : ∀ c ∈ Cascade.toName (Cascade.contributions I id d i) name,
        c ∈ Cascade.contributions I id d i ∧ Cascade.Declared I id d i c ∧ c.name = name :=
      fun c hc => ⟨(mem_of_toName hc).1, hdecl c (mem_of_toName hc).1, (mem_of_toName hc).2⟩
    have htraced := prov_traced hr he
    obtain ⟨hstamp, horigin⟩ := Cascade.origin_exact hr he
    refine ⟨?_, fun hex => ?_, fun han => ?_, fun hmix => ?_⟩
    · obtain ⟨c, hc, ht⟩ := (Cascade.type_mismatch_exact _ _).2 A name e hr he
      obtain ⟨hc, hcd, hcn⟩ := hd c hc
      exact ⟨c, hc, hcd, hcn, ht⟩
    · by_cases hnil : e.valuesProvenance.entries ++ e.infraProvenance.entries = []
      · obtain ⟨c, hhead, ho, _, _⟩ := hstamp hnil
        obtain ⟨hc, hcd, hcn⟩ := hd c (List.mem_of_mem_head? hhead)
        refine ⟨c, hc, hcd, hcn, ?_⟩
        cases hs : c.source with
        | explicit => rfl
        | expansion _ _ _ => rw [hs] at ho; rw [hex] at ho; simp [Cascade.provenanceOf] at ho
      · obtain ⟨p, hp⟩ := List.exists_mem_of_ne_nil
          ((e.valuesProvenance.entries ++ e.infraProvenance.entries).map (·.2)) (by simpa using hnil)
        obtain ⟨c, hc, hsrc⟩ := htraced p hp
        obtain ⟨hc, hcd, hcn⟩ := hd c hc
        refine ⟨c, hc, hcd, hcn, ?_⟩
        rcases hsrc with ⟨_, hs⟩ | ⟨hpo, _⟩
        · exact hs
        · have := ((horigin hnil).1.mp hex) p hp
          rw [hpo] at this; simp at this
    · by_cases hnil : e.valuesProvenance.entries ++ e.infraProvenance.entries = []
      · obtain ⟨c, hhead, ho, _, _⟩ := hstamp hnil
        obtain ⟨hc, hcd, hcn⟩ := hd c (List.mem_of_mem_head? hhead)
        refine ⟨c, hc, hcd, hcn, ?_⟩
        cases hs : c.source with
        | explicit => rw [hs] at ho; rw [han] at ho; simp [Cascade.provenanceOf] at ho
        | expansion side key source => exact ⟨side, key, source, rfl⟩
      · obtain ⟨side, key, source, hall⟩ := (horigin hnil).2.1.mp han
        obtain ⟨p, hp⟩ := List.exists_mem_of_ne_nil
          ((e.valuesProvenance.entries ++ e.infraProvenance.entries).map (·.2)) (by simpa using hnil)
        obtain ⟨c, hc, hsrc⟩ := htraced p hp
        obtain ⟨hc, hcd, hcn⟩ := hd c hc
        refine ⟨c, hc, hcd, hcn, ?_⟩
        rcases hsrc with ⟨hpo, _⟩ | ⟨_, hs⟩
        · have := (hall p hp).1; rw [hpo] at this; simp at this
        · exact ⟨_, _, _, hs⟩
    · have hnil : e.valuesProvenance.entries ++ e.infraProvenance.entries ≠ [] := by
        intro hnil
        obtain ⟨c, _, ho, _, _⟩ := hstamp hnil
        rw [hmix] at ho
        cases hs : c.source <;> rw [hs] at ho <;> simp [Cascade.provenanceOf] at ho
      obtain ⟨hexp, hann, _, _, hmixed⟩ := horigin hnil
      obtain ⟨hne1, hne2⟩ := hmixed.mp hmix
      -- a leaf that is not explicit comes from an expansion
      have hnotall : ¬ ∀ p ∈ (e.valuesProvenance.entries ++ e.infraProvenance.entries).map (·.2),
          p.origin = "explicit" := fun h' => hne1 (hexp.mpr h')
      obtain ⟨p₁, hp₁, hp₁o⟩ : ∃ p ∈ (e.valuesProvenance.entries ++ e.infraProvenance.entries).map
          (·.2), p.origin ≠ "explicit" := by
        apply Classical.byContradiction
        intro hno
        apply hnotall
        intro p hp
        apply Classical.byContradiction
        intro hpe
        exact hno ⟨p, hp, hpe⟩
      obtain ⟨c₁, hc₁, hs₁⟩ := htraced p₁ hp₁
      rcases hs₁ with ⟨hpo, _⟩ | ⟨hpo₁, hs₁⟩
      · exact absurd hpo hp₁o
      -- another leaf differs from it in its source
      have hnotsame : ¬ ∀ p ∈ (e.valuesProvenance.entries ++ e.infraProvenance.entries).map (·.2),
          p.origin = "annotation" ∧ p.side = p₁.side ∧ p.annotationKey = p₁.annotationKey ∧
            p.annotationSource = p₁.annotationSource :=
        fun h' => hne2 (hann.mpr ⟨_, _, _, h'⟩)
      obtain ⟨p₂, hp₂, hp₂n⟩ : ∃ p ∈ (e.valuesProvenance.entries ++ e.infraProvenance.entries).map
          (·.2), ¬ (p.origin = "annotation" ∧ p.side = p₁.side ∧
            p.annotationKey = p₁.annotationKey ∧ p.annotationSource = p₁.annotationSource) := by
        apply Classical.byContradiction
        intro hno
        apply hnotsame
        intro p hp
        apply Classical.byContradiction
        intro hpe
        exact hno ⟨p, hp, hpe⟩
      obtain ⟨c₂, hc₂, hs₂⟩ := htraced p₂ hp₂
      obtain ⟨hc₁, hcd₁, hcn₁⟩ := hd c₁ hc₁
      obtain ⟨hc₂, hcd₂, hcn₂⟩ := hd c₂ hc₂
      refine ⟨c₁, hc₁, c₂, hc₂, hcd₁, hcd₂, hcn₁, hcn₂, ?_⟩
      rcases hs₂ with ⟨_, hs₂⟩ | ⟨hpo₂, hs₂⟩
      · rw [hs₁, hs₂]; intro h'; cases h'
      · rw [hs₁, hs₂]
        intro h'
        injection h' with h1 h2 h3
        exact hp₂n ⟨hpo₂, h1.symm, h2.symm, h3.symm⟩

/-! ## Every output has a declared producer -/

/-- The verdict lists as unproduced exactly the paths no producer placed. -/
theorem verdict_unproduced (U : Universe) (paths : OMap (List Producer)) (path : String) :
    path ∈ (producersVerdict U paths).unproduced ↔ paths.get? path = some [] := by
  simp only [producersVerdict, List.mem_map, List.mem_filter]
  rw [OMap.get?_eq_some_iff]
  constructor
  · rintro ⟨⟨k, ps⟩, ⟨hmem, hempty⟩, rfl⟩
    rw [List.isEmpty_iff] at hempty
    subst hempty
    exact hmem
  · intro hmem
    exact ⟨(path, []), ⟨hmem, rfl⟩, rfl⟩

/-- The verdict lists as foreign exactly each path with each producer placed there that the
declarations do not admit. -/
theorem verdict_foreign (U : Universe) (paths : OMap (List Producer)) (path : String)
    (p : Producer) :
    (path, p) ∈ (producersVerdict U paths).foreign ↔
      ∃ ps, paths.get? path = some ps ∧ p ∈ ps ∧ admits U p = false := by
  simp only [producersVerdict, List.mem_flatMap, List.mem_map, List.mem_filter]
  constructor
  · rintro ⟨⟨k, ps⟩, hmem, q, ⟨hq, hadm⟩, he⟩
    simp only [Prod.mk.injEq] at he
    obtain ⟨rfl, rfl⟩ := he
    exact ⟨ps, OMap.get?_eq_some_iff.mpr hmem, hq, by simpa using hadm⟩
  · rintro ⟨ps, hget, hp, hadm⟩
    exact ⟨(path, ps), OMap.get?_eq_some_iff.mp hget, p, ⟨hp, by simp [hadm]⟩, rfl⟩

/-- The verdict is clean exactly where every path has a producer and every producer placed at a
path is one the declarations admit. -/
theorem outputs_produced (U : Universe) (paths : OMap (List Producer)) :
    (producersVerdict U paths).clean = true ↔
      ∀ path ps, paths.get? path = some ps → ps ≠ [] ∧ ∀ p ∈ ps, admits U p = true := by
  unfold Verdict.clean
  rw [Bool.and_eq_true, List.isEmpty_iff, List.isEmpty_iff]
  constructor
  · rintro ⟨hu, hf⟩ path ps hget
    refine ⟨fun h0 => ?_, fun p hp => ?_⟩
    · subst h0
      have := (verdict_unproduced U paths path).mpr hget
      rw [hu] at this
      cases this
    · cases hadm : admits U p with
      | true => rfl
      | false =>
        have := (verdict_foreign U paths path p).mpr ⟨ps, hget, hp, hadm⟩
        rw [hf] at this
        cases this
  · intro h
    constructor
    · apply List.eq_nil_iff_forall_not_mem.mpr
      intro path hp
      exact (h path [] ((verdict_unproduced U paths path).mp hp)).1 rfl
    · apply List.eq_nil_iff_forall_not_mem.mpr
      rintro ⟨path, p⟩ hp
      obtain ⟨ps, hget, hpm, hadm⟩ := (verdict_foreign U paths path p).mp hp
      have := (h path ps hget).2 p hpm
      rw [hadm] at this
      cases this

/-! ## The link pass keeps the path set -/

/-- The link pass rewrites contents and keeps the path set: where it does not halt, the files it
leaves have exactly the paths, in the same order, that the dispatch groups emitted. A patch naming
a path no group emitted halts it as `link-patch-file-not-emitted` (E0270). -/
theorem link_keeps_paths {C : Type} {files files' : OMap C} {patches : List (LinkPatch C)}
    (h : linkPass files patches = some files') : files'.keys = files.keys := by
  induction patches generalizing files with
  | nil =>
    cases h
    rfl
  | cons p ps ih =>
    unfold linkPass at h
    split at h
    · next content hc =>
      rw [ih h]
      exact OMap.keys_set_mem (OMap.mem_keys_iff_isSome.mpr (by rw [hc]; rfl))
    · cases h

end Emission
