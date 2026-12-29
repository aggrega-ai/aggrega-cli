-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import Lean.Data.Json
import AggregaModel.IR

/-!
# The record reader

`decodeRecord` reads one capture record, as `diffcapture.DecodeRecord` reads it, into `Record`. It
refuses what that function refuses:

- a `format` other than 1, or none;
- a `null` anywhere but inside the value of a tree's leaf;
- an object member the layout does not define, or a required member missing;
- a key written twice, in an ordered map, among a record's edge positions or a placeholder's
  coordinates, or among an object's members (the JSON parser refuses the last);
- a socket that holds both of its forms or neither, a self-inject entry that holds both halves or
  neither, and a producer of a kind the record does not name.

Every ordered map is an array of `[key, value]` pairs in the layout, because a JSON object held as
`Lean.Json` is a `Std.TreeMap.Raw String Json`, a map sorted by key: it cannot carry author order.
The pairs are read into an `OMap` through `OMap.ofPairs`, keeping the order written. A section or
member the layout leaves out where there is nothing to say is read as `none`, and an empty one as
`some` of an empty container.
-/

open Lean (Json)

namespace RecordReader

variable {α K V : Type}

/-- Prefixes a refusal with where in the record it arose. -/
def at_ (where_ : String) (x : Except String α) : Except String α :=
  x.mapError fun e => s!"{where_}: {e}"

/-- Refuses a `null` anywhere in the document except inside the value of a tree's leaf, which is
the document's own value there: the layout writes none elsewhere. A member named `leaf` holds such
a value, as `diffcapture.DecodeRecord` reads it. -/
partial def noNull : Json → Except String Unit
  | .null => throw "the record holds a null outside a leaf's value; the layout writes none there"
  | .arr xs => xs.toList.forM noNull
  | .obj kvs => kvs.toList.forM fun (k, v) => if k == "leaf" then pure () else noNull v
  | _ => pure ()

/-- Reads an object holding the `required` members and, besides them, only `optional` ones; returns
a function from a member's name to its value, `none` where it is absent. -/
def members (required optional : List String) (j : Json) : Except String (String → Option Json) := do
  let kvs ← j.getObj?
  for (k, _) in kvs.toList do
    unless k ∈ required ++ optional do
      throw s!"a member {k.quote} that the layout does not define"
  for k in required do
    unless (j.getObjVal? k).toOption.isSome do
      throw s!"the member {k.quote} is missing"
  return fun k => (j.getObjVal? k).toOption

/-- Reads a required member. -/
def req (get : String → Option Json) (k : String) : Except String Json :=
  match get k with
  | some v => .ok v
  | none => .error s!"the member {k.quote} is missing"

/-- Reads an optional member with `f`, `none` where it is absent. -/
def opt (get : String → Option Json) (k : String) (f : Json → Except String α) :
    Except String (Option α) :=
  match get k with
  | some v => at_ k (some <$> f v)
  | none => .ok none

/-- Reads a required member with `f`. -/
def field (get : String → Option Json) (k : String) (f : Json → Except String α) :
    Except String α := do
  at_ k (f (← req get k))

/-- A string. -/
def str (j : Json) : Except String String := j.getStr?

/-- A boolean. -/
def bool (j : Json) : Except String Bool := j.getBool?

/-- A natural number. -/
def nat (j : Json) : Except String Nat := j.getNat?

/-- A list, each element read with `f`. -/
def list (f : Json → Except String α) (j : Json) : Except String (List α) := do
  (← j.getArr?).toList.mapM f

/-- One `[key, value]` entry. -/
def pair (fk : Json → Except String K) (fv : Json → Except String V) (j : Json) :
    Except String (K × V) := do
  match (← j.getArr?).toList with
  | [k, v] => return (← at_ "key" (fk k), ← at_ "value" (fv v))
  | l => throw s!"an ordered entry holds {l.length} elements; it is written as [key, value]"

/-- Refuses a key written twice in a list of entries, naming it through `show_`. -/
def refuseDuplicates [BEq K] (show_ : K → String) (entries : List (K × V)) : Except String Unit :=
  go [] entries
where
  go (seen : List K) : List (K × V) → Except String Unit
    | [] => pure ()
    | (k, _) :: rest =>
      if seen.contains k then throw s!"duplicate key {show_ k}: a key is written once in a map"
      else go (k :: seen) rest

/-- A map from text keys, read through `OMap.ofPairs`, which refuses and names a duplicate. -/
def omap (fv : Json → Except String V) (j : Json) : Except String (OMap V) := do
  OMap.ofPairs (← list (pair str fv) j)

/-- A value tree. -/
def tree (j : Json) : Except String Tree := Tree.ofJson j

/-- An `active` toggle: `"absent"`, a boolean, or an object holding the literal under `invalid`. -/
def active (j : Json) : Except String Active :=
  match j with
  | .str "absent" => .ok .absent
  | .str s => .error s!"a toggle written as a string is \"absent\"; it is {s.quote}"
  | .bool b => .ok (.written b)
  | .obj _ => do
    let g ← members ["invalid"] [] j
    return .invalid (← field g "invalid" str)
  | _ => .error "a toggle is \"absent\", a boolean, or an object holding its literal under invalid"

/-- A provides bag, or any map of text. -/
def bag (j : Json) : Except String Bag := omap str j

/-- An inject mapping. -/
def mapping (j : Json) : Except String Mapping := omap bag j

/-- An inject pipe. -/
def pipe (j : Json) : Except String Pipe := do
  let g ← members ["env", "file", "arg", "additional", "all"] [] j
  return { env := ← field g "env" bag, file := ← field g "file" bag, arg := ← field g "arg" bag,
           additional := ← field g "additional" mapping, all := ← field g "all" bag }

/-- A verbose socket entry. -/
def verboseEntry (j : Json) : Except String VerboseEntry := do
  let g ← members ["target"] ["inject"] j
  return { target := ← field g "target" str, inject := ← opt g "inject" mapping }

/-- A socket: a target list or alias-keyed entries, exactly one. -/
def socket (j : Json) : Except String Socket := do
  let g ← members [] ["compact", "verbose"] j
  match ← opt g "compact" (list str), ← opt g "verbose" (omap verboseEntry) with
  | some ts, none => return .compact ts
  | none, some es => return .verbose es
  | _, _ => throw "a socket holds exactly one of compact and verbose"

/-- A dependency block. -/
def uses (j : Json) : Except String Uses := omap socket j

/-- One attachment's connection entries. -/
def featureUses (j : Json) : Except String FU := do
  let g ← members ["type", "instance", "surface", "uses"] [] j
  return { type := ← field g "type" str, instance_ := ← field g "instance" str,
           surface := ← field g "surface" str, uses := ← field g "uses" uses }

/-- A Release entry. -/
def releaseEntry (j : Json) : Except String ReleaseEntry := do
  let g ← members ["target", "creates"] [] j
  return { target := ← field g "target" str, creates := ← field g "creates" bool }

/-- A component's Release entries, by socket and then alias. -/
def releaseEntries (j : Json) : Except String (OMap (OMap ReleaseEntry)) := omap (omap releaseEntry) j

/-- One component's connection entries. -/
def connectionNode (j : Json) : Except String ConnectionNode := do
  let g ← members ["id", "prefix", "component", "attachments", "scope", "boundary", "release"] [] j
  return { id := ← field g "id" str, prefix_ := ← field g "prefix" str,
           component := ← field g "component" uses,
           attachments := ← field g "attachments" (list featureUses),
           scope := ← field g "scope" (list featureUses),
           boundary := ← field g "boundary" (list featureUses),
           release := ← field g "release" releaseEntries }

