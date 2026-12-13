-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.IR

/-!
# The inject pipe

A component's inject pipe is what its templates read at `.context.inject`: by delivery mechanism,
each delivery key and the text delivered under it. The compiler fills it from three sources, in
this order, and the model computes each stage from the data the build's capture records:

- `selfPipe`: the component's own injection block, where an entry reads a key of the component's
  own provides or carries the text its value template evaluated to (`ExecutePass2a`, on the pipe
  `BuildInjectPipe` starts).
- `edgePipe`: the component's connections, in graph order, where an entry reads a key of the
  connection target's provides (`RehydrateInjectFromProvides`).
- `attachmentPipe`: the component's attachments, in the component's attachment order, where an
  entry reads a key of the attachment's own provides (`ResolveAttachmentInject`).

The mechanisms `env`, `file` and `arg` are fields of the pipe and always present. Every other
mechanism is custom: it is present once a source names it, and empty where nothing it names
resolved. A mapping's mechanisms are visited env, file, arg, then the custom ones sorted, which is
`mechanisms`. The merged view `.all` is `allOf`.

Text is compared as the compiler's `sort.Strings` compares it, byte by byte: `String`'s order in
Lean is the order of its UTF-8 bytes.
-/

namespace Wiring

/-! ## Maps written key by key -/

/-- Writes each pair into `m` in order with `OMap.set`, so a key already present keeps its position
and takes the later value. It models the compiler's loops of `OrderedMap.Set` calls, such as
`mergeSorted`. -/
def foldSet {V : Type} (m : OMap V) (l : List (String × V)) : OMap V :=
  l.foldl (fun acc kv => acc.set kv.1 kv.2) m

/-- The names of `acc`, then each name of `names` not yet listed, at the position it first takes:
the order of the keys `OMap.set` leaves when it writes `names` after `acc`. -/
def firstPositions (acc names : List String) : List String :=
  names.foldl (fun acc n => if n ∈ acc then acc else acc ++ [n]) acc

/-- Text order as `sort.Strings` applies it. -/
def byText (a b : String) : Bool := decide (a ≤ b)

/-! ## Mechanisms -/

/-- The mechanisms the pipe holds in fields of its own, in the order the deliveries visit them. It
models `resolver.CoreInjectMechanismNames`. -/
def coreMechanisms : List String := ["env", "file", "arg"]

/-- Whether a mechanism is one of the three the pipe holds in fields of its own. -/
def isCore (m : String) : Bool := decide (m ∈ coreMechanisms)

/-- The custom mechanisms a map names, sorted. It models `customInjectMechanisms`. -/
def customNames {V : Type} (m : OMap V) : List String :=
  (m.keys.filter (fun n => !isCore n)).mergeSort byText

/-- Each mechanism a map names, with its value: env, file and arg where present, then the custom
ones sorted. At `Mapping` it models `deliveryMappingMechanisms`, and at a component's own entries
`selfInjectMechanisms`. -/
def mechanisms {V : Type} (m : OMap V) : List (String × V) :=
  (coreMechanisms ++ customNames m).filterMap (fun n => (m.get? n).map (fun x => (n, x)))

end Wiring

/-! ## Reading and writing one mechanism of a pipe -/

namespace Pipe

/-- What the pipe holds under mechanism `m`: always a bag for env, file and arg, and for a custom
mechanism the bag it holds, `none` where no source named it. -/
def mech (p : Pipe) (m : String) : Option Bag :=
  if m = "env" then some p.env
  else if m = "file" then some p.file
  else if m = "arg" then some p.arg
  else p.additional.get? m

/-- The text the pipe delivers under mechanism `m` and key `k`. -/
def get (p : Pipe) (m k : String) : Option String := (p.mech m).bind (fun b => b.get? k)

/-- The bag a delivery writes into under mechanism `m`: the one the pipe holds, empty where it holds
none yet. -/
def held (p : Pipe) (m : String) : Bag := (p.mech m).getD OMap.empty

/-- Replaces the bag under mechanism `m` by `f` of it. A custom mechanism is written back into
`additional` with `OMap.set`, so one not yet present is appended, present even where `f` leaves it
empty. It models `injectPipeMechanism` with its `keep`. -/
def update (p : Pipe) (m : String) (f : Bag → Bag) : Pipe :=
  if m = "env" then { p with env := f p.env }
  else if m = "file" then { p with file := f p.file }
  else if m = "arg" then { p with arg := f p.arg }
  else { p with additional := p.additional.set m (f (p.held m)) }

end Pipe

namespace Wiring

