// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/trace"
	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/recipepin"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// RendererInput holds all data needed for Step 5 rendering.
type RendererInput struct {
	Graph         *types.IRGraph
	FeatureOrder  ir.FeatureOrder
	ResolveResult *resolver.ResolveResult
	CatalogLookup resolver.CatalogLookup

	// MappingLibraries is the resolved MappingLibrary set (local catalog plus
	// lockfile-pinned libraries bridged in at load), keyed by bare name. It is
	// the source for resolving a Recipe / FeatureRecipe valuesMapping's bare-name
	// `$import: <Library>#/mappings/<entry>` at render. Passing the typed set
	// (not a catalog handle) keeps the renderer decoupled from pkg/catalog. nil
	// when no MappingLibraries are present.
	MappingLibraries map[string]types.MappingLibrary

	// WorkloadLibraries is the local-catalog WorkloadLibrary set, keyed by bare
	// name. It is the source for resolving a Recipe workload's bare-name
	// `$import: <Library>#/workloads/<entry>` at render. The set is sourced from
	// the local catalog only; a remote workload import is not bridged. nil when
	// no WorkloadLibraries are present.
	WorkloadLibraries map[string]types.WorkloadLibrary

	// ArtifactLibraries is the local-catalog ArtifactLibrary set, keyed by bare
	// name. It is the source for resolving a Recipe / FeatureRecipe artifacts
	// entry's bare-name `artifacts.<name>: { $import: <Library>#/artifacts/<entry> }`
	// at render. nil when no ArtifactLibraries are present.
	ArtifactLibraries map[string]types.ArtifactLibrary

	// Lockfile, WorkspaceRoot, and CacheDir together enable orchestrator-
	// side source-artifact resolution. When all three are set, the
	// orchestrator looks up each Recipe's spec.source against
	// Lockfile.SourceArtifacts, verifies the cached archive's full
	// digest, and populates NodeRenderContext.Source with the extracted
	// path — so a remote source resolves to its cache entry and renders.
	// When any of the three is unset, the orchestrator forwards
	// recipe.Spec.Source verbatim: the sourceless, local-path, and
	// no-lockfile code paths. The CLI build and the serve daemon both
	// populate all three — from the loaded lockfile, the workspace root,
	// and the resolved cache directory.
	Lockfile      *lockfile.Lockfile
	WorkspaceRoot string
	CacheDir      string

	// RecordedPins answers the content pins in force for the entity declared in a
	// named document: what the resolution recorded for that entity's remote source
	// and for each file its artifacts entries import. The render compares what it
	// acquired against these, and halts where the two disagree.
	//
	// It is keyed by document path because a lock is defined by the directory it
	// sits in, and it is supplied by the load rather than read here: the entity and
	// the directory it came from are both in hand at load and in no later pass, so
	// asking the filesystem again from inside a render would be a second reading of
	// one fact, free to answer differently from the one the entity itself was
	// resolved under.
	//
	// nil leaves every entity recording nothing. That is the honest reading for a
	// caller that assembles a render's input directly: nothing was recorded for it
	// to compare against, so the pin comparisons conclude nothing rather than
	// approving. An entity resolved from a registry reads the same way — it lives
	// in a cache slot rather than in a directory its author owns, where a lock
	// could sit beside it, so it has no key here.
	RecordedPins recipepin.Lookup

	// Trace, when non-nil, captures per-pass intermediate state under
	// .trace/ (sibling to dist/) for the trace debug surface. nil
	// disables tracing (the orchestrator passes a no-op writer when this
	// field is unset).
	Trace trace.Writer

	// TraceMode decides whether the per-pass capture withholds the data an
	// author declared sensitive. The zero value withholds, so a caller that does
	// not set it gets the safe direction. It is the same value the Trace writer
	// carries, which is what keeps the withholding and the header the writer
	// stamps from disagreeing.
	//
	// It governs the capture surface and nothing else: the key set it decides is
	// read only by the per-pass projection, never by the `inspect` layouts or the
	// diagnostic bodies, each of which reaches the replacement text directly.
	TraceMode trace.Mode

	// YAMLIndent is the indentation width for every rendered YAML artifact.
	// The orchestrator forwards it onto each NodeRenderContext and
	// BoundaryInfo so the marshal sites apply one configured width. Clamped
	// to [2,9] (default 2) at the marshal call; the zero value renders at 2.
	YAMLIndent int

	// PluginPathLookup resolves a pipeline step's plugin URI to its verified
	// .wasm bytes, binding the per-node pipeline executor to the shared
	// plugin-resolution cascade (embed → colocated → local → cache,
	// digest-pin-verified). nil disables pipeline execution: each node's
	// pipeline is validated but not run, and the renderer surfaces a
	// validate-only warning — the non-regression path for callers that do not
	// wire plugin loading.
	PluginPathLookup pluginpath.Lookup

	// ProviderVersion, when non-nil, reports the resolved provider-rendering
	// plugin version behind each node's provider binding — the value of the
	// aggrega.ai/provider-version label and the ordering key for boundary-
	// assembler selection across a mixed-version dispatch group. nil reports
	// every binding as version-less: no node carries a provider-version label,
	// and each group's assembler is its first candidate in node-processing order.
	// The build wiring sets it from the same hybrid dispatch that resolves the
	// rendering engine, so the reported version and the selected engine agree.
	ProviderVersion ProviderVersionResolver

	// NodeProgress, when non-nil, is invoked once per node as the per-node render
	// loop completes each node: done is the 1-based count of nodes rendered so
	// far, total is the graph's node count, and nodeID names the node just
	// finished. It is a diagnostic observation point for a progress surface and
	// must not write to stdout — the rendered file map stays byte-deterministic
	// regardless of whether the hook is set. nil (the common case) skips the
	// call. Mirrors the Trace writer: an opt-in per-node hook, no-op when unset.
	NodeProgress func(done, total int, nodeID string)

	// GraphView presents the finalised graph as the named facts complete once it
	// was built. The render does not produce it: it is built where the graph and
	// the composition below it are both in hand, and travels here so the
	// presentation of what every plugin reports about itself can embed it rather
	// than re-derive the facts it already answers.
	//
	// nil leaves this render unable to present the plugin-report stage at all,
	// which is the honest outcome: a presentation missing the stage it extends
	// would answer every earlier fact from nothing. Supplied, it needs
	// GraphCoordinates beside it, as that field states.
	GraphView constraint.GraphView

	// GraphCoordinates is the node, attachment and connection enumeration the
	// finalised graph carries. The render does not derive it: every axis is
	// settled once the graph is finalised, so it travels here for the rules
	// declared over this render's own products to be invoked over the same
	// coordinates every earlier rule was invoked over.
	//
	// The two travel together. A render handed GraphView without this is refused
	// as a fault in the compiler before anything runs: the rules over the
	// presentation would be invoked over no subject, and a rule invoked zero
	// times reports exactly what a rule that ran and approved reports. An
	// enumeration assembled here instead would present a rule coordinates the
	// facts were not keyed by, so the render does not fill the gap.
	//
	// A render handed neither presents nothing and is asked none of the rules
	// declared over a presentation. That is a real bound, stated rather than left
	// to be discovered: a caller that assembles a render's input directly and
	// supplies neither gets no reading from those rules, and the render's result
	// says so with one notice on its advisory stream, so the skip does not read
	// as rules that ran and approved. The build supplies both.
	GraphCoordinates GraphCoordinates

	// stepDescriptors retains each pipeline-step plugin's describe() self-report
	// for the whole render, so a plugin several steps or several nodes name is
	// described once rather than once per reader. RenderAll installs it and the
	// presentation of what every plugin reports about itself reads through it —
	// the rules over that presentation ask about every step the build declares,
	// so one retention is what keeps a plugin several of them name from being
	// described several times.
	//
	// It is unexported because it is the render's own working state rather than
	// anything a caller supplies: an input built elsewhere leaves it unset, and
	// the presentation is then not built at all. Nothing is described until a
	// reader asks, so installing it loads no plugin.
	stepDescriptors *stepDescriptorMemo

	// hydrated retains, per node, a projection of the mid-render state that node
	// reached before any of its artifact bytes existed. The state itself is a
	// loop-local and is dropped when the node's turn ends; what survives is one
	// field per question declared over that state, so the retention grows with
	// those questions rather than with the node count.
	//
	// It is unexported for the same reason the step-plugin retention is: it is the
	// render's own working state rather than anything a caller supplies. An input
	// built elsewhere leaves it unset and nothing is recorded. RenderAll installs
	// it and publishes it on the result, where it outlives the render's node walk.
	hydrated *hydratedProjections

	// emitted retains, per node, the output names that node's own render emitted
	// and the authored input blocks that produced each. The emitted set itself is
	// a loop-local — accumulated across the render's passes, split by the
	// intermediate flag as the node joins its dispatch group, and dropped when the
	// node's turn ends — so a question about which of a node's blocks met on one
	// name has nothing to read once the render finishes.
	//
	// It is unexported for the same reason the retentions around it are: it is the
	// render's own working state rather than anything a caller supplies. An input
	// built elsewhere leaves it unset and nothing is recorded. RenderAll installs
	// it and publishes it on the result, where it outlives the render's node walk.
	emitted *emittedProjections

	// artifacts retains, per node, the artifact names that node's artifacts walk
	// projected and the bytes each of them evaluated to. The walk's own state is a
	// loop-local and only the provider's returned files survive it, so a question
	// about what an artifact evaluated to has nothing to read once the render
	// finishes.
	//
	// It is unexported for the same reason the retentions above are: it is the
	// render's own working state rather than anything a caller supplies. An input
	// built elsewhere leaves it unset and nothing is recorded. RenderAll installs
	// it and publishes it on the result, where it outlives the render's node walk.
	artifacts *artifactProjections

	// declaredFeatureLeaves answers what one attachment Feature declares sensitive,
	// memoised for the whole render behind the one home for compiling a Feature's
	// schema. It travels on the input because the answer is needed at two places a
	// long way apart — the withholding set assembled beside the node's own
	// declarations, and each attachment's own render dispatch — and a second reader
	// at the far site would be a second copy agreeing on the day it was written.
	//
	// It is unexported for the same reason the retentions above are: it is the
	// render's own working state rather than anything a caller supplies. An input
	// built elsewhere leaves it nil, and a nil reader answers that nothing is
	// declared — the zero value of a declaration set, which marks nothing. That is
	// this axis's safe direction, and it is the opposite of the direction that is
	// safe for withholding, so this reader's answer must never be reused there.
	declaredFeatureLeaves func(featureType string) resolver.SensitiveLeaves

	// declaredComponentLeaves answers what one Component type declares sensitive,
	// through the same memoised reader as declaredFeatureLeaves and for the same
	// reason: the answer is needed far from where the reader is built — at each
	// attachment's render dispatch, for the entries of the lists its context carries,
	// each governed by the Component of the node the entry names.
	//
	// Unexported and nil-safe on the same terms: an input built elsewhere leaves it
	// nil, and nothing is then declared for those entries.
	declaredComponentLeaves func(componentType string) resolver.SensitiveLeaves
}