/-- One of the components a Component exports; a list written empty stays apart from none. -/
def exportedComponent (j : Json) : Except String ExportedComponent := do
  let g ← members [] ["provides"] j
  return { provides := ← opt g "provides" (list str) }

/-- Every connection entry the composition's edge pass reads. The layout leaves `exportedComponents`
out where no component's Component exports any. -/
def connections (j : Json) : Except String Connections := do
  let g ← members ["nodes", "exports", "pruned"] ["exportedComponents"] j
  return { nodes := ← field g "nodes" (list connectionNode),
           exports := ← field g "exports" (omap str), exportWriters := OMap.empty,
           pruned := ← field g "pruned" (list str),
           exportedComponents :=
             (← opt g "exportedComponents" (omap (omap exportedComponent))).getD OMap.empty }

/-- One entry of an inject block as written. -/
def injectEntry (j : Json) : Except String InjectEntry := do
  let g ← members ["in"] ["value", "from"] j
  return { in_ := ← field g "in" str, value := ← opt g "value" str, from_ := ← opt g "from" str }

/-- An inject block as written: by mechanism, each one's entries. -/
def injectBlock (j : Json) : Except String InjectBlock := omap (list injectEntry) j

/-- One attachment a document declares. -/
def attachment (j : Json) : Except String Attachment := do
  let g ← members ["type", "values", "inject", "uses"] [] j
  return { type := ← field g "type" str, values := ← field g "values" tree,
           inject := ← field g "inject" injectBlock, uses := ← field g "uses" uses }

/-- One attachment a connection carries. -/
def connectionAttachment (j : Json) : Except String ConnectionAttachment := do
  let g ← members ["socket", "alias", "slot", "type", "values"] [] j
  return { socket := ← field g "socket" str, alias := ← field g "alias" str,
           slot := ← field g "slot" str, type := ← field g "type" str,
           values := ← field g "values" tree }

/-- One component instance a document declares. -/
def componentDecl (j : Json) : Except String ComponentDecl := do
  let g ← members ["type", "active", "uses", "features", "connectionAttachments"] [] j
  return { type := ← field g "type" str, active := ← field g "active" active,
           uses := ← field g "uses" uses, features := ← field g "features" (omap attachment),
           connectionAttachments := ← field g "connectionAttachments" (list connectionAttachment) }

/-- A map of subsystems by name, in the order written, refusing a name written twice. -/
partial def subsystems (j : Json) : Except String (List (String × Subsystem)) := do
  let entries ← list (pair str subsystem) j
  refuseDuplicates (fun k => k.quote) entries
  return entries
where
  /-- One subsystem of a document. -/
  subsystem (j : Json) : Except String Subsystem := do
    let g ← members ["synthesized", "features", "components", "subsystems"] [] j
    return { synthesized := ← field g "synthesized" bool,
             features := ← field g "features" (omap attachment),
             components := ← field g "components" (omap componentDecl),
             subsystems := ← field g "subsystems" subsystems }

/-- One `aggregates` entry. -/
def moduleImport (j : Json) : Except String ModuleImport := do
  let g ← members ["type", "active"] [] j
  return { type := ← field g "type" str, active := ← field g "active" active }

/-- One Aggregate document flattening read. -/
def document (j : Json) : Except String Document := do
  let g ← members ["prefix", "type", "importedBy", "sourceFile", "exports", "subsystems",
    "imports"] [] j
  return { prefix_ := ← field g "prefix" str, type := ← field g "type" str,
           importedBy := ← field g "importedBy" str, sourceFile := ← field g "sourceFile" str,
           exports := ← field g "exports" (omap str), subsystems := ← field g "subsystems" subsystems,
           imports := ← field g "imports" (omap moduleImport) }

/-- One component flattening kept. -/
def flatNode (j : Json) : Except String FlatNode := do
  let g ← members ["id", "type", "subsystemPath", "synthesizedSubsystem", "source", "sourceFile",
    "scope"] [] j
  return { id := ← field g "id" str, type := ← field g "type" str,
           subsystemPath := ← field g "subsystemPath" str,
           synthesizedSubsystem := ← field g "synthesizedSubsystem" bool,
           source := ← field g "source" str, sourceFile := ← field g "sourceFile" str,
           scope := ← field g "scope" (list featureUses) }

/-- The composition flattening returned. -/
def flattened (j : Json) : Except String Flattened := do
  let g ← members ["nodes", "pruned", "declaring", "exports", "modules"] [] j
  return { nodes := ← field g "nodes" (list flatNode), pruned := ← field g "pruned" (list str),
           declaring := ← field g "declaring" (omap (list str)),
           exports := ← field g "exports" (omap str), modules := ← field g "modules" (omap str) }

/-- The documents flattening read, and what it built from them. -/
def composition (j : Json) : Except String Composition := do
  let g ← members ["documents"] ["flattened"] j
  return { documents := ← field g "documents" (list document),
           flattened := ← opt g "flattened" flattened }

/-- What a graph node is and where it was declared. -/
def identity (j : Json) : Except String Identity := do
  let g ← members ["type", "subsystemPath", "synthesizedSubsystem", "sourceFile"] [] j
  return { type := ← field g "type" str, subsystemPath := ← field g "subsystemPath" str,
           synthesizedSubsystem := ← field g "synthesizedSubsystem" bool,
           sourceFile := ← field g "sourceFile" str }

/-- One edge. -/
def edge (j : Json) : Except String Edge := do
  let g ← members ["source", "target", "authoredTarget", "addressedTarget", "socket", "alias",
    "originFeature", "originFeatureInstance", "originSurface", "originRelease"]
    ["exportedComponent", "inject"] j
  return { source := ← field g "source" str, target := ← field g "target" str,
           authoredTarget := ← field g "authoredTarget" str,
           addressedTarget := ← field g "addressedTarget" str,
           exportedComponent := ← opt g "exportedComponent" str,
           socket := ← field g "socket" str, alias := ← field g "alias" str,
           originFeature := ← field g "originFeature" str,
           originFeatureInstance := ← field g "originFeatureInstance" str,
           originSurface := ← field g "originSurface" str,
           originRelease := ← field g "originRelease" bool, inject := ← opt g "inject" mapping }

/-- One authored node. -/
def authoredNode (j : Json) : Except String AuthoredNode := do
  let g ← members ["id", "active"] [] j
  return { id := ← field g "id" str, active := ← field g "active" bool }

/-- The node set. -/
def nodes (j : Json) : Except String Nodes := do
  let g ← members [] ["authored", "ir", "identities"] j
  return { authored := ← opt g "authored" (list authoredNode), ir := ← opt g "ir" (list str),
           identities := ← opt g "identities" (omap identity) }

/-- One entry of a component's own injection block: exactly one of `from` and `value`. -/
def selfEntry (j : Json) : Except String SelfEntry := do
  let g ← members [] ["from", "value"] j
  match ← opt g "from" str, ← opt g "value" str with
  | some k, none => return .from_ k
  | none, some t => return .value t
  | _, _ => throw "a self-inject entry holds exactly one of from and value"

/-- One attachment's inject block. -/
def attachmentInjectBlock (j : Json) : Except String AttachmentInjectBlock := do
  let g ← members ["attachment", "mapping"] ["provides"] j
  return { attachment := ← field g "attachment" str, mapping := ← field g "mapping" mapping,
           provides := ← opt g "provides" bag }

/-- A node's pipes at each stage. -/
def nodePipes (j : Json) : Except String NodePipes := do
  let g ← members [] ["self", "edges", "attachments"] j
  return { self := ← opt g "self" pipe, edges := ← opt g "edges" pipe,
           attachments := ← opt g "attachments" pipe }

