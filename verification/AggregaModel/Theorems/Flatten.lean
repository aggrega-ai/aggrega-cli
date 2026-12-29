-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.Flatten
import AggregaModel.Theorems.Emission

/-!
# What flattening keeps

The theorems hold of every list of documents: none rests on a precondition beyond what it states.
A build's identities are split back into a prefix and a name by `exports_inside` alone, which asks
that no export alias hold a dot; the others hold whatever the names hold.

- `nodes_exactly_active_authored`, `author_order`: where the verdict is clean, the composition's
  nodes are exactly the component declarations of the documents the build read whose own toggle
  keeps them, each once, with its identity, in the walk's order; the documents read are the root
  Aggregate's and those of the modules whose imports' toggles keep them (`Follows`).
- `pruned_exactly_inactive`: the pruned identities are exactly those a false toggle removed in a
  document the build read; a module whose import's toggle is false has no document, so nothing it
  declares is a node or pruned.
- `ids_distinct`, `components_once`: no two nodes share an identity, so the edge theorems of
  `Emission` hold of the connections `connectionsOf` derives.
- `exports_resolved`: every export value is the end of following the alias's reference through the
  module's own export list and the aliases of the modules below it: a node of the composition, a
  name that is neither a node nor an alias of that table, or an alias naming itself; following that
  revisits an alias halts with `reexport-cycle` (E0070).
- `exports_inside`: where no export alias holds a dot, what a module's export aliases publish lies
  inside the module, so a connection written in a module's document stays inside it
  (`Emission.edges_inside`).
- `scope_features`: a node's scope entries are the attachments of the subsystems on its path in
  the document declaring it, outer to inner, in the order written.
- `verdict_exact`: what each halt the verdict names says of the documents.
- `enumeration_independent`: a module's attachment table merges to the same table whatever order
  its identities are read in.
-/

namespace Flatten

open Emission (qualified)

/-! ## What the statements say of the documents -/

/-- `ReadsFrom fuel visited d imports below`: reading the imports `imports` of document `d` in
order, with `fuel` levels left and the types `visited` on `d`'s branch, reads exactly the documents
`below`, and halts nowhere on the way. An import whose toggle is false reads nothing. An import
whose toggle keeps it, whose type is on no module of its branch, reads the next document, the
module's, whose toggles are all booleans, then the documents below that module, one level down. No
document is read where no level is left. -/
inductive ReadsFrom : Nat → List String → Document → List (String × ModuleImport) →
    List Document → Prop
  /-- No import reads nothing. -/
  | nil {fuel : Nat} {visited : List String} {d : Document} :
      ReadsFrom (fuel + 1) visited d [] []
  /-- An import whose toggle is false reads nothing. -/
  | skip {fuel : Nat} {visited : List String} {d : Document} {name : String} {imp : ModuleImport}
      {more : List (String × ModuleImport)} {below : List Document} :
      imp.active = .written false → ReadsFrom (fuel + 1) visited d more below →
      ReadsFrom (fuel + 1) visited d ((name, imp) :: more) below
  /-- An import whose toggle keeps it reads its module's document and the documents below it. -/
  | load {fuel : Nat} {visited : List String} {d : Document} {name : String} {imp : ModuleImport}
      {more : List (String × ModuleImport)} {c : Document} {inner below : List Document} :
      keeps imp.active = true → imp.type ∉ visited → loads d name imp.type c = true →
      (∀ i ∈ instances c, isBoolean i.decl.active = true) →
      ReadsFrom fuel (imp.type :: visited) c c.imports.entries inner →
      ReadsFrom (fuel + 1) visited d more below →
      ReadsFrom (fuel + 1) visited d ((name, imp) :: more) (c :: inner ++ below)

/-- The documents follow a walk that halts nowhere: the first is the root Aggregate's, whose
toggles are all booleans, and reading its imports from the top level reads exactly the others, in
their order. -/
def Follows (docs : List Document) : Prop :=
  ∃ root rest, docs = root :: rest ∧ root.prefix_ = "" ∧ root.type = "" ∧ root.importedBy = "" ∧
    (∀ i ∈ instances root, isBoolean i.decl.active = true) ∧
    ReadsFrom (maxModuleDepth + 1) [] root root.imports.entries rest

/-- No two documents at different places of the list keep a component under one identity. -/
def CrossDistinct (docs : List Document) : Prop :=
  ∀ pre a mid b post, docs = pre ++ a :: mid ++ b :: post → ∀ x ∈ keptIds a, x ∉ keptIds b

/-- Every toggle a document writes: its components', then its imports'. -/
def toggles (d : Document) : List Active :=
  (instances d).map (·.decl.active) ++ d.imports.entries.map (·.2.active)

/-- `Path docs p chain`: each document of `chain` is in `docs` and is loaded by an import of the one
before it, starting from `p`, whose toggle keeps it: a way down the import tree. -/
inductive Path (docs : List Document) : Document → List Document → Prop
  /-- The empty way. -/
  | nil {p : Document} : Path docs p []
  /-- One step down, then a way on from there. -/
  | cons {p c : Document} {rest : List Document} :
      (∃ e ∈ p.imports.entries, keeps e.2.active = true ∧ loads p e.1 e.2.type c = true) →
      c ∈ docs → Path docs c rest → Path docs p (c :: rest)

/-- `Along subs chain`: `chain` is a subsystem of `subs`, then a subsystem nested in it, and so
on: a way down a subsystem tree from its top. -/
inductive Along : List (String × Subsystem) → List (String × Subsystem) → Prop
  /-- A subsystem of the tree. -/
  | top {subs : List (String × Subsystem)} {name : String} {sub : Subsystem} :
      (name, sub) ∈ subs → Along subs [(name, sub)]
  /-- A subsystem of the tree, then a way down the subsystems nested in it. -/
  | down {subs : List (String × Subsystem)} {name : String} {sub : Subsystem}
      {rest : List (String × Subsystem)} :
      (name, sub) ∈ subs → Along sub.subsystems rest → Along subs ((name, sub) :: rest)

/-- Where following export aliases from `c` stands after `steps` steps: a name `exportStep` goes
nowhere from ends the way, and otherwise the step leads to the name the alias names. -/
def follow (nodes : List String) (table : OMap String) : Nat → String → Option String
  | 0, c => some c
  | steps + 1, c => (follow nodes table steps c).bind (exportStep nodes table)

/-- Following export aliases from `c` reaches one name twice. -/
def Revisits (nodes : List String) (table : OMap String) (c : String) : Prop :=
  ∃ j k, j < k ∧ (follow nodes table k c).isSome ∧ follow nodes table j c = follow nodes table k c

/-! ## Following export aliases -/

section Exports

variable {nodes : List String} {table : OMap String}

private theorem follow_add (c : String) (a : Nat) :
    ∀ p, follow nodes table (a + p) c = (follow nodes table a c).bind (follow nodes table p)
  | 0 => by
    show follow nodes table a c = (follow nodes table a c).bind (fun t => some t)
    cases follow nodes table a c <;> rfl
  | p + 1 => by
    show (follow nodes table (a + p) c).bind _ = _
    rw [follow_add c a p, Option.bind_assoc]
    rfl

private theorem follow_none_le {c : String} {a b : Nat} (h : follow nodes table a c = none)
    (hab : a ≤ b) : follow nodes table b c = none := by
  obtain ⟨p, rfl⟩ := Nat.exists_eq_add_of_le hab
  rw [follow_add, h]
  rfl

private theorem follow_isSome_of_revisits {c : String} (h : Revisits nodes table c) :
    ∀ N, (follow nodes table N c).isSome := by
  obtain ⟨j, k, hjk, hk, hjkeq⟩ := h
  have key : ∀ N, ∀ M ≤ N, (follow nodes table M c).isSome := by
    intro N
    induction N with
    | zero =>
      intro M hM
      have : M = 0 := by omega
      subst this
      rfl
    | succ N ih =>
      intro M hM
      by_cases hMN : M ≤ N
      · exact ih M hMN
      · have hM' : M = N + 1 := by omega
        subst hM'
        by_cases hle : N + 1 ≤ k
        · cases hf : follow nodes table (N + 1) c with
          | some _ => rfl
          | none =>
            have := follow_none_le hf hle
            rw [this] at hk
            cases hk
        · obtain ⟨p, hp⟩ : ∃ p, N + 1 = k + p := ⟨N + 1 - k, by omega⟩
          rw [hp, follow_add, ← hjkeq, ← follow_add]
          exact ih (j + p) (by omega)
  exact fun N => key N N (Nat.le_refl N)

private theorem exportStep_some {cur n : String} (h : exportStep nodes table cur = some n) :
    table.get? cur = some n := by
  unfold exportStep at h
  split at h
  · cases h
  · split at h
    · cases h
    · next n' hg =>
      split at h
      · cases h
      · cases h
        exact hg

private theorem exportStep_none_iff {v : String} :
    exportStep nodes table v = none ↔
      v ∈ nodes ∨ (v ∉ nodes ∧ (table.get? v = none ∨ table.get? v = some v)) := by
  unfold exportStep
  by_cases hn : v ∈ nodes
  · simp [hn]
  · simp only [hn, ite_false, false_or, not_false_eq_true, true_and]
    cases hg : table.get? v with
    | none => simp
    | some n =>
      by_cases hnv : n = v
      · simp [hnv]
      · simp [hnv]

private theorem followExport_error :
    ∀ {fuel : Nat} {visited : List String} {cur : String} {x : Halt},
      followExport nodes table visited cur fuel = .error x → x = .reexportCycle
  | 0, _, _, x, h => by
    simp only [followExport, Except.error.injEq] at h
    exact h.symm
  | fuel + 1, visited, cur, x, h => by
    simp only [followExport] at h
    split at h
    · cases h
    · split at h
      · simp only [Except.error.injEq] at h
        exact h.symm
      · exact followExport_error h

private theorem followExport_error_cycle {c : String} {x : Halt}
    (h : resolveExportTarget nodes table c = .error x) : x = .reexportCycle :=
  followExport_error h

private theorem followExport_ok {c : String} :
    ∀ {fuel : Nat} {visited : List String} {cur v : String},
      follow nodes table visited.length c = some cur →
      followExport nodes table visited cur fuel = .ok v →
      (∃ s, follow nodes table s c = some v) ∧ exportStep nodes table v = none
  | 0, _, _, _, _, h => by simp [followExport] at h
  | fuel + 1, visited, cur, v, hf, h => by
    simp only [followExport] at h
    split at h
    · next hs =>
      simp only [Except.ok.injEq] at h
      subst h
      exact ⟨⟨_, hf⟩, hs⟩
    · next nxt hs =>
      split at h
      · cases h
      · refine followExport_ok (visited := cur :: visited) ?_ h
        show (follow nodes table visited.length c).bind _ = _
        rw [hf]
        exact hs

private theorem followExport_revisits {c : String} :
    ∀ {fuel : Nat} {visited : List String} {cur : String} {x : Halt},
      (∀ y ∈ visited, ∃ j < visited.length, follow nodes table j c = some y) →
      visited.Nodup → (∀ y ∈ visited, y ∈ table.keys) →
      fuel + visited.length = table.keys.length + 1 →
      follow nodes table visited.length c = some cur →
      followExport nodes table visited cur fuel = .error x → Revisits nodes table c
  | 0, visited, cur, x, _, hnd, hsub, hfuel, _, _ => by
    have := List.Nodup.length_le_of_subset hnd (fun y hy => hsub y hy)
    omega
  | fuel + 1, visited, cur, x, hv, hnd, hsub, hfuel, hf, h => by
    simp only [followExport] at h
    split at h
    · cases h
    · next nxt hs =>
      split at h
      · next hcv =>
        obtain ⟨j, hj, hfj⟩ := hv cur hcv
        exact ⟨j, visited.length, hj, by rw [hf]; rfl, by rw [hfj, hf]⟩
      · next hcv =>
        refine followExport_revisits (visited := cur :: visited) ?_ ?_ ?_ ?_ ?_ h
        · intro y hy
          rcases List.mem_cons.mp hy with rfl | hy
          · exact ⟨visited.length, by simp, hf⟩
          · obtain ⟨j, hj, hfj⟩ := hv y hy
            exact ⟨j, by simp; omega, hfj⟩
        · exact List.nodup_cons.mpr ⟨hcv, hnd⟩
        · intro y hy
          rcases List.mem_cons.mp hy with rfl | hy
          · exact OMap.mem_keys_iff_isSome.mpr (by rw [exportStep_some hs]; rfl)
          · exact hsub y hy
        · simp only [List.length_cons]
          omega
        · show (follow nodes table visited.length c).bind _ = _
          rw [hf]
          exact hs

private theorem resolveExportTarget_ok {c v : String}
    (h : resolveExportTarget nodes table c = .ok v) :
    (∃ s, follow nodes table s c = some v) ∧ exportStep nodes table v = none :=
  followExport_ok (visited := []) rfl h

