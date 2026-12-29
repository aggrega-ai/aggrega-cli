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
resolved. A mapping's mechanisms are visited env, file, arg, then the custom ones in the order the
mapping names them, which is `mechanisms`; a mechanism's entries are visited in the order the
author wrote them. The merged view `.all` is `allOf`.

`nodePipes` gives the pipe at each of the three stages. Two more views of a component's connections
follow them:

- `uses`: the connections as its templates read them at `.context.uses`, keyed by alias, each with
  its target's provides narrowed to the keys the target's Component declares (`narrow`) and, where
  the connection reaches a component the target exports, to the keys that one lists (`limit`).
- `stamp`: the cross-boundary placeholder stamp, which writes a placeholder over each key the pipe
  holds that a connection the cross-boundary link pass wires names in its mapping.

A connection to an exported component delivers from the target's whole bag, as any other does: what
it may read there (`MayRead`) is checked before anything renders, `invalid-inject-key` (E0156)
refusing a `from:` that names another key.
-/

namespace Wiring

/-! ## Maps written key by key -/

/-- Writes each pair into `m` in order with `OMap.set`, so a key already present keeps its position
and takes the later value. It models the compiler's loops of `OrderedMap.Set` calls, such as
`mergeInOrder`. -/
def foldSet {V : Type} (m : OMap V) (l : List (String × V)) : OMap V :=
  l.foldl (fun acc kv => acc.set kv.1 kv.2) m

/-- The names of `acc`, then each name of `names` not yet listed, at the position it first takes:
the order of the keys `OMap.set` leaves when it writes `names` after `acc`. -/
def firstPositions (acc names : List String) : List String :=
  names.foldl (fun acc n => if n ∈ acc then acc else acc ++ [n]) acc

/-! ## Mechanisms -/

/-- The mechanisms the pipe holds in fields of its own, in the order the deliveries visit them. It
models `resolver.CoreInjectMechanismNames`. -/
def coreMechanisms : List String := ["env", "file", "arg"]

/-- Whether a mechanism is one of the three the pipe holds in fields of its own. -/
def isCore (m : String) : Bool := decide (m ∈ coreMechanisms)

/-- The custom mechanisms a map names, in the map's own order: the order the author wrote them. It
models `customInjectMechanisms`. -/
def customNames {V : Type} (m : OMap V) : List String :=
  m.keys.filter (fun n => !isCore n)

/-- Each mechanism a map names, with its value: env, file and arg where present, then the custom
ones in the map's own order. At `Mapping` it models `deliveryMappingMechanisms`, and at a
component's own entries `selfInjectMechanisms`. -/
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
in the order the pipe holds them. -/
def allSources (p : Pipe) : List Bag :=
  [p.arg, p.env, p.file] ++ p.additional.entries.map Prod.snd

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

/-- The order the delivery writes one mechanism's entries in: the order the author wrote them, for
every mechanism. It is the order `processSelfInjectMechanism` resolves them in; for env, file and
arg the pipe `BuildInjectPipe` starts already holds the keys in that order. -/
def selfOrder (es : OMap SelfEntry) : List (String × SelfEntry) := es.entries

/-- The pipe a component's own injection block delivers, from a pipe holding nothing. `entries` is
the block by mechanism and delivery key, and `own` the component's own provides. It models
`BuildInjectPipe` followed by `ExecutePass2a`. -/
def selfPipe (entries : SelfEntries) (own : Bag) : Pipe :=
  withAll (deliverMechanisms emptyPipe entries
    (fun _ es dest => setResolved (resolveSelfEntry own) dest (selfOrder es)))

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

/-! ## A component's pipe, stage by stage -/

/-- Component `c`'s pipe at each stage: `self` once its own injection block delivered, reading its
own provides (an empty bag where it has none); `edges` once its connections delivered into that; and
`attachments` once its attachments delivered into that. It models the three deliveries `renderAll`
runs for a node, in that order. The attached FeatureRecipes' `injectMapping` overlays and the
cross-boundary placeholder stamp run after the last stage. -/
def nodePipes (entries : SelfEntries) (blocks : List AttachmentInjectBlock)
    (provides : String → Option Bag) (augment : Nat → Option Bag) (edges : List Edge) (c : String) :
    NodePipes :=
  let own := selfPipe entries ((provides c).getD OMap.empty)
  let connected := edgePipe provides augment edges c own
  { self := some own, edges := some connected,
    attachments := some (attachmentPipe blocks connected) }