/-- One connection as a node's templates read it. -/
def usesEntry (j : Json) : Except String UsesEntry := do
  let g ← members ["target", "socket", "provides"] ["exportedComponent"] j
  return { target := ← field g "target" str, socket := ← field g "socket" str,
           exportedComponent := ← opt g "exportedComponent" str,
           provides := ← field g "provides" bag }

/-- A placeholder's coordinates, `[source, target, socket, providesKey]`. -/
def linkKey (j : Json) : Except String LinkKey := do
  match ← list str j with
  | [s, t, k, p] => return { source := s, target := t, socket := k, providesKey := p }
  | l => throw s!"a coordinate array holds {l.length} elements; it holds 4"

/-- Writes a link key as the layout does, for a refusal that names it. -/
def showLinkKey (k : LinkKey) : String :=
  (Lean.toJson [k.source, k.target, k.socket, k.providesKey]).compress

/-- A node's pipe around the stamp. -/
def stamp (j : Json) : Except String Stamp := do
  let g ← members ["before", "after", "firing", "placeholders"] [] j
  let placeholders ← field g "placeholders" (list (pair linkKey str))
  refuseDuplicates showLinkKey placeholders
  return { before := ← field g "before" pipe, after := ← field g "after" pipe,
           firing := ← field g "firing" (list nat), placeholders := placeholders }

/-- A producer, by the coordinates its kind carries. -/
partial def producer (j : Json) : Except String Producer := do
  let kind ← at_ "kind" (str (← j.getObjVal? "kind"))
  match kind with
  | "component" | "feature" =>
    let g ← members ["kind", "name", "scope"] [] j
    let name ← field g "name" str
    let scope ← field g "scope" str
    return if kind == "component" then .component name scope else .feature name scope
  | "assembly" =>
    let g ← members ["kind", "provider", "boundaries"] [] j
    return .assembly (← field g "provider" str) (← field g "boundaries" (list str))
  | "boundary-file" =>
    let g ← members ["kind", "contributors"] [] j
    return .boundaryFile (← field g "contributors" (list producer))
  | other => throw s!"a producer of kind {other.quote} has no coordinates in the record"

/-- A pair of coordinates. -/
def couple (j : Json) : Except String (String × String) := do
  match ← list str j with
  | [a, b] => return (a, b)
  | l => throw s!"a coordinate array holds {l.length} elements; it holds 2"

/-- The producers the build's declarations admit. -/
def producerUniverse (j : Json) : Except String Universe := do
  let g ← members ["recipes", "featureRecipes", "boundaryFeatures", "assemblies"] [] j
  return { recipes := ← field g "recipes" (list str),
           featureRecipes := ← field g "featureRecipes" (list couple),
           boundaryFeatures := ← field g "boundaryFeatures" (list couple),
           assemblies := ← field g "assemblies" (omap (list str)) }

/-- Where the output files came from. -/
def outputs (j : Json) : Except String Outputs := do
  let g ← members [] ["paths", "beforeLink", "universe"] j
  return { paths := ← opt g "paths" (omap (list producer)),
           beforeLink := ← opt g "beforeLink" (list str),
           universe_ := ← opt g "universe" producerUniverse }

/-- A whole number. -/
def int (j : Json) : Except String Int := j.getInt?

/-- A scope: two whole numbers, `[authority, reach]`. -/
def contributionScope (j : Json) : Except String ContributionScope := do
  match ← list int j with
  | [a, r] => return { authority := a, reach := r }
  | l => throw s!"a scope holds {l.length} numbers; it is written as [authority, reach]"

/-- A contribution's source: `"explicit"`, or the object naming the expansion it came from. -/
def contributionSource (j : Json) : Except String ContributionSource :=
  match j with
  | .str "explicit" => .ok .explicit
  | .str s => .error s!"a source written as a string is \"explicit\"; it is {s.quote}"
  | .obj _ => do
    let g ← members ["side", "key", "source"] [] j
    return .expansion (← field g "side" str) (← field g "key" str) (← field g "source" str)
  | _ => .error "a source is \"explicit\" or an object holding side, key and source"

/-- One contribution `mergeContribution` receives. -/
def contribution (j : Json) : Except String Contribution := do
  let g ← members ["surface", "name", "type", "values", "infra", "inject", "source", "scope"] [] j
  return { surface := ← field g "surface" str, name := ← field g "name" str,
           type := ← field g "type" str, values := ← field g "values" tree,
           infra := ← field g "infra" tree, inject := ← field g "inject" mapping,
           source := ← field g "source" contributionSource,
           scope := ← field g "scope" contributionScope }

/-- A leaf's provenance, with the one it replaced where there is one. -/
partial def provenance (j : Json) : Except String Provenance := do
  let g ← members ["origin", "side", "annotationKey", "annotationSource"] ["overridden"] j
  return { origin := ← field g "origin" str, side := ← field g "side" str,
           annotationKey := ← field g "annotationKey" str,
           annotationSource := ← field g "annotationSource" str,
           overridden := ← opt g "overridden" provenance }

/-- One attachment the cascade built. -/
def cascadeEntry (j : Json) : Except String CascadeEntry := do
  let g ← members ["type", "values", "infra", "inject", "valuesProvenance", "infraProvenance",
    "origin", "annotationKey", "annotationSource"] [] j
  return { type := ← field g "type" str, values := ← field g "values" tree,
           infra := ← field g "infra" tree, inject := ← field g "inject" mapping,
           valuesProvenance := ← field g "valuesProvenance" (omap provenance),
           infraProvenance := ← field g "infraProvenance" (omap provenance),
           origin := ← field g "origin" str, annotationKey := ← field g "annotationKey" str,
           annotationSource := ← field g "annotationSource" str }

/-- What the cascade did for one component. -/
def cascadeNode (j : Json) : Except String CascadeNode := do
  let g ← members ["boundaryPath", "contributions", "attachments", "order"] [] j
  return { boundaryPath := ← field g "boundaryPath" str,
           contributions := ← field g "contributions" (list contribution),
           attachments := ← field g "attachments" (omap cascadeEntry),
           order := ← field g "order" (list str) }

/-- The defaults a Feature type contributes. -/
def featureDefaults (j : Json) : Except String FeatureDefaults := do
  let g ← members ["values", "infra"] [] j
  return { values := ← field g "values" tree, infra := ← field g "infra" tree }

/-- A side-table key, `[path, component, name]`. -/
def provenanceKey (j : Json) : Except String ProvenanceKey := do
  match ← list str j with
  | [p, c, n] => return { path := p, component := c, name := n }
  | l => throw s!"a side-table key holds {l.length} elements; it holds 3"

/-- Writes a side-table key as the layout does, for a refusal that names it. -/
def showProvenanceKey (k : ProvenanceKey) : String :=
  (Lean.toJson [k.path, k.component, k.name]).compress

/-- Where an attachment was declared. -/
def attachmentSite (j : Json) : Except String AttachmentSite := do
  let g ← members ["document", "scopePath", "component", "componentKeys", "socket", "alias", "name",
    "annotation", "sourceFile"] [] j
  return { document := ← field g "document" str, scopePath := ← field g "scopePath" str,
           component := ← field g "component" str,
           componentKeys := ← field g "componentKeys" (list str),
           socket := ← field g "socket" str, alias := ← field g "alias" str,
           name := ← field g "name" str, annotation := ← field g "annotation" str,
           sourceFile := ← field g "sourceFile" str }

/-- One side-table entry. -/
def provenanceRecord (j : Json) : Except String ProvenanceRecord := do
  let g ← members ["annotationKey", "annotationSource", "site"] [] j
  return { annotationKey := ← field g "annotationKey" str,
           annotationSource := ← field g "annotationSource" str,
           site := ← field g "site" attachmentSite }

