// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/analyzer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/parsersocket"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/ociref"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/plugintype"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// resolveSocketLookup returns the plugin-resolution lookup a Wasm socket uses:
// the caller-supplied override when present, else the build-time entity-fronted
// cascade (embed → colocated → local → cache) — the same fallback the
// renderer's per-node pipeline uses. It is resolved only after a socket confirms
// it has at least one plugin to run, so an unconfigured socket builds no lookup
// and stays a clean no-op.
//
// The attachment's tier selects how an unpinned gate plugin resolves — and for
// the governance socket the tier is a property of the attachment's role, so each
// runner passes the tier it knows statically rather than reading it from the
// socket. A mutating attachment (a label-transform or annotation-transform
// governance role) resolves strictly through the pinned entity-fronted cascade —
// its plugin shapes output bytes and is pinned in the lockfile. A verdict
// attachment (a verdict governance role, or the linter socket) renders an
// accept/reject verdict without shaping
// output, so its plugin is cached at pull but not pinned (cache-not-pin): the
// entity-fronted cascade is tried first (honoring a pin / Tier-1 / embed source),
// and an unpinned gate plugin that misses there resolves from the pull-populated
// cache by URI.
//
// A mutating attachment gains that same fall-through in exactly one state: no
// lockfile was supplied at all. The pins are what address the versioned cache
// slot a mutating guest's bytes live in, so a caller with no lockfile addresses
// the unversioned slot and misses a guest that is on disk — the acquisition pass
// is the standing case, since it is the pass that WRITES the lockfile and so has
// none to read. Deriving the address from the cached manifest instead is what
// closes that loop. The state is deliberately "no lockfile", not "no pin for this
// plugin": a caller that supplied one has declared that pins govern here, so a
// mutating attachment missing from it is an unpinned output-shaping guest and
// still halts. Where the catalog serves no cache-backed Plugin read there is no
// manifest to derive from, and the pinned cascade's own halt is the honest one.
func resolveSocketLookup(inputs Inputs, catalogLookup resolver.CatalogLookup, tier workspaceconfig.SocketTier) pluginpath.Lookup {
	if inputs.PluginPathLookup != nil {
		return inputs.PluginPathLookup
	}
	base := buildEntityPluginLookup(inputs, catalogLookup)
	if tier != workspaceconfig.SocketTierVerdict {
		if inputs.Lockfile != nil || catalogLookup.PluginFromCache == nil {
			return base
		}
		return resolver.VerdictLookup(base, func(entityURI string) (pluginpath.ResolvedPlugin, error) {
			return resolveTransformSocketPluginFromCache(inputs, catalogLookup, entityURI)
		})
	}
	return resolver.VerdictLookup(base, func(entityURI string) (pluginpath.ResolvedPlugin, error) {
		return resolveVerdictSocketPluginFromCache(inputs, catalogLookup, entityURI)
	})
}

// resolveTransformSocketPluginFromCache resolves a transform-role governance
// plugin from the content cache when no lockfile supplied its address. It reads
// the Plugin entity from the cache (manifest root of trust) for the entity's
// authored contract and runtime limits and the .wasm layer content digest, then
// resolves the executable through the shared artifact cascade keyed by that
// manifest-derived digest — the same verified cache read the pinned path
// performs, so the .wasm is digest-checked exactly as a pinned plugin's is. A
// plugin the binary carries runs the binary's own module instead, which that
// digest does not describe (resolver.ResolveVerdictPluginFromCache).
//
// No recorded digests are supplied, and that is the honest value rather than an
// omission: a transform attachment's recorded identity is the lockfile pin, and
// this resolution runs only where there is no lockfile to hold one. The digests
// recorded for the gates that return an accept-or-reject verdict address a
// different axis and must not be applied here.
//
// The cache slot holding the entity is addressed by the reference the acquisition
// wrote it under, which carries a version; a reconstructed attachment names its
// plugin by bare coordinate, so the version is taken from the entity the catalog
// resolves for that coordinate. A reference that already carries a version is
// passed through untouched, so the authored form is never rewritten.
func resolveTransformSocketPluginFromCache(inputs Inputs, catalogLookup resolver.CatalogLookup, entityURI string) (pluginpath.ResolvedPlugin, error) {
	sources := resolver.VerdictPluginTierSources{
		ColocatedDirs: catalogLookup.PluginColocatedDirs,
		WorkspaceRoot: inputs.WorkspaceRoot,
		CacheDir:      inputs.WorkspaceConfig.ResolvedArtifactCacheDir(),
	}
	return resolver.ResolveVerdictPluginFromCache(sources, resolver.VerdictPluginTrust{}, inputs.WorkspaceConfig.Plugins.Runtime, catalogLookup.PluginFromCache, versionedEntityRef(catalogLookup, entityURI))
}

// versionedEntityRef returns the reference the content cache holds a Plugin
// entity under: the caller's reference when it already carries a version tag,
// else that reference with the version of the entity the catalog resolves for it
// appended. A reference the catalog matches no entity for, or an entity carrying
// no version, is returned unchanged — there is nothing to append, and the cache
// read reports its own clean miss.
func versionedEntityRef(catalogLookup resolver.CatalogLookup, entityURI string) string {
	if _, _, hasVersion := ociref.SplitVersionTag(entityURI); hasVersion {
		return entityURI
	}
	if catalogLookup.Plugin == nil {
		return entityURI
	}
	entity, ok := catalogLookup.Plugin(entityURI)
	if !ok || entity.Metadata.Version == "" {
		return entityURI
	}
	return entityURI + ":" + entity.Metadata.Version
}

