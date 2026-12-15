-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.Cascade

/-!
# Each attachment leaf comes from a declaring tier, and the narrowest declaring tier wins

`contributions_declared` states that every contribution to a component comes from a declaration
that reaches it, and is an annotation's expansion only where the side table holds its key.
`leaf_traces` states that every leaf of a merged attachment holds what a contribution to it writes
there, with that contribution's provenance, or a default its Feature declares, with none.
`leaf_precedence` states which contribution a leaf comes from: in general, a contribution's leaf is
missing from the merged attachment only where another contribution writing a related leaf outranks
it, or ranks alike and comes later; and where every contribution writes the pillar in one shape, a
leaf comes from the last of the contributions writing it whose rank is greatest. `origin_exact`,
`order_first_sight`, `inject_last_writer` and `type_mismatch_exact` state the attachment's origin,
the order of the attachments, the inject block and the halt. `enumeration_independent` states that
the order the side table and the defaults table are enumerated in does not matter.

## Preconditions

- `TreesWellFormed`: every tree the cascade reads holds each key once in each of its mappings.
- `SpelledOnce` and `DefaultsSpelledOnce`: no leaf of one attachment's pillar is spelled two ways,
  a key holding a dot beside the nested path it spells, among the contributions to the attachment
  and the defaults its Feature declares. The build halts on a violation
  (`attachment-leaf-spelled-two-ways`, E0397), so a build that completes satisfies both.
- `ShapesAgree`, for one half of `leaf_precedence` only: no leaf a contribution to an attachment
  writes in a pillar sits on the path of another leaf written there. No check enforces it.
-/

namespace Cascade

open Flatten (Instance Walked)

/-! ## Preconditions -/

/-- The trees the contributions carry are well formed. -/
structure TreesWellFormed (cs : List Contribution) : Prop where
  /-- Every contribution's `values` and `infra` trees hold each key once in each of their
  mappings, as an ordered map holds its keys and as the record reader refuses otherwise. -/
  trees : ∀ c ∈ cs, c.values.WellFormed ∧ c.infra.WellFormed

/-- The leaves the contributions to the attachment `name` write in the pillar `p` are each spelled
one way. -/
structure SpelledOnce (cs : List Contribution) (name : String) (p : Pillar) : Prop where
  /-- No two different leaf paths the contributions to the attachment write in the pillar join by
  `.` into one spelling: no contribution writes a key holding a dot where one writes the nested path
  that key spells. The build halts
  on it (`attachment-leaf-spelled-two-ways`, E0397). -/
  written : ∀ a ∈ written cs name p, ∀ b ∈ written cs name p,
    Tree.joinPath a = Tree.joinPath b → a = b

/-- The defaults the attachment's Feature declares in the pillar `p` spell no leaf the way a
different leaf written to the attachment is spelled. -/
structure DefaultsSpelledOnce (cs : List Contribution) (name : String) (p : Pillar)
    (defaults : Tree) : Prop where
  /-- A default leaf whose path joins by `.` into the spelling of a leaf path written to the
  attachment is at that path. The build halts on a violation
  (`attachment-leaf-spelled-two-ways`, E0397). -/
  defaults : ∀ a ∈ paths defaults, ∀ b ∈ written cs name p, Tree.joinPath a = Tree.joinPath b → a = b

/-- Every contribution to the attachment `name` writes the pillar `p` in one shape. -/
structure ShapesAgree (cs : List Contribution) (name : String) (p : Pillar) : Prop where
  /-- No leaf path written to the attachment in the pillar begins another one written there: no
  contribution writes a value at `n` where another writes one beneath `n`. No check enforces it. -/
  shapes : ∀ a ∈ written cs name p, ∀ b ∈ written cs name p, Tree.Related a b → a = b

/-! ## Proofs -/

section Proofs

/-! ### Ranks -/

private theorem outranks_iff (s o : ContributionScope) :
    outranks s o = true ↔
      (o.authority < s.authority ∨ (s.authority = o.authority ∧ o.reach < s.reach)) := by
  unfold outranks
  split
  · next h =>
    rw [decide_eq_true_iff]
    constructor
    · intro hr; exact Or.inr ⟨h, hr⟩
    · rintro (h' | ⟨_, h'⟩)
      · omega
      · exact h'
  · next h =>
    rw [decide_eq_true_iff]
    constructor
    · intro h'; exact Or.inl h'
    · rintro (h' | ⟨h', _⟩)
      · exact h'
      · exact absurd h' h

private theorem scope_eq {s o : ContributionScope} (ha : s.authority = o.authority)
    (hr : s.reach = o.reach) : s = o := by
  cases s; cases o; simp only at ha hr; subst ha; subst hr; rfl

private theorem beats_irrefl (c : Contribution) : ¬ Beats c c := by
  rintro (⟨h1, h2⟩ | ⟨_, h⟩)
  · exact h2 h1
  · rw [outranks_iff] at h; omega

private theorem not_beats {a c : Contribution} (h : ¬ Beats a c) : Beats c a ∨ SameRank c a := by
  unfold Beats SameRank at *
  simp only [outranks_iff] at *
  by_cases ha : a.source = .explicit <;> by_cases hc : c.source = .explicit
  · have : ¬ (c.scope.authority < a.scope.authority ∨
        (a.scope.authority = c.scope.authority ∧ c.scope.reach < a.scope.reach)) := by
      intro hh; exact h (Or.inr ⟨by simp [ha, hc], hh⟩)
    by_cases he : c.scope = a.scope
    · exact Or.inr ⟨by simp [ha, hc], he⟩
    · refine Or.inl (Or.inr ⟨by simp [ha, hc], ?_⟩)
      have : ¬ (c.scope.authority = a.scope.authority ∧ c.scope.reach = a.scope.reach) :=
        fun hh => he (scope_eq hh.1 hh.2)
      omega
  · exact absurd (Or.inl ⟨ha, hc⟩) h
  · exact Or.inl (Or.inl ⟨hc, ha⟩)
  · have : ¬ (c.scope.authority < a.scope.authority ∨
        (a.scope.authority = c.scope.authority ∧ c.scope.reach < a.scope.reach)) := by
      intro hh; exact h (Or.inr ⟨by simp [ha, hc], hh⟩)
    by_cases he : c.scope = a.scope
    · exact Or.inr ⟨by simp [ha, hc], he⟩
    · refine Or.inl (Or.inr ⟨by simp [ha, hc], ?_⟩)
      have : ¬ (c.scope.authority = a.scope.authority ∧ c.scope.reach = a.scope.reach) :=
        fun hh => he (scope_eq hh.1 hh.2)
      omega

private theorem beats_trans {a b c : Contribution} (h1 : Beats a b) (h2 : Beats b c) :
    Beats a c := by
  unfold Beats at *
  rw [outranks_iff] at *
  rcases h1 with ⟨ha, hb⟩ | ⟨hab, h1⟩ <;> rcases h2 with ⟨hb', hc⟩ | ⟨hbc, h2⟩
  · exact absurd hb' hb
  · exact Or.inl ⟨ha, fun hc => hb (hbc.mpr hc)⟩
  · exact Or.inl ⟨hab.mpr hb', hc⟩
  · exact Or.inr ⟨hab.trans hbc, by omega⟩

private theorem beats_of_sameRank {a b c : Contribution} (h1 : Beats a b) (h2 : SameRank b c) :
    Beats a c := by
  unfold Beats SameRank at *
  obtain ⟨hbc, hs⟩ := h2
  rcases h1 with ⟨ha, hb⟩ | ⟨hab, h1⟩
  · exact Or.inl ⟨ha, fun hc => hb (hbc.mpr hc)⟩
  · exact Or.inr ⟨hab.trans hbc, by rw [← hs]; exact h1⟩

private theorem not_beats_of_sameRank {c d : Contribution} (h : SameRank d c) : ¬ Beats c d := by
  intro hb
  obtain ⟨hdc, hs⟩ := h
  unfold Beats at hb
  rcases hb with ⟨hc, hd⟩ | ⟨_, hb⟩
  · exact hd (hdc.mpr hc)
  · rw [hs, outranks_iff] at hb; omega

/-! ### Provenance -/

private theorem with_overridden_none (s : ContributionSource) :
    ({ provenanceOf s with overridden := none } : Provenance) = provenanceOf s := by
  cases s <;> rfl

/-- Whether a leaf's recorded provenance beats the incoming contribution, as `contest` asks. -/
private def Blocks (hp : Provenance) (o : Option ContributionScope) (π : Provenance)
    (σ : ContributionScope) : Prop :=
  (hp.origin = "explicit" ∧ π.origin = "annotation") ∨
    (¬ (hp.origin = "annotation" ∧ π.origin = "explicit") ∧ outranks (o.getD ⟨0, 0⟩) σ = true)

private theorem blocks_iff (a c : Contribution) (ov : Option Provenance) :
    Blocks { provenanceOf a.source with overridden := ov } (some a.scope) (provenanceOf c.source)
      c.scope ↔ Beats a c := by
  unfold Blocks Beats
  cases ha : a.source <;> cases hc : c.source <;> simp [provenanceOf]

private theorem contest_none {P : PillarState} {π : Provenance} {σ : ContributionScope} :
    ∀ (hs : List (List String)), contest P π σ hs = none →
      ∃ h ∈ hs, ∃ hp, P.prov.get? (Tree.joinPath h) = some hp ∧ Blocks hp (P.owners h) π σ
  | [], H => by simp [contest] at H
  | h :: hs, H => by
    unfold contest at H
    split at H
    · obtain ⟨h', hm, rest⟩ := contest_none hs H
      exact ⟨h', List.mem_cons_of_mem _ hm, rest⟩
    · next hp hget =>
      split at H
      · next hb => exact ⟨h, List.mem_cons_self, hp, hget, Or.inl hb⟩
      · split at H
        · next hb =>
          cases hr : contest P π σ hs with
          | none =>
            obtain ⟨h', hm, rest⟩ := contest_none hs hr
            exact ⟨h', List.mem_cons_of_mem _ hm, rest⟩
          | some _ => rw [hr] at H; cases H
        · next hb2 =>
          split at H
          · next ho => exact ⟨h, List.mem_cons_self, hp, hget, Or.inr ⟨hb2, ho⟩⟩
          · obtain ⟨h', hm, rest⟩ := contest_none hs H
            exact ⟨h', List.mem_cons_of_mem _ hm, rest⟩

private theorem contest_some {P : PillarState} {π : Provenance} {σ : ContributionScope} :
    ∀ (hs : List (List String)) (s : Option Provenance), contest P π σ hs = some s →
      ∀ h ∈ hs, ∀ hp, P.prov.get? (Tree.joinPath h) = some hp → ¬ Blocks hp (P.owners h) π σ
  | [], _, _, h, hm, _, _ => by cases hm
  | h₀ :: hs, s, H, h, hm, hp, hget => by
    unfold contest at H
    split at H
    · next hnone =>
      rcases List.mem_cons.mp hm with rfl | hm
      · rw [hnone] at hget; cases hget
      · exact contest_some hs s H h hm hp hget
    · next hp₀ hget₀ =>
      split at H
      · cases H
      · next hb1 =>
        split at H
        · next hb2 =>
          cases hr : contest P π σ hs with
          | none => rw [hr] at H; cases H
          | some s' =>
            rcases List.mem_cons.mp hm with rfl | hm
            · rw [hget₀] at hget; cases hget
              rintro (hb | ⟨hb, _⟩)
              · exact hb1 hb
              · exact hb hb2
            · exact contest_some hs s' hr h hm hp hget
        · next hb2 =>
          split at H
          · cases H
          · next ho =>
            rcases List.mem_cons.mp hm with rfl | hm
            · rw [hget₀] at hget; cases hget
              rintro (hb | ⟨_, hb⟩)
              · exact hb1 hb
              · exact ho hb
            · exact contest_some hs s H h hm hp hget