/-- The side table: entries by key, in the order written, refusing a key written twice. -/
def sideTable (j : Json) : Except String (List (ProvenanceKey × ProvenanceRecord)) := do
  let entries ← list (pair provenanceKey provenanceRecord) j
  refuseDuplicates showProvenanceKey entries
  return entries

/-- A Feature the Release declares for every component under a boundary. -/
def boundaryAttachment (j : Json) : Except String BoundaryAttachment := do
  let g ← members ["type", "infra", "uses"] [] j
  return { type := ← field g "type" str, infra := ← field g "infra" tree,
           uses := ← field g "uses" uses }

/-- A Feature the Release declares for a component. -/
def releaseAttachment (j : Json) : Except String ReleaseAttachment := do
  let g ← members ["type", "infra", "uses"] [] j
  return { type := ← field g "type" str, infra := ← field g "infra" tree,
           uses := ← field g "uses" uses }

/-- An attachment the Release declares on a component's connection. -/
def releaseConnectionAttachment (j : Json) : Except String ReleaseConnectionAttachment := do
  let g ← members ["socket", "alias", "slot", "type", "infra"] [] j
  return { socket := ← field g "socket" str, alias := ← field g "alias" str,
           slot := ← field g "slot" str, type := ← field g "type" str,
           infra := ← field g "infra" tree }

/-- What the Release declares for one component. -/
def boundaryComponent (j : Json) : Except String BoundaryComponent := do
  let g ← members ["features", "connectionAttachments", "uses"] [] j
  return { features := ← field g "features" (omap releaseAttachment),
           connectionAttachments :=
             ← field g "connectionAttachments" (list releaseConnectionAttachment),
           uses := ← field g "uses" releaseEntries }

/-- A map of boundaries by name, in the order written, refusing a name written twice. -/
partial def boundaries (j : Json) : Except String (List (String × Boundary)) := do
  let entries ← list (pair str boundary) j
  refuseDuplicates (fun k => k.quote) entries
  return entries
where
  /-- One boundary of the Release. -/
  boundary (j : Json) : Except String Boundary := do
    let g ← members ["synthesized", "features", "components", "boundaries"] [] j
    return { synthesized := ← field g "synthesized" bool,
             features := ← field g "features" (omap boundaryAttachment),
             components := ← field g "components" (omap boundaryComponent),
             boundaries := ← field g "boundaries" boundaries }

/-- The boundary tree the cascade reads. -/
def releaseTree (j : Json) : Except String ReleaseTree := do
  let g ← members ["boundaries"] [] j
  return { boundaries := ← field g "boundaries" boundaries }

/-- The pre-expansion names: each coordinate pair with the attachment names it held, refusing a
pair written twice. -/
def beforeExpansion (j : Json) : Except String (List ((String × String) × List String)) := do
  let entries ← list (pair couple (list str)) j
  refuseDuplicates (fun (a, b) => (Lean.toJson [a, b]).compress) entries
  return entries

/-- An edge position and its bag, each position once across the list. -/
def augment (j : Json) : Except String (List (Nat × Bag)) := do
  let entries ← list (pair nat bag) j
  refuseDuplicates toString entries
  return entries

end RecordReader

open RecordReader in
/-- Reads one capture record. It refuses what `diffcapture.DecodeRecord` refuses: another `format`,
a `null`, a member the layout does not define, a key written twice, and a socket, self-inject entry
or producer of a shape the record does not write. -/
def decodeRecord (j : Json) : Except String Record := do
  noNull j
  let g ← members ["format", "id"] ["nodes", "connections", "composition", "beforeExpansion",
    "placement", "release", "sideTable", "defaults", "cascade", "topologyEdges",
    "irEdges", "provides", "declared", "augment", "selfInject", "attachmentInject", "pipes", "uses",
    "stamp", "outputs"] j
  let format ← field g "format" nat
  if format != 1 then
    throw s!"the record is in format {format}; this reader reads format 1"
  return { id := ← field g "id" str, nodes := ← opt g "nodes" nodes,
           connections := ← opt g "connections" connections,
           composition := ← opt g "composition" composition,
           beforeExpansion := ← opt g "beforeExpansion" beforeExpansion,
           placement := ← opt g "placement" (omap str),
           release := ← opt g "release" releaseTree,
           sideTable := ← opt g "sideTable" sideTable,
           defaults := ← opt g "defaults" (omap featureDefaults),
           cascade := ← opt g "cascade" (omap cascadeNode),
           topologyEdges := ← opt g "topologyEdges" (list edge),
           irEdges := ← opt g "irEdges" (list edge),
           provides := ← opt g "provides" (omap bag),
           declared := ← opt g "declared" (omap (list str)),
           augment := ← opt g "augment" augment,
           selfInject := ← opt g "selfInject" (omap (omap (omap selfEntry))),
           attachmentInject := ← opt g "attachmentInject" (omap (list attachmentInjectBlock)),
           pipes := ← opt g "pipes" (omap nodePipes),
           uses := ← opt g "uses" (omap (omap usesEntry)),
           stamp := ← opt g "stamp" (omap stamp),
           outputs := ← opt g "outputs" outputs }

/-- Reads one line of a records file: parses the JSON, then decodes it. -/
def parseRecord (line : String) : Except String Record := do
  decodeRecord (← Json.parse line)

/-! ## Build-time checks

Each check decodes a literal record when the library builds, so a reader that stops refusing,
or stops telling an absent section from an empty one, fails the build. -/

namespace RecordCheck

/-- Whether decoding the text is refused with a message containing `needle`. -/
private def refusedWith (s needle : String) : Bool :=
  match parseRecord s with
  | .ok _ => false
  | .error msg => (msg.splitOn needle).length > 1

/-- Decodes the text and applies `f`; `false` where it is refused. -/
private def holds (s : String) (f : Record → Bool) : Bool :=
  match parseRecord s with
  | .ok r => f r
  | .error _ => false

/-- A format-1 record with the given members after its `id`. -/
private def withMembers (members : String) : String :=
  "{\"format\":1,\"id\":\"r\"" ++ members ++ "}"

/-- A pipe holding no key under any mechanism. -/
private def emptyPipe : String :=
  r#"{"env":[],"file":[],"arg":[],"additional":[],"all":[]}"#

/-- The keys of a node's bag in the record's provides section. -/
private def bagKeys (r : Record) (node : String) : Option (List String) :=
  r.provides.bind fun p => (p.get? node).map OMap.keys

/-- The `self` pipe of a node's pipes. -/
private def selfPipe (r : Record) (node : String) : Option Pipe :=
  r.pipes.bind fun p => (p.get? node).bind NodePipes.self

-- The empty key, `/`, `~`, `.` and a non-ASCII key decode intact, in the order written.
#guard holds (withMembers
    r#","provides":[["",[["/","1"],["~","2"],[".","3"],["é","4"],["","5"]]]]"#) fun r =>
  bagKeys r "" == some ["/", "~", ".", "é", ""] &&
    (r.provides.bind fun p => (p.get? "").bind (·.get? "é")) == some "4"
#guard holds (withMembers
    r#","provides":[["é",[]],["/",[]],["~",[]],[".",[]],["",[]]]"#) fun r =>
  (r.provides.map OMap.keys) == some ["é", "/", "~", ".", ""]
#guard holds (withMembers
    r#","uses":[["",[["/",{"target":"~","socket":".","provides":[["é","x"]]}]]]]"#) fun r =>
  (r.uses.bind fun u => (u.get? "").bind (·.get? "/")).map (fun e => (e.target, e.socket)) ==
    some ("~", ".")