// NodeProvides holds the resolved provides for all nodes (Pass 1 output).
// Key: nodeID, Value: provides dictionary (key → resolved value string).
type NodeProvides map[string]types.OrderedMap[string]

// NodeDeclaredProvides holds, per node, the set of `provides` keys that node's
// Component declares in spec.schema — the output contract, which is what a
// consumer across a `uses` edge is allowed to read. Key: nodeID, Value: the
// declared key set.
//
// It is computed data, not a catalog handle: whoever builds it has the catalog
// in hand, and the consumer-context projection receives only the finished set.
// That is what keeps the projection catalog-free.
//
// 🔴 The map is deliberately PARTIAL, and a missing node means DO NOT FILTER
// rather than "declares nothing". A node whose Component is absent from the
// catalog view — a relative-path type, a catalog-less path — legitimately has no
// declaration to read, and treating that silence as an empty contract would
// empty the node's whole projected bag instead of narrowing it. Absence of a
// declaration is absence of information, never a declaration of nothing.
type NodeDeclaredProvides map[string]map[string]bool

// NodeLocals holds the resolved locals for all nodes, evaluated in the Pass-1
// preamble ahead of each node's provides.
// Key: nodeID, Value: locals dictionary (key → resolved value string).
//
// The map is the single home of a node's resolved locals: the render passes and
// the assertion pass both read it rather than each re-evaluating the templates,
// so the value an assertion sees and the value a rendered artifact carries come
// from one evaluation.
type NodeLocals map[string]types.OrderedMap[string]