/-! ### Maps written by folds -/

private theorem get?_foldl_set {π : Provenance} :
    ∀ (ls : List (String × Tree)) (M : OMap Provenance) (k : String),
      (ls.foldl (fun m l => m.set l.1 π) M).get? k =
        if k ∈ ls.map Prod.fst then some π else M.get? k
  | [], M, k => by simp
  | l :: ls, M, k => by
    rw [List.foldl_cons, get?_foldl_set ls, OMap.get?_set]
    by_cases h1 : k ∈ ls.map Prod.fst <;> by_cases h2 : k = l.1 <;> simp [h1, h2]

private theorem get?_foldl_delete :
    ∀ (hs : List (List String)) (M : OMap Provenance) (k : String),
      (hs.foldl (fun m h => m.delete (Tree.joinPath h)) M).get? k =
        if k ∈ hs.map Tree.joinPath then none else M.get? k
  | [], M, k => by simp
  | h :: hs, M, k => by
    rw [List.foldl_cons, get?_foldl_delete hs, OMap.get?_delete]
    by_cases h1 : k ∈ hs.map Tree.joinPath <;> by_cases h2 : k = Tree.joinPath h <;> simp [h1, h2]

private theorem lookup_none_of_not_mem {V : Type} {k : String} :
    ∀ {E : List (String × V)}, k ∉ E.map Prod.fst → OMap.lookup k E = none
  | [], _ => rfl
  | (k', v') :: rest, h => by
    simp only [List.map_cons, List.mem_cons, not_or] at h
    unfold OMap.lookup
    rw [ite_eq_right (fun e => h.1 e.symm)]
    exact lookup_none_of_not_mem h.2

private theorem get?_foldl_setKeys :
    ∀ (E : List (String × String)) (base : OMap String) (key : String),
      (E.map Prod.fst).Nodup →
        (E.foldl (fun m kv => m.set kv.1 kv.2) base).get? key = (OMap.lookup key E).or (base.get? key)
  | [], base, key, _ => by simp [OMap.lookup]
  | (k₀, v₀) :: E, base, key, hnd => by
    simp only [List.map_cons, List.nodup_cons] at hnd
    rw [List.foldl_cons, get?_foldl_setKeys E _ key hnd.2, OMap.get?_set]
    have hl : OMap.lookup key ((k₀, v₀) :: E) = if k₀ = key then some v₀ else OMap.lookup key E :=
      rfl
    rw [hl]
    by_cases hk : key = k₀
    · subst hk
      rw [lookup_none_of_not_mem hnd.1]
      simp
    · rw [ite_eq_right hk, ite_eq_right (fun e => hk e.symm)]

/-- One mechanism's keys merged into an inject mapping. -/
private def mechStep (a : Mapping) (me : String × OMap String) : Mapping :=
  a.set me.1 (me.2.entries.foldl (fun m kv => m.set kv.1 kv.2) ((a.get? me.1).getD OMap.empty))

private theorem get?_foldl_mechStep :
    ∀ (E : List (String × OMap String)) (acc : Mapping) (mech : String), (E.map Prod.fst).Nodup →
      (E.foldl mechStep acc).get? mech =
        match OMap.lookup mech E with
        | some keys => some (keys.entries.foldl (fun m kv => m.set kv.1 kv.2)
            ((acc.get? mech).getD OMap.empty))
        | none => acc.get? mech
  | [], acc, mech, _ => by simp [OMap.lookup]
  | (m₀, k₀) :: E, acc, mech, hnd => by
    simp only [List.map_cons, List.nodup_cons] at hnd
    rw [List.foldl_cons, get?_foldl_mechStep E _ mech hnd.2]
    have hl : OMap.lookup mech ((m₀, k₀) :: E) = if m₀ = mech then some k₀ else OMap.lookup mech E :=
      rfl
    rw [hl]
    by_cases hm : mech = m₀
    · subst hm
      rw [lookup_none_of_not_mem hnd.1]
      simp [mechStep]
    · have hstep : (mechStep acc (m₀, k₀)).get? mech = acc.get? mech := by
        simp [mechStep, OMap.get?_set, hm]
      rw [ite_eq_right (fun e => hm e.symm), hstep]

private theorem mergeInject_eq (acc inc : Mapping) :
    mergeInject acc inc = inc.entries.foldl mechStep acc := rfl

private theorem mergeInject_get (acc inc : Mapping) (mech key : String) :
    ((mergeInject acc inc).get? mech).bind (·.get? key) =
      ((inc.get? mech).bind (·.get? key)).or ((acc.get? mech).bind (·.get? key)) := by
  rw [mergeInject_eq, get?_foldl_mechStep _ _ _ inc.distinct]
  show _ = ((OMap.lookup mech inc.entries).bind (·.get? key)).or _
  cases hl : OMap.lookup mech inc.entries with
  | none => simp
  | some keys =>
    simp only [Option.bind_some]
    rw [get?_foldl_setKeys _ _ _ keys.distinct]
    cases ha : acc.get? mech with
    | none => rfl
    | some x => rfl

private theorem mergeInject_keys (acc inc : Mapping) (mech : String) :
    mech ∈ (mergeInject acc inc).keys ↔ mech ∈ acc.keys ∨ mech ∈ inc.keys := by
  rw [OMap.mem_keys_iff_isSome, OMap.mem_keys_iff_isSome, OMap.mem_keys_iff_isSome,
    mergeInject_eq, get?_foldl_mechStep _ _ _ inc.distinct]
  show _ ↔ _ ∨ (OMap.lookup mech inc.entries).isSome = true
  cases OMap.lookup mech inc.entries <;> simp

/-! ### First sight -/

private def fsLoop (acc : List String) (L : List String) : List String :=
  L.foldl (fun acc n => if n ∈ acc then acc else acc ++ [n]) acc

private theorem mem_fsLoop : ∀ (L acc : List String) (n : String),
    n ∈ fsLoop acc L ↔ n ∈ acc ∨ n ∈ L
  | [], acc, n => by simp [fsLoop]
  | x :: L, acc, n => by
    unfold fsLoop
    rw [List.foldl_cons]
    have := mem_fsLoop L (if x ∈ acc then acc else acc ++ [x]) n
    unfold fsLoop at this
    rw [this]
    split
    · next hx =>
      simp only [List.mem_cons]
      constructor
      · rintro (h | h)
        · exact Or.inl h
        · exact Or.inr (Or.inr h)
      · rintro (h | h | h)
        · exact Or.inl h
        · subst h; exact Or.inl hx
        · exact Or.inr h
    · simp only [List.mem_append, List.mem_cons, List.not_mem_nil, or_false]
      constructor
      · rintro ((h | h) | h)
        · exact Or.inl h
        · exact Or.inr (Or.inl h)
        · exact Or.inr (Or.inr h)
      · rintro (h | h | h)
        · exact Or.inl (Or.inl h)
        · exact Or.inl (Or.inr h)
        · exact Or.inr h

private theorem nodup_fsLoop : ∀ (L acc : List String), acc.Nodup → (fsLoop acc L).Nodup
  | [], acc, h => h
  | x :: L, acc, h => by
    unfold fsLoop
    rw [List.foldl_cons]
    have := nodup_fsLoop L (if x ∈ acc then acc else acc ++ [x])
    unfold fsLoop at this
    apply this
    split
    · exact h
    · next hx =>
      rw [List.nodup_append]
      exact ⟨h, by simp, fun a ha b hb => by
        rw [List.mem_singleton] at hb; subst hb; exact fun e => hx (e ▸ ha)⟩

private theorem mem_firstSight (L : List String) (n : String) : n ∈ firstSight L ↔ n ∈ L := by
  have := mem_fsLoop L [] n
  simpa [fsLoop, firstSight] using this

private theorem nodup_firstSight (L : List String) : (firstSight L).Nodup :=
  nodup_fsLoop L [] List.nodup_nil

private theorem firstSight_append (L : List String) (n : String) :
    firstSight (L ++ [n]) = if n ∈ firstSight L then firstSight L else firstSight L ++ [n] := by
  unfold firstSight
  rw [List.foldl_append]
  rfl

/-! ### The contributions to one name -/

private theorem toName_append (P : List Contribution) (c : Contribution) (name : String) :
    toName (P ++ [c]) name = toName P name ++ (if c.name = name then [c] else []) := by
  unfold toName
  rw [List.filter_append]
  by_cases h : c.name = name <;> simp [h]

private theorem mem_toName {P : List Contribution} {name : String} {c : Contribution} :
    c ∈ toName P name ↔ c ∈ P ∧ c.name = name := by
  unfold toName; simp

private theorem toName_eq_nil {P : List Contribution} {name : String} :
    toName P name = [] ↔ ∀ c ∈ P, c.name ≠ name := by
  unfold toName
  rw [List.filter_eq_nil_iff]
  simp

/-! ### What every attachment holds of its contributions -/

/-- The last Feature type a list of contributions names, empty where none names one. -/
private def lastType (L : List Contribution) : String :=
  L.foldl (fun t c => if c.type = "" then t else c.type) ""

private theorem lastType_append (L : List Contribution) (c : Contribution) :
    lastType (L ++ [c]) = if c.type = "" then lastType L else c.type := by
  unfold lastType; rw [List.foldl_append]; rfl

private theorem lastType_loop : ∀ (L : List Contribution) (t₀ : String),
    (L.foldl (fun t c => if c.type = "" then t else c.type) t₀ = t₀ ∧ ∀ c ∈ L, c.type = "") ∨
      ∃ c ∈ L, c.type ≠ "" ∧ L.foldl (fun t c => if c.type = "" then t else c.type) t₀ = c.type
  | [], t₀ => Or.inl ⟨rfl, by simp⟩
  | x :: L, t₀ => by
    rw [List.foldl_cons]
    rcases lastType_loop L (if x.type = "" then t₀ else x.type) with ⟨h, hall⟩ | ⟨c, hc, hne, h⟩
    · by_cases hx : x.type = ""
      · rw [ite_eq_left hx] at h ⊢
        exact Or.inl ⟨h, fun c hc => by
          rcases List.mem_cons.mp hc with rfl | hc
          · exact hx
          · exact hall c hc⟩
      · rw [ite_eq_right hx] at h ⊢
        exact Or.inr ⟨x, List.mem_cons_self, hx, h⟩
    · exact Or.inr ⟨c, List.mem_cons_of_mem _ hc, hne, h⟩

private theorem lastType_cases (L : List Contribution) :
    (lastType L = "" ∧ ∀ c ∈ L, c.type = "") ∨ ∃ c ∈ L, c.type ≠ "" ∧ lastType L = c.type :=
  lastType_loop L ""