// resolveVerdictSocketPluginFromCache resolves a verdict-socket (policy / linter)
// plugin from the pull-populated cache by its entity URI, with no lockfile pin.
// It reads the Plugin entity from the cache (manifest root of trust) to obtain the
// entity's authored contract and runtime limits and the .wasm layer content
// digest, then resolves the executable through the shared artifact cascade keyed
// by that manifest-derived digest — the same verified Tier-2 cache read the pinned
// path uses, so the .wasm is digest-checked exactly as a pinned plugin's is. A
// plugin the binary carries runs the binary's own module instead, which that
// digest does not describe. The entity axis is never pinned or drift-gated.
func resolveVerdictSocketPluginFromCache(inputs Inputs, catalogLookup resolver.CatalogLookup, entityURI string) (pluginpath.ResolvedPlugin, error) {
	sources := resolver.VerdictPluginTierSources{
		ColocatedDirs: catalogLookup.PluginColocatedDirs,
		WorkspaceRoot: inputs.WorkspaceRoot,
		CacheDir:      inputs.WorkspaceConfig.ResolvedArtifactCacheDir(),
	}
	// The digests recorded as trusted, and the signature requirement a plugin the
	// record holds no signature for is held to, travel in on the pipeline inputs,
	// supplied by the surface that composed the governance attachments. An empty set
	// is the ordinary first-run state and resolves against the manifest-derived
	// digest alone; a recorded digest is compared against it and a disagreement
	// halts, and a recorded signature's cached bundle is re-hashed.
	return resolver.ResolveVerdictPluginFromCache(sources, inputs.VerdictPluginTrust, inputs.WorkspaceConfig.Plugins.Runtime, catalogLookup.PluginFromCache, entityURI)
}

// invokeSocketPlugin is the one dispatch every governance role shares — the two
// verdict roles and the two transform roles alike. It loads the attached plugin
// through the shared describe() gate, checks the attachment's settings against
// the settings schema the plugin declares, invokes the attachment's export against
// payload, and returns the guest's output bytes. A per-invocation loader,
// describe() validation at load, and a Close that fires as the call unwinds keep a
// socket from leaking a Wazero instance; the describe() gate refuses a plugin that
// lacks the export or declares a descriptor the host rejects.
//
// Settings. A plugin that declares a settings schema has its attachment's
// with.settings checked against it, and settings that do not conform halt the
// build loudly, wrapping ErrPolicySettingsInvalid, before the guest is invoked; a
// plugin that declares no schema accepts any settings (free-form pass-through).
// The check belongs to the dispatch rather than to a role because every role hands
// the guest the same attachment settings: a check made at some roles and not at
// others would let the same misconfiguration halt one build and run in the next,
// depending only on where the plugin was attached.
//
// The export is the entry function the attachment names, or roleDefault — the
// role's listed default — when it names none. The caller supplies that default
// because each role has one export, and a shared accessor cannot tell which role it
// is being asked about. What becomes of the output is the caller's: a verdict
// runner reads an accept-or-reject and has no code path that would apply a change
// from it, so a verdict role stays non-mutating whatever the guest emits.
//
// The loader carries the process-wide shared compilation cache (honoring the ctx
// persistent-cache dial), so a socket guest compiles once and every later socket
// call and concurrent request reuses the machine code. When the caller declares an
// expected plugin type on spec.PluginType, the loaded descriptor's self-reported
// plugin_type must match it; a mismatch fails loudly with a legible message rather
// than through the cryptic missing-export error the wrong export name would
// otherwise raise. The governance runners set the governance type, which every
// governance guest reports; what a governance plugin may emit is fixed by the role
// the runner dispatches it at, not by this type check.
func invokeSocketPlugin(ctx context.Context, spec wasm.PluginSpec, roleDefault wasm.HostExport, function string, payload []byte, settings map[string]any) ([]byte, error) {
	loader := wasm.NewCachingLoaderFromContext(ctx, nil)
	plugin, desc, err := loader.LoadAndDescribe(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}
	defer plugin.Close(ctx)
	if serr := desc.ValidateSettings(settings); serr != nil {
		return nil, fmt.Errorf("with.settings does not satisfy the plugin's declared settings schema: %v: %w", serr, ErrPolicySettingsInvalid())
	}
	out, err := wasm.InvokeAuthoredExport(ctx, plugin, desc, roleDefault, function, payload)
	if err != nil {
		return nil, fmt.Errorf("call %q: %w", wasm.AuthoredExportName(roleDefault, function), err)
	}
	return out, nil
}

