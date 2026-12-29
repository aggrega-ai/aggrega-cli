-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.Emission

/-!
# Flattening

`compose` flattens the Aggregate documents a build read into one composition, as
`flattenAggregate` and `flattenSubsystems` do; `flatten` gives the composition in the record's
layout, and `verdict` the halt the build meets in flattening or in the rule asked right after it.
`connectionsOf` derives from the composition the connection entries the edge pass reads.

## The walk

The walk reads one document at a time (`walk`). In each it does two passes, each in the order the
document writes things:

1. Its subsystem tree, depth first (`instances`): in each subsystem, its own components, then the
   subsystems nested in it. A component's identity is its name behind the prefix of the module that
   contributes it (`Emission.qualified`). A component whose own toggle is false is removed and
   listed as pruned; one whose toggle keeps it is added, its declaration is recorded under its
   identity, and its attachments are recorded under it (`visit`). Where two subsystems of one
   document declare a component under one identity, the composition keeps the later declaration at
   the place of the first, every declaration is recorded, and its attachments are appended to the
   first's; the rule asked after flattening refuses the pair.
2. Its imports (`importsLoop`). An import whose toggle is false is skipped whole: its module is not
   loaded, so nothing it declares is a node or pruned. For an import the toggle keeps, the walk
   halts where its type is the type of a module on the import's own branch, then reads the module's
   document, walks it, and merges what it built (`mergeChild`): its components, halting where one
   meets an identity the composition already holds; its declarations, attachments, pruned
   components and modules; and its export aliases, each resolved to the node it names by following
   the module's own list and the aliases the modules nested in it export (`followedExports`,
   `resolveExportTarget`), then the aliases the modules nested in it export.

A module more than `maxModuleDepth` levels below the root halts the walk as it is entered.

## The documents as the record holds them

The record lists the documents in the order the build read them: the root Aggregate's first, then
each module's right after it loaded and before the walk entered it. A build that flattens more than
once records its last flattening. The walk reads that list as it goes. At an import the toggle
keeps and that repeats no type on its branch, the next document is the module's: its prefix is the
import's name behind the importing document's prefix, its type is the import's, and the file that
imported it is the importing document's. Where the list holds no further document, the build could
not load the module, which halts it with `sub-aggregate-not-loadable` (E0072). Documents that do
not follow the walk, a document of another module where one is due or a document the walk never
reaches, are no record of a build, and `compose` refuses them as `Halt.unfollowed`.

## What is outside

Templates and Parameter Hoisting are outside the model. An Aggregate declares a parameter and
references it, the Release fulfils it, and resolution interpolates the references; the model reads
the documents after resolution interpolated the parameter values the Release fulfils, and evaluates
no template.

The documents arrive normalised: the model reads each in the canonical form the compiler gives it,
and does not normalise.

The `active` literal's reading is outside the model. The record carries a toggle as absent, a
boolean, or the literal as written; how the compiler reads a document's text into one of those is
not modelled, and the model halts on a literal that is not a boolean.

The module loader is outside the model: which document a type reference names, its parameters, and
why a load fails. The build halts on every failed load with `sub-aggregate-not-loadable` (E0072),
the loader's own condition carried beside it, and the model names E0072 alone. A loader that
returns neither a document nor a failure breaks an internal invariant the compiler checks,
`aggregate-not-in-canonical-form` (E0075), which is outside the model too; so are a cancelled build
and the halts a build raises between flattening and the rule over declarations. The model reads a
build that loads its modules, as every production build does.

What a Component exports is outside the model, an input the catalog gives. An export naming a
component and one of those its Component exports (`front: suite.api`) names neither a node nor an
alias here, so flattening stores it as written, as it stores one naming nothing; the resolution of
each connection's target tells the two apart (`Emission.resolveTarget`).

After flattening, the edges' targets are resolved through the export table, and then the aliases a
false toggle left without a component, whole or one it exports, are dropped from what the
composition publishes (`topology.BuildContext`); a connection through such an alias reaches the
removed component. The record holds the export table as flattening returned it, before the drop, in
both its sections, and the retarget is `Emission.retarget` over the connections `connectionsOf`
derives.
-/