private theorem resolveExportTarget_error_iff (c : String) :
    (∃ x, resolveExportTarget nodes table c = .error x) ↔ Revisits nodes table c := by
  constructor
  · rintro ⟨x, h⟩
    exact followExport_revisits (visited := []) (by simp) List.nodup_nil (by simp) (by simp) rfl h
  · intro hr
    cases h : resolveExportTarget nodes table c with
    | error x => exact ⟨x, rfl⟩
    | ok v =>
      obtain ⟨⟨s, hs⟩, hv⟩ := resolveExportTarget_ok h
      have hnext : follow nodes table (s + 1) c = none := by
        show (follow nodes table s c).bind _ = none
        rw [hs]
        exact hv
      have := follow_isSome_of_revisits hr (s + 1)
      rw [hnext] at this
      cases this

end Exports
/-! ## Ordered maps -/

section Maps

variable {V : Type}

private theorem setEntries_fresh {k : String} {v : V} :
    ∀ {l : List (String × V)}, k ∉ l.map Prod.fst → OMap.setEntries k v l = l ++ [(k, v)]
  | [], _ => rfl
  | (k', v') :: rest, h => by
    simp only [List.map_cons, List.mem_cons, not_or] at h
    have hk : ¬ k' = k := fun e => h.1 e.symm
    simp [OMap.setEntries, hk, setEntries_fresh h.2]

private theorem entries_set_fresh {m : OMap V} {k : String} {v : V} (h : k ∉ m.keys) :
    (m.set k v).entries = m.entries ++ [(k, v)] := setEntries_fresh h

private theorem mem_setEntries {k : String} {v : V} {e : String × V} :
    ∀ {l : List (String × V)}, e ∈ OMap.setEntries k v l → e = (k, v) ∨ e ∈ l
  | [], h => by
    simp only [OMap.setEntries, List.mem_singleton] at h
    exact Or.inl h
  | (k', v') :: rest, h => by
    unfold OMap.setEntries at h
    split at h
    · next hk =>
      rcases List.mem_cons.mp h with h | h
      · left
        rw [h, hk]
      · exact Or.inr (List.mem_cons_of_mem _ h)
    · rcases List.mem_cons.mp h with h | h
      · right
        rw [h]
        exact List.mem_cons_self
      · rcases mem_setEntries h with h | h
        · exact Or.inl h
        · exact Or.inr (List.mem_cons_of_mem _ h)

private theorem copyInto_cons {m : OMap V} {e : String × V} {l : List (String × V)} :
    copyInto m (e :: l) = copyInto (m.set e.1 e.2) l := rfl

private theorem mem_keys_copyInto {x : String} :
    ∀ {m : OMap V} {l : List (String × V)},
      x ∈ (copyInto m l).keys ↔ x ∈ m.keys ∨ x ∈ l.map Prod.fst
  | m, [] => by simp [copyInto]
  | m, e :: l => by
    rw [copyInto_cons, mem_keys_copyInto, OMap.mem_keys_set, List.map_cons, List.mem_cons]
    constructor
    · rintro ((h | h) | h)
      · exact Or.inr (Or.inl h)
      · exact Or.inl h
      · exact Or.inr (Or.inr h)
    · rintro (h | h | h)
      · exact Or.inl (Or.inr h)
      · exact Or.inl (Or.inl h)
      · exact Or.inr h

private theorem get?_copyInto {k : String} {v : V} :
    ∀ {m : OMap V} {l : List (String × V)},
      (copyInto m l).get? k = some v → (k, v) ∈ l ∨ m.get? k = some v
  | m, [], h => Or.inr h
  | m, ⟨a, b⟩ :: l, h => by
    rw [copyInto_cons] at h
    rcases get?_copyInto h with h | h
    · exact Or.inl (List.mem_cons_of_mem _ h)
    · rw [OMap.get?_set] at h
      split at h
      · next he =>
        cases h
        subst he
        exact Or.inl List.mem_cons_self
      · exact Or.inr h

private theorem entries_copyInto_fresh :
    ∀ {m : OMap V} {l : List (String × V)}, (l.map Prod.fst).Nodup →
      (∀ k ∈ l.map Prod.fst, k ∉ m.keys) → (copyInto m l).entries = m.entries ++ l
  | m, [], _, _ => by simp [copyInto]
  | m, e :: l, hl, hd => by
    rw [copyInto_cons]
    have he : e.1 ∉ m.keys := hd e.1 (by simp)
    rw [List.map_cons, List.nodup_cons] at hl
    rw [entries_copyInto_fresh hl.2 (fun k hk => ?_), entries_set_fresh he, List.append_assoc]
    · rfl
    · rw [OMap.mem_keys_set]
      rintro (h | h)
      · exact hl.1 (h ▸ hk)
      · exact hd k (List.mem_cons_of_mem _ hk) h

private theorem keys_foldl_set {α : Type} (f : α → String) (g : OMap V → α → V) :
    ∀ (L : List α) (m : OMap V) (x : String),
      x ∈ (L.foldl (fun m a => m.set (f a) (g m a)) m).keys ↔ x ∈ m.keys ∨ x ∈ L.map f
  | [], m, x => by simp
  | a :: L, m, x => by
    rw [List.foldl_cons, keys_foldl_set f g L, OMap.mem_keys_set, List.map_cons, List.mem_cons]
    constructor
    · rintro ((h | h) | h)
      · exact Or.inr (Or.inl h)
      · exact Or.inl h
      · exact Or.inr (Or.inr h)
    · rintro (h | h | h)
      · exact Or.inl (Or.inr h)
      · exact Or.inl (Or.inl h)
      · exact Or.inr h

private theorem mem_entries_foldl_set {α : Type} (f : α → String) (g : α → V) :
    ∀ (L : List α) (m : OMap V) (e : String × V),
      e ∈ (L.foldl (fun m a => m.set (f a) (g a)) m).entries → e ∈ m.entries ∨ ∃ a ∈ L, e = (f a, g a)
  | [], m, e, h => Or.inl h
  | a :: L, m, e, h => by
    rw [List.foldl_cons] at h
    rcases mem_entries_foldl_set f g L _ e h with h | ⟨b, hb, rfl⟩
    · rcases mem_setEntries h with h | h
      · exact Or.inr ⟨a, List.mem_cons_self, h⟩
      · exact Or.inl h
    · exact Or.inr ⟨b, List.mem_cons_of_mem _ hb, rfl⟩

private theorem entries_foldl_set_fresh {α : Type} (f : α → String) (g : OMap V → α → V)
    (g' : α → V) (hg : ∀ m a, f a ∉ m.keys → g m a = g' a) :
    ∀ (L : List α) (m : OMap V), (L.map f).Nodup → (∀ a ∈ L, f a ∉ m.keys) →
      (L.foldl (fun m a => m.set (f a) (g m a)) m).entries =
        m.entries ++ L.map (fun a => (f a, g' a))
  | [], m, _, _ => by simp
  | a :: L, m, hn, hd => by
    rw [List.map_cons, List.nodup_cons] at hn
    have ha : f a ∉ m.keys := hd a List.mem_cons_self
    rw [List.foldl_cons, entries_foldl_set_fresh f g g' hg L _ hn.2 ?_, entries_set_fresh ha,
      hg m a ha, List.map_cons, List.append_assoc]
    · rfl
    · intro b hb hm
      rcases OMap.mem_keys_set.mp hm with h | h
      · exact hn.1 (h ▸ List.mem_map_of_mem hb)
      · exact hd b (List.mem_cons_of_mem _ hb) h

private theorem getD_foldl_append {α : Type} (f p : α → String) :
    ∀ (L : List α) (m : OMap (List String)) (k : String),
      ((L.foldl (fun m a => m.set (f a) ((m.get? (f a)).getD [] ++ [p a])) m).get? k).getD [] =
        (m.get? k).getD [] ++ (L.filter (fun a => decide (f a = k))).map p
  | [], m, k => by simp
  | a :: L, m, k => by
    rw [List.foldl_cons, getD_foldl_append f p L, OMap.get?_set]
    by_cases h : k = f a
    · subst h
      simp [List.filter]
    · have h' : ¬ f a = k := fun e => h e.symm
      simp [h, h', List.filter]

end Maps

/-! ## Lists -/

private theorem nodup_of_filter_le {α : Type} (f : α → String) :
    ∀ (L : List α), (∀ k, (L.filter (fun a => decide (f a = k))).length ≤ 1) → (L.map f).Nodup
  | [], _ => List.nodup_nil
  | a :: L, h => by
    rw [List.map_cons, List.nodup_cons]
    constructor
    · intro hm
      obtain ⟨b, hb, hfb⟩ := List.mem_map.mp hm
      have h1 := h (f a)
      have hbf : b ∈ L.filter (fun a' => decide (f a' = f a)) :=
        List.mem_filter.mpr ⟨hb, by simp [hfb]⟩
      have h2 := List.length_pos_of_mem hbf
      have hpos : decide (f a = f a) = true := by simp
      rw [List.filter_cons_of_pos (p := fun a' => decide (f a' = f a)) (l := L) hpos,
        List.length_cons] at h1
      omega
    · refine nodup_of_filter_le f L (fun k => ?_)
      have := h k
      by_cases hp : decide (f a = k) = true
      · rw [List.filter_cons_of_pos (p := fun a' => decide (f a' = k)) (l := L) hp,
          List.length_cons] at this
        omega
      · rw [List.filter_cons_of_neg (p := fun a' => decide (f a' = k)) (l := L) hp] at this
        exact this

private theorem split_of_mem_append {α : Type} {a b : α} {L₁ L₂ L₃ : List α}
    (ha : a ∈ L₁) (hb : b ∈ L₂) :
    ∃ pre mid post, L₁ ++ L₂ ++ L₃ = pre ++ a :: mid ++ b :: post := by
  obtain ⟨s, t, rfl⟩ := List.append_of_mem ha
  obtain ⟨u, v, rfl⟩ := List.append_of_mem hb
  exact ⟨s, t ++ u, v ++ L₃, by simp⟩

/-! ## One document's walk -/

/-- The kept components of a document by identity, as its walk builds them. -/
private def localNodes (c : Document) : OMap (Document × Instance) :=
  (kept c).foldl (fun m i => m.set (qualified c.prefix_ i.name) (c, i)) OMap.empty

/-- The declarations of a document by identity, as its walk records them. -/
private def localDeclaring (c : Document) : OMap (List String) :=
  (kept c).foldl (fun m i => m.set (qualified c.prefix_ i.name)
    ((m.get? (qualified c.prefix_ i.name)).getD [] ++ [i.subsystemPath])) OMap.empty

private theorem evalActive_true {a : Active} (h : evalActive a = .ok true) : keeps a = true := by
  cases a with
  | absent => rfl
  | written b => cases b <;> simp_all [evalActive, keeps]
  | invalid l => simp [evalActive] at h

private theorem evalActive_false {a : Active} (h : evalActive a = .ok false) :
    a = .written false := by
  cases a with
  | absent => simp [evalActive] at h
  | written b => cases b <;> simp_all [evalActive]
  | invalid l => simp [evalActive] at h

private theorem evalActive_error {a : Active} {x : Halt} (h : evalActive a = .error x) :
    x = .activeToggleNotABoolean ∧ isBoolean a = false := by
  cases a with
  | absent => simp [evalActive] at h
  | written b => simp [evalActive] at h
  | invalid l =>
    simp only [evalActive, Except.error.injEq] at h
    exact ⟨h.symm, rfl⟩