// runMutatorSocket runs the Step-2 mutator socket: for each configured mutator
// plugin, in order, it assembles the MutatorInput — each node's labels and
// declared values — from the topology result, encodes it as canonical CBOR,
// dispatches the plugin's mutate export (or a per-attachment override), and
// applies the returned JSON Patches to the node-label surface. This socket
// carries canonical CBOR in both directions; the
// patch documents it returns stay opaque and are still JSON, because the socket
// carries them verbatim rather than reading into them. It runs
// between topology construction and IR build so the auto-tagged labels flow into
// the IR. An unconfigured socket is a no-op (returns nil before any resolution),
// which keeps a build with no mutator attachment byte-identical to a build
// without the socket; a run asked for the policy payloads still assembles the
// payload, to record it, and dispatches nothing. A resolution, load, settings, or patch-confinement failure halts the
// build loudly, as does an output that is not this socket's shape — a dispatched
// export whose output carries a field the label-transform shape does not declare
// is refused rather than read as an empty patch list.
func runMutatorSocket(ctx context.Context, inputs Inputs, catalogLookup resolver.CatalogLookup, topo *topology.TopologyResult) error {
	refs := inputs.WorkspaceConfig.Plugins.GovernanceRefsForRole(plugintype.RoleLabelTransform)
	if len(refs) == 0 && !inputs.policyInputs.wanted() {
		return nil
	}
	cc := mutatorCompilationContext(inputs.Release)
	inputs.policyInputs.reach(plugintype.RoleLabelTransform, len(refs))
	if len(refs) == 0 {
		// Nothing is attached, and the payloads were asked for: the payload an
		// attachment with no sources and no settings would be handed, from the same
		// assembly, dispatched to nobody.
		mi, err := topology.AssembleMutatorInput(topo, catalogLookup, cc, mutatorSources(workspaceconfig.PluginRef{}), attachmentSettings(workspaceconfig.PluginRef{}))
		if err != nil {
			// No plugin is attached here, so the build has nothing to halt on: the
			// failure is the payload's alone, and it is reported where the payloads
			// are written rather than changing the run.
			inputs.policyInputs.fail(plugintype.RoleLabelTransform, err)
			return nil
		}
		inputs.policyInputs.record(plugintype.RoleLabelTransform, -1, workspaceconfig.PluginRef{}, mi)
		return nil
	}
	lookup := resolveSocketLookup(inputs, catalogLookup, workspaceconfig.SocketTierMutating)

	for i, ref := range refs {
		export := wasm.AuthoredExportName(wasm.MutateExport, ref.Function)
		resolved, err := lookup(ref.URI)
		if err != nil {
			return fmt.Errorf("label-transform: resolve plugin %q: %w", ref.URI, err)
		}
		mi, err := topology.AssembleMutatorInput(topo, catalogLookup, cc, mutatorSources(ref), attachmentSettings(ref))
		if err != nil {
			return fmt.Errorf("label-transform: assemble input for plugin %q: %w", ref.URI, err)
		}
		inputs.policyInputs.record(plugintype.RoleLabelTransform, i, ref, mi)
		payload, err := mi.EncodeCBOR()
		if err != nil {
			return fmt.Errorf("label-transform: encode input for plugin %q: %w", ref.URI, err)
		}
		spec := resolver.PluginSpec(pluginRefName(ref.URI), resolved)
		spec.PluginType = wasm.PluginTypeGovernance
		out, err := invokeSocketPlugin(ctx, spec, wasm.MutateExport, ref.Function, payload, attachmentSettings(ref))
		if err != nil {
			return fmt.Errorf("label-transform: plugin %q: %w", ref.URI, err)
		}
		var mo topology.MutatorOutput
		if err := wasm.DecodeGuestOutputCBOR(export, out, &mo); err != nil {
			return fmt.Errorf("label-transform: plugin %q: %w", ref.URI, err)
		}
		if err := wasm.GuestReturnedError(ref.URI, export, wasm.GuestFailure{Message: mo.Error}); err != nil {
			return fmt.Errorf("label-transform: plugin %q: %w", ref.URI, err)
		}
		if err := topology.ApplyMutatorPatches(topo, mo); err != nil {
			return fmt.Errorf("label-transform: plugin %q: %w", ref.URI, err)
		}
	}
	return nil
}

