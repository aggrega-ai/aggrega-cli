-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.Emission

/-!
# Nothing is emitted that was not declared

`nodes_exactly_authored` states that the composition's nodes are the component instances whose
`active` kept them. `edges_bijection` states that the composition's edges and the authored
connection entries that draw an edge correspond one to one through `origin`, each edge carrying its
entry's component, socket and alias and the target the entry wrote, resolved through the exports.
`release_never_retargets` states that a Release entry for a connection an authored block already
draws creates no edge of its own and leaves that edge's target as its author wrote it. `edgeLoop_eq`
states the edges as the edges of the entries that draw one, in order.

`attachments_declared` states that every attachment the cascade leaves a node with comes from a
declared contribution of its name, an attachment one of the node's tiers writes or a binding's
expansion of an annotation the component carries, that every contribution reaches an attachment,
that the attachment's Feature type is one such a contribution writes, and that its origin tells
truthfully which kinds of contribution it holds. `outputs_produced` states that the verdict on a
build's output files is clean exactly where every path has a producer and every producer is one the
declarations admit; `verdict_unproduced` and `verdict_foreign` state what each of the verdict's
lists holds. `link_keeps_paths` states that the link pass changes contents and keeps the path set.

The module doc of `AggregaModel.Emission` lists precisely which entries draw no edge, and which
condition refuses each kind where a build refuses it.
-/

namespace Emission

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
entries, each through the export retarget. -/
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

/-! ## The edges correspond one to one to the entries that draw one -/

/-- The composition's edges and the authored connection entries that draw an edge correspond one to
one through `origin`: no two edges come from one entry, every entry that draws an edge is some
edge's origin, and every edge's origin is an authored entry that draws one. Each edge has its
origin's component as its source, its socket and its alias, the target its origin wrote as its
authored target, that target as its origin's block names nodes as its addressed target, and that
target resolved through the exports as its target. -/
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
      (edgeLoop C)[i].addressedTarget = address (origin C i) ∧
      (edgeLoop C)[i].target = resolve C (address (origin C i)) := by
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
    exact ⟨rfl, rfl, rfl, rfl, rfl, rfl⟩

/-- A Release entry for a connection an authored block's entry draws (the same component, socket and
alias) draws no edge, and the edge that entry draws keeps the target its author wrote, resolved
through the exports, and stays the authored block's, whatever target the Release entry names. A
build halts where the Release entry names a different target: `release-edge-retarget` (E0071). -/
theorem release_never_retargets {C : Connections} (hC : ComponentsOnce C) {r b : Entry}
    (hr : r ∈ releaseEntries C) (hb : b ∈ blockEntries C) (hm : sameConnection r b = true) :
    draws C r = false ∧
      ∃ i : Fin (edgeLoop C).length, origin C i = b ∧
        (edgeLoop C)[i].authoredTarget = b.target ∧
        (edgeLoop C)[i].target = resolve C (address b) ∧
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

/-- Each part of an attachment of `name` is traced to a contribution of `P` of that name: its
Feature type, the source that first named it, and the source of every leaf. -/
private def Traced (P : List Contribution) (name : String) (a : Attachment) : Prop :=
  (∃ c ∈ P, c.name = name ∧ c.type_ = a.type_) ∧
  (∃ c ∈ P, c.name = name ∧ c.source = a.stamp) ∧
  (∀ k o, a.values.get? k = some o → ∃ c ∈ P, c.name = name ∧ c.source = o.source) ∧
  (∀ k o, a.infra.get? k = some o → ∃ c ∈ P, c.name = name ∧ c.source = o.source)

/-- The attachments merged from the contributions `P`: one per name a contribution of `P` carries,
each traced to `P`. -/
private def Merged (P : List Contribution) (m : OMap Attachment) : Prop :=
  (∀ name, name ∈ m.keys ↔ ∃ c ∈ P, c.name = name) ∧
  ∀ name a, m.get? name = some a → Traced P name a

private theorem traced_mono {P Q : List Contribution} (hPQ : ∀ c ∈ P, c ∈ Q) {name : String}
    {a : Attachment} (h : Traced P name a) : Traced Q name a := by
  obtain ⟨⟨c, hc, h1⟩, ⟨c', hc', h2⟩, hv, hi⟩ := h
  refine ⟨⟨c, hPQ c hc, h1⟩, ⟨c', hPQ c' hc', h2⟩, fun k o ho => ?_, fun k o ho => ?_⟩
  · obtain ⟨d, hd, h3⟩ := hv k o ho
    exact ⟨d, hPQ d hd, h3⟩
  · obtain ⟨d, hd, h3⟩ := hi k o ho
    exact ⟨d, hPQ d hd, h3⟩

