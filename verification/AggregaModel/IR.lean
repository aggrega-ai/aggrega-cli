-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.OMap

/-!
# The data a build computes

These structures hold what the compiler's build-tagged capture records about one build, section by
section, in the layout `diffcapture.Record` writes. `AggregaModel.Record` reads that layout into
them.

Two distinctions are kept in the types, because the compiler's behaviour depends on them:

- A section a build did not reach is `none`, and is not the same as an empty one (`some` of an
  empty container). The same holds for a member the layout writes only where there is something to
  say: a provides bag evaluated for no key is `some empty`, and a bag never evaluated is `none`.
- A map is an `OMap`, so the order its keys were written in is part of its value; no field is
  re-sorted.
-/

/-- A provides bag, or any map of text: each key and its text. -/
abbrev Bag := OMap String

/-- An inject mapping: by mechanism, each local key and the provides key it reads. It models
`types.OrderedMap[types.OrderedMap[string]]` as `diffcapture.Mapping` writes it. -/
abbrev Mapping := OMap (OMap String)

/-- An inject pipe as one point of the render left it. `additional` holds the custom mechanisms in
the pipe's own order (sorted within one connection, then in the order the consumer's connections
first name them); `all` is the merged view. A custom mechanism present with no key is an entry
whose bag is empty. It models `diffcapture.PipeSnapshot`. -/
structure Pipe where
  /-- The environment-variable mechanism. -/
  env : Bag
  /-- The file mechanism. -/
  file : Bag
  /-- The argument mechanism. -/
  arg : Bag
  /-- The custom mechanisms, in the pipe's own order. -/
  additional : Mapping
  /-- The merged view of every mechanism. -/
  all : Bag

/-- One alias's entry of a verbose socket: the target as written, empty where the entry names
none, and the inject mapping where the entry writes one. It models `diffcapture.VerboseEntry`. -/
structure VerboseEntry where
  /-- The target as written. -/
  target : String
  /-- The inject mapping, absent where the entry writes none. -/
  inject : Option Mapping

/-- One socket's entries in one of the two authoring forms. It models `diffcapture.Socket`. -/
inductive Socket where
  /-- A list of targets. -/
  | compact (targets : List String)
  /-- Entries keyed by alias. -/
  | verbose (entries : OMap VerboseEntry)

/-- A dependency block, by socket. It models `diffcapture.UsesBlock`. -/
abbrev Uses := OMap Socket

/-- One attachment's connection entries and the block they are written in. It models
`diffcapture.FeatureUses`. -/
structure FU where
  /-- The attachment's Feature type. -/
  type : String
  /-- The attachment's instance name. -/
  instance_ : String
  /-- The surface the block is written on. -/
  surface : String
  /-- The block. -/
  uses : Uses

/-- One Release entry for a connection: the target it names, and whether it creates an edge where
no authored one matches it. -/
structure ReleaseEntry where
  /-- The target the entry names. -/
  target : String
  /-- Whether the entry creates an edge where no authored one matches it. -/
  creates : Bool

/-- The connection entries one component carries on each surface that draws an edge from it. It
models `diffcapture.ConnectionNode`. -/
structure ConnectionNode where
  /-- The component's identity. -/
  id : String
  /-- The module prefix the component's targets are qualified with; empty for the root Aggregate. -/
  prefix_ : String
  /-- The component's own dependency block. -/
  component : Uses
  /-- The connection entries of the component's attachments. -/
  attachments : List FU
  /-- The connection entries of the attachments rendered once for the component's scope. -/
  scope : List FU
  /-- The connection entries of the attachments rendered once for the component's boundary. -/
  boundary : List FU
  /-- The Release's own entries for the component, by socket and then alias. -/
  release : OMap (OMap ReleaseEntry)

/-- Every connection entry the composition's edge pass reads. It models `diffcapture.Connections`. -/
structure Connections where
  /-- One entry per component. -/
  nodes : List ConnectionNode
  /-- Every alias the Aggregate tree publishes, with the component it resolves to. -/
  exports : OMap String
  /-- Every component a false `active` removed. -/
  pruned : List String

/-- One connection edge. A graph edge carries no authored or addressed target and no origin
surface, and holds them empty. It models `diffcapture.Edge`. -/
structure Edge where
  /-- The consuming node. -/
  source : String
  /-- The providing node. -/
  target : String
  /-- The target as authored. -/
  authoredTarget : String
  /-- The target as addressed. -/
  addressedTarget : String
  /-- The socket the edge connects. -/
  socket : String
  /-- The alias of the edge within its socket. -/
  alias : String
  /-- The Feature the edge comes from. -/
  originFeature : String
  /-- The Feature instance the edge comes from. -/
  originFeatureInstance : String
  /-- The surface the edge was written on. -/
  originSurface : String
  /-- Whether the Release created the edge. -/
  originRelease : Bool
  /-- The edge's inject mapping: always present on a graph edge, and on a composition edge only
  where the authored entry writes one. -/
  inject : Option Mapping

/-- One component instance and whether `active` kept it. It models `diffcapture.AuthoredNode`. -/
structure AuthoredNode where
  /-- The component's identity. -/
  id : String
  /-- Whether `active` kept it. -/
  active : Bool

/-- The node set twice: as the composition flattened it, and as the graph carries it. It models
`diffcapture.Nodes`. -/
structure Nodes where
  /-- Every component instance flattening met. -/
  authored : Option (List AuthoredNode)
  /-- The graph's node identities, in graph order. -/
  ir : Option (List String)