// runPolicySocket runs the Step-4 policy socket: it encodes the analyzer's
// assembled PolicyInput (the full IR graph plus precalculated paths) with every
// declared-sensitive leaf withheld as canonical CBOR, dispatches each configured
// policy plugin's verdict_ir export (or a per-attachment override), and appends
// one AnalysisError per failed verdict to analysis.Errors. The socket carries
// canonical CBOR in both directions: the graph rides as a structural map whose
// order-preserving containers keep the order the graph holds them in, and the
// verdict list comes back in the same encoding. Appending (rather than
// returning a function-level error) routes a policy rejection through the same
// gate selector and appliesTo violations use: RunPipeline joins Errors into a
// build-halting error, while the Tier-4 validation path surfaces them as
// diagnostics — so a policy rejection halts a build without breaking daemon
// responsiveness. Policy never mutates.
// An unconfigured socket is a no-op; a run asked for the policy payloads still
// assembles the payload, to record it, and dispatches nothing. A resolution or
// load failure halts the build
// loudly (a misconfigured plugin is a build fault, not a policy verdict), and so
// does an output that is not this socket's shape: an attachment whose entry
// function names an export returning some other envelope is refused rather than
// read as a verdict list that happens to be empty, which is a legitimate allow.
func runPolicySocket(ctx context.Context, inputs Inputs, catalogLookup resolver.CatalogLookup, analysis *analyzer.AnalysisResult) error {
	refs := inputs.WorkspaceConfig.Plugins.GovernanceRefsForRole(plugintype.RoleIRVerdict)
	if len(refs) == 0 && !inputs.policyInputs.wanted() {
		return nil
	}
	if analysis == nil || analysis.PolicyInput == nil {
		return nil
	}

	// The graph a policy plugin receives is the one the printed graph shows:
	// every leaf the graph's own sensitivity markings name — an attachment's
	// values and infra, whatever scope or connection it was written on, a
	// boundary attachment's infra, a node's own values and infra, and a
	// connection's values and infra, on its edge and in its node's authored
	// `uses` entry — arrives
	// as the withheld marker rather than as the value an author wrote. What a
	// policy reasons on stays readable: each attachment's type, resolved version,
	// labels, catalog annotations, binding, connection, realization and origin, the
	// markings themselves, and every leaf no declaration marks. A plugin judges where a
	// declared-sensitive datum travels, never the datum itself.
	//
	// It is the same withholding the command line applies when it prints the
	// graph, called rather than restated, so the two surfaces cannot come to
	// disagree about which leaves a declaration covers. It runs once per run,
	// before the first dispatch, and it copies: the graph the analysis carries
	// shares its maps with the graph the assertions and the render read after
	// this socket returns, so a substitution made in place would reach the
	// rendered artifacts.
	withheld := redact.Graph(&analysis.PolicyInput.Graph)

	inputs.policyInputs.reach(plugintype.RoleIRVerdict, len(refs))
	if len(refs) == 0 {
		// Nothing is attached, and the payloads were asked for: the payload an
		// attachment with no sources and no settings would be handed, from the same
		// assembly, dispatched to nobody.
		if in, err := irVerdictInput(analysis.PolicyInput, withheld, workspaceconfig.PluginRef{}); err == nil {
			inputs.policyInputs.record(plugintype.RoleIRVerdict, -1, workspaceconfig.PluginRef{}, in)
		} else {
			inputs.policyInputs.fail(plugintype.RoleIRVerdict, err)
		}
		return nil
	}
	lookup := resolveSocketLookup(inputs, catalogLookup, workspaceconfig.SocketTierVerdict)

	for i, ref := range refs {
		export := wasm.AuthoredExportName(wasm.VerdictIRExport, ref.Function)
		resolved, err := lookup(ref.URI)
		if err != nil {
			return fmt.Errorf("ir-verdict: resolve plugin %q: %w", ref.URI, err)
		}
		in, err := irVerdictInput(analysis.PolicyInput, withheld, ref)
		if err != nil {
			return fmt.Errorf("ir-verdict: plugin %q: %w", ref.URI, err)
		}
		inputs.policyInputs.record(plugintype.RoleIRVerdict, i, ref, in)
		payload, err := in.EncodeCBOR()
		if err != nil {
			return fmt.Errorf("ir-verdict: encode input for plugin %q: %w", ref.URI, err)
		}
		spec := resolver.PluginSpec(pluginRefName(ref.URI), resolved)
		spec.PluginType = wasm.PluginTypeGovernance
		out, err := invokeSocketPlugin(ctx, spec, wasm.VerdictIRExport, ref.Function, payload, in.Settings)
		if err != nil {
			return fmt.Errorf("ir-verdict: plugin %q: %w", ref.URI, err)
		}
		var po abi.PolicyOutput
		if err := wasm.DecodeGuestOutputCBOR(export, out, &po); err != nil {
			return fmt.Errorf("ir-verdict: plugin %q: %w", ref.URI, err)
		}
		if err := wasm.GuestReturnedError(ref.URI, export, wasm.GuestFailure{Message: po.Error}); err != nil {
			return fmt.Errorf("ir-verdict: plugin %q: %w", ref.URI, err)
		}
		if err := wasm.GuestDiagnosticSeverities(ref.URI, export, po.Results); err != nil {
			return fmt.Errorf("ir-verdict: %w", err)
		}
		analysis.Errors = append(analysis.Errors, policyVerdictErrors(ref.URI, po)...)
		for _, r := range po.Results {
			switch r.Severity {
			case analyzer.SeverityWarn:
				// A warn verdict at this role joins the static-analysis advisory
				// stream, which is displayed and recorded together further down the
				// run. It is deliberately NOT recorded here as well: one advisory
				// recorded at two points is one advisory delivered twice.
				//
				// It joins that stream as the diagnostic the guest emitted, keeping
				// the location the guest set, and only its message is replaced by the
				// attributed line the display shows. The stream carries the diagnostic
				// shape precisely so this conversion loses nothing: flattening the
				// verdict to a sentence here would destroy a position the guest
				// computed, one layer before any channel could carry it.
				analysis.Warnings = append(analysis.Warnings,
					advisoryFromPolicyVerdict(r, policyWarnMessage(ref.URI, r)))
			case analyzer.SeverityInfo:
				emitPolicyInfo(inputs, ref.URI, r)
			}
		}
	}
	return nil
}

// irVerdictInput assembles the payload the ir-verdict role hands the attachment
// ref: the analysis's assembled input with its graph replaced by the withheld
// copy, plus the attachment's own sources and settings. It is the one assembly of
// that payload: the dispatch encodes what it returns, and a run asked for the
// payloads records the same value. The graph fields are shared references (a
// shallow copy), so a per-attachment payload adds only that attachment's inputs.
func irVerdictInput(base *analyzer.PolicyInput, withheld *types.IRGraph, ref workspaceconfig.PluginRef) (analyzer.PolicyInput, error) {
	sources, err := readPolicySources(ref)
	if err != nil {
		return analyzer.PolicyInput{}, err
	}
	in := *base
	in.Graph = *withheld
	in.Sources = sources
	in.Settings = attachmentSettings(ref)
	// The wire always carries the path list, empty where there is no route, and a
	// guest hands its policy an empty list. Held as an empty list rather than as
	// none, the payload written out for an author reads the same way; the encoding
	// the guest receives is the same either way.
	if in.PrecalculatedPaths == nil {
		in.PrecalculatedPaths = []analyzer.PrecalculatedPath{}
	}
	return in, nil
}