/-! ## The connections as templates read them -/

/-- The provides bag of `target` as a consumer reads it: where `target`'s declaration was read
(`declared target` is `some`), only the keys its Component declares, in the bag's own order; where
none was read, the whole bag. It models `narrowToDeclared`. -/
def narrow (declared : String → Option (List String)) (target : String) (bag : Bag) : Bag :=
  match declared target with
  | some keys => bag.filter (fun k => decide (k ∈ keys))
  | none => bag

/-- The keys the exported component connection `e` reaches lists: none where `e` reaches the whole
component, and none where the exported component writes no `provides`, which leaves every key the
target's Component declares; a list written empty is an empty list. `exported n` gives the
components node `n`'s Component exports, by name. It models the list
`resolver.ConnectionProvidesKeys` reads. -/
def listedKeys (exported : String → OMap ExportedComponent) (e : Edge) : Option (List String) :=
  e.exportedComponent.bind (fun name => ((exported e.target).get? name).bind (·.provides))

/-- A bag limited to the keys a list names, in the bag's own order; whole where there is no list. It
models `exportedOnly`. -/
def limit (keys : Option (List String)) (bag : Bag) : Bag :=
  match keys with
  | some ks => bag.filter (fun k => decide (k ∈ ks))
  | none => bag

/-- Connection `e` may read key `k` of its target's provides: `k` is a key the target's Component
declares, where its declaration was read, and one the exported component `e` reaches lists, where
that one writes a list. -/
def MayRead (declared : String → Option (List String)) (exported : String → OMap ExportedComponent)
    (e : Edge) (k : String) : Prop :=
  (∀ ks, declared e.target = some ks → k ∈ ks) ∧ ∀ ks, listedKeys exported e = some ks → k ∈ ks

/-- The key a connection is held under in its consumer's `uses`: its alias, or its target where it
carries none. It models `connectionAlias`. -/
def connectionAlias (e : Edge) : String := if e.alias = "" then e.target else e.alias

/-- The provides connection `e` may read of its target, in the bag's own order: the target's bag
narrowed by `narrow`, then limited to the keys the exported component `e` reaches lists. A target
with no provides gives an empty bag. -/
def readable (provides : String → Option Bag) (declared : String → Option (List String))
    (exported : String → OMap ExportedComponent) (e : Edge) : Bag :=
  limit (listedKeys exported e) (narrow declared e.target ((provides e.target).getD OMap.empty))

/-- What a consumer's templates read of connection `e`: its target, its socket, the exported
component it reaches where it reaches one, and the provides `readable` gives. -/
def useOf (provides : String → Option Bag) (declared : String → Option (List String))
    (exported : String → OMap ExportedComponent) (e : Edge) : UsesEntry :=
  { target := e.target, socket := e.socket, exportedComponent := e.exportedComponent,
    provides := readable provides declared exported e }

/-- Whether `uses` carries connection `e` for component `c`: `c` is its source and its target is a
node of the graph. -/
def projected (nodes : List String) (c : String) (e : Edge) : Bool :=
  decide (e.source = c) && decide (e.target ∈ nodes)

/-- Component `c`'s connections as its templates read them at `.context.uses`: the graph's edges in
order, skipping an edge whose source is not `c` and one whose target is not a node, each written with
`OMap.set` under its `connectionAlias`, so an alias written twice would keep its first position and
take the later connection's entry. It models `AssembleEnrichedUses`, before the cross-boundary link
stamp writes read placeholders into a linked connection's provides. -/
def uses (provides : String → Option Bag) (declared : String → Option (List String))
    (exported : String → OMap ExportedComponent) (nodes : List String) (edges : List Edge)
    (c : String) : OMap UsesEntry :=
  edges.foldl
    (fun acc e =>
      if projected nodes c e then acc.set (connectionAlias e) (useOf provides declared exported e)
      else acc)
    OMap.empty

