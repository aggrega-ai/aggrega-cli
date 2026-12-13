-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

/-!
# Ordered maps

`OMap V` models the compiler's `types.OrderedMap[V]`: a map from text keys to values that keeps
its keys in the order they were first written (author order).

- `set` updates the value of a key already present where it stands, and appends a key not yet
  present at the end, as `OrderedMap.Set` does.
- `delete` removes a key and its value, as `OrderedMap.Delete` does.
- `keys` lists the keys in order, as `OrderedMap.Keys` does, and `get?` reads a key's value, as
  `OrderedMap.Get` does.
- `ofPairs` reads a list of pairs in order and refuses a key written twice, as the compiler's
  JSON and YAML decoders for `OrderedMap` do.

An `OMap` holds its entries as a list of `(key, value)` pairs, with the distinctness of the keys
carried as an invariant, so the list is the whole content of the map.
-/

universe u v

/-- A map from text keys to values that keeps its keys in author order. It models
`types.OrderedMap`. -/
structure OMap (V : Type u) where
  /-- The entries, in author order. -/
  entries : List (String × V)
  /-- No key is written twice. -/
  distinct : (entries.map Prod.fst).Nodup

namespace OMap

variable {V : Type u}

/-! ## Operations on the entry list -/

/-- The value of the first entry keyed `k`. -/
def lookup (k : String) : List (String × V) → Option V
  | [] => none
  | (k', v') :: rest => if k' = k then some v' else lookup k rest

/-- Writes `v` at `k`: replaces the value of the first entry keyed `k` where it stands, or appends
`(k, v)` when no entry has that key. -/
def setEntries (k : String) (v : V) : List (String × V) → List (String × V)
  | [] => [(k, v)]
  | (k', v') :: rest => if k' = k then (k', v) :: rest else (k', v') :: setEntries k v rest

/-- Removes the first entry keyed `k`. -/
def eraseEntries (k : String) : List (String × V) → List (String × V)
  | [] => []
  | (k', v') :: rest => if k' = k then rest else (k', v') :: eraseEntries k rest

private theorem lookup_eq_none_of_not_mem {k : String} {l : List (String × V)}
    (h : k ∉ l.map Prod.fst) : lookup k l = none := by
  induction l with
  | nil => rfl
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    simp only [List.map_cons, List.mem_cons, not_or] at h
    have hk : ¬ k₀ = k := fun e => h.1 e.symm
    simp [lookup, hk, ih h.2]

private theorem lookup_isSome_iff {k : String} {l : List (String × V)} :
    (lookup k l).isSome ↔ k ∈ l.map Prod.fst := by
  induction l with
  | nil => simp [lookup]
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    simp only [lookup, List.map_cons, List.mem_cons]
    by_cases hk : k₀ = k
    · simp [hk]
    · rw [ite_eq_right hk, ih]
      constructor
      · exact Or.inr
      · intro h
        exact h.resolve_left (fun e => hk e.symm)

private theorem lookup_eq_some_iff {k : String} {x : V} {l : List (String × V)}
    (hnd : (l.map Prod.fst).Nodup) : lookup k l = some x ↔ (k, x) ∈ l := by
  induction l with
  | nil => simp [lookup]
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    simp only [List.map_cons, List.nodup_cons] at hnd
    simp only [lookup, List.mem_cons]
    by_cases hk : k₀ = k
    · rw [ite_eq_left hk]
      constructor
      · intro h
        cases h
        exact Or.inl (by rw [hk])
      · intro h
        rcases h with h | h
        · cases h
          rfl
        · have hmem : k ∈ rest.map Prod.fst := List.mem_map_of_mem (f := Prod.fst) h
          exact absurd (by rw [hk]; exact hmem) hnd.1
    · rw [ite_eq_right hk, ih hnd.2]
      constructor
      · exact Or.inr
      · intro h
        rcases h with h | h
        · cases h
          exact absurd rfl hk
        · exact h