// renderVerdictInput assembles the payload the render-verdict role hands the
// attachment ref: the rendered artifacts, sorted by path, plus the attachment's
// own sources and settings. It is the one assembly of that payload, for the
// reason irVerdictInput is.
func renderVerdictInput(artifacts []analyzer.RenderedArtifact, ref workspaceconfig.PluginRef) (analyzer.RenderPolicyInput, error) {
	sources, err := readPolicySources(ref)
	if err != nil {
		return analyzer.RenderPolicyInput{}, err
	}
	return analyzer.RenderPolicyInput{
		Artifacts: artifacts,
		Sources:   sources,
		Settings:  attachmentSettings(ref),
	}, nil
}

// runRenderPolicySocket runs the render-verdict governance socket after
// RenderAll: for each governance attachment the operator authored at the
// render-verdict role,
// it hands the plugin the rendered artifacts (path-sorted into a canonical
// order) plus the attachment's own sources and settings, encoded as canonical
// CBOR, and routes the returned verdicts — read back in the same encoding — by
// severity. halt stops the build loudly — the runner returns a joined
// error built from the same policyVerdictErrors → ToCompilerError conversion the
// IR-stage gate uses, so the halt carries ErrPolicyViolation exactly as an
// IR-stage halt does. warn and info print to the diagnostic sink and the build
// proceeds. Which attachments run here is fixed by the authored role, never by
// anything the guest self-reports: an attachment authored at the ir-verdict role
// is dispatched at static analysis instead, and a guest serving both is attached
// once per role. An unconfigured socket is a no-op; a run asked for the policy
// payloads still assembles the payload, to record it, and dispatches nothing. A
// resolution, load or source-read
// failure halts the build loudly (a misconfigured attachment is a build fault,
// not a policy verdict), and so does an output that is not this socket's shape —
// refused rather than read as an empty verdict list, which is a legitimate
// allow.
func runRenderPolicySocket(ctx context.Context, inputs Inputs, catalogLookup resolver.CatalogLookup, files map[string]renderer.AssembledFile) error {
	refs := inputs.WorkspaceConfig.Plugins.GovernanceRefsForRole(plugintype.RoleRenderVerdict)
	if len(refs) == 0 && !inputs.policyInputs.wanted() {
		return nil
	}
	inputs.policyInputs.reach(plugintype.RoleRenderVerdict, len(refs))
	artifacts, err := sortedRenderedArtifacts(ctx, inputs, catalogLookup, files)
	if len(refs) == 0 {
		// Nothing is attached, and the payloads were asked for: the payload an
		// attachment with no sources and no settings would be handed, from the same
		// assembly, dispatched to nobody. With no plugin to hand it to, a failure to
		// assemble it is the payload's alone and changes nothing about the build.
		if err != nil {
			inputs.policyInputs.fail(plugintype.RoleRenderVerdict, err)
			return nil
		}
		if in, ierr := renderVerdictInput(artifacts, workspaceconfig.PluginRef{}); ierr == nil {
			inputs.policyInputs.record(plugintype.RoleRenderVerdict, -1, workspaceconfig.PluginRef{}, in)
		} else {
			inputs.policyInputs.fail(plugintype.RoleRenderVerdict, ierr)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("render-verdict: %w", err)
	}
	lookup := resolveSocketLookup(inputs, catalogLookup, workspaceconfig.SocketTierVerdict)

	var haltErrs []analyzer.AnalysisError
	for i, ref := range refs {
		export := wasm.AuthoredExportName(wasm.VerdictRenderExport, ref.Function)
		resolved, err := lookup(ref.URI)
		if err != nil {
			return fmt.Errorf("render-verdict: resolve plugin %q: %w", ref.URI, err)
		}
		in, err := renderVerdictInput(artifacts, ref)
		if err != nil {
			return fmt.Errorf("render-verdict: plugin %q: %w", ref.URI, err)
		}
		inputs.policyInputs.record(plugintype.RoleRenderVerdict, i, ref, in)
		settings := in.Settings
		payload, err := in.EncodeCBOR()
		if err != nil {
			return fmt.Errorf("render-verdict: encode input for plugin %q: %w", ref.URI, err)
		}
		spec := resolver.PluginSpec(pluginRefName(ref.URI), resolved)
		spec.PluginType = wasm.PluginTypeGovernance
		out, err := invokeSocketPlugin(ctx, spec, wasm.VerdictRenderExport, ref.Function, payload, settings)
		if err != nil {
			return fmt.Errorf("render-verdict: plugin %q: %w", ref.URI, err)
		}
		var po abi.PolicyOutput
		if err := wasm.DecodeGuestOutputCBOR(export, out, &po); err != nil {
			return fmt.Errorf("render-verdict: plugin %q: %w", ref.URI, err)
		}
		if err := wasm.GuestReturnedError(ref.URI, export, wasm.GuestFailure{Message: po.Error}); err != nil {
			return fmt.Errorf("render-verdict: plugin %q: %w", ref.URI, err)
		}
		if err := wasm.GuestDiagnosticSeverities(ref.URI, export, po.Results); err != nil {
			return fmt.Errorf("render-verdict: %w", err)
		}
		haltErrs = append(haltErrs, policyVerdictErrors(ref.URI, po)...)
		for _, r := range po.Results {
			switch r.Severity {
			case analyzer.SeverityWarn:
				// Displayed and recorded together, so the recorded order is the
				// displayed order. Unlike the ir-verdict role's warn, this one has no
				// advisory stream to join — it is displayed here directly — so here is
				// where it joins the channel. The line is printed exactly as that
				// stream prints the ir-verdict role's warn, so a warning reads the same
				// whichever verdict role raised it: the attributed line already names
				// the severity, so no second label is prefixed.
				line := policyWarnMessage(ref.URI, r)
				fmt.Fprintf(inputs.display(), "  %s\n", line)
				inputs.AdvisoryLog.record(advisoryFromPolicyVerdict(r, line))
			case analyzer.SeverityInfo:
				emitPolicyInfo(inputs, ref.URI, r)
			}
		}
	}
	if len(haltErrs) == 0 {
		return nil
	}
	errs := make([]error, len(haltErrs))
	for i := range haltErrs {
		errs[i] = haltErrs[i].ToCompilerError()
	}
	return stderrors.Join(errs...)
}

// attachmentSettings returns the free-form settings object the attachment
// declared, or nil when the attachment declares none. It reaches the plugin
// decoded and re-encoded as JSON, so its keys arrive sorted rather than in the
// order the author wrote them. The host acts on none of its content; the one
// thing it does with it is check it against the settings schema the plugin
// declares, at dispatch ([invokeSocketPlugin]). The accessor is role-agnostic —
// every governance role reads an attachment's settings through it.
func attachmentSettings(ref workspaceconfig.PluginRef) map[string]any {
	if ref.With == nil {
		return nil
	}
	return ref.With.Settings
}

// mutatorSources projects the attachment's pinned source files into the mutator
// socket's ordered source entries, sorted by base name. It deliberately diverges
// from readPolicySources: the policy socket reads live host files at compile
// time, whereas the mutator reads CONTENT pinned in the lockfile and
// reconstructed onto the ref (PinnedSources) — so a mutator build stays
// byte-identical after a post-pull change to the source file. Returns nil when
// the attachment pins no sources.
func mutatorSources(ref workspaceconfig.PluginRef) []topology.MutatorSource {
	if ref.With == nil || len(ref.With.PinnedSources) == 0 {
		return nil
	}
	sources := make([]topology.MutatorSource, 0, len(ref.With.PinnedSources))
	for _, s := range ref.With.PinnedSources {
		sources = append(sources, topology.MutatorSource{Path: s.Path, Content: s.Content})
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Path < sources[j].Path })
	return sources
}