/-- A pipe holding nothing: env, file and arg empty, no custom mechanism. It models the pipe
`BuildInjectPipe` returns for a component with no injection block. -/
def emptyPipe : Pipe :=
  { env := OMap.empty, file := OMap.empty, arg := OMap.empty, additional := OMap.empty,
    all := OMap.empty }

/-- Writes, for each named mechanism in order, `f` of the mechanism's name and value into the bag the
pipe holds under it. -/
def updateAll {V : Type} (p : Pipe) (f : String → V → Bag → Bag) (l : List (String × V)) : Pipe :=
  l.foldl (fun p mx => p.update mx.1 (f mx.1 mx.2)) p

/-- Writes each mechanism `src` names, in the order `mechanisms` gives, through `f`. -/
def deliverMechanisms {V : Type} (p : Pipe) (src : OMap V) (f : String → V → Bag → Bag) : Pipe :=
  updateAll p f (mechanisms src)

/-! ## The merged view -/

/-- The bags `.all` merges, in its order: arg, env, file, then each custom mechanism the pipe holds,
sorted by name. -/
def allSources (p : Pipe) : List Bag :=
  [p.arg, p.env, p.file] ++ (p.additional.keys.mergeSort byText).filterMap p.additional.get?

/-- The merged view `.all`: every key of every mechanism, written in the order of `allSources` with
`OMap.set`, so a key keeps the position it first takes and the last mechanism holding it gives its
value. It models `buildInjectAll`. -/
def allOf (p : Pipe) : Bag :=
  (allSources p).foldl (fun acc b => foldSet acc b.entries) OMap.empty

/-- The pipe with its merged view rebuilt from its mechanisms, as each stage ends: the result of
`buildInjectAll` stored at `.all`. -/
def withAll (p : Pipe) : Pipe := { p with all := allOf p }

/-! ## Resolving entries -/

/-- Writes, for each entry in order, its resolution under its key, and skips an entry that resolves
to nothing. -/
def setResolved {α : Type} (f : α → Option String) (d : Bag) (l : List (String × α)) : Bag :=
  l.foldl (fun d ka => match f ka.2 with | some v => d.set ka.1 v | none => d) d

/-! ## The component's own injection block -/

/-- What one entry of a component's own injection block delivers: the value of the own provides
key it reads, or the text its value template evaluated to. It models `resolveSelfInjectEntry`,
which halts the build on a key the component's own provides lack. -/
def resolveSelfEntry (own : Bag) : SelfEntry → Option String
  | .from_ key => own.get? key
  | .value text => some text

/-- Orders an entry pair list by key, as `sort.Strings` orders the keys. -/
def byKey {α : Type} (a b : String × α) : Bool := byText a.1 b.1

/-- The order the delivery writes one mechanism's entries in. env, file and arg keep the order the
author wrote, because the pipe `BuildInjectPipe` starts already holds those keys in that order; a
custom mechanism is written in key order, the order `processSelfInjectMechanism` resolves them. -/
def selfOrder (m : String) (es : OMap SelfEntry) : List (String × SelfEntry) :=
  if isCore m then es.entries else es.entries.mergeSort byKey

/-- The pipe a component's own injection block delivers, from a pipe holding nothing. `entries` is
the block by mechanism and delivery key, and `own` the component's own provides. It models
`BuildInjectPipe` followed by `ExecutePass2a`. -/
def selfPipe (entries : SelfEntries) (own : Bag) : Pipe :=
  withAll (deliverMechanisms emptyPipe entries
    (fun m es dest => setResolved (resolveSelfEntry own) dest (selfOrder m es)))

/-! ## The connections -/

/-- A connection's inject mapping; a graph edge always carries one. -/
def edgeMapping (e : Edge) : Mapping := e.inject.getD OMap.empty

