// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
	"go.yaml.in/yaml/v3"
)

// ResolveConfig configures the resolution pipeline. All three paths are
// required; relative paths resolve against the working directory of the
// caller. The typical caller (cmd/aggrega/build.go) discovers AggregatePath
// and ManifestPath from a pre-loaded Release.
type ResolveConfig struct {
	AggregatePath string // path to Aggregate YAML file
	ReleasePath   string // path to Release YAML file
	ManifestPath  string // path to Manifest YAML file
}

// ResolveInputs configures the resolution pipeline against caller-
// supplied in-memory inputs. Use this entry point (through ResolveAndUse) when
// the Release and Manifest have already been parsed and the raw Aggregate YAML
// is held as a byte slice — the long-running daemon (which holds parse caches)
// and the internal/compiler/pipeline package take this shape. Callers holding
// file paths load the bytes themselves and construct ResolveInputs.
//
// AggregatePath and ReleasePath identify the source locations of the Aggregate
// and Release for error provenance and downstream source-location strings (the
// annotation-expansion pass records them in AnnotationProvenance / the
// `[annotation: <key> from <file>:<path>]` brackets). Both are labels only —
// the resolve pipeline performs no filesystem operations against either.
//
// ReleaseFile and WorkspaceRoot are for the one file the resolve reads itself:
// the parameters a Release imports. ReleaseFile is the Release's file as this
// process opens it — a different value from the ReleasePath label, which may be
// rendered relative to the workspace — and the import is resolved beside it, as
// [LoadParametersImport] resolves every import; WorkspaceRoot is the workspace
// the Release is read in, which with the Release's own directory decides the root
// the import is held to — the workspace, or that directory where the Release was
// named from outside the workspace. A Release assembled in memory has no file: an
// empty ReleaseFile resolves a relative import as the process opens any relative
// path and holds it to the workspace, and an empty WorkspaceRoot holds it to
// nothing.
type ResolveInputs struct {
	Release           *types.Release
	Manifest          *types.Manifest
	AggregateRawBytes []byte
	AggregatePath     string // source-location label only; no I/O
	ReleasePath       string // source-location label only; no I/O
	ReleaseFile       string // the Release's file as this process opens it; its parameters import is read beside it
	WorkspaceRoot     string // the workspace the Release is read in; it decides the root its parameters import is held to

	// PlaceRoutedComponents, when set, is handed the Aggregate once it is parsed
	// and the Release before the boundary contexts are wired from it. It is how a
	// build names, under a routing entry, the components of the routed sub-module
	// the entry does not name itself: those exist only in the module's own
	// document, which the resolve does not load — the caller that holds the
	// composition's loader does. Whatever it writes into the Release is then read
	// by every consumer of the boundary tree exactly as an authored entry is. Nil
	// places nothing.
	PlaceRoutedComponents func(aggregate types.NormalizedAggregate, release *types.Release)
}