/-- No two contributions of a list name different Feature types. -/
private def NoClash (L : List Contribution) : Prop :=
  ∀ c ∈ L, ∀ c' ∈ L, c.type ≠ "" → c'.type ≠ "" → c.type = c'.type

/-- Every provenance a map holds is the provenance of a contribution of `L`, with the expansion it
replaced. -/
private def ProvFrom (L : List Contribution) (M : OMap Provenance) : Prop :=
  ∀ k pr, M.get? k = some pr → ∃ c ∈ L, pr = { provenanceOf c.source with overridden := pr.overridden }

/-- What an attachment holds of the contributions to its name, whatever they write. -/
private structure Weak (L : List Contribution) (h : Held) : Prop where
  ne : L ≠ []
  type : h.type = lastType L
  noClash : NoClash L
  stamp : ∃ c, L.head? = some c ∧ h.origin = (provenanceOf c.source).origin ∧
    h.annotationKey = (provenanceOf c.source).annotationKey ∧
    h.annotationSource = (provenanceOf c.source).annotationSource
  injectKeys : ∀ mech, mech ∈ h.inject.keys ↔ ∃ c ∈ L, mech ∈ c.inject.keys
  injectGet : ∀ mech key, (h.inject.get? mech).bind (·.get? key) = lastInject L mech key
  provValues : ProvFrom L h.values.prov
  provInfra : ProvFrom L h.infra.prov

private theorem lastInject_append (L : List Contribution) (c : Contribution) (mech key : String) :
    lastInject (L ++ [c]) mech key =
      ((c.inject.get? mech).bind (·.get? key)).or (lastInject L mech key) := by
  unfold lastInject; rw [List.foldl_append]; rfl

private theorem provFrom_freshPillar (c : Contribution) (t : Tree) :
    ProvFrom [c] (freshPillar (provenanceOf c.source) c.scope t).prov := by
  intro k pr h
  simp only [freshPillar] at h
  rw [get?_foldl_set] at h
  split at h
  · cases h
    refine ⟨c, List.mem_singleton_self c, ?_⟩
    cases c.source <;> rfl
  · simp at h

private theorem provFrom_mono {L L' : List Contribution} (hL : ∀ c ∈ L, c ∈ L') {M : OMap Provenance}
    (h : ProvFrom L M) : ProvFrom L' M := by
  intro k pr hk
  obtain ⟨c, hc, he⟩ := h k pr hk
  exact ⟨c, hL c hc, he⟩

private theorem provFrom_mergeLeaf {L : List Contribution} {c : Contribution} (hc : c ∈ L)
    {P : PillarState} (hP : ProvFrom L P.prov) (l : List String × Tree) :
    ProvFrom L (mergeLeaf (provenanceOf c.source) c.scope P l).prov := by
  unfold mergeLeaf
  split
  · exact hP
  · next s _ =>
    intro k pr hk
    simp only [take] at hk
    rw [OMap.get?_set] at hk
    split at hk
    · cases hk; exact ⟨c, hc, rfl⟩
    · rw [get?_foldl_delete] at hk
      split at hk
      · cases hk
      · exact hP k pr hk

private theorem provFrom_mergePillar {L : List Contribution} {c : Contribution} (hc : c ∈ L) :
    ∀ (ls : List (List String × Tree)) (P : PillarState), ProvFrom L P.prov →
      ProvFrom L (ls.foldl (mergeLeaf (provenanceOf c.source) c.scope) P).prov
  | [], _, h => h
  | l :: ls, _, h => provFrom_mergePillar hc ls _ (provFrom_mergeLeaf hc h l)

private theorem weak_fresh (c : Contribution) : Weak [c] (fresh c) where
  ne := List.cons_ne_nil _ _
  type := by simp [fresh, lastType]
  noClash := by
    intro a ha b hb _ _
    rw [List.mem_singleton] at ha hb; rw [ha, hb]
  stamp := ⟨c, rfl, rfl, rfl, rfl⟩
  injectKeys := by intro mech; simp [fresh]
  injectGet := by
    intro mech key
    simp only [fresh, lastInject, List.foldl_cons, List.foldl_nil]
    cases (c.inject.get? mech).bind (·.get? key) <;> rfl
  provValues := provFrom_freshPillar c c.values
  provInfra := provFrom_freshPillar c c.infra

private theorem weak_mergeInto {L : List Contribution} {h : Held} {c : Contribution}
    (hw : Weak L h) (hcl : clashes h c = false) : Weak (L ++ [c]) (mergeInto h c) where
  ne := by simp
  type := by
    rw [lastType_append]
    simp only [mergeInto]
    split
    · exact hw.type
    · rfl
  noClash := by
    have hcl' : h.type = "" ∨ c.type = "" ∨ h.type = c.type := by
      unfold clashes at hcl
      by_cases h1 : h.type = "" <;> by_cases h2 : c.type = "" <;> simp_all
    intro a ha b hb hat hbt
    have key : ∀ x ∈ L, x.type ≠ "" → c.type ≠ "" → x.type = c.type := by
      intro x hx hxt hct
      rcases lastType_cases L with ⟨_, hall⟩ | ⟨y, hy, hyt, hlast⟩
      · exact absurd (hall x hx) hxt
      · rw [← hw.type] at hlast
        rcases hcl' with h1 | h1 | h1
        · rw [h1] at hlast; exact absurd hlast.symm hyt
        · exact absurd h1 hct
        · rw [hw.noClash x hx y hy hxt hyt, ← hlast, h1]
    rw [List.mem_append, List.mem_singleton] at ha hb
    rcases ha with ha | rfl <;> rcases hb with hb | rfl
    · exact hw.noClash a ha b hb hat hbt
    · exact key a ha hat hbt
    · exact (key b hb hbt hat).symm
    · rfl
  stamp := by
    obtain ⟨x, hx, h1, h2, h3⟩ := hw.stamp
    refine ⟨x, ?_, h1, h2, h3⟩
    rw [List.head?_append, hx]; rfl
  injectKeys := by
    intro mech
    simp only [mergeInto]
    rw [mergeInject_keys, hw.injectKeys]
    simp only [List.mem_append, List.mem_singleton]
    constructor
    · rintro (⟨x, hx, hm⟩ | hm)
      · exact ⟨x, Or.inl hx, hm⟩
      · exact ⟨c, Or.inr rfl, hm⟩
    · rintro ⟨x, hx | rfl, hm⟩
      · exact Or.inl ⟨x, hx, hm⟩
      · exact Or.inr hm
  injectGet := by
    intro mech key
    simp only [mergeInto]
    rw [mergeInject_get, hw.injectGet, lastInject_append]
  provValues := provFrom_mergePillar (List.mem_append_right _ (List.mem_singleton_self c)) _ _
    (provFrom_mono (fun x hx => List.mem_append_left _ hx) hw.provValues)
  provInfra := provFrom_mergePillar (List.mem_append_right _ (List.mem_singleton_self c)) _ _
    (provFrom_mono (fun x hx => List.mem_append_left _ hx) hw.provInfra)

/-! ### The leaves of one pillar -/

/-- A contribution's tree in the pillar as the merge reads it. -/
private def Pillar.state : Pillar → Held → PillarState
  | .values, h => h.values
  | .infra, h => h.infra

/-- The leaf paths a list of contributions writes in the pillar. -/
private def pathsOf (p : Pillar) (L : List Contribution) : List (List String) :=
  L.flatMap (fun c => paths (p.of c))

/-- The leaf paths of `L` in the pillar are each spelled one way. -/
private def SpelledL (p : Pillar) (L : List Contribution) : Prop :=
  ∀ a ∈ pathsOf p L, ∀ b ∈ pathsOf p L, Tree.joinPath a = Tree.joinPath b → a = b

/-- The trees of `L` in the pillar are well formed. -/
private def WFL (p : Pillar) (L : List Contribution) : Prop :=
  ∀ c ∈ L, Tree.WFEntries (Tree.entriesOf (p.of c))

private theorem mem_pathsOf {p : Pillar} {L : List Contribution} {c : Contribution}
    {l : List String × Tree} (hc : c ∈ L) (hl : l ∈ Tree.flattenLeafSegments (p.of c)) :
    l.1 ∈ pathsOf p L :=
  List.mem_flatMap.mpr ⟨c, hc, List.mem_map_of_mem hl⟩

/-- A pillar holds leaf `l` as contribution `c` wrote it, with `c`'s provenance and scope. -/
private def Holds (P : PillarState) (c : Contribution) (l : List String × Tree) : Prop :=
  l ∈ Tree.entriesLeaves P.tree ∧
    (∃ ov, P.prov.get? (Tree.joinPath l.1) = some { provenanceOf c.source with overridden := ov }) ∧
    P.owners l.1 = some c.scope

/-- A leaf at `r` of contribution `c`, preceded by `A` and followed by `B`, lost to another
contribution writing a related leaf that beats `c`, or ranks alike and follows it. -/
private def Lost (p : Pillar) (A : List Contribution) (c : Contribution) (B : List Contribution)
    (r : List String) : Prop :=
  ∃ d ∈ A ++ B, ∃ q ∈ paths (p.of d), Tree.Related r q ∧ (Beats d c ∨ (SameRank d c ∧ d ∈ B))

/-- What a pillar holds of the contributions `L` to its attachment. -/
private structure Strong (p : Pillar) (L : List Contribution) (P : PillarState) : Prop where
  wf : Tree.WFEntries P.tree
  held : ∀ l ∈ Tree.entriesLeaves P.tree,
    ∃ c ∈ L, l ∈ Tree.flattenLeafSegments (p.of c) ∧ Holds P c l
  keys : ∀ k ∈ P.prov.keys, ∃ l ∈ Tree.entriesLeaves P.tree, Tree.joinPath l.1 = k
  each : ∀ A c B, L = A ++ c :: B → ∀ l ∈ Tree.flattenLeafSegments (p.of c),
    Holds P c l ∨ Lost p A c B l.1

/-- What a pillar holds while the leaves `done` of contribution `c`, following `L`, merge in. -/
private structure Mid (p : Pillar) (L : List Contribution) (c : Contribution)
    (done : List (List String × Tree)) (P : PillarState) : Prop where
  wf : Tree.WFEntries P.tree
  held : ∀ l ∈ Tree.entriesLeaves P.tree,
    ∃ d ∈ L ++ [c], l ∈ Tree.flattenLeafSegments (p.of d) ∧ Holds P d l
  keys : ∀ k ∈ P.prov.keys, ∃ l ∈ Tree.entriesLeaves P.tree, Tree.joinPath l.1 = k
  each : ∀ A d B, L = A ++ d :: B → ∀ l ∈ Tree.flattenLeafSegments (p.of d),
    Holds P d l ∨ Lost p A d (B ++ [c]) l.1
  mine : ∀ l ∈ done, Holds P c l ∨
    ∃ d ∈ L, ∃ q ∈ paths (p.of d), Tree.Related l.1 q ∧ Beats d c

private theorem state_fresh (p : Pillar) (c : Contribution) :
    p.state (fresh c) = freshPillar (provenanceOf c.source) c.scope (p.of c) := by
  cases p <;> rfl

private theorem state_mergeInto (p : Pillar) (h : Held) (c : Contribution) :
    p.state (mergeInto h c) = mergePillar (provenanceOf c.source) c.scope (p.state h) (p.of c) := by
  cases p <;> rfl

