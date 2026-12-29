// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Phase B sub-pass functions per chapter 16 §5.1. The orchestrator threads a
// single PhaseBState accumulator through B.0 → B.6 in order; each function
// reads from and writes to the state, mutates the TemplateContext where
// the per-pass availability matrix specifies, and propagates errors.
//
// The orchestrator calls these sub-passes directly during production
// render runs. ExecutePhaseB at phase_b.go is a legacy entry point
// retained for the dedicated phase B unit tests; production code paths
// no longer use it.

package renderer

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderctx"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/trace"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/labels"
	"github.com/aggrega-ai/aggrega-cli/pkg/recipepin"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// phaseB0 publishes the node's resolved locals onto the render context and
// evaluates Recipe.Spec.Source as a Go template against the self-contained context
// (instance_id / values / infra / locals; no inject / uses access and no provides).
// Populates ctx.Locals and ctx.Source on success.
//
// localsForNode is the node's locals as Pass 1 resolved them, ahead of that node's
// provides. They arrive resolved rather than being evaluated here so that the
// values a provides template read, the values an assertion sees, and the values a
// rendered artifact carries all come from one evaluation.
//
// The ORDER of the two steps is load-bearing: the locals are published onto the
// context before the source template is evaluated, so a source template reading
// .locals receives resolved values. Reversing the two would deliver an empty
// pillar, and because a locals reference is checked against what the pillar
// carries, it would report every such reference as naming a key the block does not
// declare.
//
// On entry: ctx.Source is nil (sub-pass availability matrix invariant).
// On exit:  ctx.Source carries the resolved source value (string URI or
// structured object); ctx.Locals carries the resolved locals; state.Recipe
// is replaced with a local copy whose Spec.Source carries the resolved
// value (engines downstream consume the resolved form via state.Recipe).
func phaseB0(ctx *types.TemplateContext, state *PhaseBState, localsForNode types.OrderedMap[string]) error {
	if state.Recipe == nil {
		state.PhaseReached = 0
		return nil
	}

	ctx.Locals = localsForNode

	// Read once, ahead of the evaluation that replaces the Recipe with a local
	// copy carrying the resolved source. Both the evaluation below and the trace
	// capture beneath it ask the same question of the same document, and reading
	// it twice around a step that rewrites the value asks it of two different
	// values — the second reading would then answer about the RESULT of the
	// evaluation rather than about whether there was one to run.
	sourceDeclared := recipeSourceDeclared(state.Recipe)

	if sourceDeclared {
		// Read the authored value before the evaluation below replaces it: the
		// anchoring beneath asks what the AUTHOR wrote, and the two are the same
		// value read either side of one step that rewrites it.
		authored := state.Recipe.Spec.Source

		// The locals were published onto the context immediately above, so the source
		// template reads the same resolved values every other reader of this node's
		// locals reads.
		resolvedSource, err := EvaluateRecipeSource(
			state.Recipe.Spec.Source, state.NodeID, ctx.Values, ctx.Infra, ctx.Locals, state.Withheld,
		)
		if err != nil {
			return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{File: state.RecipePath}, fmt.Sprintf("node %q source", state.NodeID))
		}

		// What a relative source produced by a template is resolved against is
		// anchorSourceToDocument's answer, which every template-evaluated source
		// surface shares — see there for why the produced value decides its own
		// treatment.
		resolvedSource, err = anchorSourceToDocument(authored, resolvedSource, state.RecipePath)
		if err != nil {
			return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{File: state.RecipePath}, fmt.Sprintf("node %q source", state.NodeID))
		}
		// Replace state.Recipe with a local copy carrying the resolved
		// source; engines later read state.Recipe.Spec.Source for the
		// final value.
		local := *state.Recipe
		local.Spec.Source = resolvedSource
		state.Recipe = &local
		ctx.Source = resolvedSource
	}

	// Trace points: the source evaluation and the locals publication. The source
	// point fires only where there was a source to evaluate (a sourceless Recipe
	// has no source-eval to capture); the locals point fires unconditionally —
	// every node reaching here publishes its locals, even an empty map.
	if sourceDeclared {
		state.capture(trace.PassPhaseB0, "", ctx)
	}
	state.capture(trace.PassPhaseB0Locals, "", ctx)

	state.PhaseReached = 0
	return nil
}

// phaseB1 evaluates Recipe.Spec.ValuesMapping as a Go template against the
// post–Phase-A inject pipe, populating state.ResolvedValues — the values
// dictionary the provider engine consumes via engine.Render in the sourced
// render path. valuesMapping requires a source (the values-mapping rule,
// enforced at load), so a Recipe reaching B.1 with a non-empty ValuesMapping
// always also declares a source.
func phaseB1(ctx *types.TemplateContext, state *PhaseBState) error {
	if state.Recipe == nil {
		state.PhaseReached = 1
		return nil
	}
	// The omit entries are evaluated here, against the context and the withheld set
	// the values mapping below is evaluated against, so an entry reads exactly what
	// the mapping reads — the name the target gives the node's resources among it,
	// which is what a chart names its own resources after.
	omits, err := EvaluateOmits(state.Recipe.Spec.Omits, ctx, state.Withheld)
	if err != nil {
		return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{File: state.RecipePath}, fmt.Sprintf("recipe %q omits", state.Recipe.Metadata.Name))
	}
	state.Omits = omits

	// The components are evaluated against the same context, so a selector can read
	// what the values handed to the chart were computed from.
	components, err := EvaluateComponents(state.Recipe.Spec.Components, ctx, state.Withheld)
	if err != nil {
		return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{File: state.RecipePath}, fmt.Sprintf("recipe %q components", state.Recipe.Metadata.Name))
	}
	state.setComponents(components)

	tmplText, vmErr := resolveValuesMappingText(state.Recipe.Spec.ValuesMapping, state.Recipe.Metadata.Name, "Recipe", state.MappingLibraries)
	if vmErr != nil {
		return vmErr
	}

	if tmplText == "" {
		// No valuesMapping declared — flatten the values pillar as the
		// engine input. Matches today's ExecutePhaseB behaviour.
		state.ResolvedValues = flattenOrderedMap(ctx.Values)
		// This branch is the ONLY one whose resolved keys are the authored leaf
		// paths, so it is the only one that can record the fact. Recorded here
		// rather than re-answered downstream: reading the Recipe's values mapping
		// a second time to reach the same conclusion would be two readings of one
		// declaration, free to disagree once either moves.
		state.ValuesAreDeclaredLeaves = true
		state.PhaseReached = 1
		return nil
	}

	var values valuesMappingOutput
	marked, err, decodeErr := evalValuesMapping(
		fmt.Sprintf("valuesMapping[%s]", state.Recipe.Metadata.Name),
		tmplText,
		ctx,
		state.Withheld,
		&values,
	)
	if err != nil {
		return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{File: state.RecipePath}, fmt.Sprintf("recipe %q valuesMapping", state.Recipe.Metadata.Name))
	}
	if decodeErr != nil {
		return cerrors.Wrap(decodeErr, cerrors.CatalogError, cerrors.SourceLocation{File: state.RecipePath}, fmt.Sprintf("recipe %q valuesMapping output is not valid YAML", state.Recipe.Metadata.Name))
	}
	state.ResolvedValues = map[string]any(values)
	// This branch is the only one whose values a mapping produced, so it is the
	// one that records the fact, as the branch above records its own.
	state.ValuesMapped = true
	// Whether the mapping's output depends on a value an author declared sensitive,
	// as the evaluation above decided it: a static reading over the plugin marking
	// of the set its failure is withheld by, then evaluations replacing every value
	// that whole set names.
	state.SensitiveValues = marked
	// Trace point: B.1 valuesMapping output (slot 07).
	state.capture(trace.PassPhaseB1, "", ctx)
	state.PhaseReached = 1
	return nil
}

// phaseB2 evaluates Recipe.Spec.Workload — inline content or the file
// referenced by its `$import:` directive — parses the rendered output via
// yaml.Unmarshal into a *types.Workload, then runs the validators in order:
//
//  1. validator.ValidateWorkload — schema validation against the embedded
//     Workload JSON Schema.
//  2. validator.FoldWorkloadConnections — every entry naming a connection is
//     folded onto the slot name the compiler composes for that connection's
//     attachment, refusing a connection the component does not draw and a slot
//     its socket does not declare. Everything below reads the folded Workload.
//  3. validator.ValidateWorkloadAttachments — cross-entity check against the
//     slot allowlist: the Component's featuresSchema, and each connection's
//     socket slots under their composed names.
//  4. validator.ValidateWorkloadResourceReferences — every attachments entry's
//     slot must expose the provides keys (name, key) the synthesizer reads to
//     resolve the reference; checked against the slot's resolved provides on
//     the template context — the same bag the synthesizer reads, so the base
//     and FeatureRecipe paths check uniformly.
//
// On all pass: state.ParsedWorkload and ctx.Workload populate with the folded
// Workload. Any failure stops the build before B.3 runs; failures carry
// CATALOG_ERROR-prefixed messages with field paths, and each states the Recipe's
// workload entry as where it points (atWorkloadEntry).
//
// slots carries the owner's own slots (the Component's FeaturesSchema, or the
// implemented Feature's for an attachment's FeatureRecipe) and the connections
// the component draws with their sockets' slots. An empty value is acceptable
// when the Recipe's Workload names no slot.
func phaseB2(ctx *types.TemplateContext, state *PhaseBState, slots validator.WorkloadSlots) error {
	if state.Recipe == nil {
		state.PhaseReached = 2
		return nil
	}

	workloadText, wlErr := resolveWorkloadText(state.Recipe.Spec.Workload, state.Recipe.Metadata.Name, state.WorkloadLibraries)
	if wlErr != nil {
		return state.atWorkloadEntry(wlErr)
	}
	if workloadText == "" {
		state.PhaseReached = 2
		return nil
	}

	var w types.Workload
	output, err, decodeErr := EvalTemplateDecoded(
		fmt.Sprintf("workload[%s]", state.Recipe.Metadata.Name),
		workloadText,
		ctx,
		state.Withheld,
		&w,
	)
	if err != nil {
		return state.atWorkloadEntry(cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{File: state.RecipePath}, fmt.Sprintf("recipe %q workload template", state.Recipe.Metadata.Name)))
	}
	if decodeErr != nil {
		return state.atWorkloadEntry(validator.NewWorkloadPipelineError(state.RecipePath, state.RecipeName, state.RecipeVersion,
			"the workload template's output is not valid YAML: "+decodeErr.Error()))
	}

	// Whether the document the checks below judge was produced from a value an
	// author declared sensitive, asked of the template's references before any
	// check runs and over the declarations as read — never over the capture's set,
	// whose escape hatch must not change what a failure says. A rendered document's
	// fields carry no link back to the data the template read, so which of its
	// values came from a declared datum cannot be told field by field; where the
	// template read any, every finding a check reports is worded without the value
	// it found. That is the fail-safe direction: a finding at a position no
	// declared datum reached loses its value text too.
	//
	// The answer recorded for the provider guest, which synthesizes from this
	// document and words its own refusals over it, is the same question asked of the
	// set's plugin marking: what the set names inside lists governs these checks'
	// findings and not what the guest is handed (redact.Keys.PluginMarking).
	withholdFindings := workloadReadsWithheld(workloadText, state.Withheld)
	state.SensitiveWorkload = workloadReadsWithheld(workloadText, state.Withheld.PluginMarking())
	var validation []validator.WorkloadValidationOption
	if withholdFindings {
		validation = append(validation, validator.WithholdRenderedValues())
	}

	// Both checks run, and the near-duplicate is deliberate: they validate two
	// different instances against one schema and reject disjoint classes. The
	// rendered bytes carry keys the typed model does not name, which the decode
	// discards, so only the bytes check can see a stray or misspelled key. The
	// decoded value elides a field whose value is the zero value, so only the
	// typed check can see a schema-required field the document supplied empty.
	// Deleting either loses a rejection class the other cannot observe.
	if err := validator.ValidateWorkloadBytes([]byte(output), state.RecipePath, state.RecipeName, state.RecipeVersion, validation...); err != nil {
		return state.atWorkloadEntry(err)
	}
	if err := validator.ValidateWorkload(&w, state.RecipePath, state.RecipeName, state.RecipeVersion, validation...); err != nil {
		return state.atWorkloadEntry(err)
	}
	// The fold runs before every check that reads a slot, so those checks — and
	// the provider that resolves the folded Workload — read an entry naming a
	// connection's slot exactly as they read one naming the Component's own.
	checked, err := validator.FoldWorkloadConnections(&w, slots, state.RecipePath, state.RecipeName, state.RecipeVersion)
	if err != nil {
		return state.atWorkloadEntry(err)
	}
	if err := validator.ValidateWorkloadAttachments(&w, checked, state.RecipePath, state.RecipeName, state.RecipeVersion); err != nil {
		return state.atWorkloadEntry(err)
	}
	// Referenceability reads each slot's resolved provides from the template
	// context — the same bag the synthesizer reads to render the reference — so
	// the base and FeatureRecipe workload paths (the latter renders against a
	// shallow copy of this context) are checked uniformly.
	if err := validator.ValidateWorkloadResourceReferences(&w, AttachmentProvidesFromContext(ctx), state.RecipePath, state.RecipeName, state.RecipeVersion); err != nil {
		return state.atWorkloadEntry(err)
	}

	// What a display SHOWS in place of this document is decided HERE, where the
	// template's text is already resolved. An imported workload's text is not on
	// the Recipe, so resolving it anywhere upstream to answer the same question
	// would be two resolutions of one text and two chances to disagree. This
	// sub-pass runs before the first pass that projects .workload, so the display
	// is settled before anything could show it.
	//
	// The re-render is built against the context as the real evaluation saw it,
	// which is why it runs before ctx.Workload is set: a template reading
	// .workload would otherwise see a document the real render did not have.
	if trace.Captures(state.Trace) && workloadReadsWithheld(workloadText, state.Redact) {
		if shown, produced := renderWorkloadForDisplay(state.Recipe.Metadata.Name, workloadText, ctx, state.Redact, slots); produced {
			state.DisplayWorkload = shown
			state.Redact.Workload = redact.WorkloadSubstituted
		} else {
			state.Redact.Workload = redact.WorkloadUnavailable
		}
	}

	state.ParsedWorkload = &w
	ctx.Workload = &w
	// Trace point: B.2 parsed workload (slot 08).
	state.capture(trace.PassPhaseB2, "", ctx)
	state.PhaseReached = 2
	return nil
}