// ResolveResult carries the artifacts produced by resolution. The result is
// passed by pointer through topology, IR, and renderer; mutations after
// Resolve returns are not expected.
//
// Parameters carries the merged parameter map, live for the whole resolve
// scope so that orchestrator-time path-template evaluation can consume
// `.parameters.<key>` references in Release.spec.boundaries[].directory and
// subDirectory templates. The map's reachability is bounded by that scope and
// the bound is structural: ResolveAndUse is the only exported producer of a
// ResolveResult, so no caller in any package can hold the map after
// ResolveAndUse returns. Value-template surfaces (Recipe valuesMapping, FR
// valuesMapping) do NOT receive `.parameters` — that pillar is reserved for
// path templates per the documented carve-out.
type ResolveResult struct {
	Aggregate     *types.Aggregate
	Release       *types.Release
	Manifest      *types.Manifest
	BoundaryInfra map[string]*BoundaryInfra // per-component boundary context

	// RoutedAggregateInfra carries the boundary context conferred by each
	// sub-module a boundary routes in, keyed by that module's dotted prefix. It is
	// the placement for components no name in the Release reaches. A build that
	// supplies [ResolveInputs.PlaceRoutedComponents] names a routed module's
	// components under its routing entry before this result is produced, so they
	// carry BoundaryInfra entries of their own; where nothing named them — a
	// resolve with no module loader — flattening resolves each such node against
	// this map and fills its BoundaryInfra entry, so every consumer of the
	// per-component map sees a routed component with no further work.
	RoutedAggregateInfra map[string]*BoundaryInfra

	// BoundaryAnnotations carries the renderer-facing Scalar
	// projection of the post-cascade annotation set per boundary
	// path. Only scalar annotation values surface here; structured
	// annotation values are excluded by construction (they
	// participate in the cascade but flow through Feature expansion
	// rather than template substitution). The effective set excludes
	// per-component overrides — those land in BoundaryInfra.Annotations
	// per-component. Consumers needing structured information — the
	// annotation-expansion phase, future per-subkey-routing surfaces —
	// read fresh from rr.Release.Spec.Boundaries.<...>.Annotations
	// rather than from this field.
	BoundaryAnnotations map[string]types.OrderedMap[string]

	Parameters    map[string]any // merged parameter map (live for the whole resolve scope; unreachable to callers once ResolveAndUse returns)
	AggregatePath string         // Aggregate file path; carried so downstream phases (annotation expansion, inspect) can construct source-location strings for Aggregate-authored annotations without re-discovering it
	ReleasePath   string         // Release file path; carried so downstream phases (annotation expansion, inspect) can construct source-location strings without re-discovering it

	// AggregateInterpolatedBytes is the Aggregate's text after parameter
	// interpolation — the final authored shape, the bytes whose envelope was
	// validated and which produced the resolved Aggregate. Carried so a
	// downstream consumer can read the document the resolve actually parsed
	// rather than re-running interpolation to reconstruct it.
	//
	// This is a DIFFERENT document from the raw pre-interpolation text the
	// caller supplied, and the two are not interchangeable. Interpolation
	// consumes every parameter reference expression, so a reader that needs to
	// see which parameters the Aggregate's own text referenced must read the raw
	// bytes; a reader that needs the shape the compiler resolved must read these.
	// The unread-parameter advisory depends on that distinction and reads the raw
	// text deliberately.
	AggregateInterpolatedBytes []byte

	// AnnotationProvenance records, for every synthetic Feature
	// attachment produced by ExpandAnnotations, the annotation key
	// that triggered the expansion and the source location where
	// the annotation was authored. The IR builder consults this
	// side-table during Tier 5 (Release per-component Features)
	// processing to populate the IRFeatureEntry's Origin /
	// AnnotationKey / AnnotationSource fields. Explicit Feature
	// attachments do not appear in the map; their absence is the
	// "explicit" signal at the IR builder layer.
	//
	// Keyed via AnnotationProvenanceKey(boundaryPath,
	// componentName, featureName). The map is always non-nil after
	// Resolve returns; consumers can range or Get without nil
	// checks.
	AnnotationProvenance map[string]AnnotationProvenance

	// LintAdvisories carries the exit-code-neutral advisory findings the
	// advisory checks produced alongside the halting guards — findings
	// whose subject is legal authoring that is probably not what the author
	// meant. They share the ResolverError shape (entity, field locator,
	// message) so one position-recovery path serves both classes, but they
	// never contribute to a verdict: a consumer renders them and proceeds.
	//
	// Two producers fill it, and each APPENDS rather than assigns, so neither
	// can drop the other's findings: a check reading only the resolved
	// Aggregate runs while the resolve itself holds the inputs it needs and
	// arrives here already populated, and a check needing the catalog view is
	// run by the caller that holds that view and extends the slice. A
	// catalog-less path therefore still carries the first producer's findings.
	LintAdvisories []*ResolverError
}

// ResolveAndUse is the single exported producer of a ResolveResult. It runs
// resolution against caller-supplied in-memory inputs and invokes use with the
// resolved artifacts. The resolved view — and with it the merged parameter map —
// is reachable ONLY inside use's scope: a caller cannot obtain a ResolveResult
// any other way, because the value-returning producer is unexported and the
// result never escapes the callback. That bound is structural, a property of
// the API's shape rather than of anything the producer does on the way out.
//
// use is invoked only when resolution succeeds; a resolve error short-circuits
// and returns without invoking it.
//
// Higher layers compose through this entry rather than the unexported producer:
// the compiler pipeline's own resolve and graph-construction entries call
// ResolveAndUse and thread their own continuations, so the whole pipeline —
// including render — runs inside the scope while the parameter map is live.
//
// ctx carries cooperative cancellation: a cancelled context aborts at the
// resolve-phase boundary before any resolve work begins. Cancellation only
// aborts — it never alters a successful resolve's output. Callers that do not
// participate in cancellation pass context.Background().
func ResolveAndUse(ctx context.Context, in ResolveInputs, use func(*ResolveResult) error) error {
	result, err := resolveFromInputs(ctx, in)
	if err != nil {
		return err
	}
	return use(result)
}