/-! ## The cross-boundary placeholder stamp -/

/-- The coordinates a placeholder for connection `e` and provides key `providesKey` stands for: the
connection's source, target and socket, and the provides key. -/
def linkKey (e : Edge) (providesKey : String) : LinkKey :=
  { source := e.source, target := e.target, socket := e.socket, providesKey }

/-- One local key of one mechanism's map: where the bag holds the local key, its value is replaced by
`ph` of the provides key the map gives it, and the change is reported; a local key the bag lacks
stays absent. -/
def stampKey (ph : String → String) (acc : Bag × Bool) (kp : String × String) : Bag × Bool :=
  if (acc.1.get? kp.1).isSome then (acc.1.set kp.1 (ph kp.2), true) else acc

/-- Each local key of one mechanism's map, in order, into `dest`, with whether any value changed. -/
def stampKeys (ph : String → String) (dest : Bag) (km : OMap String) : Bag × Bool :=
  km.entries.foldl (stampKey ph) (dest, false)

/-- One mechanism of connection `e`'s mapping, stamped into the bag the pipe holds under it. The bag
is written back only where a value changed, so a custom mechanism the pipe does not hold stays
absent; the flag records that something changed. It models one turn of the loop in
`stampEdgeSentinels`, with the `keep` of `injectPipeMechanism`. -/
def stampMechanism (placeholder : LinkKey → String) (e : Edge) (acc : Pipe × Bool)
    (mk : String × OMap String) : Pipe × Bool :=
  let r := stampKeys (fun pk => placeholder (linkKey e pk)) (acc.1.held mk.1) mk.2
  if r.2 then (acc.1.update mk.1 (fun _ => r.1), true) else acc

/-- Connection `e`'s mapping stamped into the pipe, mechanism by mechanism in the order `mechanisms`
gives. It models `stampEdgeSentinels`. -/
def stampEdge (placeholder : LinkKey → String) (acc : Pipe × Bool) (e : Edge) : Pipe × Bool :=
  (mechanisms (edgeMapping e)).foldl (stampMechanism placeholder e) acc

/-- One step of the stamp: the connection at position `i` of the graph is stamped when `c` is its
source and `firing` admits it; otherwise the pipe is left as it was. -/
def stampStep (placeholder : LinkKey → String) (firing : Edge → Nat → Bool) (c : String)
    (acc : Pipe × Bool) (ei : Edge × Nat) : Pipe × Bool :=
  if ei.1.source = c ∧ firing ei.1 ei.2 = true then stampEdge placeholder acc ei.1 else acc

/-- Component `c`'s pipe once the cross-boundary placeholder stamp ran over it: the graph's edges in
order, each at its position, every local key a firing connection of `c` maps that the pipe holds
taking the placeholder of that connection and its provides key, and the merged view rebuilt where a
value changed. `firing` says which connections the cross-boundary link pass wires (the code decides
by the connection's source, target and socket), and `placeholder` is the placeholder text for a
connection's coordinates and a provides key, which the code computes as a digest of the four. It
models `stampCrossBoundaryLinkSentinels`. -/
def stamp (placeholder : LinkKey → String) (firing : Edge → Nat → Bool) (edges : List Edge)
    (c : String) (p : Pipe) : Pipe :=
  let r := edges.zipIdx.foldl (stampStep placeholder firing c) (p, false)
  if r.2 then withAll r.1 else r.1

/-! ## Examples

Each check computes a pipe over literal inputs; they run during the build. -/

/-- A map from literal pairs, each written with `OMap.set`. -/
private def omap {V : Type} (l : List (String × V)) : OMap V := foldSet OMap.empty l

/-- A graph edge from `source` to `target` with the given mapping. -/
private def edge (source target : String) (mapping : Mapping) : Edge :=
  { source, target, authoredTarget := "", addressedTarget := "", exportedComponent := none,
    socket := "s", alias := target, originFeature := "", originFeatureInstance := "",
    originSurface := "", originRelease := false, inject := some mapping }

/-- Provides by node, from literal pairs. -/
private def bags (l : List (String × Bag)) : String → Option Bag := fun n => (omap l).get? n

/-- No boundary-scope FeatureRecipe adds a bag at any edge position. -/
private def noAugment : Nat → Option Bag := fun _ => none

/-- No Component exports a component. -/
private def noExports : String → OMap ExportedComponent := fun _ => OMap.empty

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

-- Custom mechanisms: within one connection in the order its mapping names them, across connections
-- in the order the connections first name them; `.all` merges them in that order.
#guard (edgePipe (bags [("t", omap [("p", "1")]), ("u", omap [("p", "2")])]) noAugment
    [edge "c" "t" (omap [("zeta", omap [("Z", "p")]), ("beta", omap [("B", "p")])]),
     edge "c" "u" (omap [("alpha", omap [("A", "p")]), ("zeta", omap [("Y", "p")])])]
    "c" emptyPipe).additional.keys = ["zeta", "beta", "alpha"]
