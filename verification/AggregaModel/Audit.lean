-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import Lean
import AggregaModel

/-!
# The proof audit

`Audit.theorems` lists every theorem the model states, by its full name. Building this module
runs `Audit.check`, which fails the build, naming each fault, when

- the list is empty;
- a listed name is not a theorem declared in a module of the model;
- a listed theorem rests on an axiom other than Lean's standard three, `propext`,
  `Classical.choice` and `Quot.sound`, as `Lean.collectAxioms` reports it (a proof left as `sorry`
  rests on `sorryAx`);
- a module of the model declares an axiom.

The modules of the model are `AggregaModel`, the modules under it that this module imports, and
this module. It imports `AggregaModel`, the library's other root, so the audit reaches every
module that root imports. The lakefile sets `warningAsError`, so a `sorry` already fails the
module that holds it; the audit also refuses a `sorry` where that option is turned off, and it
refuses an axiom, which no warning reports.
-/

open Lean Elab Command

namespace Audit

/-- Every theorem the model states, by its full name. -/
def theorems : List Name := [
  `OMap.eq_of_entries,
  `OMap.keys_nodup,
  `OMap.keys_empty,
  `OMap.get?_empty,
  `OMap.mem_keys_iff_isSome,
  `OMap.get?_eq_none_iff,
  `OMap.get?_eq_some_iff,
  `OMap.get?_set,
  `OMap.get?_set_self,
  `OMap.get?_set_ne,
  `OMap.keys_set_mem,
  `OMap.keys_set_not_mem,
  `OMap.mem_keys_set,
  `OMap.get?_delete,
  `OMap.keys_delete,
  `OMap.get?_filter,
  `OMap.keys_filter,
  `OMap.get?_map,
  `OMap.keys_map,
  `OMap.ext,
  `OMap.ofPairs_ok_iff,
  `OMap.entries_of_ofPairs,
  `OMap.ofPairs_entries,
  `OMap.lookup_perm,
  `Wiring.selfPipe_sound,
  `Wiring.selfPipe_complete,
  `Wiring.selfPipe_every_entry_delivered,
  `Wiring.edgePipe_sound,
  `Wiring.edgePipe_complete,
  `Wiring.edgePipe_every_entry_delivered,
  `Wiring.attachmentPipe_sound,
  `Wiring.attachmentPipe_complete,
  `Wiring.attachmentPipe_every_entry_delivered,
  `Wiring.mechanism_order,
  `Wiring.all_order,
  `Wiring.readable_iff,
  `Wiring.mayRead_whole,
  `Wiring.mayRead_unlisted,
  `Wiring.mayRead_listed,
  `Wiring.readable_empty_list,
  `Wiring.edgePipe_reads_allowed,
  `Wiring.noninterference,
  `Wiring.noninterference_readable,
  `Wiring.uses_projection,
  `Wiring.stamp_only_delivered,
  `Wiring.stamp_replaces_delivered,
  `Emission.cut_eq_some_iff,
  `Emission.resolveTarget_exported_iff,
  `Emission.resolveTarget_exported,
  `Emission.resolveTarget_unreached,
  `Emission.resolveTarget_no_exports,
  `Emission.addressed_of_component,
  `Emission.addressed_of_direct_exported,
  `Emission.inside_iff,
  `Emission.inside_root,
  `Emission.inside_trans,
  `Emission.inside_of_join,
  `Emission.resolveTarget_inside,
  `Emission.nodes_exactly_authored,
  `Emission.edgeLoop_eq,
  `Emission.edgeLoop_no_exports,
  `Emission.edges_bijection,
  `Emission.edges_inside,
  `Emission.release_never_retargets,
  `Emission.attachments_declared,
  `Emission.verdict_unproduced,
  `Emission.verdict_foreign,
  `Emission.outputs_produced,
  `Emission.link_keeps_paths,
  `Emission.blockEntries_map_drawn,
  `Emission.isRelease_of_mem_blockEntries,
  `Order.build_enumeration_independent,
  `Order.edge_order,
  `Order.resolve_perm_invariant,
  `Order.encode_eq,
  `Order.encode_injective,
  `Order.read_encode,
  `Flatten.nodes_exactly_active_authored,
  `Flatten.pruned_exactly_inactive,
  `Flatten.author_order,
  `Flatten.ids_distinct,
  `Flatten.components_once,
  `Flatten.exports_resolved,
  `Flatten.exports_inside,
  `Flatten.scope_features,
  `Flatten.verdict_exact,
  `Flatten.enumeration_independent,
  `Tree.related_comm,
  `Tree.related_refl,
  `Tree.related_cons_cons,
  `Tree.not_related_of_head_ne,
  `Tree.wf_of_isLeafValue,
  `Tree.wf_setAt,
  `Tree.setAt_ne_nil,
  `Tree.valueLeaves_of_isLeafValue,
  `Tree.valueLeaves_mapping,
  `Tree.entriesLeaves_append,
  `Tree.mem_entriesLeaves,
  `Tree.head_of_mem_valueLeaves,
  `Tree.isLeafValue_of_mem_entriesLeaves,
  `Tree.isLeafValue_of_mem_valueLeaves,
  `Tree.ne_nil_of_mem_entriesLeaves,
  `Tree.pairwise_entriesLeaves,
  `Tree.pairwise_valueLeaves,
  `Tree.eq_of_related,
  `Tree.mem_setAt,
  `Tree.mergeDefaults_keeps,
  `Tree.mem_mergeDefaults,
  `Cascade.contributions_declared,
  `Cascade.leaf_traces,
  `Cascade.leaf_precedence,
  `Cascade.origin_exact,
  `Cascade.order_first_sight,
  `Cascade.inject_last_writer,
  `Cascade.type_mismatch_exact,
  `Cascade.enumeration_independent
]

