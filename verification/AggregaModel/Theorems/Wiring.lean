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

`noninterference` states that a component's pipe and its `uses` read the provides of no component
but itself and the targets of its connections: its own provides, because its own injection block
reads them, and its targets', because its connections do. `uses_projection` states what `uses`
holds: the component's connections to nodes, each under its alias, with the provides it may read of
its target. `readable_iff` says which those are: a key the target's Component declares and, where the
connection reaches an exported component that lists keys, one of the listed. `mayRead_whole`,
`mayRead_unlisted`, `mayRead_listed` and `readable_empty_list` take that apart by what the exported
component writes, a list left out and a list written empty kept apart. `edgePipe_reads_allowed`
states the same of the pipe: a value a connection delivers was read at a key the connection may
read, under the condition the build refuses a delivery by. `noninterference_readable` then limits
what `noninterference` holds fixed: two builds that differ only in keys a component's connections
may not read, the ones an exported component does not list included, give the component the same pipe
and the same `uses`. `stamp_only_delivered` states what the cross-boundary
placeholder stamp changes: only a value the pipe holds under a key a firing connection names, which
takes that connection's placeholder. `stamp_replaces_delivered` adds that, under the conditions
completeness needs, such a value is one the connection delivered.

## Routes beyond a component's own connections

Four more routes carry a component's provides, or rewrite what a pipe holds, and each stands as
follows.

- A FeatureRecipe rendering once for its boundary reads every connection with an end in that
  boundary, with the target's whole provides, or, where the connection reaches an exported
  component, the keys that one lists. Where a component's connection is drawn by an
  attachment bound to such a FeatureRecipe, the connection reads that FeatureRecipe's evaluation
  written over its target's provides (`edgeBag`). This is a route the author declares by attaching
  the FeatureRecipe, and `noninterference` covers it: it holds that evaluation fixed for each of the
  component's connections.
- A Feature attached to a component reads, in its own render, the provides of each component that
  connects to it, narrowed to that component's declaration. This reaches the attachments of the
  connection's target, not the pipe or the `uses` of the component that connects; the theorems here
  do not cover it.
- The provider's link exports receive the provides of each connection the cross-boundary link pass
  wires, to shape a provider-native reference in place of the placeholder the stamp wrote; the
  theorems here do not cover them.
- An attached FeatureRecipe's `injectMapping` may rewrite the pipe after the three deliveries.
  `nodePipes` is the pipe before those overlays, and the stamp runs after them.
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
  simp [customNames, List.mem_filter]

private theorem customNames_nodup {V : Type} (src : OMap V) : (customNames src).Nodup := by
  unfold customNames
  exact List.Nodup.sublist List.filter_sublist src.keys_nodup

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

private theorem nodup_selfOrder (es : OMap SelfEntry) : ((selfOrder es).map Prod.fst).Nodup :=
  es.distinct

private theorem lookup_selfOrder (k : String) (es : OMap SelfEntry) :
    OMap.lookup k (selfOrder es) = es.get? k :=
  rfl

private theorem get_selfPipe (entries : SelfEntries) (own : Bag) (m k : String) :
    (selfPipe entries own).get m k =
      (entries.get? m).bind (fun es => (es.get? k).bind (resolveSelfEntry own)) := by
  unfold selfPipe
  rw [get_withAll, get_deliverMechanisms]
  cases entries.get? m with
  | none => simp [get_emptyPipe]
  | some es =>
    simp only [Option.bind_some]
    rw [get?_setResolved _ k _ _ (nodup_selfOrder es), lookup_selfOrder, held_emptyPipe]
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
  FeatureRecipe does not publish. An attachment rendering once for its boundary always has an
  evaluation to read: `boundary-scope-attachment-not-declared-at-a-boundary` (E0259) halts where no
  boundary holding the component declares it, and `feature-type-mismatch` (E0013) where the
  declarations of one attachment disagree on its Feature type. E0156 does not refuse an entry where
  the FeatureRecipe reads the attachment's entries itself at `.inject`; no check enforces this field
  in that case. -/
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
present, then the custom mechanisms in the order the mapping names them, each once. Across the
connections of `c`, the pipe keeps its custom mechanisms in the order the connections first name
them: a connection names the custom mechanisms of its mapping, in its mapping's order, where `c` is
its source and it reads a bag. -/
theorem mechanism_order {V : Type} (src : OMap V) (provides : String → Option Bag)
    (augment : Nat → Option Bag) (edges : List Edge) (c : String) (start : Pipe) :
    (mechanisms src).map Prod.fst = coreMechanisms.filter (fun n => n ∈ src.keys) ++ customNames src ∧
    customNames src = src.keys.filter (fun n => !isCore n) ∧
    (edgePipe provides augment edges c start).additional.keys =
      firstPositions start.additional.keys
        (edges.zipIdx.flatMap fun ei =>
          if ei.1.source = c ∧ (edgeBag provides augment ei.1 ei.2).isSome then
            customNames (edgeMapping ei.1)
          else []) := by
  refine ⟨map_fst_mechanisms src, rfl, ?_⟩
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

/-! ## What a connection may read -/

private theorem get?_limit {keys : Option (List String)} {bag : Bag} {k v : String} :
    (limit keys bag).get? k = some v ↔ (∀ ks, keys = some ks → k ∈ ks) ∧ bag.get? k = some v := by
  cases keys with
  | none => simp [limit]
  | some ks => by_cases hk : k ∈ ks <;> simp [limit, OMap.get?_filter, hk]

private theorem narrow_eq_limit (declared : String → Option (List String)) (target : String)
    (bag : Bag) : narrow declared target bag = limit (declared target) bag := rfl

/-- What a consumer reads of a connection's target is what the connection may read and the target
publishes: the bag its templates read holds `v` at `k` exactly where the connection may read `k`
(`MayRead`) and the target's own bag holds `v` there. -/
theorem readable_iff {provides : String → Option Bag} {declared : String → Option (List String)}
    {exported : String → OMap ExportedComponent} {e : Edge} {k v : String} :
    (readable provides declared exported e).get? k = some v ↔
      MayRead declared exported e k ∧
        ((provides e.target).getD OMap.empty).get? k = some v := by
  unfold readable MayRead
  rw [get?_limit, narrow_eq_limit, get?_limit, ← and_assoc]
  constructor
  · rintro ⟨⟨h1, h2⟩, h3⟩
    exact ⟨⟨h2, h1⟩, h3⟩
  · rintro ⟨⟨h1, h2⟩, h3⟩
    exact ⟨⟨h2, h1⟩, h3⟩

/-- A connection to a whole component may read every key the component's Component declares. -/
theorem mayRead_whole {declared : String → Option (List String)}
    {exported : String → OMap ExportedComponent} {e : Edge} {k : String}
    (he : e.exportedComponent = none) :
    MayRead declared exported e k ↔ ∀ ks, declared e.target = some ks → k ∈ ks := by
  simp [MayRead, listedKeys, he]