private theorem visitAll_ok {d : Document} :
    ∀ {is : List Instance} {w w' : Walked}, visitAll d is w = .ok w' →
      (∀ i ∈ is, isBoolean i.decl.active = true) ∧
      w'.nodes = (is.filter (fun i => keeps i.decl.active)).foldl
        (fun m i => m.set (qualified d.prefix_ i.name) (d, i)) w.nodes ∧
      w'.declaring = (is.filter (fun i => keeps i.decl.active)).foldl
        (fun m i => m.set (qualified d.prefix_ i.name)
          ((m.get? (qualified d.prefix_ i.name)).getD [] ++ [i.subsystemPath])) w.declaring ∧
      (∀ x, x ∈ w'.pruned.keys ↔ x ∈ w.pruned.keys ∨
        ∃ i ∈ is, i.decl.active = .written false ∧ x = qualified d.prefix_ i.name) ∧
      w'.exports = w.exports
  | [], w, w', h => by
    simp only [visitAll, Except.ok.injEq] at h
    subst h
    simp
  | i :: is, w, w', h => by
    simp only [visitAll, visit] at h
    cases ha : i.decl.active with
    | invalid l => simp [ha, evalActive] at h
    | absent =>
      simp only [ha, evalActive] at h
      obtain ⟨hb, hn, hdl, hp, he⟩ := visitAll_ok h
      refine ⟨?_, ?_, ?_, ?_, he⟩
      · intro j hj
        rcases List.mem_cons.mp hj with rfl | hj
        · rw [ha]; rfl
        · exact hb j hj
      · rw [hn]; simp [List.filter, ha, keeps]
      · rw [hdl]; simp [List.filter, ha, keeps]
      · intro x
        rw [hp x]
        simp only [List.mem_cons]
        constructor
        · rintro (h | ⟨j, hj, hjf, rfl⟩)
          · exact Or.inl h
          · exact Or.inr ⟨j, Or.inr hj, hjf, rfl⟩
        · rintro (h | ⟨j, (rfl | hj), hjf, rfl⟩)
          · exact Or.inl h
          · rw [ha] at hjf; cases hjf
          · exact Or.inr ⟨j, hj, hjf, rfl⟩
    | written b =>
      cases b with
      | true =>
        simp only [ha, evalActive] at h
        obtain ⟨hb, hn, hdl, hp, he⟩ := visitAll_ok h
        refine ⟨?_, ?_, ?_, ?_, he⟩
        · intro j hj
          rcases List.mem_cons.mp hj with rfl | hj
          · rw [ha]; rfl
          · exact hb j hj
        · rw [hn]; simp [List.filter, ha, keeps]
        · rw [hdl]; simp [List.filter, ha, keeps]
        · intro x
          rw [hp x]
          simp only [List.mem_cons]
          constructor
          · rintro (h | ⟨j, hj, hjf, rfl⟩)
            · exact Or.inl h
            · exact Or.inr ⟨j, Or.inr hj, hjf, rfl⟩
          · rintro (h | ⟨j, (rfl | hj), hjf, rfl⟩)
            · exact Or.inl h
            · rw [ha] at hjf; cases hjf
            · exact Or.inr ⟨j, hj, hjf, rfl⟩
      | false =>
        simp only [ha, evalActive] at h
        obtain ⟨hb, hn, hdl, hp, he⟩ := visitAll_ok h
        refine ⟨?_, ?_, ?_, ?_, he⟩
        · intro j hj
          rcases List.mem_cons.mp hj with rfl | hj
          · rw [ha]; rfl
          · exact hb j hj
        · rw [hn]; simp [List.filter, ha, keeps]
        · rw [hdl]; simp [List.filter, ha, keeps]
        · intro x
          rw [hp x, OMap.mem_keys_set]
          simp only [List.mem_cons]
          constructor
          · rintro ((rfl | h) | ⟨j, hj, hjf, rfl⟩)
            · exact Or.inr ⟨i, Or.inl rfl, ha, rfl⟩
            · exact Or.inl h
            · exact Or.inr ⟨j, Or.inr hj, hjf, rfl⟩
          · rintro (h | ⟨j, (rfl | hj), hjf, rfl⟩)
            · exact Or.inl (Or.inr h)
            · exact Or.inl (Or.inl rfl)
            · exact Or.inr ⟨j, hj, hjf, rfl⟩

private theorem visitAll_error {d : Document} :
    ∀ {is : List Instance} {w : Walked} {x : Halt}, visitAll d is w = .error x →
      x = .activeToggleNotABoolean ∧ ∃ i ∈ is, isBoolean i.decl.active = false
  | [], w, x, h => by simp [visitAll] at h
  | i :: is, w, x, h => by
    simp only [visitAll, visit] at h
    cases ha : i.decl.active with
    | invalid l =>
      simp only [ha, evalActive, Except.error.injEq] at h
      exact ⟨h.symm, i, List.mem_cons_self, by rw [ha]; rfl⟩
    | absent =>
      simp only [ha, evalActive] at h
      obtain ⟨hx, j, hj, hb⟩ := visitAll_error h
      exact ⟨hx, j, List.mem_cons_of_mem _ hj, hb⟩
    | written b =>
      cases b <;> simp only [ha, evalActive] at h <;>
        obtain ⟨hx, j, hj, hb⟩ := visitAll_error h <;>
        exact ⟨hx, j, List.mem_cons_of_mem _ hj, hb⟩

private theorem mem_keys_localNodes {c : Document} {x : String} :
    x ∈ (localNodes c).keys ↔ x ∈ keptIds c := by
  unfold localNodes keptIds
  rw [keys_foldl_set (fun i : Instance => qualified c.prefix_ i.name)
    (fun (_ : OMap (Document × Instance)) (i : Instance) => (c, i))]
  simp

private theorem mem_keys_localDeclaring {c : Document} {x : String} :
    x ∈ (localDeclaring c).keys ↔ x ∈ keptIds c := by
  unfold localDeclaring keptIds
  rw [keys_foldl_set (fun i : Instance => qualified c.prefix_ i.name)
    (fun (m : OMap (List String)) (i : Instance) =>
      (m.get? (qualified c.prefix_ i.name)).getD [] ++ [i.subsystemPath])]
  simp

private theorem mem_localNodes {c : Document} {e : String × (Document × Instance)}
    (h : e ∈ (localNodes c).entries) : ∃ i ∈ kept c, e = (qualified c.prefix_ i.name, (c, i)) := by
  unfold localNodes at h
  rcases mem_entries_foldl_set (fun i : Instance => qualified c.prefix_ i.name)
      (fun i : Instance => (c, i)) _ _ _ h with
    h | h
  · simp [OMap.empty] at h
  · exact h

private theorem localNodes_fresh {c : Document} (h : (keptIds c).Nodup) :
    (localNodes c).entries = (kept c).map (fun i => (qualified c.prefix_ i.name, (c, i))) := by
  unfold localNodes
  rw [entries_foldl_set_fresh (fun i : Instance => qualified c.prefix_ i.name)
    (fun (_ : OMap (Document × Instance)) (i : Instance) => (c, i))
    (fun i : Instance => (c, i)) (fun _ _ _ => rfl) _ _ h (by simp)]
  rfl

private theorem localDeclaring_once {c : Document} :
    (∀ e ∈ (localDeclaring c).entries, e.2.length ≤ 1) ↔ (keptIds c).Nodup := by
  constructor
  · intro h
    apply nodup_of_filter_le
    intro k
    have hg := getD_foldl_append (fun i : Instance => qualified c.prefix_ i.name)
      (fun i : Instance => i.subsystemPath)
      (kept c) OMap.empty k
    simp only [OMap.get?_empty, Option.getD_none, List.nil_append] at hg
    rw [← List.length_map (f := fun i : Instance => i.subsystemPath), ← hg]
    cases hk : (localDeclaring c).get? k with
    | none =>
      unfold localDeclaring at hk
      rw [hk]
      simp
    | some ps =>
      unfold localDeclaring at hk
      rw [hk]
      exact h (k, ps) (OMap.get?_eq_some_iff.mp (by unfold localDeclaring; exact hk))
  · intro h e he
    have hent : (localDeclaring c).entries =
        (kept c).map (fun i => (qualified c.prefix_ i.name, [i.subsystemPath])) := by
      unfold localDeclaring
      rw [entries_foldl_set_fresh (fun i : Instance => qualified c.prefix_ i.name)
        (fun (m : OMap (List String)) (i : Instance) =>
          (m.get? (qualified c.prefix_ i.name)).getD [] ++ [i.subsystemPath])
        (fun i : Instance => [i.subsystemPath])
        (fun m i hm => by rw [OMap.get?_eq_none_iff.mpr hm]; rfl) _ _ h (by simp)]
      rfl
    rw [hent] at he
    obtain ⟨i, _, rfl⟩ := List.mem_map.mp he
    simp

/-! ## What a walk that returns has built -/

/-- What the walk has built from the documents `B`, the first being the document walked and the
others the modules below it read so far. -/
private structure Inv (B : List Document) (w : Walked) : Prop where
  nodes : w.nodes.entries = B.flatMap (fun c => (localNodes c).entries)
  declaring : w.declaring.entries = B.flatMap (fun c => (localDeclaring c).entries)
  pruned : ∀ x, x ∈ w.pruned.keys ↔
    ∃ c ∈ B, ∃ i ∈ instances c, i.decl.active = .written false ∧ x = qualified c.prefix_ i.name
  exports : ∀ k v, w.exports.get? k = some v →
    ∃ c ∈ B.tail, ∃ e ∈ c.exports.entries, k = qualified c.prefix_ e.1 ∧
      ∃ (nodes : List String) (below : OMap String), (∀ x ∈ nodes, x ∈ w.nodes.keys) ∧
        (∀ a ∈ below.keys, a ∈ w.exports.keys) ∧
        resolveExportTarget nodes (followedExports c.prefix_ c.exports.entries below)
          (qualified c.prefix_ e.2) = .ok v
  exportKeys : ∀ c ∈ B.tail, ∀ e ∈ c.exports.entries, qualified c.prefix_ e.1 ∈ w.exports.keys

private theorem Inv.keys {B : List Document} {w : Walked} (hw : Inv B w) {x : String} :
    x ∈ w.nodes.keys ↔ ∃ c ∈ B, x ∈ keptIds c := by
  unfold OMap.keys
  rw [hw.nodes, List.map_flatMap, List.mem_flatMap]
  constructor
  · rintro ⟨c, hc, hx⟩
    exact ⟨c, hc, mem_keys_localNodes.mp hx⟩
  · rintro ⟨c, hc, hx⟩
    exact ⟨c, hc, mem_keys_localNodes.mpr hx⟩

private theorem Inv.declKeys {B : List Document} {w : Walked} (hw : Inv B w) {x : String} :
    x ∈ w.declaring.keys ↔ x ∈ w.nodes.keys := by
  rw [hw.keys]
  unfold OMap.keys
  rw [hw.declaring, List.map_flatMap, List.mem_flatMap]
  constructor
  · rintro ⟨c, hc, hx⟩
    exact ⟨c, hc, mem_keys_localDeclaring.mp hx⟩
  · rintro ⟨c, hc, hx⟩
    exact ⟨c, hc, mem_keys_localDeclaring.mpr hx⟩

private theorem Inv.withModules {B : List Document} {w : Walked} (hw : Inv B w)
    (m : OMap String) : Inv B { w with modules := m } :=
  ⟨hw.nodes, hw.declaring, hw.pruned, hw.exports, hw.exportKeys⟩

private theorem inv_single {d : Document} {w : Walked}
    (h : visitAll d (instances d) Walked.empty = .ok w) : Inv [d] w := by
  obtain ⟨_, hn, hdl, hp, he⟩ := visitAll_ok h
  refine ⟨?_, ?_, ?_, ?_, ?_⟩
  · rw [hn]; simp [localNodes, kept, Walked.empty]
  · rw [hdl]; simp [localDeclaring, kept, Walked.empty]
  · intro x
    rw [hp x]
    simp [Walked.empty]
  · intro k v hk
    rw [he] at hk
    simp [Walked.empty] at hk
  · intro c hc
    simp at hc

private theorem resolveExports_ok {nodes : List String} {table : OMap String} {pfx : String} :
    ∀ {m m' : OMap String} {l : List (String × String)},
      resolveExports nodes table pfx m l = .ok m' →
      (∀ k v, m'.get? k = some v → m.get? k = some v ∨
        ∃ e ∈ l, k = qualified pfx e.1 ∧
          resolveExportTarget nodes table (qualified pfx e.2) = .ok v) ∧
      (∀ x, x ∈ m'.keys ↔ x ∈ m.keys ∨ ∃ e ∈ l, x = qualified pfx e.1)
  | m, m', [], h => by
    simp only [resolveExports, Except.ok.injEq] at h
    subst h
    exact ⟨fun _ _ hk => Or.inl hk, fun x => by simp⟩
  | m, m', (alias, ref) :: l, h => by
    simp only [resolveExports] at h
    split at h
    · cases h
    · next r hr =>
      obtain ⟨hg, hk⟩ := resolveExports_ok h
      refine ⟨fun k v hkv => ?_, fun x => ?_⟩
      · rcases hg k v hkv with h' | ⟨e, he, rfl, hres⟩
        · rw [OMap.get?_set] at h'
          split at h'
          · next hke =>
            cases h'
            exact Or.inr ⟨(alias, ref), List.mem_cons_self, hke, hr⟩
          · exact Or.inl h'
        · exact Or.inr ⟨e, List.mem_cons_of_mem _ he, rfl, hres⟩
      · rw [hk x, OMap.mem_keys_set]
        simp only [List.mem_cons]
        constructor
        · rintro ((h | h) | ⟨e, he, rfl⟩)
          · exact Or.inr ⟨(alias, ref), Or.inl rfl, h⟩
          · exact Or.inl h
          · exact Or.inr ⟨e, Or.inr he, rfl⟩
        · rintro (h | ⟨e, (rfl | he), rfl⟩)
          · exact Or.inl (Or.inr h)
          · exact Or.inl (Or.inl rfl)
          · exact Or.inr ⟨e, he, rfl⟩

private theorem resolveExports_error {nodes : List String} {table : OMap String} {pfx : String} :
    ∀ {m : OMap String} {l : List (String × String)} {x : Halt},
      resolveExports nodes table pfx m l = .error x →
      ∃ e ∈ l, resolveExportTarget nodes table (qualified pfx e.2) = .error x
  | m, [], x, h => by simp [resolveExports] at h
  | m, (alias, ref) :: l, x, h => by
    simp only [resolveExports] at h
    split at h
    · next x' hr =>
      cases h
      exact ⟨(alias, ref), List.mem_cons_self, hr⟩
    · obtain ⟨e, he, hr⟩ := resolveExports_error h
      exact ⟨e, List.mem_cons_of_mem _ he, hr⟩

private theorem mergeNodes_ok :
    ∀ {m m' : OMap (Document × Instance)} {l : List (String × (Document × Instance))},
      mergeNodes m l = .ok m' → m'.entries = m.entries ++ l
  | m, m', [], h => by
    simp only [mergeNodes, Except.ok.injEq] at h
    subst h
    simp
  | m, m', (k, v) :: l, h => by
    simp only [mergeNodes] at h
    split at h
    · cases h
    · next hk =>
      rw [mergeNodes_ok h, entries_set_fresh hk, List.append_assoc]
      rfl

private theorem mergeNodes_error :
    ∀ {m : OMap (Document × Instance)} {l : List (String × (Document × Instance))} {x : Halt},
      mergeNodes m l = .error x → (l.map Prod.fst).Nodup →
      x = .nameCollision ∧ ∃ k ∈ l.map Prod.fst, k ∈ m.keys
  | m, [], x, h, _ => by simp [mergeNodes] at h
  | m, (k, v) :: l, x, h, hnd => by
    simp only [mergeNodes] at h
    split at h
    · next hk =>
      cases h
      exact ⟨rfl, k, by simp, hk⟩
    · next hk =>
      rw [List.map_cons, List.nodup_cons] at hnd
      obtain ⟨hx, k', hk', hm⟩ := mergeNodes_error h hnd.2
      refine ⟨hx, k', List.mem_cons_of_mem _ hk', ?_⟩
      rcases OMap.mem_keys_set.mp hm with h' | h'
      · exact absurd (h' ▸ hk') hnd.1
      · exact h'

private theorem mergeChild_ok {w cw w' : Walked} {c : Document} {B inner : List Document}
    (hB : B ≠ []) (hw : Inv B w) (hcw : Inv (c :: inner) cw) (h : mergeChild w cw c = .ok w') :
    Inv (B ++ c :: inner) w' := by
  unfold mergeChild at h
  split at h
  · cases h
  · next nodes hn =>
    split at h
    · cases h
    · next exports hex =>
      simp only [Except.ok.injEq] at h
      subst h
      have hne := mergeNodes_ok hn
      have hnd : (nodes.entries.map Prod.fst).Nodup := nodes.distinct
      rw [hne, List.map_append, List.nodup_append] at hnd
      have hdisj : ∀ k ∈ cw.nodes.keys, k ∉ w.nodes.keys := fun k hk hk' => hnd.2.2 k hk' k hk rfl
      have hnk : ∀ x, x ∈ nodes.keys ↔ x ∈ w.nodes.keys ∨ x ∈ cw.nodes.keys := by
        intro x
        unfold OMap.keys
        rw [hne, List.map_append, List.mem_append]
      obtain ⟨hexg, hexk⟩ := resolveExports_ok hex
      have hfk : ∀ x, x ∈ (copyInto exports cw.exports.entries).keys ↔
          x ∈ w.exports.keys ∨ (∃ e ∈ c.exports.entries, x = qualified c.prefix_ e.1) ∨
            x ∈ cw.exports.keys := by
        intro x
        rw [mem_keys_copyInto, hexk x]
        constructor
        · rintro ((h | h) | h)
          · exact Or.inl h
          · exact Or.inr (Or.inl h)
          · exact Or.inr (Or.inr h)
        · rintro (h | h | h)
          · exact Or.inl (Or.inl h)
          · exact Or.inl (Or.inr h)
          · exact Or.inr h
      have htail : (B ++ c :: inner).tail = B.tail ++ c :: inner := List.tail_append_of_ne_nil hB
      refine ⟨?_, ?_, ?_, ?_, ?_⟩
      · show nodes.entries = _
        rw [hne, hw.nodes, hcw.nodes, List.flatMap_append]
      · show (copyInto w.declaring cw.declaring.entries).entries = _
        rw [entries_copyInto_fresh cw.declaring.distinct (fun k hk hk' => hdisj k
          ((hcw.declKeys).mp hk) ((hw.declKeys).mp hk')), hw.declaring, hcw.declaring,
          List.flatMap_append]
      · intro x
        show x ∈ (copyInto w.pruned cw.pruned.entries).keys ↔ _
        rw [mem_keys_copyInto]
        change x ∈ w.pruned.keys ∨ x ∈ cw.pruned.keys ↔ _
        rw [hw.pruned x, hcw.pruned x]
        simp only [List.mem_append]
        constructor
        · rintro (⟨c', hc', h⟩ | ⟨c', hc', h⟩)
          · exact ⟨c', Or.inl hc', h⟩
          · exact ⟨c', Or.inr hc', h⟩
        · rintro ⟨c', (hc' | hc'), h⟩
          · exact Or.inl ⟨c', hc', h⟩
          · exact Or.inr ⟨c', hc', h⟩
      · intro k v hkv
        change (copyInto exports cw.exports.entries).get? k = some v at hkv
        rw [htail]
        have hmono_n : ∀ y, y ∈ w.nodes.keys ∨ y ∈ cw.nodes.keys → y ∈ nodes.keys :=
          fun y hy => (hnk y).mpr hy
        rcases get?_copyInto hkv with hkv | hkv
        · obtain ⟨c', hc', e, he, rfl, ns, t, hns, ht, hres⟩ :=
            hcw.exports k v (OMap.get?_eq_some_iff.mpr hkv)
          refine ⟨c', List.mem_append_right _ (List.mem_cons_of_mem _ hc'), e, he, rfl, ns, t,
            fun y hy => hmono_n y (Or.inr (hns y hy)),
            fun a ha => (hfk a).mpr (Or.inr (Or.inr (ht a ha))), hres⟩
        · rcases hexg k v hkv with hkv | ⟨e, he, rfl, hres⟩
          · obtain ⟨c', hc', e, he, rfl, ns, t, hns, ht, hres⟩ := hw.exports k v hkv
            exact ⟨c', List.mem_append_left _ hc', e, he, rfl, ns, t,
              fun y hy => hmono_n y (Or.inl (hns y hy)),
              fun a ha => (hfk a).mpr (Or.inl (ht a ha)), hres⟩
          · exact ⟨c, List.mem_append_right _ List.mem_cons_self, e, he, rfl, nodes.keys,
              cw.exports, fun y hy => hy,
              fun a ha => (hfk a).mpr (Or.inr (Or.inr ha)), hres⟩
      · intro c' hc' e he
        change qualified c'.prefix_ e.1 ∈ (copyInto exports cw.exports.entries).keys
        rw [htail] at hc'
        rw [hfk]
        rcases List.mem_append.mp hc' with hc' | hc'
        · exact Or.inl (hw.exportKeys c' hc' e he)
        · rcases List.mem_cons.mp hc' with rfl | hc'
          · exact Or.inr (Or.inl ⟨e, he, rfl⟩)
          · exact Or.inr (Or.inr (hcw.exportKeys c' hc' e he))

private theorem mergeChild_error {w cw : Walked} {c : Document} {x : Halt}
    (h : mergeChild w cw c = .error x) :
    (x = .nameCollision ∧ ∃ k ∈ cw.nodes.keys, k ∈ w.nodes.keys) ∨
    (x = .reexportCycle ∧ ∃ e ∈ c.exports.entries, ∃ nodes : List String,
      (∀ y ∈ cw.nodes.keys, y ∈ nodes) ∧
      ∃ x', resolveExportTarget nodes (followedExports c.prefix_ c.exports.entries cw.exports)
        (qualified c.prefix_ e.2) = .error x') := by
  unfold mergeChild at h
  split at h
  · next x' hn =>
    simp only [Except.error.injEq] at h
    subst h
    exact Or.inl (mergeNodes_error hn cw.nodes.distinct)
  · next nodes hn =>
    split at h
    · next x' hex =>
      simp only [Except.error.injEq] at h
      subst h
      obtain ⟨e, he, hr⟩ := resolveExports_error hex
      refine Or.inr ⟨followExport_error_cycle hr, e, he, nodes.keys, fun y hy => ?_, _, hr⟩
      · unfold OMap.keys
        rw [mergeNodes_ok hn, List.map_append]
        exact List.mem_append_right _ hy
    · cases h
private theorem flatMap_congr_mem {α β : Type} {f g : α → List β} :
    ∀ {L : List α}, (∀ a ∈ L, f a = g a) → L.flatMap f = L.flatMap g
  | [], _ => rfl
  | a :: L, h => by
    rw [List.flatMap_cons, List.flatMap_cons, h a List.mem_cons_self,
      flatMap_congr_mem (fun b hb => h b (List.mem_cons_of_mem _ hb))]

/-- What a walk at `fuel` that returns says of the documents it read. -/
private def WalkReturns (fuel : Nat) : Prop :=
  ∀ {visited : List String} {d : Document} {rest left : List Document} {w : Walked},
    walk fuel visited d rest = (.ok w, left) →
    ∃ ds, rest = ds ++ left ∧ (∀ i ∈ instances d, isBoolean i.decl.active = true) ∧
      ReadsFrom fuel visited d d.imports.entries ds ∧ Inv (d :: ds) w

private theorem importsLoop_ok {n : Nat} {visited : List String} {d : Document}
    (ih : WalkReturns n) :
    ∀ {es : List (String × ModuleImport)} {B : List Document} {w w' : Walked}
      {rest left : List Document},
      B ≠ [] → Inv B w → importsLoop (walk n) visited d es w rest = (.ok w', left) →
      ∃ ds, rest = ds ++ left ∧ ReadsFrom (n + 1) visited d es ds ∧ Inv (B ++ ds) w'
  | [], B, w, w', rest, left, _, hw, h => by
    simp only [importsLoop, Prod.mk.injEq, Except.ok.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    exact ⟨[], by simp, .nil, by simpa using hw⟩
  | (name, imp) :: more, B, w, w', rest, left, hB, hw, h => by
    simp only [importsLoop] at h
    cases he : evalActive imp.active with
    | error x =>
      rw [he] at h
      cases h
    | ok b =>
      cases b with
      | false =>
        rw [he] at h
        obtain ⟨ds, h1, h2, h3⟩ := importsLoop_ok ih hB hw h
        exact ⟨ds, h1, .skip (evalActive_false he) h2, h3⟩
      | true =>
        rw [he] at h
        simp only at h
        split at h
        · cases h
        · next hv =>
          split at h
          · cases h
          · next c rest' =>
            split at h
            · next hl =>
              split at h
              · cases h
              · next cw left' hsub =>
                split at h
                · cases h
                · next w'' hm =>
                  obtain ⟨inner, hr, hb, hreads, hinv⟩ := ih hsub
                  have hw' := hw.withModules (w.modules.set (qualified d.prefix_ name) d.sourceFile)
                  have hinv' := mergeChild_ok hB hw' hinv hm
                  obtain ⟨ds, h1, h2, h3⟩ := importsLoop_ok ih (by simp) hinv' h
                  refine ⟨c :: inner ++ ds, ?_, .load (evalActive_true he) hv hl hb hreads h2, ?_⟩
                  · rw [hr, h1]
                    simp
                  · simpa [List.append_assoc] using h3
            · cases h

private theorem walk_ok : ∀ (n : Nat), WalkReturns n
  | 0, _, _, _, _, _, h => by simp [walk] at h
  | n + 1, visited, d, rest, left, w, h => by
    simp only [walk] at h
    split at h
    · cases h
    · next w0 hv =>
      obtain ⟨hb, _, _, _, _⟩ := visitAll_ok hv
      obtain ⟨ds, h1, h2, h3⟩ := importsLoop_ok (walk_ok n) (List.cons_ne_nil _ _) (inv_single hv) h
      exact ⟨ds, h1, hb, h2, by simpa using h3⟩

private theorem compose_ok {docs : List Document} {w : Walked} (h : compose docs = .ok w) :
    Follows docs ∧ Inv docs w := by
  match docs, h with
  | [], h => simp [compose] at h
  | root :: rest, h =>
    simp only [compose] at h
    by_cases hroot : root.prefix_ = "" ∧ root.type = "" ∧ root.importedBy = ""
    · rw [ite_eq_left_of_eq_true _ _ (eq_true hroot)] at h
      cases hwk : walk (maxModuleDepth + 1) [] root rest with
      | mk r left =>
        rw [hwk] at h
        cases r with
        | error y => cases left <;> cases y <;> simp at h
        | ok w' =>
          cases left with
          | cons _ _ => simp at h
          | nil =>
            simp only [Except.ok.injEq] at h
            subst h
            obtain ⟨ds, h1, hb, h2, h3⟩ := walk_ok _ hwk
            rw [List.append_nil] at h1
            rw [h1]
            exact ⟨⟨root, ds, rfl, hroot.1, hroot.2.1, hroot.2.2, hb, h2⟩, h3⟩
    · rw [ite_eq_right_of_eq_false _ _ (eq_false hroot)] at h
      cases h

private theorem flatten_ok {docs : List Document} {F : Flattened} (h : flatten docs = .ok F) :
    ∃ w, compose docs = .ok w ∧ F = w.flattened := by
  unfold flatten at h
  split at h
  · cases h
  · next w hw =>
    simp only [Except.ok.injEq] at h
    exact ⟨w, hw, h.symm⟩

private theorem flatten_of_compose {docs : List Document} {w : Walked} (h : compose docs = .ok w) :
    flatten docs = .ok w.flattened := by
  unfold flatten
  rw [h]

private theorem verdict_none {docs : List Document} (h : verdict docs = none) :
    ∃ w, compose docs = .ok w ∧ declaredOnce w = true := by
  unfold verdict at h
  split at h
  · cases h
  · next w hw =>
    split at h
    · next hd => exact ⟨w, hw, hd⟩
    · cases h

private theorem declaredOnce_iff {B : List Document} {w : Walked} (hw : Inv B w) :
    declaredOnce w = true ↔ ∀ d ∈ B, (keptIds d).Nodup := by
  unfold declaredOnce
  rw [hw.declaring, List.all_flatMap, List.all_eq_true]
  constructor
  · intro h d hd
    apply localDeclaring_once.mp
    intro e he
    have := List.all_eq_true.mp (h d hd) e he
    simpa using this
  · intro h d hd
    apply List.all_eq_true.mpr
    intro e he
    simpa using localDeclaring_once.mpr (h d hd) e he

private theorem nodes_of_once {B : List Document} {w : Walked} (hw : Inv B w)
    (h : ∀ d ∈ B, (keptIds d).Nodup) :
    w.flattened.nodes = B.flatMap (fun d => (kept d).map (flatNode d)) := by
  unfold Walked.flattened
  simp only
  rw [hw.nodes, List.map_flatMap]
  apply flatMap_congr_mem
  intro d hd
  rw [localNodes_fresh (h d hd), List.map_map]
  rfl

private theorem cross_distinct {docs : List Document} {w : Walked} (hw : Inv docs w) :
    CrossDistinct docs := by
  intro pre a mid b post hdocs x hxa hxb
  have hnd : (w.nodes.entries.map Prod.fst).Nodup := w.nodes.distinct
  rw [hw.nodes, hdocs] at hnd
  simp only [List.flatMap_append, List.flatMap_cons, List.map_append, List.append_assoc] at hnd
  rw [List.nodup_append] at hnd
  have hnd2 := hnd.2.1
  rw [List.nodup_append] at hnd2
  have hxa' : x ∈ (localNodes a).entries.map Prod.fst := mem_keys_localNodes.mpr hxa
  have hxb' : x ∈ (localNodes b).entries.map Prod.fst := mem_keys_localNodes.mpr hxb
  exact hnd2.2.2 x hxa' x (List.mem_append_right _ (List.mem_append_left _ hxb')) rfl
/-! ## Where a declaration sits in its subsystem tree -/

private theorem along_mono {subs subs' : List (String × Subsystem)}
    {chain : List (String × Subsystem)} (h : Along subs chain) (hs : ∀ x ∈ subs, x ∈ subs') :
    Along subs' chain := by
  cases h with
  | top hm => exact .top (hs _ hm)
  | down hm hr => exact .down (hs _ hm) hr

mutual

private theorem subsystemInstances_mem (path : String) (scope : List FU) (name : String) :
    ∀ (sub : Subsystem) {i : Instance}, i ∈ subsystemInstances path scope name sub →
      ∃ (outer : List (String × Subsystem)) (sname : String) (s : Subsystem),
        (∃ r, (name, sub) :: r = outer ++ [(sname, s)] ∧ (r = [] ∨ Along sub.subsystems r)) ∧
        (i.name, i.decl) ∈ s.components.entries ∧
        i.subsystemPath = (outer ++ [(sname, s)]).foldl (fun p e => subsystemPath p e.1) path ∧
        i.synthesized = s.synthesized ∧
        i.scope = scope ++ (outer ++ [(sname, s)]).flatMap (fun e => scopeEntries e.2)
  | ⟨syn, feats, comps, subs⟩, i, h => by
    rcases List.mem_append.mp h with h | h
    · obtain ⟨e, he, rfl⟩ := List.mem_map.mp h
      exact ⟨[], name, ⟨syn, feats, comps, subs⟩, ⟨[], rfl, Or.inl rfl⟩, he, rfl, rfl,
        by simp [scopeEntries]⟩
    · obtain ⟨outer, sname, s, hal, hc, hp, hs, hsc⟩ :=
        treeInstances_mem (subsystemPath path name)
          (scope ++ feats.entries.map (fun f => scopeEntry f.1 f.2)) subs h
      refine ⟨(name, ⟨syn, feats, comps, subs⟩) :: outer, sname, s,
        ⟨outer ++ [(sname, s)], rfl, Or.inr hal⟩, hc, ?_, hs, ?_⟩
      · rw [hp]
        rfl
      · rw [hsc]
        simp [scopeEntries, List.append_assoc]

private theorem treeInstances_mem (path : String) (scope : List FU) :
    ∀ (subs : List (String × Subsystem)) {i : Instance}, i ∈ treeInstances path scope subs →
      ∃ (outer : List (String × Subsystem)) (sname : String) (s : Subsystem),
        Along subs (outer ++ [(sname, s)]) ∧
        (i.name, i.decl) ∈ s.components.entries ∧
        i.subsystemPath = (outer ++ [(sname, s)]).foldl (fun p e => subsystemPath p e.1) path ∧
        i.synthesized = s.synthesized ∧
        i.scope = scope ++ (outer ++ [(sname, s)]).flatMap (fun e => scopeEntries e.2)
  | [], i, h => by simp [treeInstances] at h
  | (n, sub) :: rest, i, h => by
    rcases List.mem_append.mp h with h | h
    · obtain ⟨outer, sname, s, ⟨r, hr, hra⟩, hc, hp, hs, hsc⟩ :=
        subsystemInstances_mem path scope n sub h
      refine ⟨outer, sname, s, ?_, hc, hp, hs, hsc⟩
      rw [← hr]
      rcases hra with rfl | hra
      · exact .top List.mem_cons_self
      · exact .down List.mem_cons_self hra
    · obtain ⟨outer, sname, s, hal, hc, hp, hs, hsc⟩ := treeInstances_mem path scope rest h
      exact ⟨outer, sname, s, along_mono hal (fun x hx => List.mem_cons_of_mem _ hx), hc, hp, hs,
        hsc⟩

end
/-! ## Where a walk that halts halted -/

/-- What a halt the walk of `d` raised says of the documents from `d` on, `D`, with `fuel` levels
left, the types `visited` on `d`'s branch, and `left` the documents still unread when it halted. -/
private def Located (x : Halt) (fuel : Nat) (visited : List String) (d : Document)
    (D left : List Document) : Prop :=
  match x with
  | .activeToggleNotABoolean => ∃ c ∈ D, ∃ a ∈ toggles c, isBoolean a = false
  | .nestingDepthExceeded => ∃ chain, Path D d chain ∧ chain.length = fuel
  | .notLoadable => ∃ chain p, Path D d chain ∧ (d :: chain).getLast? = some p ∧
      ∃ e ∈ p.imports.entries, keeps e.2.active = true ∧
        (e.2.type ∈ chain.map (·.type) ++ visited ∨
          (left = [] ∧ ∃ below, Path D p below ∧ (p :: below).getLast? = D.getLast?))
  | .nameCollision => ∃ pre a mid b post, D = pre ++ a :: mid ++ b :: post ∧
      ∃ y ∈ keptIds a, y ∈ keptIds b
  | .reexportCycle => ∃ pre c r, D.tail = pre ++ c :: r ∧ ∃ e ∈ c.exports.entries,
      ∃ fuel' visited' cw left', walk fuel' visited' c r = (.ok cw, left') ∧
        ∃ nodes : List String, (∀ y ∈ cw.nodes.keys, y ∈ nodes) ∧
          Revisits nodes (followedExports c.prefix_ c.exports.entries cw.exports)
            (qualified c.prefix_ e.2)
  | .identityCollision => False
  | .unfollowed _ => True

private theorem path_mono {D D' : List Document} (hD : ∀ c ∈ D, c ∈ D') :
    ∀ {p : Document} {chain : List Document}, Path D p chain → Path D' p chain
  | _, _, .nil => .nil
  | _, _, .cons hl hc hr => .cons hl (hD _ hc) (path_mono hD hr)

private theorem loads_type {d c : Document} {name type : String}
    (h : loads d name type c = true) : c.type = type := by
  simp only [loads, Bool.and_eq_true, beq_iff_eq] at h
  exact h.1.2

private theorem getLast?_append_cons {α : Type} (L : List α) (c : α) (R : List α) :
    (L ++ c :: R).getLast? = (c :: R).getLast? := by
  rw [List.getLast?_append]
  cases h : (c :: R).getLast? with
  | none => simp at h
  | some _ => rfl

private theorem lastPath :
    ∀ {fuel : Nat} {visited : List String} {c : Document} {es : List (String × ModuleImport)}
      {inner : List Document}, ReadsFrom fuel visited c es inner →
      (∀ e ∈ es, e ∈ c.imports.entries) →
      ∃ below, Path (c :: inner) c below ∧ (c :: below).getLast? = (c :: inner).getLast? := by
  intro fuel visited c es inner h
  induction h with
  | nil => exact fun _ => ⟨[], .nil, rfl⟩
  | skip _ _ ih =>
    intro hes
    exact ih (fun e he => hes e (List.mem_cons_of_mem _ he))
  | @load fuel visited d name imp more c' inner' below hk _ hl _ _ _ ihc ihm =>
    intro hes
    have hmem : (name, imp) ∈ d.imports.entries := hes _ List.mem_cons_self
    cases below with
    | nil =>
      obtain ⟨b, hb, hlast⟩ := ihc (fun e he => he)
      refine ⟨c' :: b, .cons ⟨(name, imp), hmem, hk, hl⟩ (by simp) (path_mono ?_ hb), ?_⟩
      · intro x hx
        exact List.mem_cons_of_mem _ (List.mem_append_left _ hx)
      · rw [List.getLast?_cons_cons, hlast, List.append_nil, List.getLast?_cons_cons]
    | cons b0 bs =>
      obtain ⟨b, hb, hlast⟩ := ihm (fun e he => hes e (List.mem_cons_of_mem _ he))
      refine ⟨b, path_mono ?_ hb, ?_⟩
      · intro x hx
        rcases List.mem_cons.mp hx with rfl | hx
        · exact List.mem_cons_self
        · exact List.mem_cons_of_mem _ (List.mem_append_right _ hx)
      · rw [hlast, List.getLast?_cons_cons,
          show d :: (c' :: inner' ++ b0 :: bs) = (d :: c' :: inner') ++ b0 :: bs from rfl,
          getLast?_append_cons]

private theorem located_lift {x : Halt} {n : Nat} {visited : List String} {d c : Document}
    {name : String} {imp : ModuleImport} {pre rest left : List Document}
    (hmem : (name, imp) ∈ d.imports.entries) (hk : keeps imp.active = true)
    (hl : loads d name imp.type c = true)
    (h : Located x n (imp.type :: visited) c (c :: rest) left) :
    Located x (n + 1) visited d (d :: pre ++ c :: rest) left := by
  have hsub : ∀ y ∈ c :: rest, y ∈ d :: pre ++ c :: rest := fun y hy =>
    List.mem_cons_of_mem _ (List.mem_append_right _ hy)
  have hcmem : c ∈ d :: pre ++ c :: rest := hsub c List.mem_cons_self
  have hstep : ∃ e ∈ d.imports.entries, keeps e.2.active = true ∧ loads d e.1 e.2.type c = true :=
    ⟨(name, imp), hmem, hk, hl⟩
  cases x with
  | activeToggleNotABoolean =>
    obtain ⟨c', hc', a, ha, hb⟩ := h
    exact ⟨c', hsub c' hc', a, ha, hb⟩
  | nestingDepthExceeded =>
    obtain ⟨chain, hp, hlen⟩ := h
    exact ⟨c :: chain, .cons hstep hcmem (path_mono hsub hp), by simp [hlen]⟩
  | notLoadable =>
    obtain ⟨chain, p, hp, hlast, e, he, hke, hor⟩ := h
    refine ⟨c :: chain, p, .cons hstep hcmem (path_mono hsub hp), ?_, e, he, hke, ?_⟩
    · rw [List.getLast?_cons_cons]
      exact hlast
    · rcases hor with hin | ⟨hleft, below, hb, hbl⟩
      · left
        simp only [List.mem_append, List.mem_cons, List.map_cons] at hin ⊢
        rcases hin with hin | hin | hin
        · exact Or.inl (Or.inr hin)
        · exact Or.inl (Or.inl (by rw [hin, loads_type hl]))
        · exact Or.inr hin
      · refine Or.inr ⟨hleft, below, path_mono hsub hb, ?_⟩
        rw [hbl, show d :: pre ++ c :: rest = (d :: pre) ++ c :: rest from rfl,
          getLast?_append_cons]
  | nameCollision =>
    obtain ⟨pre', a, mid, b, post, hD, y, hya, hyb⟩ := h
    refine ⟨d :: pre ++ pre', a, mid, b, post, ?_, y, hya, hyb⟩
    rw [show d :: pre ++ c :: rest = (d :: pre) ++ c :: rest from rfl, hD]
    simp
  | reexportCycle =>
    obtain ⟨pre', c', r, hD, e, he, f', v', cw, l', hwk, nodes, hn, hr⟩ := h
    refine ⟨pre ++ c :: pre', c', r, ?_, e, he, f', v', cw, l', hwk, nodes, hn, hr⟩
    simp only [List.tail_cons] at hD ⊢
    rw [hD]
    simp
  | identityCollision => exact h.elim
  | unfollowed r => trivial

private theorem importsLoop_error {n : Nat} {visited : List String} {d : Document}
    (ihok : WalkReturns n)
    (iherr : ∀ {visited' : List String} {c : Document} {rest left : List Document} {x : Halt},
      walk n visited' c rest = (.error x, left) → Located x n visited' c (c :: rest) left) :
    ∀ {es : List (String × ModuleImport)} {pre : List Document} {w : Walked}
      {rest left : List Document} {x : Halt},
      (∀ e ∈ es, e ∈ d.imports.entries) → Inv (d :: pre) w →
      (∃ below, Path (d :: pre) d below ∧ (d :: below).getLast? = (d :: pre).getLast?) →
      importsLoop (walk n) visited d es w rest = (.error x, left) →
      Located x (n + 1) visited d (d :: pre ++ rest) left
  | [], pre, w, rest, left, x, _, _, _, h => by
    simp [importsLoop] at h
  | (name, imp) :: more, pre, w, rest, left, x, hes, hw, hlast, h => by
    have hmem : (name, imp) ∈ d.imports.entries := hes _ List.mem_cons_self
    have hmore : ∀ e ∈ more, e ∈ d.imports.entries := fun e he => hes e (List.mem_cons_of_mem _ he)
    simp only [importsLoop] at h
    cases he : evalActive imp.active with
    | error x' =>
      rw [he] at h
      simp only [Prod.mk.injEq, Except.error.injEq] at h
      obtain ⟨rfl, rfl⟩ := h
      obtain ⟨rfl, hb⟩ := evalActive_error he
      refine ⟨d, List.mem_cons_self, imp.active, ?_, hb⟩
      exact List.mem_append_right _ (List.mem_map.mpr ⟨(name, imp), hmem, rfl⟩)
    | ok b =>
      cases b with
      | false =>
        rw [he] at h
        exact importsLoop_error ihok iherr hmore hw hlast h
      | true =>
        rw [he] at h
        simp only at h
        have hk := evalActive_true he
        split at h
        · next hv =>
          simp only [Prod.mk.injEq, Except.error.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          exact ⟨[], d, .nil, rfl, (name, imp), hmem, hk, Or.inl (by simpa using hv)⟩
        · next hv =>
          split at h
          · simp only [Prod.mk.injEq, Except.error.injEq] at h
            obtain ⟨rfl, rfl⟩ := h
            obtain ⟨below, hb, hbl⟩ := hlast
            refine ⟨[], d, .nil, rfl, (name, imp), hmem, hk, Or.inr ⟨rfl, below, ?_, ?_⟩⟩
            · exact path_mono (fun y hy => by simpa using hy) hb
            · rw [hbl]
              simp
          · next c rest' =>
            split at h
            · next hl =>
              split at h
              · next x' left' hsub =>
                simp only [Prod.mk.injEq, Except.error.injEq] at h
                obtain ⟨rfl, rfl⟩ := h
                exact located_lift hmem hk hl (iherr hsub)
              · next cw left' hsub =>
                obtain ⟨inner, hr, hb, hreads, hinv⟩ := ihok hsub
                have hw' := hw.withModules (w.modules.set (qualified d.prefix_ name) d.sourceFile)
                split at h
                · next x' hm =>
                  simp only [Prod.mk.injEq, Except.error.injEq] at h
                  obtain ⟨rfl, rfl⟩ := h
                  rcases mergeChild_error hm with ⟨rfl, k, hkc, hkw⟩ | ⟨rfl, e, hee, nodes, hn, x'', hres⟩
                  · obtain ⟨a, ha, hka⟩ := hw'.keys.mp hkw
                    obtain ⟨b', hb', hkb⟩ := hinv.keys.mp hkc
                    obtain ⟨p1, p2, p3, hsplit⟩ := split_of_mem_append (L₃ := left') ha hb'
                    refine ⟨p1, a, p2, b', p3, ?_, k, hka, hkb⟩
                    rw [← hsplit, hr]
                    simp
                  · exact ⟨pre, c, rest', by simp, e, hee, n, imp.type :: visited, cw, left', hsub,
                      nodes, hn, (resolveExportTarget_error_iff _).mp ⟨x'', hres⟩⟩
                · next w'' hm =>
                  have hinv' := mergeChild_ok (List.cons_ne_nil _ _) hw' hinv hm
                  have hlast' : ∃ below, Path (d :: pre ++ c :: inner) d below ∧
                      (d :: below).getLast? = (d :: pre ++ c :: inner).getLast? := by
                    obtain ⟨bc, hbc, hbcl⟩ := lastPath hreads (fun e he => he)
                    refine ⟨c :: bc, .cons ⟨(name, imp), hmem, hk, hl⟩ (by simp)
                      (path_mono (fun y hy => ?_) hbc), ?_⟩
                    · exact List.mem_cons_of_mem _ (List.mem_append_right _ hy)
                    · rw [List.getLast?_cons_cons, hbcl,
                        show d :: pre ++ c :: inner = (d :: pre) ++ c :: inner from rfl,
                        getLast?_append_cons]
                  have := importsLoop_error ihok iherr hmore (pre := pre ++ c :: inner)
                    (by simpa using hinv') (by simpa using hlast') h
                  rw [hr]
                  simpa [List.append_assoc] using this
            · simp only [Prod.mk.injEq, Except.error.injEq] at h
              obtain ⟨rfl, rfl⟩ := h
              trivial

private theorem walk_error : ∀ (n : Nat) {visited : List String} {d : Document}
    {rest left : List Document} {x : Halt},
    walk n visited d rest = (.error x, left) → Located x n visited d (d :: rest) left
  | 0, visited, d, rest, left, x, h => by
    simp only [walk, Prod.mk.injEq, Except.error.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    exact ⟨[], .nil, rfl⟩
  | n + 1, visited, d, rest, left, x, h => by
    simp only [walk] at h
    split at h
    · next x' hv =>
      simp only [Prod.mk.injEq, Except.error.injEq] at h
      obtain ⟨rfl, rfl⟩ := h
      obtain ⟨rfl, i, hi, hb⟩ := visitAll_error hv
      exact ⟨d, List.mem_cons_self, i.decl.active,
        List.mem_append_left _ (List.mem_map.mpr ⟨i, hi, rfl⟩), hb⟩
    · next w0 hv =>
      have := importsLoop_error (walk_ok n) (walk_error n) (pre := []) (fun e he => he)
        (by simpa using inv_single hv) ⟨[], .nil, rfl⟩ h
      simpa using this

private theorem compose_error {docs : List Document} {x : Halt} (h : compose docs = .error x)
    (hx : ∀ r, x ≠ .unfollowed r) :
    ∃ root rest, docs = root :: rest ∧ Located x (maxModuleDepth + 1) [] root (root :: rest) [] := by
  match docs, h with
  | [], h =>
    simp only [compose, Except.error.injEq] at h
    exact absurd h.symm (hx _)
  | root :: rest, h =>
    simp only [compose] at h
    by_cases hroot : root.prefix_ = "" ∧ root.type = "" ∧ root.importedBy = ""
    · rw [ite_eq_left_of_eq_true _ _ (eq_true hroot)] at h
      cases hwk : walk (maxModuleDepth + 1) [] root rest with
      | mk r left =>
        rw [hwk] at h
        cases r with
        | ok w =>
          cases left with
          | nil => cases h
          | cons _ _ =>
            simp only [Except.error.injEq] at h
            exact absurd h.symm (hx _)
        | error y =>
          cases left with
          | cons _ _ =>
            cases y <;> simp only [Except.error.injEq] at h <;> exact absurd h.symm (hx _)
          | nil =>
            cases y
            case unfollowed r =>
              simp only [Except.error.injEq] at h
              exact absurd h.symm (hx _)
            all_goals
              simp only [Except.error.injEq] at h
              subst h
              exact ⟨root, rest, rfl, walk_error _ hwk⟩
    · rw [ite_eq_right_of_eq_false _ _ (eq_false hroot)] at h
      simp only [Except.error.injEq] at h
      exact absurd h.symm (hx _)

private theorem verdict_error {docs : List Document} {x : Halt} (h : verdict docs = some x)
    (hx : x ≠ .identityCollision) : compose docs = .error x := by
  unfold verdict at h
  split at h
  · next x' hc =>
    simp only [Option.some.injEq] at h
    rw [hc, h]
  · split at h
    · cases h
    · simp only [Option.some.injEq] at h
      exact absurd h.symm hx
/-! ## The theorems -/

private theorem flattened_ids (w : Walked) :
    w.flattened.nodes.map (·.id) = w.nodes.entries.map Prod.fst := by
  simp [Walked.flattened]


/-- Where the verdict is clean, the documents follow the walk, and the composition's nodes are
exactly the component declarations of those documents whose own toggle keeps them, each once and
each with its identity: the qualified identity, the Component type, the subsystem path, whether that
subsystem is synthesized, the prefix of the module contributing it and its file. Every document but
the root Aggregate's is a module an import loads whose toggle keeps it, and every such import of a
document read has its module read, so a component is a node exactly where its own toggle and the
toggle of every import enclosing it keep it. -/
theorem nodes_exactly_active_authored {docs : List Document} (h : verdict docs = none) :
    Follows docs ∧ ∃ F, flatten docs = .ok F ∧ (F.nodes.map (·.id)).Nodup ∧
      ∀ n, n ∈ F.nodes ↔ ∃ d ∈ docs, ∃ i ∈ instances d, keeps i.decl.active = true ∧
        n = flatNode d i := by
  obtain ⟨w, hc, hd⟩ := verdict_none h
  obtain ⟨hf, hw⟩ := compose_ok hc
  have hn := nodes_of_once hw ((declaredOnce_iff hw).mp hd)
  refine ⟨hf, w.flattened, flatten_of_compose hc, ?_, fun n => ?_⟩
  · rw [flattened_ids]
    exact w.nodes.distinct
  · rw [hn, List.mem_flatMap]
    constructor
    · rintro ⟨d, hd, hnd⟩
      obtain ⟨i, hi, rfl⟩ := List.mem_map.mp hnd
      obtain ⟨hi, hk⟩ := List.mem_filter.mp hi
      exact ⟨d, hd, i, hi, hk, rfl⟩
    · rintro ⟨d, hd, i, hi, hk, rfl⟩
      exact ⟨d, hd, List.mem_map.mpr ⟨i, List.mem_filter.mpr ⟨hi, hk⟩, rfl⟩⟩

/-- The pruned identities are exactly those of the component declarations a false toggle removed,
in the documents the build read, each once. The documents follow the walk, so a module whose
import's toggle is false has no document: nothing it declares is pruned, or a node. -/
theorem pruned_exactly_inactive {docs : List Document} {F : Flattened} (h : flatten docs = .ok F) :
    Follows docs ∧ F.pruned.Nodup ∧
      ∀ x, x ∈ F.pruned ↔ ∃ d ∈ docs, ∃ i ∈ instances d, i.decl.active = .written false ∧
        x = qualified d.prefix_ i.name := by
  obtain ⟨w, hc, rfl⟩ := flatten_ok h
  obtain ⟨hf, hw⟩ := compose_ok hc
  exact ⟨hf, w.pruned.distinct, hw.pruned⟩

/-- Where the verdict is clean, the nodes come in walk order: the documents in the order the build
read them, which is the walk's (`Follows`: each module's document right after the import that loads
it, before the next import's), and within each document its subsystem tree depth first, in the
order written. -/
theorem author_order {docs : List Document} (h : verdict docs = none) :
    Follows docs ∧ ∃ F, flatten docs = .ok F ∧
      F.nodes = docs.flatMap (fun d => (kept d).map (flatNode d)) := by
  obtain ⟨w, hc, hd⟩ := verdict_none h
  obtain ⟨hf, hw⟩ := compose_ok hc
  exact ⟨hf, w.flattened, flatten_of_compose hc, nodes_of_once hw ((declaredOnce_iff hw).mp hd)⟩

/-- No two nodes of a composition flattening returns share an identity. Where two declarations take
one, the composition keeps the later at the place of the first, and the verdict names
`subsystem-component-identity-collision` (E0294). -/
theorem ids_distinct {docs : List Document} {F : Flattened} (h : flatten docs = .ok F) :
    (F.nodes.map (·.id)).Nodup := by
  obtain ⟨w, _, rfl⟩ := flatten_ok h
  rw [flattened_ids]
  exact w.nodes.distinct

/-- Where the verdict is clean, the connections derived from the composition list each component
once, so the theorems of `Emission` hold of them. -/
theorem components_once {docs : List Document} (h : verdict docs = none) :
    ∃ w, compose docs = .ok w ∧ ∀ recorded, Emission.ComponentsOnce (connectionsOf w recorded) := by
  obtain ⟨w, hc, _⟩ := verdict_none h
  refine ⟨w, hc, fun recorded => ⟨?_⟩⟩
  have hids : (connectionsOf w recorded).nodes.map (·.id) = w.nodes.entries.map Prod.fst := by
    simp [connectionsOf]
  rw [hids]
  exact w.nodes.distinct

/-- The export table of a composition flattening returns holds, for every module of the
composition, each alias its document exports, behind the module's prefix; the root Aggregate's own
exports are not resolved by flattening. Each value is the end of following the alias's reference,
behind the module's prefix, with nodes the composition holds, through the module's own export list
with aliases the composition publishes for the modules below it written over it
(`followedExports`): a node; a name that is neither a node nor an alias of that table, which the
edge pass leaves standing for the rules over the graph; or an alias naming itself, an export
publishing a component under its own name, which ends there whether the component is kept or a
false toggle removed it. So an alias naming another alias of the same list holds what that alias
leads to, as a module re-exporting it finds. Following that comes back to a name it passed halts
with `reexport-cycle` (E0070), and that is the only halt it raises. -/
theorem exports_resolved :
    (∀ {docs : List Document} {F : Flattened} {k v : String}, flatten docs = .ok F →
      F.exports.get? k = some v →
      ∃ d ∈ docs.tail, ∃ e ∈ d.exports.entries, k = qualified d.prefix_ e.1 ∧
        ∃ (nodes : List String) (below : OMap String), (∀ x ∈ nodes, x ∈ F.nodes.map (·.id)) ∧
          (∀ a ∈ below.keys, a ∈ F.exports.keys) ∧
          resolveExportTarget nodes (followedExports d.prefix_ d.exports.entries below)
            (qualified d.prefix_ e.2) = .ok v) ∧
    (∀ {docs : List Document} {F : Flattened}, flatten docs = .ok F →
      ∀ d ∈ docs.tail, ∀ e ∈ d.exports.entries, qualified d.prefix_ e.1 ∈ F.exports.keys) ∧
    (∀ {nodes : List String} {table : OMap String} {c v : String},
      resolveExportTarget nodes table c = .ok v →
      (∃ steps, follow nodes table steps c = some v) ∧
      (v ∈ nodes ∨ (v ∉ nodes ∧ (table.get? v = none ∨ table.get? v = some v)))) ∧
    (∀ (nodes : List String) (table : OMap String) (c : String),
      (∃ h, resolveExportTarget nodes table c = .error h) ↔ Revisits nodes table c) ∧
    (∀ {nodes : List String} {table : OMap String} {c : String} {h : Halt},
      resolveExportTarget nodes table c = .error h → h = .reexportCycle) := by
  refine ⟨fun {docs F k v} h hk => ?_, fun {docs F} h => ?_,
    fun h => ⟨(resolveExportTarget_ok h).1, exportStep_none_iff.mp (resolveExportTarget_ok h).2⟩,
    fun _ _ c => resolveExportTarget_error_iff c, fun h => followExport_error_cycle h⟩
  · obtain ⟨w, hc, rfl⟩ := flatten_ok h
    obtain ⟨_, hw⟩ := compose_ok hc
    obtain ⟨d, hd, e, he, rfl, nodes, below, hn, ht, hr⟩ := hw.exports k v hk
    refine ⟨d, hd, e, he, rfl, nodes, below, fun x hx => ?_, ht, hr⟩
    rw [flattened_ids]
    exact hn x hx
  · obtain ⟨w, hc, rfl⟩ := flatten_ok h
    obtain ⟨_, hw⟩ := compose_ok hc
    exact hw.exportKeys

/-! ### What a module publishes lies inside it -/

/-- Whether no name a document exports a component under holds a dot. -/
def PlainAliases (d : Document) : Prop := ∀ e ∈ d.exports.entries, '.' ∉ e.1.toList

section Inside

open Emission (inside inside_iff inside_root inside_trans inside_of_join)

/-- Whether the module of prefix `q` is the one of prefix `p` or lies inside it. -/
private def Within (p q : String) : Prop := p = q ∨ inside p q = true

private theorem Within.inside {p q n : String} (h : Within p q) (hn : inside q n = true) :
    inside p n = true := by
  rcases h with rfl | h
  · exact hn
  · exact inside_trans h hn

private theorem Within.trans {p q r : String} (h : Within p q) (h' : Within q r) : Within p r := by
  rcases h' with rfl | h'
  · exact h
  · exact Or.inr (h.inside h')

private theorem inside_qualified (p n : String) : inside p (qualified p n) = true :=
  inside_iff.mpr ⟨n, rfl⟩

/-- An alias of a module of prefix `p`, or of one inside it, behind that module's prefix `q`. -/
private def AliasOf (p q a : String) : Prop :=
  Within p q ∧ ∃ x, '.' ∉ x.toList ∧ a = qualified q x

private theorem AliasOf.lift {p p' q a : String} (hp : Within p p') (h : AliasOf p' q a) :
    AliasOf p q a := ⟨hp.trans h.1, h.2⟩

/-- A module other than the root's that an alias lies inside is the one publishing it, or holds
it. -/
private theorem AliasOf.within {p q a m : String} (h : AliasOf p q a) (hm : m ≠ "")
    (ha : inside m a = true) : Within m q := by
  obtain ⟨_, x, hx, rfl⟩ := h
  unfold qualified at ha
  split at ha
  · next hq =>
    obtain ⟨r, hr⟩ := inside_iff.mp ha
    refine absurd ?_ hx
    rw [hr]
    simp [qualified, hm]
  · exact inside_of_join hm hx ha

/-- What the walk of the module of prefix `p` has built keeps each alias's value, and the module that
wrote it, inside the module publishing the alias. -/
private structure Kept (p : String) (w : Walked) : Prop where
  value : ∀ a v, w.exports.get? a = some v → ∃ q, AliasOf p q a ∧ inside q v = true
  writer : ∀ a m, w.exportWriters.get? a = some m → ∃ q, AliasOf p q a ∧ Within q m
  keys : ∀ a ∈ w.exports.keys, a ∈ w.exportWriters.keys

private theorem followExport_inside {nodes : List String} {table : OMap String} {p : String}
    (ht : ∀ a v, table.get? a = some v → inside p v = true) :
    ∀ {fuel : Nat} {visited : List String} {cur v : String}, inside p cur = true →
      followExport nodes table visited cur fuel = .ok v → inside p v = true
  | 0, _, _, _, _, h => by simp [followExport] at h
  | fuel + 1, visited, cur, v, hc, h => by
    simp only [followExport] at h
    split at h
    · simp only [Except.ok.injEq] at h
      exact h ▸ hc
    · next n hs =>
      split at h
      · cases h
      · exact followExport_inside ht (ht _ _ (exportStep_some hs)) h

private theorem exportWriter_within {nodes : List String} {table below : OMap String} {p : String}
    (hb : ∀ a m, below.get? a = some m → Within p m) :
    ∀ (fuel : Nat) (cur : String), Within p (exportWriter nodes table below p cur fuel)
  | 0, _ => Or.inl rfl
  | fuel + 1, cur => by
    unfold exportWriter
    split
    · exact Or.inl rfl
    · split
      · next m hm => exact hb cur m hm
      · split
        · exact Or.inl rfl
        · exact exportWriter_within hb fuel _

private theorem mergeChild_kept {p : String} {w cw w' : Walked} {c : Document}
    (hp : Within p c.prefix_) (hc : PlainAliases c) (hw : Kept p w) (hcw : Kept c.prefix_ cw)
    (h : mergeChild w cw c = .ok w') : Kept p w' := by
  unfold mergeChild at h
  split at h
  · cases h
  · next nodes _ =>
    split at h
    · cases h
    · next exports hex =>
      simp only [Except.ok.injEq] at h
      subst h
      obtain ⟨hexg, hexk⟩ := resolveExports_ok hex
      have hown : ∀ e ∈ c.exports.entries, AliasOf p c.prefix_ (qualified c.prefix_ e.1) :=
        fun e he => ⟨hp, e.1, hc e he, rfl⟩
      have htable : ∀ a v, (followedExports c.prefix_ c.exports.entries cw.exports).get? a =
          some v → inside c.prefix_ v = true := by
        intro a v ha
        rcases get?_copyInto ha with ha | ha
        · obtain ⟨q, hq, hv⟩ := hcw.value a v (OMap.get?_eq_some_iff.mpr ha)
          exact hq.1.inside hv
        · rcases get?_copyInto ha with ha | ha
          · obtain ⟨e, _, he⟩ := List.mem_map.mp ha
            cases he
            exact inside_qualified _ _
          · simp at ha
      have hwriters : ∀ a m, cw.exportWriters.get? a = some m → Within c.prefix_ m := by
        intro a m ha
        obtain ⟨q, hq, hm⟩ := hcw.writer a m ha
        exact hq.1.trans hm
      refine ⟨fun a v ha => ?_, fun a m ha => ?_, fun a ha => ?_⟩
      · rcases get?_copyInto ha with ha | ha
        · obtain ⟨q, hq, hv⟩ := hcw.value a v (OMap.get?_eq_some_iff.mpr ha)
          exact ⟨q, hq.lift hp, hv⟩
        · rcases hexg a v ha with ha | ⟨e, he, rfl, hr⟩
          · exact hw.value a v ha
          · exact ⟨c.prefix_, hown e he, followExport_inside htable (inside_qualified _ _) hr⟩
      · rcases get?_copyInto ha with ha | ha
        · obtain ⟨q, hq, hm⟩ := hcw.writer a m (OMap.get?_eq_some_iff.mpr ha)
          exact ⟨q, hq.lift hp, hm⟩
        · rcases get?_copyInto ha with ha | ha
          · obtain ⟨e, he, heq⟩ := List.mem_map.mp ha
            cases heq
            exact ⟨c.prefix_, hown e he, exportWriter_within hwriters _ _⟩
          · exact hw.writer a m ha
      · change a ∈ (copyInto exports cw.exports.entries).keys at ha
        change a ∈ (copyInto (copyInto w.exportWriters (exportWritersOf _ _ _ _ _))
          cw.exportWriters.entries).keys
        rw [mem_keys_copyInto] at ha ⊢
        rw [mem_keys_copyInto]
        rcases ha with ha | ha
        · rcases (hexk a).mp ha with ha | ⟨e, he, rfl⟩
          · exact Or.inl (Or.inl (hw.keys a ha))
          · refine Or.inl (Or.inr ?_)
            simp only [exportWritersOf, List.map_map]
            exact List.mem_map.mpr ⟨e, he, rfl⟩
        · exact Or.inr (hcw.keys a ha)

private theorem visitAll_writers {d : Document} :
    ∀ {is : List Instance} {w w' : Walked}, visitAll d is w = .ok w' →
      w'.exportWriters = w.exportWriters
  | [], w, w', h => by
    simp only [visitAll, Except.ok.injEq] at h
    rw [h]
  | i :: is, w, w', h => by
    simp only [visitAll] at h
    split at h
    · cases h
    · next w1 hv =>
      rw [visitAll_writers h]
      unfold visit at hv
      split at hv <;> cases hv <;> rfl

/-- What a walk at `fuel` that returns keeps inside the module it walks. -/
private def WalkKept (fuel : Nat) : Prop :=
  ∀ {visited : List String} {d : Document} {rest left : List Document} {w : Walked},
    (∀ c ∈ rest, PlainAliases c) → walk fuel visited d rest = (.ok w, left) → Kept d.prefix_ w

private theorem importsLoop_kept {n : Nat} {visited : List String} {d : Document}
    (ih : WalkKept n) :
    ∀ {es : List (String × ModuleImport)} {w w' : Walked} {rest left : List Document},
      (∀ c ∈ rest, PlainAliases c) → Kept d.prefix_ w →
      importsLoop (walk n) visited d es w rest = (.ok w', left) → Kept d.prefix_ w'
  | [], w, w', rest, left, _, hw, h => by
    simp only [importsLoop, Prod.mk.injEq, Except.ok.injEq] at h
    exact h.1 ▸ hw
  | (name, imp) :: more, w, w', rest, left, hr, hw, h => by
    simp only [importsLoop] at h
    cases he : evalActive imp.active with
    | error x =>
      rw [he] at h
      cases h
    | ok b =>
      cases b with
      | false =>
        rw [he] at h
        exact importsLoop_kept ih hr hw h
      | true =>
        rw [he] at h
        simp only at h
        split at h
        · cases h
        · split at h
          · cases h
          · next c rest' =>
            split at h
            · next hl =>
              split at h
              · cases h
              · next cw left' hsub =>
                split at h
                · cases h
                · next w'' hm =>
                  have hr' : ∀ k ∈ rest', PlainAliases k :=
                    fun k hk => hr k (List.mem_cons_of_mem _ hk)
                  obtain ⟨ds, hds, _⟩ := walk_ok n hsub
                  have hpre : Within d.prefix_ c.prefix_ := by
                    unfold loads at hl
                    simp only [Bool.and_eq_true, beq_iff_eq] at hl
                    rw [hl.1.1]
                    exact Or.inr (inside_qualified _ _)
                  have hw' : Kept d.prefix_ { w with
                      modules := w.modules.set (qualified d.prefix_ name) d.sourceFile } :=
                    ⟨hw.value, hw.writer, hw.keys⟩
                  refine importsLoop_kept ih (fun k hk => hr' k ?_)
                    (mergeChild_kept hpre (hr c List.mem_cons_self) hw' (ih hr' hsub) hm) h
                  rw [hds]
                  exact List.mem_append_right _ hk
            · cases h

private theorem walk_kept : ∀ (n : Nat), WalkKept n
  | 0, _, _, _, _, _, _, h => by simp [walk] at h
  | n + 1, visited, d, rest, left, w, hr, h => by
    simp only [walk] at h
    split at h
    · cases h
    · next w0 hv =>
      obtain ⟨_, _, _, _, hexp⟩ := visitAll_ok hv
      have hwr := visitAll_writers hv
      refine importsLoop_kept (walk_kept n) hr ⟨?_, ?_, ?_⟩ h
      · intro a v ha
        rw [hexp] at ha
        simp [Walked.empty] at ha
      · intro a v ha
        rw [hwr] at ha
        simp [Walked.empty] at ha
      · intro a ha
        rw [hexp] at ha
        exact absurd ha (by simp [Walked.empty])

private theorem compose_walk {docs : List Document} {w : Walked} (h : compose docs = .ok w) :
    ∃ root rest, docs = root :: rest ∧
      walk (maxModuleDepth + 1) [] root rest = (.ok w, []) := by
  match docs, h with
  | [], h => simp [compose] at h
  | root :: rest, h =>
    simp only [compose] at h
    split at h
    · cases hwk : walk (maxModuleDepth + 1) [] root rest with
      | mk r left =>
        rw [hwk] at h
        cases r with
        | error y => cases left <;> cases y <;> simp at h
        | ok w' =>
          cases left with
          | cons _ _ => simp at h
          | nil =>
            simp only [Except.ok.injEq] at h
            exact ⟨root, rest, rfl, by rw [hwk, h]⟩
    · cases h

/-- Where no name a module exports a component under holds a dot, what a module publishes lies inside
it: every module an alias lies inside holds the name the alias publishes, and is the module that
wrote that name or holds it. The connections derived from the composition therefore satisfy what
`Emission.edges_inside` asks, and a connection written in a module's document stays inside the
module. -/
theorem exports_inside {docs : List Document} {w : Walked} (h : compose docs = .ok w)
    (hp : ∀ d ∈ docs.tail, PlainAliases d) (recorded : Connections) :
    Emission.ExportsInside (connectionsOf w recorded) := by
  obtain ⟨root, rest, rfl, hwk⟩ := compose_walk h
  have hk : Kept root.prefix_ w := walk_kept _ hp hwk
  refine ⟨fun a v ha m hm => ?_, fun a ha m hm => ?_⟩
  · by_cases hm0 : m = ""
    · rw [hm0]
      exact inside_root v
    · obtain ⟨q, hq, hv⟩ := hk.value a v ha
      exact (hq.within hm0 hm).inside hv
  · by_cases hm0 : m = ""
    · rw [hm0]
      exact Or.inr (inside_root _)
    · change (w.exports.get? a).isSome = true at ha
      have hmem := hk.keys a (OMap.mem_keys_iff_isSome.mpr ha)
      obtain ⟨u, hu⟩ := Option.isSome_iff_exists.mp (OMap.mem_keys_iff_isSome.mp hmem)
      obtain ⟨q, hq, hv⟩ := hk.writer a u hu
      change Within m ((w.exportWriters.get? a).getD "")
      rw [hu]
      exact (hq.within hm0 hm).trans hv

end Inside

/-- A node's scope entries are the attachments the subsystems on its path declare, in the document
that declares it, outer to inner and each subsystem's in the order written; the node takes its name
from a component the innermost one declares, and its subsystem path from theirs. -/
theorem scope_features {docs : List Document} {F : Flattened} (h : flatten docs = .ok F) :
    ∀ n ∈ F.nodes, ∃ d ∈ docs, ∃ (outer : List (String × Subsystem)) (sname : String)
      (sub : Subsystem) (cname : String) (decl : ComponentDecl),
      Along d.subsystems (outer ++ [(sname, sub)]) ∧ (cname, decl) ∈ sub.components.entries ∧
      n.id = qualified d.prefix_ cname ∧ n.type = decl.type ∧
      n.subsystemPath = (outer ++ [(sname, sub)]).foldl (fun p e => subsystemPath p e.1) "" ∧
      n.synthesizedSubsystem = sub.synthesized ∧
      n.scope = (outer ++ [(sname, sub)]).flatMap (fun e => scopeEntries e.2) ∧
      n.source = d.prefix_ ∧ n.sourceFile = d.sourceFile := by
  obtain ⟨w, hc, rfl⟩ := flatten_ok h
  obtain ⟨_, hw⟩ := compose_ok hc
  intro n hn
  obtain ⟨e, he, rfl⟩ := List.mem_map.mp hn
  rw [hw.nodes, List.mem_flatMap] at he
  obtain ⟨d, hd, he⟩ := he
  obtain ⟨i, hi, rfl⟩ := mem_localNodes he
  have hi' : i ∈ instances d := (List.mem_filter.mp hi).1
  obtain ⟨outer, sname, s, hal, hcomp, hp, hs, hsc⟩ := treeInstances_mem "" [] d.subsystems hi'
  exact ⟨d, hd, outer, sname, s, i.name, i.decl, hal, hcomp, rfl, rfl, hp, hs,
    by simpa [flatNode] using hsc, rfl, rfl⟩

/-- What the verdict says of the documents. It is clean exactly where flattening returns and every
document keeps each identity once; it names `subsystem-component-identity-collision` (E0294)
exactly where flattening returns and a document keeps one identity twice, the rule being asked only
once flattening has returned. Where flattening returns, the documents follow a walk that halts
nowhere, and no two documents keep one identity. Each halt flattening raises holds of the documents
read: `active-toggle-not-a-boolean` (E0067), a toggle that is not a boolean;
`sub-aggregate-nesting-depth-exceeded` (E0068), a module more than `maxModuleDepth` levels below
the root; `sub-aggregate-not-loadable` (E0072), an import whose toggle keeps it that repeats a type
of its branch, or whose module the record holds no document for, the record ending inside the
importing document's composition; `sub-aggregate-name-collision` (E0073), two documents keeping one
identity; `reexport-cycle` (E0070), a module's export whose following through the module's own
export list and the aliases of the modules below it revisits a name. The walk meets the halts in the build's order: a document's
components before its imports, each import's module before the next import. -/
theorem verdict_exact (docs : List Document) :
    (verdict docs = none ↔ ∃ F, flatten docs = .ok F ∧ ∀ d ∈ docs, (keptIds d).Nodup) ∧
    (verdict docs = some .identityCollision ↔
      ∃ F, flatten docs = .ok F ∧ ∃ d ∈ docs, ¬ (keptIds d).Nodup) ∧
    (∀ F, flatten docs = .ok F → Follows docs ∧ CrossDistinct docs) ∧
    (verdict docs = some .activeToggleNotABoolean →
      ∃ d ∈ docs, ∃ a ∈ toggles d, isBoolean a = false) ∧
    (verdict docs = some .nestingDepthExceeded →
      ∃ root chain, docs.head? = some root ∧ Path docs root chain ∧
        chain.length = maxModuleDepth + 1) ∧
    (verdict docs = some .notLoadable →
      ∃ root chain p, docs.head? = some root ∧ Path docs root chain ∧
        (root :: chain).getLast? = some p ∧
        ∃ e ∈ p.imports.entries, keeps e.2.active = true ∧
          (e.2.type ∈ chain.map (·.type) ∨
            ∃ below, Path docs p below ∧ (p :: below).getLast? = docs.getLast?)) ∧
    (verdict docs = some .nameCollision →
      ∃ pre a mid b post, docs = pre ++ a :: mid ++ b :: post ∧
        ∃ x ∈ keptIds a, x ∈ keptIds b) ∧
    (verdict docs = some .reexportCycle →
      ∃ pre d rest, docs = pre ++ d :: rest ∧ pre ≠ [] ∧ ∃ e ∈ d.exports.entries,
        ∃ fuel visited cw left, walk fuel visited d rest = (.ok cw, left) ∧
          ∃ nodes : List String, (∀ x ∈ cw.nodes.keys, x ∈ nodes) ∧
            Revisits nodes (followedExports d.prefix_ d.exports.entries cw.exports)
              (qualified d.prefix_ e.2)) := by
  have located : ∀ {x : Halt}, verdict docs = some x → x ≠ .identityCollision →
      (∀ r, x ≠ .unfollowed r) →
      ∃ root rest, docs = root :: rest ∧
        Located x (maxModuleDepth + 1) [] root (root :: rest) [] :=
    fun hv hx hu => compose_error (verdict_error hv hx) hu
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_⟩
  · constructor
    · intro h
      obtain ⟨w, hc, hd⟩ := verdict_none h
      obtain ⟨_, hw⟩ := compose_ok hc
      exact ⟨w.flattened, flatten_of_compose hc, (declaredOnce_iff hw).mp hd⟩
    · rintro ⟨F, hF, hd⟩
      obtain ⟨w, hc, rfl⟩ := flatten_ok hF
      obtain ⟨_, hw⟩ := compose_ok hc
      unfold verdict
      rw [hc]
      simp [(declaredOnce_iff hw).mpr hd]
  · constructor
    · intro h
      unfold verdict at h
      split at h
      · next x hc =>
        simp only [Option.some.injEq] at h
        subst h
        obtain ⟨root, rest, _, hl⟩ := compose_error hc (fun r e => by cases e)
        exact (hl : False).elim
      · next w hc =>
        split at h
        · cases h
        · next hd =>
          obtain ⟨_, hw⟩ := compose_ok hc
          refine ⟨w.flattened, flatten_of_compose hc, ?_⟩
          have hnot : ¬ ∀ d ∈ docs, (keptIds d).Nodup := fun hall =>
            hd ((declaredOnce_iff hw).mpr hall)
          exact Classical.byContradiction (fun hne => hnot (fun d hd' =>
            Classical.byContradiction (fun hn => hne ⟨d, hd', hn⟩)))
    · rintro ⟨F, hF, d, hd, hn⟩
      obtain ⟨w, hc, rfl⟩ := flatten_ok hF
      obtain ⟨_, hw⟩ := compose_ok hc
      unfold verdict
      rw [hc]
      have : declaredOnce w = false := by
        cases hdo : declaredOnce w with
        | false => rfl
        | true => exact absurd ((declaredOnce_iff hw).mp hdo d hd) hn
      simp [this]
  · intro F hF
    obtain ⟨w, hc, rfl⟩ := flatten_ok hF
    obtain ⟨hf, hw⟩ := compose_ok hc
    exact ⟨hf, cross_distinct hw⟩
  · intro hv
    obtain ⟨root, rest, rfl, hl⟩ := located hv (by intro e; cases e) (fun r e => by cases e)
    exact hl
  · intro hv
    obtain ⟨root, rest, rfl, chain, hp, hlen⟩ :=
      located hv (by intro e; cases e) (fun r e => by cases e)
    exact ⟨root, chain, rfl, hp, hlen⟩
  · intro hv
    obtain ⟨root, rest, rfl, chain, p, hp, hlast, e, he, hk, hor⟩ :=
      located hv (by intro e; cases e) (fun r e => by cases e)
    refine ⟨root, chain, p, rfl, hp, hlast, e, he, hk, ?_⟩
    rcases hor with hin | ⟨_, below, hb, hbl⟩
    · left
      simpa using hin
    · exact Or.inr ⟨below, hb, hbl⟩
  · intro hv
    obtain ⟨root, rest, rfl, hl⟩ := located hv (by intro e; cases e) (fun r e => by cases e)
    exact hl
  · intro hv
    obtain ⟨root, rest, rfl, pre, d, r, hD, e, he, f, v, cw, l, hwk, nodes, hn, hr⟩ :=
      located hv (by intro e; cases e) (fun r e => by cases e)
    simp only [List.tail_cons] at hD
    exact ⟨root :: pre, d, r, by rw [hD]; rfl, List.cons_ne_nil _ _, e, he, f, v, cw, l, hwk, nodes,
      hn, hr⟩

private theorem get?_mergeAttachments :
    ∀ {m : OMap (List FU)} {l : List (String × List FU)}, (l.map Prod.fst).Nodup → ∀ k,
      (mergeAttachments m l).get? k =
        match OMap.lookup k l with
        | some v => some ((m.get? k).getD [] ++ v)
        | none => m.get? k
  | m, [], _, k => by simp [mergeAttachments, OMap.lookup]
  | m, (a, v) :: l, hd, k => by
    rw [List.map_cons, List.nodup_cons] at hd
    show (mergeAttachments (m.set a ((m.get? a).getD [] ++ v)) l).get? k = _
    rw [get?_mergeAttachments hd.2 k]
    simp only [OMap.lookup]
    by_cases hak : a = k
    · subst hak
      have hnone : OMap.lookup a l = none := by
        cases hl : OMap.lookup a l with
        | none => rfl
        | some _ =>
          have := (OMap.mem_keys_iff_isSome (m := ⟨l, hd.2⟩)).mpr (by
            show (OMap.lookup a l).isSome
            rw [hl]; rfl)
          exact absurd this hd.1
      simp [hnone]
    · have hka : ¬ k = a := fun e => hak e.symm
      simp [hak, OMap.get?_set, hka]

/-- A module's attachment table merges into the composition's to the same table, read by identity,
whatever order the module's identities are enumerated in, the compiler enumerating them as a map's
keys. -/
theorem enumeration_independent (m : OMap (List FU)) {l l' : List (String × List FU)}
    (hp : l.Perm l') (hd : (l.map Prod.fst).Nodup) (k : String) :
    (mergeAttachments m l).get? k = (mergeAttachments m l').get? k := by
  have hd' : (l'.map Prod.fst).Nodup := ((hp.map Prod.fst).nodup_iff).mp hd
  rw [get?_mergeAttachments hd, get?_mergeAttachments hd', OMap.lookup_perm hp hd]

end Flatten