/-- The axioms a listed theorem may rest on. -/
def standardAxioms : List Name := [``propext, ``Classical.choice, ``Quot.sound]

/-- Whether `mod` is a module of the model: `AggregaModel` or a module under it. -/
def isModelModule (mod : Name) : Bool := (`AggregaModel).isPrefixOf mod

/-- The module that declares `n`: an imported module, or the module being built. -/
def moduleOf (env : Environment) (n : Name) : Name :=
  match env.getModuleIdxFor? n with
  | some idx => env.header.moduleNames[idx.toNat]?.getD .anonymous
  | none => env.mainModule

/-- Every axiom declared in a module of the model, with the module that declares it. -/
def declaredAxioms (env : Environment) : Array (Name × Name) := Id.run do
  let mut found := #[]
  for mod in env.header.moduleNames, data in env.header.moduleData do
    if isModelModule mod then
      for c in data.constants do
        if c matches .axiomInfo _ then
          found := found.push (c.name, mod)
  if isModelModule env.mainModule then
    found := env.constants.foldStage2
      (fun (acc : Array (Name × Name)) n c =>
        if c matches .axiomInfo _ then acc.push (n, env.mainModule) else acc)
      found
  return found

/-- What the audit refuses, one line per fault; empty when every check holds. It reads the
environment it runs in, so the build's audit and the report executable, which imports the built
library, give the same answer. -/
def findings : CoreM (Array String) := do
  let env ← getEnv
  let mut out := #[]
  if theorems.isEmpty then
    out := out.push "the audit lists no theorem"
  for n in theorems do
    match env.find? n with
    | none =>
      out := out.push s!"{n} is listed, and no declaration has that name"
    | some (.thmInfo _) =>
      if !isModelModule (moduleOf env n) then
        out := out.push s!"{n} is listed, and it is declared in {moduleOf env n}, outside the model"
      else
        let axioms ← collectAxioms n
        if axioms.contains ``sorryAx then
          out := out.push s!"{n} is not proved: its proof uses sorry"
        else
          let foreign := axioms.filter (fun a => !standardAxioms.contains a)
          unless foreign.isEmpty do
            let named := ", ".intercalate (foreign.toList.map toString)
            out := out.push
              s!"{n} rests on {named}, beyond propext, Classical.choice and Quot.sound"
    | some _ =>
      out := out.push s!"{n} is listed, and it is not a theorem"
  for (ax, mod) in declaredAxioms env do
    out := out.push s!"the axiom {ax} is declared in {mod}; a module of the model declares none"
  return out

/-- Throws, naming every fault, unless the audit finds none. -/
def check : CommandElabM Unit := do
  let faults ← liftCoreM findings
  unless faults.isEmpty do
    throwError "the proof audit fails:\n{"\n".intercalate faults.toList}"

end Audit

run_cmd Audit.check