private theorem mem_overlapping {held : List (List String)} {q h : List String} :
    h ∈ overlapping held q ↔ h ∈ held ∧ Tree.Related h q ∧ h ≠ q := by
  unfold overlapping
  rw [List.mem_filter]
  simp only [Bool.and_eq_true, bne_iff_ne, ne_eq, Bool.or_eq_true, List.isPrefixOf_iff_prefix]
  constructor
  · rintro ⟨hm, hl, hp⟩
    exact ⟨hm, hp, fun e => hl (by rw [e])⟩
  · rintro ⟨hm, hp, hne⟩
    refine ⟨hm, fun hl => hne ?_, hp⟩
    rcases hp with hp | hp
    · exact hp.eq_of_length hl
    · exact (hp.eq_of_length hl.symm).symm

private theorem mem_contested {P : PillarState} {q h : List String} :
    h ∈ contested P q ↔ h ∈ heldPaths P ∧ Tree.Related h q := by
  unfold contested
  split
  · next hc =>
    rw [List.mem_cons, mem_overlapping]
    constructor
    · rintro (rfl | ⟨hm, hr, _⟩)
      · exact ⟨List.contains_iff_mem.mp hc, Tree.related_refl _⟩
      · exact ⟨hm, hr⟩
    · rintro ⟨hm, hr⟩
      by_cases he : h = q
      · exact Or.inl he
      · exact Or.inr ⟨hm, hr, he⟩
  · next hc =>
    rw [mem_overlapping]
    constructor
    · rintro ⟨hm, hr, _⟩; exact ⟨hm, hr⟩
    · rintro ⟨hm, hr⟩
      refine ⟨hm, hr, fun he => hc ?_⟩
      rw [← he]; exact List.contains_iff_mem.mpr hm

private theorem mem_heldPaths {P : PillarState} {h : List String} :
    h ∈ heldPaths P ↔ ∃ l ∈ Tree.entriesLeaves P.tree, l.1 = h := by
  unfold heldPaths; rw [List.mem_map]

/-- The provenance and owner of a leaf no write at `q` relates to are left as they were. -/
private theorem take_keeps {π : Provenance} {σ : ContributionScope} {P : PillarState}
    {q : List String} {v : Tree} {s : Option Provenance} {r : List String} {W : List (List String)}
    (hS : ∀ a ∈ W, ∀ b ∈ W, Tree.joinPath a = Tree.joinPath b → a = b)
    (hheld : ∀ h ∈ heldPaths P, h ∈ W) (hq : q ∈ W) (hr : r ∈ W) (hnr : ¬ Tree.Related r q) :
    (take π σ P (q, v) s).prov.get? (Tree.joinPath r) = P.prov.get? (Tree.joinPath r) ∧
      (take π σ P (q, v) s).owners r = P.owners r := by
  have hrq : r ≠ q := fun e => hnr (e ▸ Tree.related_refl _)
  have hover : r ∉ overlapping (heldPaths P) q := fun hm => hnr (mem_overlapping.mp hm).2.1
  constructor
  · simp only [take]
    rw [OMap.get?_set_ne (fun e => hrq (hS r hr q hq e)), get?_foldl_delete]
    rw [ite_eq_right]
    intro hm
    obtain ⟨h, hh, he⟩ := List.mem_map.mp hm
    have hhr := hS h (hheld h (mem_overlapping.mp hh).1) r hr he
    exact hnr (hhr ▸ (mem_overlapping.mp hh).2.1)
  · simp only [take]
    rw [ite_eq_right hrq, ite_eq_right hover]