/-- A connection to an exported component that writes no `provides` may read every key the target's
Component declares, as a connection to the whole component may. -/
theorem mayRead_unlisted {declared : String → Option (List String)}
    {exported : String → OMap ExportedComponent} {e : Edge} {k x : String} {c : ExportedComponent}
    (he : e.exportedComponent = some x) (hc : (exported e.target).get? x = some c)
    (hp : c.provides = none) :
    MayRead declared exported e k ↔ ∀ ks, declared e.target = some ks → k ∈ ks := by
  simp [MayRead, listedKeys, he, hc, hp]

/-- A connection to an exported component that lists keys may read those of them the target's
Component declares, and no other. -/
theorem mayRead_listed {declared : String → Option (List String)}
    {exported : String → OMap ExportedComponent} {e : Edge} {k x : String} {c : ExportedComponent}
    {l : List String} (he : e.exportedComponent = some x)
    (hc : (exported e.target).get? x = some c) (hp : c.provides = some l) :
    MayRead declared exported e k ↔ (∀ ks, declared e.target = some ks → k ∈ ks) ∧ k ∈ l := by
  simp [MayRead, listedKeys, he, hc, hp]

/-- A connection to an exported component whose list is written empty reads nothing, whatever the
target publishes. -/
theorem readable_empty_list {provides : String → Option Bag}
    {declared : String → Option (List String)} {exported : String → OMap ExportedComponent}
    {e : Edge} {x : String} {c : ExportedComponent} (he : e.exportedComponent = some x)
    (hc : (exported e.target).get? x = some c) (hp : c.provides = some []) :
    (readable provides declared exported e).keys = [] := by
  rw [List.eq_nil_iff_forall_not_mem]
  intro k hk
  obtain ⟨v, hv⟩ := Option.isSome_iff_exists.mp (OMap.mem_keys_iff_isSome.mp hk)
  have := (mayRead_listed he hc hp).mp (readable_iff.mp hv).1
  exact List.not_mem_nil this.2

/-- Every entry of a connection of `c` reads a key the connection may read. -/
structure EdgesReadable (declared : String → Option (List String))
    (exported : String → OMap ExportedComponent) (edges : List Edge) (c : String) : Prop where
  /-- `invalid-inject-key` (E0156) refuses a `from:` naming a key the target's Component does not
  declare and, on a connection to an exported component that lists keys, one the list does not
  hold. -/
  reads_allowed : ∀ e ∈ edges, e.source = c →
    ∀ m km k p, (edgeMapping e).get? m = some km → km.get? k = some p →
      MayRead declared exported e p

/-- Where every entry reads a key its connection may read, a value component `c`'s pipe holds after
its connections delivered was in the pipe before, or was read by one of them at a key that
connection may read. -/
theorem edgePipe_reads_allowed {provides : String → Option Bag} {augment : Nat → Option Bag}
    {declared : String → Option (List String)} {exported : String → OMap ExportedComponent}
    {edges : List Edge} {c : String} {start : Pipe} {m k v : String}
    (hr : EdgesReadable declared exported edges c)
    (h : (edgePipe provides augment edges c start).get m k = some v) :
    start.get m k = some v ∨
      ∃ e i p bag, (e, i) ∈ edges.zipIdx ∧ e.source = c ∧ MayRead declared exported e p ∧
        edgeBag provides augment e i = some bag ∧ bag.get? p = some v := by
  rcases edgePipe_sound h with h | ⟨e, i, hmem, hs, km, p, bag, hm, hk, hb, hv⟩
  · exact Or.inl h
  · have he : e ∈ edges := by
      rw [← List.zipIdx_map_fst 0 edges]
      exact List.mem_map_of_mem (f := Prod.fst) hmem
    exact Or.inr ⟨e, i, p, bag, hmem, hs, hr.reads_allowed e he hs m km k p hm hk, hb, hv⟩

/-! ## Supporting lemmas for the views of the connections -/

section Views

private theorem foldl_congr_of_mem {α β : Type} {f g : β → α → β} :
    ∀ (l : List α) (b : β), (∀ x ∈ l, ∀ b, f b x = g b x) → l.foldl f b = l.foldl g b
  | [], _, _ => rfl
  | x :: rest, b, h => by
    rw [List.foldl_cons, List.foldl_cons, h x List.mem_cons_self b]
    exact foldl_congr_of_mem rest _ (fun y hy => h y (List.mem_cons_of_mem _ hy))

private theorem mem_of_mem_zipIdx {edges : List Edge} {e : Edge} {i : Nat}
    (h : (e, i) ∈ edges.zipIdx) : e ∈ edges := by
  have hfst : edges.zipIdx.map Prod.fst = edges := List.zipIdx_map_fst 0 edges
  rw [← hfst]
  exact List.mem_map_of_mem (f := Prod.fst) h