// workloadKey is the key a Recipe or a FeatureRecipe authors its Workload under.
const workloadKey = ".spec.workload"

// atWorkloadEntry states, on a refusal about the Workload this state's Recipe
// produced, the document the Recipe was read from and the key its Workload is
// authored under, for a surface that places a finding where its author edits it.
// It adds nothing to the text the refusal prints.
//
// The key, and never a line inside the Workload's template. A check judges the
// template's OUTPUT, and a template renders lines its author never wrote — a loop,
// a condition, a text imported from a file or a library — so a line of the
// rendered document does not map to a line of the authored one in general, and a
// guessed line would point the author somewhere the fault is not. The paths a
// finding names inside the rendered Workload stay in its text.
//
// A state holding no document states nothing, which leaves the refusal exactly as
// it was raised.
func (s *PhaseBState) atWorkloadEntry(err error) error {
	return cerrors.Locate(err, cerrors.SourceLocation{File: s.RecipePath, Locator: workloadKey})
}

// phaseB3 projects Recipe.Spec.Artifacts — each entry is either inline content
// or a file referenced by its `$import:` directive — the third input kind per
// chapter 16. The host builds an ArtifactsProjection (the $import read, the
// template parse pre-check, the Go-template evaluation, and the build-provenance key
// computation — the generic, invariant-forced work) and hands it to the
// provider's [Provider.EmitArtifacts], which decides the output format, the
// provenance placement, the output path, and the final bytes. Each returned file
// carries its own EmitOrigin tag (artifacts-inline / artifacts-import) so the
// filename-collision rule can name every contributor on a clash.
//
// This pass makes no capability check of its own: which input kinds a provider
// may be handed is settled once per node, before any render dispatch, by the
// central input-kind gate reading the provider's declared contract.
func phaseB3(ctx context.Context, tmplCtx *types.TemplateContext, state *PhaseBState, engine Provider, nodeCtx NodeRenderContext) error {
	if state.Recipe == nil {
		state.PhaseReached = 3
		return nil
	}
	if state.Recipe.Spec.Artifacts.Len() == 0 {
		state.PhaseReached = 3
		return nil
	}
	// A build supplies the presentation every artifact entry is read through: the
	// node's own for a node's render, the owner for an attachment's or a
	// boundary-scope FeatureRecipe's. A state that was handed the graph's
	// presentation and still holds neither is a chain that broke inside this
	// package, and the walk would then read no pillar and ship a reference to an
	// undeclared one as a placeholder, which reads exactly like a walk that ran and
	// approved. A render whose input was assembled without that presentation is
	// asking for a render rather than a build and is not refused.
	if state.callerPresentationSupplied && state.hydratedFacts == nil && state.attachmentHydrated == nil {
		return compilerFaultHalt(cerrors.SourceLocation{File: artifactFindingFile(state)},
			"the artifacts could not be checked against the pillars the Recipe declares — internal error: "+
				"the render published no view over its mid-render state. This is a fault in the compiler "+
				"rather than in the Recipe, so there is nothing to correct in the catalog")
	}
	leftDelim, rightDelim := engine.ArtifactTemplateDelimiters()
	proj, err := buildArtifactsProjection(ctx.Err, tmplCtx, state, nodeCtx, leftDelim, rightDelim)
	if err != nil {
		return err
	}
	files, err := engine.EmitArtifacts(ctx, proj, nodeCtx)
	if err != nil {
		return err
	}
	state.EmittedFiles = append(state.EmittedFiles, files...)
	// Trace point: per-emitted-artifact (slot 09). One trace event per file
	// emitted by phaseB3, named by the original filename. Only files tagged
	// with an artifacts origin are captured here; phaseB4 (synthesis) is the
	// site of slot 10's per-file trace.
	for _, f := range files {
		if !f.Origin.IsArtifact() {
			continue
		}
		state.capture(trace.PassPhaseB3, f.Name, tmplCtx)
	}
	state.PhaseReached = 3
	return nil
}

// phaseB3Boundary evaluates the files a node's Recipe contributes to the shared
// output of the boundary it renders in, and holds them on the state for the
// node's dispatch group to merge and write.
//
// It runs beside the artifacts pass and against the same context, because the
// block is evaluated as an artifacts block is — with the delimiter pair the
// provider declares for its artifact files. Whether the provider accepts the files
// at all was settled before any node rendered, by the rule over the provider's
// declared claim, so nothing here asks it again. Nothing is handed to the
// provider.
func phaseB3Boundary(tmplCtx *types.TemplateContext, state *PhaseBState, engine Provider) error {
	if state.Recipe == nil || state.Recipe.Spec.Boundary.Artifacts.Len() == 0 {
		return nil
	}
	leftDelim, rightDelim := engine.ArtifactTemplateDelimiters()
	files, err := buildBoundaryArtifacts(tmplCtx, state, leftDelim, rightDelim)
	if err != nil {
		return err
	}
	state.BoundaryArtifacts = files
	return nil
}

// phaseB4 hands the parsed Workload to the provider's
// [Provider.SynthesizeWorkload] when state.ParsedWorkload != nil. Sourced-mode
// Recipes (no parsed Workload) are a no-op at B.4 — their files are
// produced by engine.Render at the orchestrator level.
func phaseB4(ctx context.Context, tmplCtx *types.TemplateContext, state *PhaseBState, engine Provider, nodeCtx NodeRenderContext) error {
	if state.ParsedWorkload == nil {
		state.PhaseReached = 4
		return nil
	}
	// The context is this dispatch's own copy, so the workload's marking travels
	// with this synthesis alone and never onto a render that carries no workload.
	nodeCtx.SensitiveWorkload = state.SensitiveWorkload
	files, err := dispatchWorkloadSynthesis(ctx, engine, tmplCtx, state.ParsedWorkload, nodeCtx)
	if err != nil {
		return cerrors.Wrap(err, cerrors.TranslationError, cerrors.SourceLocation{File: state.RecipePath}, fmt.Sprintf("node %q workload synthesis", state.NodeID))
	}
	state.EmittedFiles = append(state.EmittedFiles, files...)
	// Trace point: per-synthesized-file (slot 10). One trace event per file
	// emitted by phaseB4, named by the original filename. Filter by origin:
	// EmitOriginWorkload (workload-mode synthesis) and EmitOriginSource
	// (rare; sourced-and-workload coexistence) are the slot's contributors.
	for _, f := range files {
		if f.Origin != EmitOriginWorkload && f.Origin != EmitOriginSource {
			continue
		}
		state.capture(trace.PassPhaseB4, f.Name, tmplCtx)
	}
	state.PhaseReached = 4
	return nil
}