/-- The bag a connection at position `i` of the graph reads: its target's provides, with the bag a
boundary-scope FeatureRecipe's evaluation adds for that position written over it with `OMap.set`
(the target's keys first, the added value winning). `none` where the target has no provides and
nothing is added. It models the lookup and the merge in `RehydrateInjectFromProvides`. -/
def edgeBag (provides : String → Option Bag) (augment : Nat → Option Bag) (e : Edge) (i : Nat) :
    Option Bag :=
  match augment i with
  | some added => some (foldSet ((provides e.target).getD OMap.empty) added.entries)
  | none => provides e.target

/-- Writes, for each local key of one mechanism's map, the value its provides key has in `bag`, and
skips a provides key the bag lacks. It models `resolveInjectKeys`. -/
def resolveKeys (dest : Bag) (km : OMap String) (bag : Bag) : Bag :=
  setResolved bag.get? dest km.entries

/-- One step of the connection delivery: the connection at position `i` delivers into the pipe when
`c` is its source, its mapping names a mechanism, and it reads a bag; otherwise the pipe is left as
it was. -/
def deliverEdge (provides : String → Option Bag) (augment : Nat → Option Bag) (c : String)
    (p : Pipe) (ei : Edge × Nat) : Pipe :=
  if ei.1.source = c ∧ (edgeMapping ei.1).keys ≠ [] then
    match edgeBag provides augment ei.1 ei.2 with
    | some bag => deliverMechanisms p (edgeMapping ei.1) (fun _ km dest => resolveKeys dest km bag)
    | none => p
  else p

/-- The pipe of component `c` once its connections delivered into `start`: the graph's edges in
order, each at its position. `provides` gives each node's evaluated provides, and `augment` the bag a
boundary-scope FeatureRecipe's evaluation adds for an edge position. It models
`RehydrateInjectFromProvides`. -/
def edgePipe (provides : String → Option Bag) (augment : Nat → Option Bag) (edges : List Edge)
    (c : String) (start : Pipe) : Pipe :=
  withAll (edges.zipIdx.foldl (deliverEdge provides augment c) start)

/-! ## The attachments -/

/-- One claim of an attachment's entry: a local key not yet held takes the value its provides key
has in `bag`; a key already held keeps its value, and a provides key the bag lacks delivers
nothing. -/
def claimKey (bag : Bag) (d : Bag) (kp : String × String) : Bag :=
  if (d.get? kp.1).isSome then d else
    match bag.get? kp.2 with | some v => d.set kp.1 v | none => d

/-- Each claim of one mechanism's map, in order. It models the delivery in
`deliverAttachmentInjectKeys`. -/
def claimKeys (dest : Bag) (km : OMap String) (bag : Bag) : Bag :=
  km.entries.foldl (claimKey bag) dest

/-- One attachment's inject block delivering into the pipe, read against the attachment's own
provides; a block with no evaluation reads an empty bag, and names its mechanisms all the same. -/
def deliverBlock (p : Pipe) (b : AttachmentInjectBlock) : Pipe :=
  deliverMechanisms p b.mapping (fun _ km dest => claimKeys dest km (b.provides.getD OMap.empty))

/-- The pipe once a component's attachments delivered into `start`: each attachment's inject block,
in the component's attachment order. It models `ResolveAttachmentInject`. -/
def attachmentPipe (blocks : List AttachmentInjectBlock) (start : Pipe) : Pipe :=
  withAll (blocks.foldl deliverBlock start)

/-! ## What a source delivers -/

/-- A mapping names local key `k` under mechanism `m`. -/
def Names (mapping : Mapping) (m k : String) : Prop :=
  ∃ km p, mapping.get? m = some km ∧ km.get? k = some p

/-- The connection `e`, at position `i` of the graph, delivers `v` under mechanism `m` and key `k`
to `c`: `c` is its source, its mapping maps `k` under `m` to a provides key `p`, and the bag it reads
holds `v` at `p`. -/
def EdgeDelivers (provides : String → Option Bag) (augment : Nat → Option Bag) (c : String)
    (e : Edge) (i : Nat) (m k v : String) : Prop :=
  e.source = c ∧ ∃ km p bag, (edgeMapping e).get? m = some km ∧ km.get? k = some p ∧
    edgeBag provides augment e i = some bag ∧ bag.get? p = some v

/-- The attachment block `b` delivers `v` under mechanism `m` and key `k`: its mapping maps `k` under
`m` to a provides key `p`, and its evaluation holds `v` at `p`. -/
def BlockDelivers (b : AttachmentInjectBlock) (m k v : String) : Prop :=
  ∃ km p bag, b.mapping.get? m = some km ∧ km.get? k = some p ∧ b.provides = some bag ∧
    bag.get? p = some v

/-! ## Examples

Each check computes a pipe over literal inputs; they run during the build. -/

/-- A map from literal pairs, each written with `OMap.set`. -/
private def omap {V : Type} (l : List (String × V)) : OMap V := foldSet OMap.empty l

/-- A graph edge from `source` to `target` with the given mapping. -/
private def edge (source target : String) (mapping : Mapping) : Edge :=
  { source, target, authoredTarget := "", addressedTarget := "", socket := "s", alias := target,
    originFeature := "", originFeatureInstance := "", originSurface := "", originRelease := false,
    inject := some mapping }

/-- Provides by node, from literal pairs. -/
private def bags (l : List (String × Bag)) : String → Option Bag := fun n => (omap l).get? n

/-- No boundary-scope FeatureRecipe adds a bag at any edge position. -/
private def noAugment : Nat → Option Bag := fun _ => none

-- An edge whose target has no bag delivers nothing, and a custom mechanism only it names is absent.
#guard ((edgePipe (bags []) noAugment
    [edge "c" "t" (omap [("custom", omap [("K", "p")])])] "c" emptyPipe).mech "custom").isNone