// resolveFromInputs executes the resolution pipeline against caller-supplied
// in-memory inputs. It is unexported by design: the only way to obtain a
// ResolveResult is through ResolveAndUse, which scopes the result to a
// callback. Keeping the value-returning producer private is what bounds the
// resolved view's reachability by construction rather than by convention — no
// caller, in any package, can hold a result past the scope that produced it.
//
// ResolveResult.AggregatePath and .ReleasePath are forwarded verbatim from the
// input labels (they drive annotation source-location strings); the resolve
// pipeline never touches the filesystem through them.
func resolveFromInputs(ctx context.Context, in ResolveInputs) (*ResolveResult, error) {
	// Resolve-phase boundary: a cancelled context (e.g. the daemon's shutdown
	// drain) aborts before the resolve work begins. Cancellation only aborts —
	// it never alters a successful resolve's output, so determinism is preserved.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	release := in.Release
	manifest := in.Manifest

	// Loud guardrail (Invariant 4): a Release born through the normalization core
	// never carries top-level components alongside a `default` boundary —
	// NormalizeRelease folds the root into the default and clears it, and the
	// authored-both shape is envelope-rejected. Reaching resolve in that state is
	// a normalization bypass (a hand-built literal, or a load path that skipped
	// the parse core). Assert here, at the earliest point every boundary consumer
	// (WireBoundaryInfra below, the release guards, the renderer) sits behind, so
	// none of them silently misses a components-only Release's components. An
	// internal-invariant breach, not an authoring error. Inputs carrying no
	// Release at all break the same contract more plainly: every resolve reads
	// the Release, so the entry halts on its absence before anything below reads
	// through it.
	if release == nil {
		return nil, fmt.Errorf("%w: no Release reached the resolve entry; a resolve reads one Release, loaded through the normalization core", ErrUnnormalizedRelease())
	}
	if _, hasDefault := release.Spec.Boundaries.Get("default"); hasDefault && release.Spec.Components.Len() > 0 {
		return nil, fmt.Errorf("%w: construct releases through the normalization core (types.NormalizeRelease via the load path), not a hand-built literal", ErrUnnormalizedRelease())
	}

	// Load parameters' $import: target if present (mode 2), beside the Release
	// that names it, by the one anchor every import — a chain link's included — is
	// resolved by, and held to the root the Release's own directory picks: a
	// Release here heads no chain, since a composed chain carries its imports
	// inline. Inline content (mode 1) flows through MergeParameters directly.
	var externalParams map[string]any
	if release.Spec.Parameters.Import != "" {
		anchor := ""
		if in.ReleaseFile != "" {
			anchor = filepath.Dir(in.ReleaseFile)
		}
		var err error
		externalParams, err = LoadParametersImport(in.WorkspaceRoot, anchor, in.ReleaseFile, release.Spec.Parameters.Import)
		if err != nil {
			return nil, err
		}
	}

	// Merge parameters
	params := MergeParameters(release.Spec.Parameters, externalParams)

	// Parameter-contract validation: validate the merged parameter map against
	// the Aggregate's typed contract before interpolation. Shallow-parse the contract
	// from raw bytes; no I/O against in.AggregatePath.
	contract, err := LoadAggregateParameterContractFromBytes(in.AggregateRawBytes, in.AggregatePath)
	if err != nil {
		return nil, err
	}
	// One presentation of the authored document serves both readings of it below
	// — the rule that refuses text which is not a template, and the advisory over
	// the declared parameters. Two presentations of one document would be two
	// values answering for the same file, which is the confusion the accessors'
	// own document argument exists to refuse.
	var presented constraint.DocumentView = newAggregateDocumentView(
		in.AggregatePath, in.AggregateRawBytes, contract)
	// Apply contract-declared defaults to slots the Release omitted, so
	// the contract validator and downstream template interpolation see
	// the resolved values. Three-case semantic for nested-object
	// parameters: omitted parent synthesizes children; explicit empty
	// parent suppresses children's defaults; partial parent merges.
	params = ApplyParameterDefaults(contract, params)
	if verrs := ValidateParametersAgainstContract(contract, params, in.AggregatePath); len(verrs) > 0 {
		return nil, aggregateParameterViolations(verrs)
	}

	// The authored text has to be a template before it can be rendered as one.
	// The rule is declared rather than written out here: see
	// aggregateTextParsesAsATemplate, which names the fact it reads. It is asked
	// at this point because the interpolation below would otherwise meet the same
	// fault first, and the raise there carries no file — the document is
	// presented to the rule, so the finding names it.
	//
	// The document is named by its path rather than by the name its metadata
	// declares, which is the one place this package's entity reference departs
	// from that convention and does so because it has to: the document has not
	// been read yet, and it cannot be, since its text is not a template. The path
	// is also what the reader opens.
	if refusals := FindingsFromObjections(
		constraint.RunOnDocument(in.AggregatePath, presented, aggregateTextParsesAsATemplate),
		cerrors.EntityLabel("Aggregate", in.AggregatePath),
	); len(refusals) > 0 {
		// The rule is invoked once per document and objects about the document as
		// a whole, so the first refusal is the only one there can be.
		return nil, refusals[0]
	}

	// Interpolate the raw Aggregate bytes with the merged parameter map.
	interpolated, err := InterpolateParameters(in.AggregateRawBytes, params)
	if err != nil {
		return nil, err
	}

	// Validate the interpolated document's envelope before typed
	// unmarshal — post-interpolation is the final authored shape.
	if _, eerr := envelope.ValidateBytes(envelope.KindAggregate, interpolated, in.AggregatePath); errors.Is(eerr, envelope.ErrEntityEnvelope()) {
		// No Message: the envelope failure is already a composed diagnostic for
		// this same condition. See LoadAggregateFromBytes.
		return nil, &ResolverError{Entity: "Aggregate", Field: in.AggregatePath, Err: eerr}
	}

	// Unmarshal interpolated Aggregate
	var agg types.Aggregate
	if err := yaml.Unmarshal(interpolated, &agg); err != nil {
		return nil, &ResolverError{
			Entity:  "Aggregate",
			Field:   in.AggregatePath,
			Message: fmt.Sprintf("failed to unmarshal interpolated YAML: %v", err),
			Err:     ErrYAMLLoad(),
		}
	}

	// Normalize the re-parsed (post-interpolation) Aggregate — the same step the
	// parse cores apply — and store the normalized value so flatten/IR see the
	// synthesized `default` subsystem. Normalize is non-mutating; the local agg
	// stays raw and is replaced by the normalized result.
	na := types.Normalize(&agg)
	agg = *na.Aggregate()

	// Advisory reading of the declared parameters against the references the
	// Aggregate's own text makes. It runs here rather than beside the rule above,
	// which reads the same presentation, because the finding names the document by
	// the name its metadata declares and the document is parsed only by now. Both
	// halves the presentation itself needs — the contract shallow-loaded above,
	// and the raw text still carrying its reference expressions, which
	// interpolation consumed on the way to the parsed aggregate — were in hand
	// before the interpolation ran, which is why one presentation serves both.
	//
	// The declared names are read back off the presentation rather than from the
	// contract value beside it: they are one of the facts the presentation states,
	// so reading them anywhere else would be answering from a second source that
	// happens to agree.
	advisories := FindingsFromObjections(
		constraint.RunOnDocumentParameters(
			in.AggregatePath,
			presented.DeclaredParameterKeys(in.AggregatePath),
			presented,
			declaredParameterRead,
		),
		cerrors.EntityLabel("Aggregate", agg.Metadata.Name),
	)

	// The components a routing entry routes in without naming them are named under
	// it first, so the wiring below — and every walk of the boundary tree after
	// it — reads them as the entries an author could have written.
	if in.PlaceRoutedComponents != nil {
		in.PlaceRoutedComponents(na, release)
	}

	// Wire boundary infra (per-component) plus the per-boundary annotations cascade
	// and the per-routed-module placements. release is already normalized at load;
	// NormalizeRelease here is the idempotent wrap producing the NormalizedRelease
	// the walker requires.
	boundaryInfra, boundaryAnnotations, routedAggregateInfra := WireBoundaryContexts(types.NormalizeRelease(release))

	// Parameter map flows through to the renderer via ResolveResult.Parameters.
	// ResolveAndUse (the sole exported producer that wraps this function)
	// scopes the result to a callback, so every resolve path inherits the same
	// reachability bound and no caller can hold the map past that scope.
	return &ResolveResult{
		Aggregate:                  &agg,
		Release:                    release,
		Manifest:                   manifest,
		BoundaryInfra:              boundaryInfra,
		RoutedAggregateInfra:       routedAggregateInfra,
		BoundaryAnnotations:        boundaryAnnotations,
		Parameters:                 params,
		AggregatePath:              in.AggregatePath,
		ReleasePath:                in.ReleasePath,
		AggregateInterpolatedBytes: interpolated,
		AnnotationProvenance:       map[string]AnnotationProvenance{},
		LintAdvisories:             advisories,
	}, nil
}