namespace Flatten

open Emission (qualified)

/-- How many levels of modules flattening follows below the root Aggregate, which is level zero:
the compiler's `MaxModuleDepth`, 10. A module eleven levels down halts the build. -/
def maxModuleDepth : Nat := 10

/-- Why the walk stops: a halt the build raises in flattening or right after it, or documents that
do not follow the walk. -/
inductive Halt where
  /-- `active-toggle-not-a-boolean` (E0067): a toggle the walk reads is neither absent nor a
  boolean. -/
  | activeToggleNotABoolean
  /-- `sub-aggregate-nesting-depth-exceeded` (E0068): a module sits more than `maxModuleDepth`
  levels below the root. -/
  | nestingDepthExceeded
  /-- `sub-aggregate-not-loadable` (E0072): an import repeats the type of a module on its own
  branch, or the module it names was not loaded. -/
  | notLoadable
  /-- `sub-aggregate-name-collision` (E0073): a module's component takes an identity the
  composition already holds. -/
  | nameCollision
  /-- `reexport-cycle` (E0070): following an export alias through the module's own list and the
  aliases of the modules below it comes back to an alias already passed. -/
  | reexportCycle
  /-- `subsystem-component-identity-collision` (E0294): two declarations in one document take one
  identity. The rule raising it is asked once flattening has returned. -/
  | identityCollision
  /-- Not a halt a build raises: the documents do not follow the walk, so they are no record of a
  build, and the reason says where. -/
  | unfollowed (reason : String)
  deriving DecidableEq, Inhabited

/-- The short code of the condition a halt names; none for documents that do not follow the
walk. -/
def Halt.code : Halt → Option String
  | .activeToggleNotABoolean => some "E0067"
  | .nestingDepthExceeded => some "E0068"
  | .notLoadable => some "E0072"
  | .nameCollision => some "E0073"
  | .reexportCycle => some "E0070"
  | .identityCollision => some "E0294"
  | .unfollowed _ => none

/-! ## Toggles -/

/-- Whether a toggle keeps the entity it is written on: one not written does, and a boolean says.
It is the presence `ActiveLiteral` reads. -/
def keeps : Active → Bool
  | .absent => true
  | .written b => b
  | .invalid _ => false

/-- Whether a toggle reads as a boolean at all: absent, or written as one. It is the literal flag
`ActiveLiteral` reads. -/
def isBoolean : Active → Bool
  | .invalid _ => false
  | _ => true

/-- How the walk reads a toggle: one not written keeps the entity, a boolean keeps or removes it,
and any other literal halts the build. It models `evalActive`. -/
def evalActive : Active → Except Halt Bool
  | .absent => .ok true
  | .written b => .ok b
  | .invalid _ => .error .activeToggleNotABoolean

/-! ## One document's subsystem tree -/

/-- One component declaration as the walk of a document's subsystem tree meets it: its name, the
path of the subsystem declaring it, whether that subsystem is the default one the compiler
synthesized, the declaration, and the connection entries of the attachments every subsystem on its
path declares, outer to inner. -/
structure Instance where
  /-- The component's name in its document. -/
  name : String
  /-- The path of the subsystem that declares it. -/
  subsystemPath : String
  /-- Whether that subsystem is the default one the compiler synthesized. -/
  synthesized : Bool
  /-- The declaration. -/
  decl : ComponentDecl
  /-- The connection entries of the attachments every subsystem on its path declares. -/
  scope : List FU

/-- The path of a subsystem: its name behind its parent's path, joined by a dot, and its name alone
at the top of the tree. It models `types.JoinSubsystemPath`, which spells a path as `qualified`
spells an identity. -/
def subsystemPath (parent name : String) : String := qualified parent name

/-- The surface an attachment a component declares is written on:
`constraint.ContributionAggregateComponent`. -/
def componentSurface : String := "aggregate-component"

/-- The surface an attachment a subsystem declares for every component inside it is written on:
`constraint.ContributionSubsystem`. -/
def subsystemSurface : String := "subsystem"