-- An edge whose target has an empty bag delivers nothing, and the custom mechanism it names is
-- present and empty.
#guard ((edgePipe (bags [("t", OMap.empty)]) noAugment
    [edge "c" "t" (omap [("custom", omap [("K", "p")])])] "c" emptyPipe).mech "custom").map
      (·.entries) = some []

-- An edge with an empty mapping delivers nothing and names no mechanism.
#guard (edgePipe (bags [("t", omap [("p", "1")])]) noAugment [edge "c" "t" OMap.empty] "c"
    emptyPipe).additional.entries = []

-- Keys that stress the encodings are delivered intact: the empty key, `/`, `~`, `.` and non-ASCII
-- letters, as local keys and as provides keys.
#guard (edgePipe (bags [("t", omap [("", "e"), ("/", "s"), ("~", "t"), (".", "d"), ("ключ", "k")])])
    noAugment [edge "c" "t" (omap [("env", omap [("", "~"), ("/", "."), ("é", ""), ("x", "ключ")])])]
    "c" emptyPipe).env.entries = [("", "t"), ("/", "d"), ("é", "e"), ("x", "k")]

-- One local key delivered under two mechanisms: `.all` keeps the position the key first takes (arg
-- before env) and the value of the last mechanism holding it (env).
#guard (edgePipe (bags [("t", omap [("a", "1"), ("b", "2")])]) noAugment
    [edge "c" "t" (omap [("env", omap [("K", "a")]), ("arg", omap [("K", "b"), ("L", "b")])])]
    "c" emptyPipe).all.entries = [("K", "1"), ("L", "2")]

-- Custom mechanisms: sorted within one connection, then kept in the order the connections first
-- name them; `.all` merges them sorted by name.
#guard (edgePipe (bags [("t", omap [("p", "1")]), ("u", omap [("p", "2")])]) noAugment
    [edge "c" "t" (omap [("zeta", omap [("Z", "p")]), ("beta", omap [("B", "p")])]),
     edge "c" "u" (omap [("alpha", omap [("A", "p")]), ("zeta", omap [("Y", "p")])])]
    "c" emptyPipe).additional.keys = ["beta", "zeta", "alpha"]
#guard (edgePipe (bags [("t", omap [("p", "1")]), ("u", omap [("p", "2")])]) noAugment
    [edge "c" "t" (omap [("zeta", omap [("Z", "p")]), ("beta", omap [("B", "p")])]),
     edge "c" "u" (omap [("alpha", omap [("A", "p")]), ("zeta", omap [("Y", "p")])])]
    "c" emptyPipe).all.keys = ["A", "B", "Z", "Y"]

-- A boundary-scope FeatureRecipe's added bag is written over the target's: the target's keys first,
-- the added value winning, and an added key the target lacks delivered too.
#guard (edgePipe (bags [("t", omap [("p", "1"), ("q", "2")])])
    (fun i => if i = 0 then some (omap [("q", "added"), ("r", "3")]) else none)
    [edge "c" "t" (omap [("env", omap [("P", "p"), ("Q", "q"), ("R", "r")])])]
    "c" emptyPipe).env.entries = [("P", "1"), ("Q", "added"), ("R", "3")]

-- The component's own block: env keeps author order, a custom mechanism is written in key order, and
-- a value entry delivers its text.
#guard (selfPipe (omap [("env", omap [("Z", .value "z"), ("A", .from_ "a")]),
                         ("custom", omap [("Z", .value "z"), ("A", .from_ "a")])])
    (omap [("a", "own")])).env.entries = [("Z", "z"), ("A", "own")]
#guard (selfPipe (omap [("env", omap [("Z", .value "z"), ("A", .from_ "a")]),
                         ("custom", omap [("Z", .value "z"), ("A", .from_ "a")])])
    (omap [("a", "own")])).additional.entries = [("custom", omap [("A", "own"), ("Z", "z")])]

-- Attachments: a key already held keeps its value; a block with no evaluation delivers nothing and
-- still names its custom mechanism.
#guard (attachmentPipe
    [{ attachment := "x", mapping := omap [("env", omap [("K", "p"), ("N", "p")])],
       provides := some (omap [("p", "attached")]) },
     { attachment := "y", mapping := omap [("custom", omap [("C", "p")])], provides := none }]
    { emptyPipe with env := omap [("K", "standing")] }).env.entries
      = [("K", "standing"), ("N", "attached")]
#guard ((attachmentPipe
    [{ attachment := "y", mapping := omap [("custom", omap [("C", "p")])], provides := none }]
    emptyPipe).mech "custom").map (·.entries) = some []

end Wiring
