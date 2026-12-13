-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.Wiring

/-!
# What each source of the inject pipe delivers

For each of the three sources of a component's inject pipe (its own injection block, its
connections, its attachments) the theorems here state that the pipe holds `v` under a mechanism and
key exactly when an entry of that source maps the key to a provides key whose value, in the bag the
entry reads, is `v`. Soundness needs no precondition. Completeness needs the source never to deliver
one key twice, nor a key an earlier source holds; a further theorem per source states that, where
every entry reads a key its bag holds, every entry is delivered. Each precondition is a structure,
and each of its fields names the condition that enforces it in a build.

An entry whose `in:` is empty is read by no delivery and never reaches these maps;
`inject-entry-names-no-key` (E0396) refuses it, so the maps hold every entry the author wrote.

`mechanism_order` states the order of the pipe's mechanisms and `all_order` the order and values of
its merged view `.all`.
-/

namespace Wiring

/-! ## Supporting lemmas -/

section Lemmas

variable {V : Type}

private theorem lookup_eq_none {k : String} {l : List (String × V)}
    (hnd : (l.map Prod.fst).Nodup) (h : k ∉ l.map Prod.fst) : OMap.lookup k l = none :=
  (OMap.get?_eq_none_iff (m := ⟨l, hnd⟩)).mpr h

private theorem lookup_eq_some {k : String} {x : V} {l : List (String × V)}
    (hnd : (l.map Prod.fst).Nodup) : OMap.lookup k l = some x ↔ (k, x) ∈ l :=
  OMap.get?_eq_some_iff (m := ⟨l, hnd⟩)

private theorem lookup_cons_self {k : String} {x : V} {l : List (String × V)} :
    OMap.lookup k ((k, x) :: l) = some x := by
  simp [OMap.lookup]

private theorem lookup_cons_ne {k k₀ : String} {x : V} {l : List (String × V)} (h : k₀ ≠ k) :
    OMap.lookup k ((k₀, x) :: l) = OMap.lookup k l := by
  simp [OMap.lookup, h]