/-- The connection entries of an attachment a subsystem declares, as its components carry them:
the `scopeFeatureUses` entry `flattenSubsystems` adds as it enters the subsystem. -/
def scopeEntry (name : String) (a : Attachment) : FU :=
  { type := a.type, instance_ := name, surface := subsystemSurface, uses := a.uses }

/-- The connection entries of the attachments a subsystem declares, in the order written. -/
def scopeEntries (s : Subsystem) : List FU := s.features.entries.map (fun e => scopeEntry e.1 e.2)

mutual

/-- The component declarations of subsystem `name`, nested under the path `path` with the scope
entries `scope` inherited from the subsystems around it: its own components in the order written,
then those of the subsystems nested in it. -/
def subsystemInstances (path : String) (scope : List FU) (name : String) : Subsystem → List Instance
  | ⟨syn, feats, comps, subs⟩ =>
    comps.entries.map (fun e =>
        ({ name := e.1, subsystemPath := subsystemPath path name, synthesized := syn, decl := e.2,
           scope := scope ++ feats.entries.map (fun f => scopeEntry f.1 f.2) } : Instance)) ++
      treeInstances (subsystemPath path name) (scope ++ feats.entries.map (fun f => scopeEntry f.1 f.2))
        subs

/-- The component declarations of a list of sibling subsystems, each in turn. -/
def treeInstances (path : String) (scope : List FU) : List (String × Subsystem) → List Instance
  | [] => []
  | (n, s) :: rest => subsystemInstances path scope n s ++ treeInstances path scope rest

end

/-- Every component declaration of a document, in the order the walk meets them: the subsystem
tree depth first, in the order written. It models the descent `types.WalkInstanceTree` makes for
`flattenSubsystems`. -/
def instances (d : Document) : List Instance := treeInstances "" [] d.subsystems

/-- The declarations of a document the walk keeps: those whose own toggle keeps them. -/
def kept (d : Document) : List Instance := (instances d).filter (fun i => keeps i.decl.active)

/-- The identities of the components a document keeps, in the order the walk meets them. -/
def keptIds (d : Document) : List String := (kept d).map (fun i => qualified d.prefix_ i.name)

/-- The name an attachment a connection carries takes: the connection's alias and the attachment's
slot, joined by a dot. It models `types.JoinConnectionAttachmentName`. -/
def connectionAttachmentName (alias slot : String) : String := alias ++ "." ++ slot

/-- The connection entries of a component's attachments, in the order flattening records them: the
attachments it declares, in the order written, then the attachments its connections carry, which
draw no connection of their own. It models `collectAttachments` as the edge pass reads what it
records. -/
def attachmentsOf (c : ComponentDecl) : List FU :=
  c.features.entries.map (fun e =>
      ({ type := e.2.type, instance_ := e.1, surface := componentSurface, uses := e.2.uses } : FU)) ++
    c.connectionAttachments.map (fun a =>
      ({ type := a.type, instance_ := connectionAttachmentName a.alias a.slot,
         surface := componentSurface, uses := OMap.empty } : FU))

/-! ## The walk -/

/-- What the walk builds. It models `flattenResult`. -/
structure Walked where
  /-- The kept components by identity, in the order met, each with the document and the
  declaration the composition keeps for it. -/
  nodes : OMap (Document × Instance)
  /-- Each identity's attachments, the entries of every declaration of it appended in the order
  met. The compiler keeps them in a map it reads by identity, and so does the model. -/
  attachments : OMap (List FU)
  /-- The identities a false toggle removed, in the order met. -/
  pruned : OMap Unit
  /-- For every kept identity, the subsystem path of each declaration of it, in the order met. -/
  declaring : OMap (List String)
  /-- Every export alias, with the identity it resolves to. -/
  exports : OMap String
  /-- By export alias, the prefix of the module whose document wrote the name it comes to stand
  for. -/
  exportWriters : OMap String
  /-- Every module brought in, by prefix, with the file of the document that imported it. -/
  modules : OMap String