private theorem mid_step {p : Pillar} {L : List Contribution} {c : Contribution}
    {done : List (List String × Tree)} {P : PillarState} {l : List String × Tree}
    (hS : SpelledL p (L ++ [c])) (hM : Mid p L c done P)
    (hl : l ∈ Tree.flattenLeafSegments (p.of c)) (hdone : ∀ a ∈ done, a ∈ Tree.flattenLeafSegments (p.of c))
    (hfree : ∀ a ∈ done, ¬ Tree.Related a.1 l.1) :
    Mid p L c (done ++ [l]) (mergeLeaf (provenanceOf c.source) c.scope P l) := by
  obtain ⟨q, v⟩ := l
  have hcL : c ∈ L ++ [c] := List.mem_append_right _ (List.mem_singleton_self c)
  have hq : q ≠ [] := Tree.ne_nil_of_mem_entriesLeaves hl
  have hv : Tree.isLeafValue v = true := Tree.isLeafValue_of_mem_entriesLeaves _ hl
  have hqW : q ∈ pathsOf p (L ++ [c]) := mem_pathsOf hcL hl
  have hheld : ∀ h ∈ heldPaths P, h ∈ pathsOf p (L ++ [c]) := by
    intro h hh
    obtain ⟨l', hl', rfl⟩ := mem_heldPaths.mp hh
    obtain ⟨d, hd, hld, _⟩ := hM.held l' hl'
    exact mem_pathsOf hd hld
  -- the owner of a contested leaf, as `Holds` records it
  have hholder : ∀ h ∈ contested P q, ∀ hp, P.prov.get? (Tree.joinPath h) = some hp →
      ∃ d ∈ L ++ [c], h ∈ paths (p.of d) ∧ Tree.Related h q ∧
        ∃ ov, hp = { provenanceOf d.source with overridden := ov } ∧ P.owners h = some d.scope := by
    intro h hh hp hget
    obtain ⟨hhp, hrel⟩ := mem_contested.mp hh
    obtain ⟨l', hl', rfl⟩ := mem_heldPaths.mp hhp
    obtain ⟨d, hd, hld, ⟨_, ⟨ov, hprov⟩, how⟩⟩ := hM.held l' hl'
    rw [hprov] at hget
    exact ⟨d, hd, List.mem_map_of_mem hld, hrel, ov, (Option.some.inj hget).symm, how⟩
  unfold mergeLeaf
  split
  · -- a contested leaf beats the incoming one: the pillar stays as it is
    next hnone =>
    refine ⟨hM.wf, hM.held, hM.keys, hM.each, fun a ha => ?_⟩
    rcases List.mem_append.mp ha with ha | ha
    · exact hM.mine a ha
    · rw [List.mem_singleton] at ha
      subst ha
      right
      obtain ⟨h, hh, hp, hget, hb⟩ := contest_none _ hnone
      obtain ⟨d, hd, hdp, hrel, ov, rfl, how⟩ := hholder h hh hp hget
      rw [how, blocks_iff] at hb
      rcases List.mem_append.mp hd with hd | hd
      · exact ⟨d, hd, h, hdp, Tree.related_comm.mp hrel, hb⟩
      · rw [List.mem_singleton] at hd; subst hd; exact absurd hb (beats_irrefl _)
  · -- no contested leaf beats it: it is written
    next s hsome =>
    have hset := fun (l' : List String × Tree) => Tree.mem_setAt hv q (l := l') hq hM.wf
    have hkeep := fun {r : List String} (hr : r ∈ pathsOf p (L ++ [c])) (hnr : ¬ Tree.Related r q) =>
      take_keeps (π := provenanceOf c.source) (σ := c.scope) (v := v) (s := s) hS hheld hqW hr hnr
    have hholds_new : Holds (take (provenanceOf c.source) c.scope P (q, v) s) c (q, v) := by
      refine ⟨(hset (q, v)).mpr (Or.inl rfl), ⟨s, by simp [take]⟩, by simp [take]⟩
    have hholds_keep : ∀ d (l' : List String × Tree), l'.1 ∈ pathsOf p (L ++ [c]) →
        ¬ Tree.Related l'.1 q → Holds P d l' →
          Holds (take (provenanceOf c.source) c.scope P (q, v) s) d l' := by
      intro d l' hw hnr ⟨hin, hprov, how⟩
      obtain ⟨hk1, hk2⟩ := hkeep hw hnr
      exact ⟨(hset l').mpr (Or.inr ⟨hin, hnr⟩), by rw [hk1]; exact hprov, by rw [hk2]; exact how⟩
    refine ⟨Tree.wf_setAt (Tree.wf_of_isLeafValue hv) q hM.wf, ?_, ?_, ?_, ?_⟩
    · -- held
      intro l' hl'
      rcases (hset l').mp hl' with rfl | ⟨hin, hnr⟩
      · exact ⟨c, hcL, hl, hholds_new⟩
      · obtain ⟨d, hd, hld, hh⟩ := hM.held l' hin
        exact ⟨d, hd, hld, hholds_keep d l' (mem_pathsOf hd hld) hnr hh⟩
    · -- keys
      intro k hk
      simp only [take] at hk
      rw [OMap.mem_keys_set] at hk
      rcases hk with rfl | hk
      · exact ⟨(q, v), (hset (q, v)).mpr (Or.inl rfl), rfl⟩
      · rw [OMap.mem_keys_iff_isSome, get?_foldl_delete] at hk
        split at hk
        · simp at hk
        · next hnot =>
          rw [← OMap.mem_keys_iff_isSome] at hk
          obtain ⟨l', hl', rfl⟩ := hM.keys k hk
          by_cases hr : Tree.Related l'.1 q
          · by_cases he : l'.1 = q
            · exact ⟨(q, v), (hset (q, v)).mpr (Or.inl rfl), by rw [he]⟩
            · exact absurd (List.mem_map_of_mem (mem_overlapping.mpr
                ⟨mem_heldPaths.mpr ⟨l', hl', rfl⟩, hr, he⟩)) hnot
          · exact ⟨l', (hset l').mpr (Or.inr ⟨hl', hr⟩), rfl⟩
    · -- each
      intro A d B hL l' hl'
      rcases hM.each A d B hL l' hl' with hh | hlost
      · have hdL : d ∈ L := by rw [hL]; exact List.mem_append_right _ List.mem_cons_self
        have hw : l'.1 ∈ pathsOf p (L ++ [c]) := mem_pathsOf (List.mem_append_left _ hdL) hl'
        by_cases hr : Tree.Related l'.1 q
        · right
          obtain ⟨hin, ⟨ov, hprov⟩, how⟩ := hh
          have hcont : l'.1 ∈ contested P q :=
            mem_contested.mpr ⟨mem_heldPaths.mpr ⟨l', hin, rfl⟩, hr⟩
          have hnb := contest_some _ s hsome l'.1 hcont _ hprov
          rw [how, blocks_iff] at hnb
          refine ⟨c, List.mem_append_right _ (List.mem_append_right _ (List.mem_singleton_self c)),
            q, List.mem_map_of_mem hl, hr, ?_⟩
          rcases not_beats hnb with hb | hsr
          · exact Or.inl hb
          · exact Or.inr ⟨hsr, List.mem_append_right _ (List.mem_singleton_self c)⟩
        · exact Or.inl (hholds_keep d l' hw hr hh)
      · exact Or.inr hlost
    · -- mine
      intro a ha
      rcases List.mem_append.mp ha with ha | ha
      · have hnr : ¬ Tree.Related a.1 q := hfree a ha
        rcases hM.mine a ha with hh | hb
        · exact Or.inl (hholds_keep c a (mem_pathsOf hcL (hdone a ha)) hnr hh)
        · exact Or.inr hb
      · rw [List.mem_singleton] at ha; subst ha; exact Or.inl hholds_new

private theorem mid_fold {p : Pillar} {L : List Contribution} {c : Contribution}
    (hS : SpelledL p (L ++ [c])) (hW : Tree.WFEntries (Tree.entriesOf (p.of c))) :
    ∀ (rest done : List (List String × Tree)) (P : PillarState),
      done ++ rest = Tree.flattenLeafSegments (p.of c) → Mid p L c done P →
        Mid p L c (Tree.flattenLeafSegments (p.of c))
          (rest.foldl (mergeLeaf (provenanceOf c.source) c.scope) P)
  | [], done, P, hsplit, hM => by
    rw [List.append_nil] at hsplit; rw [← hsplit]; exact hM
  | l :: rest, done, P, hsplit, hM => by
    have hpw := Tree.pairwise_entriesLeaves _ hW
    rw [show Tree.entriesLeaves (Tree.entriesOf (p.of c)) = done ++ l :: rest from hsplit.symm,
      List.pairwise_append] at hpw
    have hl : l ∈ Tree.flattenLeafSegments (p.of c) := by
      rw [← hsplit]; exact List.mem_append_right _ List.mem_cons_self
    have hdone : ∀ a ∈ done, a ∈ Tree.flattenLeafSegments (p.of c) := by
      intro a ha; rw [← hsplit]; exact List.mem_append_left _ ha
    have hfree : ∀ a ∈ done, ¬ Tree.Related a.1 l.1 :=
      fun a ha => hpw.2.2 a ha l List.mem_cons_self
    rw [List.foldl_cons]
    exact mid_fold hS hW rest (done ++ [l]) _ (by rw [List.append_assoc]; exact hsplit)
      (mid_step hS hM hl hdone hfree)

private theorem split_snoc {L A B : List Contribution} {c d : Contribution}
    (h : A ++ d :: B = L ++ [c]) :
    (A = L ∧ d = c ∧ B = []) ∨ ∃ B', B = B' ++ [c] ∧ L = A ++ d :: B' := by
  rcases List.eq_nil_or_concat B with rfl | ⟨B', x, rfl⟩
  · obtain ⟨h1, h2⟩ := List.append_inj' h rfl
    exact Or.inl ⟨h1, (List.cons.inj h2).1, rfl⟩
  · rw [List.concat_eq_append, ← List.cons_append, ← List.append_assoc] at h
    obtain ⟨h1, h2⟩ := List.append_inj' h rfl
    exact Or.inr ⟨B', by rw [List.concat_eq_append, (List.cons.inj h2).1], h1.symm⟩

private theorem strong_mergePillar {p : Pillar} {L : List Contribution} {c : Contribution}
    {P : PillarState} (hS : SpelledL p (L ++ [c])) (hW : Tree.WFEntries (Tree.entriesOf (p.of c)))
    (hP : Strong p L P) :
    Strong p (L ++ [c]) (mergePillar (provenanceOf c.source) c.scope P (p.of c)) := by
  have hstart : Mid p L c [] P :=
    { wf := hP.wf
      held := fun l hl => by
        obtain ⟨d, hd, hld, hh⟩ := hP.held l hl
        exact ⟨d, List.mem_append_left _ hd, hld, hh⟩
      keys := hP.keys
      each := fun A d B hL l hl => by
        rcases hP.each A d B hL l hl with hh | ⟨e, he, q, hq, hr, hb⟩
        · exact Or.inl hh
        · refine Or.inr ⟨e, ?_, q, hq, hr, ?_⟩
          · rcases List.mem_append.mp he with he | he
            · exact List.mem_append_left _ he
            · exact List.mem_append_right _ (List.mem_append_left _ he)
          · rcases hb with hb | ⟨hsr, hB⟩
            · exact Or.inl hb
            · exact Or.inr ⟨hsr, List.mem_append_left _ hB⟩
      mine := fun _ h => by cases h }
  have hend := mid_fold hS hW (Tree.flattenLeafSegments (p.of c)) [] P rfl hstart
  refine ⟨hend.wf, hend.held, hend.keys, fun A d B hL l hl => ?_⟩
  rcases split_snoc hL.symm with ⟨rfl, rfl, rfl⟩ | ⟨B', rfl, hL'⟩
  · rcases hend.mine l hl with hh | ⟨e, he, q, hq, hr, hb⟩
    · exact Or.inl hh
    · exact Or.inr ⟨e, by rw [List.append_nil]; exact he, q, hq, hr, Or.inl hb⟩
  · exact hend.each A d B' hL' l hl

private theorem strong_fresh (p : Pillar) (c : Contribution)
    (hW : Tree.WFEntries (Tree.entriesOf (p.of c))) :
    Strong p [c] (freshPillar (provenanceOf c.source) c.scope (p.of c)) := by
  have hholds : ∀ l ∈ Tree.flattenLeafSegments (p.of c),
      Holds (freshPillar (provenanceOf c.source) c.scope (p.of c)) c l := by
    intro l hl
    refine ⟨hl, ⟨none, ?_⟩, ?_⟩
    · simp only [freshPillar]
      rw [get?_foldl_set, ite_eq_left (by
        unfold Tree.flattenLeaves; rw [List.map_map]; exact List.mem_map_of_mem hl),
        with_overridden_none]
    · simp only [freshPillar]
      rw [ite_eq_left]
      exact List.any_eq_true.mpr ⟨l, hl, by simp⟩
  refine ⟨hW, fun l hl => ⟨c, List.mem_singleton_self c, hl, hholds l hl⟩, ?_, ?_⟩
  · intro k hk
    simp only [freshPillar] at hk
    rw [OMap.mem_keys_iff_isSome, get?_foldl_set] at hk
    split at hk
    · next hm =>
      unfold Tree.flattenLeaves at hm
      rw [List.map_map] at hm
      obtain ⟨l, hl, rfl⟩ := List.mem_map.mp hm
      exact ⟨l, hl, rfl⟩
    · simp at hk
  · intro A d B hL l hl
    have : A = [] ∧ d = c ∧ B = [] := by
      cases A with
      | nil => exact ⟨rfl, (List.cons.inj hL).1.symm, (List.cons.inj hL).2.symm⟩
      | cons x A' => simp at hL
    obtain ⟨rfl, rfl, rfl⟩ := this
    exact Or.inl (hholds l hl)

/-! ### The fold over every contribution -/

/-- What the fold's attachments hold of the contributions `P` folded so far. -/
private structure Tracked (P : List Contribution) (m : OMap Held) : Prop where
  keys : m.keys = firstSight (P.map (·.name))
  absent : ∀ name, m.get? name = none ↔ toName P name = []
  weak : ∀ name h, m.get? name = some h → Weak (toName P name) h
  strong : ∀ name h (p : Pillar), m.get? name = some h → WFL p (toName P name) →
    SpelledL p (toName P name) → Strong p (toName P name) (p.state h)

private theorem tracked_nil : Tracked [] OMap.empty where
  keys := rfl
  absent := by intro name; simp [toName]
  weak := by intro name h hh; simp at hh
  strong := by intro name h p hh; simp at hh

private theorem wfl_init {p : Pillar} {L : List Contribution} {c : Contribution}
    (h : WFL p (L ++ [c])) : WFL p L := fun d hd => h d (List.mem_append_left _ hd)

private theorem spelled_init {p : Pillar} {L : List Contribution} {c : Contribution}
    (h : SpelledL p (L ++ [c])) : SpelledL p L := by
  intro a ha b hb
  have hsub : ∀ x ∈ pathsOf p L, x ∈ pathsOf p (L ++ [c]) := by
    intro x hx; unfold pathsOf at *; rw [List.flatMap_append]; exact List.mem_append_left _ hx
  exact h a (hsub a ha) b (hsub b hb)

private theorem tracked_step {P : List Contribution} {m m' : OMap Held} {c : Contribution}
    (hT : Tracked P m) (h : mergeContribution m c = some m') : Tracked (P ++ [c]) m' := by
  -- the merge writes the contribution's name, and nothing else
  have hX : ∃ X, m' = m.set c.name X ∧ (m.get? c.name = none → X = fresh c) ∧
      ∀ hold, m.get? c.name = some hold → clashes hold c = false ∧ X = mergeInto hold c := by
    unfold mergeContribution at h
    cases hg : m.get? c.name with
    | none =>
      rw [hg] at h; cases h
      exact ⟨fresh c, rfl, fun _ => rfl, fun _ hh => by cases hh⟩
    | some hold =>
      rw [hg] at h
      simp only at h
      by_cases hcl : clashes hold c = true
      · rw [ite_eq_left hcl] at h; cases h
      · rw [ite_eq_right hcl] at h; cases h
        refine ⟨mergeInto hold c, rfl, fun hh => (by cases hh), fun h' hh => ?_⟩
        cases hh
        exact ⟨by simpa using hcl, rfl⟩
  obtain ⟨X, rfl, hfresh, hmerge⟩ := hX
  have hget : ∀ name, (m.set c.name X).get? name = if name = c.name then some X else m.get? name :=
    fun name => OMap.get?_set
  refine ⟨?_, ?_, ?_, ?_⟩
  · -- keys
    simp only [List.map_append, List.map_cons, List.map_nil]
    rw [firstSight_append, ← hT.keys]
    by_cases hk : c.name ∈ m.keys
    · rw [OMap.keys_set_mem hk, ite_eq_left hk]
    · rw [OMap.keys_set_not_mem hk, ite_eq_right hk]
  · -- absent
    intro name
    rw [hget, toName_append]
    by_cases hn : name = c.name
    · rw [ite_eq_left hn, ite_eq_left hn.symm]; simp
    · rw [ite_eq_right hn, ite_eq_right (fun e => hn e.symm), List.append_nil]; exact hT.absent name
  · -- weak
    intro name hold hh
    rw [hget] at hh
    rw [toName_append]
    by_cases hn : name = c.name
    · rw [ite_eq_left hn] at hh; cases hh
      rw [ite_eq_left hn.symm]
      subst hn
      cases hg : m.get? c.name with
      | none =>
        rw [hfresh hg, (hT.absent c.name).mp hg, List.nil_append]
        exact weak_fresh c
      | some old =>
        obtain ⟨hcl, rfl⟩ := hmerge old hg
        exact weak_mergeInto (hT.weak c.name old hg) hcl
    · rw [ite_eq_right hn] at hh
      rw [ite_eq_right (fun e => hn e.symm), List.append_nil]
      exact hT.weak name hold hh
  · -- strong
    intro name hold p hh hwf hsp
    rw [hget] at hh
    rw [toName_append] at hwf hsp ⊢
    by_cases hn : name = c.name
    · rw [ite_eq_left hn] at hh; cases hh
      rw [ite_eq_left hn.symm] at hwf hsp ⊢
      subst hn
      have hWc : Tree.WFEntries (Tree.entriesOf (p.of c)) :=
        hwf c (List.mem_append_right _ (List.mem_singleton_self c))
      cases hg : m.get? c.name with
      | none =>
        rw [hfresh hg, (hT.absent c.name).mp hg, List.nil_append, state_fresh]
        exact strong_fresh p c hWc
      | some old =>
        obtain ⟨_, rfl⟩ := hmerge old hg
        rw [state_mergeInto]
        exact strong_mergePillar hsp hWc
          (hT.strong c.name old p hg (wfl_init hwf) (spelled_init hsp))
    · rw [ite_eq_right hn] at hh
      rw [ite_eq_right (fun e => hn e.symm), List.append_nil] at hwf hsp ⊢
      exact hT.strong name hold p hh hwf hsp

private theorem tracked_foldlM :
    ∀ (L P : List Contribution) (m m' : OMap Held), Tracked P m →
      L.foldlM mergeContribution m = some m' → Tracked (P ++ L) m'
  | [], P, m, m', hT, h => by
    simp only [List.foldlM_nil] at h
    cases h; rw [List.append_nil]; exact hT
  | c :: L, P, m, m', hT, h => by
    rw [List.foldlM_cons] at h
    cases hc : mergeContribution m c with
    | none => rw [hc] at h; cases h
    | some m₁ =>
      rw [hc] at h
      have := tracked_foldlM L (P ++ [c]) m₁ m' (tracked_step hT hc) h
      rwa [List.append_assoc, List.singleton_append] at this

private theorem run_some {cs : List Contribution} {D : OMap FeatureDefaults} {A : OMap CascadeEntry}
    (h : run cs D = some A) :
    ∃ m, Tracked cs m ∧ A = m.map (fun _ h => entryOf D h) := by
  unfold run at h
  cases hf : cs.foldlM mergeContribution OMap.empty with
  | none => rw [hf] at h; cases h
  | some m =>
    rw [hf] at h; cases h
    have := tracked_foldlM cs [] OMap.empty m tracked_nil hf
    rw [List.nil_append] at this
    exact ⟨m, this, rfl⟩

private theorem entry_some {m : OMap Held} {D : OMap FeatureDefaults} {name : String}
    {e : CascadeEntry} (he : (m.map (fun _ h => entryOf D h)).get? name = some e) :
    ∃ h, m.get? name = some h ∧ e = entryOf D h := by
  rw [OMap.get?_map] at he
  cases hg : m.get? name with
  | none => rw [hg] at he; cases he
  | some h => rw [hg] at he; cases he; exact ⟨h, rfl, rfl⟩

/-- Two contributions of one name write different Feature types. -/
private def Clash (Q : List Contribution) : Prop :=
  ∃ c ∈ Q, ∃ c' ∈ Q, c.name = c'.name ∧ c.type ≠ "" ∧ c'.type ≠ "" ∧ c.type ≠ c'.type

private theorem not_clash {P : List Contribution} {m : OMap Held} (hT : Tracked P m) :
    ¬ Clash P := by
  rintro ⟨c, hc, c', hc', hn, ht, ht', hne⟩
  have hin : c ∈ toName P c.name := mem_toName.mpr ⟨hc, rfl⟩
  have hin' : c' ∈ toName P c.name := mem_toName.mpr ⟨hc', hn.symm⟩
  cases hg : m.get? c.name with
  | none =>
    rw [(hT.absent c.name).mp hg] at hin; cases hin
  | some h => exact hne ((hT.weak c.name h hg).noClash c hin c' hin' ht ht')

private theorem foldlM_none_iff :
    ∀ (L P : List Contribution) (m : OMap Held), Tracked P m →
      (L.foldlM mergeContribution m = none ↔ Clash (P ++ L))
  | [], P, m, hT => by
    simp only [List.foldlM_nil, List.append_nil]
    exact ⟨fun h => (by cases h), fun h => absurd h (not_clash hT)⟩
  | c :: L, P, m, hT => by
    rw [List.foldlM_cons]
    cases hc : mergeContribution m c with
    | none =>
      refine iff_of_true rfl ?_
      unfold mergeContribution at hc
      cases hg : m.get? c.name with
      | none => rw [hg] at hc; cases hc
      | some h =>
        rw [hg] at hc
        simp only at hc
        by_cases hcl : clashes h c = true
        · unfold clashes at hcl
          simp only [Bool.and_eq_true, bne_iff_ne, ne_eq] at hcl
          obtain ⟨⟨h1, h2⟩, h3⟩ := hcl
          have hw := hT.weak c.name h hg
          rcases lastType_cases (toName P c.name) with ⟨hl, _⟩ | ⟨c', hc', _, hl⟩
          · exact absurd (hw.type.trans hl) h1
          · obtain ⟨hc'P, hc'n⟩ := mem_toName.mp hc'
            refine ⟨c', List.mem_append_left _ hc'P, c, List.mem_append_right _ List.mem_cons_self,
              hc'n, ?_, h2, ?_⟩
            · rw [← hl, ← hw.type]; exact h1
            · rw [← hl, ← hw.type]; exact h3
        · rw [ite_eq_right hcl] at hc; cases hc
    | some m₁ =>
      show L.foldlM mergeContribution m₁ = none ↔ _
      rw [foldlM_none_iff L (P ++ [c]) m₁ (tracked_step hT hc), List.append_assoc,
        List.singleton_append]

/-! ### Defaults and origin -/

private theorem merged_entry (p : Pillar) (D : OMap FeatureDefaults) (h : Held) :
    p.merged (entryOf D h) = fillPillar (p.state h).tree (p.defaults (defaultsOf D h.type)) := by
  cases p <;> rfl

private theorem provenance_entry (p : Pillar) (D : OMap FeatureDefaults) (h : Held) :
    p.provenance (entryOf D h) = (p.state h).prov := by
  cases p <;> rfl

private theorem provFrom_state {L : List Contribution} {h : Held} (hw : Weak L h) (p : Pillar) :
    ProvFrom L (p.state h).prov := by
  cases p
  · exact hw.provValues
  · exact hw.provInfra

private theorem fillPillar_keeps {T : List (String × Tree)} {d : Tree} {l : List String × Tree}
    (hl : l ∈ Tree.entriesLeaves T) : l ∈ Tree.flattenLeafSegments (fillPillar T d) := by
  unfold fillPillar
  split
  · exact hl
  · exact Tree.mergeDefaults_keeps hl

private theorem mem_fillPillar {T : List (String × Tree)} {d : Tree} {l : List String × Tree}
    (hw : Tree.WFEntries T) (hl : l ∈ Tree.flattenLeafSegments (fillPillar T d)) :
    l ∈ Tree.entriesLeaves T ∨
      (l ∈ Tree.flattenLeafSegments d ∧
        ∀ s ∈ (Tree.entriesLeaves T).map Prod.fst, ¬ Tree.Related l.1 s) := by
  unfold fillPillar at hl
  split at hl
  · exact Or.inl hl
  · exact Tree.mem_mergeDefaults (author := .mapping T) (defaults := d) hw hl

private theorem deriveOrigin_spec (ps : List Provenance) (hne : ps ≠ []) :
    ((deriveOrigin ps).1 = "explicit" ↔ ∀ p ∈ ps, p.origin = "explicit") ∧
    ((deriveOrigin ps).1 = "annotation" ↔ ∃ side key source, ∀ p ∈ ps, p.origin = "annotation" ∧
      p.side = side ∧ p.annotationKey = key ∧ p.annotationSource = source) ∧
    ((deriveOrigin ps).1 = "annotation" → ∀ p ∈ ps,
      p.annotationKey = (deriveOrigin ps).2.1 ∧ p.annotationSource = (deriveOrigin ps).2.2) ∧
    ((deriveOrigin ps).1 ≠ "annotation" → (deriveOrigin ps).2.1 = "" ∧ (deriveOrigin ps).2.2 = "") ∧
    ((deriveOrigin ps).1 = "mixed" ↔
      (deriveOrigin ps).1 ≠ "explicit" ∧ (deriveOrigin ps).1 ≠ "annotation") := by
  obtain ⟨p, ps', rfl⟩ := List.exists_cons_of_ne_nil hne
  simp only [deriveOrigin]
  by_cases hall : (p :: ps').all (fun q => q.origin == "explicit") = true
  · have hall' := List.all_eq_true.mp hall
    simp only [beq_iff_eq] at hall'
    rw [ite_eq_left hall]
    refine ⟨⟨fun _ => hall', fun _ => rfl⟩, ⟨fun h => by simp at h, ?_⟩, fun h => by simp at h,
      fun _ => ⟨rfl, rfl⟩, by simp⟩
    rintro ⟨side, key, source, hs⟩
    have h1 := (hs p List.mem_cons_self).1
    rw [hall' p List.mem_cons_self] at h1
    simp at h1
  · rw [ite_eq_right hall]
    have hnall : ¬ ∀ q ∈ p :: ps', q.origin = "explicit" := by
      intro h; apply hall; rw [List.all_eq_true]; intro q hq; simp [h q hq]
    by_cases hann : (p :: ps').all (fun q => q.origin == "annotation" && q.side == p.side &&
        q.annotationKey == p.annotationKey && q.annotationSource == p.annotationSource) = true
    · have hann' := List.all_eq_true.mp hann
      simp only [Bool.and_eq_true, beq_iff_eq] at hann'
      rw [ite_eq_left hann]
      refine ⟨⟨fun h => by simp at h, fun h => absurd h hnall⟩,
        ⟨fun _ => ⟨p.side, p.annotationKey, p.annotationSource, fun q hq => by
          obtain ⟨⟨⟨h1, h2⟩, h3⟩, h4⟩ := hann' q hq; exact ⟨h1, h2, h3, h4⟩⟩, fun _ => rfl⟩,
        fun _ q hq => by obtain ⟨⟨⟨_, _⟩, h3⟩, h4⟩ := hann' q hq; exact ⟨h3, h4⟩,
        fun h => absurd rfl h, by simp⟩
    · rw [ite_eq_right hann]
      refine ⟨⟨fun h => by simp at h, fun h => absurd h hnall⟩, ⟨fun h => by simp at h, ?_⟩,
        fun h => by simp at h, fun _ => ⟨rfl, rfl⟩, by simp⟩
      rintro ⟨side, key, source, hs⟩
      exfalso
      apply hann
      rw [List.all_eq_true]
      intro q hq
      obtain ⟨h1, h2, h3, h4⟩ := hs q hq
      obtain ⟨_, h2', h3', h4'⟩ := hs p List.mem_cons_self
      simp [h1, h2, h3, h4, h2', h3', h4']

/-! ### The tiers -/

private theorem sourceAt_expansion {side : List (ProvenanceKey × ProvenanceRecord)}
    {k : ProvenanceKey} {sn s key src : String} (h : sourceAt side k sn = .expansion s key src) :
    s = sn ∧ ∃ r, sideLookup side k = some r ∧ r.annotationKey = key ∧ key ≠ "" ∧
      r.annotationSource = src := by
  unfold sourceAt at h
  split at h
  · next r hr =>
    split at h
    · cases h
    · next hk =>
      cases h
      exact ⟨rfl, r, hr, rfl, hk, rfl⟩
  · cases h

private theorem sideLookup_eq_some {side : List (ProvenanceKey × ProvenanceRecord)}
    (hnd : (side.map (·.1)).Nodup) {k : ProvenanceKey} {r : ProvenanceRecord} :
    sideLookup side k = some r ↔ (k, r) ∈ side := by
  unfold sideLookup
  induction side with
  | nil => simp
  | cons x rest ih =>
    rw [List.map_cons, List.nodup_cons] at hnd
    by_cases hx : x.1 = k
    · have hf : (x :: rest).find? (fun e => e.1 == k) = some x := by simp [hx]
      rw [hf]
      simp only [Option.map_some, Option.some.injEq, List.mem_cons]
      constructor
      · rintro rfl; left; rw [← hx]
      · rintro (he | hm)
        · rw [← he]
        · exact absurd (by rw [hx]; exact List.mem_map_of_mem (f := (·.1)) hm) hnd.1
    · have hf : (x :: rest).find? (fun e => e.1 == k) = rest.find? (fun e => e.1 == k) := by
        simp [hx]
      rw [hf, ih hnd.2, List.mem_cons]
      constructor
      · exact Or.inr
      · rintro (he | hm)
        · rw [← he] at hx; exact absurd rfl hx
        · exact hm

/-- A maximal contribution among those of `L` with property `W`: none beats it, and every later one
it beats. -/
private theorem argmax (W : Contribution → Prop) :
    ∀ (L : List Contribution), (∃ c ∈ L, W c) →
      ∃ A c B, L = A ++ c :: B ∧ W c ∧ (∀ d ∈ A ++ B, W d → ¬ Beats d c) ∧
        (∀ d ∈ B, W d → Beats c d)
  | [], ⟨_, hc, _⟩ => by cases hc
  | x :: L, hex => by
    by_cases hL : ∃ c ∈ L, W c
    · obtain ⟨A, c, B, rfl, hWc, hmax, hlast⟩ := argmax W L hL
      by_cases hx : W x ∧ Beats x c
      · refine ⟨[], x, A ++ c :: B, rfl, hx.1, ?_, ?_⟩
        · intro d hd hWd hdx
          rw [List.nil_append, List.mem_append, List.mem_cons] at hd
          have hdc : Beats d c := beats_trans hdx hx.2
          rcases hd with hd | rfl | hd
          · exact hmax d (List.mem_append_left _ hd) hWd hdc
          · exact beats_irrefl _ hdc
          · exact hmax d (List.mem_append_right _ hd) hWd hdc
        · intro d hd hWd
          rw [List.mem_append, List.mem_cons] at hd
          rcases hd with hd | rfl | hd
          · rcases not_beats (hmax d (List.mem_append_left _ hd) hWd) with h | h
            · exact beats_trans hx.2 h
            · exact beats_of_sameRank hx.2 h
          · exact hx.2
          · rcases not_beats (hmax d (List.mem_append_right _ hd) hWd) with h | h
            · exact beats_trans hx.2 h
            · exact beats_of_sameRank hx.2 h
      · refine ⟨x :: A, c, B, rfl, hWc, ?_, hlast⟩
        intro d hd hWd
        rw [List.cons_append, List.mem_cons] at hd
        rcases hd with rfl | hd
        · exact fun hb => hx ⟨hWd, hb⟩
        · exact hmax d hd hWd
    · obtain ⟨c, hc, hWc⟩ := hex
      rcases List.mem_cons.mp hc with rfl | hc
      · refine ⟨[], c, L, rfl, hWc, ?_, ?_⟩
        · intro d hd hWd; exact absurd ⟨d, by simpa using hd, hWd⟩ hL
        · intro d hd hWd; exact absurd ⟨d, hd, hWd⟩ hL
      · exact absurd ⟨c, hc, hWc⟩ hL

private theorem strong_of {cs : List Contribution} {m : OMap Held} {name : String} {h : Held}
    (hT : Tracked cs m) (hg : m.get? name = some h) (p : Pillar) (hw : TreesWellFormed cs)
    (hs : SpelledOnce cs name p) : Strong p (toName cs name) (p.state h) := by
  refine hT.strong name h p hg (fun c hc => ?_) hs.written
  have := hw.trees c (mem_toName.mp hc).1
  cases p
  · exact this.1
  · exact this.2

end Proofs

/-! ## The theorems -/

/-- Every contribution to a component comes from a declaration that reaches it: its own block, a
subsystem on its path in the document that declares it, a boundary on its boundary path, or a
boundary's entry keyed by its identity. It carries what that declaration writes, and is an
annotation's expansion only where the side table holds its key. -/
theorem contributions_declared (I : Inputs) (id : String) (d : Document) (i : Instance) :
    ∀ c ∈ contributions I id d i, Declared I id d i c := by
  intro c hc
  unfold contributions at hc
  simp only [List.mem_append] at hc
  rcases hc with ((hc | hc) | hc) | hc
  · obtain ⟨a, ha, rfl⟩ := List.mem_map.mp hc
    refine Or.inl ⟨rfl, rfl, rfl, ⟨a, ha, rfl, rfl, rfl, rfl⟩, ?_, ?_⟩
    · intro s k src hsrc
      simp only at hsrc
      split at hsrc
      · cases hsrc
      · exact sourceAt_expansion hsrc
    · intro hm
      simp [canonicalPath, hm]
  · obtain ⟨s, hs, hc⟩ := List.mem_flatMap.mp hc
    obtain ⟨e, he, rfl⟩ := List.mem_map.mp hc
    exact Or.inr (Or.inl ⟨rfl, rfl, rfl, rfl, s, hs, e, he, rfl, rfl, rfl, rfl⟩)
  · obtain ⟨b, hb, hc⟩ := List.mem_flatMap.mp hc
    obtain ⟨e, he, rfl⟩ := List.mem_map.mp hc
    exact Or.inr (Or.inr (Or.inl ⟨rfl, rfl, rfl, rfl, rfl, b, hb, e, he, rfl, rfl, rfl⟩))
  · obtain ⟨b, hb, hc⟩ := List.mem_flatMap.mp hc
    try simp only at hc
    split at hc
    · cases hc
    · next bc hbc =>
      obtain ⟨a, ha, rfl⟩ := List.mem_map.mp hc
      exact Or.inr (Or.inr (Or.inr ⟨rfl, rfl, rfl, rfl, ⟨b, hb, bc, hbc, a, ha, rfl, rfl, rfl⟩,
        fun s k src hsrc => sourceAt_expansion hsrc⟩))

/-- The fold halts with `feature-type-mismatch` (E0013) exactly where two contributions to one
attachment name different Feature types; where it does not halt, each attachment's Feature type is
one a contribution to it names, the last that names one, or empty where none does. -/
theorem type_mismatch_exact (cs : List Contribution) (D : OMap FeatureDefaults) :
    (run cs D = none ↔ ∃ c ∈ cs, ∃ c' ∈ cs, c.name = c'.name ∧ c.type ≠ "" ∧ c'.type ≠ "" ∧
      c.type ≠ c'.type) ∧
    ∀ A name e, run cs D = some A → A.get? name = some e →
      ∃ c ∈ toName cs name, c.type = e.type := by
  refine ⟨?_, fun A name e h he => ?_⟩
  · have := foldlM_none_iff cs [] OMap.empty tracked_nil
    rw [List.nil_append] at this
    unfold run
    cases hf : cs.foldlM mergeContribution OMap.empty with
    | none => rw [hf] at this; exact iff_of_true rfl (this.mp rfl)
    | some m =>
      rw [hf] at this
      exact iff_of_false (fun h => by cases h) (fun h => by cases this.mpr h)
  · obtain ⟨m, hT, rfl⟩ := run_some h
    obtain ⟨hold, hg, rfl⟩ := entry_some he
    have hw := hT.weak name hold hg
    show ∃ c ∈ toName cs name, c.type = hold.type
    rw [hw.type]
    rcases lastType_cases (toName cs name) with ⟨hl, hall⟩ | ⟨c, hc, _, hl⟩
    · obtain ⟨c, L', hL⟩ := List.exists_cons_of_ne_nil hw.ne
      have hc : c ∈ toName cs name := by rw [hL]; exact List.mem_cons_self
      exact ⟨c, hc, by rw [hl]; exact hall c hc⟩
    · exact ⟨c, hc, hl.symm⟩

/-- The attachment order lists each attachment once, in the order a contribution first names it,
and it is the order the attachments are held in. -/
theorem order_first_sight {I : Inputs} {id : String} {d : Document} {i : Instance}
    {N : CascadeNode} (h : ofNode I id d i = some N) :
    N.order = firstSight (N.contributions.map (·.name)) ∧ N.attachments.keys = N.order ∧
      N.order.Nodup ∧ ∀ n, n ∈ N.order ↔ ∃ c ∈ N.contributions, c.name = n := by
  unfold ofNode at h
  cases hr : run (contributions I id d i) I.defaults with
  | none => rw [hr] at h; cases h
  | some A =>
    rw [hr] at h; cases h
    obtain ⟨m, hT, rfl⟩ := run_some hr
    refine ⟨rfl, ?_, nodup_firstSight _, fun n => ?_⟩
    · show (m.map _).keys = _
      rw [OMap.keys_map, hT.keys]
    · show n ∈ firstSight _ ↔ _
      rw [mem_firstSight, List.mem_map]

/-- An attachment's inject block holds a mechanism exactly where a contribution to it writes the
mechanism, and per mechanism and delivery key the entry of the last contribution writing one. -/
theorem inject_last_writer {cs : List Contribution} {D : OMap FeatureDefaults}
    {A : OMap CascadeEntry} {name : String} {e : CascadeEntry} (h : run cs D = some A)
    (he : A.get? name = some e) :
    (∀ mech, mech ∈ e.inject.keys ↔ ∃ c ∈ toName cs name, mech ∈ c.inject.keys) ∧
    ∀ mech key, (e.inject.get? mech).bind (·.get? key) = lastInject (toName cs name) mech key := by
  obtain ⟨m, hT, rfl⟩ := run_some h
  obtain ⟨hold, hg, rfl⟩ := entry_some he
  exact ⟨(hT.weak name hold hg).injectKeys, (hT.weak name hold hg).injectGet⟩

/-- An attachment's origin. Where its leaves carry provenance, values then infrastructure, it is
`explicit` exactly where every leaf is explicit, `annotation` exactly where every leaf comes from
one expansion, whose annotation key and source it then names, and `mixed` otherwise. Where no leaf
carries any, it is the origin, annotation key and source of the first contribution to it. -/
theorem origin_exact {cs : List Contribution} {D : OMap FeatureDefaults} {A : OMap CascadeEntry}
    {name : String} {e : CascadeEntry} (h : run cs D = some A) (he : A.get? name = some e) :
    (e.valuesProvenance.entries ++ e.infraProvenance.entries = [] →
      ∃ c, (toName cs name).head? = some c ∧ e.origin = (provenanceOf c.source).origin ∧
        e.annotationKey = (provenanceOf c.source).annotationKey ∧
        e.annotationSource = (provenanceOf c.source).annotationSource) ∧
    (e.valuesProvenance.entries ++ e.infraProvenance.entries ≠ [] →
      (e.origin = "explicit" ↔ ∀ p ∈ (e.valuesProvenance.entries ++ e.infraProvenance.entries).map (·.2),
        p.origin = "explicit") ∧
      (e.origin = "annotation" ↔ ∃ side key source,
        ∀ p ∈ (e.valuesProvenance.entries ++ e.infraProvenance.entries).map (·.2),
          p.origin = "annotation" ∧ p.side = side ∧ p.annotationKey = key ∧
            p.annotationSource = source) ∧
      (e.origin = "annotation" →
        ∀ p ∈ (e.valuesProvenance.entries ++ e.infraProvenance.entries).map (·.2),
          p.annotationKey = e.annotationKey ∧ p.annotationSource = e.annotationSource) ∧
      (e.origin ≠ "annotation" → e.annotationKey = "" ∧ e.annotationSource = "") ∧
      (e.origin = "mixed" ↔ e.origin ≠ "explicit" ∧ e.origin ≠ "annotation")) := by
  obtain ⟨m, hT, rfl⟩ := run_some h
  obtain ⟨hold, hg, rfl⟩ := entry_some he
  have hw := hT.weak name hold hg
  have hps : (hold.values.prov.entries ++ hold.infra.prov.entries).map (·.2) = hold.provenances := by
    unfold Held.provenances; rw [List.map_append]
  simp only [entryOf]
  rw [hps]
  refine ⟨fun hnil => ?_, fun hne => ?_⟩
  · have hempty : hold.provenances = [] := by rw [← hps, hnil, List.map_nil]
    have hfin : finalizeOrigin hold = (hold.origin, hold.annotationKey, hold.annotationSource) := by
      unfold finalizeOrigin; rw [hempty]; rfl
    rw [hfin]
    exact hw.stamp
  · have hne' : hold.provenances ≠ [] := by
      rw [← hps]; intro h'; exact hne (List.map_eq_nil_iff.mp h')
    have hfin : finalizeOrigin hold = deriveOrigin hold.provenances := by
      unfold finalizeOrigin; rw [ite_eq_right (by simpa using hne')]
    rw [hfin]
    exact deriveOrigin_spec _ hne'

/-- Every leaf provenance a merged attachment carries is the provenance of a contribution to the
attachment, with the expansion it replaced, if any. Where the trees are well formed and each leaf is
spelled one way, every leaf of a merged attachment holds the value a contribution to the attachment
writes at its path and carries that contribution's provenance, or holds a default the attached
Feature's schema declares and carries no provenance; and every provenance entry is that of such a
written leaf. -/
theorem leaf_traces {cs : List Contribution} {D : OMap FeatureDefaults} {A : OMap CascadeEntry}
    {name : String} {e : CascadeEntry} (h : run cs D = some A) (he : A.get? name = some e)
    (p : Pillar) :
    (∀ k pr, (p.provenance e).get? k = some pr →
      ∃ c ∈ toName cs name, pr = { provenanceOf c.source with overridden := pr.overridden }) ∧
    (TreesWellFormed cs → SpelledOnce cs name p →
      DefaultsSpelledOnce cs name p (p.defaults (defaultsOf D e.type)) →
      (∀ l ∈ Tree.flattenLeafSegments (p.merged e),
        (∃ c ∈ toName cs name, l ∈ Tree.flattenLeafSegments (p.of c) ∧
          ∃ ov, (p.provenance e).get? (Tree.joinPath l.1) =
            some { provenanceOf c.source with overridden := ov }) ∨
        (l ∈ Tree.flattenLeafSegments (p.defaults (defaultsOf D e.type)) ∧
          (p.provenance e).get? (Tree.joinPath l.1) = none)) ∧
      ∀ k ∈ (p.provenance e).keys, ∃ l ∈ Tree.flattenLeafSegments (p.merged e),
        Tree.joinPath l.1 = k ∧ ∃ c ∈ toName cs name, l ∈ Tree.flattenLeafSegments (p.of c)) := by
  obtain ⟨m, hT, rfl⟩ := run_some h
  obtain ⟨hold, hg, rfl⟩ := entry_some he
  refine ⟨?_, fun hw hs hd => ?_⟩
  · rw [provenance_entry]
    exact provFrom_state (hT.weak name hold hg) p
  · have hS := strong_of hT hg p hw hs
    rw [merged_entry, provenance_entry]
    refine ⟨fun l hl => ?_, fun k hk => ?_⟩
    · rcases mem_fillPillar hS.wf hl with hl | ⟨hdl, hnr⟩
      · obtain ⟨c, hc, hlc, _, hprov, _⟩ := hS.held l hl
        exact Or.inl ⟨c, hc, hlc, hprov⟩
      · refine Or.inr ⟨hdl, ?_⟩
        cases hget : (p.state hold).prov.get? (Tree.joinPath l.1) with
        | none => rfl
        | some pr =>
          exfalso
          have hk : Tree.joinPath l.1 ∈ (p.state hold).prov.keys :=
            OMap.mem_keys_iff_isSome.mpr (by simp [hget])
          obtain ⟨l', hl', hj⟩ := hS.keys _ hk
          obtain ⟨c, hc, hlc, _⟩ := hS.held l' hl'
          have heq := hd.defaults l.1 (List.mem_map_of_mem hdl) l'.1 (mem_pathsOf hc hlc) hj.symm
          exact hnr l'.1 (List.mem_map_of_mem hl') (by rw [heq]; exact Tree.related_refl _)
    · obtain ⟨l, hl, hj⟩ := hS.keys k hk
      obtain ⟨c, hc, hlc, _⟩ := hS.held l hl
      exact ⟨l, fillPillar_keeps hl, hj, c, hc, hlc⟩

/-- Which contribution a leaf comes from ("the narrowest declaring tier wins"). The rank is the
origin, explicit above an expansion, then the authority, the composing document above a module it
composes, then the reach, one component above a scope (`Beats`). The contributions to the
attachment are listed in tier order, `A`, then `c`, then `B`.

- In general, a leaf contribution `c` writes is in the merged attachment with `c`'s provenance, or
  another contribution writes a leaf on a related path, the same path, one beginning it or one
  beneath it, and outranks `c`, or ranks alike and comes after it: no leaf of a lower rank displaces
  a higher one.
- Where every contribution to the attachment writes the pillar in one shape (`ShapesAgree`), every
  path written to the attachment holds the value and provenance of the last contribution among
  those writing it whose rank is greatest: none of them beats it, and it beats every later one. -/
theorem leaf_precedence {cs : List Contribution} {D : OMap FeatureDefaults} {A : OMap CascadeEntry}
    {name : String} {e : CascadeEntry} (h : run cs D = some A) (he : A.get? name = some e)
    (p : Pillar) (hw : TreesWellFormed cs) (hs : SpelledOnce cs name p) :
    (∀ (As : List Contribution) (c : Contribution) (Bs : List Contribution),
      toName cs name = As ++ c :: Bs → ∀ l ∈ Tree.flattenLeafSegments (p.of c),
        (l ∈ Tree.flattenLeafSegments (p.merged e) ∧
          ∃ ov, (p.provenance e).get? (Tree.joinPath l.1) =
            some { provenanceOf c.source with overridden := ov }) ∨
        ∃ d ∈ As ++ Bs, ∃ q ∈ paths (p.of d), Tree.Related l.1 q ∧
          (Beats d c ∨ (SameRank d c ∧ d ∈ Bs))) ∧
    (ShapesAgree cs name p → ∀ q ∈ written cs name p,
      ∃ (As : List Contribution) (c : Contribution) (Bs : List Contribution) (v : Tree),
        toName cs name = As ++ c :: Bs ∧ (q, v) ∈ Tree.flattenLeafSegments (p.of c) ∧
        (q, v) ∈ Tree.flattenLeafSegments (p.merged e) ∧
        (∃ ov, (p.provenance e).get? (Tree.joinPath q) =
          some { provenanceOf c.source with overridden := ov }) ∧
        (∀ d ∈ As ++ Bs, q ∈ paths (p.of d) → ¬ Beats d c) ∧
        (∀ d ∈ Bs, q ∈ paths (p.of d) → Beats c d)) := by
  obtain ⟨m, hT, rfl⟩ := run_some h
  obtain ⟨hold, hg, rfl⟩ := entry_some he
  have hS := strong_of hT hg p hw hs
  rw [merged_entry, provenance_entry]
  refine ⟨fun As c Bs hL l hl => ?_, fun hsh q hq => ?_⟩
  · rcases hS.each As c Bs hL l hl with ⟨hin, hprov, _⟩ | hlost
    · exact Or.inl ⟨fillPillar_keeps hin, hprov⟩
    · exact Or.inr hlost
  · have hex : ∃ c ∈ toName cs name, q ∈ paths (p.of c) := List.mem_flatMap.mp hq
    obtain ⟨As, c, Bs, hL, hWc, hmax, hlast⟩ := argmax (fun d => q ∈ paths (p.of d)) _ hex
    obtain ⟨l, hl, hlq⟩ := List.mem_map.mp hWc
    obtain ⟨q', v⟩ := l
    simp only at hlq
    subst hlq
    have hmemL : ∀ d ∈ As ++ Bs, d ∈ toName cs name := by
      intro d hd
      rw [hL]
      rcases List.mem_append.mp hd with hd | hd
      · exact List.mem_append_left _ hd
      · exact List.mem_append_right _ (List.mem_cons_of_mem _ hd)
    rcases hS.each As c Bs hL (q', v) hl with ⟨hin, hprov, _⟩ | ⟨d, hd, r, hr, hrel, hb⟩
    · exact ⟨As, c, Bs, v, hL, hl, fillPillar_keeps hin, hprov, hmax, hlast⟩
    · exfalso
      have hrw : r ∈ written cs name p := List.mem_flatMap.mpr ⟨d, hmemL d hd, hr⟩
      have hqr := hsh.shapes q' hq r hrw hrel
      subst hqr
      rcases hb with hb | ⟨hsr, hdB⟩
      · exact hmax d hd hr hb
      · exact not_beats_of_sameRank hsr (hlast d hdB hr)

/-- The cascade of a composition does not depend on the order the side table and the defaults
table are enumerated in: the side table, a list with each key once, read in any order, and the
defaults read in any order, give the same result. -/
theorem enumeration_independent (w : Walked) (R : ReleaseTree) (bp : String → String)
    {side side' : List (ProvenanceKey × ProvenanceRecord)} {D D' : OMap FeatureDefaults}
    (hside : side.Perm side') (hkeys : (side.map (·.1)).Nodup) (hD : D.entries.Perm D'.entries) :
    ofComposition w ⟨R, side, D, bp⟩ = ofComposition w ⟨R, side', D', bp⟩ := by
  have hkeys' : (side'.map (·.1)).Nodup := ((hside.map (·.1)).nodup_iff).mp hkeys
  have hlook : ∀ k, sideLookup side k = sideLookup side' k := by
    intro k
    apply Option.ext
    intro r
    rw [sideLookup_eq_some hkeys, sideLookup_eq_some hkeys']
    exact hside.mem_iff
  have hsrc : ∀ k sn, sourceAt side k sn = sourceAt side' k sn := by
    intro k sn; unfold sourceAt; rw [hlook k]
  have hget : ∀ t, D.get? t = D'.get? t := fun t => OMap.lookup_perm hD D.distinct
  have hcon : ∀ id d i, contributions ⟨R, side, D, bp⟩ id d i =
      contributions ⟨R, side', D', bp⟩ id d i := by
    intro id d i
    simp only [contributions, ownContributions, releaseContributions, hsrc]
  have hentry : entryOf D = entryOf D' := by
    funext h
    simp only [entryOf, fillDefaults, defaultsOf, hget]
  have hrun : ∀ cs, run cs D = run cs D' := by
    intro cs; unfold run; rw [hentry]
  unfold ofComposition
  congr 1
  funext x
  simp only [ofNode, hcon, hrun]

end Cascade