// phaseB6 runs FeatureRecipe Resource Generation (chapter 16). It walks ONE
// sequence of attachments and renders every one of them through the same path:
// derive the attachment-scoped context, evaluate the FeatureRecipe's locals and
// valuesMapping against it, dispatch to the engine named by the FR's own
// provider, run the FR's pipeline when it declares one, and emit the FR's files
// under the attachment's output prefix.
//
// attachmentRenderSequence assembles that sequence from the node's single IR
// attachment bucket, in the cascade order the IR recorded — every attachment the
// node holds, credential-handling ones included — applying the
// participatesInRenderSequence guard uniformly: an
// attachment is admitted when its FeatureRecipe generates a resource of its own
// or declares a pipeline, whichever bucket it came from. An attachment doing
// neither emits nothing here — an inject-only FeatureRecipe contributes through
// Phase A, a pure-wiring one through the uses-edge its Feature carries. What
// varies between attachments is DATA on the queued item (its context pillars,
// the delivery pipe a credential populates, its output prefix), never a second
// render path.
//
// An attachment admitted for its pipeline alone renders no files of its own: it
// carries no render input, so the render passes below emit nothing for it and
// its pipeline's whole effect is what it patches or emits into the host.
//
// The attachment-scoped context is also where the connections made TO the host
// appear, at .context.used_by, read from state.InboundEdges. They are carried on
// the templates that produce the attachment's own resources — its valuesMapping,
// its workload and its artifacts — and on none whose output can land in the host's
// own: Phase A's injectMapping writes onto the host's delivery pipe, and a pipeline
// step may rewrite the host's documents, so both read a context without them. That
// is what keeps the host's rendered bytes independent of who connects to it while
// an attached Feature that restricts or describes those connections can read them.
//
// The host's own render facts appear at .context.render_facts on every template
// of this context, pipeline steps included: they come from the host's own render
// alone, so nothing that reads them makes the host's bytes depend on who connects.
// Where the host's Recipe declares components they appear by component as well, at
// .context.components, on the same terms.
// Each caller's render facts appear on its .context.used_by entry only for an
// attachment rendered after every node — one whose FeatureRecipe declares it reads
// them — because before then a caller later in the walk has not rendered.
//
// A FeatureRecipe declaring spec.executionScope: boundary takes the
// boundary-scope dispatch instead: dedup by (boundary_path, fr_instance),
// evaluate against the boundary-scope TemplateContext (.boundary.* pillars in
// place of the per-component .context.*), and route output via boundaryFRState
// for post-loop assembly. See boundary_fr.go for the full lifecycle. The scope
// is read from the FeatureRecipe, so it governs every attachment identically.
//
// An attachment whose FeatureRecipe declares it reads its callers' render facts,
// and renders per component, is not rendered here: it is returned held, with the
// pass value this turn captured, and the orchestrator renders it after every
// node has rendered — through the same body, from the same host state, with its
// output placed by the same routing. Every other attachment renders here, so a
// node none of whose attachments declares it renders exactly as it would with no
// such pass at all.
//
// The output's files are a map of prefixed paths (e.g.
// "features/api/mon/deployment.yaml") to file contents (the FR's own generated
// files), and its hostPatched a second map of host-document modifications keyed
// by their original emitted path. A component-scope FeatureRecipe's pipeline may
// /host PATCH the host component's existing documents or /host EMIT new ones;
// both surface in the hostPatched map. The orchestrator merges both into the host
// node's dispatched file map via the per-path merge conduit — the host docs were
// snapshotted before this sub-pass ran, so write-back must flow through the
// return value, not by mutating state.EmittedFiles (inert post-snapshot).
//
// Its contributions carry every attachment the orchestrator has to route as a
// contributor of the host's dispatch group, one entry per attachment. An entry
// carries either the output handed to that group's assembler or the position the
// output was written at instead, never both — and the output handed over is
// deliberately ABSENT from the path map above, because content handed to an
// assembler and also written beside the assembled document would be delivered
// twice. Which of the two an attachment's output takes needs both providers: the
// host's decides whether its group folds anything, and the attachment's decides
// whether what it rendered is in the shape that group's assembler reads. One
// answer covers the whole of an attachment's output, so the two cannot overlap.
//
// hostNestsContributors reports whether the host's dispatch group places each of
// its contributors under a position of its own. It selects which of the two
// placements an attachment's own output takes: where the group does, the
// attachment is a contributor with a position of its own and its files are
// carried out under their bare names to be keyed at it; where it does not, there
// is no position to be given, so the coordinates go into the filename and the
// files are written into the host's map here. It is a property of the dispatch
// group this node's output joins rather than of this loop, which the orchestrator
// settles around it.
//
// hostOwn is the host component's own emitted documents (the cross-entity
// surface a component-scope FR pipeline reads as /host). hostIsAssembler
// reports whether the host's provider renders pre-assembly fragments; a /host
// PATCH against an assembler host halts (post-assembly phase territory).
// hostProvider is the host component's recipe provider — the provider rendering
// the /host documents, against which a host-scope pipeline step's
// targets is enforced. renderCtx is the render-time context every
// pipeline step receives.
func phaseB6(
	ctx context.Context,
	tmplCtx *types.TemplateContext,
	state *PhaseBState,
	featureRefs []FeatureRecipeRef,
	engineFactory EngineFactory,
	allProvides NodeProvides,
	recipeLookup RecipeLookup,
	nodeCtx NodeRenderContext,
	boundaryFRState *BoundaryFRState,
	graph *types.IRGraph,
	release *types.Release,
	boundaryAnnotations map[string]types.OrderedMap[string],
	input RendererInput,
	hostOwn []EmittedFile,
	hostIsAssembler bool,
	hostProvider string,
	hostNestsContributors bool,
	renderCtx renderctx.RenderContext,
) (attachmentOutput, *heldAttachments, error) {
	nodeID := state.NodeID

	// The node's attachment entries supply the pillar the render context does
	// not carry — the authored delivery pipe. Order comes from featureRefs (the
	// cascade order the IR recorded); this map supplies the per-attachment data.
	var nodeAttachments types.OrderedMap[types.IRFeatureEntry]
	if graph != nil {
		nodeAttachments, _ = graph.Spec.FeatureValuesMapping.Get(nodeID)
	}

	// The platform annotations authored for the scope every component-scope
	// attachment below renders into. An attachment's output lands in the host
	// node's boundary directory, so the set that reaches it is the host node's own
	// platform set — read here from the ordered IR node rather than from the render
	// context's flattened copy, so the advisory stream each render raises is
	// byte-stable across runs of identical input.
	var nodeAnnotations types.OrderedMap[string]
	if graph != nil {
		if hostNode, ok := graph.Spec.Nodes.Get(nodeID); ok {
			nodeAnnotations = nodePlatformAnnotations(hostNode)
		}
	}

	// The host's own render facts, keyed for a template once: the host's own
	// render has finished by now, and nothing an attachment renders is recorded
	// among them, so every attachment of the host — in its turn or after the walk —
	// reads the same facts.
	hostRenderFacts, err := renderFactsOnContext(state.RenderFacts)
	if err != nil {
		return attachmentOutput{}, nil, cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{Instance: nodeID},
			fmt.Sprintf("node %q render facts", nodeID))
	}
	// The same facts by component, where the host's Recipe declares components.
	hostComponents, err := state.hostComponentsOnContext(graph, input.CatalogLookup)
	if err != nil {
		return attachmentOutput{}, nil, cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{Instance: nodeID},
			fmt.Sprintf("node %q render facts", nodeID))
	}

	// Everything an attachment's render reads of its host, held in one value. It
	// is the value the declared pass after the node walk renders from too, which is
	// what keeps an attachment rendered there from being handed anything its host's
	// turn would not have handed it: the state, the context, the host's render
	// facts and the render context are the ones this turn holds, kept by reference
	// rather than assembled again.
	//
	// The running host document set travels on it, threaded across the attachment
	// sequence: each component-scope FR's pipeline sees the host documents as
	// modified by the FRs that ran before it (the Onion-order cascade), so a later
	// FR patches on top of an earlier FR's host changes. Non-intermediate host docs
	// only — intermediate fragments are not discrete /host targets.
	pass := &attachmentPass{
		tmplCtx:               tmplCtx,
		state:                 state,
		engineFactory:         engineFactory,
		recipeLookup:          recipeLookup,
		nodeCtx:               nodeCtx,
		input:                 input,
		hostIsAssembler:       hostIsAssembler,
		hostProvider:          hostProvider,
		hostNestsContributors: hostNestsContributors,
		renderCtx:             renderCtx,
		nodeAnnotations:       nodeAnnotations,
		hostRenderFacts:       hostRenderFacts,
		hostComponents:        hostComponents,
		runningHost:           nonIntermediateFiles(hostOwn),
	}
	out := newAttachmentOutput()
	var held *heldAttachments

	// ONE attachment render loop over ONE sequence. The sequence carries every
	// attachment the node holds that has work here — a resource of its own to
	// generate, a pipeline to run, or both; the per-attachment differences travel
	// as data on the item, so the render path below exists exactly once.
	for seqIndex, item := range attachmentRenderSequence(tmplCtx, nodeID, featureRefs, nodeAttachments, state.AttachmentProvides) {
		fr := item.FR

		if fr.Spec.ExecutionScope == executionScopeBoundary && boundaryFRState != nil {
			// Walk up from the component's boundary path to find the
			// ANCESTOR boundary that holds this FR-instance attachment
			// (the IR builder's Tier-4 propagation may have inherited
			// the attachment from a parent boundary; the dedup key is the
			// owning boundary, not the component's containing boundary).
			owningBP := findFRAttachmentBoundary(graph.Spec.BoundaryFeatures, state.BoundaryPath, item.Instance)
			key := boundaryFRKey{BoundaryPath: owningBP, FRInstance: item.Instance}
			if boundaryFRState.Dedup[key] {
				continue // FR already ran for this boundary
			}
			boundaryFRState.Dedup[key] = true
			if err := dispatchBoundaryScopeFR(
				ctx, fr, item.Instance, key, state, boundaryFRState,
				nodeCtx, engineFactory, recipeLookup, graph, release, boundaryAnnotations, allProvides, input,
			); err != nil {
				// This envelope is the outermost one the halt carries, so its category
				// is the one the diagnostic heads with — and the dispatch hands back
				// the shared render's errors as well as its own, a provider's fault
				// among them. So the category is read off the condition, exactly as the
				// render beneath it reads it, rather than fixed here.
				return attachmentOutput{}, nil, cerrors.Wrap(err, renderHaltCategory(err), cerrors.SourceLocation{Instance: nodeID}, fmt.Sprintf("node %q boundary-scope attachment %q", nodeID, item.Instance))
			}
			continue
		}

		// An attachment whose FeatureRecipe declares it reads the render facts of
		// its callers or of its targets is held for the pass after every node has
		// rendered, and is otherwise untouched: it renders there through this same
		// body, from this same pass value, in the position it holds in this
		// sequence.
		if rendersAfterTheNodes(fr) {
			if held == nil {
				held = &heldAttachments{pass: pass}
			}
			held.items = append(held.items, heldAttachment{seqIndex: seqIndex, item: item})
			continue
		}

		if err := pass.render(ctx, seqIndex, item, false, &out); err != nil {
			return attachmentOutput{}, nil, err
		}
	}

	state.PhaseReached = 6
	return out, held, nil
}

// renderHaltCategory returns the category a crossing files a render's halt under
// when the halt reaches it without a category the crossing should keep: a catalog
// fault, unless the condition the halt carries names the provider as the one who
// must act. A provider that rendered non-deterministically is that exception — the
// fault is in the provider, not in the entry that happened to route through it —
// so it is a translation fault on every crossing that asks here, as it is on the
// source-render and workload-synthesis crossings that file a provider's errors as
// translation faults outright.
//
// The category is derived from the crossing and the condition together: the
// crossing supplies the default and the condition overrides it. This is the one
// reading of that rule, and every crossing that re-files a render's error asks it,
// because the outermost envelope's category is the one a diagnostic heads with — a
// crossing fixing its own category over an error it was handed would file one
// condition under two categories depending on the path it took.
func renderHaltCategory(err error) cerrors.Category {
	if errors.Is(err, ErrRenderNondeterministic()) {
		return cerrors.TranslationError
	}
	return cerrors.CatalogError
}

// readsCallerRenderFacts reports whether a FeatureRecipe declares that its
// templates read what its callers rendered. It is the one reading of that
// declaration, so the render deciding where an attachment renders and the rule
// refusing a template that reads the facts undeclared cannot come to read it
// differently.
func readsCallerRenderFacts(fr *types.FeatureRecipe) bool {
	return fr != nil && fr.Spec.ReadsCallerRenderFacts
}

// readsTargetRenderFacts reports whether a FeatureRecipe declares that its
// templates read what the components its host is wired to rendered. It is the one
// reading of that declaration, for the reason readsCallerRenderFacts is the one
// reading of its own: the render deciding where an attachment renders and what it
// is handed, and the rule refusing a template that reads the facts undeclared,
// cannot come to read it differently.
func readsTargetRenderFacts(fr *types.FeatureRecipe) bool {
	return fr != nil && fr.Spec.ReadsTargetRenderFacts
}

// rendersAfterTheNodes reports whether an attachment of fr renders in the pass
// after every node has rendered rather than in its host's turn: it does exactly
// when its FeatureRecipe declares it reads the render facts of its callers, of its
// targets, or of both, and renders per component.
//
// Both declarations are read here and nowhere else decides it, so there is one
// later pass whichever key moved an attachment into it: the two differ only in
// which connections' facts the attachment is handed there, never in when it
// renders.
//
// A FeatureRecipe that renders once for a boundary is not held, whatever it
// declares. Such a render belongs to the boundary rather than to any component,
// and where it renders is settled by its own dispatch.
func rendersAfterTheNodes(fr *types.FeatureRecipe) bool {
	return (readsCallerRenderFacts(fr) || readsTargetRenderFacts(fr)) &&
		fr.Spec.ExecutionScope != executionScopeBoundary
}