/-- What the walk of a document starts from: nothing. -/
def Walked.empty : Walked :=
  { nodes := .empty, attachments := .empty, pruned := .empty, declaring := .empty,
    exports := .empty, exportWriters := .empty, modules := .empty }

/-- One component declaration of document `d`: removed where its toggle is false, added otherwise,
with its declaration and its attachments recorded under its identity. It models the visit
`flattenSubsystems` makes of one component. -/
def visit (d : Document) (w : Walked) (i : Instance) : Except Halt Walked :=
  match evalActive i.decl.active with
  | .error h => .error h
  | .ok false => .ok { w with pruned := w.pruned.set (qualified d.prefix_ i.name) () }
  | .ok true => .ok { w with
      nodes := w.nodes.set (qualified d.prefix_ i.name) (d, i),
      attachments := w.attachments.set (qualified d.prefix_ i.name)
        ((w.attachments.get? (qualified d.prefix_ i.name)).getD [] ++ attachmentsOf i.decl),
      declaring := w.declaring.set (qualified d.prefix_ i.name)
        ((w.declaring.get? (qualified d.prefix_ i.name)).getD [] ++ [i.subsystemPath]) }

/-- Every component declaration of document `d` in turn, halting at the first toggle that is not a
boolean. It models `flattenSubsystems`. -/
def visitAll (d : Document) : List Instance → Walked → Except Halt Walked
  | [], w => .ok w
  | i :: is, w =>
    match visit d w i with
    | .error h => .error h
    | .ok w' => visitAll d is w'

/-- Where following an export alias goes on to from `cur`, through `table`: nowhere where `cur` is a
node, so a component's identity wins over an alias of the same name; nowhere where it is no alias;
nowhere where it is an alias naming itself, an export publishing a component under its own name,
which ends at that name whether the component is kept or removed; else the name the alias names.
It models `exportHop`, the one place the walk's end is decided. -/
def exportStep (nodes : List String) (table : OMap String) (cur : String) : Option String :=
  if cur ∈ nodes then none
  else match table.get? cur with
    | none => none
    | some n => if n = cur then none else some n

/-- Follows an export alias's target through `table`, the aliases `followedExports` gives for the
exporting module: where `exportStep` goes nowhere is where the walk lands; an alias passed before
halts. `fuel` bounds the steps, and the table's size plus one never runs out before an alias
repeats. It models the loop of `resolveExportTarget`. -/
def followExport (nodes : List String) (table : OMap String) :
    List String → String → Nat → Except Halt String
  | _, _, 0 => .error .reexportCycle
  | visited, cur, fuel + 1 =>
    match exportStep nodes table cur with
    | none => .ok cur
    | some n =>
      if cur ∈ visited then .error .reexportCycle
      else followExport nodes table (cur :: visited) n fuel

/-- The node an export alias's target `candidate` names: the target itself where `exportStep` goes
nowhere from it, else what following the alias gives; a chain that revisits an alias halts with
`reexport-cycle` (E0070). `nodes` are the identities the composition holds once the module's
components are merged. It models `resolveExportTarget`. -/
def resolveExportTarget (nodes : List String) (table : OMap String) (candidate : String) :
    Except Halt String :=
  followExport nodes table [] candidate (table.keys.length + 1)

/-- A module's components added to the composition's, in the module's order, halting where one
takes an identity the composition already holds. It models the node merge `flattenAggregate` makes
after walking a module. -/
def mergeNodes (m : OMap (Document × Instance)) :
    List (String × (Document × Instance)) → Except Halt (OMap (Document × Instance))
  | [] => .ok m
  | (k, v) :: rest => if k ∈ m.keys then .error .nameCollision else mergeNodes (m.set k v) rest

/-- A module's attachment table merged into the composition's: each identity's entries appended to
what the composition holds for it. The compiler enumerates the module's table as a map; the model
reads it in the order of `l`, and `Flatten.enumeration_independent` states that the order does
not matter. -/
def mergeAttachments (m : OMap (List FU)) (l : List (String × List FU)) : OMap (List FU) :=
  l.foldl (fun acc e => acc.set e.1 ((acc.get? e.1).getD [] ++ e.2)) m