// readPolicySources reads the attachment's declared source files at compile time
// into the opaque-content payload entries the socket hands the plugin. Each entry
// carries the file's base name (never an absolute host path — portability and
// determinism) and its bytes as an opaque string the host never parses; the
// result is sorted by base name so the wire is byte-identical across runs. The
// paths are the already-resolved absolute paths the config layer anchored. A read
// failure is a loud build fault (a misconfigured attachment), not a policy
// verdict. Returns nil when the attachment declares no sources.
func readPolicySources(ref workspaceconfig.PluginRef) ([]analyzer.PolicySource, error) {
	if ref.With == nil || len(ref.With.Sources) == 0 {
		return nil, nil
	}
	sources := make([]analyzer.PolicySource, 0, len(ref.With.Sources))
	for _, p := range ref.With.Sources {
		content, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read source %q: %w", p, err)
		}
		sources = append(sources, analyzer.PolicySource{
			Path:    filepath.Base(p),
			Content: string(content),
		})
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Path < sources[j].Path })
	return sources, nil
}

// policyNativeFormats are the source formats the policy guest reads natively
// from an artifact's raw Content — it decodes JSON directly and parses YAML
// itself — so the host does not pre-parse them and their Tree stays empty. Every
// other format the extension table resolves is non-native: the host runs the
// matching parser and carries the parsed tree alongside the raw content, so a
// policy can reason over the structure of a format it cannot read on its own
// (HCL, for example). The set is the single home of the native/non-native
// distinction the render-policy seam applies.
var policyNativeFormats = map[string]bool{
	"json": true,
	"yaml": true,
}

// sortedRenderedArtifacts projects the render output map into the render-stage
// policy payload's ordered artifact list, sorted by path. Sorting the map keys
// into a list here is determinism-safe: this is a socket INPUT payload, not an
// emitted artifact, so the sort yields one canonical wire order for identical
// input.
//
// The parser format is selected in precedence order: the producer-declared
// format the rendering provider carried for the artifact wins; absent that, the
// path extension selects it. There is no third path — the host never inspects an
// artifact's content to guess a format. For an artifact whose selected format the
// policy guest does not read natively, the host parses the content through the
// resolved parser and carries the parsed tree on the artifact, so a policy can
// reason over the structure of a non-native format. A native format (JSON, YAML)
// and a selection that yields no format both leave the tree empty — the guest
// reads the raw content directly, and the two native-format render-policy paths
// stay byte-identical. The parser is the catalog's for the format, or, where the
// catalog serves none, the one the binary carries. It feeds a verdict gate, so
// the host carries no reproducibility posture of its own; a core parser embedded
// in the binary resolves with no lockfile pin. A parse resolution or invocation failure on a
// non-native artifact halts loudly rather than dropping the tree silently.
func sortedRenderedArtifacts(ctx context.Context, inputs Inputs, catalogLookup resolver.CatalogLookup, files map[string]renderer.AssembledFile) ([]analyzer.RenderedArtifact, error) {
	arts := make([]analyzer.RenderedArtifact, 0, len(files))
	for path, af := range files {
		arts = append(arts, analyzer.RenderedArtifact{Path: path, Content: string(af.Content), Format: af.Format})
	}
	sort.Slice(arts, func(i, j int) bool { return arts[i].Path < arts[j].Path })

	var res parsersocket.ParserResolver
	var load parsersocket.ParserLoader
	for i := range arts {
		format, ok := parsersocket.SelectFormat(arts[i].Format, arts[i].Path)
		if !ok || policyNativeFormats[format] {
			continue
		}
		if res == nil {
			res, load = parserSeam(inputs, catalogLookup)
		}
		out, err := parsersocket.ParseArtifact(ctx, res, load, format, []byte(arts[i].Content), nil)
		if err != nil {
			return nil, fmt.Errorf("parse artifact %q as %q: %w", arts[i].Path, format, err)
		}
		arts[i].Tree = json.RawMessage(out.Tree)
	}
	return arts, nil
}