private theorem edgePipe_congr {provides provides' : String → Option Bag}
    {augment augment' : Nat → Option Bag} {edges : List Edge} {c : String} (start : Pipe)
    (htargets : ∀ e ∈ edges, e.source = c → provides e.target = provides' e.target)
    (haugment : ∀ e i, (e, i) ∈ edges.zipIdx → e.source = c → augment i = augment' i) :
    edgePipe provides augment edges c start = edgePipe provides' augment' edges c start := by
  unfold edgePipe
  congr 1
  apply foldl_congr_of_mem
  intro ei hmem p
  obtain ⟨e, i⟩ := ei
  unfold deliverEdge
  dsimp only
  by_cases hs : e.source = c
  · have hb : edgeBag provides augment e i = edgeBag provides' augment' e i := by
      unfold edgeBag
      rw [haugment e i hmem hs, htargets e (mem_of_mem_zipIdx hmem) hs]
    rw [hb]
  · simp [hs]

private theorem updateAll_congr {V : Type} {f g : String → V → Bag → Bag} {l : List (String × V)}
    (p : Pipe) (h : ∀ mx ∈ l, f mx.1 mx.2 = g mx.1 mx.2) : updateAll p f l = updateAll p g l := by
  unfold updateAll
  apply foldl_congr_of_mem
  intro mx hm p
  rw [h mx hm]

/-- Two bags that agree on the keys a mechanism's map reads deliver the same through it. -/
private theorem resolveKeys_congr {km : OMap String} {bag bag' : Bag}
    (h : ∀ k p, km.get? k = some p → bag.get? p = bag'.get? p) (dest : Bag) :
    resolveKeys dest km bag = resolveKeys dest km bag' := by
  unfold resolveKeys setResolved
  apply foldl_congr_of_mem
  intro kp hm d
  rw [h kp.1 kp.2 (OMap.get?_eq_some_iff.mpr hm)]

/-- Two builds whose targets hold the same at every key a connection may read, and hold a bag at
all in the same places, give the pipes the same connections deliver into the same start. -/
private theorem edgePipe_congr_readable {provides provides' : String → Option Bag}
    {augment augment' : Nat → Option Bag} {declared : String → Option (List String)}
    {exported : String → OMap ExportedComponent} {edges : List Edge} {c : String} (start : Pipe)
    (hr : EdgesReadable declared exported edges c)
    (hbag : ∀ e ∈ edges, e.source = c → (provides e.target).isSome = (provides' e.target).isSome)
    (hreads : ∀ e ∈ edges, e.source = c →
      readable provides declared exported e = readable provides' declared exported e)
    (haugment : ∀ e i, (e, i) ∈ edges.zipIdx → e.source = c → augment i = augment' i) :
    edgePipe provides augment edges c start = edgePipe provides' augment' edges c start := by
  unfold edgePipe
  congr 1
  apply foldl_congr_of_mem
  intro ei hmem p
  obtain ⟨e, i⟩ := ei
  unfold deliverEdge
  dsimp only
  by_cases hs : e.source = c
  · have he := mem_of_mem_zipIdx hmem
    have hkey : ∀ q, MayRead declared exported e q →
        ((provides e.target).getD OMap.empty).get? q =
          ((provides' e.target).getD OMap.empty).get? q := by
      intro q hq
      apply Option.ext
      intro v
      have h1 := readable_iff (provides := provides) (declared := declared) (exported := exported)
        (e := e) (k := q) (v := v)
      have h2 := readable_iff (provides := provides') (declared := declared)
        (exported := exported) (e := e) (k := q) (v := v)
      rw [hreads e he hs] at h1
      constructor
      · intro hv
        exact (h2.mp (h1.mpr ⟨hq, hv⟩)).2
      · intro hv
        exact (h1.mp (h2.mpr ⟨hq, hv⟩)).2
    have hdeliver : ∀ {bag bag' : Bag},
        (∀ q, MayRead declared exported e q → bag.get? q = bag'.get? q) →
        deliverMechanisms p (edgeMapping e) (fun _ km dest => resolveKeys dest km bag) =
          deliverMechanisms p (edgeMapping e) (fun _ km dest => resolveKeys dest km bag') := by
      intro bag bag' hq
      unfold deliverMechanisms
      apply updateAll_congr
      intro mx hm
      funext dest
      exact resolveKeys_congr
        (fun k q hk => hq q (hr.reads_allowed e he hs mx.1 mx.2 k q (mem_mechanisms.mp hm) hk)) dest
    have hb := hbag e he hs
    unfold edgeBag
    rw [haugment e i hmem hs]
    cases ha : augment' i with
    | some added =>
      have := hdeliver (bag := foldSet ((provides e.target).getD OMap.empty) added.entries)
        (bag' := foldSet ((provides' e.target).getD OMap.empty) added.entries) (fun q hq => by
          rw [get?_foldSet q _ _ added.distinct, get?_foldSet q _ _ added.distinct, hkey q hq])
      simp only [this]
    | none =>
      cases hp : provides e.target with
      | none =>
        cases hp' : provides' e.target with
        | none => rfl
        | some _ => simp [hp, hp'] at hb
      | some bag =>
        cases hp' : provides' e.target with
        | none => simp [hp, hp'] at hb
        | some bag' =>
          have := hdeliver (bag := bag) (bag' := bag') (fun q hq => by
            have h := hkey q hq
            rw [hp, hp'] at h
            exact h)
          simp only [this]
  · simp [hs]

private theorem source_of_projected {nodes : List String} {c : String} {e : Edge}
    (h : projected nodes c e = true) : e.source = c := by
  simp only [projected, Bool.and_eq_true, decide_eq_true_eq] at h
  exact h.1

private theorem uses_congr {provides provides' : String → Option Bag}
    {declared declared' : String → Option (List String)}
    {exported exported' : String → OMap ExportedComponent} {nodes : List String}
    {edges : List Edge} {c : String}
    (hreads : ∀ e ∈ edges, e.source = c →
      readable provides declared exported e = readable provides' declared' exported' e) :
    uses provides declared exported nodes edges c =
      uses provides' declared' exported' nodes edges c := by
  unfold uses
  apply foldl_congr_of_mem
  intro e he acc
  by_cases hp : projected nodes c e = true
  · have hs := source_of_projected hp
    have hu : useOf provides declared exported e = useOf provides' declared' exported' e := by
      unfold useOf
      rw [hreads e he hs]
    simp [hp, hu]
  · simp [hp]

private theorem firstPositions_fresh :
    ∀ (acc l : List String), (acc ++ l).Nodup → firstPositions acc l = acc ++ l
  | acc, [], _ => by rw [firstPositions_nil, List.append_nil]
  | acc, n :: rest, h => by
    have hn : n ∉ acc := fun hm => (List.nodup_append.mp h).2.2 n hm n List.mem_cons_self rfl
    rw [firstPositions_cons, ite_eq_right hn,
      firstPositions_fresh (acc ++ [n]) rest (by simpa using h)]
    simp

end Views

/-! ## Non-interference -/

/-- A component's pipe and its `uses` read no provides but its own and those of its connections'
targets. Where two builds agree on component `c`'s own provides, on the provides and the declaration
of the target of each of `c`'s connections and the components that target exports, and on the bag a
FeatureRecipe rendering once for its boundary adds for each of `c`'s connections, `c`'s pipe at every
stage and its `uses` are the same in both. `c`'s own injection block and its attachments' blocks,
each with the evaluation it is read against, are the same in both. -/
theorem noninterference {entries : SelfEntries} {blocks : List AttachmentInjectBlock}
    {nodes : List String} {edges : List Edge} {c : String}
    {provides provides' : String → Option Bag} {augment augment' : Nat → Option Bag}
    {declared declared' : String → Option (List String)}
    {exported exported' : String → OMap ExportedComponent}
    (hown : provides c = provides' c)
    (htargets : ∀ e ∈ edges, e.source = c → provides e.target = provides' e.target)
    (haugment : ∀ e i, (e, i) ∈ edges.zipIdx → e.source = c → augment i = augment' i)
    (hdeclared : ∀ e ∈ edges, e.source = c → declared e.target = declared' e.target)
    (hexported : ∀ e ∈ edges, e.source = c → exported e.target = exported' e.target) :
    nodePipes entries blocks provides augment edges c =
        nodePipes entries blocks provides' augment' edges c ∧
      uses provides declared exported nodes edges c =
        uses provides' declared' exported' nodes edges c := by
  refine ⟨?_, uses_congr fun e he hs => ?_⟩
  · have hself : selfPipe entries ((provides c).getD OMap.empty) =
        selfPipe entries ((provides' c).getD OMap.empty) := by rw [hown]
    simp only [nodePipes]
    rw [hself, edgePipe_congr _ htargets haugment]
  · unfold readable listedKeys narrow
    rw [hdeclared e he hs, htargets e he hs, hexported e he hs]

/-- A component's pipe and its `uses` read nothing of a target beyond the keys its connections may
read. Where two builds agree on component `c`'s own provides, on what each of `c`'s connections may
read of its target (`readable`), on which targets have provides at all, and on the bag a
FeatureRecipe rendering once for its boundary adds for each of them, `c`'s pipe at every stage and
its `uses` are the same in both, whatever else the targets publish. A key an exported component does
not list is one of those: changing its value, or removing it, changes nothing for a component whose
connections all reach that exported component. -/
theorem noninterference_readable {entries : SelfEntries} {blocks : List AttachmentInjectBlock}
    {nodes : List String} {edges : List Edge} {c : String}
    {provides provides' : String → Option Bag} {augment augment' : Nat → Option Bag}
    {declared : String → Option (List String)} {exported : String → OMap ExportedComponent}
    (hr : EdgesReadable declared exported edges c)
    (hown : provides c = provides' c)
    (hbag : ∀ e ∈ edges, e.source = c → (provides e.target).isSome = (provides' e.target).isSome)
    (hreads : ∀ e ∈ edges, e.source = c →
      readable provides declared exported e = readable provides' declared exported e)
    (haugment : ∀ e i, (e, i) ∈ edges.zipIdx → e.source = c → augment i = augment' i) :
    nodePipes entries blocks provides augment edges c =
        nodePipes entries blocks provides' augment' edges c ∧
      uses provides declared exported nodes edges c =
        uses provides' declared exported nodes edges c := by
  refine ⟨?_, uses_congr hreads⟩
  have hself : selfPipe entries ((provides c).getD OMap.empty) =
      selfPipe entries ((provides' c).getD OMap.empty) := by rw [hown]
  simp only [nodePipes]
  rw [hself, edgePipe_congr_readable _ hr hbag hreads haugment]

/-! ## The uses projection -/

/-- No two of component `c`'s connections to nodes are held under one key in its `uses`. -/
structure AliasesUnique (nodes : List String) (edges : List Edge) (c : String) : Prop where
  /-- `duplicate-connection-alias` (E0319) refuses a connection of a component under an alias another
  connection of the component already holds, on any socket. The key `uses` holds a connection to a
  node under is that alias: a keyed entry's alias is a name the schemas require to be non-empty, and
  a list entry's alias is its target as written, which names a node only where it is not empty. -/
  distinct : ((edges.filter (projected nodes c)).map connectionAlias).Nodup

/-- Where no two of component `c`'s connections to nodes share an alias, `uses` holds exactly those
connections, in the graph's order: each under its alias, or its target where it carries none, with
its target, its socket, the exported component it reaches where it reaches one, and the provides it
may read of its target (`readable`). -/
theorem uses_projection {provides : String → Option Bag} {declared : String → Option (List String)}
    {exported : String → OMap ExportedComponent} {nodes : List String} {edges : List Edge}
    {c : String} (hu : AliasesUnique nodes edges c) :
    (uses provides declared exported nodes edges c).entries =
      (edges.filter (projected nodes c)).map
        (fun e => (connectionAlias e, useOf provides declared exported e)) := by
  have hkeys : ((edges.filter (projected nodes c)).map
      (fun e => (connectionAlias e, useOf provides declared exported e))).map Prod.fst =
        (edges.filter (projected nodes c)).map connectionAlias := by
    simp [List.map_map]
  have hnd : (((edges.filter (projected nodes c)).map
      (fun e => (connectionAlias e, useOf provides declared exported e))).map Prod.fst).Nodup := by
    rw [hkeys]
    exact hu.distinct
  have hfold : uses provides declared exported nodes edges c = foldSet OMap.empty
      ((edges.filter (projected nodes c)).map
        (fun e => (connectionAlias e, useOf provides declared exported e))) := by
    unfold uses foldSet
    rw [List.foldl_map, List.foldl_filter]
  have h := OMap.ext (m₁ := uses provides declared exported nodes edges c) (m₂ := ⟨_, hnd⟩) ?_ ?_
  · exact congrArg OMap.entries h
  · rw [hfold, keys_foldSet, OMap.keys_empty, firstPositions_fresh [] _ (by simpa using hnd)]
    rfl
  · intro k
    rw [hfold, get?_foldSet k OMap.empty _ hnd, OMap.get?_empty, Option.or_none]
    rfl

/-! ## The cross-boundary placeholder stamp -/

section Stamp

/-! ### Folds that carry a flag -/

private theorem foldl_flag_mono {α β : Type} (f : β × Bool → α → β × Bool)
    (hmono : ∀ acc x, acc.2 = true → (f acc x).2 = true) :
    ∀ (l : List α) (acc : β × Bool), acc.2 = true → (l.foldl f acc).2 = true
  | [], _, h => h
  | x :: rest, acc, h => foldl_flag_mono f hmono rest (f acc x) (hmono acc x h)

private theorem foldl_unflagged {α β : Type} (f : β × Bool → α → β × Bool)
    (hmono : ∀ acc x, acc.2 = true → (f acc x).2 = true)
    (hkeep : ∀ acc x, (f acc x).2 = false → f acc x = acc) :
    ∀ (l : List α) (acc : β × Bool), (l.foldl f acc).2 = false → l.foldl f acc = acc
  | [], _, _ => rfl
  | x :: rest, acc, h => by
    rw [List.foldl_cons] at h ⊢
    have hx : (f acc x).2 = false := by
      cases hfx : (f acc x).2 with
      | false => rfl
      | true =>
        rw [foldl_flag_mono f hmono rest (f acc x) hfx] at h
        cases h
    rw [foldl_unflagged f hmono hkeep rest (f acc x) h, hkeep acc x hx]

private theorem foldl_keeps {α β γ : Type} (f : β × Bool → α → β × Bool) (g : β → γ)
    (h : ∀ acc x, g (f acc x).1 = g acc.1) :
    ∀ (l : List α) (acc : β × Bool), g (l.foldl f acc).1 = g acc.1
  | [], _ => rfl
  | x :: rest, acc => by
    rw [List.foldl_cons, foldl_keeps f g h rest (f acc x), h acc x]

/-! ### One mechanism's map -/

private theorem stampKey_mono (ph : String → String) (acc : Bag × Bool) (kp : String × String)
    (h : acc.2 = true) : (stampKey ph acc kp).2 = true := by
  unfold stampKey
  split
  · rfl
  · exact h

private theorem stampKey_keep (ph : String → String) (acc : Bag × Bool) (kp : String × String)
    (h : (stampKey ph acc kp).2 = false) : stampKey ph acc kp = acc := by
  by_cases hs : (acc.1.get? kp.1).isSome = true
  · simp [stampKey, hs] at h
  · simp [stampKey, hs]

private theorem stampKey_keys (ph : String → String) (acc : Bag × Bool) (kp : String × String) :
    (stampKey ph acc kp).1.keys = acc.1.keys := by
  by_cases hs : (acc.1.get? kp.1).isSome = true
  · simp only [stampKey, hs, ite_true]
    exact OMap.keys_set_mem (OMap.mem_keys_iff_isSome.mpr hs)
  · simp [stampKey, hs]

private theorem get?_stampKeyFold (ph : String → String) (k : String) :
    ∀ (acc : Bag × Bool) (l : List (String × String)), (l.map Prod.fst).Nodup →
      (l.foldl (stampKey ph) acc).1.get? k =
        (acc.1.get? k).map (fun v => ((OMap.lookup k l).map ph).getD v)
  | acc, [], _ => by simp [OMap.lookup]
  | acc, (k₀, p₀) :: rest, hnd => by
    rw [List.foldl_cons]
    simp only [List.map_cons, List.nodup_cons] at hnd
    rw [get?_stampKeyFold ph k _ rest hnd.2]
    by_cases hk : k₀ = k
    · subst hk
      rw [lookup_eq_none hnd.2 hnd.1, lookup_cons_self]
      cases hg : acc.1.get? k₀ with
      | none => simp [stampKey, hg]
      | some w => simp [stampKey, hg]
    · rw [lookup_cons_ne hk]
      by_cases hs : (acc.1.get? k₀).isSome = true
      · simp [stampKey, hs, OMap.get?_set_ne (Ne.symm hk)]
      · simp [stampKey, hs]

private theorem stampKeyFold_flag (ph : String → String) :
    ∀ (acc : Bag × Bool) (l : List (String × String)),
      (l.foldl (stampKey ph) acc).2 = true →
        acc.2 = true ∨ ∃ kp ∈ l, (acc.1.get? kp.1).isSome = true
  | acc, [], h => Or.inl h
  | acc, kp :: rest, h => by
    rw [List.foldl_cons] at h
    by_cases hs : (acc.1.get? kp.1).isSome = true
    · exact Or.inr ⟨kp, List.mem_cons_self, hs⟩
    · have hst : stampKey ph acc kp = acc := by simp [stampKey, hs]
      rw [hst] at h
      rcases stampKeyFold_flag ph acc rest h with h | ⟨kp', hm, hs'⟩
      · exact Or.inl h
      · exact Or.inr ⟨kp', List.mem_cons_of_mem _ hm, hs'⟩

private theorem get?_stampKeys (ph : String → String) (dest : Bag) (km : OMap String) (k : String) :
    (stampKeys ph dest km).1.get? k = (dest.get? k).map (fun v => ((km.get? k).map ph).getD v) :=
  get?_stampKeyFold ph k (dest, false) km.entries km.distinct

private theorem keys_stampKeys (ph : String → String) (dest : Bag) (km : OMap String) :
    (stampKeys ph dest km).1.keys = dest.keys :=
  foldl_keeps (stampKey ph) OMap.keys (stampKey_keys ph) km.entries (dest, false)

private theorem stampKeys_unflagged (ph : String → String) (dest : Bag) (km : OMap String)
    (h : (stampKeys ph dest km).2 = false) : (stampKeys ph dest km).1 = dest := by
  unfold stampKeys at h ⊢
  rw [foldl_unflagged (stampKey ph) (stampKey_mono ph) (stampKey_keep ph) km.entries (dest, false)
    h]

private theorem mech_of_stamped {ph : String → String} {q : Pipe} {n : String} {km : OMap String}
    (h : (stampKeys ph (q.held n) km).2 = true) : q.mech n = some (q.held n) := by
  rcases stampKeyFold_flag ph (q.held n, false) km.entries h with h | ⟨kp, _, hs⟩
  · cases h
  · unfold Pipe.held at hs ⊢
    cases hm : q.mech n with
    | none =>
      rw [hm] at hs
      simp at hs
    | some b => rfl

/-! ### One mechanism of a connection -/

private theorem all_update (p : Pipe) (n : String) (f : Bag → Bag) :
    (p.update n f).all = p.all := by
  unfold Pipe.update
  split
  · rfl
  · split
    · rfl
    · split <;> rfl

private theorem mech_stampMechanism_ne (placeholder : LinkKey → String) (e : Edge)
    (acc : Pipe × Bool) (n : String) (km : OMap String) {m : String} (h : m ≠ n) :
    (stampMechanism placeholder e acc (n, km)).1.mech m = acc.1.mech m := by
  dsimp only [stampMechanism]
  split
  · exact (mech_update _ _ _ _).trans (ite_eq_right h)
  · rfl

private theorem get_stampMechanism (placeholder : LinkKey → String) (e : Edge) (acc : Pipe × Bool)
    (n : String) (km : OMap String) (m k : String) :
    (stampMechanism placeholder e acc (n, km)).1.get m k =
      if m = n then
        (stampKeys (fun pk => placeholder (linkKey e pk)) (acc.1.held n) km).1.get? k
      else acc.1.get m k := by
  dsimp only [stampMechanism]
  split
  · unfold Pipe.get
    rw [mech_update]
    by_cases hm : m = n
    · simp [hm]
    · simp [hm]
  · rename_i hr
    by_cases hm : m = n
    · subst hm
      rw [ite_eq_left rfl, stampKeys_unflagged _ _ _ (by simpa using hr), held_eq_get]
    · rw [ite_eq_right hm]

private theorem mech_keys_stampMechanism (placeholder : LinkKey → String) (e : Edge)
    (acc : Pipe × Bool) (n : String) (km : OMap String) (m : String) :
    ((stampMechanism placeholder e acc (n, km)).1.mech m).map OMap.keys =
      (acc.1.mech m).map OMap.keys := by
  by_cases hm : m = n
  · subst hm
    dsimp only [stampMechanism]
    split
    · rename_i hr
      rw [mech_update, ite_eq_left rfl, mech_of_stamped hr]
      simp only [Option.map_some]
      rw [keys_stampKeys]
    · rfl
  · rw [mech_stampMechanism_ne _ _ _ _ _ hm]

private theorem additional_keys_stampMechanism (placeholder : LinkKey → String) (e : Edge)
    (acc : Pipe × Bool) (n : String) (km : OMap String) :
    (stampMechanism placeholder e acc (n, km)).1.additional.keys =
      acc.1.additional.keys := by
  dsimp only [stampMechanism]
  split
  · rename_i hr
    have hmech := mech_of_stamped hr
    dsimp only
    rw [additional_update]
    cases hc : isCore n
    · have h1 : n ≠ "env" ∧ n ≠ "file" ∧ n ≠ "arg" := by
        simpa [isCore, coreMechanisms] using hc
      have hget : acc.1.mech n = acc.1.additional.get? n := by
        unfold Pipe.mech
        simp [h1.1, h1.2.1, h1.2.2]
      rw [hget] at hmech
      have hmem : n ∈ acc.1.additional.keys := OMap.mem_keys_iff_isSome.mpr (by rw [hmech]; rfl)
      simp [firstPositions_cons, firstPositions_nil, hmem]
    · simp
  · rfl

private theorem all_stampMechanism (placeholder : LinkKey → String) (e : Edge) (acc : Pipe × Bool)
    (n : String) (km : OMap String) :
    (stampMechanism placeholder e acc (n, km)).1.all = acc.1.all := by
  dsimp only [stampMechanism]
  split
  · exact all_update _ _ _
  · rfl

private theorem stampMechanism_mono (placeholder : LinkKey → String) (e : Edge)
    (acc : Pipe × Bool) (mk : String × OMap String) (h : acc.2 = true) :
    (stampMechanism placeholder e acc mk).2 = true := by
  dsimp only [stampMechanism]
  split
  · rfl
  · exact h

private theorem stampMechanism_keep (placeholder : LinkKey → String) (e : Edge)
    (acc : Pipe × Bool) (mk : String × OMap String)
    (h : (stampMechanism placeholder e acc mk).2 = false) :
    stampMechanism placeholder e acc mk = acc := by
  dsimp only [stampMechanism] at h ⊢
  split
  · rename_i hr
    rw [ite_eq_left hr] at h
    cases h
  · rfl

/-! ### One connection -/

/-- What connection `e`'s mapping names local key `k` under mechanism `m` as. -/
private def edgeName (e : Edge) (m k : String) : Option String :=
  ((edgeMapping e).get? m).bind (fun km => km.get? k)

private theorem edgeName_isSome {e : Edge} {m k : String} :
    (edgeName e m k).isSome = true ↔ Names (edgeMapping e) m k := by
  unfold edgeName Names
  cases hm : (edgeMapping e).get? m with
  | none => simp
  | some km =>
    cases hk : km.get? k with
    | none => simp [hk]
    | some p => simp [hk]

private theorem get_stampMechanismFold (placeholder : LinkKey → String) (e : Edge) (m k : String) :
    ∀ (acc : Pipe × Bool) (l : List (String × OMap String)), (l.map Prod.fst).Nodup →
      (l.foldl (stampMechanism placeholder e) acc).1.get m k =
        match OMap.lookup m l with
        | some km => (stampKeys (fun pk => placeholder (linkKey e pk)) (acc.1.held m) km).1.get? k
        | none => acc.1.get m k
  | acc, [], _ => rfl
  | acc, (n, km₀) :: rest, hnd => by
    rw [List.foldl_cons]
    simp only [List.map_cons, List.nodup_cons] at hnd
    rw [get_stampMechanismFold placeholder e m k _ rest hnd.2]
    by_cases hmn : n = m
    · subst hmn
      rw [lookup_eq_none hnd.2 hnd.1, lookup_cons_self]
      dsimp only
      rw [get_stampMechanism, ite_eq_left rfl]
    · rw [lookup_cons_ne hmn]
      have hheld : (stampMechanism placeholder e acc (n, km₀)).1.held m = acc.1.held m := by
        unfold Pipe.held
        rw [mech_stampMechanism_ne _ _ _ _ _ (Ne.symm hmn)]
      cases OMap.lookup m rest with
      | some km => simp only [hheld]
      | none =>
        dsimp only
        rw [get_stampMechanism, ite_eq_right (Ne.symm hmn)]

private theorem get_stampEdge (placeholder : LinkKey → String) (acc : Pipe × Bool) (e : Edge)
    (m k : String) :
    (stampEdge placeholder acc e).1.get m k =
      (acc.1.get m k).map
        (fun v => ((edgeName e m k).map (fun pk => placeholder (linkKey e pk))).getD v) := by
  unfold stampEdge
  rw [get_stampMechanismFold placeholder e m k acc _ (nodup_mechanisms _), lookup_mechanisms]
  unfold edgeName
  cases (edgeMapping e).get? m with
  | none => simp
  | some km =>
    dsimp only
    rw [get?_stampKeys, held_eq_get]
    rfl

private theorem stampEdge_keeps {γ : Type} (placeholder : LinkKey → String) (g : Pipe → γ)
    (h : ∀ (e : Edge) (acc : Pipe × Bool) (n : String) (km : OMap String),
      g (stampMechanism placeholder e acc (n, km)).1 = g acc.1)
    (acc : Pipe × Bool) (e : Edge) : g (stampEdge placeholder acc e).1 = g acc.1 :=
  foldl_keeps (stampMechanism placeholder e) g (fun acc' x => h e acc' x.1 x.2) _ acc

private theorem stampEdge_mono (placeholder : LinkKey → String) (acc : Pipe × Bool) (e : Edge)
    (h : acc.2 = true) : (stampEdge placeholder acc e).2 = true :=
  foldl_flag_mono (stampMechanism placeholder e) (stampMechanism_mono placeholder e) _ acc h

private theorem stampEdge_keep (placeholder : LinkKey → String) (acc : Pipe × Bool) (e : Edge)
    (h : (stampEdge placeholder acc e).2 = false) : stampEdge placeholder acc e = acc :=
  foldl_unflagged (stampMechanism placeholder e) (stampMechanism_mono placeholder e)
    (stampMechanism_keep placeholder e) _ acc h

/-! ### The connections of the component -/

variable (placeholder : LinkKey → String) (firing : Edge → Nat → Bool) (c : String)

private theorem stampStep_mono (acc : Pipe × Bool) (ei : Edge × Nat) (h : acc.2 = true) :
    (stampStep placeholder firing c acc ei).2 = true := by
  unfold stampStep
  split
  · exact stampEdge_mono placeholder acc ei.1 h
  · exact h

private theorem stampStep_keep (acc : Pipe × Bool) (ei : Edge × Nat)
    (h : (stampStep placeholder firing c acc ei).2 = false) :
    stampStep placeholder firing c acc ei = acc := by
  unfold stampStep at h ⊢
  split
  · rename_i hc
    rw [ite_eq_left hc] at h
    exact stampEdge_keep placeholder acc ei.1 h
  · rfl

private theorem stampFold_keeps {γ : Type} (g : Pipe → γ)
    (h : ∀ (e : Edge) (acc : Pipe × Bool) (n : String) (km : OMap String),
      g (stampMechanism placeholder e acc (n, km)).1 = g acc.1) :
    ∀ (L : List (Edge × Nat)) (acc : Pipe × Bool),
      g (L.foldl (stampStep placeholder firing c) acc).1 = g acc.1 :=
  foldl_keeps _ g (fun acc ei => by
    unfold stampStep
    split
    · exact stampEdge_keeps placeholder g h acc ei.1
    · rfl)

/-- The value one connection leaves at `m` and `k` over a held value `v`: its placeholder for the
provides key it names the key as, where it fires for `c` and names the key, and `v` otherwise. -/
private def stampedStep (m k : String) (v : String) (ei : Edge × Nat) : String :=
  if ei.1.source = c ∧ firing ei.1 ei.2 = true then
    ((edgeName ei.1 m k).map (fun pk => placeholder (linkKey ei.1 pk))).getD v
  else v

/-- The value the connections `L`, in order, leave at `m` and `k` over a held value `v`. -/
private def stampedValue (m k : String) (L : List (Edge × Nat)) (v : String) : String :=
  L.foldl (stampedStep placeholder firing c m k) v

private theorem stampedValue_cons (m k : String) (ei : Edge × Nat) (rest : List (Edge × Nat))
    (v : String) :
    stampedValue placeholder firing c m k (ei :: rest) v =
      stampedValue placeholder firing c m k rest (stampedStep placeholder firing c m k v ei) := rfl

private theorem get_stampFold (m k : String) :
    ∀ (acc : Pipe × Bool) (L : List (Edge × Nat)),
      (L.foldl (stampStep placeholder firing c) acc).1.get m k =
        (acc.1.get m k).map (stampedValue placeholder firing c m k L)
  | acc, [] => by
    rw [List.foldl_nil]
    cases acc.1.get m k <;> rfl
  | acc, (e, i) :: rest => by
    rw [List.foldl_cons, get_stampFold m k _ rest]
    by_cases hf : e.source = c ∧ firing e i = true
    · have hstep : stampStep placeholder firing c acc (e, i) = stampEdge placeholder acc e := by
        unfold stampStep
        exact ite_eq_left hf
      rw [hstep, get_stampEdge]
      cases acc.1.get m k with
      | none => rfl
      | some v =>
        simp only [Option.map_some]
        rw [stampedValue_cons]
        unfold stampedStep
        dsimp only
        rw [ite_eq_left hf]
    · have hstep : stampStep placeholder firing c acc (e, i) = acc := by
        unfold stampStep
        exact ite_eq_right hf
      rw [hstep]
      cases acc.1.get m k with
      | none => rfl
      | some v =>
        simp only [Option.map_some]
        rw [stampedValue_cons]
        unfold stampedStep
        dsimp only
        rw [ite_eq_right hf]

private theorem stampedValue_unnamed (m k : String) :
    ∀ (L : List (Edge × Nat)) (v : String),
      (∀ e i, (e, i) ∈ L → e.source = c → firing e i = true → ¬ Names (edgeMapping e) m k) →
        stampedValue placeholder firing c m k L v = v
  | [], _, _ => rfl
  | (e, i) :: rest, v, h => by
    rw [stampedValue_cons]
    have hv : stampedStep placeholder firing c m k v (e, i) = v := by
      unfold stampedStep
      dsimp only
      by_cases hf : e.source = c ∧ firing e i = true
      · rw [ite_eq_left hf]
        cases hname : edgeName e m k with
        | none => rfl
        | some pk =>
          exact absurd (edgeName_isSome.mp (by rw [hname]; rfl))
            (h e i List.mem_cons_self hf.1 hf.2)
      · rw [ite_eq_right hf]
    rw [hv]
    exact stampedValue_unnamed m k rest v (fun e' i' hm => h e' i' (List.mem_cons_of_mem _ hm))

private theorem zipIdx_pairwise_lt {α : Type} :
    ∀ (l : List α) (k : Nat), (l.zipIdx k).Pairwise (fun a b => a.2 < b.2)
  | [], _ => List.Pairwise.nil
  | _ :: rest, k => by
    rw [List.zipIdx_cons, List.pairwise_cons]
    refine ⟨fun b hb => ?_, zipIdx_pairwise_lt rest (k + 1)⟩
    have := List.le_snd_of_mem_zipIdx hb
    simp only
    omega

private theorem stampedValue_last (m k : String) {e : Edge} {i : Nat} {pk : String}
    (hs : e.source = c) (hf : firing e i = true) (hname : edgeName e m k = some pk) :
    ∀ (L : List (Edge × Nat)) (v : String), L.Pairwise (fun a b => a.2 < b.2) → (e, i) ∈ L →
      (∀ e' i', (e', i') ∈ L → i < i' → e'.source = c → firing e' i' = true →
        ¬ Names (edgeMapping e') m k) →
        stampedValue placeholder firing c m k L v = placeholder (linkKey e pk)
  | [], _, _, hmem, _ => by simp at hmem
  | (e₀, i₀) :: rest, v, hpw, hmem, hlater => by
    rw [List.pairwise_cons] at hpw
    rw [stampedValue_cons]
    rcases List.mem_cons.mp hmem with heq | hrest
    · simp only [Prod.mk.injEq] at heq
      obtain ⟨rfl, rfl⟩ := heq
      have hstep : stampedStep placeholder firing c m k v (e, i) = placeholder (linkKey e pk) := by
        unfold stampedStep
        dsimp only
        rw [ite_eq_left ⟨hs, hf⟩, hname]
        rfl
      rw [hstep]
      apply stampedValue_unnamed
      intro e' i' hm' hs' hf'
      exact hlater e' i' (List.mem_cons_of_mem _ hm') (hpw.1 (e', i') hm') hs' hf'
    · exact stampedValue_last m k hs hf hname rest _ hpw.2 hrest
        (fun e' i' hm' => hlater e' i' (List.mem_cons_of_mem _ hm'))

/-- The stamp's fold over the graph's edges, with whether any value changed. -/
private def stampFold (edges : List Edge) (p : Pipe) : Pipe × Bool :=
  edges.zipIdx.foldl (stampStep placeholder firing c) (p, false)

private theorem stamp_eq (edges : List Edge) (p : Pipe) :
    stamp placeholder firing edges c p =
      if (stampFold placeholder firing c edges p).2 then
        withAll (stampFold placeholder firing c edges p).1
      else (stampFold placeholder firing c edges p).1 := rfl

private theorem stamp_keeps {γ : Type} (g : Pipe → γ) (hall : ∀ q, g (withAll q) = g q)
    (h : ∀ (e : Edge) (acc : Pipe × Bool) (n : String) (km : OMap String),
      g (stampMechanism placeholder e acc (n, km)).1 = g acc.1)
    (edges : List Edge) (p : Pipe) : g (stamp placeholder firing edges c p) = g p := by
  have hk := stampFold_keeps placeholder firing c g h edges.zipIdx (p, false)
  rw [stamp_eq]
  split
  · rw [hall]
    exact hk
  · exact hk

private theorem get_stamp (edges : List Edge) (p : Pipe) (m k : String) :
    (stamp placeholder firing edges c p).get m k =
      (p.get m k).map (stampedValue placeholder firing c m k edges.zipIdx) := by
  have h := get_stampFold placeholder firing c m k (p, false) edges.zipIdx
  rw [stamp_eq]
  by_cases hr : (stampFold placeholder firing c edges p).2 = true
  · rw [ite_eq_left hr, get_withAll]
    exact h
  · rw [ite_eq_right hr]
    exact h

end Stamp

/-- What the cross-boundary placeholder stamp changes in component `c`'s pipe, under mechanism `m`
and local key `k`:

- every mechanism keeps its keys, in their order, and the pipe holds the same custom mechanisms;
- a value changes only where the pipe held the key and a firing connection of `c` names the key under
  the mechanism;
- where the last firing connection of `c` in the graph's order that names the key names it as
  provides key `pk`, the key holds that connection's placeholder for `pk`, if the pipe held it, and
  stays absent otherwise; so where two firing connections name one key, the later one's placeholder
  stands;
- where the pipe's merged view `.all` was current, it is after the stamp.

The stamp checks that the pipe holds the key and that the connection's mapping names it; that the
connection delivered it is `stamp_replaces_delivered`. -/
theorem stamp_only_delivered (placeholder : LinkKey → String) (firing : Edge → Nat → Bool)
    (edges : List Edge) (c : String) (p : Pipe) (m k : String) :
    ((stamp placeholder firing edges c p).mech m).map OMap.keys = (p.mech m).map OMap.keys ∧
    (stamp placeholder firing edges c p).additional.keys = p.additional.keys ∧
    ((stamp placeholder firing edges c p).get m k ≠ p.get m k →
      (p.get m k).isSome ∧ ∃ e i, (e, i) ∈ edges.zipIdx ∧ e.source = c ∧ firing e i = true ∧
        Names (edgeMapping e) m k) ∧
    (∀ e i km pk, (e, i) ∈ edges.zipIdx → e.source = c → firing e i = true →
      (edgeMapping e).get? m = some km → km.get? k = some pk →
      (∀ e' i', (e', i') ∈ edges.zipIdx → i < i' → e'.source = c → firing e' i' = true →
        ¬ Names (edgeMapping e') m k) →
      (stamp placeholder firing edges c p).get m k =
        (p.get m k).map (fun _ => placeholder (linkKey e pk))) ∧
    (p.all = allOf p →
      (stamp placeholder firing edges c p).all = allOf (stamp placeholder firing edges c p)) := by
  have hget := get_stamp placeholder firing c edges p m k
  refine ⟨?_, ?_, ?_, ?_, ?_⟩
  · exact stamp_keeps placeholder firing c (fun q => (q.mech m).map OMap.keys) (fun _ => rfl)
      (fun e acc n km => mech_keys_stampMechanism placeholder e acc n km m) edges p
  · exact stamp_keeps placeholder firing c (fun q => q.additional.keys) (fun _ => rfl)
      (fun e acc n km => additional_keys_stampMechanism placeholder e acc n km) edges p
  · intro hne
    rw [hget] at hne
    cases hp : p.get m k with
    | none =>
      rw [hp] at hne
      exact absurd rfl hne
    | some v =>
      refine ⟨rfl, ?_⟩
      by_cases hex : ∃ e i, (e, i) ∈ edges.zipIdx ∧ e.source = c ∧ firing e i = true ∧
          Names (edgeMapping e) m k
      · exact hex
      · exfalso
        apply hne
        rw [hp, Option.map_some,
          stampedValue_unnamed placeholder firing c m k edges.zipIdx v
            (fun e i hm hs hf hn => hex ⟨e, i, hm, hs, hf, hn⟩)]
  · intro e i km pk he hs hf hm hk hlater
    rw [hget]
    have hname : edgeName e m k = some pk := by
      unfold edgeName
      rw [hm]
      exact hk
    cases p.get m k with
    | none => rfl
    | some v =>
      rw [Option.map_some, Option.map_some,
        stampedValue_last placeholder firing c m k hs hf hname edges.zipIdx v
          (zipIdx_pairwise_lt edges 0) he hlater]
  · intro hall
    rw [stamp_eq]
    by_cases hr : (stampFold placeholder firing c edges p).2 = true
    · rw [ite_eq_left hr]
      rfl
    · rw [ite_eq_right hr]
      have hfold : stampFold placeholder firing c edges p = (p, false) :=
        foldl_unflagged (stampStep placeholder firing c) (stampStep_mono placeholder firing c)
          (stampStep_keep placeholder firing c) edges.zipIdx (p, false)
          (by simpa [stampFold] using hr)
      rw [hfold]
      exact hall

/-- Where the connections of `c` never deliver one key twice, nor a key already held, every entry of
a connection reads a key its bag holds, and no attachment's block names a key already held, a key a
firing connection of `c` names is one that connection delivered, and the stamp replaces that value
with the connection's placeholder. The pipe is the one the connections and then the attachments
delivered into `start`, which no attached FeatureRecipe's `injectMapping` rewrote. -/
theorem stamp_replaces_delivered {provides : String → Option Bag} {augment : Nat → Option Bag}
    {edges : List Edge} {c : String} {start : Pipe} {blocks : List AttachmentInjectBlock}
    {placeholder : LinkKey → String} {firing : Edge → Nat → Bool}
    {e : Edge} {i : Nat} {m k pk : String} {km : OMap String}
    (hnc : EdgesNoCollision edges c start) (hpub : EdgesPublished provides augment edges c)
    (hanc : AttachmentsNoCollision blocks (edgePipe provides augment edges c start))
    (he : (e, i) ∈ edges.zipIdx) (hs : e.source = c) (hf : firing e i = true)
    (hm : (edgeMapping e).get? m = some km) (hk : km.get? k = some pk) :
    ∃ v, EdgeDelivers provides augment c e i m k v ∧
      (attachmentPipe blocks (edgePipe provides augment edges c start)).get m k = some v ∧
      (stamp placeholder firing edges c
          (attachmentPipe blocks (edgePipe provides augment edges c start))).get m k =
        some (placeholder (linkKey e pk)) := by
  obtain ⟨v, hd, hv⟩ := edgePipe_every_entry_delivered hnc hpub he hs hm hk
  have hpipe : (attachmentPipe blocks (edgePipe provides augment edges c start)).get m k = some v :=
    attachmentPipe_complete hanc (Or.inl hv)
  refine ⟨v, hd, hpipe, ?_⟩
  have hlater : ∀ e' i', (e', i') ∈ edges.zipIdx → i < i' → e'.source = c →
      firing e' i' = true → ¬ Names (edgeMapping e') m k := by
    intro e' i' he' hii' hs' _ hn'
    obtain ⟨hi, he₀⟩ := List.mem_zipIdx' he
    obtain ⟨hi', he₀'⟩ := List.mem_zipIdx' he'
    have hr := (List.pairwise_iff_getElem.mp hnc.apart) i i' hi hi' hii'
    rw [← he₀, ← he₀'] at hr
    exact hr hs hs' m k ⟨km, pk, hm, hk⟩ hn'
  rw [(stamp_only_delivered placeholder firing edges c _ m k).2.2.2.1 e i km pk he hs hf hm hk
    hlater, hpipe]
  rfl

end Wiring
