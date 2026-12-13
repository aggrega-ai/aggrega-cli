-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import Lean
import AggregaModel.Audit

/-!
# The report executable

`aggrega-model-report` prints, in Markdown, every theorem `Audit.theorems` lists, with its
statement and the axioms it rests on, and then the routes the theorems do not cover or cover as a
declared route. It reads the one list the audit reads and imports the built library, so it needs
the library's build output on the search path: run it through `lake exe aggrega-model-report`.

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
restates those four entries on purpose, as the report's data: the prose there is the argument and
this list is what the report prints, and the two are kept as a pair. -/
def routes : List Route := [
  { route := "A boundary-scope FeatureRecipe attached on a connection reads the target's whole provides, and the connection reads its evaluation over them"
    standing := "a declared route, because the author declares it by attaching the FeatureRecipe; `noninterference` covers it" },
  { route := "A Feature attached to the target reads the provides of each component that connects to it"
    standing := "a named exception: the theorems do not cover it" },
  { route := "The provider's link exports receive the provides of each connection the cross-boundary link pass wires"
    standing := "a named exception: the theorems do not cover them" },
  { route := "An attached FeatureRecipe's `injectMapping` may rewrite the pipe after the three deliveries"
    standing := "a named exception: `nodePipes` is the pipe before those overlays, and the stamp runs after them" }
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
