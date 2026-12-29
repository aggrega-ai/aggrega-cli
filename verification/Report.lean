-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import Lean
import AggregaModel.Audit

/-!
# The report executable

`aggrega-model-report` prints, in Markdown, every theorem `Audit.theorems` lists, with its
statement and the axioms it rests on, then the routes the theorems do not cover or cover as a
declared route, and then what the flattening and cascade models take as given. It reads the one
list the audit reads and imports the built library, so it needs the library's build output on the
search path: run it through `lake exe aggrega-model-report`.

It exits 0 when it printed the report, and 1, printing the audit's findings on standard error and
nothing on standard output, when the audit refuses: it calls `Audit.findings`, the function the
build's audit calls, over the environment it imported. It exits 2 when the library cannot be
imported.
-/

open Lean

namespace ReportExe

/-- A route beyond a component's own connections, in the reader's terms, and where it stands. -/
structure Route where
  /-- What the route carries or rewrites. -/
  route : String
  /-- Whether `noninterference` covers it as a route the author declares, or the theorems do not
  cover it. -/
  standing : String

/-- The routes beyond a component's own connections. Each standing is argued in the module doc of
`AggregaModel.Theorems.Wiring`, under "Routes beyond a component's own connections". This list
restates those entries on purpose, as the report's data: the prose there is the argument and
this list is what the report prints, and the two are kept as a pair. -/
def routes : List Route := [
  { route := "A boundary-scope FeatureRecipe attached on a connection reads the target's whole provides, or the keys the exported component the connection reaches lists, and the connection reads its evaluation over them"
    standing := "a declared route, because the author declares it by attaching the FeatureRecipe; `noninterference` covers it" },
  { route := "A Feature attached to the target reads the provides of each component that connects to it"
    standing := "a named exception: the theorems do not cover it" },
  { route := "The provider's link exports receive the provides of each connection the cross-boundary link pass wires"
    standing := "a named exception: the theorems do not cover them" },
  { route := "An attached FeatureRecipe's `injectMapping` may rewrite the pipe after the three deliveries"
    standing := "a named exception: `nodePipes` is the pipe before those overlays, and the stamp runs after them" }
]

/-- One thing the flattening and cascade models take as an input instead of computing. -/
structure Given where
  /-- What the model takes, in the reader's terms. -/
  item : String
  /-- What the model reads in its place, and where it stops. -/
  taken : String

/-- What the flattening and cascade models take as given. Each item is argued under "What is
outside" in the module docs of `AggregaModel.Flatten` and `AggregaModel.Cascade`. This list
restates those entries on purpose, as the report's data: the prose there is the argument and this
list is what the report prints, and the two are kept as a pair. -/
def given : List Given := [
  { item := "Templates and Parameter Hoisting"
    taken := "the model reads the documents after resolution interpolated the parameter values the Release fulfils; it evaluates no template" },
  { item := "The module loader"
    taken := "which document a type reference names, its parameters and why a load fails are outside; the build halts on every failed load with `sub-aggregate-not-loadable` (E0072), and the model names E0072 alone" },
  { item := "Normalisation"
    taken := "the documents arrive normalised: the model reads each in the canonical form the compiler gives it and does not normalise; a loader that returns neither a document nor a failure breaks an invariant the compiler checks (`aggregate-not-in-canonical-form`, E0075), which is outside the model" },
  { item := "The `active` literal's reading"
    taken := "the record carries a toggle as absent, a boolean, or the literal as written; how the compiler reads a document's text into one of those is outside the model, which halts on a literal that is not a boolean" },
  { item := "Placement"
    taken := "each component's boundary path is an input the record carries; the model does not derive which boundary a component sits under" },
  { item := "Annotation expansion and transforms"
    taken := "the side table is an input: the model reads what the expansion and any transform wrote, the documents and the table, as the build hands them to the cascade" },
  { item := "The facts the catalog gives"
    taken := "each Feature type's declared defaults, the type a contribution names, and the components each Component exports, with the keys each lists, are inputs the record carries" },
  { item := "The checks over the merged attachments"
    taken := "the model gives the attachments the cascade assembles; the build then checks each against the schema its Feature declares, the slot-shape rule over fills a broader scope contributed and the attachment socket rule over inherited dependency blocks, and the model asks none of them" }
]

/-- The theorem's name, statement and axioms, as a Markdown section. -/
def theoremSection (n : Name) : CoreM String := do
  let some info := (← getEnv).find? n | throwError "{n} is not declared"
  let stmt ← (Meta.ppExpr info.type).run'
  let axioms := (← collectAxioms n).toList.map toString
  let used := if axioms.isEmpty then "none" else ", ".intercalate (axioms.map fun a => s!"`{a}`")
  return s!"#### `{n}`\n\n```lean\n{stmt}\n```\n\nAxioms: {used}\n"

/-- The whole report. -/
def report : CoreM String := do
  let mut out := s!"### Theorems\n\n"
  for n in Audit.theorems do
    out := out ++ (← theoremSection n) ++ "\n"
  out := out ++ "### Routes beyond a component's own connections\n\n"
  for r in routes do
    out := out ++ s!"- {r.route}: {r.standing}.\n"
  out := out ++ "\n### What the flattening and cascade models take as given\n\n"
  for g in given do
    out := out ++ s!"- {g.item}: {g.taken}.\n"
  return out

end ReportExe

/-- Imports the built library, runs the audit's own checks over it, and prints the report. -/
def main : IO UInt32 := do
  initSearchPath (← findSysroot)
  let env ← try
      importModules #[{ module := `AggregaModel.Audit }] {} 0
    catch e =>
      IO.eprintln s!"aggrega-model-report: cannot import the library: {e}"
      return 2
  let run {α} (x : CoreM α) : IO (Except Exception α) :=
    (x.run' { fileName := "<report>", fileMap := default } { env }).toBaseIO
  match ← run Audit.findings with
  | .error e =>
    IO.eprintln s!"aggrega-model-report: {← e.toMessageData.toString}"
    return 1
  | .ok faults =>
    if !faults.isEmpty then
      IO.eprintln s!"the proof audit fails:\n{"\n".intercalate faults.toList}"
      return 1
    match ← run ReportExe.report with
    | .error e =>
      IO.eprintln s!"aggrega-model-report: {← e.toMessageData.toString}"
      return 1
    | .ok text =>
      IO.print text
      return 0