// ProvidesContext is the restricted context available during provides evaluation.
// Only self-contained data: instance_id, values, infra, and the node's own
// resolved locals.
//
// The attachment FeatureRecipe path also evaluates its LOCALS against this type,
// one entry at a time, before it evaluates its provides. Both stages therefore read
// one context shape; what differs is how much of the locals block the Locals field
// carries at each — see that field.
type ProvidesContext struct {
	Context ProvidesContextBlock  `json:"context"`
	Values  types.OrderedMap[any] `json:"values"`
	Infra   types.OrderedMap[any] `json:"infra"`
	// Locals carries EVALUATED locals — never authored template text — and how much
	// of the block it carries follows the stage it is built for.
	//
	// During PROVIDES evaluation it carries the whole resolved block. Both paths
	// that evaluate provides resolve the entity's own locals first and populate this
	// field with the result: the base Recipe pass in its Pass-1 preamble, and the
	// attachment FeatureRecipe path against this same scope. A provides template may
	// therefore read .locals on either path and receives resolved values; naming a
	// key the block does not declare halts rather than rendering empty, because the
	// pillar is an open keyed map and would otherwise resolve the key away.
	//
	// During the attachment path's LOCALS evaluation it carries a PREFIX: at the
	// entry for key k, exactly the entries above k in author order. That is what
	// lets a local read an earlier sibling while a reference to a later one halts
	// rather than rendering empty.
	Locals types.OrderedMap[string] `json:"locals"`
	// AttachmentName is the attachment instance name, populated for every
	// attachment FeatureRecipe's provides evaluation so its provides templates
	// may name the instance they are resolving for. Empty for a base Recipe's
	// provides, which declares this root a narrowing of this type: both the rule
	// over the entry as authored and the evaluation that renders it read that one
	// narrowing, so a base provides referencing the attachment name halts from
	// either of them rather than from whichever runs first.
	//
	// The template key mirrors the field name: it is the published spelling
	// catalog FeatureRecipes read in their `provides` templates, and the two
	// scopes that expose the attachment name — this provides scope and the
	// render scope — publish it under the same key so a template author reads
	// one name at both.
	AttachmentName string `json:"attachment_name,omitempty"`
}