// parserResolverFunc adapts the catalog's format→parser lookup to the
// parser-socket resolver seam.
type parserResolverFunc func(format string) (types.Plugin, error)

func (f parserResolverFunc) ParserPluginForFormat(format string) (types.Plugin, error) {
	if f == nil {
		return types.Plugin{}, fmt.Errorf("no parser resolver is available: the catalog exposes no parser lookup")
	}
	return f(format)
}

// parserSeam builds the resolver and loader the render-policy stage hands to the
// parser socket. The resolver fronts the catalog's format→parser lookup, with the
// parsers the binary carries behind it for a format the catalog serves no parser
// for — the same resolution an import takes — so a workspace whose catalog holds
// no parser still parses a format the binary carries a parser for. The loader
// resolves the parser entity's bytes through the same entity-fronted cascade the
// render pipeline uses (embed → colocated → local → cache), so a core parser
// embedded in the binary resolves offline with no lockfile pin.
func parserSeam(inputs Inputs, catalogLookup resolver.CatalogLookup) (parsersocket.ParserResolver, parsersocket.ParserLoader) {
	res := parsersocket.WithBinaryParsers(parserResolverFunc(catalogLookup.ParserPlugin))
	cascade := buildPluginResolver(inputs, catalogLookup.PluginColocatedDirs).Resolve
	load := func(p types.Plugin) (wasm.PluginSpec, error) {
		resolved, err := cascade(p.ArtifactReference())
		if err != nil {
			return wasm.PluginSpec{}, err
		}
		resolved.Contract = resolver.PluginContractClaim(p)
		resolved.Limits = resolver.PluginRuntimeLimits(p, inputs.WorkspaceConfig.Plugins.Runtime)
		return resolver.PluginSpec(pluginRefName(p.Coordinate()), resolved), nil
	}
	return res, load
}

// policyVerdictErrors converts a policy plugin's output into one AnalysisError
// per HALT verdict, in plugin-emitted order. Only fired verdicts appear in the
// output, and only a halt verdict stops the build — warn and info verdicts are
// handled by the socket runner as non-halting diagnostics — so a result set with
// no halt verdict adds nothing and the build proceeds. Each error carries the
// AnalysisErrorPolicy kind (so its message renders verbatim) and the
// ErrPolicyViolation sentinel (so the build error is errors.Is-recoverable), and
// its message names the rejecting plugin, the plugin-supplied verdict message,
// and whatever optional detail the verdict carried.
// It is the single conversion both stages use: the IR-stage gate appends its
// result to analysis.Errors, and the render-stage runner turns its result into a
// joined ToCompilerError halt.
func policyVerdictErrors(pluginURI string, po abi.PolicyOutput) []analyzer.AnalysisError {
	var errs []analyzer.AnalysisError
	for _, r := range po.Results {
		if r.Severity != analyzer.SeverityHalt {
			continue
		}
		errs = append(errs, analyzer.AnalysisError{
			Kind:     analyzer.AnalysisErrorPolicy,
			Message:  fmt.Sprintf("policy plugin %q rejected the build: %s%s", pluginRefName(pluginURI), r.Message, policyVerdictDetail(r)),
			Sentinel: analyzer.ErrPolicyViolation(),
		})
	}
	return errs
}

// policyWarnMessage formats a warn verdict for the diagnostic sink, naming the
// flagging plugin and carrying the plugin-supplied message and detail.
func policyWarnMessage(pluginURI string, r abi.Diagnostic) string {
	return fmt.Sprintf("policy plugin %q warning: %s%s", pluginRefName(pluginURI), r.Message, policyVerdictDetail(r))
}

// emitPolicyInfo displays an info verdict on the run's display under a
// distinct "info:" label, in plugin-emitted order, with zero effect on the
// build outcome.
//
// For an info verdict that label is the severity's own wire value, so a reader
// sees the word the plugin sent. That holds of this label rather than of the
// routes generally: each route's printed label is its own literal, so a label
// cannot be read off the severity that selected it, nor the severity off the
// label.
// The verdict is recorded on the advisory channel beside its display, so a
// caller that reads no terminal receives it too. The recorded entry keeps the
// location the guest set; see advisoryFromPolicyVerdict for why its message
// carries the plugin attribution rather than leaving it to the display.
func emitPolicyInfo(inputs Inputs, pluginURI string, r abi.Diagnostic) {
	line := fmt.Sprintf("policy plugin %q: %s%s", pluginRefName(pluginURI), r.Message, policyVerdictDetail(r))
	fmt.Fprintf(inputs.display(), "  info: %s\n", line)
	inputs.AdvisoryLog.record(advisoryFromPolicyVerdict(r, line))
}