-- A key written twice is refused, and named, in a bag, among the nodes, and as an edge position
-- or a placeholder's coordinates.
#guard refusedWith (withMembers r#","provides":[["n",[["a","1"],["a","2"]]]]"#) r#"duplicate key "a""#
#guard refusedWith (withMembers r#","provides":[["n",[]],["n",[]]]"#) r#"duplicate key "n""#
#guard refusedWith (withMembers r#","augment":[[2,[]],[2,[]]]"#) "duplicate key 2"
#guard refusedWith (withMembers
    ("," ++ r#""stamp":[["n",{"before":"# ++ emptyPipe ++ r#","after":"# ++ emptyPipe ++
      r#","firing":[],"placeholders":[[["a","b","c","d"],"x"],[["a","b","c","d"],"y"]]}]]"#))
    r#"duplicate key ["a","b","c","d"]"#
#guard refusedWith r#"{"format":1,"id":"r","id":"s"}"# "duplicate object key"

-- Another format, a missing or a fractional one, a null, a member the layout does not define, and
-- a pair of any length but two are refused.
#guard refusedWith r#"{"format":2,"id":"r"}"# "format 2"
#guard refusedWith r#"{"id":"r"}"# "format"
#guard refusedWith r#"{"format":1.5,"id":"r"}"# "format"
#guard refusedWith (withMembers r#","provides":null"#) "null"
#guard refusedWith (withMembers r#","verdict":[]"#) "\"verdict\""
#guard refusedWith (withMembers r#","provides":[["n",[["a","1","2"]]]]"#) "3 elements"

-- An absent section is not an empty one.
#guard holds (withMembers "") fun r =>
  r.provides.isNone && r.declared.isNone && r.pipes.isNone && r.outputs.isNone
#guard holds (withMembers r#","provides":[],"declared":[],"pipes":[],"outputs":{}"#) fun r =>
  r.provides.map OMap.keys == some [] && r.declared.map OMap.keys == some [] &&
    r.pipes.map OMap.keys == some [] && r.outputs.isSome
#guard holds (withMembers r#","nodes":{}"#) fun r =>
  r.nodes.any (fun n => n.authored.isNone && n.ir.isNone)
#guard holds (withMembers r#","nodes":{"authored":[],"ir":[]}"#) fun r =>
  r.nodes.any (fun n => n.authored.map List.length == some 0 && n.ir.map List.length == some 0)

-- A node with no provides entry is not a node with an empty bag.
#guard holds (withMembers r#","provides":[["a",[]]]"#) fun r =>
  bagKeys r "a" == some [] && bagKeys r "b" == none

-- A node with no declared entry is not narrowed; one with an empty set declares no key.
#guard holds (withMembers r#","declared":[["a",[]],["b",["k"]]]"#) fun r =>
  (r.declared.bind (·.get? "a")) == some [] && (r.declared.bind (·.get? "b")) == some ["k"] &&
    (r.declared.bind (·.get? "c")) == none

-- A custom mechanism present and empty is not one absent, and the pipe's own order is kept.
#guard holds (withMembers
    ("," ++ r#""pipes":[["n",{"self":{"env":[],"file":[],"arg":[],"additional":[["zeta",[]],["alpha",[["k","v"]]]],"all":[]}}]]"#))
  fun r =>
    (selfPipe r "n").map (fun p => p.additional.keys) == some ["zeta", "alpha"] &&
    ((selfPipe r "n").bind (fun p => p.additional.get? "zeta")).map OMap.keys == some [] &&
    ((selfPipe r "n").bind (fun p => p.additional.get? "beta")).isNone
#guard holds (withMembers ("," ++ r#""pipes":[["n",{"self":"# ++ emptyPipe ++ "}]]")) fun r =>
  (selfPipe r "n").map (fun p => p.additional.keys) == some [] &&
    (r.pipes.bind fun p => (p.get? "n").map (fun n => n.edges.isNone && n.attachments.isNone)) == some true

-- Attachment provides never evaluated are not provides evaluated to no key.
#guard holds (withMembers
    r#","attachmentInject":[["n",[{"attachment":"a","mapping":[]},{"attachment":"b","mapping":[],"provides":[]}]]]"#)
  fun r =>
    match r.attachmentInject.bind (·.get? "n") with
    | some [x, y] => x.provides.isNone && y.provides.map OMap.keys == some []
    | _ => false

-- An edge with no inject mapping is not an edge with an empty one.
private def edgeJson (inject : String) : String :=
  r#"{"source":"a","target":"b","authoredTarget":"","addressedTarget":"","socket":"s","alias":"","originFeature":"","originFeatureInstance":"","originSurface":"","originRelease":false"# ++ inject ++ "}"
#guard holds (withMembers ("," ++ r#""topologyEdges":["# ++ edgeJson "" ++ "," ++ edgeJson r#","inject":[]"# ++ "]")) fun r =>
  match r.topologyEdges with
  | some [x, y] => x.inject.isNone && y.inject.map OMap.keys == some []
  | _ => false

-- An edge reaching a component its target exports is not an edge reaching the whole component.
#guard holds (withMembers ("," ++ r#""topologyEdges":["# ++ edgeJson "" ++ "," ++
    edgeJson r#","exportedComponent":"api""# ++ "]")) fun r =>
  (r.topologyEdges.map fun es => es.map (·.exportedComponent)) == some [none, some "api"]

/-- A record whose connections hold no component and the given `exportedComponents` text. -/
private def withExported (text : String) : String :=
  withMembers (r#","connections":{"nodes":[],"exports":[],"pruned":[],"exportedComponents":"# ++ text ++ "}")

-- An exported component with no list of keys is not one whose list is empty; the names keep the
-- order written, and one written twice is refused and named, as is a component written twice.
#guard holds (withExported r#"[["dify",[["web",{}],["api",{"provides":["host"]}],["jobs",{"provides":[]}]]]]"#)
  fun r => (r.connections.bind (·.exportedComponents.get? "dify")).map (·.entries) ==
    some [("web", ⟨none⟩), ("api", ⟨some ["host"]⟩), ("jobs", ⟨some []⟩)]
#guard refusedWith (withExported r#"[["dify",[["api",{}],["api",{}]]]]"#) r#"duplicate key "api""#
#guard refusedWith (withExported r#"[["dify",[]],["dify",[]]]"#) r#"duplicate key "dify""#
#guard refusedWith (withExported r#"[["dify",[["api",{"provides":null}]]]]"#) "null"
#guard refusedWith (withExported r#"[["dify",[["api",{"description":"x"}]]]]"#) "description"
-- A record leaving the member out holds none.
#guard holds (withMembers r#","connections":{"nodes":[],"exports":[],"pruned":[]}"#) fun r =>
  (r.connections.map fun c => c.exportedComponents.keys) == some []

-- A socket holds exactly one form, a self-inject entry exactly one half, and a producer a kind the
-- record names.
#guard refusedWith (withMembers
    r#","connections":{"nodes":[{"id":"n","prefix":"","component":[["s",{"compact":[],"verbose":[]}]],"attachments":[],"scope":[],"boundary":[],"release":[]}],"exports":[],"pruned":[]}"#)
  "exactly one"
#guard refusedWith (withMembers r#","selfInject":[["n",[["env",[["K",{"from":"a","value":"b"}]]]]]]"#) "exactly one"
#guard refusedWith (withMembers r#","selfInject":[["n",[["env",[["K",{}]]]]]]"#) "exactly one"
#guard refusedWith (withMembers r#","outputs":{"paths":[["p",[{"kind":"widget"}]]]}"#) "widget"

-- All four producer kinds decode, a boundary file with its contributors.
#guard holds (withMembers
    r#","outputs":{"paths":[["p",[{"kind":"component","name":"n","scope":""},{"kind":"feature","name":"f","scope":"b"},{"kind":"assembly","provider":"x","boundaries":["b"]},{"kind":"boundary-file","contributors":[{"kind":"component","name":"c","scope":"a"}]}]],["q",[]]],"beforeLink":[],"universe":{"recipes":[],"featureRecipes":[["n","a"]],"boundaryFeatures":[],"assemblies":[["x",["b"]]]}}"#)
  fun r =>
    match r.outputs with
    | some o =>
      (match o.paths.bind (·.get? "p") with
       | some [.component "n" "", .feature "f" "b", .assembly "x" ["b"],
               .boundaryFile [.component "c" "a"]] => true
       | _ => false) &&
      (o.paths.bind (·.get? "q")).map List.length == some 0 &&
      o.beforeLink.map List.length == some 0 && o.universe_.isSome
    | none => false

/-! ### The composition section -/

/-- An attachment as the layout writes it, with the given `values` tree and `inject` block. -/
private def attJson (values inject : String) : String :=
  r#"{"type":"t","values":"# ++ values ++ r#","inject":"# ++ inject ++ r#","uses":[]}"#

/-- A component with the given toggle and attachments. -/
private def compJson (active features : String) : String :=
  r#"{"type":"c","active":"# ++ active ++ r#","uses":[],"features":"# ++ features ++
    r#","connectionAttachments":[]}"#

/-- A subsystem with the given attachments, components and nested subsystems. -/
private def subJson (features components subs : String) : String :=
  r#"{"synthesized":false,"features":"# ++ features ++ r#","components":"# ++ components ++
    r#","subsystems":"# ++ subs ++ "}"

/-- A document whose subsystems and imports are the given text. -/
private def docJson (subs imports : String) : String :=
  r#"{"prefix":"","type":"","importedBy":"","sourceFile":"","exports":[],"subsystems":"# ++ subs ++
    r#","imports":"# ++ imports ++ "}"

/-- A record holding the given documents and no flattened composition. -/
private def withDocs (docs : String) : String :=
  withMembers (r#","composition":{"documents":["# ++ docs ++ "]}")

/-- A record whose one document holds one subsystem `s` with the given attachment. -/
private def withAtt (att : String) : String :=
  withDocs (docJson ("[[\"s\"," ++ subJson ("[[\"a\"," ++ att ++ "]]") "[]" "[]" ++ "]]") "[]")

/-- The attachment `a` of the subsystem `s` of the record's first document. -/
private def theAtt (r : Record) : Option Attachment :=
  r.composition.bind fun c => c.documents.head?.bind fun d =>
    (List.lookup "s" d.subsystems).bind fun s => s.features.get? "a"

/-- The toggle of the component `n` of the subsystem `s` of the record's first document. -/
private def theActive (r : Record) : Option Active :=
  r.composition.bind fun c => c.documents.head?.bind fun d =>
    (List.lookup "s" d.subsystems).bind fun s => (s.components.get? "n").map ComponentDecl.active

private def withComp (active : String) : String :=
  withDocs (docJson ("[[\"s\"," ++ subJson "[]" ("[[\"n\"," ++ compJson active "[]" ++ "]]") "[]" ++
    "]]") "[]")

-- The stress keys inside a tree decode intact, in the order written, nested and as leaves; the
-- empty mapping is a mapping and not a leaf.
#guard holds (withAtt (attJson
    r#"[["",[["/",{"leaf":1}],["~",{"leaf":"x"}]]],[".",{"leaf":[1,"a"]}],["é",[]],["a.b",{"leaf":{"k":2}}]]"# "[]"))
  fun r => (theAtt r).map (fun a => a.values.keys) == some ["", ".", "é", "a.b"] &&
    (theAtt r).any fun a => match a.values with
      | .mapping [("", .mapping [("/", .leaf _), ("~", .leaf _)]), (".", .leaf _), ("é", .mapping []),
          ("a.b", .leaf _)] => true
      | _ => false

-- A leaf's value may be null, a scalar, a list or an object; a null anywhere else is refused.
#guard holds (withAtt (attJson r#"[["a",{"leaf":null}],["b",{"leaf":[null,{"x":null}]}],["c",{"leaf":false}]]"# "[]"))
  fun r => (theAtt r).any fun a => match a.values with
    | .mapping [("a", .leaf .null), ("b", .leaf _), ("c", .leaf (.bool false))] => true
    | _ => false
#guard refusedWith (withAtt (attJson "null" "[]")) "null"
#guard refusedWith (withDocs (docJson "[]" "[]" |>.replace "\"sourceFile\":\"\"" "\"sourceFile\":null")) "null"
#guard refusedWith (withAtt (attJson r#"[["a",{"leaf":1}]]"# "[]" |>.replace "\"type\":\"t\"" "\"type\":null"))
  "null"

-- A key written twice in a tree is refused and named, at the top and nested; a leaf holds its value
-- under `leaf` alone.
#guard refusedWith (withAtt (attJson r#"[["a",{"leaf":1}],["a",[]]]"# "[]")) r#"duplicate key "a""#
#guard refusedWith (withAtt (attJson r#"[["m",[["k",[]],["k",[]]]]]"# "[]")) r#"duplicate key "k""#
#guard refusedWith (withAtt (attJson r#"[["a",{"leaf":1,"other":2}]]"# "[]")) "leaf"
#guard refusedWith (withAtt (attJson r#"[["a",{}]]"# "[]")) "leaf"
#guard refusedWith (withAtt (attJson r#"[["a",7]]"# "[]")) "mapping"

-- An empty tree is an empty mapping; the attachment's other members are required.
#guard holds (withAtt (attJson "[]" "[]")) fun r =>
  (theAtt r).any fun a => a.values.keys == [] && a.inject.keys == [] && a.uses.keys == []
#guard refusedWith (withAtt r#"{"type":"t","inject":[],"uses":[]}"#) "values"

-- A key written twice among a document's subsystems, its components, its imports or its attachments
-- is refused and named.
#guard refusedWith (withDocs (docJson
    ("[[\"s\"," ++ subJson "[]" "[]" "[]" ++ "],[\"s\"," ++ subJson "[]" "[]" "[]" ++ "]]") "[]"))
  r#"duplicate key "s""#
#guard refusedWith (withDocs (docJson
    ("[[\"s\"," ++ subJson "[]" "[]" ("[[\"u\"," ++ subJson "[]" "[]" "[]" ++ "],[\"u\"," ++
      subJson "[]" "[]" "[]" ++ "]]") ++ "]]") "[]"))
  r#"duplicate key "u""#