#guard (edgePipe (bags [("t", omap [("p", "1")]), ("u", omap [("p", "2")])]) noAugment
    [edge "c" "t" (omap [("zeta", omap [("Z", "p")]), ("beta", omap [("B", "p")])]),
     edge "c" "u" (omap [("alpha", omap [("A", "p")]), ("zeta", omap [("Y", "p")])])]
    "c" emptyPipe).all.keys = ["Z", "Y", "B", "A"]

-- One key delivered by two custom mechanisms: `.all` takes the value of the mechanism written later.
#guard (edgePipe (bags [("t", omap [("p", "1"), ("q", "2")])]) noAugment
    [edge "c" "t" (omap [("zeta", omap [("K", "p")]), ("beta", omap [("K", "q")])])]
    "c" emptyPipe).all.entries = [("K", "2")]

-- A boundary-scope FeatureRecipe's added bag is written over the target's: the target's keys first,
-- the added value winning, and an added key the target lacks delivered too.
#guard (edgePipe (bags [("t", omap [("p", "1"), ("q", "2")])])
    (fun i => if i = 0 then some (omap [("q", "added"), ("r", "3")]) else none)
    [edge "c" "t" (omap [("env", omap [("P", "p"), ("Q", "q"), ("R", "r")])])]
    "c" emptyPipe).env.entries = [("P", "1"), ("Q", "added"), ("R", "3")]

-- The component's own block: env and a custom mechanism alike keep the order the author wrote, and a
-- value entry delivers its text.
#guard (selfPipe (omap [("env", omap [("Z", .value "z"), ("A", .from_ "a")]),
                         ("custom", omap [("Z", .value "z"), ("A", .from_ "a")])])
    (omap [("a", "own")])).env.entries = [("Z", "z"), ("A", "own")]
#guard (selfPipe (omap [("env", omap [("Z", .value "z"), ("A", .from_ "a")]),
                         ("custom", omap [("Z", .value "z"), ("A", .from_ "a")])])
    (omap [("a", "own")])).additional.entries = [("custom", omap [("Z", "z"), ("A", "own")])]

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

/-- The connections of `c` the `uses` examples read: one under an alias, one with none, one to an id
that is not a node, and one of another component. -/
private def usesEdges : List Edge :=
  [{ edge "c" "t" OMap.empty with alias := "db" }, { edge "c" "u" OMap.empty with alias := "" },
   edge "c" "gone" OMap.empty, edge "other" "t" OMap.empty]

-- A connection is held under its alias, and under its target where it carries none; a connection to
-- an id that is not a node is skipped, and so is a connection of another component.
#guard (uses (bags [("t", omap [("p", "1")])]) (fun _ => none) noExports ["t", "u"] usesEdges
    "c").keys
  = ["db", "u"]

-- A target that is a node with no provides is present, with an empty bag.
#guard ((uses (bags [("t", omap [("p", "1")])]) (fun _ => none) noExports ["t", "u"] usesEdges
    "c").get? "u").map (·.provides.entries) = some []