/-- One entry of a component's own injection block: the own provides key it reads, or the text its
value template evaluated to. It models `diffcapture.SelfEntry`. -/
inductive SelfEntry where
  /-- Reads the own provides key. -/
  | from_ (key : String)
  /-- The text the value template evaluated to. -/
  | value (text : String)

/-- A component's own injection block as its delivery reads it: by mechanism, each delivery key
and its entry. -/
abbrev SelfEntries := OMap (OMap SelfEntry)

/-- One attachment's inject block as the attachment delivery reads it, with the provides it is read
against. `provides` is `none` where no evaluation was made for the component, which delivers
nothing, and is `some empty` for an evaluation that produced no key. It models
`diffcapture.AttachmentInjectBlock`. -/
structure AttachmentInjectBlock where
  /-- The attachment's name. -/
  attachment : String
  /-- The block's mapping. -/
  mapping : Mapping
  /-- The provides the block is read against. -/
  provides : Option Bag

/-- A node's pipe at each stage it reached. It models `diffcapture.NodePipes`. -/
structure NodePipes where
  /-- Once the component's own injection block delivered. -/
  self : Option Pipe
  /-- Once the component's connections delivered. -/
  edges : Option Pipe
  /-- Once the component's attachments delivered. -/
  attachments : Option Pipe

/-- One connection as a node's templates read it. It models `diffcapture.UsesEntry`. -/
structure UsesEntry where
  /-- The providing node. -/
  target : String
  /-- The socket. -/
  socket : String
  /-- The target's provides, as the connection delivers them. -/
  provides : Bag

/-- The edge coordinates and provides key a placeholder stands for. It models
`diffcapture.LinkKey`. -/
structure LinkKey where
  /-- The consuming node. -/
  source : String
  /-- The providing node. -/
  target : String
  /-- The socket. -/
  socket : String
  /-- The provides key. -/
  providesKey : String
  deriving DecidableEq

/-- A node's pipe around the cross-boundary placeholder stamp. It models `diffcapture.StampSnapshot`. -/
structure Stamp where
  /-- The pipe before the stamp. -/
  before : Pipe
  /-- The pipe after the stamp. -/
  after : Pipe
  /-- The positions of the node's edges the stamp fired for. -/
  firing : List Nat
  /-- The placeholder each fired edge's provides key is written as, each key once. -/
  placeholders : List (LinkKey × String)

/-- Whatever placed an output file, by the coordinates its kind carries. It models
`diffcapture.Producer`. -/
inductive Producer where
  /-- A component's own render, or an attachment rendered with its component; `scope` is the
  attachment's name, empty for the component's own. -/
  | component (name scope : String)
  /-- An attachment rendered once for its boundary; `scope` is the boundary's path. -/
  | feature (name scope : String)
  /-- A provider's assembly of a group's contributors. -/
  | assembly (provider : String) (boundaries : List String)
  /-- A file contributors declared for their boundary's shared output. -/
  | boundaryFile (contributors : List Producer)
  deriving Inhabited

/-- Every producer the build's declarations admit. It models `diffcapture.ProducerUniverse`. -/
structure Universe where
  /-- Every node a Recipe is bound to. -/
  recipes : List String
  /-- Every node and attachment a FeatureRecipe rendering per component is bound to. -/
  featureRecipes : List (String × String)
  /-- Every boundary and boundary attachment a FeatureRecipe rendering once for its boundary is
  bound to. -/
  boundaryFeatures : List (String × String)
  /-- By provider, every boundary holding a contributor that renders through it. -/
  assemblies : OMap (List String)

/-- Where the build's output files came from. It models `diffcapture.OutputRecord`. -/
structure Outputs where
  /-- Every output path, with the producers that placed a file there; a path no producer placed
  has none. -/
  paths : Option (OMap (List Producer))
  /-- Every output path before the cross-boundary link pass. -/
  beforeLink : Option (List String)
  /-- Every producer the declarations admit. -/
  universe_ : Option Universe

/-- What one build computed, in the layout the capture writes. A section the build did not reach is
`none`. It models `diffcapture.Record`. -/
structure Record where
  /-- The row or generator the record belongs to. -/
  id : String
  /-- The node set. -/
  nodes : Option Nodes
  /-- Every connection entry the composition's edge pass reads. -/
  connections : Option Connections
  /-- The composition's edges. -/
  topologyEdges : Option (List Edge)
  /-- The graph's edges. -/
  irEdges : Option (List Edge)
  /-- Every node's evaluated provides, in graph order. A node with no entry is not the same as one
  with an empty bag. -/
  provides : Option (OMap Bag)
  /-- The provides keys each node's Component declares, for the nodes whose declaration was read; a
  node with no entry is not narrowed, and one with an empty list declares no key. -/
  declared : Option (OMap (List String))
  /-- The bag a boundary-scope FeatureRecipe's one evaluation adds over an edge's target bag, by the
  edge's position in the graph, each position once. -/
  augment : Option (List (Nat × Bag))
  /-- Each component's own injection block. -/
  selfInject : Option (OMap SelfEntries)
  /-- Each component's attachments' inject blocks. -/
  attachmentInject : Option (OMap (List AttachmentInjectBlock))
  /-- Each node's pipe at each stage. -/
  pipes : Option (OMap NodePipes)
  /-- Each node's connections as its templates read them, by alias. -/
  uses : Option (OMap (OMap UsesEntry))
  /-- Each node's pipe around the placeholder stamp. -/
  stamp : Option (OMap Stamp)
  /-- Where the output files came from. -/
  outputs : Option Outputs