/-- Entries copied into a map, each written in order. -/
def copyInto {V : Type} (m : OMap V) (l : List (String × V)) : OMap V :=
  l.foldl (fun acc e => acc.set e.1 e.2) m

/-- The aliases a module's exports are followed through: each alias of the module's own list `own`,
behind the module's prefix, naming its reference behind the prefix, with the aliases the modules
below it export, `below`, written over it, so a key both hold reads as the module below exports it.
It models `childExportAliases`. -/
def followedExports (pfx : String) (own : List (String × String)) (below : OMap String) :
    OMap String :=
  copyInto (copyInto OMap.empty (own.map (fun e => (qualified pfx e.1, qualified pfx e.2))))
    below.entries

/-- A module's export aliases, each under its name behind the module's prefix, with the node its
reference resolves to. It models the export rewiring `flattenAggregate` makes after walking a
module. -/
def resolveExports (nodes : List String) (table : OMap String) (pfx : String) :
    OMap String → List (String × String) → Except Halt (OMap String)
  | m, [] => .ok m
  | m, (alias, ref) :: rest =>
    match resolveExportTarget nodes table (qualified pfx ref) with
    | .error h => .error h
    | .ok r => resolveExports nodes table pfx (m.set (qualified pfx alias) r) rest

/-- The module whose document wrote the name that following `cur` lands on, `pfx` being the module
whose list names `cur`: the walk `followExport` makes, through the same `table`, until it lands, where
the name is `pfx`'s, or meets an alias a module below exports. That alias stands for its end already,
which the module `below` gives for it wrote. `fuel` bounds the steps as it does there. -/
def exportWriter (nodes : List String) (table below : OMap String) (pfx : String) :
    String → Nat → String
  | _, 0 => pfx
  | cur, fuel + 1 =>
    if cur ∈ nodes then pfx
    else match below.get? cur with
      | some m => m
      | none =>
        match exportStep nodes table cur with
        | none => pfx
        | some n => exportWriter nodes table below pfx n fuel

/-- For each alias a module exports, behind the module's prefix, the module whose document wrote the
name it comes to stand for. -/
def exportWritersOf (nodes : List String) (table below : OMap String) (pfx : String)
    (own : List (String × String)) : List (String × String) :=
  own.map (fun e => (qualified pfx e.1,
    exportWriter nodes table below pfx (qualified pfx e.2) (table.keys.length + 1)))

/-- What the walk of module `c` built, `cw`, merged into the composition `w`: its components, then
its export aliases, each resolved against the composition's identities through the module's own
list and the aliases of the modules below it, then those aliases of the modules below it
themselves; its declarations, attachments, pruned components and modules join the composition's.
It models the merge `flattenAggregate` makes after walking a module. -/
def mergeChild (w cw : Walked) (c : Document) : Except Halt Walked :=
  match mergeNodes w.nodes cw.nodes.entries with
  | .error h => .error h
  | .ok nodes =>
    match resolveExports nodes.keys (followedExports c.prefix_ c.exports.entries cw.exports)
        c.prefix_ w.exports c.exports.entries with
    | .error h => .error h
    | .ok exports => .ok
      { nodes,
        attachments := mergeAttachments w.attachments cw.attachments.entries,
        pruned := copyInto w.pruned cw.pruned.entries,
        declaring := copyInto w.declaring cw.declaring.entries,
        exports := copyInto exports cw.exports.entries,
        exportWriters := copyInto (copyInto w.exportWriters (exportWritersOf nodes.keys
          (followedExports c.prefix_ c.exports.entries cw.exports) cw.exportWriters c.prefix_
          c.exports.entries)) cw.exportWriters.entries,
        modules := copyInto w.modules cw.modules.entries }

/-- Whether document `c` is the one the import `name` of document `d`, of type `type`, loads: its
prefix is the import's name behind `d`'s prefix, its type is the import's, and the file that
imported it is `d`'s, as the build records a module's document when it loads. -/
def loads (d : Document) (name type : String) (c : Document) : Bool :=
  c.prefix_ == qualified d.prefix_ name && c.type == type && c.importedBy == d.sourceFile