// attachmentOutput is what one run of the component-scope attachment render hands
// the orchestrator to place in the host's dispatch group: files written into the
// host's own file map, host documents a pipeline rewrote or added keyed by their
// emitted path, the attachments to route as contributors of the group, and the
// host-scope pipelines deferred to the group's assembly.
//
// It is produced twice for a node carrying an attachment held for the pass after
// the node walk — once in the host's turn, once in that pass — and both are
// placed by the same routing, which is what makes an attachment rendered in the
// later pass land exactly where one rendered in the host's turn does.
type attachmentOutput struct {
	files         map[string][]byte
	hostPatched   map[string][]byte
	contributions []attachmentContribution
	deferred      []DeferredPatch
}

// newAttachmentOutput returns an empty output with its maps allocated, so a render
// writes into it without checking.
func newAttachmentOutput() attachmentOutput {
	return attachmentOutput{files: map[string][]byte{}, hostPatched: map[string][]byte{}}
}

// attachmentPass is everything a component-scope attachment's render reads of
// its host, captured in the host's turn.
//
// It is one value because the attachment pass runs at two moments — in the
// host's turn, and after every node has rendered for an attachment that reads
// the render facts of its callers or of its targets — and both must render from
// the same host state. The
// fields are the host's own values, held by reference where they are references:
// the state an attachment records its derived names, facts and warnings onto is
// the host's, and the context it derives its own from is the one the host
// rendered against. Nothing here is recomputed for the later pass, because a
// recomputation is a second derivation that agrees only until it does not.
//
// runningHost is the one field the pass itself moves: each attachment's pipeline
// sees the host documents as every attachment rendered before it left them.
type attachmentPass struct {
	tmplCtx               *types.TemplateContext
	state                 *PhaseBState
	engineFactory         EngineFactory
	recipeLookup          RecipeLookup
	nodeCtx               NodeRenderContext
	input                 RendererInput
	hostIsAssembler       bool
	hostProvider          string
	hostNestsContributors bool
	renderCtx             renderctx.RenderContext
	nodeAnnotations       types.OrderedMap[string]
	hostRenderFacts       *types.OrderedMap[[]any]
	hostComponents        types.OrderedMap[types.TemplateComponent]
	runningHost           []EmittedFile
}

// heldAttachments are the attachments of one host held for the pass after every
// node has rendered, in the order they hold in the host's sequence, beside the
// pass value their host's turn captured.
type heldAttachments struct {
	pass  *attachmentPass
	items []heldAttachment
}

// heldAttachment is one held attachment and the position it holds in its host's
// attachment sequence — the position a deferred host-scope pipeline is replayed
// at, which is the same whichever pass the attachment rendered in.
type heldAttachment struct {
	seqIndex int
	item     attachmentRenderItem
}

// heldAttachmentHost is one node carrying an attachment held for the pass after
// the node walk, with the coordinates its own turn settled for placing that
// attachment's output: the dispatch group it joined and its position in the walk,
// which orders a deferred host-scope pipeline's replay.
type heldAttachmentHost struct {
	nodeID       string
	boundaryPath string
	nodeOrder    int
	key          dispatchKey
	held         *heldAttachments
}

// render renders every held attachment of one host, in sequence order, each
// handed the render facts its host's callers and its host's targets reported.
//
// What the callers and the targets reported is gathered once by the caller of
// this method, from every node's record as its own turn left it, and handed to
// every held attachment of the host alike: a held attachment never reads what
// another held attachment rendered, which is what keeps the pass free of any order
// among held attachments. Which of the two an attachment's context carries is its
// own FeatureRecipe's declaration, read where the context is built.
func (h *heldAttachments) render(
	ctx context.Context,
	callers []callerRenderFacts,
	targets types.OrderedMap[renderFactsRecord],
) (attachmentOutput, error) {
	out := newAttachmentOutput()
	for _, held := range h.items {
		item := held.item
		item.CallerRenderFacts = callers
		item.TargetRenderFacts = targets
		if err := h.pass.render(ctx, held.seqIndex, item, true, &out); err != nil {
			return attachmentOutput{}, err
		}
	}
	return out, nil
}