#guard refusedWith (withDocs (docJson "[]" r#"[["m",{"type":"t","active":"absent"}],["m",{"type":"t","active":"absent"}]]"#))
  r#"duplicate key "m""#
#guard refusedWith (withDocs (docJson
    ("[[\"s\"," ++ subJson ("[[\"a\"," ++ attJson "[]" "[]" ++ "],[\"a\"," ++ attJson "[]" "[]" ++ "]]")
      "[]" "[]" ++ "]]") "[]")) r#"duplicate key "a""#

-- Each of the four `active` forms decodes; another string, and an object without `invalid`, are
-- refused.
#guard holds (withComp r#""absent""#) fun r => theActive r == some .absent
#guard holds (withComp "true") fun r => theActive r == some (.written true)
#guard holds (withComp "false") fun r => theActive r == some (.written false)
#guard holds (withComp r#"{"invalid":"maybe"}"#) fun r => theActive r == some (.invalid "maybe")
#guard refusedWith (withComp r#""yes""#) "absent"
#guard refusedWith (withComp r#"{"value":true}"#) "\"value\""
#guard refusedWith (withComp r#"{}"#) "invalid"
#guard refusedWith (withComp "1") "active"

-- An inject block is the block as written: a repeated `in` stays two entries, a mechanism with no
-- entry stays, an entry may hold `value`, `from`, both or neither, and a mechanism written twice is
-- refused.
#guard holds (withAtt (attJson "[]"
    r#"[["env",[{"in":"A","value":"x"},{"in":"A","from":"k"}]],["empty",[]],["file",[{"in":"B","value":"v","from":"k"},{"in":"C"}]]]"#))
  fun r => (theAtt r).any fun a =>
    a.inject.keys == ["env", "empty", "file"] &&
    a.inject.get? "env" == some [⟨"A", some "x", none⟩, ⟨"A", none, some "k"⟩] &&
    a.inject.get? "empty" == some [] &&
    a.inject.get? "file" == some [⟨"B", some "v", some "k"⟩, ⟨"C", none, none⟩]