private theorem lookup_perm {k : String} {l l' : List (String × V)} (hp : l.Perm l')
    (hnd : (l.map Prod.fst).Nodup) : OMap.lookup k l = OMap.lookup k l' := by
  have hnd' : (l'.map Prod.fst).Nodup := ((hp.map Prod.fst).nodup_iff).mp hnd
  cases h : OMap.lookup k l' with
  | none =>
    have hn : k ∉ l'.map Prod.fst := (OMap.get?_eq_none_iff (m := ⟨l', hnd'⟩)).mp h
    exact lookup_eq_none hnd (fun hm => hn (((hp.map Prod.fst).mem_iff).mp hm))
  | some x => exact (lookup_eq_some hnd).mpr (hp.mem_iff.mpr ((lookup_eq_some hnd').mp h))

private theorem keys_set_eq {m : OMap V} {k : String} {x : V} :
    (m.set k x).keys = if k ∈ m.keys then m.keys else m.keys ++ [k] := by
  by_cases h : k ∈ m.keys
  · rw [OMap.keys_set_mem h]; simp [h]
  · rw [OMap.keys_set_not_mem h]; simp [h]

private theorem firstPositions_nil (acc : List String) : firstPositions acc [] = acc := rfl

private theorem firstPositions_cons (acc : List String) (n : String) (l : List String) :
    firstPositions acc (n :: l) = firstPositions (if n ∈ acc then acc else acc ++ [n]) l := rfl

private theorem firstPositions_append (acc l₁ l₂ : List String) :
    firstPositions acc (l₁ ++ l₂) = firstPositions (firstPositions acc l₁) l₂ := by
  simp [firstPositions, List.foldl_append]

private theorem keys_foldSet :
    ∀ (d : OMap V) (l : List (String × V)),
      (foldSet d l).keys = firstPositions d.keys (l.map Prod.fst)
  | d, [] => rfl
  | d, (k, x) :: rest => by
    show (foldSet (d.set k x) rest).keys = _
    rw [keys_foldSet (d.set k x) rest, keys_set_eq]
    rfl

private theorem get?_foldSet (k : String) :
    ∀ (d : OMap V) (l : List (String × V)), (l.map Prod.fst).Nodup →
      (foldSet d l).get? k = (OMap.lookup k l).or (d.get? k)
  | d, [], _ => by simp [foldSet, OMap.lookup]
  | d, (k₀, x) :: rest, hnd => by
    show (foldSet (d.set k₀ x) rest).get? k = _
    simp only [List.map_cons, List.nodup_cons] at hnd
    rw [get?_foldSet k (d.set k₀ x) rest hnd.2]
    by_cases hk : k₀ = k
    · subst hk
      rw [lookup_eq_none hnd.2 hnd.1, lookup_cons_self]
      simp
    · rw [lookup_cons_ne hk, OMap.get?_set_ne (Ne.symm hk)]

private theorem get?_setResolved {α : Type} (f : α → Option String) (k : String) :
    ∀ (d : Bag) (l : List (String × α)), (l.map Prod.fst).Nodup →
      (setResolved f d l).get? k = ((OMap.lookup k l).bind f).or (d.get? k)
  | d, [], _ => by simp [setResolved, OMap.lookup]
  | d, (k₀, a) :: rest, hnd => by
    show (setResolved f (match f a with | some v => d.set k₀ v | none => d) rest).get? k = _
    simp only [List.map_cons, List.nodup_cons] at hnd
    rw [get?_setResolved f k _ rest hnd.2]
    by_cases hk : k₀ = k
    · subst hk
      rw [lookup_eq_none hnd.2 hnd.1, lookup_cons_self]
      cases hf : f a <;> simp [hf]
    · rw [lookup_cons_ne hk]
      cases hf : f a <;> simp [OMap.get?_set_ne (Ne.symm hk)]

end Lemmas

/-! ### Mechanisms -/

private theorem mem_customNames {V : Type} {src : OMap V} {n : String} :
    n ∈ customNames src ↔ n ∈ src.keys ∧ isCore n = false := by
  simp [customNames, List.mem_mergeSort, List.mem_filter]

private theorem customNames_perm {V : Type} (src : OMap V) :
    (customNames src).Perm (src.keys.filter (fun n => !isCore n)) :=
  List.mergeSort_perm _ _

private theorem customNames_nodup {V : Type} (src : OMap V) : (customNames src).Nodup :=
  (customNames_perm src).nodup_iff.mpr (List.Nodup.sublist List.filter_sublist src.keys_nodup)

private theorem byText_trans (a b c : String) : byText a b → byText b c → byText a c := by
  simp only [byText, decide_eq_true_eq]
  exact Std.le_trans

private theorem byText_total (a b : String) : (byText a b || byText b a) = true := by
  simp only [byText, Bool.or_eq_true, decide_eq_true_eq]
  exact Std.le_total

private theorem customNames_sorted {V : Type} (src : OMap V) :
    (customNames src).Pairwise (· ≤ ·) :=
  (List.pairwise_mergeSort (le := byText) byText_trans byText_total _).imp
    (fun h => by simpa [byText] using h)

private theorem map_fst_filterMap_present {V : Type} (src : OMap V) :
    ∀ (names : List String),
      (names.filterMap (fun n => (src.get? n).map (fun x => (n, x)))).map Prod.fst =
        names.filter (fun n => (src.get? n).isSome)
  | [] => rfl
  | n :: rest => by
    cases h : src.get? n <;> simp [h, map_fst_filterMap_present src rest]

private theorem mem_mechanisms {V : Type} {src : OMap V} {n : String} {x : V} :
    (n, x) ∈ mechanisms src ↔ src.get? n = some x := by
  unfold mechanisms
  rw [List.mem_filterMap]
  constructor
  · rintro ⟨a, _, ha⟩
    cases h : src.get? a with
    | none => simp [h] at ha
    | some y =>
      simp only [h, Option.map_some, Option.some.injEq, Prod.mk.injEq] at ha
      obtain ⟨rfl, rfl⟩ := ha
      exact h
  · intro h
    refine ⟨n, ?_, by simp [h]⟩
    have hk : n ∈ src.keys := OMap.mem_keys_iff_isSome.mpr (by simp [h])
    rw [List.mem_append]
    by_cases hc : isCore n = true
    · left
      simpa [isCore] using hc
    · right
      exact mem_customNames.mpr ⟨hk, by simpa using hc⟩

private theorem nodup_mechanisms {V : Type} (src : OMap V) :
    ((mechanisms src).map Prod.fst).Nodup := by
  unfold mechanisms
  rw [map_fst_filterMap_present]
  apply List.Nodup.sublist List.filter_sublist
  rw [List.nodup_append]
  refine ⟨by simp [coreMechanisms], customNames_nodup src, ?_⟩
  intro a ha b hb hab
  subst hab
  have hc := (mem_customNames.mp hb).2
  simp [isCore, ha] at hc

private theorem lookup_mechanisms {V : Type} (src : OMap V) (m : String) :
    OMap.lookup m (mechanisms src) = src.get? m := by
  cases h : src.get? m with
  | some x => exact (lookup_eq_some (nodup_mechanisms src)).mpr (mem_mechanisms.mpr h)
  | none =>
    apply lookup_eq_none (nodup_mechanisms src)
    intro hm
    obtain ⟨⟨n, x⟩, hx, hn⟩ := List.mem_map.mp hm
    simp only at hn
    subst hn
    rw [mem_mechanisms.mp hx] at h
    cases h

/-! ### Pipes -/

private theorem mech_update (p : Pipe) (n m : String) (f : Bag → Bag) :
    (p.update n f).mech m = if m = n then some (f (p.held n)) else p.mech m := by
  unfold Pipe.update Pipe.held Pipe.mech
  by_cases h1 : n = "env" <;> by_cases h2 : n = "file" <;> by_cases h3 : n = "arg" <;>
    by_cases hm : m = n <;> simp_all [OMap.get?_set]

private theorem held_eq_get {p : Pipe} {m k : String} : (p.held m).get? k = p.get m k := by
  unfold Pipe.held Pipe.get
  cases p.mech m <;> simp

private theorem mech_withAll (p : Pipe) (m : String) : (withAll p).mech m = p.mech m := rfl

private theorem get_withAll (p : Pipe) (m k : String) : (withAll p).get m k = p.get m k := rfl

private theorem additional_withAll (p : Pipe) : (withAll p).additional = p.additional := rfl

private theorem held_emptyPipe (m : String) : emptyPipe.held m = OMap.empty := by
  unfold Pipe.held Pipe.mech emptyPipe
  by_cases h1 : m = "env" <;> by_cases h2 : m = "file" <;> by_cases h3 : m = "arg" <;> simp_all

private theorem get_emptyPipe (m k : String) : emptyPipe.get m k = none := by
  rw [← held_eq_get, held_emptyPipe]
  rfl

private theorem mech_updateAll {V : Type} (f : String → V → Bag → Bag) (m : String) :
    ∀ (p : Pipe) (l : List (String × V)), (l.map Prod.fst).Nodup →
      (updateAll p f l).mech m = match OMap.lookup m l with
        | some x => some (f m x (p.held m))
        | none => p.mech m
  | p, [], _ => by simp [updateAll, OMap.lookup]
  | p, (n, x) :: rest, hnd => by
    show (updateAll (p.update n (f n x)) f rest).mech m = _
    simp only [List.map_cons, List.nodup_cons] at hnd
    rw [mech_updateAll f m _ rest hnd.2]
    by_cases hmn : n = m
    · subst hmn
      rw [lookup_eq_none hnd.2 hnd.1, lookup_cons_self, mech_update]
      simp
    · rw [lookup_cons_ne hmn]
      have hheld : (p.update n (f n x)).held m = p.held m := by
        unfold Pipe.held
        rw [mech_update, ite_eq_right (Ne.symm hmn)]
      cases OMap.lookup m rest with
      | some y => simp [hheld]
      | none => simp [mech_update, Ne.symm hmn]

private theorem get_deliverMechanisms {V : Type} (p : Pipe) (src : OMap V)
    (f : String → V → Bag → Bag) (m k : String) :
    (deliverMechanisms p src f).get m k = match src.get? m with
      | some x => (f m x (p.held m)).get? k
      | none => p.get m k := by
  unfold deliverMechanisms Pipe.get
  rw [mech_updateAll f m p _ (nodup_mechanisms src), lookup_mechanisms]
  cases src.get? m <;> simp

private theorem additional_update (p : Pipe) (n : String) (f : Bag → Bag) :
    (p.update n f).additional.keys =
      if isCore n then p.additional.keys else firstPositions p.additional.keys [n] := by
  unfold Pipe.update
  by_cases h1 : n = "env"
  · subst h1; simp [isCore, coreMechanisms]
  by_cases h2 : n = "file"
  · subst h2; simp [isCore, coreMechanisms]
  by_cases h3 : n = "arg"
  · subst h3; simp [isCore, coreMechanisms]
  have hc : isCore n = false := by simp [isCore, coreMechanisms, h1, h2, h3]
  simp only [h1, h2, h3, ite_false, hc]
  rw [keys_set_eq]
  rfl

private theorem additional_updateAll {V : Type} (f : String → V → Bag → Bag) :
    ∀ (p : Pipe) (l : List (String × V)),
      (updateAll p f l).additional.keys =
        firstPositions p.additional.keys ((l.map Prod.fst).filter (fun n => !isCore n))
  | p, [] => rfl
  | p, (n, x) :: rest => by
    show (updateAll (p.update n (f n x)) f rest).additional.keys = _
    rw [additional_updateAll f _ rest, additional_update]
    cases hc : isCore n
    · simp [hc, firstPositions_cons]
      rfl
    · simp [hc]

private theorem map_fst_mechanisms {V : Type} (src : OMap V) :
    (mechanisms src).map Prod.fst =
      coreMechanisms.filter (fun n => n ∈ src.keys) ++ customNames src := by
  unfold mechanisms
  rw [map_fst_filterMap_present, List.filter_append]
  congr 1
  · apply List.filter_congr
    intro n _
    simp [OMap.mem_keys_iff_isSome]
  · apply List.filter_eq_self.mpr
    intro n hn
    exact OMap.mem_keys_iff_isSome.mp (mem_customNames.mp hn).1

private theorem additional_deliverMechanisms {V : Type} (p : Pipe) (src : OMap V)
    (f : String → V → Bag → Bag) :
    (deliverMechanisms p src f).additional.keys =
      firstPositions p.additional.keys (customNames src) := by
  unfold deliverMechanisms
  rw [additional_updateAll, map_fst_mechanisms, List.filter_append]
  have hcore : (coreMechanisms.filter (fun n => n ∈ src.keys)).filter (fun n => !isCore n) = [] := by
    apply List.filter_eq_nil_iff.mpr
    intro a ha
    have : a ∈ coreMechanisms := (List.mem_filter.mp ha).1
    simp [isCore, this]
  have hcustom : (customNames src).filter (fun n => !isCore n) = customNames src := by
    apply List.filter_eq_self.mpr
    intro n hn
    simp [(mem_customNames.mp hn).2]
  rw [hcore, hcustom, List.nil_append]

/-! ## The component's own injection block -/

private theorem nodup_selfOrder (m : String) (es : OMap SelfEntry) :
    ((selfOrder m es).map Prod.fst).Nodup := by
  unfold selfOrder
  split
  · exact es.distinct
  · exact (((List.mergeSort_perm _ _).map Prod.fst).nodup_iff).mpr es.distinct

private theorem lookup_selfOrder (m k : String) (es : OMap SelfEntry) :
    OMap.lookup k (selfOrder m es) = es.get? k := by
  unfold selfOrder
  split
  · rfl
  · exact lookup_perm (List.mergeSort_perm _ _)
      ((((List.mergeSort_perm _ _).map Prod.fst).nodup_iff).mpr es.distinct)

private theorem get_selfPipe (entries : SelfEntries) (own : Bag) (m k : String) :
    (selfPipe entries own).get m k =
      (entries.get? m).bind (fun es => (es.get? k).bind (resolveSelfEntry own)) := by
  unfold selfPipe
  rw [get_withAll, get_deliverMechanisms]
  cases entries.get? m with
  | none => simp [get_emptyPipe]
  | some es =>
    simp only [Option.bind_some]
    rw [get?_setResolved _ k _ _ (nodup_selfOrder m es), lookup_selfOrder, held_emptyPipe]
    simp

/-- The pipe of a component's own injection block holds `v` under `m` and `k` only where the block
has an entry for `k` under `m` that delivers `v`. -/
theorem selfPipe_sound {entries : SelfEntries} {own : Bag} {m k v : String}
    (h : (selfPipe entries own).get m k = some v) :
    ∃ es e, entries.get? m = some es ∧ es.get? k = some e ∧ resolveSelfEntry own e = some v := by
  rw [get_selfPipe] at h
  obtain ⟨es, hm, h⟩ := Option.bind_eq_some_iff.mp h
  obtain ⟨e, hk, hv⟩ := Option.bind_eq_some_iff.mp h
  exact ⟨es, e, hm, hk, hv⟩

/-- An entry of a component's own injection block that delivers `v` puts `v` in the pipe under its
mechanism and key. -/
theorem selfPipe_complete {entries : SelfEntries} {own : Bag} {m k v : String}
    {es : OMap SelfEntry} {e : SelfEntry}
    (hm : entries.get? m = some es) (hk : es.get? k = some e) (hv : resolveSelfEntry own e = some v) :
    (selfPipe entries own).get m k = some v := by
  rw [get_selfPipe, hm]
  simp [hk, hv]

/-- Every `from:` entry of a component's own injection block reads a key its own provides hold. -/
structure SelfPublished (entries : SelfEntries) (own : Bag) : Prop where
  /-- `invalid-inject-key` (E0156) refuses a `from:` naming a key the component's Component does not
  declare, and `provides-contract-unfulfilled` (E0055) a declared key its Recipe does not publish;
  the delivery of the block also halts on a key the provides lack, a halt with no registered
  condition of its own. -/
  reads_own : ∀ m es k key, entries.get? m = some es → es.get? k = some (.from_ key) →
    (own.get? key).isSome

/-- Where every `from:` entry reads a key the component's own provides hold, every entry of its own
injection block is delivered. -/
theorem selfPipe_every_entry_delivered {entries : SelfEntries} {own : Bag} {m k : String}
    {es : OMap SelfEntry} {e : SelfEntry} (hpub : SelfPublished entries own)
    (hm : entries.get? m = some es) (hk : es.get? k = some e) :
    ∃ v, resolveSelfEntry own e = some v ∧ (selfPipe entries own).get m k = some v := by
  have hres : ∃ v, resolveSelfEntry own e = some v := by
    cases e with
    | from_ key =>
      obtain ⟨v, hv⟩ := Option.isSome_iff_exists.mp (hpub.reads_own m es k key hm hk)
      exact ⟨v, hv⟩
    | value text => exact ⟨text, rfl⟩
  obtain ⟨v, hv⟩ := hres
  exact ⟨v, hv, selfPipe_complete hm hk hv⟩

/-! ## The connections -/

section Edges

variable (provides : String → Option Bag) (augment : Nat → Option Bag) (c : String)

/-- What the connection `e` at position `i` delivers to `c` under `m` and `k`, if anything. -/
private def edgeValue (e : Edge) (i : Nat) (m k : String) : Option String :=
  if e.source = c then
    (edgeBag provides augment e i).bind
      (fun bag => (((edgeMapping e).get? m).bind (fun km => km.get? k)).bind bag.get?)
  else none

/-- What the last of the connections delivering to `c` under `m` and `k` delivers. -/
private def lastEdgeValue (m k : String) : List (Edge × Nat) → Option String
  | [] => none
  | (e, i) :: rest => (lastEdgeValue m k rest).or (edgeValue provides augment c e i m k)

private theorem get_deliverEdge (p : Pipe) (e : Edge) (i : Nat) (m k : String) :
    (deliverEdge provides augment c p (e, i)).get m k =
      (edgeValue provides augment c e i m k).or (p.get m k) := by
  unfold deliverEdge edgeValue
  by_cases hs : e.source = c
  · by_cases hkeys : (edgeMapping e).keys = []
    · have hnone : (edgeMapping e).get? m = none :=
        OMap.get?_eq_none_iff.mpr (by rw [hkeys]; exact List.not_mem_nil)
      simp only [hs, hkeys, ne_eq, not_true_eq_false, and_false, ite_false, ite_true, hnone]
      cases edgeBag provides augment e i <;> simp
    · simp only [hs, hkeys, ne_eq, not_false_eq_true, and_self, ite_true]
      cases hb : edgeBag provides augment e i with
      | none => simp
      | some bag =>
        simp only [Option.bind_some]
        rw [get_deliverMechanisms]
        cases (edgeMapping e).get? m with
        | none => simp
        | some km =>
          simp only [Option.bind_some, resolveKeys]
          rw [get?_setResolved _ k _ _ km.distinct, held_eq_get]
          rfl
  · simp [hs]

private theorem get_foldEdges (m k : String) :
    ∀ (p : Pipe) (L : List (Edge × Nat)),
      (L.foldl (deliverEdge provides augment c) p).get m k =
        (lastEdgeValue provides augment c m k L).or (p.get m k)
  | p, [] => by simp [lastEdgeValue]
  | p, (e, i) :: rest => by
    rw [List.foldl_cons, get_foldEdges m k _ rest, get_deliverEdge, lastEdgeValue, Option.or_assoc]

private theorem edgeValue_eq_some {e : Edge} {i : Nat} {m k v : String} :
    edgeValue provides augment c e i m k = some v ↔ EdgeDelivers provides augment c e i m k v := by
  unfold edgeValue EdgeDelivers
  by_cases hs : e.source = c
  · simp only [hs, ite_true, true_and, Option.bind_eq_some_iff]
    constructor
    · rintro ⟨bag, hb, p, ⟨km, hm, hk⟩, hv⟩
      exact ⟨km, p, bag, hm, hk, hb, hv⟩
    · rintro ⟨km, p, bag, hm, hk, hb, hv⟩
      exact ⟨bag, hb, p, ⟨km, hm, hk⟩, hv⟩
  · simp [hs]

private theorem names_of_edgeValue {e : Edge} {i : Nat} {m k v : String}
    (h : edgeValue provides augment c e i m k = some v) :
    e.source = c ∧ Names (edgeMapping e) m k := by
  obtain ⟨hs, km, p, _, hm, hk, _⟩ := (edgeValue_eq_some provides augment c).mp h
  exact ⟨hs, km, p, hm, hk⟩

private theorem lastEdgeValue_sound {m k v : String} :
    ∀ {L : List (Edge × Nat)}, lastEdgeValue provides augment c m k L = some v →
      ∃ e i, (e, i) ∈ L ∧ edgeValue provides augment c e i m k = some v
  | [], h => by simp [lastEdgeValue] at h
  | (e, i) :: rest, h => by
    rw [lastEdgeValue, Option.or_eq_some_iff] at h
    rcases h with h | ⟨_, h⟩
    · obtain ⟨e', i', hmem, hv⟩ := lastEdgeValue_sound h
      exact ⟨e', i', List.mem_cons_of_mem _ hmem, hv⟩
    · exact ⟨e, i, List.mem_cons_self, h⟩

private theorem lastEdgeValue_none {m k : String} :
    ∀ {L : List (Edge × Nat)},
      (∀ e i, (e, i) ∈ L → edgeValue provides augment c e i m k = none) →
        lastEdgeValue provides augment c m k L = none
  | [], _ => rfl
  | (e, i) :: rest, h => by
    rw [lastEdgeValue, lastEdgeValue_none (fun e' i' hm => h e' i' (List.mem_cons_of_mem _ hm)),
      h e i List.mem_cons_self]
    rfl

private theorem lastEdgeValue_complete {m k v : String} :
    ∀ {L : List (Edge × Nat)},
      L.Pairwise (fun a b => a.1.source = c → b.1.source = c →
        Names (edgeMapping a.1) m k → Names (edgeMapping b.1) m k → False) →
      ∀ {e i}, (e, i) ∈ L → edgeValue provides augment c e i m k = some v →
        lastEdgeValue provides augment c m k L = some v
  | [], _, _, _, hmem, _ => by simp at hmem
  | (e₀, i₀) :: rest, hp, e, i, hmem, hv => by
    rw [List.pairwise_cons] at hp
    rw [lastEdgeValue]
    rcases List.mem_cons.mp hmem with heq | hrest
    · simp only [Prod.mk.injEq] at heq
      obtain ⟨rfl, rfl⟩ := heq
      have hnone : lastEdgeValue provides augment c m k rest = none := by
        apply lastEdgeValue_none
        intro e' i' hm'
        cases hv' : edgeValue provides augment c e' i' m k with
        | none => rfl
        | some v' =>
          obtain ⟨hs, hn⟩ := names_of_edgeValue provides augment c hv
          obtain ⟨hs', hn'⟩ := names_of_edgeValue provides augment c hv'
          exact (hp.1 (e', i') hm' hs hs' hn hn').elim
      rw [hnone, hv]
      rfl
    · rw [lastEdgeValue_complete hp.2 hrest hv]
      rfl

private theorem additional_deliverEdge (p : Pipe) (ei : Edge × Nat) :
    (deliverEdge provides augment c p ei).additional.keys =
      firstPositions p.additional.keys
        (if ei.1.source = c ∧ (edgeBag provides augment ei.1 ei.2).isSome then
          customNames (edgeMapping ei.1)
        else []) := by
  obtain ⟨e, i⟩ := ei
  unfold deliverEdge
  by_cases hs : e.source = c
  · by_cases hkeys : (edgeMapping e).keys = []
    · have hc : customNames (edgeMapping e) = [] := by simp [customNames, hkeys]
      simp only [hs, hkeys, ne_eq, not_true_eq_false, and_false, ite_false, hc, ite_self]
      rfl
    · cases hb : edgeBag provides augment e i with
      | none => simp [hs, hkeys]; rfl
      | some bag =>
        simp only [hs, hkeys, ne_eq, not_false_eq_true, and_self, ite_true, Option.isSome_some]
        exact additional_deliverMechanisms _ _ _
  · simp [hs]
    rfl

private theorem additional_foldEdges :
    ∀ (p : Pipe) (L : List (Edge × Nat)),
      (L.foldl (deliverEdge provides augment c) p).additional.keys =
        firstPositions p.additional.keys
          (L.flatMap fun ei =>
            if ei.1.source = c ∧ (edgeBag provides augment ei.1 ei.2).isSome then
              customNames (edgeMapping ei.1)
            else [])
  | p, [] => rfl
  | p, ei :: rest => by
    rw [List.foldl_cons, additional_foldEdges _ rest, additional_deliverEdge, List.flatMap_cons,
      firstPositions_append]

end Edges

/-- The connections of component `c` never deliver one key twice under one mechanism, nor a key the
pipe they deliver into already holds. -/
structure EdgesNoCollision (edges : List Edge) (c : String) (start : Pipe) : Prop where
  /-- No key a connection of `c` names under a mechanism is one `start` holds there. Where `start`
  is the pipe the component's own injection block delivered, `self-inject-key-collision` (E0059)
  refuses a key both name under one mechanism. -/
  start_free : ∀ e ∈ edges, e.source = c → ∀ m k, Names (edgeMapping e) m k → start.get m k = none
  /-- No two connections of `c` name one key under one mechanism: `inject-key-collision` (E0155). -/
  apart : edges.Pairwise (fun e₁ e₂ => e₁.source = c → e₂.source = c →
    ∀ m k, Names (edgeMapping e₁) m k → Names (edgeMapping e₂) m k → False)

/-- The pipe of component `c` holds `v` under `m` and `k` after its connections delivered only where
the pipe they delivered into held it, or a connection of `c` delivers it. -/
theorem edgePipe_sound {provides : String → Option Bag} {augment : Nat → Option Bag}
    {edges : List Edge} {c : String} {start : Pipe} {m k v : String}
    (h : (edgePipe provides augment edges c start).get m k = some v) :
    start.get m k = some v ∨
      ∃ e i, (e, i) ∈ edges.zipIdx ∧ EdgeDelivers provides augment c e i m k v := by
  unfold edgePipe at h
  rw [get_withAll, get_foldEdges, Option.or_eq_some_iff] at h
  rcases h with h | ⟨_, h⟩
  · obtain ⟨e, i, hmem, hv⟩ := lastEdgeValue_sound provides augment c h
    exact Or.inr ⟨e, i, hmem, (edgeValue_eq_some provides augment c).mp hv⟩
  · exact Or.inl h

/-- Where the connections of `c` never deliver one key twice, nor a key already held, the pipe after
them holds every value the pipe before held and every value a connection of `c` delivers. -/
theorem edgePipe_complete {provides : String → Option Bag} {augment : Nat → Option Bag}
    {edges : List Edge} {c : String} {start : Pipe} {m k v : String}
    (hnc : EdgesNoCollision edges c start)
    (h : start.get m k = some v ∨
      ∃ e i, (e, i) ∈ edges.zipIdx ∧ EdgeDelivers provides augment c e i m k v) :
    (edgePipe provides augment edges c start).get m k = some v := by
  have hfst : edges.zipIdx.map Prod.fst = edges := List.zipIdx_map_fst 0 edges
  have hin : ∀ {e i}, (e, i) ∈ edges.zipIdx → e ∈ edges := fun hm => by
    rw [← hfst]
    exact List.mem_map_of_mem (f := Prod.fst) hm
  have hapart : edges.zipIdx.Pairwise (fun a b => a.1.source = c → b.1.source = c →
      Names (edgeMapping a.1) m k → Names (edgeMapping b.1) m k → False) := by
    have h' := hnc.apart
    rw [← hfst] at h'
    exact (List.pairwise_map.mp h').imp (fun hr hs₁ hs₂ hn₁ hn₂ => hr hs₁ hs₂ m k hn₁ hn₂)
  unfold edgePipe
  rw [get_withAll, get_foldEdges]
  rcases h with h | ⟨e, i, hmem, hd⟩
  · have hnone : lastEdgeValue provides augment c m k edges.zipIdx = none := by
      apply lastEdgeValue_none
      intro e' i' hm'
      cases hv' : edgeValue provides augment c e' i' m k with
      | none => rfl
      | some v' =>
        obtain ⟨hs', hn'⟩ := names_of_edgeValue provides augment c hv'
        have := hnc.start_free e' (hin hm') hs' m k hn'
        rw [this] at h
        cases h
    rw [hnone, h]
    rfl
  · rw [lastEdgeValue_complete provides augment c hapart hmem
      ((edgeValue_eq_some provides augment c).mpr hd)]
    rfl

/-- Every entry of a connection of `c` reads a key the bag it reads holds. -/
structure EdgesPublished (provides : String → Option Bag) (augment : Nat → Option Bag)
    (edges : List Edge) (c : String) : Prop where
  /-- `invalid-inject-key` (E0156) refuses a `from:` naming a key the target's Component does not
  declare, the empty key included, and `uses-inject-value` (E0362) an entry carrying `value:` in
  place of `from:`. `provides-contract-unfulfilled` (E0055) refuses a declared key the target's
  Recipe does not publish, `no-recipe-resolved` (E0099) a target no Recipe is bound to, and
  `unresolvable-uri` (E0114) a target whose type no catalog holds. `dangling-uses-target` (E0066)
  and `uses-target-not-active` (E0077) make every target a node, with `duplicate-connection-alias`
  (E0319) keeping each connection's check on its own edge, and the build evaluates provides for every
  node, so the bag is there. -/
  reads_published : ∀ e i, (e, i) ∈ edges.zipIdx → e.source = c →
    ∀ m km k p, (edgeMapping e).get? m = some km → km.get? k = some p →
      ∃ bag, edgeBag provides augment e i = some bag ∧ (bag.get? p).isSome

/-- Where the connections of `c` never deliver one key twice, nor a key already held, and every
entry reads a key its bag holds, every entry of every connection of `c` is delivered. -/
theorem edgePipe_every_entry_delivered {provides : String → Option Bag}
    {augment : Nat → Option Bag} {edges : List Edge} {c : String} {start : Pipe}
    {e : Edge} {i : Nat} {m k p : String} {km : OMap String}
    (hnc : EdgesNoCollision edges c start) (hpub : EdgesPublished provides augment edges c)
    (he : (e, i) ∈ edges.zipIdx) (hs : e.source = c)
    (hm : (edgeMapping e).get? m = some km) (hk : km.get? k = some p) :
    ∃ v, EdgeDelivers provides augment c e i m k v ∧
      (edgePipe provides augment edges c start).get m k = some v := by
  obtain ⟨bag, hb, hp⟩ := hpub.reads_published e i he hs m km k p hm hk
  obtain ⟨v, hv⟩ := Option.isSome_iff_exists.mp hp
  have hd : EdgeDelivers provides augment c e i m k v := ⟨hs, km, p, bag, hm, hk, hb, hv⟩
  exact ⟨v, hd, edgePipe_complete hnc (Or.inr ⟨e, i, he, hd⟩)⟩

/-! ### What an attachment delivers -/

/-- What the attachment block `b` delivers under `m` and `k`, if its key is free. -/
private def blockValue (b : AttachmentInjectBlock) (m k : String) : Option String :=
  ((b.mapping.get? m).bind (fun km => km.get? k)).bind (b.provides.getD OMap.empty).get?

/-- What the first of the blocks delivering under `m` and `k` delivers. -/
private def firstBlockValue (m k : String) : List AttachmentInjectBlock → Option String
  | [] => none
  | b :: rest => (blockValue b m k).or (firstBlockValue m k rest)

private theorem get?_claimEntries (bag : Bag) (k : String) :
    ∀ (d : Bag) (l : List (String × String)), (l.map Prod.fst).Nodup →
      (l.foldl (claimKey bag) d).get? k =
        (d.get? k).or ((OMap.lookup k l).bind bag.get?)
  | d, [], _ => by simp [OMap.lookup]
  | d, (lk, pk) :: rest, hnd => by
    rw [List.foldl_cons]
    simp only [List.map_cons, List.nodup_cons] at hnd
    rw [get?_claimEntries bag k _ rest hnd.2]
    unfold claimKey
    by_cases hk : lk = k
    · subst hk
      rw [lookup_eq_none hnd.2 hnd.1, lookup_cons_self]
      cases hd : d.get? lk with
      | some x => simp [hd]
      | none => cases hb : bag.get? pk <;> simp [hd, hb]
    · rw [lookup_cons_ne hk]
      by_cases hheld : (d.get? lk).isSome
      · simp [hheld]
      · cases hb : bag.get? pk <;> simp [hheld, OMap.get?_set_ne (Ne.symm hk)]

private theorem get_deliverBlock (p : Pipe) (b : AttachmentInjectBlock) (m k : String) :
    (deliverBlock p b).get m k = (p.get m k).or (blockValue b m k) := by
  unfold deliverBlock blockValue
  rw [get_deliverMechanisms]
  cases b.mapping.get? m with
  | none => simp [Option.or_none]
  | some km =>
    simp only [Option.bind_some, claimKeys]
    rw [get?_claimEntries _ k _ _ km.distinct, held_eq_get]
    rfl

private theorem get_foldBlocks (m k : String) :
    ∀ (p : Pipe) (L : List AttachmentInjectBlock),
      (L.foldl deliverBlock p).get m k = (p.get m k).or (firstBlockValue m k L)
  | p, [] => by simp [firstBlockValue, Option.or_none]
  | p, b :: rest => by
    rw [List.foldl_cons, get_foldBlocks m k _ rest, get_deliverBlock, firstBlockValue,
      Option.or_assoc]

private theorem blockValue_eq_some {b : AttachmentInjectBlock} {m k v : String} :
    blockValue b m k = some v ↔ BlockDelivers b m k v := by
  unfold blockValue BlockDelivers
  simp only [Option.bind_eq_some_iff]
  constructor
  · rintro ⟨p, ⟨km, hm, hk⟩, hv⟩
    cases hp : b.provides with
    | none => simp [hp] at hv
    | some bag =>
      rw [hp] at hv
      exact ⟨km, p, bag, hm, hk, rfl, hv⟩
  · rintro ⟨km, p, bag, hm, hk, hp, hv⟩
    exact ⟨p, ⟨km, hm, hk⟩, by rw [hp]; exact hv⟩

private theorem names_of_blockValue {b : AttachmentInjectBlock} {m k v : String}
    (h : blockValue b m k = some v) : Names b.mapping m k := by
  obtain ⟨km, p, _, hm, hk, _⟩ := blockValue_eq_some.mp h
  exact ⟨km, p, hm, hk⟩

private theorem firstBlockValue_sound {m k v : String} :
    ∀ {L : List AttachmentInjectBlock}, firstBlockValue m k L = some v →
      ∃ b ∈ L, blockValue b m k = some v
  | [], h => by simp [firstBlockValue] at h
  | b :: rest, h => by
    rw [firstBlockValue, Option.or_eq_some_iff] at h
    rcases h with h | ⟨_, h⟩
    · exact ⟨b, List.mem_cons_self, h⟩
    · obtain ⟨b', hmem, hv⟩ := firstBlockValue_sound h
      exact ⟨b', List.mem_cons_of_mem _ hmem, hv⟩

private theorem firstBlockValue_complete {m k v : String} :
    ∀ {L : List AttachmentInjectBlock},
      L.Pairwise (fun b₁ b₂ => ∀ v', BlockDelivers b₁ m k v' → Names b₂.mapping m k → False) →
      ∀ {b}, b ∈ L → blockValue b m k = some v → firstBlockValue m k L = some v
  | [], _, _, hmem, _ => by simp at hmem
  | b₀ :: rest, hp, b, hmem, hv => by
    rw [List.pairwise_cons] at hp
    rw [firstBlockValue]
    rcases List.mem_cons.mp hmem with rfl | hrest
    · rw [hv]
      rfl
    · have hnone : blockValue b₀ m k = none := by
        cases hv₀ : blockValue b₀ m k with
        | none => rfl
        | some v₀ =>
          exact (hp.1 b hrest v₀ (blockValue_eq_some.mp hv₀) (names_of_blockValue hv)).elim
      rw [hnone, firstBlockValue_complete hp.2 hrest hv]
      rfl

/-! ## The attachments -/

/-- No attachment's inject block names a key already held under its mechanism. -/
structure AttachmentsNoCollision (blocks : List AttachmentInjectBlock) (start : Pipe) : Prop where
  /-- No key an attachment's block names under a mechanism is one `start` holds there, where `start`
  is the pipe the component's own block and its connections delivered:
  `attachment-inject-key-collision` (E0034). -/
  start_free : ∀ b ∈ blocks, ∀ m k, Names b.mapping m k → start.get m k = none
  /-- No attachment's block names a key under a mechanism where an earlier attachment's block
  delivered it: `attachment-inject-key-collision` (E0034). -/
  apart : blocks.Pairwise (fun b₁ b₂ => ∀ m k v, BlockDelivers b₁ m k v → Names b₂.mapping m k → False)

/-- The pipe holds `v` under `m` and `k` after the attachments delivered only where the pipe they
delivered into held it, or an attachment's block delivers it. -/
theorem attachmentPipe_sound {blocks : List AttachmentInjectBlock} {start : Pipe} {m k v : String}
    (h : (attachmentPipe blocks start).get m k = some v) :
    start.get m k = some v ∨ ∃ b ∈ blocks, BlockDelivers b m k v := by
  unfold attachmentPipe at h
  rw [get_withAll, get_foldBlocks, Option.or_eq_some_iff] at h
  rcases h with h | ⟨_, h⟩
  · exact Or.inl h
  · obtain ⟨b, hmem, hv⟩ := firstBlockValue_sound h
    exact Or.inr ⟨b, hmem, blockValue_eq_some.mp hv⟩

/-- Where no attachment's block names a key already held, the pipe after the attachments holds every
value the pipe before held and every value an attachment's block delivers. -/
theorem attachmentPipe_complete {blocks : List AttachmentInjectBlock} {start : Pipe}
    {m k v : String} (hnc : AttachmentsNoCollision blocks start)
    (h : start.get m k = some v ∨ ∃ b ∈ blocks, BlockDelivers b m k v) :
    (attachmentPipe blocks start).get m k = some v := by
  unfold attachmentPipe
  rw [get_withAll, get_foldBlocks]
  rcases h with h | ⟨b, hmem, hd⟩
  · rw [h]
    rfl
  · have hv := blockValue_eq_some.mpr hd
    have hfree := hnc.start_free b hmem m k (names_of_blockValue hv)
    have hapart := hnc.apart.imp (fun hr v' hd' hn => hr m k v' hd' hn)
    rw [hfree, firstBlockValue_complete hapart hmem hv]
    rfl

/-- Every entry of an attachment's inject block reads a key the attachment's evaluated provides
hold. -/
structure AttachmentsPublished (blocks : List AttachmentInjectBlock) : Prop where
  /-- `invalid-inject-key` (E0156) refuses an entry whose `from:` names a key the attachment's
  FeatureRecipe does not publish. It does not refuse such an entry where that FeatureRecipe reads the
  attachment's entries itself at `.inject`, and it marks no entry of an attachment rendering once for
  its boundary where no boundary holding the component made that evaluation; no check enforces this
  field in those two cases. -/
  reads_published : ∀ b ∈ blocks, ∀ m km k p, b.mapping.get? m = some km → km.get? k = some p →
    ∃ bag, b.provides = some bag ∧ (bag.get? p).isSome

/-- Where no attachment's block names a key already held, and every entry reads a key its
attachment's provides hold, every entry of every attachment's block is delivered. -/
theorem attachmentPipe_every_entry_delivered {blocks : List AttachmentInjectBlock} {start : Pipe}
    {b : AttachmentInjectBlock} {m k p : String} {km : OMap String}
    (hnc : AttachmentsNoCollision blocks start) (hpub : AttachmentsPublished blocks)
    (hb : b ∈ blocks) (hm : b.mapping.get? m = some km) (hk : km.get? k = some p) :
    ∃ v, BlockDelivers b m k v ∧ (attachmentPipe blocks start).get m k = some v := by
  obtain ⟨bag, hprov, hp⟩ := hpub.reads_published b hb m km k p hm hk
  obtain ⟨v, hv⟩ := Option.isSome_iff_exists.mp hp
  have hd : BlockDelivers b m k v := ⟨km, p, bag, hm, hk, hprov, hv⟩
  exact ⟨v, hd, attachmentPipe_complete hnc (Or.inr ⟨b, hb, hd⟩)⟩

/-! ## Order -/

private theorem get?_foldSources (k : String) :
    ∀ (d : Bag) (S : List Bag),
      (S.foldl (fun acc b => foldSet acc b.entries) d).get? k =
        (S.reverse.findSome? (fun b => b.get? k)).or (d.get? k)
  | d, [] => by simp
  | d, b :: rest => by
    rw [List.foldl_cons, get?_foldSources k _ rest, get?_foldSet k d b.entries b.distinct,
      List.reverse_cons, List.findSome?_append, Option.or_assoc]
    have hb : [b].findSome? (fun b => b.get? k) = b.get? k := by
      cases h : b.get? k <;> simp [List.findSome?, h]
    rw [hb]
    rfl

private theorem keys_foldSources :
    ∀ (d : Bag) (S : List Bag),
      (S.foldl (fun acc b => foldSet acc b.entries) d).keys =
        firstPositions d.keys (S.flatMap OMap.keys)
  | d, [] => rfl
  | d, b :: rest => by
    rw [List.foldl_cons, keys_foldSources _ rest, keys_foldSet, List.flatMap_cons,
      firstPositions_append]
    rfl

/-- The order of the pipe's mechanisms. Within one mapping, env, file and arg come first where
present, then the custom mechanisms, sorted by name and each once. Across the connections of `c`,
the pipe keeps its custom mechanisms in the order the connections first name them: a connection names
the custom mechanisms of its mapping, sorted, where `c` is its source and it reads a bag. -/
theorem mechanism_order {V : Type} (src : OMap V) (provides : String → Option Bag)
    (augment : Nat → Option Bag) (edges : List Edge) (c : String) (start : Pipe) :
    (mechanisms src).map Prod.fst = coreMechanisms.filter (fun n => n ∈ src.keys) ++ customNames src ∧
    (customNames src).Pairwise (· ≤ ·) ∧
    (customNames src).Perm (src.keys.filter (fun n => !isCore n)) ∧
    (edgePipe provides augment edges c start).additional.keys =
      firstPositions start.additional.keys
        (edges.zipIdx.flatMap fun ei =>
          if ei.1.source = c ∧ (edgeBag provides augment ei.1 ei.2).isSome then
            customNames (edgeMapping ei.1)
          else []) := by
  refine ⟨map_fst_mechanisms src, customNames_sorted src, customNames_perm src, ?_⟩
  unfold edgePipe
  rw [additional_withAll]
  exact additional_foldEdges provides augment c start edges.zipIdx

/-- The merged view `.all`, which each stage of the pipe sets to `allOf` of its mechanisms: a key's
value is the one the last of `allSources` holding the key gives, and the keys come in the order they
first appear in `allSources`. -/
theorem all_order (p : Pipe) (k : String) :
    (allOf p).get? k = (allSources p).reverse.findSome? (fun b => b.get? k) ∧
    (allOf p).keys = firstPositions [] ((allSources p).flatMap OMap.keys) := by
  unfold allOf
  refine ⟨?_, ?_⟩
  · rw [get?_foldSources, OMap.get?_empty, Option.or_none]
  · rw [keys_foldSources, OMap.keys_empty]

end Wiring