// render renders one component-scope attachment of the pass's host into out.
//
// afterTheNodes says which pass it renders in. The render is the same body at
// either moment, and the one thing the moment decides is whether the attachment
// can be handed the render facts of its host's callers and targets: only after
// every node has rendered are they complete, so only then are they on its context
// — each set only where the attachment's FeatureRecipe declares it reads it.
func (p *attachmentPass) render(
	ctx context.Context,
	seqIndex int,
	item attachmentRenderItem,
	afterTheNodes bool,
	out *attachmentOutput,
) error {
	fr := item.FR
	nodeID := p.state.NodeID
	tmplCtx, state, input, nodeCtx := p.tmplCtx, p.state, p.input, p.nodeCtx
	engineFactory, recipeLookup := p.engineFactory, p.recipeLookup
	hostIsAssembler, hostProvider, hostNestsContributors := p.hostIsAssembler, p.hostProvider, p.hostNestsContributors
	renderCtx, nodeAnnotations := p.renderCtx, p.nodeAnnotations

	frCtx := attachmentFRContext(tmplCtx, item.Instance, item.CtxValues, item.CtxInfra)
	// The host's own render facts, whole and by component, and the connections made
	// to the host, on this attachment's copy only. The copy holds its own context
	// block by value, so setting the fields here leaves the host's context — the one
	// its own Recipe rendered against — without them.
	frCtx.Context.RenderFacts = p.hostRenderFacts
	frCtx.Context.Components = p.hostComponents
	frCtx.Context.UsedBy = state.InboundEdges
	// Rendered after every node, as only an attachment whose FeatureRecipe declares
	// it reads the render facts of its callers or of its targets is, the attachment
	// is handed each caller's facts on that caller's entry where it declares the
	// callers' read, and each target's facts on that connection's entry where it
	// declares the targets' read. The entries are copies: the host's own list and
	// map are the ones every other attachment of the host reads, and one that does
	// not declare a read must never meet those facts there. A key it does not set
	// leaves its side exactly as an attachment rendered in its host's turn sees it.
	if afterTheNodes && readsCallerRenderFacts(fr) {
		usedBy, err := usedByWithCallerFacts(state.InboundEdges, item.CallerRenderFacts)
		if err != nil {
			return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{Instance: nodeID},
				fmt.Sprintf("node %q attachment %q callers' render facts", nodeID, item.Instance))
		}
		frCtx.Context.UsedBy = usedBy
	}
	if afterTheNodes && readsTargetRenderFacts(fr) {
		uses, err := usesWithTargetFacts(tmplCtx.Context.Uses, item.TargetRenderFacts)
		if err != nil {
			return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{Instance: nodeID},
				fmt.Sprintf("node %q attachment %q targets' render facts", nodeID, item.Instance))
		}
		frCtx.Context.Uses = uses
	}

	// What of this attachment's copy an author declared sensitive: the host's
	// set for every pillar carried over from the host, the attachment's own
	// Feature for the values and infra the copy carries in their place. Every
	// template this attachment evaluates below is withheld by it.
	_, pillarsFound := tmplCtx.AttachmentPillars(item.Instance)
	frWithheld := hostWithheld{
		host: state.Withheld,
		attachment: func(string) resolver.SensitiveLeaves {
			return declaredLeavesOf(input.declaredFeatureLeaves, item.FeatureType)
		},
	}
	frKeys := frWithheld.forAttachment(item.Instance, pillarsFound, fr.Spec.Locals)
	// The connections made to the host ride this copy alone, each carrying what its
	// connecting node publishes, governed by that node's Component — so each entry
	// is withheld by its own declarations, read off the list this copy carries. The
	// attachment's locals are evaluated against a context carrying no list, so none
	// of them is computed from one.
	frKeys.Lists.Entries = usedByListEntries(frCtx.Context.UsedBy, listDeclarationsOf(input, input.Graph))

	frEvaluatedLocals, err := EvaluateFeatureRecipeLocals(
		fr, item.Instance, nodeID, frCtx.Context.RenderedName, frCtx.Values, frCtx.Infra,
		frWithheld.leaves(item.Instance, pillarsFound),
	)
	if err != nil {
		return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{Instance: nodeID}, fmt.Sprintf("node %q attachment %q locals", nodeID, item.Instance))
	}
	frCtx.Locals = mergeFeatureLocals(tmplCtx.Locals, frEvaluatedLocals)
	// The delivery pipe and the resolved-fill provides are populated only
	// for an attachment whose family carries them; both land after the
	// locals evaluation, which reads neither.
	if item.Inject != nil {
		frCtx.Inject = item.Inject
	}
	if item.Provides != nil {
		frCtx.Provides = *item.Provides
	}

	// The document this attachment's FeatureRecipe was declared in: what a
	// relative source its template produces is resolved against, and what a
	// diagnostic raised inside its render names as its location. An entity
	// carrying no document on disk reports none, and both readers treat that as
	// the absence it is.
	frDocument := recipeLookup.featureRecipeDocument(fr)
	// The attachment's source template is evaluated before it is resolved, and
	// the order is the component path's own: what the render resolves is the
	// value the template produced, anchored to the document that declared it.
	// The locals were merged onto frCtx immediately above, so the template reads
	// the same resolved values every other template of this attachment reads.
	//
	// The identity and the instance name are the ones this attachment's locals
	// were evaluated with, passed through so the two surfaces publish one
	// denotation of .context.instance_id and .attachment_name.
	//
	// The copy was taken from the host's context, whose source pillar the host's
	// own render has already filled, so this attachment's source is evaluated and
	// published on the copy here, ahead of the values mapping below, by the one
	// sequence both FeatureRecipe scopes share — see publishFeatureRecipeSource for
	// what it replaces, evaluates, anchors and sets, and in which order.
	evaluatedSource, frKeys, err := publishFeatureRecipeSource(&frCtx, frKeys, fr.Spec.Source, frDocument,
		func(withheld redact.Keys) (any, error) {
			return EvaluateFeatureRecipeSource(
				fr.Spec.Source, item.Instance, nodeID, frCtx.Context.RenderedName, frCtx.Values, frCtx.Infra, frCtx.Locals, withheld,
			)
		})
	if err != nil {
		return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{File: frDocument}, fmt.Sprintf("node %q attachment %q source", nodeID, item.Instance))
	}

	frValues, err := ExecutePhaseBForFeature(&frCtx, fr, input.MappingLibraries, frKeys)
	if err != nil {
		return cerrors.Wrap(err, cerrors.CatalogError, cerrors.SourceLocation{File: frDocument, Instance: nodeID}, fmt.Sprintf("node %q attachment %q", nodeID, item.Instance))
	}

	frEngine, err := engineFactory(fr.Spec.Capability)
	if err != nil {
		return cerrors.Wrap(err, cerrors.TranslationError, cerrors.SourceLocation{File: frDocument, Instance: nodeID}, fmt.Sprintf("node %q attachment %q: selecting its rendering plugin", nodeID, item.Instance))
	}

	frNodeCtx := nodeCtx
	// The copy above carries the HOST Component's sensitivity declarations,
	// and those govern the host's own rendered keys. They name nothing this
	// attachment renders, so a key of this render that merely shares a name
	// with a leaf the host declared would be marked from a declaration no
	// author wrote about it — and a consumer that begins withholding a value
	// has no way to discover that it should not have. Overwritten rather than
	// left inherited because a whole-struct copy names no field: nothing else
	// on this line says which declarations travelled with it.
	//
	// What replaces them is what this attachment's OWN Feature declares, so a
	// leaf its author declared sensitive is marked on its own render. The
	// assembly is not written out here: it is the same rule the boundary scope
	// applies, and two statements of it would agree on the day they were
	// written and be free to diverge afterwards.
	frNodeCtx.DeclaredSensitivity = featureRecipeDeclaredSensitivity(fr, item.FeatureType, input, frValues.KeysAreDeclaredLeaves)
	// The host's marking over its own values is overwritten for the same reason:
	// it describes the host Recipe's mapping, and this render carries the values
	// this attachment's own mapping produced.
	frNodeCtx.SensitiveValues = frValues.Sensitive
	// So is whether those values are a mapping's output: this render carries the
	// values this attachment's own evaluation produced.
	frNodeCtx.ValuesMapped = frValues.Mapped
	// The host's omit entries are overwritten for the same reason again: they name
	// documents the host's source renders, and this attachment's source render is
	// handed the entries its own FeatureRecipe declares, or none.
	frNodeCtx.Omits = frValues.Omits
	// This attachment is a contributor of its own, so the names its render
	// derives are declared under its own label rather than the host node's.
	// The sink is rewired for the same reason the boundary-scope render
	// rewires its own: the copied context's sink records against the node,
	// so a name this attachment's guest derived would be uncomparable
	// against a sibling attachment's — the two would arrive as one declarer,
	// and a collision between them would read as one contributor restating
	// itself, which the group check rules legitimate.
	//
	// Whether this attachment's output is handed to its host's dispatch group
	// takes BOTH coordinates, and each one alone answers a different question
	// wrongly.
	//
	// The HOST's provider decides whether the group folds its contributors into one
	// document at all — the group is keyed by the host's evaluated path and the
	// host's provider, so nothing the attachment declares changes what that group
	// does with what it holds. Reading the attachment's engine alone therefore
	// hands fragments to a group that folds nothing, and they are lost in silence,
	// because such a group never reads the map they would travel in.
	//
	// The ATTACHMENT's provider decides whether what it rendered is something that
	// group's assembler can read. An attachment names its own capability and need
	// not name the host's; an assembler consumes fragments in its own target's
	// shape, so a document rendered for a different target is not a contribution to
	// it but an unrelated file. Handing one over is lost just as silently — the
	// assembler parses it, finds none of the sections it models, and folds nothing.
	//
	// So the output is handed over only where the host's group folds AND this
	// attachment rendered through the same target that group assembles for.
	// Everything else writes under the attachment's own output prefix, which is
	// where it has always been written.
	//
	// It is settled before the render because the sink below closes over the
	// answer: a disposition settled after a crossing had already declared into the
	// sink would label that crossing's names with the wrong answer.
	//
	// 🔴 The disposition is stated, never inferred from the label. A
	// boundary-scope attachment carries a label of the same shape and reaches its
	// assembler by a different route — its own dispatch group, under its own
	// provider — so a reader keying on the shape would answer the same for both and
	// would be wrong for one of them.
	attachmentJoinsHostAssembly := hostIsAssembler &&
		ProviderEngineKind(fr.Spec.Capability) == hostProvider
	attachmentPlacedStandalone := !attachmentJoinsHostAssembly
	attachmentProducer := derivedKeyProducerFor(producerKindComponent, nodeID, item.Instance)
	attachmentContributor := derivedKeyContributorFor(attachmentProducer, attachmentPlacedStandalone)
	frNodeCtx.DerivedKeySink = func(declared types.OrderedMap[[]string]) {
		state.DerivedKeys.declare(attachmentContributor, declared)
	}
	// The facts this attachment's guest reports are rewired for the same reason:
	// the copied sink records the host's OWN render, and a fact arriving there
	// would read as something the host emitted. They are recorded under this
	// attachment's instance name instead, beside the host's.
	frNodeCtx.RenderFactSink = func(reported []RenderFact) {
		state.recordAttachmentRenderFacts(item.Instance, reported)
	}
	// What the render resolves is the value the source template produced above,
	// the same value this copy publishes at .source.
	frNodeCtx.OriginalSource = evaluatedSource
	resolvedSrc, err := resolveEntitySource(input, evaluatedSource, fr.Spec.Locals, frSourceURI(fr), item.OwnValues, item.OwnInfra, frDocument,
		sourceOrigin{authored: fr.Spec.Source, withheld: frKeys})
	if err != nil {
		return wrapSourceResolutionError(err, nodeID, fmt.Sprintf("node %q attachment %q source resolution", nodeID, item.Instance))
	}
	frNodeCtx.Source = resolvedSrc
	frNodeCtx.SourceIgnore = localSourceIgnore(input, evaluatedSource, frDocument)

	// Return the helper error directly: its internal errors (the central
	// gate's uniform capability diagnostic, engine.Render failures, and the
	// Phase B sub-pass CATALOG_ERRORs) already carry their own context, and
	// re-wrapping would bury the gate diagnostic the user needs to see.
	// The owner is (this node, this attachment). Both coordinates are needed:
	// two attachments on one node carry independently authored documents, and
	// nothing makes one's output names distinct from the other's or from the
	// node's own. It carries this render's presentation too, so the rule declared
	// over the owner's facts can be asked inside the walk that records them.
	frFiles, frComponentID, err := renderFeatureRecipeFiles(ctx, frEngine, fr, &frCtx, frNodeCtx, frValues.Resolved, resolvedSrc, frDocument,
		input.RecordedPins.For(frDocument), item.Identity, componentAttachmentSubject(frNodeCtx.NodeID, item.Instance),
		ownerProductsOf(state).attachmentOnNode(nodeID, item.Instance),
		featureAttachmentSlots(fr, input), input.WorkloadLibraries, input.ArtifactLibraries,
		nodeAnnotations, input.CatalogLookup.ProviderPlugin, input.ProviderVersion, frKeys)
	if err != nil {
		return err
	}
	// The label value that render derived joins this node's own declaration
	// set, which is where its dispatch group reads every declaration this node
	// is responsible for. Declared as each attachment's render returns, one
	// declaration per render, which is the unit the check's within-one-
	// declaration half is defined over.
	//
	// Declared under THIS ATTACHMENT's label rather than the host node's, which
	// is what the coverage rests on: every contributor's declarations reach the
	// group under its own label, so two attachments reaching one label value are
	// two declarers rather than one contributor restating itself. The attachment
	// key is a coordinate of the value being declared, since the value is derived
	// from it, so it is a coordinate of the label too.
	//
	// 🔴 The bound, because an unstated one reads as full coverage. This value
	// travels with the disposition above, and the disposition says the output it
	// labels is placed standalone — so on a provider that folds its group's
	// output into one document, two attachments reaching one label value are
	// compared only within themselves and do not halt. The requirement this value
	// carries is wider than one document: it is unique across contributors,
	// because two of them reaching one value hand one provenance to two different
	// sets of resources. It is reached only where a composed identity had to be
	// shortened, the composition being injective wherever it fits its target's
	// bound. An attachment and a boundary-scope feature are excluded by
	// construction rather than by this: their identities compose under different
	// scopes and can never meet.
	if frComponentID != "" {
		state.DerivedKeys.declareDerived(attachmentContributor, componentIDKeySpace, frComponentID)
	}

	// Component-scope FeatureRecipe pipeline. Every attachment's
	// FeatureRecipe runs its pipeline here — the pipeline is a property of
	// the FeatureRecipe, so a credential can transform the host component's
	// rendered documents on invitation exactly as an operational attachment
	// can.
	//
	// Flat host (the common case): own + host run together per-node. own is
	// the FR's own generated files; host is the running host-document set
	// (the host component's own docs, modified by FRs that ran earlier in
	// the sequence), so a /host PATCH rewrites a host doc and threads forward
	// for a later FR to see.
	//
	// Assembler host (compose): the host's per-node output is pre-assembly
	// fragments — assembly merges them into one document only later, so there
	// is no discrete host document for the guest to content-select per-node.
	// The host-scope pipeline is therefore DEFERRED whole to the
	// post-assembly phase, which replays it against the merged document. The
	// FR's own output (its artifacts / synthesized resources) is already
	// rendered above; only its pipeline's host work defers.
	//
	// Own-scope-on-assembler via a component-scope FeatureRecipe: a
	// FeatureRecipe's own output is emitted under the attachment's own output
	// prefix as discrete files — it is NOT routed to a BoundaryAssembler (only a
	// component's own render output is), so there is no merged document for a
	// post-assembly /own replay to target. An /own PATCH against an
	// FR-rendered assembler fragment therefore stays a per-node concern and
	// trips the executor's own-fragment guard loudly (correct: there is
	// genuinely no discrete document and nothing to defer to). The replayable
	// own-on-assembler case is a COMPONENT Recipe whose own provider is an
	// assembler — handled at the orchestrator, whose own render output IS
	// assembled. So this branch defers only the host scope.
	if len(fr.Spec.Pipeline) > 0 {
		// The steps read this attachment's context without the connections made
		// to the host, and so without any caller's render facts. A step may
		// rewrite the host's own documents, and one that could read who connects
		// would make the host's rendered bytes depend on it — the one dependency
		// the host's render is kept free of. A step template that reads its
		// callers' render facts is refused before the walk rather than reading
		// nothing here. The copy is taken after the render above, so the steps
		// still see every pillar the render resolved, the host's own render facts
		// among them.
		//
		// The connections the host makes stay on the steps' context, as the host's
		// own Recipe reads them — but without any target's render facts, which the
		// host's own map carries nowhere. The host's own render reads what its
		// targets publish and never what they emitted, and a step rewriting the
		// host's documents from what a target emitted would end that. A step
		// template reading a target's render facts is refused before the walk as
		// well.
		pipelineCtx := frCtx
		pipelineCtx.Context.UsedBy = nil
		pipelineCtx.Context.Uses = tmplCtx.Context.Uses
		if hostIsAssembler {
			// Record the FR's pipeline for post-assembly replay. The host
			// node and provider are stamped here; the orchestrator adds the
			// host-node author-order key. HostProvider drives the host-scope
			// codec on replay; OwnProvider is empty — this record carries no
			// replayable own scope (see above). An own-scope step in such a
			// record has no merged document to address, and the rule over an
			// attachment's own-scope steps against a merging component reports
			// it before this render reaches here.
			out.deferred = append(out.deferred, DeferredPatch{
				Steps:             fr.Spec.Pipeline,
				WithCtx:           &pipelineCtx,
				Withheld:          frKeys,
				RenderCtx:         renderCtx,
				HostProvider:      hostProvider,
				NodeID:            nodeID,
				FRInstance:        item.Instance,
				FeatureOrderIndex: seqIndex,
			})
		} else {
			// own provider is the FR's own engine kind (version pin stripped —
			// the codec keys on the kind); host provider is the host component's
			// recipe engine kind (threaded in from the orchestrator).
			pres, perr := runNodePipeline(ctx, fr.Spec.Pipeline, frFiles, p.runningHost, hostIsAssembler, ProviderEngineKind(fr.Spec.Capability), hostProvider, renderCtx, &pipelineCtx, frKeys, input.YAMLIndent, input.PluginPathLookup, engineFactory, nodeID)
			if perr != nil {
				return perr
			}
			frFiles = pres.Own
			state.Warnings = append(state.Warnings, pres.Warnings...)
			for path, content := range pres.HostPatched {
				out.hostPatched[path] = content
				p.runningHost = applyHostPatchToRunning(p.runningHost, path, content)
			}
		}
	}

	// Route this attachment's output by the disposition settled above, which is
	// the host's. Handed to the group, it is NOT written here; written here, it
	// lands under the attachment's own output prefix exactly where it has always
	// landed. The two arms are complements, so nothing is delivered twice and no
	// path moves.
	//
	// The whole of the attachment's output takes one arm rather than each file
	// taking its own, because the question is what the group does with what it
	// holds and the group answers once for this attachment. Splitting per file
	// would ask each rendered file a question only the pair of providers answers.
	var fragments []EmittedFile
	var ownFiles []EmittedFile
	// The identity the group's assembler addresses this attachment's content by.
	// Folded into the host's document, that is the identity its render derived
	// names from — the host component's, since an attachment's source renders
	// against its host — so a name the render declared and the name the merged
	// document carries come from one identity.
	nameBasis := TargetNameBasis(frNodeCtx)
	if attachmentJoinsHostAssembly {
		fragments = frFiles
	} else if hostNestsContributors {
		// Placed at a position of its own, the attachment is a contributor the
		// assembled artifact addresses APART from its host — a child unit beside
		// the host's own — so it is addressed by its own composed identity, the
		// same value its emitted resources are labelled with and its placed chart
		// is named for. The host's identity here would address two contributors by
		// one name. An attachment that settled no identity of its own keeps the
		// host's.
		if frComponentID != "" {
			nameBasis = frComponentID
		}
		// A host whose group places each contributor at a position of its own
		// places this attachment at one too — BESIDE the host rather than
		// inside it. So the files are carried out under their own names and
		// keyed under the attachment's own key, and the group composes the
		// position from the coordinates that identify it.
		//
		// Beside rather than within, because within is not a position the
		// host's target reads: a group's target discovers its contributors at
		// the positions the group gives them, and output sitting below one of
		// those positions belongs to that contributor rather than being a
		// contributor. Keying these files inside the host's map is what left
		// them unread — present in the output, addressed by nothing, with the
		// build reporting success.
		ownFiles = frFiles
	} else {
		// A group giving no contributor a position of its own has nowhere to
		// put this attachment, so its coordinates go into the FILENAME and its
		// files land beside the host's own, in the host's map, under the host's
		// key. The host's own entry is what names that position.
		outputPrefix := item.Identity.outputPrefix()
		for _, f := range frFiles {
			out.files[outputPrefix+f.Name] = f.Body
		}
	}
	if len(fragments) > 0 || len(ownFiles) > 0 {
		// The coordinates travel with the fragments rather than being recovered
		// downstream: the dispatch identity joins its parts with characters either
		// part may contain, so cutting it apart cannot return what went in. The
		// basis is the one settled above for the arm this output took.
		out.contributions = append(out.contributions, attachmentContribution{
			nodeID:    item.Identity.dispatchNodeID(),
			producer:  attachmentProducer,
			nameBasis: nameBasis,
			fragments: fragments,
			files:     ownFiles,
			values:    frValues.Resolved,
			// Read against the source this render was handed, by the same
			// predicate the render itself asked whether to call the source arm.
			valuesReachAssembly: frValues.reachAssembly(resolvedSrc),
		})
	}
	return nil
}