#guard refusedWith (withAtt (attJson "[]" r#"[["env",[]],["env",[]]]"#)) r#"duplicate key "env""#
#guard refusedWith (withAtt (attJson "[]" r#"[["env",[{"value":"x"}]]]"#)) "in"
#guard refusedWith (withAtt (attJson "[]" r#"[["env",[{"in":"A","extra":"x"}]]]"#)) "extra"

-- A composition with no flattened result is not one with an empty result; a flattened result reads
-- every member, and a node's scope is a list of connection entries.
#guard holds (withDocs (docJson "[]" "[]")) fun r =>
  r.composition.any fun c => c.documents.length == 1 && c.flattened.isNone
#guard holds (withMembers r#","composition":{"documents":[]}"#) fun r =>
  r.composition.any fun c => c.documents.isEmpty && c.flattened.isNone
#guard holds (withMembers r#","composition":{"documents":[],"flattened":{"nodes":[],"pruned":[],"declaring":[],"exports":[],"modules":[]}}"#)
  fun r => r.composition.any fun c => c.flattened.any fun f =>
    f.nodes.isEmpty && f.pruned.isEmpty && f.declaring.keys == [] && f.exports.keys == [] &&
      f.modules.keys == []
#guard holds (withMembers
    r#","composition":{"documents":[],"flattened":{"nodes":[{"id":"m/a","type":"c","subsystemPath":"s","synthesizedSubsystem":true,"source":"m","sourceFile":"f.yaml","scope":[{"type":"t","instance":"i","surface":"x","uses":[]}]}],"pruned":["m/b"],"declaring":[["m/a",["s","u"]]],"exports":[["e","m/a"]],"modules":[["m","f.yaml"]]}}"#)
  fun r => r.composition.any fun c => c.flattened.any fun f =>
    (f.nodes.map fun n => (n.id, n.subsystemPath, n.synthesizedSubsystem, n.source, n.sourceFile,
      n.scope.length)) == [("m/a", "s", true, "m", "f.yaml", 1)] &&
    f.pruned == ["m/b"] && f.declaring.get? "m/a" == some ["s", "u"] &&
    f.exports.get? "e" == some "m/a" && f.modules.get? "m" == some "f.yaml"
#guard refusedWith (withMembers r#","composition":{"documents":[],"extra":1}"#) "extra"
#guard refusedWith (withMembers r#","composition":{"flattened":null}"#) "null"
#guard refusedWith (withMembers
    r#","composition":{"documents":[],"flattened":{"nodes":[],"pruned":[],"declaring":[["a",[]],["a",[]]],"exports":[],"modules":[]}}"#)
  r#"duplicate key "a""#

-- The graph's identities are absent where not recorded and an empty list where recorded empty.
#guard holds (withMembers r#","nodes":{"identities":[["a",{"type":"c","subsystemPath":"s","synthesizedSubsystem":false,"sourceFile":"f"}],["b",{"type":"d","subsystemPath":"","synthesizedSubsystem":true,"sourceFile":""}]]}"#)
  fun r => (r.nodes.bind (·.identities)).map (fun m => m.keys) == some ["a", "b"] &&
    ((r.nodes.bind (·.identities)).bind (·.get? "b")).map (fun i => (i.type, i.synthesizedSubsystem)) ==
      some ("d", true)
#guard holds (withMembers r#","nodes":{"identities":[]}"#) fun r =>
  (r.nodes.bind (·.identities)).map (fun m => m.keys) == some []
#guard holds (withMembers r#","nodes":{}"#) fun r => (r.nodes.bind (·.identities)).isNone
#guard refusedWith (withMembers r#","nodes":{"identities":[["a",{"type":"c"}]]}"#) "subsystemPath"
#guard refusedWith (withMembers r#","nodes":{"identities":[["a",{"type":"c","subsystemPath":"s","synthesizedSubsystem":false,"sourceFile":"f"}],["a",{"type":"c","subsystemPath":"s","synthesizedSubsystem":false,"sourceFile":"f"}]]}"#)
  r#"duplicate key "a""#


/-! ### The cascade sections -/

/-- A provenance with the given `overridden` member text (empty for none). -/
private def provJson (overridden : String) : String :=
  "{\"origin\":\"o\",\"side\":\"\",\"annotationKey\":\"\",\"annotationSource\":\"\"" ++ overridden ++ "}"

/-- A contribution with the given `source` and `scope` text. -/
private def contribJson (source scope : String) : String :=
  r#"{"surface":"s","name":"a","type":"t","values":[],"infra":[],"inject":[],"source":"# ++ source ++
    r#","scope":"# ++ scope ++ "}"

/-- A cascade entry with the given provenance list for its values. -/
private def entryJson (prov : String) : String :=
  r#"{"type":"t","values":[],"infra":[],"inject":[],"valuesProvenance":"# ++ prov ++
    r#","infraProvenance":[],"origin":"o","annotationKey":"","annotationSource":""}"#

/-- A record holding one cascade node `n` with the given contributions and attachments. -/
private def withNode (contribs attachments : String) : String :=
  withMembers (r#","cascade":[["n",{"boundaryPath":"b","contributions":["# ++ contribs ++
    r#"],"attachments":"# ++ attachments ++ r#","order":[]}]]"#)

/-- The cascade node `n` of a record. -/
private def theNode (r : Record) : Option CascadeNode := r.cascade.bind (·.get? "n")

-- The placement holds one boundary path for each component, in the order written, a path being
-- any string; an empty one is not an absent one, and an id written twice is refused and named.
#guard holds (withMembers r#","placement":[["api","cluster"],["db",""]]"#)
  fun r => (r.placement.map fun p => p.entries) == some [("api", "cluster"), ("db", "")]
#guard holds (withMembers r#","placement":[]"#) fun r => r.placement.map OMap.keys == some []
#guard holds (withMembers "") fun r => r.placement.isNone
#guard refusedWith (withMembers r#","placement":[["api","a"],["api","b"]]"#) r#"duplicate key "api""#

/-- A side-table entry with the given annotation key. -/
private def sideJson (key : String) : String :=
  r#"{"annotationKey":""# ++ key ++ r#"","annotationSource":"s","site":{"document":"d","scopePath":"","component":"","componentKeys":[],"socket":"","alias":"","name":"","annotation":"","sourceFile":"f"}}"#

-- A side-table key is three strings, any of them empty; a key of another length is refused, and a
-- key written twice is refused and named.
#guard holds (withMembers ("," ++ r#""sideTable":[[["","c",""],"# ++ sideJson "k" ++ "]]"))
  fun r => (r.sideTable.map fun t => t.map fun (k, v) => (k.path, k.component, k.name, v.annotationKey)) ==
    some [("", "c", "", "k")]
#guard refusedWith (withMembers ("," ++ r#""sideTable":[[["a","b"],"# ++ sideJson "k" ++ "]]")) "2 elements"
#guard refusedWith (withMembers
    ("," ++ r#""sideTable":[[["a","b","c"],"# ++ sideJson "k" ++ r#"],[["a","b","c"],"# ++ sideJson "j" ++ "]]"))
  r#"duplicate key ["a","b","c"]"#
-- An empty side table is not an absent one.
#guard holds (withMembers r#","sideTable":[]"#) fun r => r.sideTable.map List.length == some 0
-- A provenance holds `overridden` or not, and the overridden one is itself a provenance.
#guard holds (withNode "" ("[[\"a\"," ++ entryJson
    ("[[\"k\"," ++ provJson "" ++ "],[\"j\"," ++ provJson
      (",\"overridden\":" ++ provJson (",\"overridden\":" ++ provJson "")) ++ "]]") ++ "]]"))
  fun r => match (theNode r).bind (·.attachments.get? "a") with
    | some e => match e.valuesProvenance.get? "k", e.valuesProvenance.get? "j" with
      | some p, some q => p.overridden.isNone &&
          (q.overridden.bind (·.overridden)).map (·.overridden.isNone) == some true
      | _, _ => false
    | none => false