private theorem lookup_setEntries {k k' : String} {x : V} {l : List (String × V)} :
    lookup k' (setEntries k x l) = if k' = k then some x else lookup k' l := by
  induction l with
  | nil =>
    by_cases h : k' = k
    · simp [setEntries, lookup, h]
    · have h' : ¬ k = k' := fun e => h e.symm
      simp [setEntries, lookup, h, h']
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    by_cases h0 : k₀ = k
    · by_cases h : k' = k
      · simp [setEntries, lookup, h0, h]
      · have h1 : ¬ k = k' := fun e => h e.symm
        simp [setEntries, lookup, h0, h, h1]
    · by_cases h1 : k₀ = k'
      · have h : ¬ k' = k := fun e => h0 (h1.trans e)
        simp [setEntries, lookup, h1, h]
      · simp [setEntries, lookup, h0, h1, ih]

private theorem keys_setEntries_of_mem {k : String} {v : V} {l : List (String × V)}
    (h : k ∈ l.map Prod.fst) : (setEntries k v l).map Prod.fst = l.map Prod.fst := by
  induction l with
  | nil => simp at h
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    by_cases hk : k₀ = k
    · simp [setEntries, hk]
    · have h' : k ∈ rest.map Prod.fst := by
        simp only [List.map_cons, List.mem_cons] at h
        exact h.resolve_left (fun e => hk e.symm)
      simp [setEntries, hk, ih h']

private theorem setEntries_of_not_mem {k : String} {v : V} {l : List (String × V)}
    (h : k ∉ l.map Prod.fst) : setEntries k v l = l ++ [(k, v)] := by
  induction l with
  | nil => simp [setEntries]
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    simp only [List.map_cons, List.mem_cons, not_or] at h
    have hk : ¬ k₀ = k := fun e => h.1 e.symm
    simp [setEntries, hk, ih h.2]

private theorem nodup_setEntries {k : String} {v : V} {l : List (String × V)}
    (h : (l.map Prod.fst).Nodup) : ((setEntries k v l).map Prod.fst).Nodup := by
  by_cases hk : k ∈ l.map Prod.fst
  · rw [keys_setEntries_of_mem hk]
    exact h
  · rw [setEntries_of_not_mem hk, List.map_append, List.nodup_append]
    refine ⟨h, by simp, ?_⟩
    intro a ha b hb e
    simp only [List.map_cons, List.map_nil, List.mem_singleton] at hb
    rw [e, hb] at ha
    exact hk ha

private theorem lookup_eraseEntries {k k' : String} {l : List (String × V)}
    (hnd : (l.map Prod.fst).Nodup) :
    lookup k' (eraseEntries k l) = if k' = k then none else lookup k' l := by
  induction l with
  | nil => simp [eraseEntries, lookup]
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    simp only [List.map_cons, List.nodup_cons] at hnd
    by_cases h0 : k₀ = k
    · by_cases h : k' = k
      · have hn : lookup k rest = none :=
          lookup_eq_none_of_not_mem (by rw [← h0]; exact hnd.1)
        simp [eraseEntries, h0, h, hn]
      · have h1 : ¬ k = k' := fun e => h e.symm
        simp [eraseEntries, lookup, h0, h, h1]
    · by_cases h1 : k₀ = k'
      · have h : ¬ k' = k := fun e => h0 (h1.trans e)
        simp [eraseEntries, lookup, h1, h]
      · simp [eraseEntries, lookup, h0, h1, ih hnd.2]

private theorem keys_eraseEntries {k : String} {l : List (String × V)} :
    (eraseEntries k l).map Prod.fst = (l.map Prod.fst).erase k := by
  induction l with
  | nil => simp [eraseEntries]
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    by_cases h0 : k₀ = k
    · simp [eraseEntries, h0]
    · simp [eraseEntries, h0, ih]

private theorem nodup_eraseEntries {k : String} {l : List (String × V)}
    (h : (l.map Prod.fst).Nodup) : ((eraseEntries k l).map Prod.fst).Nodup := by
  rw [keys_eraseEntries]
  exact List.Nodup.sublist List.erase_sublist h

private theorem lookup_filterEntries {p : String → Bool} {k : String} {l : List (String × V)} :
    lookup k (l.filter (fun e => p e.1)) = if p k then lookup k l else none := by
  induction l with
  | nil => simp [lookup]
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    by_cases h : k₀ = k
    · by_cases hp : p k = true
      · simp [lookup, h, hp]
      · simp [h, hp, ih]
    · by_cases hp0 : p k₀ = true
      · simp [lookup, h, hp0, ih]
      · simp [lookup, h, hp0, ih]

private theorem keys_mapEntries {W : Type v} {f : String → V → W} {l : List (String × V)} :
    (l.map (fun e => (e.1, f e.1 e.2))).map Prod.fst = l.map Prod.fst := by
  induction l with
  | nil => rfl
  | cons e rest ih => simp only [List.map_cons, ih]

private theorem lookup_mapEntries {W : Type v} {f : String → V → W} {k : String}
    {l : List (String × V)} :
    lookup k (l.map (fun e => (e.1, f e.1 e.2))) = (lookup k l).map (f k) := by
  induction l with
  | nil => rfl
  | cons e rest ih =>
    obtain ⟨k₀, v₀⟩ := e
    by_cases h : k₀ = k
    · simp [lookup, h]
    · simp [lookup, h, ih]

private theorem entries_eq_of_keys_lookup :
    ∀ {l₁ l₂ : List (String × V)}, (l₁.map Prod.fst).Nodup →
      l₁.map Prod.fst = l₂.map Prod.fst → (∀ k, lookup k l₁ = lookup k l₂) → l₁ = l₂
  | [], [], _, _, _ => rfl
  | [], _ :: _, _, hk, _ => by simp at hk
  | _ :: _, [], _, hk, _ => by simp at hk
  | (k₁, v₁) :: t₁, (k₂, v₂) :: t₂, hnd, hk, hl => by
    simp only [List.map_cons, List.cons.injEq] at hk
    obtain ⟨hk1, hkt⟩ := hk
    simp only [List.map_cons, List.nodup_cons] at hnd
    have hv : v₁ = v₂ := by simpa [lookup, hk1] using hl k₁
    have ht : t₁ = t₂ := by
      refine entries_eq_of_keys_lookup hnd.2 hkt (fun k => ?_)
      by_cases h : k₁ = k
      · have n1 : lookup k t₁ = none :=
          lookup_eq_none_of_not_mem (by rw [← h]; exact hnd.1)
        have n2 : lookup k t₂ = none :=
          lookup_eq_none_of_not_mem (by rw [← hkt, ← h]; exact hnd.1)
        rw [n1, n2]
      · have h2 : ¬ k₂ = k := fun e => h (hk1.trans e)
        simpa [lookup, h, h2] using hl k
    rw [hk1, hv, ht]

/-! ## The map -/

/-- The map with no entry. -/
def empty : OMap V := ⟨[], List.nodup_nil⟩

instance : Inhabited (OMap V) := ⟨empty⟩

/-- The value at `k`, if `k` is present. It models `OrderedMap.Get`. -/
def get? (m : OMap V) (k : String) : Option V := lookup k m.entries

/-- The keys, in author order. It models `OrderedMap.Keys`. -/
def keys (m : OMap V) : List String := m.entries.map Prod.fst

/-- Writes `v` at `k`. A key already present keeps its position and takes the value; a key not
yet present is appended. It models `OrderedMap.Set`. -/
def set (m : OMap V) (k : String) (v : V) : OMap V :=
  ⟨setEntries k v m.entries, nodup_setEntries m.distinct⟩

/-- Removes `k` and its value; the other keys keep their order. It models `OrderedMap.Delete`. -/
def delete (m : OMap V) (k : String) : OMap V :=
  ⟨eraseEntries k m.entries, nodup_eraseEntries m.distinct⟩

/-- Keeps the entries whose key satisfies `p`, in order. -/
def filter (p : String → Bool) (m : OMap V) : OMap V :=
  ⟨m.entries.filter (fun e => p e.1),
    List.Nodup.sublist (List.Sublist.map Prod.fst List.filter_sublist) m.distinct⟩

/-- Replaces each value `x` at key `k` by `f k x`; the keys and their order are unchanged. -/
def map {W : Type v} (f : String → V → W) (m : OMap V) : OMap W :=
  ⟨m.entries.map (fun e => (e.1, f e.1 e.2)), by rw [keys_mapEntries]; exact m.distinct⟩

/-- Adds the pairs to `acc` in order, each appended; refuses the first key already present. -/
def ofPairsFrom (acc : OMap V) : List (String × V) → Except String (OMap V)
  | [] => .ok acc
  | (k, x) :: rest =>
    if k ∈ acc.keys then .error s!"duplicate key {k.quote}: a key is written once in a map"
    else ofPairsFrom (acc.set k x) rest

/-- Reads a list of `(key, value)` pairs into a map in their order, and refuses a key written
twice, naming it. It models the compiler's decoding of a JSON object or YAML mapping into an
`OrderedMap`. -/
def ofPairs (pairs : List (String × V)) : Except String (OMap V) := ofPairsFrom empty pairs

/-- Two maps with the same entry list are equal. -/
theorem eq_of_entries {m₁ m₂ : OMap V} (h : m₁.entries = m₂.entries) : m₁ = m₂ := by
  obtain ⟨e₁, d₁⟩ := m₁
  obtain ⟨e₂, d₂⟩ := m₂
  change e₁ = e₂ at h
  subst h
  rfl

instance [DecidableEq V] : DecidableEq (OMap V) := fun m₁ m₂ =>
  if h : m₁.entries = m₂.entries then isTrue (eq_of_entries h)
  else isFalse (fun e => h (congrArg OMap.entries e))

/-! ## Lemmas -/

/-- No key appears twice in `keys`. -/
theorem keys_nodup (m : OMap V) : m.keys.Nodup := m.distinct

@[simp] theorem keys_empty : (empty : OMap V).keys = [] := rfl

@[simp] theorem get?_empty (k : String) : (empty : OMap V).get? k = none := rfl

/-- A key is present exactly when it is among the keys. -/
theorem mem_keys_iff_isSome {m : OMap V} {k : String} : k ∈ m.keys ↔ (m.get? k).isSome :=
  lookup_isSome_iff.symm

/-- A key is absent exactly when it is not among the keys. -/
theorem get?_eq_none_iff {m : OMap V} {k : String} : m.get? k = none ↔ k ∉ m.keys := by
  rw [mem_keys_iff_isSome, Option.not_isSome_iff_eq_none]

/-- `get?` reads the entry list: the value at `k` is `x` exactly when `(k, x)` is an entry. -/
theorem get?_eq_some_iff {m : OMap V} {k : String} {x : V} :
    m.get? k = some x ↔ (k, x) ∈ m.entries :=
  lookup_eq_some_iff m.distinct

/-- A lookup does not depend on the order of the entries it reads where no key is written twice:
over two orderings of one list of entries with distinct keys, `lookup` finds the same value. -/
theorem lookup_perm {k : String} {l l' : List (String × V)} (hp : l.Perm l')
    (hnd : (l.map Prod.fst).Nodup) : lookup k l = lookup k l' := by
  have hnd' : (l'.map Prod.fst).Nodup := ((hp.map Prod.fst).nodup_iff).mp hnd
  cases h : lookup k l' with
  | none =>
    have hn : k ∉ l'.map Prod.fst := (get?_eq_none_iff (m := ⟨l', hnd'⟩)).mp h
    exact lookup_eq_none_of_not_mem (fun hm => hn (((hp.map Prod.fst).mem_iff).mp hm))
  | some x => exact (lookup_eq_some_iff hnd).mpr (hp.mem_iff.mpr ((lookup_eq_some_iff hnd').mp h))

theorem get?_set {m : OMap V} {k k' : String} {x : V} :
    (m.set k x).get? k' = if k' = k then some x else m.get? k' :=
  lookup_setEntries

@[simp] theorem get?_set_self {m : OMap V} {k : String} {x : V} : (m.set k x).get? k = some x := by
  rw [get?_set, ite_eq_left rfl]

theorem get?_set_ne {m : OMap V} {k k' : String} {x : V} (h : k' ≠ k) :
    (m.set k x).get? k' = m.get? k' := by
  rw [get?_set, ite_eq_right h]

/-- Setting a key already present keeps every key where it is. -/
theorem keys_set_mem {m : OMap V} {k : String} {x : V} (h : k ∈ m.keys) :
    (m.set k x).keys = m.keys :=
  keys_setEntries_of_mem (l := m.entries) h

/-- Setting a key not yet present appends it. -/
theorem keys_set_not_mem {m : OMap V} {k : String} {x : V} (h : k ∉ m.keys) :
    (m.set k x).keys = m.keys ++ [k] := by
  show (setEntries k x m.entries).map Prod.fst = m.entries.map Prod.fst ++ [k]
  rw [setEntries_of_not_mem (l := m.entries) h, List.map_append]
  rfl

theorem mem_keys_set {m : OMap V} {k k' : String} {x : V} :
    k' ∈ (m.set k x).keys ↔ k' = k ∨ k' ∈ m.keys := by
  by_cases h : k ∈ m.keys
  · rw [keys_set_mem h]
    constructor
    · exact Or.inr
    · intro h'
      rcases h' with e | h'
      · rw [e]
        exact h
      · exact h'
  · rw [keys_set_not_mem h, List.mem_append, List.mem_singleton]
    exact Or.comm

theorem get?_delete {m : OMap V} {k k' : String} :
    (m.delete k).get? k' = if k' = k then none else m.get? k' :=
  lookup_eraseEntries m.distinct

/-- Deleting a key removes it from the keys; the others keep their order. -/
theorem keys_delete {m : OMap V} {k : String} : (m.delete k).keys = m.keys.erase k :=
  keys_eraseEntries

theorem get?_filter {p : String → Bool} {m : OMap V} {k : String} :
    (m.filter p).get? k = if p k then m.get? k else none :=
  lookup_filterEntries

theorem keys_filter {p : String → Bool} {m : OMap V} : (m.filter p).keys = m.keys.filter p := by
  show (m.entries.filter (fun e => p e.1)).map Prod.fst = (m.entries.map Prod.fst).filter p
  rw [List.filter_map]
  rfl

theorem get?_map {W : Type v} {f : String → V → W} {m : OMap V} {k : String} :
    (m.map f).get? k = (m.get? k).map (f k) :=
  lookup_mapEntries

theorem keys_map {W : Type v} {f : String → V → W} {m : OMap V} : (m.map f).keys = m.keys :=
  keys_mapEntries

/-- Two maps with the same keys in the same order and the same value at every key are equal. -/
theorem ext {m₁ m₂ : OMap V} (hkeys : m₁.keys = m₂.keys) (hget : ∀ k, m₁.get? k = m₂.get? k) :
    m₁ = m₂ :=
  eq_of_entries (entries_eq_of_keys_lookup m₁.distinct hkeys hget)

private theorem ofPairsFrom_ok_iff :
    ∀ (acc : OMap V) (pairs : List (String × V)),
      (∃ m, ofPairsFrom acc pairs = .ok m) ↔ (acc.keys ++ pairs.map Prod.fst).Nodup
  | acc, [] => by
    simp only [ofPairsFrom, List.map_nil, List.append_nil]
    exact ⟨fun _ => acc.distinct, fun _ => ⟨acc, rfl⟩⟩
  | acc, (k, x) :: rest => by
    by_cases h : k ∈ acc.keys
    · simp only [ofPairsFrom, ite_eq_left h]
      constructor
      · intro hm
        obtain ⟨m, hm⟩ := hm
        cases hm
      · intro hnd
        rw [List.nodup_append] at hnd
        exact absurd rfl (hnd.2.2 k h k (by simp))
    · simp only [ofPairsFrom, ite_eq_right h]
      rw [ofPairsFrom_ok_iff (acc.set k x) rest, keys_set_not_mem h]
      simp only [List.map_cons, List.append_assoc, List.singleton_append]

private theorem entries_of_ofPairsFrom :
    ∀ (acc : OMap V) (pairs : List (String × V)) (m : OMap V),
      ofPairsFrom acc pairs = .ok m → m.entries = acc.entries ++ pairs
  | acc, [], m, h => by
    simp only [ofPairsFrom] at h
    cases h
    simp
  | acc, (k, x) :: rest, m, h => by
    by_cases hk : k ∈ acc.keys
    · simp only [ofPairsFrom, ite_eq_left hk] at h
      cases h
    · simp only [ofPairsFrom, ite_eq_right hk] at h
      rw [entries_of_ofPairsFrom (acc.set k x) rest m h]
      show setEntries k x acc.entries ++ rest = acc.entries ++ (k, x) :: rest
      rw [setEntries_of_not_mem (l := acc.entries) hk]
      simp

/-- `ofPairs` accepts a list of pairs exactly when no key is written twice. -/
theorem ofPairs_ok_iff {pairs : List (String × V)} :
    (∃ m, ofPairs pairs = .ok m) ↔ (pairs.map Prod.fst).Nodup := by
  unfold ofPairs
  rw [ofPairsFrom_ok_iff]
  exact Iff.rfl

/-- A map `ofPairs` accepts holds the pairs as given, in their order. -/
theorem entries_of_ofPairs {pairs : List (String × V)} {m : OMap V} (h : ofPairs pairs = .ok m) :
    m.entries = pairs :=
  entries_of_ofPairsFrom empty pairs m h

/-- Reading a map's own entries gives the map back. -/
theorem ofPairs_entries (m : OMap V) : ofPairs m.entries = .ok m := by
  obtain ⟨m', hm'⟩ := (ofPairs_ok_iff (pairs := m.entries)).mpr m.distinct
  rw [hm', eq_of_entries (entries_of_ofPairs hm')]

end OMap