// attachmentContribution is one component-scope attachment's output where that
// attachment rendered for the target its host's group assembles into one
// document, carried out of the attachment render loop with every coordinate the
// group needs to hold it as a contributor of its own.
//
// It travels as a value rather than being routed inside the render loop because
// the loop holds no dispatch group: the group is keyed by the host component's
// evaluated path and provider, which the orchestrator settles around the loop.
// Routing here would need that key composed a second time, and a second
// composition of a routing key is the drift the key's own home exists to remove.
//
// nameBasis is the identity the assembled artifact addresses this contribution's
// content by: the host component's for fragments folded into the host's document,
// and the attachment's own composed identity for files placed at a position of
// their own, where the attachment is a child unit addressed apart from its host.
// It is present rather than optional because nodeID is a marker no target's name
// alphabet accepts, so a contributor arriving without it would have its names
// derived from the marker.
//
// A contribution carries EITHER fragments or files, never both, and which one is
// the disposition the render settled. fragments are the output handed to the
// host's group to fold into one document. files are the output the attachment
// emitted under its own names, for a group that places each contributor at a
// position of its own — the group keys them under this contribution's own key and
// composes the position, so the attachment sits beside its host rather than
// inside it. A contribution is made in both cases because the group's contributor
// list is a property of the group: an attachment left out of it is one no
// assembled artifact can name, whichever way its files travelled.
//
// The files are carried out under their BARE names rather than under a prefix,
// and that is the placement rather than a detail of the carrying. A prefix would
// put them below the position the group gives this contributor, and a group's
// target discovers its contributors AT those positions — so output below one is
// not a contributor and is read by nothing.
//
// values is what this attachment's own valuesMapping resolved to, carried out for
// a group whose assembler supplies each contributor's values from the assembled
// artifact rather than from the contributor's own files. It travels because the
// files a sourced attachment placed are the ones its author shipped, vendored in
// verbatim: nothing wrote the resolved values into them, so a group that does not
// carry them here has no other way to reach them and the placed content renders
// its own defaults instead. Files an attachment's render produced already carry
// the values resolved into them, so for those the carried values reach nothing.
//
// valuesReachAssembly says those same values also travel as this contributor's
// own values to the group's assembler, marked as a mapping's output — set where
// the attachment rendered from a source and its valuesMapping produced them
// ([FeatureValues.reachAssembly]). An assembler binding a sourced artifact's
// inputs reads them there: as the arguments of a module block, or as the
// parameters a sourced template's binding filled.
type attachmentContribution struct {
	nodeID              string
	producer            derivedKeyProducer
	nameBasis           string
	fragments           []EmittedFile
	files               []EmittedFile
	values              map[string]any
	valuesReachAssembly bool
}

// attachmentRenderItem is one attachment queued for the Phase B.6 render loop —
// one that generates a resource of its own, or one that declares a pipeline, or
// both. Everything that differs between attachment families is a field here, so
// the loop that consumes the sequence has one body:
//
//   - CtxValues / CtxInfra are the .values / .infra pillars the attachment's
//     render context carries.
//   - OwnValues / OwnInfra are the attachment's own pillars flattened for the
//     source resolver's template substitution. They are empty when the
//     attachment contributes no pillars of its own, in which case the context
//     pillars above fall back to the host component's.
//   - Inject is the delivery pipe the attachment publishes on its own .inject
//     pillar; nil when the attachment authored none.
//   - Provides, when non-nil, replaces the inherited .provides pillar with the
//     attachment's own resolved provides.
//   - Identity is the pair of authored parts this attachment is identified by —
//     its host component and its instance name. Both the component identity its
//     resources are stamped with and the directory its files are written under
//     are derived from it, so the two cannot come to name different attachments.
type attachmentRenderItem struct {
	Instance string
	// FeatureType is the Feature this attachment NAMES — the entity whose schema
	// the attachment's authored values were checked against, and therefore the
	// entity whose declarations govern those values wherever one is read. It is
	// deliberately not the Feature the bound FeatureRecipe implements: which
	// FeatureRecipe binds to an attachment is decided by the Manifest's own
	// mapping and nothing holds the two spellings equal, so a reader that took
	// the FeatureRecipe's word for it could read a different entity's
	// declarations over this attachment's data.
	FeatureType string
	FR          *types.FeatureRecipe
	CtxValues   types.OrderedMap[any]
	CtxInfra    types.OrderedMap[any]
	OwnValues   map[string]any
	OwnInfra    map[string]any
	Inject      *types.InjectPipe
	Provides    *types.OrderedMap[string]
	Identity    attachmentIdentity
	// CallerRenderFacts are what the host's callers reported about their renders,
	// one entry per connection made to the host, in the order the host's inbound
	// connections are held. It is set only for an attachment rendered in the pass
	// after every node has rendered, and is nil for every other: an attachment
	// rendered in its host's turn renders before some of its callers have.
	CallerRenderFacts []callerRenderFacts
	// TargetRenderFacts are what the host's targets reported about their renders,
	// one entry per connection the host makes, keyed by the alias the host's uses
	// map holds it under. It is set on the same terms CallerRenderFacts is, and for
	// the same reason: an attachment rendered in its host's turn renders before a
	// target later in the walk has.
	TargetRenderFacts types.OrderedMap[renderFactsRecord]
}

// attachmentRenderSequence assembles the one ordered sequence Phase B.6
// renders: every attachment on the node whose bound FeatureRecipe has work here.
// Two disjoint reasons admit one — it declares a render input, so it generates a
// resource of its own; or it declares a pipeline, so it rewrites documents
// already emitted — and participatesInRenderSequence holds that rule. A
// FeatureRecipe declaring neither is excluded: an inject-only one because Phase A
// owns its inject merge, a pure-wiring one because its effect is the uses-edge
// its Feature carries. Neither has anything to do here.
//
// The order is the refs' order, which is the cascade order the IR recorded —
// the same order Phase A walks — so both phases see one ordering rule and there
// is no second sequence for an attachment family to be appended to.
//
// Every item carries its authored delivery pipe on .inject and its own resolved
// provides (computed once before B.4, the same bag the consumer reads through
// the attachment pillar) as its FeatureRecipe's .provides — so a valuesMapping
// deriving an emitted resource's name from .provides renders the exact name the
// consumer read, from one evaluation with no drift.
//
// The host component is a parameter because an attachment is identified by its
// host as well as by the name it is attached under, and both parts are needed
// here: the item carries them as one value, and everything downstream that names
// this attachment — the identity its resources are stamped with, the directory
// its files are written under — derives from that one value rather than
// assembling the pair again.
func attachmentRenderSequence(
	tmplCtx *types.TemplateContext,
	hostComponentID string,
	featureRefs []FeatureRecipeRef,
	attachments types.OrderedMap[types.IRFeatureEntry],
	attachmentProvides map[string]types.OrderedMap[string],
) []attachmentRenderItem {
	seq := make([]attachmentRenderItem, 0, len(featureRefs))

	for _, ref := range featureRefs {
		if !participatesInRenderSequence(ref.FeatureRecipe) {
			continue
		}
		item := attachmentRenderItem{
			Instance:  ref.InstanceName,
			FR:        ref.FeatureRecipe,
			CtxValues: tmplCtx.Values,
			CtxInfra:  tmplCtx.Infra,
			OwnValues: map[string]any{},
			OwnInfra:  map[string]any{},
			Identity:  attachmentIdentity{host: hostComponentID, instance: ref.InstanceName},
		}
		if attach, ok := tmplCtx.AttachmentPillars(ref.InstanceName); ok {
			item.CtxValues, item.CtxInfra = attach.Values, attach.Infra
			item.OwnValues = attach.Values.TemplateAlphabeticalMapDeep()
			item.OwnInfra = attach.Infra.TemplateAlphabeticalMapDeep()
		}
		if entry, ok := attachments.Get(ref.InstanceName); ok {
			item.FeatureType = entry.Type
			if entry.Inject.Len() > 0 {
				item.Inject = buildAttachmentInject(entry)
			}
		}
		if provides, ok := attachmentProvides[ref.InstanceName]; ok {
			item.Provides = &provides
		}
		seq = append(seq, item)
	}
	return seq
}