-- A scope is two numbers: one, three, a number and text, and a fraction are refused.
#guard holds (withNode (contribJson r#""explicit""# "[-1,2]") "[]") fun r =>
  ((theNode r).bind (·.contributions.head?)).map (fun c => (c.scope.authority, c.scope.reach)) == some (-1, 2)
#guard refusedWith (withNode (contribJson r#""explicit""# "[1]") "[]") "scope"
#guard refusedWith (withNode (contribJson r#""explicit""# "[1,2,3]") "[]") "scope"
#guard refusedWith (withNode (contribJson r#""explicit""# r#"[1,"2"]"#) "[]") "scope"
#guard refusedWith (withNode (contribJson r#""explicit""# "[1,2.5]") "[]") "scope"
-- A source is "explicit" or the object naming where an expansion came from; another string, an
-- object missing a member and a number are refused.
#guard holds (withNode (contribJson r#""explicit""# "[0,0]" ++ "," ++
    contribJson r#"{"side":"s","key":"k","source":"x"}"# "[0,0]") "[]") fun r =>
  ((theNode r).map (·.contributions.map (·.source))) ==
    some [.explicit, .expansion "s" "k" "x"]
#guard refusedWith (withNode (contribJson r#""implicit""# "[0,0]") "[]") "explicit"
#guard refusedWith (withNode (contribJson r#"{"side":"s","key":"k"}"# "[0,0]") "[]") "source"
#guard refusedWith (withNode (contribJson "3" "[0,0]") "[]") "source"
-- An empty contributions list is a node with none; a cascade holding a node twice is refused and
-- named, and so is an attachment name written twice.
#guard holds (withNode "" "[]") fun r =>
  (theNode r).map (fun n => (n.contributions.length, n.attachments.keys, n.order)) == some (0, [], [])
#guard refusedWith (withMembers (r#","cascade":[["n",{"boundaryPath":"","contributions":[],"attachments":[],"order":[]}],"# ++
    r#"["n",{"boundaryPath":"","contributions":[],"attachments":[],"order":[]}]]"#)) r#"duplicate key "n""#
#guard refusedWith (withNode "" ("[[\"a\"," ++ entryJson "[]" ++ "],[\"a\"," ++ entryJson "[]" ++ "]]"))
  r#"duplicate key "a""#
-- An empty cascade is not an absent one; a member the layout does not define is refused.
#guard holds (withMembers r#","cascade":[]"#) fun r => r.cascade.map OMap.keys == some []
#guard holds (withMembers "") fun r =>
  r.placement.isNone && r.release.isNone && r.sideTable.isNone && r.defaults.isNone && r.cascade.isNone &&
    r.beforeExpansion.isNone
#guard refusedWith (withNode "" ("[[\"a\"," ++ (entryJson "[]").replace "\"origin\"" "\"orign\"" ++ "]]")) "orign"
-- The defaults keep their order; the release tree reads a boundary with its nested boundaries.
#guard holds (withMembers r#","defaults":[["b",{"values":[],"infra":[]}],["a",{"values":[["k",{"leaf":1}]],"infra":[]}]]"#)
  fun r => (r.defaults.map OMap.keys) == some ["b", "a"]
#guard holds (withMembers
    r#","release":{"boundaries":[["x",{"synthesized":false,"features":[["f",{"type":"t","infra":[],"uses":[]}]],"components":[["c",{"features":[["g",{"type":"t","infra":[],"uses":[]}]],"connectionAttachments":[{"socket":"s","alias":"","slot":"p","type":"t","infra":[]}],"uses":[]}]],"boundaries":[["y",{"synthesized":true,"features":[],"components":[],"boundaries":[]}]]}]]}"#)
  fun r => match r.release with
    | some ⟨[("x", b)]⟩ => b.features.keys == ["f"] && b.components.keys == ["c"] &&
        (b.boundaries.map Prod.fst) == ["y"]
    | _ => false
#guard refusedWith (withMembers
    r#","release":{"boundaries":[["x",{"synthesized":false,"features":[],"components":[],"boundaries":[]}],["x",{"synthesized":false,"features":[],"components":[],"boundaries":[]}]]}"#)
  r#"duplicate key "x""#
-- A boundary's attachment carries the connections it draws, in the dependency block's layout, and a
-- boundary's entry for a component the connections it declares, by socket and then alias; an entry
-- without them is refused.
#guard holds (withMembers
    r#","release":{"boundaries":[["x",{"synthesized":false,"features":[["f",{"type":"t","infra":[],"uses":[["db",{"compact":["store"]}]]}]],"components":[],"boundaries":[]}]]}"#)
  fun r => match r.release with
    | some ⟨[("x", b)]⟩ => match b.features.get? "f" with
      | some f => match f.uses.get? "db" with
        | some (.compact ts) => f.uses.keys == ["db"] && ts == ["store"]
        | _ => false
      | none => false
    | _ => false
#guard holds (withMembers
    r#","release":{"boundaries":[["x",{"synthesized":false,"features":[],"components":[["c",{"features":[],"connectionAttachments":[],"uses":[["db",[["main",{"target":"store","creates":true}]]]]}]],"boundaries":[]}]]}"#)
  fun r => match r.release with
    | some ⟨[("x", b)]⟩ => match b.components.get? "c" with
      | some c => match c.uses.get? "db" with
        | some es => c.uses.keys == ["db"] && es.keys == ["main"] &&
            (es.get? "main").map (fun e => (e.target, e.creates)) == some ("store", true)
        | none => false
      | none => false
    | _ => false
#guard refusedWith (withMembers
    r#","release":{"boundaries":[["x",{"synthesized":false,"features":[],"components":[["c",{"features":[],"connectionAttachments":[]}]],"boundaries":[]}]]}"#)
  "uses"
-- The pre-expansion list pairs a coordinate pair with names, in walk order; the empty list is kept.
#guard holds (withMembers r#","beforeExpansion":[[["cluster","api"],["settings"]],[["s",""],[]]]"#) fun r =>
  r.beforeExpansion == some [(("cluster", "api"), ["settings"]), (("s", ""), [])]
#guard holds (withMembers r#","beforeExpansion":[]"#) fun r => r.beforeExpansion == some []

end RecordCheck