-- A declaration read narrows the bag to the keys it declares, in the bag's own order, the keys that
-- stress the encodings included.
#guard ((uses (bags [("t", omap [("", "e"), ("/", "s"), ("~", "t"), (".", "d"), ("ключ", "k"),
                                 ("x", "1")])])
    (fun n => if n = "t" then some ["ключ", "", ".", "/"] else none) noExports ["t"]
    [edge "c" "t" OMap.empty] "c").get? "t").map (·.provides.entries)
  = some [("", "e"), ("/", "s"), (".", "d"), ("ключ", "k")]

-- No declaration read leaves the bag whole; a declaration of no key leaves it empty.
#guard (narrow (fun _ => none) "t" (omap [("b", "2"), ("a", "1")])).entries
  = [("b", "2"), ("a", "1")]
#guard (narrow (fun _ => some []) "t" (omap [("a", "1")])).entries = []

/-- What `t`'s Component exports in the examples: `whole` writes no `provides`, `none` writes an
empty list, and `api` lists two keys, in an order that is not the bag's, and one the Component does
not declare. -/
private def exportsOfT : String → OMap ExportedComponent := fun n =>
  if n = "t" then omap [("whole", ⟨none⟩), ("none", ⟨some []⟩), ("api", ⟨some ["b", "x", "a"]⟩)]
  else OMap.empty

-- An exported component that writes no `provides` leaves every declared key; one that writes an
-- empty list, no key; one that lists keys, those of them the Component declares, in the bag's own
-- order. The same connection to the whole component reads every declared key.
#guard [some "whole", some "none", some "api", none].map (fun name =>
    ((uses (bags [("t", omap [("a", "1"), ("b", "2"), ("c", "3"), ("x", "4")])])
      (fun _ => some ["a", "b", "c"]) exportsOfT ["t"]
      [{ edge "c" "t" OMap.empty with exportedComponent := name }] "c").get? "t").map
        (fun u => (u.exportedComponent, u.provides.entries)))
  = [some (some "whole", [("a", "1"), ("b", "2"), ("c", "3")]), some (some "none", []),
     some (some "api", [("a", "1"), ("b", "2")]), some (none, [("a", "1"), ("b", "2"), ("c", "3")])]

/-- A placeholder spelling out the coordinates it stands for. -/
private def ph (l : LinkKey) : String :=
  l.source ++ ">" ++ l.target ++ "@" ++ l.socket ++ ":" ++ l.providesKey

/-- A pipe holding two env keys, with its merged view. -/
private def stampedPipe : Pipe := withAll { emptyPipe with env := omap [("ключ", "1"), ("D", "2")] }

/-- A firing connection naming a key the pipe holds, one it lacks and a custom mechanism the pipe
does not hold, and a connection that does not fire. -/
private def stampExampleEdges : List Edge :=
  [edge "c" "t" (omap [("env", omap [("ключ", "p"), ("B", "missing")]),
                       ("zeta", omap [("Z", "p")])]),
   edge "c" "u" (omap [("env", omap [("D", "q")])])]

-- The firing connection's placeholder replaces the key the pipe holds; a key the pipe lacks stays
-- absent; the connection that does not fire leaves its key alone; `.all` is rebuilt.
#guard (stamp ph (fun _ i => i == 0) stampExampleEdges "c" stampedPipe).env.entries
  = [("ключ", "c>t@s:p"), ("D", "2")]
#guard (stamp ph (fun _ i => i == 0) stampExampleEdges "c" stampedPipe).all.entries
  = [("ключ", "c>t@s:p"), ("D", "2")]

-- A custom mechanism the pipe does not hold stays absent.
#guard ((stamp ph (fun _ i => i == 0) stampExampleEdges "c" stampedPipe).mech "zeta").isNone

-- Where two firing connections name one key, the later one's placeholder stands.
#guard (stamp ph (fun _ _ => true)
    [edge "c" "t" (omap [("env", omap [("K", "p")])]),
     edge "c" "u" (omap [("env", omap [("K", "q")])])]
    "c" { emptyPipe with env := omap [("K", "v")] }).env.entries = [("K", "c>u@s:q")]

-- A stamp that changes no value leaves the merged view as it stood.
#guard (stamp ph (fun _ _ => true) stampExampleEdges "c"
    { emptyPipe with env := omap [("other", "1")], all := omap [("as", "it stood")] }).all.entries
  = [("as", "it stood")]

end Wiring