/-- The imports of document `d` in turn, from what its walk built so far, `w`, and the documents
the record still holds, `rest`. `sub` walks a module's document; `visited` holds the types of the
modules on `d`'s branch. It returns what the walk built, or why it stopped, with the documents
still unread. It models the import pass of `flattenAggregate`. -/
def importsLoop (sub : List String → Document → List Document → Except Halt Walked × List Document)
    (visited : List String) (d : Document) :
    List (String × ModuleImport) → Walked → List Document → Except Halt Walked × List Document
  | [], w, rest => (.ok w, rest)
  | (name, imp) :: more, w, rest =>
    match evalActive imp.active with
    | .error h => (.error h, rest)
    | .ok false => importsLoop sub visited d more w rest
    | .ok true =>
      if imp.type ∈ visited then (.error .notLoadable, rest)
      else match rest with
        | [] => (.error .notLoadable, [])
        | c :: rest' =>
          if loads d name imp.type c then
            match sub (imp.type :: visited) c rest' with
            | (.error h, left) => (.error h, left)
            | (.ok cw, left) =>
              match mergeChild
                  { w with modules := w.modules.set (qualified d.prefix_ name) d.sourceFile } cw c with
              | .error h => (.error h, left)
              | .ok w' => importsLoop sub visited d more w' left
          else (.error (.unfollowed
            s!"{c.prefix_.quote} is read where the module {(qualified d.prefix_ name).quote} is due"),
            rest)

/-- The walk of document `d`, with `fuel` levels left before the depth bound, the types of the
modules on its branch, and the documents the record holds after it. It returns what the walk built,
or why it stopped, with the documents still unread. It models `flattenAggregate`. -/
def walk : Nat → List String → Document → List Document → Except Halt Walked × List Document
  | 0, _, _, rest => (.error .nestingDepthExceeded, rest)
  | fuel + 1, visited, d, rest =>
    match visitAll d (instances d) Walked.empty with
    | .error h => (.error h, rest)
    | .ok w => importsLoop (walk fuel) visited d d.imports.entries w rest

/-- The composition flattening builds from the documents a build read, or why it stops: the walk of
the root Aggregate's document, the first, over the rest, as `topology.BuildContext` starts it.
Documents that do not follow the walk are refused: a first document that is not the root's, a
document of another module where one is due, or documents left unread when the walk ends or
halts. -/
def compose : List Document → Except Halt Walked
  | [] => .error (.unfollowed "the record holds no document")
  | root :: rest =>
    if root.prefix_ = "" ∧ root.type = "" ∧ root.importedBy = "" then
      match walk (maxModuleDepth + 1) [] root rest with
      | (.error (.unfollowed r), _) => .error (.unfollowed r)
      | (.error h, []) => .error h
      | (.error _, _ :: _) => .error (.unfollowed "documents follow the point where the walk halts")
      | (.ok w, []) => .ok w
      | (.ok _, _ :: _) => .error (.unfollowed "documents follow the end of the walk")
    else .error (.unfollowed "the first document is not the root Aggregate's")

/-- One kept component in the record's layout: its identity, Component type, subsystem path,
whether that subsystem is synthesized, the prefix and file of the document that declares it, and its
scope entries. -/
def flatNode (d : Document) (i : Instance) : FlatNode :=
  { id := qualified d.prefix_ i.name, type := i.decl.type, subsystemPath := i.subsystemPath,
    synthesizedSubsystem := i.synthesized, source := d.prefix_, sourceFile := d.sourceFile,
    scope := i.scope }

/-- What the walk built, in the record's layout: every node keyed by the identity the composition
holds it under, the pruned identities, the declarations, the export table before the aliases of
pruned components are dropped, and the modules. It models what `topology.BuildContext` reads of
the composition as flattening returns it. -/
def Walked.flattened (w : Walked) : Flattened :=
  { nodes := w.nodes.entries.map (fun e => { flatNode e.2.1 e.2.2 with id := e.1 }),
    pruned := w.pruned.keys, declaring := w.declaring, exports := w.exports,
    modules := w.modules }