// ProvidesContextBlock holds the two node-scoped identities a provides template
// may read: the node's own identity, and the name its provider gives the
// resources it renders for the node.
type ProvidesContextBlock struct {
	InstanceID string `json:"instance_id"`
	// RenderedName is the name the node's own provider gives the resources it
	// renders for the node — from source the author supplied, or from a workload
	// it synthesizes where it names that workload after a name of its own. Empty
	// where the bound provider derives no such name, which is why the surfaces
	// that cannot supply it refuse the reference rather than rendering it away —
	// see the scopes below.
	//
	// It is the value a producer publishes an address from when the resource being
	// addressed was named by a chart or module its author wrote, or by a provider
	// that reports the name it synthesized under. What is built for the node on a
	// target reporting no name is named after InstanceID instead, and the two are
	// separate concepts rather than two readings of one.
	RenderedName string `json:"rendered_name,omitempty"`
}

// PathTemplateContext is the render context a Release boundary's `directory:` and
// `subDirectory:` templates are evaluated against. It is the single home of the
// variable set those templates may read: the names come from these json tags, and
// each surface states only which of them it refuses. A test walks these tags against
// the published path-template-context schema in both directions, so a name added to
// one without the other fails.
//
// No field carries omitempty, and that is load-bearing rather than an oversight.
// The surface renders under missingkey=error, so an omitted key halts naming the
// key that vanished instead of the reference the author actually wrote. Capability
// and RecipeName are legitimately empty when a `directory:` template is evaluated
// for a whole boundary — there is no single component and so no bound recipe or
// provider — and an empty string is what those templates render today. Dropping
// the keys would turn a rendered empty segment into a halt.
type PathTemplateContext struct {
	// Capability is the per-component provider name the component's recipe binds
	// to. Empty during the boundary-level `directory:` walk, which runs once per
	// boundary rather than once per component: per-provider segregation is the
	// `subDirectory:` concern.
	Capability string `json:"capability"`
	// BoundaryName is the boundary path the template is evaluated for.
	BoundaryName string `json:"boundary_name"`
	// Parameters is the Release-global parameter map. It stays an open map because
	// parameters are Release-authored: there is no declared key set to derive one
	// from, and under missingkey=error an unknown parameter key already halts.
	Parameters map[string]any `json:"parameters"`
	// ComponentID names the component being placed. Meaningful only on the
	// `subDirectory:` surface; the `directory:` surface refuses the reference
	// because a boundary directory is evaluated once for the boundary.
	ComponentID string               `json:"component_id"`
	Manifest    PathTemplateManifest `json:"manifest"`
	// ParentBoundary carries the immediate parent boundary's evaluated directory,
	// name, parameters and cascaded annotations. It stays an open map so that a
	// root-level boundary — which has no parent and therefore contributes an empty
	// map — halts on the KEY the template reached for, naming .directory rather
	// than naming the parent pillar itself.
	ParentBoundary map[string]any `json:"parent_boundary"`
}

// PathTemplateManifest is the Manifest-derived surface a path template may read.
type PathTemplateManifest struct {
	// RecipeName is the bound recipe's name for the component being placed. Empty
	// during the boundary-level `directory:` walk, where no component is bound.
	RecipeName string `json:"recipe_name"`
}