/-- A leaf's owner after a contribution's leaves merge is the owner it had, or the
contribution. -/
private theorem foldl_mergeLeaf_get {c : Contribution} :
    ∀ (L : List String) (owners : OMap Owner) (k : String) (o : Owner),
      (L.foldl (mergeLeaf c) owners).get? k = some o → owners.get? k = some o ∨ o.source = c.source
  | [], _, _, _, h => Or.inl h
  | leaf :: L, owners, k, o, h => by
    rw [List.foldl_cons] at h
    rcases foldl_mergeLeaf_get L _ k o h with h' | h'
    · unfold mergeLeaf at h'
      split at h'
      · split at h'
        · rw [OMap.get?_set] at h'
          split at h'
          · cases h'
            exact Or.inr rfl
          · exact Or.inl h'
        · exact Or.inl h'
      · rw [OMap.get?_set] at h'
        split at h'
        · cases h'
          exact Or.inr rfl
        · exact Or.inl h'
    · exact Or.inr h'

private theorem merged_mergeContribution {P : List Contribution} {m m' : OMap Attachment}
    {c : Contribution} (hm : Merged P m) (h : mergeContribution m c = some m') :
    Merged (P ++ [c]) m' := by
  unfold mergeContribution at h
  simp only at h
  split at h
  · cases h
  · cases h
    have hsub : ∀ d ∈ P, d ∈ P ++ [c] := fun d hd => List.mem_append_left _ hd
    have hc : c ∈ P ++ [c] := List.mem_append_right _ (List.mem_singleton_self c)
    have hbase : Traced (P ++ [c]) c.name ((m.get? c.name).getD (fresh c)) := by
      cases hg : m.get? c.name with
      | none =>
        refine ⟨⟨c, hc, rfl, rfl⟩, ⟨c, hc, rfl, rfl⟩, fun k o ho => ?_, fun k o ho => ?_⟩
        · simp [fresh] at ho
        · simp [fresh] at ho
      | some a => exact traced_mono hsub (hm.2 c.name a hg)
    refine ⟨fun name => ?_, fun name a ha => ?_⟩
    · rw [OMap.mem_keys_set, hm.1 name]
      constructor
      · rintro (rfl | ⟨d, hd, hdn⟩)
        · exact ⟨c, hc, rfl⟩
        · exact ⟨d, hsub d hd, hdn⟩
      · rintro ⟨d, hd, hdn⟩
        rcases List.mem_append.mp hd with hd | hd
        · exact Or.inr ⟨d, hd, hdn⟩
        · rw [List.mem_singleton] at hd
          subst hd
          exact Or.inl hdn.symm
    · rw [OMap.get?_set] at ha
      split at ha
      · next hn =>
        cases ha
        subst hn
        obtain ⟨⟨d, hd, hdn, hdt⟩, hs, hv, hi⟩ := hbase
        refine ⟨?_, hs, fun k o ho => ?_, fun k o ho => ?_⟩
        · dsimp only
          split
          · exact ⟨d, hd, hdn, hdt⟩
          · exact ⟨c, hc, rfl, rfl⟩
        · rcases foldl_mergeLeaf_get _ _ k o ho with ho | ho
          · exact hv k o ho
          · exact ⟨c, hc, rfl, ho.symm⟩
        · rcases foldl_mergeLeaf_get _ _ k o ho with ho | ho
          · exact hi k o ho
          · exact ⟨c, hc, rfl, ho.symm⟩
      · exact traced_mono hsub (hm.2 name a ha)

private theorem merged_foldlM :
    ∀ (L P : List Contribution) (m m' : OMap Attachment),
      Merged P m → L.foldlM mergeContribution m = some m' → Merged (P ++ L) m'
  | [], P, m, m', hm, h => by
    simp only [List.foldlM_nil] at h
    cases h
    rw [List.append_nil]
    exact hm
  | c :: L, P, m, m', hm, h => by
    rw [List.foldlM_cons] at h
    cases hc : mergeContribution m c with
    | none =>
      rw [hc] at h
      cases h
    | some m₁ =>
      rw [hc] at h
      have := merged_foldlM L (P ++ [c]) m₁ m' (merged_mergeContribution hm hc) h
      rwa [List.append_assoc, List.singleton_append] at this

private theorem mem_expand {side : Side} {tier : Tier} {scope : Scope} {bindings : List Binding}
    {taken : List String} {anns : List Annotation} {c : Contribution}
    (h : c ∈ expand side tier scope bindings taken anns) :
    ∃ an ∈ anns, ∃ b ∈ bindings, b.key = an.key ∧ c = expansionOf side tier scope an b := by
  unfold expand at h
  obtain ⟨an, han, hc⟩ := List.mem_filterMap.mp h
  split at hc
  · cases hc
  · obtain ⟨b, hb, rfl⟩ := Option.map_eq_some_iff.mp hc
    unfold bindingFor at hb
    exact ⟨an, han, b, List.mem_of_find?_eq_some hb, by simpa using List.find?_some hb, rfl⟩

private theorem declared_expansionOf {I : CascadeInput} {side : Side} {tier : Tier}
    {scope : Scope} {an : Annotation} {b : Binding} (han : an ∈ I.annotations side)
    (hb : b ∈ I.bindings) (hk : b.key = an.key) : Declared I (expansionOf side tier scope an b) :=
  Or.inr ⟨side, an, han, b, hb, hk, rfl, rfl, by cases side <;> simp [expansionOf], rfl⟩

/-- Every contribution to a node is declared. -/
private theorem contributions_declared (I : CascadeInput) :
    ∀ c ∈ contributions I, Declared I c := by
  intro c hc
  unfold contributions at hc
  simp only [List.mem_append, List.mem_map] at hc
  rcases hc with (((((⟨x, hx, rfl⟩ | hc) | ⟨x, hx, rfl⟩) | ⟨x, hx, rfl⟩) | ⟨x, hx, rfl⟩) | hc)
  · exact Or.inl ⟨rfl, x, Or.inl hx, rfl, rfl, rfl, rfl⟩
  · obtain ⟨an, han, b, hb, hk, rfl⟩ := mem_expand hc
    exact declared_expansionOf (side := .aggregate) han hb hk
  · exact Or.inl ⟨rfl, x, Or.inr (Or.inl hx), rfl, rfl, rfl, rfl⟩
  · exact Or.inl ⟨rfl, x, Or.inr (Or.inr (Or.inl hx)), rfl, rfl, rfl, rfl⟩
  · exact Or.inl ⟨rfl, x, Or.inr (Or.inr (Or.inr hx)), rfl, rfl, rfl, rfl⟩
  · obtain ⟨an, han, b, hb, hk, rfl⟩ := mem_expand hc
    exact declared_expansionOf (side := .release) han hb hk

/-- Some element of `l` differs from `x` where not every element of `l` equals it. -/
private theorem exists_ne_of_not_all {x : Source} {l : List Source}
    (h : ¬ l.all (· == x) = true) : ∃ r ∈ l, r ≠ x := by
  apply Classical.byContradiction
  intro hc
  apply h
  apply List.all_eq_true.mpr
  intro r hr
  by_cases hrx : r = x
  · simp [hrx]
  · exact absurd ⟨r, hr, hrx⟩ hc

private theorem originOf_explicit {st : Source} {L : List Source}
    (h : originOf st L = .explicit) : (L = [] ∧ st = .explicit) ∨ Source.explicit ∈ L := by
  cases L with
  | nil =>
    left
    refine ⟨rfl, ?_⟩
    cases st with
    | explicit => rfl
    | annotation e => cases h
  | cons s rest =>
    right
    cases s with
    | explicit => exact List.mem_cons_self
    | annotation e =>
      simp only [originOf] at h
      split at h
      · next hall =>
        have := List.all_eq_true.mp hall _ List.mem_cons_self
        simp at this
      · split at h <;> cases h

private theorem originOf_annotation {st : Source} {L : List Source}
    (h : originOf st L = .annotation) :
    (L = [] ∧ ∃ e, st = .annotation e) ∨ ∃ e, Source.annotation e ∈ L := by
  cases L with
  | nil =>
    left
    refine ⟨rfl, ?_⟩
    cases st with
    | explicit => cases h
    | annotation e => exact ⟨e, rfl⟩
  | cons s rest =>
    right
    cases s with
    | explicit =>
      simp only [originOf] at h
      split at h <;> cases h
    | annotation e => exact ⟨e, List.mem_cons_self⟩

private theorem originOf_mixed {st : Source} {L : List Source} (h : originOf st L = .mixed) :
    ∃ s₁ ∈ L, ∃ s₂ ∈ L, s₁ ≠ s₂ := by
  cases L with
  | nil => cases st <;> cases h
  | cons s rest =>
    cases s with
    | explicit =>
      simp only [originOf] at h
      split at h
      · cases h
      · next hall =>
        obtain ⟨r, hr, hne⟩ := exists_ne_of_not_all hall
        exact ⟨.explicit, List.mem_cons_self, r, hr, fun e => hne e.symm⟩
    | annotation e =>
      simp only [originOf] at h
      split at h
      · cases h
      · split at h
        · cases h
        · next hrest =>
          obtain ⟨r, hr, hne⟩ := exists_ne_of_not_all hrest
          exact ⟨.annotation e, List.mem_cons_self, r, List.mem_cons_of_mem _ hr,
            fun e' => hne e'.symm⟩

end Attachments

/-- Every attachment the cascade leaves a node with is declared. Its name is the name of a
contribution, and every contribution's name is an attachment's. Its Feature type is one a declared
contribution of its name writes. Its origin is truthful: `explicit` only where a declared explicit
contribution of its name exists, `annotation` only where an annotation's expansion by its binding
contributes to it, and `mixed` only where two declared contributions of its name come from
different sources. -/
theorem attachments_declared {I : CascadeInput} {A : OMap Attachment} (h : cascade I = some A) :
    (∀ name, name ∈ A.keys ↔ ∃ c ∈ contributions I, c.name = name) ∧
    ∀ name a, A.get? name = some a →
      (∃ c ∈ contributions I, Declared I c ∧ c.name = name ∧ c.type_ = a.type_) ∧
      (a.origin = .explicit →
        ∃ c ∈ contributions I, Declared I c ∧ c.name = name ∧ c.source = .explicit) ∧
      (a.origin = .annotation →
        ∃ c ∈ contributions I, Declared I c ∧ c.name = name ∧ ∃ e, c.source = .annotation e) ∧
      (a.origin = .mixed →
        ∃ c₁ ∈ contributions I, ∃ c₂ ∈ contributions I, Declared I c₁ ∧ Declared I c₂ ∧
          c₁.name = name ∧ c₂.name = name ∧ c₁.source ≠ c₂.source) := by
  have hm : Merged (contributions I) A := by
    have := merged_foldlM (contributions I) [] OMap.empty A
      ⟨fun name => by simp, fun name a ha => by simp at ha⟩ h
    rwa [List.nil_append] at this
  have hdecl := contributions_declared I
  refine ⟨hm.1, fun name a ha => ?_⟩
  obtain ⟨⟨c, hc, hcn, hct⟩, ⟨cs, hcs, hcsn, hcss⟩, hv, hi⟩ := hm.2 name a ha
  have hsrc : ∀ s ∈ a.sources, ∃ c ∈ contributions I, c.name = name ∧ c.source = s := by
    intro s hs
    unfold Attachment.sources at hs
    rcases List.mem_append.mp hs with hs | hs
    · obtain ⟨⟨k, o⟩, hmem, rfl⟩ := List.mem_map.mp hs
      exact hv k o (OMap.get?_eq_some_iff.mpr hmem)
    · obtain ⟨⟨k, o⟩, hmem, rfl⟩ := List.mem_map.mp hs
      exact hi k o (OMap.get?_eq_some_iff.mpr hmem)
  refine ⟨⟨c, hc, hdecl c hc, hcn, hct⟩, fun he => ?_, fun he => ?_, fun he => ?_⟩
  · rcases originOf_explicit (st := a.stamp) (L := a.sources) he with ⟨_, hst⟩ | hmem
    · exact ⟨cs, hcs, hdecl cs hcs, hcsn, hcss.trans hst⟩
    · obtain ⟨d, hd, hdn, hds⟩ := hsrc _ hmem
      exact ⟨d, hd, hdecl d hd, hdn, hds⟩
  · rcases originOf_annotation (st := a.stamp) (L := a.sources) he with ⟨_, e, hst⟩ | ⟨e, hmem⟩
    · exact ⟨cs, hcs, hdecl cs hcs, hcsn, e, hcss.trans hst⟩
    · obtain ⟨d, hd, hdn, hds⟩ := hsrc _ hmem
      exact ⟨d, hd, hdecl d hd, hdn, e, hds⟩
  · obtain ⟨s₁, h₁, s₂, h₂, hne⟩ := originOf_mixed (st := a.stamp) (L := a.sources) he
    obtain ⟨d₁, hd₁, hn₁, hs₁⟩ := hsrc s₁ h₁
    obtain ⟨d₂, hd₂, hn₂, hs₂⟩ := hsrc s₂ h₂
    exact ⟨d₁, hd₁, d₂, hd₂, hdecl d₁ hd₁, hdecl d₂ hd₂, hn₁, hn₂, by rw [hs₁, hs₂]; exact hne⟩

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