/-- The composition flattening returns from the documents a build read, in the record's layout, or
why it stops. -/
def flatten (docs : List Document) : Except Halt Flattened :=
  match compose docs with
  | .error h => .error h
  | .ok w => .ok w.flattened

/-- Whether every identity of the composition was declared once: the question
`ComponentIdentityIsDeclaredOnce` asks of each node. -/
def declaredOnce (w : Walked) : Bool := w.declaring.entries.all (fun e => e.2.length ≤ 1)

/-- The halt the build meets in flattening, or in `subsystem-component-identity-collision` (E0294),
asked once flattening returns, of every identity declared more than once; none where it meets
neither. -/
def verdict (docs : List Document) : Option Halt :=
  match compose docs with
  | .error h => some h
  | .ok w => if declaredOnce w then none else some .identityCollision

/-! ## The connections -/

/-- The connection entries the edge pass of `topology.BuildContext` reads, derived from the
composition: per node, in the composition's order, its identity, its module's prefix, its own
dependency block, its attachments' entries and its scope entries; the export table and the pruned
identities. The entries of the attachments the Release's boundaries apply to a node and the
Release's own entries for it are taken from `recorded`, the record's connections, by the node's
identity, and so is what each component's Component exports, which the catalog gives and no document
holds. -/
def connectionsOf (w : Walked) (recorded : Connections) : Connections :=
  { nodes := w.nodes.entries.map (fun e =>
      { id := e.1, prefix_ := e.2.1.prefix_, component := e.2.2.decl.uses,
        attachments := (w.attachments.get? e.1).getD [], scope := e.2.2.scope,
        boundary := ((recorded.nodes.find? (fun n => n.id == e.1)).map (·.boundary)).getD [],
        release := ((recorded.nodes.find? (fun n => n.id == e.1)).map (·.release)).getD
          OMap.empty }),
    exports := w.exports, exportWriters := w.exportWriters, pruned := w.pruned.keys,
    exportedComponents := recorded.exportedComponents }

/-! ## Examples: a module's exports, used directly and re-exported -/

/-- A document for the examples: at prefix `pfx`, of type `type`, imported by the file `importedBy`
and read from `file`, declaring `components`, each a name and whether its toggle keeps it, exporting
`exports` and importing `imports`, each a name and a type, in the order given. -/
private def exampleDocument (pfx type importedBy file : String) (components : List (String × Bool))
    (exports : List (String × String)) (imports : List (String × String)) : Document :=
  { prefix_ := pfx, type := type, importedBy := importedBy, sourceFile := file,
    exports := copyInto OMap.empty exports,
    subsystems := [("default",
      { synthesized := true, features := OMap.empty, subsystems := [],
        components := copyInto OMap.empty (components.map (fun c => (c.1,
          ({ type := "core/db", active := if c.2 then .absent else .written false,
             uses := OMap.empty, features := OMap.empty, connectionAttachments := [] } :
            ComponentDecl)))) })],
    imports := copyInto OMap.empty
      (imports.map (fun i => (i.1, ({ type := i.2, active := .absent } : ModuleImport)))) }

/-- The documents of a build whose root Aggregate imports the module `m`, which declares
`components` and exports `exports`. -/
private def usedDirectly (components : List (String × Bool)) (exports : List (String × String)) :
    List Document :=
  [exampleDocument "" "" "" "root.yaml" [] [] [("m", "own")],
   exampleDocument "m" "own" "root.yaml" "own.yaml" components exports []]

/-- The documents of a build whose root Aggregate imports `q`, which imports the module `m`,
declaring `components` and exporting `exports`, and exports `reexports`. -/
private def reExported (components : List (String × Bool))
    (exports reexports : List (String × String)) : List Document :=
  [exampleDocument "" "" "" "root.yaml" [] [] [("q", "rep")],
   exampleDocument "q" "rep" "root.yaml" "rep.yaml" [] reexports [("m", "own")],
   exampleDocument "q.m" "own" "rep.yaml" "own.yaml" components exports []]