// attachmentFRContext derives an attachment FeatureRecipe's render context from
// the host node's context: a shallow copy whose values and infra pillars are the
// attachment's own, and which names the attachment instance being rendered.
//
// It is the only site that names an attachment instance on the render context,
// so every attachment family reads that name from one place and the spelling
// cannot diverge between families. Callers overwrite the remaining per-family
// pillars (locals, and the delivery pipe where a family populates one) after
// this returns.
//
// It leaves .context.used_by as the host's context holds it, which is empty.
// Whether a surface sees the connections made to the host is decided by what that
// surface's output can reach, not by the attachment family, so the caller sets
// it: Phase B.6 does for the templates producing the attachment's own resources,
// and Phase A's injectMapping, whose output lands on the host's delivery pipe,
// never does.
//
// It leaves .source as the host's context holds it, which is the host's own
// evaluated source once the host has evaluated one. The attachment's own source is
// evaluated only where the attachment renders resources of its own, so that render
// replaces the pillar with it before evaluating any template on the copy; Phase A's
// injectMapping, evaluated before any attachment's source is, reads the host's.
//
// It leaves .boundary as the host's context holds it, which is unset: the boundary
// view is built only where a boundary-scope FeatureRecipe renders once for its
// boundary. A boundary-scope recipe's injectMapping is evaluated on this copy all
// the same, once per consuming component, so it reads that component's context and
// never a boundary view — which is why every injectMapping is checked against
// [injectMappingScope], the one scope that refuses .boundary, whatever the
// recipe's execution scope.
func attachmentFRContext(tmplCtx *types.TemplateContext, instanceName string, values, infra types.OrderedMap[any]) types.TemplateContext {
	frCtx := *tmplCtx // shallow copy; callers overwrite the per-family pillars
	frCtx.Values = values
	frCtx.Infra = infra
	frCtx.AttachmentName = instanceName
	return frCtx
}

// nonIntermediateFiles returns the emitted files that are not pre-assembly
// fragments — the discrete documents a /host pipeline operation may target.
func nonIntermediateFiles(files []EmittedFile) []EmittedFile {
	out := make([]EmittedFile, 0, len(files))
	for _, f := range files {
		if f.Intermediate {
			continue
		}
		out = append(out, f)
	}
	return out
}

// applyHostPatchToRunning rewrites the running host set with a host-document
// modification so a later FeatureRecipe in FeatureOrder sees the change. An
// existing file's bytes are replaced in place (position preserved); a /host
// EMIT of a new file is appended.
func applyHostPatchToRunning(running []EmittedFile, path string, content []byte) []EmittedFile {
	for i := range running {
		if running[i].Name == path {
			running[i].Body = content
			return running
		}
	}
	return append(running, EmittedFile{Name: path, Origin: EmitOriginPipeline, Body: content})
}

// featureAttachmentSlots returns the featuresSchema slots of the Feature the
// given FeatureRecipe implements — the owning entity whose slot allowlist
// governs an FR-synthesized Workload's containers.attachments cross-check
// (parallel to a Component governing its own Recipe). Returns an empty map when
// the Feature declares no slots or cannot be resolved.
func featureAttachmentSlots(fr *types.FeatureRecipe, input RendererInput) types.OrderedMap[types.AttachmentSlot] {
	if fr != nil && input.CatalogLookup.Feature != nil {
		if feat, found := input.CatalogLookup.Feature(fr.Spec.Implements); found {
			return feat.Spec.FeaturesSchema
		}
	}
	return types.OrderedMap[types.AttachmentSlot]{}
}