// policyVerdictDetail renders the optional fields a fired verdict carried beside
// its severity and message, as a bracketed suffix appended to the rendered
// verdict — empty when the verdict carried none, so a verdict that sets only
// severity and message renders with no suffix at all.
//
// It is the single detail renderer all three verdict surfaces share (the halt,
// the warn diagnostic, and the info record), so a verdict's detail reads
// identically whichever severity routed it. Fields emit in a fixed order and are
// labelled by the wire key that carried them, so the rendering is deterministic
// and a reader can trace each value back to the field the plugin populated. A
// location renders its most specific available locator: the source-byte span
// when the plugin pinned one, else the structured document position.
func policyVerdictDetail(d abi.Diagnostic) string {
	var parts []string
	if d.Code != "" {
		parts = append(parts, "code="+d.Code)
	}
	if d.RuleID != "" {
		parts = append(parts, "rule_id="+d.RuleID)
	}
	if d.Classification != "" {
		parts = append(parts, "classification="+d.Classification)
	}
	if d.SourceRef != "" {
		parts = append(parts, "source_ref="+d.SourceRef)
	}
	if loc := policyVerdictLocation(d.Location); loc != "" {
		parts = append(parts, "location="+loc)
	}
	if d.Suggest != "" {
		parts = append(parts, "suggest="+d.Suggest)
	}
	if len(parts) == 0 {
		return ""
	}
	return " [" + strings.Join(parts, "; ") + "]"
}

// policyVerdictLocation renders a verdict's location as one locator string, or
// empty when the verdict carried no location or an empty one. The span wins when
// present because it is the byte-exact position; otherwise the structured
// document coordinates render, each omitted when the plugin left it unset.
//
// The instance the verdict concerns is not spelled here. The coordinates are
// handed to the one composer of a position and an instance,
// cerrors.SourceLocation.String, which writes it after them as "(instance <id>)",
// or alone as "instance <id>" where the verdict located nothing else — so a
// verdict and a halting diagnostic name an instance in one shape. With no
// instance that composer returns the coordinates exactly as composed here, so a
// verdict naming none renders byte-identically.
func policyVerdictLocation(loc *abi.Location) string {
	if loc == nil {
		return ""
	}
	var position string
	if s := loc.Span; s != nil {
		position = fmt.Sprintf("%d:%d-%d:%d", s.StartLine, s.StartColumn, s.EndLine, s.EndColumn)
	} else {
		var parts []string
		if loc.URI != "" {
			parts = append(parts, loc.URI)
		}
		if loc.KeyPath != "" {
			parts = append(parts, loc.KeyPath)
		}
		if loc.Line != 0 {
			parts = append(parts, "line "+strconv.Itoa(loc.Line))
		}
		if loc.Kind != "" {
			parts = append(parts, loc.Kind)
		}
		position = strings.Join(parts, " ")
	}
	return cerrors.SourceLocation{File: position, Instance: loc.Instance}.String()
}

// mutatorCompilationContext builds the release-level context the mutator reads
// when deciding which rules apply. Both fields — the release name and the
// environment — come from the Release metadata.
func mutatorCompilationContext(rel *types.Release) topology.CompilationContext {
	if rel == nil {
		return topology.CompilationContext{}
	}
	return topology.CompilationContext{
		ReleaseName: rel.Metadata.Name,
		Environment: rel.Metadata.Environment,
	}
}

// pluginRefName derives a short diagnostic label from a plugin URI: its final
// path segment, read after any digest (`@sha256:<hex>`) and any version tag
// (`:1.0.0`, `:^1.0.0`) are removed, so `hub.aggrega.ai/governance/rego:0.8.5`
// reads `rego` rather than its version. The tag is split by the OCI-safe rule,
// which looks for the colon only after the last slash, so a registry host's
// port is never mistaken for one. A URI whose final segment is empty is
// returned whole. It feeds the loader's program-name label and the policy
// diagnostic; it is a display label, not a resolution key.
func pluginRefName(uri string) string {
	ref := ociref.VersionlessBase(withoutDigest(uri))
	i := strings.LastIndex(ref, "/")
	if i < 0 && ref != "" {
		return ref
	}
	if i >= 0 && i < len(ref)-1 {
		return ref[i+1:]
	}
	return uri
}

// ociDigestSuffix matches a trailing OCI digest — an `@`, an algorithm, a colon
// and the encoded hash — in the grammar an OCI reference gives it. Matching the
// whole grammar rather than cutting at any `@` keeps a local path whose file
// name carries an `@` (`./plugins/policy@v2.wasm`) intact.
var ociDigestSuffix = regexp.MustCompile(`@[a-z0-9]+(?:[+._-][a-z0-9]+)*:[a-zA-Z0-9=_-]+$`)

// withoutDigest returns uri with a trailing OCI digest removed, or uri unchanged
// when it ends in none. A digest follows any version tag in a reference, so it
// comes off first: left in place, its own colon would be read as the tag's.
func withoutDigest(uri string) string {
	if loc := ociDigestSuffix.FindStringIndex(uri); loc != nil {
		return uri[:loc[0]]
	}
	return uri
}