/-- The export table the documents flatten to, or none where flattening halts. -/
private def exportTable (docs : List Document) : Option (List (String × String)) :=
  match compose docs with
  | .ok w => some w.exports.entries
  | .error _ => none

-- An export naming another alias of the module's own list resolves through it to the component,
-- for a document using the alias directly and for a module re-exporting it alike.
#guard exportTable (usedDirectly [("x", true)] [("a", "b"), ("b", "x")]) =
  some [("m.a", "m.x"), ("m.b", "m.x")]
#guard exportTable (reExported [("x", true)] [("a", "b"), ("b", "x")] [("c", "m.a")]) =
  some [("q.c", "q.m.x"), ("q.m.a", "q.m.x"), ("q.m.b", "q.m.x")]

-- Two aliases of one list naming each other halt with `reexport-cycle` (E0070) as the module is
-- merged, on both routes, whether anything names them or not.
#guard verdict (usedDirectly [("x", true)] [("a", "b"), ("b", "a"), ("out", "x")]) =
  some .reexportCycle
#guard verdict (reExported [("x", true)] [("a", "b"), ("b", "a"), ("out", "x")] [("k", "m.out")]) =
  some .reexportCycle

-- An alias naming itself names the component of that name and ends there: where a false toggle
-- removed the component, the alias stays on it, on both routes, so a connection through it reaches
-- the removed component; with no component of that name it stays as written.
#guard exportTable (usedDirectly [("db", false), ("keep", true)] [("db", "db"), ("keep", "keep")]) =
  some [("m.db", "m.db"), ("m.keep", "m.keep")]
#guard exportTable (reExported [("db", false), ("keep", true)] [("db", "db"), ("keep", "keep")]
    [("k", "m.keep"), ("d", "m.db")]) =
  some [("q.k", "q.m.keep"), ("q.d", "q.m.db"), ("q.m.db", "q.m.db"), ("q.m.keep", "q.m.keep")]
#guard exportTable (usedDirectly [("x", true)] [("a", "a")]) = some [("m.a", "m.a")]

-- A component's identity ends the walk before an alias of the same name; where a false toggle
-- removed that component, the alias of its name leads on; a reference naming neither a component
-- nor an alias stays as written.
#guard exportTable (usedDirectly [("x", true)] [("x", "y"), ("a", "x"), ("b", "none")]) =
  some [("m.x", "m.y"), ("m.a", "m.x"), ("m.b", "m.none")]
#guard exportTable (reExported [("db", false), ("other", true)] [("db", "other")] [("d", "m.db")]) =
  some [("q.d", "q.m.other"), ("q.m.db", "q.m.other")]

-- An export naming a component and one its Component exports stays as written, behind the prefix of
-- the module that wrote it, and a module re-exporting that alias publishes the same.
#guard exportTable (usedDirectly [("x", true)] [("front", "x.api")]) = some [("m.front", "m.x.api")]
#guard exportTable (reExported [("x", true)] [("front", "x.api"), ("whole", "x")]
    [("out", "m.front"), ("web", "m.whole.web")]) =
  some [("q.out", "q.m.x.api"), ("q.web", "q.m.whole.web"), ("q.m.front", "q.m.x.api"),
    ("q.m.whole", "q.m.x")]

/-- The module that wrote what each export alias of the documents stands for, or none where
flattening halts. -/
private def exportWriterTable (docs : List Document) : Option (List (String × String)) :=
  match compose docs with
  | .ok w => some w.exportWriters.entries
  | .error _ => none

-- The name an alias comes to stand for is the exporting module's own, through its own list too, and
-- the module's below where the alias leads through one of that module's aliases, one naming itself
-- included.
#guard exportWriterTable (reExported [("x", true)] [("front", "x.api"), ("leak", "api"), ("a", "a")]
    [("relay", "m.leak"), ("again", "relay"), ("self", "m.a"), ("own", "m.x.api")]) =
  some [("q.relay", "q.m"), ("q.again", "q.m"), ("q.self", "q.m"), ("q.own", "q"),
    ("q.m.front", "q.m"), ("q.m.leak", "q.m"), ("q.m.a", "q.m")]

end Flatten