// renderFeatureRecipeFiles runs the full input-kind render for a resource-
// generating FeatureRecipe at a per-component site (feature or credential
// attachment). It mirrors the component render path exactly: the central
// input-kind gate, then sourced engine.Render / synthesized workload synthesis
// / artifacts emission via the same Phase B leaf passes (phaseB2/B3/B4). Its
// emission is then recorded and checked for two of its blocks meeting on one
// output name, under the owner this render belongs to rather than under the
// host component's node identity the passes run beneath. A render-only
// synthetic Recipe carries the FR's input-kind fields so those passes — which
// read state.Recipe.Spec.* — operate unchanged; this is reuse of the component
// machinery, not a parallel FeatureRecipe track. Returns the accumulated
// EmittedFiles (each carrying its Origin and Intermediate flag); the per-
// component callers place them under features/<host>/<instance>/, while the
// boundary-scope caller routes them by the Intermediate flag.
//
// identity names the per-component attachment being rendered — the component the
// feature is attached to, and the name it is attached under. Both parts are
// needed, and the host is the one that separates a single instance name attached
// to several components: those attachments emit different resources, so they need
// different identities, and an author who names them alike has written nothing
// wrong. A boundary-scope caller names no attachment here, because the identity
// its render carries is composed from the boundary path instead and is set on the
// context before this is reached.
//
// The same value is what the per-component caller derives this render's output
// directory from, so the identity composed below and the directory the emission
// lands in are two readings of one statement of the parts rather than two
// assemblies that could disagree.
//
// The second return value is the component-identity label value this render
// composed from those parts, for the caller to declare into its own
// derived-name accumulator — the caller holds that accumulator and this function
// does not, and the value is reported rather than re-derived at the caller so
// the derivation itself stays at one site. It is empty only for a render that
// derived none, which is a caller supplying no instance label. Every input kind
// stamps the composed value on what it emits, so every one of them reports it.
//
// hydrated is the owner this render records its mid-render state through, and
// the owner whose declared rule is asked about each artifact entry it projects.
// It is supplied by the caller because the owner is the caller's own knowledge
// and cannot be recovered here: this function is reached from a per-component site
// and from a boundary-scope one, and the node identity it is handed is the host
// component's on the first and a composite dispatch marker on the second. A nil
// owner records nothing and asks nothing.
//
// annotations are the platform annotations authored for the scope this render's
// output lands in, in the order the Release authored them. They are supplied by
// the caller for the same reason the owner is — the set is the caller's own
// knowledge and differs by scope: the per-component caller passes the host node's
// merged annotations, the boundary-scope caller its boundary's. They arrive as the
// ordered source rather than as the render context's flattened copy, which is what
// keeps the advisory stream below byte-stable across runs of identical input.
// providerPlugin resolves this FeatureRecipe's provider binding to the entity
// carrying the support claim that advisory reads. Either one absent leaves nothing
// to compare and the advisory emits nothing.
//
// documentPath is the file this FeatureRecipe was declared in, and it is what every
// diagnostic the sub-passes below raise names as its location. It is supplied by
// the caller rather than looked up here for the reason the owner above is: this
// function is reached from both attachment scopes, and the lookup that answers it
// is the caller's own. An entity resolved from a registry has no such document and
// passes the empty string, which positions those diagnostics at no file — the same
// answer the component render path gives for a Recipe in the same position.
//
// recordedPins are the content pins the load recorded for that same document, and
// they arrive already resolved for the same reason documentPath does: the lookup
// that answers them travels on the render input the caller holds. They reach the
// artifacts walk through the state built below, where an imported file whose
// current bytes have moved off its recorded pin halts the render.
//
// withheld names what of frCtx an author declared sensitive, so a failure of any
// template this render evaluates — its workload, its artifacts — or of a check of
// what one produced reports without such a value.
func renderFeatureRecipeFiles(
	ctx context.Context,
	frEngine Provider,
	fr *types.FeatureRecipe,
	frCtx *types.TemplateContext,
	frNodeCtx NodeRenderContext,
	frValues map[string]any,
	resolvedSrc any,
	documentPath string,
	recordedPins recipepin.Pins,
	identity attachmentIdentity,
	subject diagnosticSubject,
	hydrated attachmentOwner,
	slots types.OrderedMap[types.AttachmentSlot],
	workloadLibs map[string]types.WorkloadLibrary,
	artifactsLibs map[string]types.ArtifactLibrary,
	annotations types.OrderedMap[string],
	providerPlugin func(ref string) (types.Plugin, bool, error),
	providerVersion func(ref string) string,
	withheld redact.Keys,
) ([]EmittedFile, string, error) {
	// Every document this render emits names THIS FeatureRecipe as the Recipe that
	// produced it. The context arrives as a copy of the host component's and so
	// carries the host Recipe's identity, while the recipe-uri provenance value is
	// assembled from these two fields at whichever surface stamps it — so leaving
	// them as copied hands a reader tracing a document back to its producer the
	// identity of a Recipe that did not produce it. That is worse than stamping
	// nothing: an absent value is visibly absent, whereas a wrong one is
	// indistinguishable from a right one and is read precisely when someone is
	// working out where a document came from.
	//
	// This is the one home for that identity because this function is the single
	// funnel every FeatureRecipe render passes through — both attachment scopes,
	// and each of the three input kinds. The artifacts kind reaches the same value
	// by its own route: its recipe-uri is computed host-side from the synthetic
	// Recipe below, which carries this same metadata. So setting it here is what
	// makes all three kinds answer alike, not what makes one of them work.
	frNodeCtx.RecipeName = fr.Metadata.Name
	frNodeCtx.RecipeVersion = fr.Metadata.Version
	// The provider that renders it is this FeatureRecipe's own, for the same reason
	// and through the same funnel: the copied context names the provider of the
	// component it was copied from, and a FeatureRecipe names its own capability —
	// one attached at a boundary of compose components may render through helm.
	// Left as copied, every document this render emits would carry the
	// aggrega.ai/provider label of a provider that did not produce it.
	frNodeCtx.ProviderName, frNodeCtx.ProviderVersion = providerIdentity(fr.Spec.Capability, providerVersion)

	hasSource := sourceValueDeclared(resolvedSrc)
	hasWorkload := !fr.Spec.Workload.IsEmpty()
	hasArtifacts := fr.Spec.Artifacts.Len() > 0

	if err := gateInputKind(subject, ProviderEngineKind(fr.Spec.Capability), frEngine, hasSource, hasWorkload, hasArtifacts); err != nil {
		return nil, "", err
	}

	// The same advisory the component render path raises, on the same seat: after
	// the capability gate, before any render pass. It reaches the one site that
	// emits it rather than restating the rule, and it reads the SAME declared-kind
	// triple the gate above consults, so the two cannot come to describe this
	// render's input kinds differently.
	//
	// This render is judged on its OWN provider and its OWN declared kinds, which
	// is the whole reason the host node's advisory does not cover it: a
	// FeatureRecipe names its own capability and declares its own inputs, so an
	// annotation the host's target acts on may reach nothing at all here — and the
	// documents this render emits are a different set of bytes from the host's.
	// Judging it by the host's answer would report the host's outcome about output
	// the host did not produce.
	//
	// An attachment admitted for its pipeline alone declares no input kind, so the
	// triple is empty and nothing is emitted for it: it renders no documents of its
	// own, so there is no output for an annotation to have been dropped from.
	warnUnhonorableAnnotations(subject, fr.Spec.Capability, ProviderEngineKind(fr.Spec.Capability),
		declaredNodeInputKinds(hasSource, hasWorkload, hasArtifacts),
		annotations, providerPlugin, frNodeCtx.UnsupportedFieldSink)

	// The unconveyed-sensitivity advisory, on the seat the component render path
	// raises it on and through the same reading. A mapped attachment's output
	// reaches its target exactly as a mapped Recipe's does, so a `values` leaf its
	// Feature declares sensitive is spent on nothing in the same way, and the
	// author holds the same lever over it: the FeatureRecipe's mapping.
	//
	// It is judged on the declarations the caller placed on this context before
	// handing it here — the Feature the attachment names, gated by whether this
	// attachment's own values evaluation produced the declared leaf paths as its
	// keys — never on the host component's, and on the same sourced predicate the
	// gate above consults. A FeatureRecipe that maps nothing, or that renders no
	// source, is therefore silent here for the reason the Recipe case is.
	//
	// Only an attachment on a component is asked. One attached to a boundary
	// renders against a values pillar that is empty by construction, so no leaf
	// its Feature declares can carry a datum there, and removing its mapping would
	// restore no join: the lever this advisory names does not exist at that scope,
	// which is the ground the artifacts and workload-only shapes stay silent on.
	// The identity is what tells the two apart, because only the component scope
	// names the attachment it renders — and that name leads the sentence, since
	// one node may carry several attachments of one Feature.
	if identity.named() {
		warnSensitivityNotConveyed(frNodeCtx.NodeID, ProviderEngineKind(fr.Spec.Capability), fr.Metadata.Name,
			func(gate, coordinate string) Diagnostic {
				return FeatureRecipeSensitivityNotConveyedDiagnostic(identity.instance, gate, coordinate)
			},
			frNodeCtx.DeclaredSensitivity, hasSource, frNodeCtx.UnsupportedFieldSink)
	}

	// Advertised-only per-node input validation for the FeatureRecipe render —
	// the same gate the component render path applies, on the same seat (after the
	// capability gate, before any Phase B pass). frNodeCtx carries the node's
	// warning sink (inherited from the host component context, or wired by the
	// boundary-scope caller), so an FR-render warning surfaces through the same
	// channel a component-render warning does.
	if validator, ok := frEngine.(NodeInputValidator); ok {
		diags, verr := validator.ValidateNodeInput(ctx, frValues, frNodeCtx)
		if verr != nil {
			return nil, "", cerrors.Wrap(verr, cerrors.TranslationError, subject.sourceLocation(), "feature recipe input validation")
		}
		if err := routeNodeInputDiagnostics(subject, fr.Spec.Capability, diags, frNodeCtx.WarningSink); err != nil {
			return nil, "", err
		}
	}

	// Every resource this attachment emits carries the attachment's own identity,
	// not the host component's whose NodeID the FR node carries — for all three
	// input kinds alike, so a reader or a tool selecting an attachment's resources
	// by identity finds every one of them. We set LabelComponentID (consumed by
	// ProvenanceComponentID inside the synthesizer, the artifacts provenance
	// builder and the sourced render's label injection) on a copy every crossing
	// below is handed.
	//
	// What the copy deliberately does NOT set is the target-name basis. The
	// synthesized and artifacts paths name their resources after the identity,
	// which is what keeps an FR-synthesized Deployment from being named for the
	// host and colliding with the host's own workload. But a sourced attachment
	// delivers a chart or a fragment its AUTHOR wrote, and that author's own
	// templates render against the release name and name resources after it — so
	// the basis stays empty here, falls back to the host component's node id, and
	// the author's resources keep the names they are already deployed under. The
	// identity and the basis are two carries for exactly this reason; a
	// boundary-scope attachment, which has no host component to fall back to, sets
	// both.
	//
	// That label value is a name the compiler derived, so it is reported to the
	// caller for the injectivity check the names a guest declares go through: two
	// attachments whose instances reach one label value would otherwise hand the
	// same provenance to two different sets of resources, with nothing in the
	// emitted output recording that two were meant. It is reported for every
	// crossing, because every crossing now reads this copy and stamps the value on
	// what it emits.
	//
	// The identity is COMPOSED from the host component and the instance rather
	// than written out of the instance alone, and the host is what makes it an
	// identity of the attachment rather than of the name it was attached under.
	// One name attached to several components is a shape an author may write —
	// and a cascade that mints one instance name across many components by design
	// gives an author no way to write anything else — so the host has to be part
	// of what separates them. It also separates an attachment named exactly after
	// the component hosting it, which composes under a scope no authored identity
	// may open with and so cannot meet the host's own.
	// How long that identity may be is the target's answer rather than a number
	// the compiler holds, so the composition is settled against the engine this
	// attachment renders through: composed, put to the guest, shortened to whatever
	// bound the guest returned, and put again until the guest accepts it. A guest
	// that answers no such question accepts the composition as composed. It is
	// settled once the attachment's workload is resolved, below, and before any
	// crossing stamps it.
	synthNodeCtx := frNodeCtx
	derivedComponentID := ""

	synth := &types.Recipe{
		Metadata: types.RecipeMetadata{Name: fr.Metadata.Name, Version: fr.Metadata.Version},
		Spec: types.RecipeSpec{
			Capability:    fr.Spec.Capability,
			Implements:    fr.Spec.Implements,
			Source:        resolvedSrc,
			ValuesMapping: fr.Spec.ValuesMapping,
			Workload:      fr.Spec.Workload,
			Artifacts:     fr.Spec.Artifacts,
		},
	}
	state := NewPhaseBState(synth, frNodeCtx.NodeID, frNodeCtx.BoundaryPath, documentPath)
	// What of frCtx an author declared sensitive, supplied by the caller because
	// which entity governs each pillar is the caller's own knowledge: this
	// attachment's Feature for the values and infra, the host's declarations for
	// the rest, or the boundary attachment's Feature for a boundary-scope render.
	state.Withheld = withheld
	// This attachment's own recorded pins, so the artifacts walk below compares
	// against what was recorded for the FeatureRecipe's document rather than
	// against the host component's. They travel on the state and not on the
	// synthesized Recipe above: what that value carries is the authored shape the
	// sub-passes render from, and a derived record copied into it would be read as
	// something the FeatureRecipe's author had written.
	state.RecordedPins = recordedPins
	// The owner this render records against and is checked under. It is set
	// instead of the per-node retention a component render carries, never beside it:
	// the passes below walk the same producers under the node identity above, so
	// recording through the node retention would file this attachment's values under
	// the host component — and the rule reading them would answer from the host's
	// pillars while reading this FeatureRecipe's template.
	state.attachmentHydrated = hydrated
	// The FR workload flows through the same phaseB2 resolveWorkloadText as a
	// base Recipe; a workload library `$import` resolves against this set. The
	// base path sets the same field on its node state, sourced identically from
	// the render input — single source, no second lib map.
	state.WorkloadLibraries = workloadLibs
	// The FR artifacts flow through the same phaseB3 buildArtifactsProjection as a
	// base Recipe; an artifact library `$import` resolves against this set,
	// sourced identically from the render input — single source, no second map.
	state.ArtifactLibraries = artifactsLibs

	// The Feature's own slots and no connection: a FeatureRecipe's Workload is
	// held to the Feature it implements, which draws none of the host
	// component's connections, so an entry there naming a connection is refused
	// as naming one the owner does not draw.
	//
	// The workload is resolved ahead of the source render because the identity
	// settled next is asked about with it, and the source render is the first
	// crossing that stamps that identity. Resolving it reads the template context
	// and the state built above and nothing the source render produces, so the
	// order changes no rendered byte — only which of two faults in one attachment
	// is reported first.
	if err := phaseB2(frCtx, state, validator.WorkloadSlots{Own: slots}); err != nil {
		return nil, "", err
	}

	// The identity is settled here, once, with the facts of the workload just
	// resolved on the question: some names a target builds from the identity —
	// a Service named after one of the workload's keys, the job a scheduled
	// workload emits — exist only for that workload, and a composed identity is
	// shortened until every one of them fits. It is settled before the source
	// render so the one value is what every crossing below stamps.
	if identity.named() {
		settled, err := SettleComposedComponentIdentity(ctx, frEngine, labels.AttachmentScope,
			fr.Spec.Capability, state.ParsedWorkload, identity.parts()...)
		if err != nil {
			return nil, "", err
		}
		synthNodeCtx.LabelComponentID = settled
		derivedComponentID = settled
	}

	// A FeatureRecipe declares no components, so its provider is handed none and owes
	// no answer about one. What its guest reports is kept on this render's own state
	// and judged once the last crossing below has run, as a node's own render is. The
	// facts still go where the caller wired them, if anywhere.
	synthNodeCtx.ComponentReportSink = state.recordComponentReport
	callerFactSink := synthNodeCtx.RenderFactSink
	synthNodeCtx.RenderFactSink = func(reported []RenderFact) {
		state.recordRenderFacts(reported)
		if callerFactSink != nil {
			callerFactSink(reported)
		}
	}

	// Sourced mode hits engine.Render; synthesized renders at B.4, artifacts at
	// B.3. EmitOriginSource files accumulate by sorted filename for
	// determinism. The Intermediate flag follows the same rule the component
	// path uses: a BoundaryAssembler that does not place its own artifacts
	// consumes Render output as fragment input.
	if hasSource {
		// The settled copy, so the identity this attachment's resources are
		// labelled with is the attachment's own on this crossing too. Only the
		// label moves: the copy leaves the target-name basis empty, so the release
		// name and the output-file prefix the author's chart renders under stay the
		// host component's.
		files, err := frEngine.Render(ctx, frValues, synthNodeCtx)
		if err != nil {
			return nil, "", cerrors.Wrap(err, cerrors.TranslationError, subject.sourceLocation(), "feature recipe render")
		}
		renderIsIntermediate := RenderIsIntermediate(frEngine)
		// Accumulate by sorted path for deterministic EmittedFile order, carrying
		// each file's producer-declared format onto the EmittedFile.
		sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
		for _, f := range files {
			state.EmittedFiles = append(state.EmittedFiles, EmittedFile{Name: f.Path, Origin: EmitOriginSource, Body: f.Content, Intermediate: renderIsIntermediate, Format: f.Format})
		}
	}

	// Reduce this render's mid-render state to the projection that outlives it, at
	// the position the component walk records its own: the synthetic Recipe above
	// carries the resolved source, the workload has now been parsed, and no
	// artifact template has been evaluated — which is the state each recorded value
	// names.
	state.recordAttachmentPillars()
	// Then ask the value declared over this owner's Workload whether one of its
	// containers names an environment variable twice, at the position the
	// component walk asks it for its own: after the recording it reads, and before
	// the artifacts pass and workload synthesis, both of which read the parsed
	// Workload.
	if err := runAttachmentWorkloadEnvironmentRule(ctx.Err, state); err != nil {
		return nil, "", err
	}
	if err := phaseB3(ctx, frCtx, state, frEngine, synthNodeCtx); err != nil {
		// The artifacts pass is the one crossing that hands the provider's own
		// error back untouched, so the category is assigned here: the
		// per-component caller returns this function's error unchanged. An
		// artifacts fault is normally a catalog fault — the entry, its import or
		// its template is what went wrong. A provider that rendered
		// non-deterministically is the exception, and it carries the same
		// translation category here that it carries on this function's source-
		// render and workload-synthesis crossings. renderHaltCategory is that
		// reading, and the component render path's own artifacts crossing and the
		// boundary-scope caller ask it too; each names its own crossing in the
		// message it adds.
		return nil, "", cerrors.Wrap(err, renderHaltCategory(err), subject.sourceLocation(), "feature recipe artifacts")
	}
	if err := phaseB4(ctx, frCtx, state, frEngine, synthNodeCtx); err != nil {
		return nil, "", err
	}
	if err := state.requireComponentReport(fr.Metadata.Name, synthNodeCtx.NodeID, synthNodeCtx.ProviderName); err != nil {
		return nil, "", cerrors.Wrap(err, cerrors.CatalogError, subject.sourceLocation(), "rendering "+subject.attachment())
	}
	// Reduce this render's completed emission to the projection that outlives it,
	// then ask the value declared over this owner's emission whether two of the
	// FeatureRecipe's blocks met on one output name.
	//
	// This is the position: every pass of this render that can contribute a file has
	// run, and the caller has not yet touched the set — the per-component caller
	// composes the attachment's output prefix onto every name, and the
	// boundary-scope caller routes them by the intermediate flag. Either would put
	// the set beyond the point at which it is this attachment's own emission under
	// the names its own blocks chose.
	//
	// The recording and the reading are adjacent deliberately: the rule reads the
	// retention, so recording anywhere but immediately before it would leave the
	// rule asked about an emission that is not this one.
	state.recordAttachmentEmission()
	if err := runAttachmentEmissionCollisionRule(ctx.Err, state); err != nil {
		return nil, "", err
	}

	return state.EmittedFiles, derivedComponentID, nil
}
