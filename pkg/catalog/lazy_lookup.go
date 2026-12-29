// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package catalog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/compactform"
	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
	"github.com/aggrega-ai/aggrega-cli/pkg/pathscope"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/readscope"
	"github.com/aggrega-ai/aggrega-cli/pkg/recipepin"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
	"github.com/aggrega-ai/aggrega-cli/pkg/writescope"
)

// NewLazyLookup returns a *LazyLookup whose AsCatalogLookup method
// produces a resolver.CatalogLookup. The returned *LazyLookup carries
// a Prime method that primes the hot caches from an already-loaded
// *Catalog, eliminating the redundant first-Tier-1 walk on sessions
// where the eager catalog has already been built for other purposes
// (e.g., for Recipe + FeatureRecipe + SubAggregateLoader).
//
// The lazy lookup resolves Component and Feature URIs through the
// Tier-1 → Tier-2 → Tier-3
// cascade. Tier-1 walks the configured catalog directories once per
// session (header-only YAML parse) and builds an in-memory index
// keyed by metadata.name and metadata.version; a reference selects among
// the versions it holds by the one version rule, without another walk.
// Tier-2 reads cached entity bytes from the workspace cache
// directory. Tier-3 pulls from the registry via the supplied
// OCIPuller and populates the cache for subsequent lookups.
//
// Extends chains are resolved recursively on demand. When a Component
// (or Feature) has a non-empty spec.extends, the lookup invokes
// validator.ResolveComponentExtends (or ResolveFeatureExtends) with
// itself as the closure, walking the chain through the same cascade.
// Cycle detection comes free via validator.ResolveExtendsChain's
// visited-set guard, which is the walk both of those collect through.
//
// The lookup is layout-agnostic: entities are indexed by their authored
// metadata.name and metadata.version regardless of where the YAML lives
// under catalogDirs. Workspaces using flat layouts, generated catalog
// trees, or any other organisation work identically to the
// canonical kind-directory layout.
//
// The returned lookup is safe to reuse across many resolver +
// pipeline invocations within a session. The in-memory caches grow
// unbounded; the negative cache short-circuits repeated lookups of
// known-missing URIs.
//
// For the eager / one-shot build flow, callers should continue to
// use catalog.Load + (*Catalog).CatalogLookup, which loads every
// entity upfront. The lazy primitive is for long-running consumers
// where most catalog entities are never referenced.
//
// named is the part of catalogDirs somebody named, exactly as
// [workspaceconfig.ResolvedWorkspace.NamedCatalogDirs] returns it for the same
// stack. It decides whether the workspace's conventional catalog directory is read
// as a directory somebody named — followed where it leads, like any other — or as
// the workspace's own tree, where a link leading out of the workspace is not read.
// A caller passing none has the conventional directory read as the workspace's own.
func NewLazyLookup(workspaceRoot, cacheDir string, catalogDirs []string, puller OCIPuller, named ...string) *LazyLookup {
	return &LazyLookup{
		workspaceRoot:           workspaceRoot,
		cacheDir:                cacheDir,
		catalogDirs:             catalogDirs,
		puller:                  puller,
		namedDirs:               named,
		components:              map[string]types.Component{},
		features:                map[string]types.Feature{},
		componentsResolving:     map[string]types.Component{},
		featuresResolving:       map[string]types.Feature{},
		schemaLibraryVersions:   map[string]types.SchemaLibrary{},
		componentMisses:         map[string]struct{}{},
		featureMisses:           map[string]struct{}{},
		componentIndex:          map[string]indexedDocument{},
		featureIndex:            map[string]indexedDocument{},
		recipes:                 map[string]types.Recipe{},
		featureRecipes:          map[string]types.FeatureRecipe{},
		aggregates:              map[string]types.Aggregate{},
		mappingLibraryVersions:  map[string]types.MappingLibrary{},
		workloadLibraryVersions: map[string]types.WorkloadLibrary{},
		artifactLibraryVersions: map[string]types.ArtifactLibrary{},
		plugins:                 map[string]types.Plugin{},
		recipeSkips:             map[string]error{},
		pinnedDocuments:         map[string][]byte{},
		announced:               map[string]struct{}{},
		schemaAdvisorySeen:      map[string]struct{}{},
		entityBytes:             map[string][]byte{},
		origins:                 map[string]entityOrigin{},
		shellClaims:             map[string]int{},
		recordedPins:            recipepin.Lookup{},
	}
}

// WriteNoticesTo directs the notice lines this view writes for a reader at a
// terminal — a catalog file it did not place, an extends chain that would not
// resolve — to w. A view nobody directs writes them nowhere, so a surface that
// shows them states where; a request-scoped view forked by ForRequest writes
// where the view it was forked from does.
func (l *LazyLookup) WriteNoticesTo(w io.Writer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.notices = w
}

// noticeWriter is where a notice is written: the surface's writer, or nowhere.
func (l *LazyLookup) noticeWriter() io.Writer {
	if l.notices == nil {
		return io.Discard
	}
	return l.notices
}

// What a probe may not do, each in one place.
//
// A probe (probing) reads what the view holds and writes nothing a later read would
// observe. Three things the view's reads write would otherwise be left behind by a
// probe — a notice line, a refusal record, the retained bytes of an entity — and
// each goes through the one helper below that writes it, which is where a probe is
// turned away; so a read added to the view later meets the rule by writing the way
// every read already writes. Laying a cache slot's artifact out on disk goes through
// one helper too (layOutRegistryDocument).
//
// A build that runs once per index — an index, the recipe shell, the schema library
// set — is the exception, and outsideProbe carries it: what such a build makes does
// not depend on the walk, and the build marks itself done before it runs, so a build
// a probe reached is never left half-made. A probe that reaches one runs it as it
// would run outside a probe, holding back only the notices it meets until the
// build's next call outside a probe. The recipe shell and the schema library set
// are built before any walk and rebuilt only when the pins change (SetPins), so no
// probe reaches either today; their guards are there for a read that would.

// writeNotice writes line to the surface's notice writer; it is the one place a
// notice line is written. Inside a build a probe reached (outsideProbe) the line is
// held for that build's next call; while probing otherwise it is not written,
// because the read that met it runs again outside the probe and writes it then.
func (l *LazyLookup) writeNotice(line string) {
	switch {
	case l.holdingFor != "":
		if l.heldNotices == nil {
			l.heldNotices = map[string][]string{}
		}
		l.heldNotices[l.holdingFor] = append(l.heldNotices[l.holdingFor], line)
	case l.dropsNotices():
		// Left unwritten; the read that met it writes it outside the probe.
	default:
		fmt.Fprint(l.noticeWriter(), line)
	}
}

// dropsNotices reports whether a notice met now is left unwritten (writeNotice).
func (l *LazyLookup) dropsNotices() bool {
	return l.probing && l.holdingFor == ""
}

// recordRefusal records reason as why the catalog file at path was refused — the
// record the surfaces reporting a miss read (SkippedEntities). While probing it
// records nothing: the read that resolves the reference records it.
func (l *LazyLookup) recordRefusal(path string, reason error) {
	if l.probing {
		return
	}
	l.recipeSkips[path] = reason
}

// retainEntityBytes keeps data as the bytes of the entity under key, the bytes its
// digest is taken over. While probing it keeps nothing: the read that resolves the
// entity keeps them.
func (l *LazyLookup) retainEntityBytes(key string, data []byte) {
	if l.probing {
		return
	}
	l.entityBytes[key] = data
}

// outsideProbe begins a build of the view that runs once, named kind, and returns
// the function that ends it; such a build opens with `defer l.outsideProbe(kind)()`.
// Outside a probe it changes nothing. While probing, the build runs as it would
// outside one, writing what it writes, except that the notices it meets are held
// (writeNotice) for releaseHeldNotices(kind) to write at the build's next call
// outside a probe — the call that would have run it, and printed them, had no probe
// come first.
func (l *LazyLookup) outsideProbe(kind string) (end func()) {
	if !l.probing {
		return func() {}
	}
	l.probing, l.holdingFor = false, kind
	return func() { l.probing, l.holdingFor = true, "" }
}

// releaseHeldNotices writes, outside a probe, the notices a build of kind held while
// a probe ran it (outsideProbe). Every build that runs once calls it on entry, before
// it asks whether it has already run. It writes them through writeNotice, so a
// build reached from inside another a probe is running holds them for that one.
func (l *LazyLookup) releaseHeldNotices(kind string) {
	if l.probing || len(l.heldNotices[kind]) == 0 {
		return
	}
	held := l.heldNotices[kind]
	delete(l.heldNotices, kind)
	for _, line := range held {
		l.writeNotice(line)
	}
}

// SchemaAdvisories returns the advisories this view raised over the schema
// content of the Components and Features it has resolved, in the order it first
// resolved them: one entry per x-aggrega-* extension keyword an entity authors
// inline, naming the entity, the keyword, where it sits and the declarative table
// recommended in its place.
//
// Each is raised once per entity, however many times the entity is read, because
// it is asked where the view resolves an entity rather than where a document is
// parsed — a run reads one entity through an index walk, a digest and a
// resolution, and an advisory raised per reading repeats with each. The entity
// named is the one whose document authors the keyword: the check reads the
// document as resolved, before its extends chain is merged in, so a child is not
// named for what its parent wrote.
//
// The entries carry the warn severity, no class code and no location — the
// entity is a catalog document rather than one the run's reader is editing — and
// the entity's name in their message. The returned slice is a copy.
func (l *LazyLookup) SchemaAdvisories() []renderer.Diagnostic {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.schemaAdvisories) == 0 {
		return nil
	}
	out := make([]renderer.Diagnostic, len(l.schemaAdvisories))
	copy(out, l.schemaAdvisories)
	return out
}

// noteSchemaAdvisories asks the x-aggrega-* discouragement of one resolved
// entity's schema content and holds each finding not already held.
func (l *LazyLookup) noteSchemaAdvisories(entity string, schema *yaml.Node) {
	for _, d := range SchemaAdvisoriesOf(entity, schema) {
		if _, held := l.schemaAdvisorySeen[d.Message]; held {
			continue
		}
		l.schemaAdvisorySeen[d.Message] = struct{}{}
		l.schemaAdvisories = append(l.schemaAdvisories, d)
	}
}

// SchemaAdvisoriesOf returns the advisories the x-aggrega-* discouragement
// raises over one Component's or Feature's schema content, as the structured
// entries every advisory display and every advisory channel reads: warn
// severity, no class code, no location and no source reference; the message
// names the entity. It is the one composition of those entries, so a surface checking
// a single entity file and a run reading a resolved catalog report the finding
// in one shape. It writes nothing.
func SchemaAdvisoriesOf(entity string, schema *yaml.Node) []renderer.Diagnostic {
	findings := validator.DiscourageDirectXAggregaInSchema(entity, schema)
	if len(findings) == 0 {
		return nil
	}
	out := make([]renderer.Diagnostic, 0, len(findings))
	for _, f := range findings {
		out = append(out, renderer.Diagnostic{
			Severity: abi.SeverityWarn,
			Message:  f.Message(),
		})
	}
	return out
}

// noteExtendsFailure writes the one-line notice for an entity whose extends
// chain would not resolve, through the one formatter every advisory display
// reads.
//
// It is written to the surface's notice writer and recorded nowhere else,
// deliberately. A broken parent already reaches a reader who reads no terminal
// twice over: a validation reports it on the document as a halting fault, and a
// build's answer carries it as a notice of its own class. A third, warning-tier
// copy beside those would read as a second fault for the one parent, so this
// line is a terminal reader's alone.
func (l *LazyLookup) noteExtendsFailure(err error) {
	// The failure names its own entity, kind included, so the line adds no
	// prefix of its own — one identity per diagnostic, and the same line shape
	// the whole-catalog resolution pass prints.
	l.writeNotice(fmt.Sprintf("  extends: %s\n", renderer.RenderDiagnosticText(renderer.Diagnostic{
		Severity: abi.SeverityWarn,
		Message:  err.Error(),
	})))
}

// ForRequest returns a request-scoped *LazyLookup carrying its OWN pin set and
// its OWN pin-DEPENDENT caches, seeded with pins, so a concurrent request
// resolving with different pins never perturbs this one. Pins and every cache
// whose contents depend on them (the hot Component/Feature caches, the
// enumerated Recipe/FeatureRecipe/Aggregate/Plugin/MappingLibrary/
// SchemaLibrary shell, the effective-schema and narrowing accumulators, the
// recipe-catalog shell, the retained entity bytes) are private to the returned
// view. The pin-INDEPENDENT, session-stable state — workspaceRoot, cacheDir,
// catalogDirs, puller — is carried over, and the already-built Tier-1
// filesystem indexes (a pure function of catalog-dir contents) are SNAPSHOTTED
// under the parent's lock into the view, so the view never aliases a map the
// parent's Reset or a concurrent index build could rewrite under it. The view
// owns its own mutex; being single-request scoped, it sees no cross-request
// contention.
//
// The session catalog the view forks from is unchanged — ForRequest installs no
// pins on it. A request resolves entirely against its view; the session catalog
// holds only the shared session-stable state and is reset on workspace
// invalidation. This is what removes shared mutable pin state: two requests
// hold two views, so one request's pins can never interleave into another's
// multi-step resolution.
func (l *LazyLookup) ForRequest(pins Pins) *LazyLookup {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Build the Tier-1 indexes once on the session catalog (idempotent), then
	// snapshot them into the view. Copying decouples the view from the parent's
	// map identity: a later Reset on the parent swaps in fresh maps and a
	// concurrent parent index build writes its own maps — neither touches the
	// view's snapshot.
	l.buildComponentIndex()
	l.buildFeatureIndex()
	componentIndex := make(map[string]indexedDocument, len(l.componentIndex))
	for k, v := range l.componentIndex {
		componentIndex[k] = v
	}
	featureIndex := make(map[string]indexedDocument, len(l.featureIndex))
	for k, v := range l.featureIndex {
		featureIndex[k] = v
	}
	view := NewLazyLookup(l.workspaceRoot, l.cacheDir, l.catalogDirs, l.puller, l.namedDirs...)
	view.componentIndex = componentIndex
	view.componentIndexBuilt = true
	view.featureIndex = featureIndex
	view.featureIndexBuilt = true
	view.notices = l.notices
	view.SetPins(pins)
	return view
}

// AsCatalogLookup returns the resolver.CatalogLookup view of the lazy
// lookup. Both Component and Feature fields close over the underlying
// *LazyLookup, so the same hot caches + negative caches + indexes
// serve every consumer.
//
// Its Component and Feature fields read under a background context, which is
// what a caller holding no context of its own can hand on. A caller that holds
// one takes AsCatalogLookupContext instead, so a lookup reaching the registry
// tier ends when that caller withdraws.
func (l *LazyLookup) AsCatalogLookup() resolver.CatalogLookup {
	return l.AsCatalogLookupContext(context.Background())
}

// AsCatalogLookupContext is AsCatalogLookup with its Component and Feature fields
// bound to ctx. The lookup's function fields carry no context of their own, so
// the context is fixed here, when the view is taken: every Component or Feature
// it answers through the registry tier is fetched under ctx, and a caller that
// withdraws ends that fetch rather than waiting for an answer nobody will read.
func (l *LazyLookup) AsCatalogLookupContext(ctx context.Context) resolver.CatalogLookup {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.buildSchemaLibraries()
	return l.catalogLookupLocked(ctx, l.defaultSchemaLibraries())
}

// AsCatalogLookupWithSchemas is AsCatalogLookupContext with its SchemaLibraries
// field holding schemas, the set the caller chose (the closure's own versions
// from ClosureLibraries, the version a bare reference selects from
// DefaultLibraries, or the second overlaid by the first), rather than always the
// version a bare reference to each name selects.
func (l *LazyLookup) AsCatalogLookupWithSchemas(ctx context.Context, schemas map[string]types.SchemaLibrary) resolver.CatalogLookup {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.catalogLookupLocked(ctx, schemas)
}

// catalogLookupLocked builds the lookup for a caller holding the lock, with
// schemas as its SchemaLibrary set.
func (l *LazyLookup) catalogLookupLocked(ctx context.Context, schemaLibraries map[string]types.SchemaLibrary) resolver.CatalogLookup {
	return resolver.CatalogLookup{
		Component: func(uri string) (types.Component, bool) {
			return l.ComponentContext(ctx, uri)
		},
		Feature: func(uri string) (types.Feature, bool) {
			return l.FeatureContext(ctx, uri)
		},
		SchemaLibraries: schemaLibraries,
		// EffectiveSchema serves the composed (parent+child) schema for an
		// extends-ing FEATURE, keyed by metadata.name — populated by
		// ResolveClosureExtends. Returns (_, false) for a non-extends Feature, a
		// Component of any kind, or a not-yet-resolved type, so consumers fall
		// back to the authored schema. Components are absent by construction:
		// extending copies the base's pillar block down verbatim, so a Component's
		// authored schema already is its inherited one.
		EffectiveSchema: l.effectiveSchema,
		// Plugin serves the Plugin entity by URI over the lazily-walked
		// set, so the build-load pipeline socket fronts the artifact cascade with
		// the entity → artifact-reference two-step from the lazy backing too.
		Plugin: l.PluginByURI,
		// PluginFromCache resolves a Plugin entity from the pull-populated cache by
		// URI with no lockfile pin — the cache-not-pin read a verdict socket
		// (policy / linter) falls back to when the pinned / Tier-1 path does not
		// surface the gate plugin.
		PluginFromCache: l.PluginFromCacheByURI,
		// ProviderPlugin resolves a provider name to the provider-rendering Plugin
		// serving it (via targets) over the lazily-walked set, so
		// render dispatch resolves the same provider→Plugin binding from the lazy
		// backing as the eager one.
		ProviderPlugin: l.ProviderPluginByName,
		// ProviderBindingFault judges each workspace provider binding over the
		// same lazily-walked set, so a binding no Recipe consults is judged by the
		// resolution a Recipe's capability goes through.
		ProviderBindingFault: l.ProviderBindingFault,
		// ParserPlugin resolves a source format to the parser Plugin that
		// advertises parse:<format> over the lazily-walked set, so a socket that
		// must parse a foreign artifact (render-policy handing a policy plugin a
		// non-native artifact's tree) resolves the same format→parser binding from
		// the lazy backing as the eager one.
		ParserPlugin: l.ParserPluginForFormat,
		// PluginColocatedDirs maps each Tier-1-enumerated Plugin entity's artifact
		// reference to its catalog directory, so the build-load cascade's co-located
		// tier resolves a core guest from beside its catalog entity when the binary
		// embeds none. Only catalog-directory (Tier-1) entities carry a directory;
		// a registry-resolved (Tier-2) entity lives in a cache slot and never
		// appears here.
		PluginColocatedDirs: l.pluginColocatedDirs(),
		// The recipe lookups and the joint instance resolution over the
		// lazily-enumerated recipe set, so a rule asked at a stage of the
		// compilation reads the same complete enumeration the build's own
		// resolution reads. Each takes l.mu when it is called rather than now, so
		// handing the methods over from under the lock is not a re-entry.
		Recipe:               l.RecipeByURI,
		FeatureRecipe:        l.FeatureRecipeByURI,
		NodeRecipeResolution: l.NodeRecipeResolution,
		// The extends ancestry of a component type, over the same local copies the
		// mapping-consistency gate walks, so a rule asked at a stage of the
		// compilation judges a Recipe written against a base exactly as that gate
		// does. The recipe shell holds no Component index, so this view supplies
		// the resolver rather than the shell.
		ComponentAncestry: l.lockedComponentAncestry,
		// The local source a build compares with its recorded pins, read through the
		// declared set a publication packs and the pin step pins. It reads the
		// document at the path it is handed and holds no state of the lookup's, so
		// it needs no lock.
		LocalSourcePins: LocalSourcePinsAt,
	}
}

// NodeRecipeResolution joins the Manifest's mapping table and the
// lazily-enumerated recipe set into the answer about one component instance, so
// a rule asked over the composition reads the same complete enumeration the
// build's own resolution reads rather than a partially-walked one.
//
// A type naming no version has its pin candidates enumerated at the version this
// lookup's own Component resolution selects for it: the recipe shell holds no
// Component index, so the resolution is handed to it rather than read off it.
// That resolution remembers each reference it has answered, a miss included, so a
// type it has already resolved is answered from what it remembered. A
// compilation of a Release reads this answer through the lookup scoped to its
// instance versions (ScopeToInstanceVersions), which asks it so that the type's
// version is the one the instance compiles at.
func (l *LazyLookup) NodeRecipeResolution(
	manifest *types.Manifest,
	instanceName string,
	componentType string,
) resolver.NodeRecipeResolution {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().nodeRecipeResolution(manifest, instanceName, componentType, l.component, l.componentAncestry)
}

// PluginColocatedDirs is the co-located directory map AsCatalogLookup hands the
// build's plugin cascade, read on its own: a caller that needs only the directory
// each locally authored Plugin entity's .wasm sits in beside it — a pull asking
// the build's cascade whether such an entity's artifact can be read — reads the
// same map without assembling the rest of the lookup.
func (l *LazyLookup) PluginColocatedDirs() map[string]pluginpath.ColocatedDir {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.pluginColocatedDirs()
}

// pluginColocatedDirs maps each Tier-1-enumerated Plugin entity's bare-identity
// artifact reference to the catalog directory its plugin.yaml was authored in —
// the directory a co-located .wasm sits in beside the entity — and to the root a
// read there is held to: the one the catalog directory whose walk placed the
// identity picks ([workspaceconfig.CatalogDirRoot]), which is the root that walk
// read the entity's own document under — and to the version that entity is at.
// It mirrors the eager catalog's
// PluginColocatedDirs over the lazily-walked local set, reading each entity's
// authored document from the one record of where it came from and its catalog
// directory from the record of which directory claimed the identity; an entity
// read from a pinned cache slot has no authored directory and is skipped.
// The caller (AsCatalogLookup, PluginColocatedDirs) holds l.mu. Returns nil when no local Plugin
// entity was enumerated. On two versions of one identity, the entity whose index
// key sorts last wins, so the map is deterministic regardless of map order.
func (l *LazyLookup) pluginColocatedDirs() map[string]pluginpath.ColocatedDir {
	l.buildRecipeIndex()
	if len(l.plugins) == 0 {
		return nil
	}
	keys := make([]string, 0, len(l.plugins))
	for key := range l.plugins {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	dirs := make(map[string]pluginpath.ColocatedDir, len(l.plugins))
	for _, key := range keys {
		claim := entityBytesKey("Plugin", key)
		src, ok := l.origins[claim].authoredDocument()
		if !ok {
			continue
		}
		position, claimed := l.shellClaims[claim]
		if !claimed || position < 0 || position >= len(l.catalogDirs) {
			continue
		}
		p := l.plugins[key]
		dirs[p.ArtifactReference()] = pluginpath.ColocatedDir{
			Dir:     filepath.Dir(src),
			Root:    workspaceconfig.CatalogDirRoot(l.workspaceRoot, l.catalogDirs[position], l.namedDirs),
			Version: p.Metadata.Version,
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	return dirs
}

// effectiveSchema serves the composed (parent+child) schema for an
// extends-ing Feature, keyed by metadata.name — populated by
// ResolveClosureExtends. Returns (_, false) for a non-extends Feature, a
// Component of any kind, or a not-yet-resolved type, so consumers fall
// back to the authored schema.
// It is handed out through AsCatalogLookup and invoked by the pipeline
// outside any LazyLookup method, so it takes the lock itself to read
// the effectiveSchemas map race-free against a concurrent
// ResolveClosureExtends / Reset / SetPins.
func (l *LazyLookup) effectiveSchema(typeURI string) (compactform.Schema, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.effectiveSchemas == nil {
		return compactform.Schema{}, false
	}
	s, ok := l.effectiveSchemas[lookupNameFromURI(typeURI)]
	return s, ok
}

// Reset clears the hot caches, negative caches, and per-kind index
// state, returning the lookup to its post-construction shape.
// Subsequent Component / Feature calls re-walk the cascade.
//
// Reset is the session catalog's workspace-invalidation operation: when
// the workspace's filesystem state changed (a file was added, removed,
// or modified) the session-stable Tier-1 indexes and the cached
// resolutions built from them are stale, so Reset drops them and the
// next access re-walks. It rebuilds fresh maps rather than clearing in
// place, so a request view that snapshotted the indexes before the
// reset keeps its own copy unaffected.
//
// Reset does NOT touch the workspaceRoot / cacheDir / catalogDirs /
// namedDirs / puller configuration — those came from NewLazyLookup and
// stay stable across the session.
//
// Thread-safety: concurrency-safe via the lookup's internal mutex,
// like every exported method; callers need no external lock.
//
// Idempotent: calling Reset twice in a row leaves the state empty;
// the second call re-allocates the maps but observes no state to
// clear.
func (l *LazyLookup) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.components = map[string]types.Component{}
	l.features = map[string]types.Feature{}
	l.componentMisses = map[string]struct{}{}
	l.featureMisses = map[string]struct{}{}
	l.componentIndex = map[string]indexedDocument{}
	l.componentIndexBuilt = false
	l.featureIndex = map[string]indexedDocument{}
	l.featureIndexBuilt = false
	l.schemaLibraryVersions = map[string]types.SchemaLibrary{}
	l.schemaLibrariesBuilt = false
	l.effectiveSchemas = nil
	l.closureNarrowings = nil
	l.pins = nil
	l.recipes = map[string]types.Recipe{}
	l.featureRecipes = map[string]types.FeatureRecipe{}
	l.aggregates = map[string]types.Aggregate{}
	l.mappingLibraryVersions = map[string]types.MappingLibrary{}
	l.workloadLibraryVersions = map[string]types.WorkloadLibrary{}
	l.artifactLibraryVersions = map[string]types.ArtifactLibrary{}
	l.plugins = map[string]types.Plugin{}
	l.recipeSkips = map[string]error{}
	l.pinnedDocuments = map[string][]byte{}
	l.recipeIndexBuilt = false
	l.linkFault = nil
	l.recipeCat = nil
	l.announced = map[string]struct{}{}
	l.heldNotices = nil
	l.schemaAdvisories = nil
	l.schemaAdvisorySeen = map[string]struct{}{}
	l.entityBytes = map[string][]byte{}
	l.origins = map[string]entityOrigin{}
	l.shellClaims = map[string]int{}
	l.recordedPins = recipepin.Lookup{}
	l.unwrittenLocks = nil
}

// Prime copies the supplied catalog's already-merged Components and
// Features into the lazy lookup's hot caches. After Prime, calls to
// Component(uri) or Feature(uri) for URIs in the supplied catalog
// return cache hits without walking Tier-1.
//
// SchemaLibraries are NOT primed. The lazy backing resolves them itself
// (buildSchemaLibraries) through the same shared per-entity resolve the eager
// path uses, so the lazy view never depends on being fed eager-loaded libraries
// to reach parity. Prime is purely a Component/Feature hot-cache optimization.
//
// The catalog MUST have completed extends resolution (via
// (*Catalog).ResolveAllExtends) before Prime is called — the entries
// in cat.Components and cat.Features are copied verbatim into the
// hot caches under the assumption they are already merged.
//
// Prime also flips componentIndexBuilt + featureIndexBuilt to true so
// subsequent Tier-1 walks are skipped. URIs not present in the
// supplied catalog fall through to Tier-2 (workspace cache) and
// Tier-3 (OCI puller) per the documented cascade — the eager
// catalog.Load is presumed to be authoritative over the catalog
// directories, so a URI not found there is presumed to live in cache
// or registry.
//
// Order matters for the optimisation. Prime eliminates the redundant
// Tier-1 walk only when it runs BEFORE any Component / Feature
// lookup triggers the cascade. If a caller invokes the lookup first
// and Prime second, the cascade already walked Tier-1 to build its
// index; Prime then overlays already-merged entries on top of
// cascade-resolved entries (semantically equivalent — both produce
// the same shape — but the walk-elimination payoff is lost).
// Consumers wanting the optimisation should call Prime before
// exposing the lookup to operations that may resolve URIs.
//
// Idempotent: calling Prime twice with the same catalog has no
// additional effect.
func (l *LazyLookup) Prime(cat *Catalog) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// The lazy hot cache is keyed by the lookup URI callers request (the bare
	// metadata.name), so prime under metadata.name rather than the eager
	// catalog's name:version index key — otherwise a bare-name request would
	// miss the primed entry and fall through to the Tier-1 walk.
	for _, comp := range cat.Components {
		l.components[comp.Metadata.Name] = comp
	}
	for _, feat := range cat.Features {
		l.features[feat.Metadata.Name] = feat
	}
	l.componentIndexBuilt = true
	l.featureIndexBuilt = true
}

type LazyLookup struct {
	// mu guards every operation on the lazy lookup. Each exported
	// method takes it on entry; the many unexported helpers
	// (resolveComponentContext, the Tier-1/2/3 readers, the build* index
	// builders, foldRecipeShellEntity, recipeCatalog, the component /
	// feature cores) run lock-free because they are only ever reached
	// from an already-locked exported method. The mutex is not
	// re-entrant, so no locked exported method calls another — the
	// extends-merge recursion is wired through the lock-free cores, and
	// the closures the accessors hand out (AsCatalogLookup's Component /
	// Feature, the recipe-shell lookups) re-enter only the exported
	// methods, which the pipeline invokes after the accessor returned
	// and released the lock. A single coarse mutex is the conservative
	// correct choice: SetPins and Reset rewrite whole maps, so a reader
	// holding a finer lock could observe a half-reset state.
	//
	// The mutex makes each individual method atomic; it does not make a
	// SetPins-then-reads SEQUENCE atomic against another goroutine's
	// SetPins. A consumer that needs a consistent pin set across a
	// multi-call resolution must therefore hold its OWN lookup for that
	// span rather than share one whose pins another goroutine can swap
	// mid-resolution — the daemon does this by forking a per-request
	// view (ForRequest), so cross-request pin interleaving cannot occur.
	mu sync.Mutex

	workspaceRoot string
	cacheDir      string
	catalogDirs   []string
	puller        OCIPuller

	// namedDirs is the part of catalogDirs somebody named, as NewLazyLookup was
	// handed it, and handed on unjudged to every walk of a catalog directory: it is
	// what reads the workspace's conventional directory as named or as the
	// workspace's own. Like catalogDirs it is session-stable, so Reset keeps it and
	// ForRequest carries it to the view.
	namedDirs []string

	// Hot cache populated by successful resolutions. Holds merged
	// entities (extends chain already applied via validator
	// primitives).
	components map[string]types.Component
	features   map[string]types.Feature

	// componentsResolving and featuresResolving hold, for each reference whose
	// extends chain is being merged right now, the entity as the cascade read it
	// before any merge. The merge reads a chain's parents through this same
	// cascade, and the hot cache above is written only once a merge returns, so
	// a chain that loops leads the cascade back to a reference it is still
	// merging with nothing remembered yet. Answering that read with the unmerged
	// entity hands the chain walk a link it has already reached, and the walk
	// reports the loop instead of each read starting a merge of its own without
	// end. An entry lives only while its own read holds the lock, so Reset and
	// SetPins have nothing here to clear.
	componentsResolving map[string]types.Component
	featuresResolving   map[string]types.Feature

	// SchemaLibraries resolved by the lazy backing itself (buildSchemaLibraries),
	// not copied from an eager *Catalog. Cross-library schema `$ref` resolution
	// needs the whole library set at compile time, so the set is walked + parsed +
	// validated as a unit (not per-URI on demand) on first need and cached here,
	// keyed by identity (metadata.name:version) so every version held coexists.
	// schemaLibrariesBuilt guards the one-time walk; Reset clears both so a changed
	// workspace re-walks.
	schemaLibraryVersions map[string]types.SchemaLibrary
	schemaLibrariesBuilt  bool

	// effectiveSchemas holds the composed (parent+child) schema for each
	// extends-ing closure FEATURE, keyed by metadata.name — the build-path
	// counterpart to the eager catalog's effectiveSchemas. Populated by
	// ResolveClosureExtends via the same ResolveFeatureSchemaChain merge the
	// eager whole-catalog path uses; served through AsCatalogLookup so Feature-schema
	// consumers read an extending Feature's composed schema, not the child-only
	// structural one. Empty for a closure with no extends-ing Feature.
	//
	// Components are deliberately absent: extending copies the base's pillar
	// block down verbatim onto the child, so a Component's authored schema is
	// its inherited schema and a second view would be a second answer.
	effectiveSchemas map[string]compactform.Schema

	// closureNarrowings holds the narrowing-on-extend advisory notices (a child
	// widening an inherited constraint) accumulated while composing the closure's
	// extends chains — a non-halting side-band signal the lint closure mode
	// surfaces informationally. Order follows the sorted-name closure walk that
	// produces it. Never consulted by the build (build-time narrowing stays
	// deferred); cleared with effectiveSchemas on Reset/SetPins.
	closureNarrowings []string

	// Negative cache short-circuits repeated lookups of known-missing
	// URIs within the session.
	componentMisses map[string]struct{}
	featureMisses   map[string]struct{}

	// Per-kind Tier-1 indexes built on first access. Each maps an entity's
	// identity — entityIndexKey(metadata.name, metadata.version), the key the
	// eager catalog indexes the same kind under — to the document declaring it,
	// so every version a catalog directory holds is indexed and a reference is
	// resolved among them by selectEntityVersion. Built once per session via the
	// catalog-tree walker; reused thereafter. No in-session invalidation.
	componentIndex      map[string]indexedDocument
	componentIndexBuilt bool
	featureIndex        map[string]indexedDocument
	featureIndexBuilt   bool

	// pins maps an entity URI (as the lockfile records it — bare or versioned) to
	// its resolved version + content-digest pin, set per request via SetPins from
	// the request's loaded lockfile. The version is load-bearing: the Tier-2 cache
	// slot is keyed by the VERSIONED URI, so a bare-URI pin (e.g. a sub-aggregate
	// referenced by bare `type`, pinned with a separate ResolvedVersion) must form
	// its slot key via versionedSlotURI before the verify-on-read. A Tier-2 hit is
	// verified against the pin's digest before use. nil pins means no lockfile is
	// threaded — the cache is not trusted, so Tier-2 falls through to a Tier-3
	// re-establish rather than returning unverified bytes.
	pins Pins

	// Recipe / FeatureRecipe / Aggregate sets enumerated TOLERANTLY from the
	// catalog directories on first need (buildRecipeIndex). Recipes are keyed by
	// identity (provider/name:version) and the libraries by identity
	// (metadata.name:version), the same keys the eager catalog uses, so the
	// re-homed matcher resolves identically. A recipe/FR/aggregate whose body
	// won't parse (or whose identity collides) is SKIPPED with a warning and a
	// recorded reason rather than aborting the walk — so a broken UNUSED recipe is
	// invisible to a resolution that doesn't need it (the blast-radius fix). The
	// eager catalog, by contrast, fails the whole walk on the first broken recipe.
	recipes                 map[string]types.Recipe
	featureRecipes          map[string]types.FeatureRecipe
	aggregates              map[string]types.Aggregate
	mappingLibraryVersions  map[string]types.MappingLibrary
	workloadLibraryVersions map[string]types.WorkloadLibrary
	artifactLibraryVersions map[string]types.ArtifactLibrary
	plugins                 map[string]types.Plugin // keyed by identity (metadata.name:version), like the eager catalog
	// recipeSkips records every catalog file this backing refused, keyed by file
	// path, with the reason. It spans more kinds than its name suggests: recipe,
	// FeatureRecipe, Aggregate, mapping / workload / artifacts / schema library,
	// plugin, a document no walk could index, a document of a kind no catalog
	// holds, and — recorded on a per-URI cascade read rather than an enumeration
	// walk — Component and Feature. A file shadowed by an earlier catalog directory
	// is never recorded here.
	recipeSkips map[string]error
	// pinnedDocuments holds the entity document each lockfile-pinned cache slot
	// unwrapped to, keyed by the slot's label (pinnedSlotLabel). A refusal of such a
	// slot is keyed by that label rather than by a file, so the document is what
	// SkippedEntities reads the identity it declares from.
	pinnedDocuments  map[string][]byte
	recipeIndexBuilt bool

	// linkFault is the halt for the first link leading out of a catalog
	// directory's root that the recipe-shell walk met, in the stack's order and
	// the walk's, or nil where it met none (see CheckLinks). It is a fact about
	// the directories rather than about the pins, so SetPins keeps it; Reset
	// clears it, because a changed workspace can hold a different set of links.
	linkFault error

	// announced holds every notice line this view has printed about a catalog file
	// it did not place — refused, or shadowed by an earlier catalog directory — so
	// each is printed once for the life of the view, however many times the walk
	// that meets the file runs. A pin change rebuilds the recipe-shell enumeration,
	// and the rebuilt walk meets every such file again: the file is no less shadowed
	// the second time, and a reader told once has been told. The key is the whole
	// line, so a file refused for a different reason on a later walk is still
	// announced. SetPins keeps it; Reset clears it, because a changed workspace can
	// hold a different set of such files.
	announced map[string]struct{}

	// probing is set while a read ahead probes which of a pass's references would be
	// asked of a registry (lazyClosureLookup.PrefetchRegistryReads). The view's own
	// reads answer as they always do, but write nothing a later read observes (see
	// writeNotice and the helpers beside it). It is set and cleared under mu, inside
	// one probing call.
	probing bool

	// holdingFor names the build that runs once a probe is running right now
	// (outsideProbe), and is empty otherwise; heldNotices holds, per such build, the
	// notices it met, for its next call outside a probe to write
	// (releaseHeldNotices), so they are printed at the point and in the order they
	// would have been. Reset drops them with the builds they belong to.
	holdingFor  string
	heldNotices map[string][]string

	// notices is where this view writes the notice lines a reader at a terminal is
	// shown — a file the view did not place, an extends chain that would not
	// resolve. It is the surface's to choose, because only the surface knows where
	// its reader looks: a command hands its error stream, a long-running process
	// the stream it was launched with. Nil writes nowhere. See WriteNoticesTo.
	notices io.Writer

	// schemaAdvisories holds, in the order the entities were first resolved, the
	// advisories this view raised over the schema content of the Components and
	// Features it resolved — the x-aggrega-* discouragement — and schemaAdvisorySeen
	// the sentences already held, so each is held once however often the entity is
	// read again. See SchemaAdvisories. SetPins keeps them; Reset clears them.
	schemaAdvisories   []renderer.Diagnostic
	schemaAdvisorySeen map[string]struct{}

	// shellClaims records, for each identity the recipe-shell enumeration and the
	// SchemaLibrary walk placed, the position in catalogDirs of the directory whose
	// file claimed it, or noCatalogDirectory for a pinned cache slot. It is what
	// tells a later file declaring the same identity apart as a shadow — claimed by
	// an earlier catalog directory, an intended first-win override — or as a
	// refusal: two files of one directory, or a pinned slot, claiming one identity.
	// For a library it also says which source owns the library's name, which is the
	// source of every version placed under it (claimShellLibrary). It is keyed like
	// origins, and SetPins and Reset drop it with the enumerations that write it.
	shellClaims map[string]int

	// origins is the one record of where each enumerated entity was read from,
	// keyed by entityBytesKey(kind, identityKey): the catalog-directory document
	// that authored it, or the lockfile-pinned cache slot it was read from together
	// with the document in that slot's layout its content paths anchor at (see
	// entityOrigin). It is written once per identity, by the fold that places the
	// winning entry in its kind's index — foldRecipeShellEntity, and for a schema
	// library the Tier-1 walk in buildSchemaLibraries and foldPinnedSchemaLibrary —
	// and it covers every kind those folds admit: Recipe and FeatureRecipe keyed by
	// capability-scoped identity, Plugin by its versioned coordinate, Aggregate by
	// name:version, and the schema, mapping, workload and artifacts libraries by
	// name:version — each under the key its kind's index uses.
	//
	// Every provenance answer this backing gives is derived from it, and none has an
	// index of its own: whether an author owns a document for the entity (the pin
	// step writes only beside one, and never into a cache slot), where its content
	// paths anchor, which tier a closure walk reports for it, the directory a
	// co-located artifact sits in, and the source a flattened Aggregate records.
	//
	// Component and Feature are not here — their paths are componentIndex and
	// featureIndex, which are the maps the per-URI cascade reads to find the file in
	// the first place, and those kinds are resolved on demand rather than folded. A
	// record depends on the pins, so SetPins and Reset drop it with the rest of the
	// enumerated state.
	origins map[string]entityOrigin

	// recordedPins holds the content pins in force for each pin-bearing entity
	// this backing enumerated, keyed by the document it was read from. It is the
	// lazy backing's half of what the eager load records under the same name, and
	// the recipe-catalog shell hands it on to the render.
	//
	// Only an entity with an authored document records pins here: a pinned cache
	// slot is not a directory a lock could sit beside, so an entity read from one
	// records nothing here and is answered as recording nothing.
	recordedPins recipepin.Lookup

	// unwrittenLocks holds the locks a run that reports its writes would leave
	// beside the documents it pins, read in place of the lock on disk wherever this
	// view takes an entity row (SetUnwrittenLocks). nil for every view whose owner
	// writes, or writes nothing.
	unwrittenLocks UnwrittenLocks

	// entityBytes retains the RAW authored bytes of every enumerated /
	// resolved entity, keyed by entityBytesKey(kind, index key) — the same key
	// the eager catalog uses: name:version for a Component, Feature, Aggregate or
	// library, coordinate:version for a Plugin, and the capability-scoped identity
	// for a Recipe or FeatureRecipe. The closure
	// lookup (ClosureLookup) hashes these to produce the content digest the
	// lockfile pins, so a serve drift verify compares the SAME digest a
	// build/pull computed (digest fidelity: the bytes hashed are the bytes of the
	// version resolved, no second source of truth, no re-read TOCTOU). Populated
	// by buildRecipeIndex / buildSchemaLibraries (enumerated kinds) and by
	// the Component and Feature cascades (on-demand kinds). Cleared by Reset so an
	// invalidated workspace retains no stale bytes — they must not survive an
	// mtime-eviction / invalidation.
	entityBytes map[string][]byte

	// recipeCat is the cached *Catalog shell over the enumerated recipe/FR/
	// aggregate maps. The shell carries ONLY the maps the matcher methods read
	// (Recipes, FeatureRecipes, Aggregates, origins, workspaceRoot), so
	// RecipeLookupWithManifest / VerifyRecipeResolution / SubAggregateLoader are
	// reused verbatim against a lazily-enumerated set — no matcher reimplemented.
	// nil after construction / Reset; rebuilt on first recipeCatalog() call so a
	// changed workspace (serve's incremental edits) re-walks.
	recipeCat *Catalog
}

// SetPins installs the lockfile pins on the lookup, enabling verify-on-read on
// the Tier-2 cache. It MUST be called before the reads that consume them run,
// on a lookup a single owner holds for the duration: a whole-invocation CLI
// lookup (build/pull/lint set their pins then read), or a per-request daemon
// view obtained from ForRequest (which seeds its pins through this same path, so
// pin installation has one implementation). Passing nil disables trust in the
// cache: Tier-2 hits are not returned unverified; the cascade falls through to
// Tier-3.
//
// SetPins is not a cross-request handle on a shared catalog — the daemon never
// calls it on its session catalog. A lookup whose pins another goroutine may
// reset mid-resolution would resolve against the wrong pin set; ForRequest
// exists precisely so each daemon request owns its own pinned view.
//
// On a pin mismatch the slot is skipped (not used, not re-fetched) so the IR is
// not built from drifted content; the per-request drift DIAGNOSTIC is the
// closure-level lockfile-verify already run on the same request, so the skip
// deliberately does NOT emit a second notice (no double-report).
func (l *LazyLookup) SetPins(pins Pins) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pins = pins
	// The enumerated kinds (Recipe / FeatureRecipe / Aggregate / Plugin /
	// MappingLibrary / SchemaLibrary) fold a PIN-DEPENDENT Tier-2 set, and the
	// enumeration is built-once (idempotent). When the pin set changes — pull's
	// second SetPins after library discovery, or serve's per-request pins — drop the
	// enumerated state so the next access re-folds against THESE pins; otherwise a
	// newly-pinned library/recipe/aggregate (discovered after the first SetPins)
	// would never be folded. The Component/Feature on-demand cascade reads l.pins
	// directly, so it needs no invalidation here.
	l.dropEnumeration()
}

// dropEnumeration returns the enumerated kinds — what buildRecipeIndexContext and
// buildSchemaLibrariesContext build — to their unbuilt state, so the next access
// walks the catalog directories and folds the pinned slots again from the start.
// A change of pins is taken in this way (SetPins), and so is a build a withdrawn
// context stopped part of the way: such a walk has placed some entities and not
// others, and a walk run again over what it placed would meet each placed entity
// as a duplicate of itself.
//
// The Tier-1 catalog-dir walk re-runs too (cheap; the maps rebuild identically
// from disk). The record of notices already printed is kept, so a file the re-run
// walk meets again is not announced again.
func (l *LazyLookup) dropEnumeration() {
	l.schemaLibrariesBuilt = false
	l.recipeIndexBuilt = false
	l.recipeCat = nil
	l.schemaLibraryVersions = map[string]types.SchemaLibrary{}
	l.effectiveSchemas = nil
	l.closureNarrowings = nil
	l.recipes = map[string]types.Recipe{}
	l.featureRecipes = map[string]types.FeatureRecipe{}
	l.aggregates = map[string]types.Aggregate{}
	l.mappingLibraryVersions = map[string]types.MappingLibrary{}
	l.workloadLibraryVersions = map[string]types.WorkloadLibrary{}
	l.artifactLibraryVersions = map[string]types.ArtifactLibrary{}
	l.plugins = map[string]types.Plugin{}
	l.recipeSkips = map[string]error{}
	l.pinnedDocuments = map[string][]byte{}
	// The record of where each entity came from, and of which source claimed it,
	// is rebuilt with the enumeration that writes it: an entry placed from a slot
	// depends on the pins, and the catalog-directory entries are rewritten
	// identically by the walks that re-run.
	l.origins = map[string]entityOrigin{}
	l.shellClaims = map[string]int{}
}

// VerifyPinnedIntegrity is the BUILD's loud integrity gate: it reads every pinned
// Tier-2 cache slot verify-on-read, and halts on a pin no source this view reads
// holds the bytes of. An absent slot (ErrFetchNotFound) is NOT an error: a pin
// with no cache slot is a catalog-resident entity resolved at Tier-1, exactly as
// the cache→catalog bridge treated it. The build calls this after SetPins so a pin
// nothing holds halts loudly with the integrity diagnostic rather than collapsing
// into a misleading downstream "not resolvable". The artifact-producing surfaces
// all run it through the one preview computation — the command-line build, the
// pull's discovery render, the daemon's build methods and the in-memory build tool
// — and the inspection posture does not, keeping the tier2Skip (the same
// build-halt / serve-skip split the guard layer uses). Pins are visited in sorted
// URI order so the surfaced finding is deterministic.
//
// # A slot that does not hold the pin halts only when nothing else does
//
// A pin names bytes, not a place. A cache slot of the pinned name and version
// holding other bytes — an older body of an entity edited in place before its
// release, or a slot replaced by hand — is therefore not by itself a reason to
// halt: when a catalog directory this view reads holds a copy of the same identity
// whose bytes hash to the pin, that copy is what every resolution reads, because
// the catalog directories are read ahead of the cache everywhere. The slot is then
// passed over with a notice naming it and both digests, and never read. The
// question is asked through each kind's own catalog-tier rule at the pinned version
// (catalogDirectoryCopies), so it names the document a resolution of the reference
// would read and no other.
//
// Only when no catalog directory holds the pinned bytes does the gate halt, and
// the halt names every source it read: the slot and what it holds, and each
// catalog-directory copy and what it holds, or that none holds the identity
// (errNoSourceHoldsPin). A build asks no registry, so a registry is not among the
// sources; the halt names the pull that can fetch the pinned version again. It
// reports the condition the slot's own refusal named (pinDisagreementCondition): a
// manifest that no longer hashes to the manifest digest the pin records halts
// with the cached-manifest condition, and content that does not match with the
// fetch-integrity condition. A complete slot that DOES hold the pinned bytes is
// read as before, which is what lets it stand in for a catalog-directory entity
// its author has removed.
//
// A slot the read hold refuses — the cache directory, or a file of the slot,
// leading through a link out of the root the cache is held to — halts the gate
// with that refusal, naming the link. Nothing was read through it, so the slot
// holds nothing this gate could compare, and passing it over would leave the pin
// to a later read that meets the same link.
func (l *LazyLookup) VerifyPinnedIntegrity() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range l.pins.sortedKeys() {
		uri, pin := key.URI, l.pins[key]
		slotURI := versionedSlotURI(uri, pin.ResolvedVersion)
		_, err := tier2ReadVerified(l.workspaceRoot, l.cacheDir, key.Kind, slotURI, pin.Digest, pin.ManifestDigest)
		if errors.Is(err, readscope.ErrReadLeadsOutOfWorkspace()) {
			return err
		}
		if err == nil || !(errors.Is(err, oci.ErrFetchIntegrity()) || errors.Is(err, oci.ErrCachedManifestIntegrity())) {
			continue
		}
		heldDigest := ""
		var mismatch *cachedContentMismatch
		if errors.As(err, &mismatch) {
			heldDigest = mismatch.held
		}
		held := heldInsteadOfPin(heldDigest, pin)
		copies := l.catalogDirectoryCopies(key.Kind, slotURI)
		if holder, ok := copyHoldingPin(copies, pin.Digest); ok {
			l.announce(fmt.Sprintf("  reuse: cache entry for %s holds %s; passed over for %s, which holds the pinned bytes\n",
				slotURI, held, holder.path))
			continue
		}
		tried := []string{fmt.Sprintf("the cache entry for %s holds %s", slotURI, held)}
		if len(copies) == 0 {
			tried = append(tried, fmt.Sprintf("no catalog directory this workspace reads holds %s", slotURI))
		}
		for _, c := range copies {
			tried = append(tried, fmt.Sprintf("the catalog directory file %s holds %s", c.path, c.digest))
		}
		return errNoSourceHoldsPin(uri, pin.Digest, tried, pinRefetchRemedy,
			pinDisagreementCondition(errors.Is(err, oci.ErrCachedManifestIntegrity())))
	}
	return nil
}

// catalogDirectoryCopy is a document in one of the catalog directories a view
// reads that declares the identity a versioned reference names, with the digest of
// its bytes — the digest a catalog-directory read of that reference pins.
type catalogDirectoryCopy struct {
	path   string
	digest string
}

// copyHoldingPin returns the first of copies whose bytes hash to pin, and whether
// there is one.
func copyHoldingPin(copies []catalogDirectoryCopy, pin string) (catalogDirectoryCopy, bool) {
	for _, c := range copies {
		if c.digest == pin {
			return c, true
		}
	}
	return catalogDirectoryCopy{}, false
}

// catalogDirectoryCopies returns the catalog-directory documents the versioned
// reference slotURI resolves to at the catalog tier as the published kind the pin
// records (kind), and no other kind: a Component or Feature through the directory
// index the per-URI cascade reads first (selectIndexedDocument, the first-win copy,
// so a copy another directory shadows is never returned), and every other kind
// through the recipe-shell enumeration's own catalog tier
// (Catalog.catalogDirectoryCopies). A copy of another kind sharing the reference is
// another entity, so it never stands in for the pinned one.
// Each digest is the one a catalog-directory read of the reference records — for
// an entity, over what a publication of it carries (AuthoredEntityDigest) — so a
// copy whose digest equals a pin is the copy a resolution of the reference reads
// and pins. A copy whose declared set cannot be read holds no digest a pin could
// name, and is not returned.
//
// It is asked only about a pin whose slot has failed verification, so a view
// whose slots all hold their pins never walks for it. The caller holds l.mu.
func (l *LazyLookup) catalogDirectoryCopies(kind, slotURI string) []catalogDirectoryCopy {
	var index map[string]indexedDocument
	switch kind {
	case componentKind:
		l.buildComponentIndex()
		index = l.componentIndex
	case featureKind:
		l.buildFeatureIndex()
		index = l.featureIndex
	default:
		return l.recipeCatalog().catalogDirectoryCopies(kind, slotURI)
	}
	doc, ok := selectIndexedDocument(index, slotURI)
	if !ok {
		return nil
	}
	d, err := authoredEntityDigestAt(doc.path, l.unwrittenLocks)
	if err != nil {
		return nil
	}
	return []catalogDirectoryCopy{{path: doc.path, digest: d}}
}

// PinKey names what a Pin holds a cache slot to: the published kind of the
// artifact — the kind its slot is kept under (oci.CachePath) — and its reference
// as the lockfile records it. Two pins of one reference and different kinds, a
// Component and a Recipe of one name, are two keys and address two slots.
//
// Executable marks the pin of a Plugin's executable rather than of its entity. The
// two are published together and kept under one kind, and a Plugin entity's
// reference may be its bare coordinate — the reference its executable is pinned
// under — so kind and reference alone would make the entity's pin and the
// executable's one key. Their slots are already apart: the entity's is addressed by
// its version and the executable's by its content digest. Executable keeps their
// pins apart the same way, without a second spelling of the kind. Build an
// executable's key with PluginExecutablePin.
type PinKey struct {
	Kind       string
	URI        string
	Executable bool
}

// PluginExecutablePin is the key of the pin a Plugin's executable is held to, for
// the reference the lockfile's plugin section records it under.
func PluginExecutablePin(uri string) PinKey {
	return PinKey{Kind: oci.PluginArtifactKind(), URI: uri, Executable: true}
}

// Less orders keys by reference, then by kind — the order closure.EntityKey.Less
// states for an entity's identity, read through it rather than stated again — and
// an entity's pin before its executable's, so a pass visiting every pin visits them
// in one fixed order.
func (k PinKey) Less(o PinKey) bool {
	a, b := closure.EntityKey{Kind: k.Kind, URI: k.URI}, closure.EntityKey{Kind: o.Kind, URI: o.URI}
	if a != b {
		return a.Less(b)
	}
	return !k.Executable && o.Executable
}

// Pins is a pin set: the pin each artifact a lockfile or a closure records is held
// to, keyed by its kind and reference.
type Pins map[PinKey]Pin

// sortedKeys returns p's keys in PinKey.Less order.
func (p Pins) sortedKeys() []PinKey {
	keys := make([]PinKey, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Less(keys[j]) })
	return keys
}

// The published kinds this package addresses slots under for kinds it names
// itself, derived from the closure kinds rather than spelled.
var (
	componentKind = EntityKindForHint(closure.KindComponent)
	featureKind   = EntityKindForHint(closure.KindFeature)
	aggregateKind = EntityKindForHint(closure.KindAggregate)
	pluginKind    = EntityKindForHint(closure.KindPlugin)
)

// Pin is a lockfile entry's resolved version + content digest, keyed in the lazy
// lookup by its kind and the URI the lockfile records (PinKey). The version is
// retained (not just the digest) because the Tier-2 cache slot is keyed by the
// VERSIONED URI: a bare-URI pin must combine its URI with ResolvedVersion (via
// versionedSlotURI) to address the slot, exactly as the cache→catalog bridge does.
type Pin struct {
	ResolvedVersion string
	Digest          string
	// ManifestDigest is the OCI manifest digest the independent record (the
	// lockfile / prior-lockfile entry) committed to — the root of trust the
	// offline manifest self-verify checks the persisted manifest blob against.
	// Empty for a pin with no registry manifest (a locally-resolved entity);
	// the manifest self-verify is then skipped, but the persisted manifest is
	// still the authority the content is checked against.
	ManifestDigest string
}

// PinsFromLockfile builds the version-aware pin set SetPins consumes from a loaded
// lockfile, across every kind the closure walker resolves through the Tier-2 cache,
// retaining ResolvedVersion so a bare-URI pin can address its versioned cache
// slot. The axes are not enumerated here: the loops below are the statement — the
// library sections read through the declared axis set and the lockfile's own
// binding of it (lockfile.LibraryPins) — and a list beside them is a second copy
// that goes stale the moment an axis is added. Source artifacts are excluded (they
// descend on their own read-time digest gate, not the closure walker's Tier-2
// reuse).
//
// Each pin is keyed by the published kind its slot is kept under and its
// reference (PinKey): an entity row's kind through entityPinKey, a library row's
// through its axis (closure.LibraryAxis.Kind), and a plugin row's as the plugin's
// executable (PluginExecutablePin). A row whose kind no slot holds — a Manifest —
// carries no pin; a row whose kind names no published kind halts as an internal
// fault, naming every such row, because a pin it cannot be keyed by would leave its
// cache read held to nothing.
func PinsFromLockfile(lf *lockfile.Lockfile) (Pins, error) {
	if lf == nil {
		return nil, nil
	}
	pins := make(Pins, len(lf.Entities)+len(lf.SchemaLibraries)+len(lf.MappingLibraries)+len(lf.WorkloadLibraries)+len(lf.ArtifactLibraries)+len(lf.Plugins))
	var faults []error
	for _, e := range lf.Entities {
		key, cached, err := entityPinKey(e.Kind, e.URI)
		if err != nil {
			faults = append(faults, err)
			continue
		}
		if cached {
			pins[key] = Pin{ResolvedVersion: e.ResolvedVersion, Digest: e.Digest, ManifestDigest: e.ManifestDigest}
		}
	}
	if len(faults) > 0 {
		return nil, errors.Join(faults...)
	}
	for _, axis := range closure.LibraryAxes() {
		rows, _ := lockfile.LibraryPins(lf, axis)
		for _, row := range rows {
			pins[PinKey{Kind: axis.Kind, URI: row.URI}] = Pin{ResolvedVersion: row.ResolvedVersion, Digest: row.Digest}
		}
	}
	for _, wp := range lf.Plugins {
		pins[PluginExecutablePin(wp.URI)] = Pin{ResolvedVersion: wp.ResolvedVersion, Digest: wp.Digest, ManifestDigest: wp.ManifestDigest}
	}
	return pins, nil
}

// entityPinKey is the key the pin of an entity of entityKind (a closure kind, as a
// lockfile row records it) at uri is kept under, and whether such an entity has a
// pin at all: an entity of a kind no cache slot holds (closure.KindReadFromCacheSlot)
// has none. Any other kind names the published kind its slot is kept under
// (EntityKindForHint); one that names none — an empty or an undeclared kind — is
// refused as an internal fault naming the entity, never passed over, because a
// resolution records a declared kind on every entity it pins.
func entityPinKey(entityKind, uri string) (PinKey, bool, error) {
	if !closure.KindReadFromCacheSlot(entityKind) {
		return PinKey{}, false, nil
	}
	kind := EntityKindForHint(entityKind)
	if kind == "" {
		return PinKey{}, false, fmt.Errorf("internal: catalog: the entity %s records no kind a cache slot is kept under, "+
			"so no pin can hold it; this is a defect in the compiler rather than in the workspace — report it with the Release",
			closure.EntityKey{Kind: entityKind, URI: uri}.Quoted())
	}
	return PinKey{Kind: kind, URI: uri}, true, nil
}

// PinsFromClosure builds the version-aware pin set SetPins consumes from a
// freshly-computed closure — the lock-time source, used where no lockfile exists
// yet and again wherever a closure is re-derived and briefly pinned from itself.
// It projects the same axes as PinsFromLockfile, over the same URI set, each entry
// carrying the version the walk resolved so a bare-URI pin addresses its versioned
// cache slot. That agreement is what lets a caller shift a view between the two
// sources without narrowing what verify-on-read covers, and it is asserted rather
// than assumed: TestPinBuildersProjectTheSameAxes compares the two key sets.
// Source artifacts are excluded, exactly as PinsFromLockfile excludes them.
//
// The two builders are kept as separate projections rather than routed through one
// another: they read different source types, so a shared implementation would need
// a third abstraction over both, and neither caller has a use for one. They share
// the keying of an entity's pin (entityPinKey), and so its refusal: a closure entity
// whose kind names no published kind halts as an internal fault.
func PinsFromClosure(cl closure.Closure) (Pins, error) {
	pins, err := entityPins(cl.Entities)
	if err != nil {
		return nil, err
	}
	for _, axis := range closure.LibraryAxes() {
		for _, lib := range axis.Libraries(&cl) {
			pins[PinKey{Kind: axis.Kind, URI: lib.URI}] = libraryPin(lib)
		}
	}
	for _, wp := range cl.Plugins {
		pins[PluginExecutablePin(wp.URI)] = Pin{ResolvedVersion: wp.ResolvedVersion, Digest: wp.Digest, ManifestDigest: wp.ManifestDigest}
	}
	return pins, nil
}

// entityPins is the pin set of the resolved entity references refs: each keyed by
// its kind and reference (entityPinKey), holding the version it resolved to and
// its digests, and an entity of a kind no cache slot holds carrying none.
func entityPins(refs []closure.ResolvedRef) (Pins, error) {
	pins := make(Pins, len(refs))
	var faults []error
	for _, e := range refs {
		key, cached, err := entityPinKey(e.Kind(), e.URI)
		if err != nil {
			faults = append(faults, err)
			continue
		}
		if cached {
			pins[key] = Pin{ResolvedVersion: e.ResolvedVersion, Digest: e.Digest, ManifestDigest: e.ManifestDigest}
		}
	}
	if len(faults) > 0 {
		return nil, errors.Join(faults...)
	}
	return pins, nil
}

// libraryPin is the pin a resolved library is held to: the version it resolved to,
// which addresses its cache slot, and its content digest. It is the one projection
// of a resolved library onto a pin, read by PinsFromClosure for every library axis
// and by HoldResolvedLibrary for the one library a dependency resolution has just
// resolved, so a library is held to the same pin while its dependencies are being
// discovered as once the closure is pinned whole.
func libraryPin(lib closure.ResolvedLibrary) Pin {
	return Pin{ResolvedVersion: lib.ResolvedVersion, Digest: lib.Digest}
}

// tier2Outcome is the verify-on-read decision for a Tier-2 cache slot.
type tier2Outcome int

const (
	tier2Use   tier2Outcome = iota // bytes verified against the pin — use them
	tier2Fetch                     // slot absent, or no pin threaded — fall through to Tier-3
	tier2Skip                      // slot drifted from the pin — diagnostic emitted; do NOT use, do NOT fetch
)

// tier2Verified applies the serve verify-on-read posture to the Tier-2 cache
// slot for uri. It routes through tier2ReadVerifiedWithManifest, the one verifying
// read, so a daemon never previews unverified cache content:
//   - pin match -> (bytes, tier2Use).
//   - pin mismatch (drift) -> (nil, tier2Skip): the slot is NOT used and NOT
//     re-fetched. Self-healing a drift would show content a real build would
//     halt on (a false-green preview). The user-facing drift notice is the
//     closure-level lockfile verify already run on the same request, so the skip
//     does not emit a second diagnostic (avoids double-reporting one drift).
//   - slot absent, or no pin threaded for uri -> (nil, tier2Fetch): the cascade
//     re-establishes at Tier-3 (an on-demand fetch verifies against the registry
//     descriptor), rather than returning unverified cache bytes.
//
// On tier2Use it also returns the persisted manifest the bytes were verified
// against, which a caller describing the hit reports the digest of
// (cacheHitResolution), and the slot the bytes were read from, which is where a
// caller that parses them lays them out (unpackEntitySlot).
func (l *LazyLookup) tier2Verified(kind, uri string) ([]byte, []byte, string, tier2Outcome) {
	pin, havePin := l.pinFor(kind, uri)
	if !havePin {
		return nil, nil, "", tier2Fetch
	}
	// The cache slot is keyed by the versioned URI; combine the lookup URI with
	// the pin's resolved version so a bare-URI pin addresses the right slot.
	slotURI := versionedSlotURI(uri, pin.ResolvedVersion)
	bytes, manifest, err := tier2ReadVerifiedWithManifest(l.workspaceRoot, l.cacheDir, kind, slotURI, pin.Digest, pin.ManifestDigest)
	switch {
	case err == nil:
		// The verified read above addressed the slot through this same derivation,
		// so it cannot refuse here; a refusal would still be no slot to lay out.
		slot, _, ok, serr := tier2Slot(l.workspaceRoot, l.cacheDir, kind, slotURI)
		if serr != nil || !ok {
			return nil, nil, "", tier2Skip
		}
		return bytes, manifest, slot, tier2Use
	case errors.Is(err, oci.ErrFetchIntegrity()), errors.Is(err, oci.ErrCachedManifestIntegrity()),
		refusesTheSlot(err):
		// A pin whose version cannot address a slot is not fetched around either:
		// the registry tier would be handed the same version. Nor is a slot the read
		// hold refused: nothing was read through the link, and the closure's own
		// cache tier meets the same slot and halts naming it.
		return nil, nil, "", tier2Skip
	default: // oci.ErrFetchNotFound (slot absent / incomplete) or an unreadable slot
		return nil, nil, "", tier2Fetch
	}
}

// pinFor returns the pin a Tier-2 read of uri, as an entity of kind, is held to:
// the pin recorded for uri itself, or — for an exact reference no pin is recorded
// for — the pin of a reference of the same name recorded at exactly that version,
// the first in pin order. A pin names bytes, and the slot it vouches for is the one
// an exact reference to its version addresses, so the reference a build compiles
// an instance at (ReferenceAt) reads the slot the reference as written was pinned
// to.
func (l *LazyLookup) pinFor(kind, uri string) (Pin, bool) {
	if pin, ok := l.pins[PinKey{Kind: kind, URI: uri}]; ok {
		return pin, true
	}
	ref := types.ParseVersionPin(uri)
	version, exact := ref.Pin()
	if !exact || ref.IsCaret() || version == "" {
		return Pin{}, false
	}
	for _, key := range l.pins.sortedKeys() {
		if key.Kind != kind || key.Executable || types.ParseVersionPin(key.URI).Base() != ref.Base() {
			continue
		}
		if pin := l.pins[key]; pin.ResolvedVersion == version {
			return pin, true
		}
	}
	return Pin{}, false
}

// fileHeader is the partial unmarshal struct used by the catalog-tree
// walker to index entities by authored identity without parsing the full
// entity body.
//
// spec.capability is part of that identity rather than part of the body: a
// recipe's identity is provider-scoped, and the provider segment IS the
// authored capability, so a recipe's identity cannot be recovered from
// metadata alone.
type fileHeader struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	} `yaml:"metadata"`
	Spec struct {
		Capability string `yaml:"capability"`
	} `yaml:"spec"`
}

// Component resolves the URI through the Tier-1 → Tier-2 → Tier-3
// cascade and applies extends resolution via the validator primitive.
// Returns the merged Component on hit, (zero-value, false) on
// cascade exhaustion.
//
// Extends-resolution errors (cycle, missing parent, malformed chain)
// are written as one-line notices to the view's notice writer (see
// WriteNoticesTo and noteExtendsFailure). The lookup does NOT halt on
// extends errors — it caches and returns the unmerged entity so
// downstream consumers can proceed.
//
// It reads under a background context, because its signature is the plain
// function a resolver.CatalogLookup field and an extends lookup take, and those
// carry none. A caller holding a context uses ComponentContext, which runs the
// same cascade under it.
func (l *LazyLookup) Component(uri string) (types.Component, bool) {
	return l.ComponentContext(context.Background(), uri)
}

// ComponentContext is Component under the caller's context. The registry tier
// is a network fetch, so a caller that withdraws ends the fetch it is waiting on
// rather than leaving it to finish for an answer nobody will read; the parents
// of the Component's extends chain are read under the same context.
func (l *LazyLookup) ComponentContext(ctx context.Context, uri string) (types.Component, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.componentContext(ctx, uri, true)
}

// ClosureComponent returns the Component a closure entity reference resolves to,
// merged along its extends chain, satisfying closure.LibrarySource. It reads the
// Component at the version the reference's row records (closureReference), so a
// gate over the closure reads the version the walk resolved the reference to and
// a build compiles, never another version the reference alone would select.
//
// A reference the walk collected as anything else — a Recipe, the Release's own
// Manifest or Aggregate, a plugin — is that kind's entity, so it reads no Component
// from any tier: a Component sharing its name is not one the resolved closure
// holds. A reference collected as a Component reads the local tiers and then the
// registry, under ctx; one collected with no kind reads the local tiers only.
func (l *LazyLookup) ClosureComponent(ctx context.Context, ref closure.ResolvedRef) (types.Component, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closureComponent(ctx, ref)
}

// closureComponent is the lock-free core of ClosureComponent. A reference the walk
// collected as another kind reads no Component at all, from any tier: a Component
// sharing its name is not the entity the closure reached.
func (l *LazyLookup) closureComponent(ctx context.Context, ref closure.ResolvedRef) (types.Component, bool) {
	if !ref.ReadableAs(closure.KindComponent) {
		return types.Component{}, false
	}
	return l.componentContext(ctx, closureReference(ref), collectedAs(ref, "Component"))
}

// closureReference is the reference a closure row reads its entity by: the
// reference as written, at the version the row records, as an exact reference
// (ReferenceAt). A row recording no version is read as written.
func closureReference(ref closure.ResolvedRef) string {
	if ref.ResolvedVersion == "" {
		return ref.URI
	}
	return ReferenceAt(ref.URI, ref.ResolvedVersion)
}

// collectedAs reports whether the walk collected ref at a position naming the
// catalog kind, read through the one mapping from a collection-site hint to a
// catalog kind (EntityKindForHint).
func collectedAs(ref closure.ResolvedRef, kind string) bool {
	return EntityKindForHint(ref.KindHint) == kind
}

// registryTier returns the puller a cascade's registry tier reads through: this
// view's own where the tier is open, and none — the closed tier — where it is
// not.
func (l *LazyLookup) registryTier(open bool) OCIPuller {
	if !open {
		return nil
	}
	return l.puller
}

// component is the lock-free core of Component, read under a background context
// for a caller whose own signature carries none. Every other reader goes through
// componentContext with the context it holds.
func (l *LazyLookup) component(uri string) (types.Component, bool) {
	return l.componentContext(context.Background(), uri, true)
}

// componentContext is the cascade every Component read of this view runs, under ctx,
// with its registry tier open or closed. The extends-merge recursion is wired
// to it rather than to the exported accessor, so a multi-level chain resolves
// without re-acquiring the lock — the caller already holds it. Every internal
// helper it reaches (the Tier-1/2/3 readers) is likewise lock-free.
//
// A chain's parents are read with the registry tier open whatever the child was
// read with: a parent is named by the child's own extends field, which says what
// kind it is.
//
// Two things are not remembered. A miss with the registry tier closed is not
// recorded as a miss, because it says nothing about what a registry holds, and a
// later read with the tier open still asks one — unless this view has no
// registry tier at all, in which case the two reads are the same read. And
// nothing read under a context that has ended is kept, because a fetch the
// caller withdrew from has not learned that the entity is absent, and a chain
// merged without the parent it was withdrawn from is not the entity's chain.
//
// A read of a reference whose own merge is still running is answered with that
// entity unmerged, as the cascade read it. Only a chain that loops reads a
// reference while merging it — the merge reads ancestors and nothing else — so
// the answer reaches the chain walk as a link it has already reached, and the
// walk reports the loop as the cyclic extends chain it is. An acyclic chain never
// takes that branch, so what it merges to is untouched by it.
func (l *LazyLookup) componentContext(ctx context.Context, uri string, registry bool) (types.Component, bool) {
	if c, ok := l.components[uri]; ok {
		return c, true
	}
	if _, ok := l.componentMisses[uri]; ok {
		return types.Component{}, false
	}
	if c, ok := l.componentsResolving[uri]; ok {
		return c, true
	}
	comp, ok := l.resolveComponentContext(ctx, uri, l.registryTier(registry))
	if !ok {
		if (registry || l.puller == nil) && ctx.Err() == nil {
			l.componentMisses[uri] = struct{}{}
		}
		return types.Component{}, false
	}
	// Asked of the document as resolved, before its chain is merged in, so the
	// entity named is the one that authored the keyword.
	l.noteSchemaAdvisories(comp.Metadata.Name, &comp.Spec.Schema)
	merged, vErrs := l.mergeComponentChain(ctx, uri, comp)
	if len(vErrs) > 0 {
		l.noteExtendsFailure(vErrs[0])
	}
	if ctx.Err() == nil {
		l.components[uri] = merged
	}
	return merged, true
}

// mergeComponentChain merges comp, read for uri, along its extends chain, with
// uri marked as being merged for as long as the merge runs, so a chain that
// leads back to uri is answered with comp itself rather than with a merge
// started afresh (see componentContext). The mark is removed however the merge
// ends, a panic included, so no later read of uri is answered unmerged.
func (l *LazyLookup) mergeComponentChain(ctx context.Context, uri string, comp types.Component) (types.Component, []*validator.ValidationError) {
	l.componentsResolving[uri] = comp
	defer delete(l.componentsResolving, uri)
	return validator.ResolveComponentExtends(comp, func(parent string) (types.Component, bool) {
		return l.componentContext(ctx, parent, true)
	})
}

// Feature mirrors Component for the Feature surface. Extends-resolution
// errors are written to the view's notice writer the same way, and it reads
// under a background context for the reason Component does.
func (l *LazyLookup) Feature(uri string) (types.Feature, bool) {
	return l.FeatureContext(context.Background(), uri)
}

// FeatureContext mirrors ComponentContext for the Feature surface.
func (l *LazyLookup) FeatureContext(ctx context.Context, uri string) (types.Feature, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.featureContext(ctx, uri, true)
}

// ClosureFeature mirrors ClosureComponent for the Feature surface: the registry
// tier is asked only where the walk collected ref at a position naming a
// Feature, and then under ctx.
func (l *LazyLookup) ClosureFeature(ctx context.Context, ref closure.ResolvedRef) (types.Feature, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closureFeature(ctx, ref)
}

// feature is the lock-free core of Feature, read under a background context for
// a caller whose own signature carries none, as component is for Component.
func (l *LazyLookup) feature(uri string) (types.Feature, bool) {
	return l.featureContext(context.Background(), uri, true)
}

// closureFeature is the lock-free core of ClosureFeature. A reference the walk
// collected as another kind reads no Feature, as closureComponent reads no
// Component for one.
func (l *LazyLookup) closureFeature(ctx context.Context, ref closure.ResolvedRef) (types.Feature, bool) {
	if !ref.ReadableAs(closure.KindFeature) {
		return types.Feature{}, false
	}
	return l.featureContext(ctx, closureReference(ref), collectedAs(ref, "Feature"))
}

// EntityNames reports the metadata.name of every entity of kind the configured
// catalog directories declare, in sorted order.
//
// It answers for the kinds the directory index holds, Component and Feature,
// and reports no names for any other kind: no directory index of that kind
// exists to read, and where this lookup enumerates another kind at all, that
// enumeration also folds entries read from the artifact cache, which this
// method never reads. A kind is added here, beside the index that holds it,
// and nowhere else, so every caller asking what the catalog directories
// declare reads one answer.
//
// It enumerates the Tier-1 directory index and only that, so it reads the
// filesystem and never the network. An entity reachable only from the
// artifact cache or from a registry has no entry in that index and
// is not reported — the honest bound, because enumerating those would mean
// fetching, and a caller asking what is already here must not be the thing
// that reaches out. Callers that need the whole surface resolve a URI they
// already hold through Component or Feature instead.
//
// It reports names rather than entities on purpose. The name is the lookup
// coordinate, so a caller resolves each through Component or Feature and the
// tier cascade, the version selection, the extends merge and the miss
// bookkeeping all stay in the one place that implements them. Returning
// resolved entities here would be a second resolution path free to disagree
// with the first. A name the directories hold at several versions is reported
// once, and resolving it selects the highest of them, as an unversioned
// reference does anywhere.
//
// Sorted, so the order is a function of the catalog's content rather than of
// directory-walk order, which varies between filesystems.
func (l *LazyLookup) EntityNames(kind string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var index map[string]indexedDocument
	switch kind {
	case "Component":
		l.buildComponentIndex()
		index = l.componentIndex
	case "Feature":
		l.buildFeatureIndex()
		index = l.featureIndex
	default:
		return nil
	}
	seen := make(map[string]bool, len(index))
	names := make([]string, 0, len(index))
	for _, doc := range index {
		if seen[doc.name] {
			continue
		}
		seen[doc.name] = true
		names = append(names, doc.name)
	}
	sort.Strings(names)
	return names
}

// featureContext mirrors componentContext for the Feature surface, remembering and
// declining to remember on the same terms, and answering a read of a reference
// whose own merge is still running with that Feature unmerged, for the same
// reason.
func (l *LazyLookup) featureContext(ctx context.Context, uri string, registry bool) (types.Feature, bool) {
	if f, ok := l.features[uri]; ok {
		return f, true
	}
	if _, ok := l.featureMisses[uri]; ok {
		return types.Feature{}, false
	}
	if f, ok := l.featuresResolving[uri]; ok {
		return f, true
	}
	feat, ok := l.resolveFeatureContext(ctx, uri, l.registryTier(registry))
	if !ok {
		if (registry || l.puller == nil) && ctx.Err() == nil {
			l.featureMisses[uri] = struct{}{}
		}
		return types.Feature{}, false
	}
	l.noteSchemaAdvisories(feat.Metadata.Name, &feat.Spec.Schema)
	merged, vErrs := l.mergeFeatureChain(ctx, uri, feat)
	if len(vErrs) > 0 {
		l.noteExtendsFailure(vErrs[0])
	}
	if ctx.Err() == nil {
		l.features[uri] = merged
	}
	return merged, true
}

// mergeFeatureChain mirrors mergeComponentChain for the Feature surface.
func (l *LazyLookup) mergeFeatureChain(ctx context.Context, uri string, feat types.Feature) (types.Feature, []*validator.ValidationError) {
	l.featuresResolving[uri] = feat
	defer delete(l.featuresResolving, uri)
	return validator.ResolveFeatureExtends(feat, func(parent string) (types.Feature, bool) {
		return l.featureContext(ctx, parent, true)
	})
}

// localComponent is resolveComponentContext with the registry tier closed: the
// catalog-directory index and a cache slot a pin vouches for, and nothing a
// registry would have to be asked for. It is the cascade's local tiers, which
// resolveComponentContext runs before its registry tier, so the two can never
// disagree about what the local tiers hold.
//
// It takes no context because nothing it does can be stopped by one: both tiers
// read files already on this machine, and the one step that leaves the process,
// the registry pull, is the tier it closes.
func (l *LazyLookup) localComponent(uri string) (types.Component, bool) {
	comp, ok, _ := l.localComponentTiers(uri)
	return comp, ok
}

// localComponentTiers runs the cascade's two local tiers for uri and reports what
// they found, and whether the cascade is settled — true when a tier answered, and
// true when the pinned cache slot has drifted, because the cascade stops there
// rather than asking a registry for bytes the pin does not name. Unsettled, the
// registry tier is what runs next.
func (l *LazyLookup) localComponentTiers(uri string) (types.Component, bool, bool) {
	if comp, ok := l.tier1ReadComponent(uri); ok {
		return comp, true, true
	}
	bytes, _, slot, outcome := l.tier2Verified(componentKind, uri)
	switch outcome {
	case tier2Use:
		// parseComponentEntity is the shared per-entity resolve; a non-Component
		// kind returns an error and the cascade falls through to Tier-3.
		if path, doc, ok := l.layOutRegistryDocument(slot, bytes, uri); ok {
			if comp, err := parseComponentEntity(doc, path); err == nil {
				l.retainEntityBytes(entityBytesKey("Component", entityIndexKey(comp.Metadata.Name, comp.Metadata.Version)), bytes)
				return comp, true, true
			}
		}
	case tier2Skip:
		// Cache drifted from the pin; diagnostic already emitted. Do not use the
		// drifted bytes and do not self-heal — the entity is unavailable for this
		// request (an honest degraded preview, not a false-green render).
		return types.Component{}, false, true
	}
	return types.Component{}, false, false
}

// resolveComponentContext walks the Tier-1/2/3 cascade under a caller's
// context, with its registry tier read through puller — nil closes that tier —
// and unmarshals the resolved bytes into a Component. Returns the unmerged
// entity; extends resolution is the caller's responsibility. Tier 3 is a
// registry pull, so ending the caller's run ends the fetch rather than leaving
// it to finish for an answer nobody is waiting for.
//
// Tier-1's walker already filters on kind=="Component" at index
// build time (only Component YAMLs land in componentIndex). Tier-2
// and Tier-3 do NOT pre-filter — the cache slot or registry artifact
// could in principle carry bytes of a different kind. Both unmarshal
// paths therefore include a kind check: a parsed entity whose
// Kind != "Component" is rejected, the cascade falls through to the
// next tier, and the lookup ultimately reports miss if no tier
// produces a Component-kind result. This matches catalog.Load's
// kind-routing semantic (indexFile dispatches by hdr.Kind).
func (l *LazyLookup) resolveComponentContext(ctx context.Context, uri string, puller OCIPuller) (types.Component, bool) {
	if comp, ok, settled := l.localComponentTiers(uri); settled {
		return comp, ok
	}
	bytes, res, err := tier3PullCatalogEntity(ctx, l.workspaceRoot, l.cacheDir, puller, uri, componentKind)
	if err == nil && bytes != nil {
		if path, doc, ok := registryDocumentAt(l.workspaceRoot, l.cacheDir, componentKind, uri, res, bytes); ok {
			if comp, perr := parseComponentEntity(doc, path); perr == nil {
				l.retainEntityBytes(entityBytesKey("Component", entityIndexKey(comp.Metadata.Name, comp.Metadata.Version)), bytes)
				return comp, true
			}
		}
	}
	return types.Component{}, false
}

// registryDocument returns the entity document inside bytes a registry tier
// handed back, together with the path the document's parse is anchored at, and
// false when the artifact cannot be opened or laid out.
//
// The artifact is laid out in the slot it was read from or written to
// (unpackEntitySlot), and the path is the document's own place in that layout, so
// a path the entity declares relative to its document resolves inside what was
// published. With no slot — no cache directory is configured, so a fetch was
// written nowhere — there is nothing to lay the artifact out in, and the document
// is parsed against label, which names the entity rather than a directory.
//
// It speaks the shape these cascades speak: they signal by boolean and fall
// through to the next tier, so an error here has to become a miss rather than a
// halt. That is not a swallow — a tier that cannot yield the entity leaves the
// cascade to exhaust, and an entity the build actually needs then surfaces as a
// loud refusal at the guard layer, keyed to what the build asked for rather than
// to how one tier failed.
//
// The caller keeps the bytes it was given. The retained entityBytes entry is the
// whole artifact, because that is what the pinned digest covers; only the parse
// takes the document.
func registryDocument(workspaceRoot, cacheDir, slot string, published []byte, label string) (string, []byte, bool) {
	if slot == "" {
		document, err := oci.EntityYAML(published)
		return label, document, err == nil
	}
	path, document, err := unpackEntitySlot(workspaceRoot, cacheDir, slot, published)
	return path, document, err == nil
}

// layOutRegistryDocument is registryDocument over this view's workspace and cache
// directory: the document inside the artifact published, laid out in slot. It is
// how the view's local tiers lay a cache slot out. While the view is probing it
// lays nothing out and answers not-ok, because laying out writes into the cache.
func (l *LazyLookup) layOutRegistryDocument(slot string, published []byte, label string) (string, []byte, bool) {
	if l.probing {
		return "", nil, false
	}
	return registryDocument(l.workspaceRoot, l.cacheDir, slot, published, label)
}

// registryDocumentAt is registryDocument for the bytes a registry fetch of uri
// wrote under the resolution res: the slot the write used (tier3Slot), laid out
// and read. A slot the version cannot address is a miss, in the shape the
// cascade speaks — the write before it refused the same version first.
func registryDocumentAt(workspaceRoot, cacheDir, kind, uri string, res closure.Resolution, published []byte) (string, []byte, bool) {
	slot, err := tier3Slot(workspaceRoot, cacheDir, kind, uri, res)
	if err != nil {
		return "", nil, false
	}
	return registryDocument(workspaceRoot, cacheDir, slot, published, uri)
}

// localFeatureTiers mirrors localComponentTiers for the Feature surface: the
// cascade's two local tiers, what they found, and whether the cascade is
// settled. The same kind check guards the cache tier against non-Feature bytes.
func (l *LazyLookup) localFeatureTiers(uri string) (types.Feature, bool, bool) {
	if feat, ok := l.tier1ReadFeature(uri); ok {
		return feat, true, true
	}
	bytes, _, slot, outcome := l.tier2Verified(featureKind, uri)
	switch outcome {
	case tier2Use:
		if path, doc, ok := l.layOutRegistryDocument(slot, bytes, uri); ok {
			if feat, err := parseFeatureEntity(doc, path); err == nil {
				l.retainEntityBytes(entityBytesKey("Feature", entityIndexKey(feat.Metadata.Name, feat.Metadata.Version)), bytes)
				return feat, true, true
			}
		}
	case tier2Skip:
		// Cache drifted from the pin; diagnostic already emitted. Do not use the
		// drifted bytes and do not self-heal.
		return types.Feature{}, false, true
	}
	return types.Feature{}, false, false
}

// resolveFeatureContext mirrors resolveComponentContext for the Feature surface,
// with the same kind check on the cache and registry tiers and the same puller
// argument: nil closes the registry tier.
func (l *LazyLookup) resolveFeatureContext(ctx context.Context, uri string, puller OCIPuller) (types.Feature, bool) {
	if feat, ok, settled := l.localFeatureTiers(uri); settled {
		return feat, ok
	}
	bytes, res, err := tier3PullCatalogEntity(ctx, l.workspaceRoot, l.cacheDir, puller, uri, featureKind)
	if err == nil && bytes != nil {
		if path, doc, ok := registryDocumentAt(l.workspaceRoot, l.cacheDir, featureKind, uri, res, bytes); ok {
			if feat, perr := parseFeatureEntity(doc, path); perr == nil {
				l.retainEntityBytes(entityBytesKey("Feature", entityIndexKey(feat.Metadata.Name, feat.Metadata.Version)), bytes)
				return feat, true
			}
		}
	}
	return types.Feature{}, false
}

// indexedDocument is one catalog-directory document the lazy view indexed for a
// kind it resolves per URI (Component, Feature): where the document is, and the
// identity its header declares. The identity rides with the path so the index can
// be handed to selectEntityVersion as it stands — the select reads each entry's
// name and version rather than its key.
type indexedDocument struct {
	path    string
	name    string
	version string
}

// indexedDocumentMeta is the metadata projection selectEntityVersion reads an
// indexedDocument through.
func indexedDocumentMeta(d indexedDocument) (name, version string) {
	return d.name, d.version
}

// selectIndexedDocument returns the document in index that the reference uri
// resolves to under the one three-form version rule, and whether one does.
//
// A reference whose name the index holds but whose exact or caret pin no indexed
// version satisfies is a miss here, never the name's other file: the Tier-1 tier
// has no error channel of its own, so the cascade falls through to the registry
// tiers exactly as the eager catalog's lookup does with the same answer, and a
// reference nothing resolves is reported by whichever surface walks the
// dependencies.
func selectIndexedDocument(index map[string]indexedDocument, uri string) (indexedDocument, bool) {
	key, ok, _ := selectEntityVersion(index, uri, indexedDocumentMeta)
	if !ok {
		return indexedDocument{}, false
	}
	return index[key], true
}

// tier1ReadComponent selects the document the URI resolves to in the
// (lazily-built) component index and reads + full-unmarshals it. Returns the
// unmerged Component on hit.
func (l *LazyLookup) tier1ReadComponent(uri string) (types.Component, bool) {
	comp, _, ok := l.tier1ReadComponentDocument(uri)
	return comp, ok
}

// tier1ReadComponentDocument is tier1ReadComponent returning, beside the
// Component, the indexed document it was read from, for a caller that digests the
// files the document declares beside it.
func (l *LazyLookup) tier1ReadComponentDocument(uri string) (types.Component, indexedDocument, bool) {
	l.buildComponentIndex()
	doc, ok := selectIndexedDocument(l.componentIndex, uri)
	if !ok {
		return types.Component{}, indexedDocument{}, false
	}
	data, err := os.ReadFile(doc.path)
	if err != nil {
		return types.Component{}, indexedDocument{}, false
	}
	comp, perr := parseComponentEntity(data, doc.path)
	if perr != nil {
		// The rejection is RECORDED, not discarded. A rejected file makes the
		// cascade report a miss, and a miss surfaces downstream as an
		// unresolvable entity — a symptom that names nothing an author can fix.
		// Keeping the reason means the surfaces that report the miss can say
		// which file was refused and why — in the refusal the whole-catalog load
		// records for it, so the reason reads as a build's annotation reads it.
		l.recordRefusal(doc.path, refusalOr(loadRefusal(l.workspaceRoot, data, doc.path), perr))
		return types.Component{}, indexedDocument{}, false
	}
	l.retainEntityBytes(entityBytesKey("Component", entityIndexKey(comp.Metadata.Name, comp.Metadata.Version)), data)
	return comp, doc, true
}

// tier1ReadFeature mirrors tier1ReadComponent for the Feature surface,
// recording a rejection for the same reason.
func (l *LazyLookup) tier1ReadFeature(uri string) (types.Feature, bool) {
	feat, _, ok := l.tier1ReadFeatureDocument(uri)
	return feat, ok
}

// tier1ReadFeatureDocument mirrors tier1ReadComponentDocument for the Feature
// surface.
func (l *LazyLookup) tier1ReadFeatureDocument(uri string) (types.Feature, indexedDocument, bool) {
	l.buildFeatureIndex()
	doc, ok := selectIndexedDocument(l.featureIndex, uri)
	if !ok {
		return types.Feature{}, indexedDocument{}, false
	}
	data, err := os.ReadFile(doc.path)
	if err != nil {
		return types.Feature{}, indexedDocument{}, false
	}
	feat, perr := parseFeatureEntity(data, doc.path)
	if perr != nil {
		l.recordRefusal(doc.path, refusalOr(loadRefusal(l.workspaceRoot, data, doc.path), perr))
		return types.Feature{}, indexedDocument{}, false
	}
	l.retainEntityBytes(entityBytesKey("Feature", entityIndexKey(feat.Metadata.Name, feat.Metadata.Version)), data)
	return feat, doc, true
}

// buildComponentIndex walks the catalog directories once (header-only
// YAML parse) and populates l.componentIndex with one entry per
// Component identity found. Idempotent: a second call is a no-op once
// componentIndexBuilt is true.
func (l *LazyLookup) buildComponentIndex() {
	l.releaseHeldNotices("Component")
	if l.componentIndexBuilt {
		return
	}
	l.componentIndexBuilt = true
	defer l.outsideProbe("Component")()
	l.walkAndIndex("Component", l.componentIndex)
}

// buildFeatureIndex mirrors buildComponentIndex for the Feature surface.
func (l *LazyLookup) buildFeatureIndex() {
	l.releaseHeldNotices("Feature")
	if l.featureIndexBuilt {
		return
	}
	l.featureIndexBuilt = true
	defer l.outsideProbe("Feature")()
	l.walkAndIndex("Feature", l.featureIndex)
}

// walkAndIndex walks every catalog directory recursively, header-
// unmarshals each *.yaml / *.yml file, and records files whose kind
// matches the target kind into the supplied index, keyed by the identity
// the header declares (entityIndexKey of metadata.name and
// metadata.version). Files whose kind does not match are skipped without
// indexing. The artifact cache is stepped over (SkipDirIfArtifactCache): a
// cache slot holds resolution artifacts, which are never authored catalog
// entities.
//
// Precedence across catalog directories is FIRST-WIN per identity:
// catalogDirs is caller-ordered, so the earliest directory declaring a
// name at a version claims that identity and a later directory
// re-declaring the same name at the same version is a shadow, reported and
// skipped. Two versions of one name are two identities and are both
// indexed, wherever they sit. This is the same cross-occurrence decision
// the eager whole-catalog merge and the lazy recipe-shell enumeration make,
// over the same keys, folded through the shared foldFirstWin primitive so
// the strategies cannot drift on which duplicate resolves.
//
// Walk errors and per-file parse failures are not reported here —
// the lazy lookup's contract is "find what you can"; an indexed but
// broken file surfaces at full-unmarshal time when a specific URI is
// requested, and a file too malformed for its header to be read is
// recorded by the recipe-shell walk (buildRecipeIndex), which every
// catalog file passes through. A link leading out of a directory's root
// is not read, so nothing behind it is indexed; the recipe-shell walk is
// where it is recorded, and CheckLinks is how a compile halts on it.
func (l *LazyLookup) walkAndIndex(targetKind string, index map[string]indexedDocument) {
	w := l.findWhatYouCan()
	for _, dir := range l.catalogDirs {
		_ = w.walk(dir, func(path string) error {
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil
			}
			var hdr fileHeader
			if uerr := yaml.Unmarshal(data, &hdr); uerr != nil {
				return nil
			}
			if hdr.Kind != targetKind {
				return nil
			}
			if hdr.Metadata.Name == "" {
				return nil
			}
			doc := indexedDocument{path: path, name: hdr.Metadata.Name, version: hdr.Metadata.Version}
			foldFirstWin(index, entityIndexKey(doc.name, doc.version), doc, nil, func() {
				l.recordShadowedComponent(targetKind, hdr.Metadata.Name, path)
			})
			return nil
		})
	}
}

// CheckDirectories returns the refusal a whole-catalog load gives the first of
// this lookup's catalog directories it cannot walk — one that does not exist, or
// one that cannot be read — or nil when it can walk every one.
//
// The walks this lookup runs find what they can, so a directory none of them can
// enter is passed over without a word and every resolution through the lookup
// reads as though the directory held nothing. A command that loads the whole
// catalog refuses the same directory instead. A caller that has to answer as that
// command answers asks here and is handed the load's own refusal: the directories
// are walked by the walk the load runs, reading no document, so the two cannot
// come to disagree about which directory cannot be walked or about the words that
// say so.
//
// It is asked at the moment of the call rather than recorded by an earlier walk,
// because a directory can appear or vanish between two requests, and the indexes
// built before it did would still stand. And it reads only what NewLazyLookup was
// given, which nothing rewrites, so it takes no lock: holding the lookup for a
// directory walk would stall every resolution through it meanwhile.
func (l *LazyLookup) CheckDirectories() error {
	for _, dir := range l.catalogDirs {
		if err := walkCatalogDir(l.workspaceRoot, dir, l.cacheDir, l.namedDirs, func(string) error { return nil }); err != nil {
			return err
		}
	}
	return nil
}

// CheckLinks returns the halt for the first link leading out of a catalog
// directory's root that this lookup's walks met, or nil where they met none.
//
// Those walks find what they can, so a link leading out — to a document, or to a
// directory that may hold some — is passed over unread, and nothing behind it is
// indexed, listed or resolved. A listing may pass over it; a compile may not,
// because the entity the link stands for might be the one a reference names, and
// passing over it would let another entity of the same name resolve in its place.
// So every surface that resolves a Release's closure through this lookup asks here
// first and halts on the answer, which names the link and where it leads.
//
// It answers from the walk every catalog file passes through, running that walk
// if no resolution has run it yet, so asking costs a walk only where nothing else
// would have paid for one. Unlike CheckDirectories it passes over a directory the
// walk cannot enter, which this lookup has always answered as holding nothing.
//
// It walks under a background context, which nothing withdraws. A caller holding
// a context uses CheckLinksContext, which runs the same walk under it.
func (l *LazyLookup) CheckLinks() error {
	return l.CheckLinksContext(context.Background())
}

// CheckLinksContext is CheckLinks under the caller's context. A walk the context
// is withdrawn from ends, and the withdrawal is returned in place of an answer:
// a walk that did not reach its end has not met every link. The walk is then run
// again by the next question that needs it.
func (l *LazyLookup) CheckLinksContext(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.buildRecipeIndexContext(ctx); err != nil {
		return err
	}
	return l.linkFault
}

// findWhatYouCan is the walk the lookup's own indexes run: an entry it cannot
// read, and a link leading out of a directory's root, are both passed over, so
// the lookup holds what it can read and nothing it may not.
func (l *LazyLookup) findWhatYouCan() catalogWalk {
	return findingWhatItCan(l.workspaceRoot, l.cacheDir, l.namedDirs)
}

// buildSchemaLibraries walks the catalog directories once, parses + validates every
// SchemaLibrary through the shared per-entity resolve (parseSchemaLibraryEntity),
// and caches them in l.schemaLibraryVersions, keyed by identity. SchemaLibraries are
// consumed as a complete set for cross-document $ref expansion, so the whole set is
// resolved as a unit here (not per-URI on demand). Idempotent via
// schemaLibrariesBuilt.
//
// Each library is claimed through claimShellLibrary, the claim every library kind
// shares: the versions one directory holds coexist, the first directory holding a
// library name owns it and a later directory's copy is announced as shadowed, and
// the same identity twice in one directory is recorded as the load's refusal.
//
// The artifact cache is stepped over (SkipDirIfArtifactCache). A cached library
// enters through the pinned Tier-2 fold below, where its digest and manifest are
// checked; reading it here instead would take it on trust, and — because a
// catalog directory owns every library name it holds and the fold below finds the
// name owned — would let an unpinned cache slot claim the name before the verified
// one is ever consulted.
//
// Returns the first validation error encountered, in catalog-walk order — the same
// rejection the eager catalog.Load surfaces, so the lazy backing does not silently
// accept a library the build rejects (reject-parity). Valid libraries are still
// cached so a best-effort caller (AsCatalogLookup) sees the resolvable set; a
// caller that must reject (the conformance test; a future serve gate) observes the
// returned error.
//
// It walks under a background context, which nothing withdraws, so the walk runs
// to its end. A caller holding a context uses buildSchemaLibrariesContext.
func (l *LazyLookup) buildSchemaLibraries() error {
	invalid, _ := l.buildSchemaLibrariesContext(context.Background())
	return invalid
}

// buildSchemaLibrariesContext is buildSchemaLibraries under the caller's context,
// answering the first validation error as invalid and a withdrawal of ctx as
// stopped.
//
// A ctx withdrawn before the walk reaches its end stops it, between two documents
// or inside a read (readDocument), and the pinned slots are not folded. The build
// marks itself done before it walks, as every build that runs once does
// (outsideProbe), so a stopped build hands that mark back together with every
// entity the walk had placed (dropEnumeration): the next access walks again rather
// than reading part of the set as the whole of it.
func (l *LazyLookup) buildSchemaLibrariesContext(ctx context.Context) (invalid, stopped error) {
	l.releaseHeldNotices("SchemaLibrary")
	if l.schemaLibrariesBuilt {
		return nil, nil
	}
	l.schemaLibrariesBuilt = true
	defer l.outsideProbe("SchemaLibrary")()
	var firstErr error
	w := l.findWhatYouCan()
	for position, dir := range l.catalogDirs {
		// The walk passes over what it cannot read and every link leading out, so
		// the one error it returns is the withdrawal of ctx, handed back by visit.
		if err := w.walk(dir, func(path string) error {
			data, rerr := readDocument(ctx, path)
			if rerr != nil {
				// A read that failed is passed over; one a withdrawal cut short
				// stops the walk.
				return ctx.Err()
			}
			var hdr fileHeader
			if uerr := yaml.Unmarshal(data, &hdr); uerr != nil || hdr.Kind != "SchemaLibrary" {
				return nil
			}
			lib, perr := parseSchemaLibraryEntity(data, path)
			if perr != nil {
				if firstErr == nil {
					firstErr = perr
				}
				// Tolerant: a broken schema library is skipped (recorded), not
				// fatal — a broken UNUSED library never fails an unrelated build.
				// The skip is recorded in the shared skip map (keyed by path, like
				// the recipe enumeration) so the daemon surfaces it as a
				// closure-level diagnostic when the closure references it — as the
				// refusal the whole-catalog load records for it, while the error
				// returned below stays the parse's own.
				l.recordRefusal(path, refusalOr(loadRefusal(l.workspaceRoot, data, path), perr))
				return nil
			}
			claimShellLibrary(l, l.schemaLibraryVersions, "SchemaLibrary", lib, schemaLibraryMeta, path, data, data,
				authoredOrigin(path), position)
			return nil
		}); err != nil {
			l.dropEnumeration()
			return nil, err
		}
	}
	// Tier-2: fold lockfile-pinned SchemaLibrary cache slots, after the Tier-1 walk
	// so a locally-authored library wins. Registry-pinned libraries live in the
	// cache, not the catalog dirs, so without this the lazy backing cannot see them.
	l.foldPinnedCacheEntities(map[string]bool{"SchemaLibrary": true})
	return firstErr, nil
}

// LocalRecipePath returns the writable filesystem path a Tier-1 (catalog-
// directory) Recipe was authored in, keyed by its identity {target, name,
// version}, and whether one is recorded. A registry-resolved Recipe living in a
// cache slot returns ("", false), so the entity author's pin
// step writes only beside author-owned files. Triggers the Tier-1 index walk on
// first call.
//
// It hands back the path as the walk recorded it, because its caller writes to
// it. That is what separates it from LocalEntityPath, which renders the same
// value against the workspace root for a caller that reports it.
func (l *LazyLookup) LocalRecipePath(target, name, version string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.localPathFor("Recipe", target, name, version)
}

// LocalFeatureRecipePath is the FeatureRecipe analogue of LocalRecipePath.
func (l *LazyLookup) LocalFeatureRecipePath(target, name, version string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.localPathFor("FeatureRecipe", target, name, version)
}

// LocalEntityPath returns the document a resolved entity of kind was authored
// in, rendered against the workspace root, and whether one is recorded.
//
// scope, name and version are the entity's own identity as a by-name resolution
// reads it off the matched entity — scope being a Recipe's or FeatureRecipe's
// capability and a Plugin's plugin type, and empty for every kind that carries
// none. A caller hands back what it already holds, and the per-kind key formula
// stays here beside the walk that wrote it: spelled at a call site it would be a
// second statement of that formula, free to disagree the moment one kind's
// identity shape moves.
//
// Only a Tier-1 (catalog-directory) entity has one. An entity resolved from a
// registry lives in a cache slot, which is not a document anybody authored, so
// it is reported as no path rather than as the slot's location.
//
// The Aggregate is deliberately not answered here. Its own accessor already
// carries the document it was loaded from, and answering it here as well would
// give one fact two accessors, free to drift apart. A kind this does not recognise
// reports no path, which is what an unenumerated kind honestly has.
//
// It triggers whichever walk holds the kind on first call. Every accessor that
// resolves an entity of that kind has already run the same walk, so a caller
// asking about a match it has just resolved pays nothing for the answer.
func (l *LazyLookup) LocalEntityPath(kind, scope, name, version string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.localPathFor(kind, scope, name, version)
	if !ok || p == "" {
		return "", false
	}
	return RelativeToWorkspace(l.workspaceRoot, p), true
}

// localPathFor is the one per-kind lookup both the writable-path accessors and
// LocalEntityPath read: which index holds the kind, and the key it is held
// under. It hands back the path as the walk recorded it; rendering it for a
// reader is the reporting accessor's own step.
//
// For a folded kind the answer is the authored document the record of where the
// entity came from holds, so an entity read from a pinned cache slot answers no
// path from the same value that makes a closure walk report it as cache-served.
// For a Component or Feature it is the document the catalog-directory index holds
// under the entity's identity, so each version answers with its own document.
//
// The caller holds l.mu. Each arm triggers the walk that populates its own index
// rather than the caller choosing one, so a kind added to an index cannot be
// looked up before that index exists.
func (l *LazyLookup) localPathFor(kind, scope, name, version string) (string, bool) {
	switch kind {
	case "Component":
		l.buildComponentIndex()
		doc, ok := l.componentIndex[entityIndexKey(name, version)]
		return doc.path, ok
	case "Feature":
		l.buildFeatureIndex()
		doc, ok := l.featureIndex[entityIndexKey(name, version)]
		return doc.path, ok
	case "Recipe", "FeatureRecipe":
		l.buildRecipeIndex()
		return l.origins[entityBytesKey(kind, recipeIdentityKey(scope, name, version))].authoredDocument()
	case "Plugin":
		l.buildRecipeIndex()
		return l.origins[entityBytesKey(kind, entityIndexKey(types.PluginCoordinate(scope, name), version))].authoredDocument()
	case "MappingLibrary", "WorkloadLibrary", "ArtifactLibrary":
		l.buildRecipeIndex()
		return l.origins[entityBytesKey(kind, entityIndexKey(name, version))].authoredDocument()
	case "SchemaLibrary":
		_ = l.buildSchemaLibraries()
		return l.origins[entityBytesKey(kind, entityIndexKey(name, version))].authoredDocument()
	}
	return "", false
}

// buildRecipeIndex walks the catalog directories once and TOLERANTLY enumerates
// every recipe-shell kind — the set foldRecipeShellEntity dispatches on — into
// the hot maps, keyed exactly as the eager catalog keys them (recipes/FRs by
// provider/name:version, Plugins, aggregates and libraries by name:version). A
// file that
// won't parse — or whose recipe/FR identity
// collides with one already indexed — is skipped with a one-line notice
// and a recorded reason; it never aborts the walk. This is the robustness crux:
// a broken UNUSED recipe is invisible to a resolution that doesn't need it, where
// the eager catalog.Load fails the whole walk on the first broken recipe.
//
// The artifact cache is stepped over (SkipDirIfArtifactCache). A cached entity
// enters through the pinned Tier-2 fold below, under digest and manifest
// verification. Reading it here instead would both bypass that check and — since
// a walk visits "." before any letter or digit — let the cached copy claim a
// name ahead of the author's own file, which would then be reported as the
// shadowed duplicate.
//
// Determinism: filepath.WalkDir visits lexically and catalogDirs is caller-
// ordered, so identity-collision shadowing (first-wins) is stable across runs;
// the matcher's own sort.Strings over candidate identities does the rest. Parsing
// every recipe body (rather than headers only) forfeits the local lazy-CPU saving
// but keeps a single recipe-resolution path feeding both the point-lookup
// (RecipeByURI) and the implements search — no second parse that could drift.
// Idempotent via recipeIndexBuilt; Reset clears it.
//
// It is also where a document no walk of this backing can index is recorded. A
// document whose header does not read into the shape the walks index by — a
// `spec` that is not a mapping, say — is invisible to every walk here, so a
// Release reaching the entity it declares would fail on a reference nothing
// explains. Every catalog-directory file passes through this walk, so it is
// recorded here, with the refusal the whole-catalog load records for it
// (loadRefusal): a file that load would not refuse — one that is no catalog
// entity at all — records nothing. A document declaring the Aggrega envelope and
// a kind no catalog holds is recorded here too, with the refusal the
// whole-catalog load records for it (unheldKindRefusal), so a failing reference
// to the name it declares can be explained on every surface that reads this
// record. The record is written without a warning line, because the
// whole-catalog load warns about none of these either: a refused file is
// reported by the failure it explains, never on its own.
//
// A link leading out of a directory's root is the one thing this walk meets and
// does not read: it is passed over, and the first one met is recorded as the halt
// CheckLinks answers with.
//
// It walks under a background context, which nothing withdraws, so the walk runs
// to its end. A caller holding a context uses buildRecipeIndexContext.
func (l *LazyLookup) buildRecipeIndex() {
	_ = l.buildRecipeIndexContext(context.Background())
}

// buildRecipeIndexContext is buildRecipeIndex under the caller's context, and
// returns the withdrawal of ctx when it stops the walk.
//
// A ctx withdrawn before the walk reaches its end stops it, between two documents
// or inside a read (readDocument), and the pinned slots are not folded. The build
// marks itself done before it walks, as every build that runs once does
// (outsideProbe), so a stopped build hands that mark back together with every
// entity the walk had placed (dropEnumeration): the next access walks again rather
// than serving part of the index as the whole of it.
func (l *LazyLookup) buildRecipeIndexContext(ctx context.Context) error {
	l.releaseHeldNotices("recipe shell")
	if l.recipeIndexBuilt {
		return nil
	}
	l.recipeIndexBuilt = true
	defer l.outsideProbe("recipe shell")()
	// The links leading out of a directory's root are recorded here rather than by
	// the two index walks, because every catalog file passes through this walk; the
	// first one met, in the stack's order and the walk's, is the one CheckLinks
	// halts a compile on.
	w := l.findWhatYouCan()
	w.leadsOut = func(err error) error {
		if l.linkFault == nil {
			l.linkFault = err
		}
		return nil
	}
	for position, dir := range l.catalogDirs {
		// The walk passes over what it cannot read, and records a link leading out
		// without stopping, so the one error it returns is the withdrawal of ctx,
		// handed back by visit.
		if err := w.walk(dir, func(path string) error {
			data, rerr := readDocument(ctx, path)
			if rerr != nil {
				// A read that failed is passed over; one a withdrawal cut short
				// stops the walk.
				return ctx.Err()
			}
			var hdr fileHeader
			if uerr := yaml.Unmarshal(data, &hdr); uerr != nil {
				if refusal := loadRefusal(l.workspaceRoot, data, path); refusal != nil {
					l.recordRefusal(path, refusal)
				}
				return nil
			}
			if refusal := unheldKindRefusal(path, data, hdr.Kind); refusal != nil {
				l.recordRefusal(path, refusal)
				return nil
			}
			l.foldRecipeShellEntity(hdr.Kind, data, data, path, "", "", position)
			return nil
		}); err != nil {
			l.dropEnumeration()
			return err
		}
	}
	// Tier-2: fold every lockfile-pinned cache slot of the recipe-shell kinds,
	// under the SAME verify-on-read / pin discipline the Component cascade uses. A
	// registry build's recipes / FeatureRecipes / aggregates / mapping
	// libraries live in the pinned cache, not the catalog dirs — this is what makes
	// the lazy backing see them. Runs AFTER the Tier-1 walk so a locally-authored
	// entity wins on a name/identity collision.
	l.foldPinnedCacheEntities(map[string]bool{
		"Recipe": true, "FeatureRecipe": true, "Aggregate": true, "MappingLibrary": true, "WorkloadLibrary": true, "ArtifactLibrary": true, "Plugin": true,
	})
	return nil
}

// foldRecipeShellEntity parses one enumerated recipe-shell entity (Recipe,
// FeatureRecipe, Aggregate, MappingLibrary, WorkloadLibrary, ArtifactLibrary, or Plugin) and folds it into the hot
// maps, keyed exactly as the eager catalog keys it, first-wins on an identity
// collision — on a name collision for a library, whose name the first source
// holding it owns (claimShellLibrary) — with a later duplicate skipped, and
// announced as a shadow or recorded as a refusal (see recordShellDuplicate).
// parseData is the YAML to
// parse; rawBytes is retained as entityBytes for digest fidelity — identical to
// parseData for a Tier-1 catalog file, the whole tar.gz bundle for a Tier-2 recipe
// cache slot; src labels the source for skip diagnostics. The single fold path
// feeds both the Tier-1 walk and the pinned Tier-2 pass, so the two cannot drift.
//
// slot is the cache slot a pinned entity was read from, and empty for a Tier-1
// file; it says which of those two the entity arrived through, and this is the one
// step that knows. manifestDigest is the digest of the manifest the verifying read
// held a pinned slot's bytes to, and empty for a Tier-1 file. For the winning entry
// of every kind it admits, the fold records those facts once, in origins: the
// document a Tier-1 file was authored in, or the slot a pinned entity was read from
// together with its label, the manifest its bytes were held to and, for a Recipe or
// FeatureRecipe, the document its parse was anchored at in the slot's layout. A
// Tier-1 file's src is a document on this machine, while a pinned slot's src is a
// label naming the pin rather than a path anybody could open, so the bytes are
// retained either way — the digest covers both — and every answer that needs a
// document (the pin step's writable home, a report of where the entity was
// declared, a co-located artifact's directory) is derived from the record rather
// than from an index kept beside it. A closure walk over the index reports the
// tier from the same record, so an entry read from a slot is reported as resolved
// from the cache and not as authored in a catalog, whatever its kind.
//
// It also decides what a Recipe's or FeatureRecipe's parse is anchored at, those
// being the kinds whose document names content by a path relative to itself. A
// Tier-1 file is parsed at its own path. A pinned slot's artifact is laid out in
// the slot first (unpackEntitySlot) and parsed at its document's place there, so
// the source and imports it names resolve inside what was published; src stays
// the label every skip is recorded under. A pinned slot's document is parsed alone:
// the lock its publication carries is laid out beside it and not read, because
// pins are recorded only for a catalog-directory entity and a pulled one's sources
// are held to the Release's lockfile. Every other kind is parsed at src: none of
// them names content by a path, and an Aggregate's src is its source provenance,
// which a layout path would move.
//
// dir is the position in catalogDirs of the directory a Tier-1 file was read
// from, and noCatalogDirectory for a pinned slot. It decides what a later file
// declaring an identity already placed is (claimShellIdentity): a shadow when an
// earlier catalog directory placed it, a refusal otherwise.
//
// A Tier-1 file that fails to parse records the refusal the whole-catalog load
// records for the same file (recordParseRefusal), so every surface reading this
// backing reports the file in the words a build's own annotation reports it in.
func (l *LazyLookup) foldRecipeShellEntity(kind string, parseData, rawBytes []byte, src, slot, manifestDigest string, dir int) {
	local := slot == ""
	switch kind {
	case "Recipe":
		docPath, lerr := contentAnchor(l.workspaceRoot, l.cacheDir, src, slot, rawBytes)
		if lerr != nil {
			l.recordRecipeSkip(src, lerr)
			return
		}
		var e types.Recipe
		var pins recipepin.Pins
		var perr error
		if local {
			e, pins, perr = parseRecipeEntity(parseData, docPath)
		} else {
			e, perr = resolveRecipeDocument(parseData, docPath)
		}
		if perr != nil {
			l.recordParseRefusal(src, parseData, local, perr)
			return
		}
		key := recipeIdentityKey(e.Spec.Capability, e.Metadata.Name, e.Metadata.Version)
		claimShellIdentity(l, l.recipes, "Recipe", key, e, src, parseData, dir,
			func() {
				l.retainEntityBytes(entityBytesKey("Recipe", key), rawBytes)
				l.origins[entityBytesKey("Recipe", key)] = foldedOrigin(src, slot, docPath, manifestDigest)
				if local {
					l.recordedPins.Record(src, pins)
				}
			},
			func() error { return fmt.Errorf("duplicate recipe identity %q; this file is shadowed", key) })
	case "FeatureRecipe":
		docPath, lerr := contentAnchor(l.workspaceRoot, l.cacheDir, src, slot, rawBytes)
		if lerr != nil {
			l.recordRecipeSkip(src, lerr)
			return
		}
		var e types.FeatureRecipe
		var pins recipepin.Pins
		var perr error
		if local {
			e, pins, perr = parseFeatureRecipeEntity(parseData, docPath)
		} else {
			e, perr = resolveFeatureRecipeDocument(parseData, docPath)
		}
		if perr != nil {
			l.recordParseRefusal(src, parseData, local, perr)
			return
		}
		key := recipeIdentityKey(e.Spec.Capability, e.Metadata.Name, e.Metadata.Version)
		claimShellIdentity(l, l.featureRecipes, "FeatureRecipe", key, e, src, parseData, dir,
			func() {
				l.retainEntityBytes(entityBytesKey("FeatureRecipe", key), rawBytes)
				l.origins[entityBytesKey("FeatureRecipe", key)] = foldedOrigin(src, slot, docPath, manifestDigest)
				if local {
					l.recordedPins.Record(src, pins)
				}
			},
			func() error { return fmt.Errorf("duplicate feature recipe identity %q; this file is shadowed", key) })
	case "Aggregate":
		e, perr := parseAggregateEntity(parseData, src)
		if perr != nil {
			l.recordParseRefusal(src, parseData, local, perr)
			return
		}
		key := entityIndexKey(e.Metadata.Name, e.Metadata.Version)
		claimShellIdentity(l, l.aggregates, "Aggregate", key, e, src, parseData, dir,
			func() {
				l.origins[entityBytesKey("Aggregate", key)] = foldedOrigin(src, slot, "", manifestDigest)
				l.retainEntityBytes(entityBytesKey("Aggregate", key), rawBytes)
			},
			func() error { return fmt.Errorf("duplicate aggregate name %q; this file is shadowed", e.Metadata.Name) })
	case "MappingLibrary":
		e, perr := parseMappingLibraryEntity(parseData, src)
		if perr != nil {
			l.recordParseRefusal(src, parseData, local, perr)
			return
		}
		claimShellLibrary(l, l.mappingLibraryVersions, "MappingLibrary", e, mappingLibraryMeta, src, parseData, rawBytes,
			foldedOrigin(src, slot, "", manifestDigest), dir)
	case "WorkloadLibrary":
		e, perr := parseWorkloadLibraryEntity(parseData, src)
		if perr != nil {
			l.recordParseRefusal(src, parseData, local, perr)
			return
		}
		claimShellLibrary(l, l.workloadLibraryVersions, "WorkloadLibrary", e, workloadLibraryMeta, src, parseData, rawBytes,
			foldedOrigin(src, slot, "", manifestDigest), dir)
	case "ArtifactLibrary":
		e, perr := parseArtifactLibraryEntity(parseData, src)
		if perr != nil {
			l.recordParseRefusal(src, parseData, local, perr)
			return
		}
		claimShellLibrary(l, l.artifactLibraryVersions, "ArtifactLibrary", e, artifactLibraryMeta, src, parseData, rawBytes,
			foldedOrigin(src, slot, "", manifestDigest), dir)
	case "Plugin":
		e, perr := parsePluginEntity(parseData, src)
		if perr != nil {
			l.recordParseRefusal(src, parseData, local, perr)
			return
		}
		key := entityIndexKey(e.Coordinate(), e.Metadata.Version)
		claimShellIdentity(l, l.plugins, "Plugin", key, e, src, parseData, dir,
			func() {
				l.retainEntityBytes(entityBytesKey("Plugin", key), rawBytes)
				l.origins[entityBytesKey("Plugin", key)] = foldedOrigin(src, slot, "", manifestDigest)
			},
			func() error { return fmt.Errorf("duplicate wasm plugin identity %q; this file is shadowed", key) })
	}
}

// noCatalogDirectory is the directory position of an entry read from a pinned
// cache slot rather than from a catalog directory.
const noCatalogDirectory = -1

// claimShellIdentity folds value into claimed under key, first-win, and records
// which catalog directory's file claimed the identity (shellClaims). onWin runs
// for the entry that claims it; a later entry declaring the same identity is
// handed to recordShellDuplicate with the refusal duplicate describes, built only
// when there is one.
func claimShellIdentity[V any](l *LazyLookup, claimed map[string]V, kind, key string, value V, src string, data []byte, dir int, onWin func(), duplicate func() error) {
	claim := entityBytesKey(kind, key)
	foldFirstWin(claimed, key, value,
		func() {
			l.shellClaims[claim] = dir
			onWin()
		},
		func() { l.recordShellDuplicate(src, data, dir, claim, duplicate()) })
}

// claimShellLibrary is claimShellIdentity for a library, whose identity is its
// name and version and whose precedence across sources is by name. The sources are
// the catalog directories in their listed order, then the pinned content cache, and
// the first of them to place any version of a library name owns the name.
//
// A library whose name a different source owns is not placed, whatever its
// version: it is handed to recordShellDuplicate as a duplicate of the copy that
// source holds — under the same identity where it holds one — so a later catalog
// directory's copy is announced as shadowed and a pinned slot's is recorded as a
// refusal, as a duplicate identity is. A library whose name no source owns yet, or
// whose name its own source owns, is claimed under its identity through
// claimShellIdentity: the versions one source holds coexist, and the same identity
// twice in one source is that source's duplicate. The library claimed keeps rawBytes
// as its bytes and origin as the record of where it was read from.
//
// value's name and version are read through meta. data is the document the
// library was parsed from, and src and dir are as foldRecipeShellEntity takes them.
func claimShellLibrary[V any](l *LazyLookup, claimed map[string]V, kind string, value V, meta func(V) (string, string),
	src string, data, rawBytes []byte, origin entityOrigin, dir int) {
	name, version := meta(value)
	key := entityIndexKey(name, version)
	duplicate := func() error {
		label := strings.ToLower(strings.TrimSuffix(kind, "Library")) + " library"
		return fmt.Errorf("duplicate %s name %q; this file's %q is shadowed", label, name, key)
	}
	if held, ok := heldLibraryCopy(claimed, key, name, meta); ok {
		if claim := entityBytesKey(kind, held); l.shellClaims[claim] != dir {
			l.recordShellDuplicate(src, data, dir, claim, duplicate())
			return
		}
	}
	claimShellIdentity(l, claimed, kind, key, value, src, data, dir,
		func() {
			l.retainEntityBytes(entityBytesKey(kind, key), rawBytes)
			l.origins[entityBytesKey(kind, key)] = origin
		},
		duplicate)
}

// heldLibraryCopy returns the key of a copy of the library name that claimed
// holds: key itself where claimed holds it, and otherwise the lowest key held under
// name, so the answer never depends on map order. It reports false where claimed
// holds no version of name.
func heldLibraryCopy[V any](claimed map[string]V, key, name string, meta func(V) (string, string)) (string, bool) {
	if _, ok := claimed[key]; ok {
		return key, true
	}
	held, found := "", false
	for k, v := range claimed {
		if n, _ := meta(v); n == name && (!found || k < held) {
			held, found = k, true
		}
	}
	return held, found
}

// recordShellDuplicate reports the file src, whose document data declares an
// identity the enumeration had already placed under claim — or, for a library, a
// name another source owns, claim being that source's copy (claimShellLibrary).
// dir is the position of that file's catalog directory, noCatalogDirectory for a
// pinned cache slot, and shellClaims says which directory placed the identity.
//
// Where an EARLIER catalog directory placed the identity, the file is shadowed:
// catalog directories are a first-win precedence stack, so the override is one
// the workspace asked for, and the identity is held — by the earlier directory's
// file. It is announced, so the override is never silent, and it is never
// recorded as a refusal, because a refusal is read as "the catalog holds nothing
// under this identity", which would be false. The whole-catalog load draws the
// same line, recording a cross-directory duplicate as a shadow.
//
// Anywhere else — two files of one directory, or a pinned slot meeting an
// identity already placed — the duplicate is a refusal, as the whole-catalog load
// refuses two files of one directory claiming one identity. Two files of one
// directory are recorded with that load's own refusal for the second of them
// (duplicateLoadRefusal); a pinned slot has no counterpart there and is recorded
// with duplicate. Either way the warning line reads duplicate, unchanged.
func (l *LazyLookup) recordShellDuplicate(src string, data []byte, dir int, claim string, duplicate error) {
	claimedBy := l.shellClaims[claim]
	if dir != noCatalogDirectory && claimedBy != noCatalogDirectory && dir != claimedBy {
		l.announceSkip(src, duplicate)
		return
	}
	reason := duplicate
	if dir != noCatalogDirectory && claimedBy == dir {
		if winner, ok := l.origins[claim].authoredDocument(); ok {
			reason = refusalOr(duplicateLoadRefusal(l.workspaceRoot, l.entityBytes[claim], winner, data, src), duplicate)
		}
	}
	if _, already := l.recipeSkips[src]; !already {
		l.announceSkip(src, duplicate)
	}
	l.recordRefusal(src, reason)
}

// recordParseRefusal records a document that failed to parse. A catalog-directory
// document (local) is recorded with the refusal the whole-catalog load records for
// it, which is the error a build's annotation reports it with; a pinned slot's
// document has no counterpart in that load and is recorded with the error its own
// parse raised. The warning line is the parse error either way, unchanged by
// which refusal is recorded.
func (l *LazyLookup) recordParseRefusal(src string, data []byte, local bool, perr error) {
	reason := perr
	if local {
		reason = refusalOr(loadRefusal(l.workspaceRoot, data, src), perr)
	}
	if _, already := l.recipeSkips[src]; !already {
		l.announceSkip(src, perr)
	}
	l.recordRefusal(src, reason)
}

// loadRefusal is the refusal the whole-catalog load records for the
// catalog-directory document read from path: the error indexFile returns for that
// document on its own, or nil where the load would index it — a document that is
// no catalog entity at all among them. It is the one home of what a refused
// catalog-directory document is recorded as, so a lazy walk refusing or unable to
// index a document records it exactly as the load a build annotates from does,
// rather than in its own words for the same failure.
//
// The load meant is the tolerant one a build annotates from, so a document whose
// header does not unmarshal is refused here exactly where that load records it:
// where its text declares the Aggrega envelope, and nowhere else.
//
// The document is read alone, so a duplicate identity is not judged here;
// duplicateLoadRefusal is the counterpart for two documents of one directory.
func loadRefusal(workspaceRoot string, data []byte, path string) error {
	return newPassOneCatalog(workspaceRoot).tolerantIndexFile(data, path)
}

// duplicateLoadRefusal is the refusal the whole-catalog load records for the
// document read from path when winner, read from winnerPath in the same catalog
// directory, already declares its identity: the error indexFile returns for the
// second of the two, indexed after the first. It is nil where that load would
// not refuse the pair, including where it would refuse winner itself.
func duplicateLoadRefusal(workspaceRoot string, winner []byte, winnerPath string, data []byte, path string) error {
	c := newPassOneCatalog(workspaceRoot)
	if c.indexFile(winner, winnerPath) != nil {
		return nil
	}
	return c.indexFile(data, path)
}

// refusalOr is refusal, or fallback where refusal is nil. It serves a site that
// has already met a failure of its own: the load's refusal is what it records,
// and its own error remains the record should the load index the document after
// all, so a refused document is never recorded with no reason.
func refusalOr(refusal, fallback error) error {
	if refusal != nil {
		return refusal
	}
	return fallback
}

// foldPinnedCacheEntities folds every lockfile-pinned Tier-2 cache slot whose kind
// is in allowed into the enumerated maps, under the SAME verify-on-read / pin
// discipline the Component cascade uses (tier2ReadVerifiedWithManifest). The pin set (SetPins) is
// the lockfile's (kind, URI)→pin map; the cache is keyed by kind and URI, not walkable
// like the Tier-1 dirs, so enumeration is pin-driven. Bundled slots are tar.gz archives:
// the bundle is unwrapped to parse the entity YAML, but the WHOLE bundle blob is
// retained as entityBytes so the pinned digest covers the bundle (parity with the
// cache→catalog bridge). A Recipe's or FeatureRecipe's slot is also laid out from
// that verified blob and parsed at its document's place in the layout, so the
// files it carries are read from what was published (foldRecipeShellEntity).
// Deterministic: pins are visited in PinKey.Less order, so first-wins shadowing
// among pinned duplicates is stable across runs.
//
// # Two skips, and only one of them is silent
//
// A pinned slot that is absent, drifted, or unreadable is skipped without a
// diagnostic, and each of those three has its own reason to stay quiet: an absent
// slot is the ordinary state of a pin resolved at Tier-1, a drift is already
// reported by the closure-level lockfile verify on the same request, and an
// unreadable slot leaves nothing to report about. An entity the build actually
// needs that goes missing this way surfaces as a loud halt at the guard layer.
//
// A slot that is present, held to its manifest, and then cannot be unwrapped is a
// different outcome and is RECORDED. The artifact is there and is the bytes the
// manifest names; what failed is reading an entity out of it — which is also what
// the pin's digest is taken over, so the verified read itself reports it. Left
// silent it is indistinguishable from the entity never having been pinned, which
// is a claim about the lockfile rather than about the artifact — so it is skipped
// through the same channel every other unindexable document uses, keyed by the
// pinned reference, and reaches a caller through SkippedEntities.
func (l *LazyLookup) foldPinnedCacheEntities(allowed map[string]bool) {
	for _, key := range l.pins.sortedKeys() {
		l.foldPinnedSlot(key, l.pins[key], allowed)
	}
}

// foldPinnedSlot folds the one cache slot pin names for uri, when its kind is in
// allowed, under the discipline foldPinnedCacheEntities states for the whole pin
// set. It is the single reading of a pinned slot into this view's enumerated maps:
// the pin-set fold runs it for every pin, and HoldResolvedLibrary runs it for the
// one library a dependency resolution has just resolved.
func (l *LazyLookup) foldPinnedSlot(key PinKey, pin Pin, allowed map[string]bool) {
	uri := key.URI
	label := pinnedSlotLabel(key)
	// A bare-URI pin (a sub-aggregate / library referenced by bare name, pinned
	// with a separate ResolvedVersion) addresses its versioned cache slot via
	// versionedSlotURI — the same key the cache→catalog bridge reads.
	slotURI := versionedSlotURI(uri, pin.ResolvedVersion)
	blob, manifest, err := tier2ReadVerifiedWithManifest(l.workspaceRoot, l.cacheDir, key.Kind, slotURI, pin.Digest, pin.ManifestDigest)
	if err != nil {
		if unwrapRefusal(err) {
			l.recordRecipeSkip(label, err)
		}
		return
	}
	// The manifest the read just held the bytes to, recorded with the entity so a
	// closure walk reports it as every other read of the content cache reports the
	// manifest it held — derived from the bytes on disk rather than carried in from
	// the pin.
	manifestDigest := contentDigest(manifest)
	// The verified read above succeeded through this same derivation, so the slot
	// is there; an empty one would fold a pinned entity as a catalog-directory
	// file, which is why the case is skipped rather than passed on.
	slot, _, ok, serr := tier2Slot(l.workspaceRoot, l.cacheDir, key.Kind, slotURI)
	if serr != nil || !ok {
		return
	}
	parseData, uerr := oci.EntityYAML(blob)
	if uerr != nil {
		l.recordRecipeSkip(label, uerr)
		return
	}
	l.pinnedDocuments[label] = parseData
	kind := peekEntityKind(parseData)
	if !allowed[kind] {
		return
	}
	if kind == "SchemaLibrary" {
		l.foldPinnedSchemaLibrary(parseData, blob, label, slot, manifestDigest)
		return
	}
	l.foldRecipeShellEntity(kind, parseData, blob, label, slot, manifestDigest, noCatalogDirectory)
}

// pinnedSlotLabel is the label a pinned cache slot is read and refused under: the
// pinned reference, which is the term a reader wrote in the lockfile rather than a
// cache path nobody authored, and the kind it is pinned as — so two slots of one
// reference kept under two kinds are recorded, warned about and reported apart.
// It is the one spelling of that label; every reader of a pinned slot takes it here.
func pinnedSlotLabel(key PinKey) string {
	kind := key.Kind
	if key.Executable {
		kind += " executable"
	}
	return "lockfile-pinned:" + key.URI + " (" + kind + ")"
}

// unwrapRefusal reports whether err is one of the refusals reading an entity out
// of published bytes gives: an archive that does not unpack, or one whose root
// carries no entity document or more than one.
func unwrapRefusal(err error) bool {
	return errors.Is(err, oci.ErrBundleUnreadable()) ||
		errors.Is(err, oci.ErrBundleNoEntityDocument()) ||
		errors.Is(err, oci.ErrBundleAmbiguousEntityDocument())
}

// contentAnchor returns the path a Recipe's or FeatureRecipe's parse anchors the
// entity's content paths at: src itself for a catalog-directory file, which slot
// is empty for, and otherwise the entity's document in the layout of the slot's
// verified artifact, rebuilt from rawBytes by unpackEntitySlot.
func contentAnchor(workspaceRoot, cacheDir, src, slot string, rawBytes []byte) (string, error) {
	if slot == "" {
		return src, nil
	}
	path, _, err := unpackEntitySlot(workspaceRoot, cacheDir, slot, rawBytes)
	return path, err
}

// foldPinnedSchemaLibrary folds one lockfile-pinned SchemaLibrary cache slot into
// l.schemaLibraryVersions through the claim every library kind shares
// (claimShellLibrary), as the pinned cache: a library name a catalog directory
// holds stays that directory's, and the slot is recorded as a pinned duplicate.
// Mirrors the SchemaLibrary arm of buildSchemaLibraries' Tier-1 walk; the raw bytes
// are retained for digest fidelity, and the library placed is recorded as read from
// slot under the label src, held to the manifest manifestDigest names, so it is
// answered as cache-served rather than as authored in a catalog directory.
func (l *LazyLookup) foldPinnedSchemaLibrary(parseData, rawBytes []byte, src, slot, manifestDigest string) {
	lib, perr := parseSchemaLibraryEntity(parseData, src)
	if perr != nil {
		l.recordRefusal(src, perr)
		return
	}
	claimShellLibrary(l, l.schemaLibraryVersions, "SchemaLibrary", lib, schemaLibraryMeta, src, parseData, rawBytes,
		foldedOrigin(src, slot, "", manifestDigest), noCatalogDirectory)
}

// recordRecipeSkip emits the one-line tolerance warning and records the reason.
//
// The key is where the refused document was read from, because a document that
// could not be parsed has no reliable identity to key on: a file path for a
// catalog-directory document, and the pinned reference for a lockfile-pinned
// cache slot, which is not a file anyone authored. SkippedEntities recovers what
// identity it can from each: from the file, or for a pinned slot from the
// document the slot unwrapped to.
//
// One source is warned about once. The pinned-slot fold runs from two builders
// over two different kind sets, and a slot refused before its kind can be read is
// refused by both — so a reader would meet one artifact's failure twice while the
// record held the single entry it always held. The record is the thing that
// matters and is written unconditionally; the warning follows it.
func (l *LazyLookup) recordRecipeSkip(source string, err error) {
	if _, already := l.recipeSkips[source]; !already {
		l.announceSkip(source, err)
	}
	l.recordRefusal(source, err)
}

// announceSkip is the one-line tolerance warning for a file the recipe-shell
// enumeration did not place, whether it was refused or shadowed.
func (l *LazyLookup) announceSkip(source string, err error) {
	l.announce(fmt.Sprintf("  recipe: %s skipped: %s\n", source, err.Error()))
}

// recordShadowedComponent emits the one-line first-win notice when a later
// catalog directory re-declares a Component/Feature identity an earlier
// directory already claimed. First-win precedence keeps the earlier occurrence;
// the shadowed path is reported so the override is never silent. Written to the
// view's notice writer only, mirroring the recipe-shell skip diagnostic's form.
func (l *LazyLookup) recordShadowedComponent(kind, name, path string) {
	l.announce(fmt.Sprintf("  catalog: %s %q at %s is shadowed (first-win precedence)\n", kind, name, path))
}

// announce writes one notice line to the view's notice writer unless this view
// has already written it (announced). Every notice about a file the view did not
// place is written through here, so none is repeated by a walk that runs again.
// A line a probe meets is not marked as written, since a probe writes none
// (writeNotice), so the read that writes it later is not taken for a repeat.
func (l *LazyLookup) announce(line string) {
	if l.dropsNotices() {
		return
	}
	if _, done := l.announced[line]; done {
		return
	}
	l.announced[line] = struct{}{}
	l.writeNotice(line)
}

// recipeCatalog returns the cached *Catalog shell over the tolerantly-enumerated
// recipe / FeatureRecipe / Aggregate maps. The shell holds only the fields the
// matcher methods read, so RecipeLookupWithManifest, VerifyRecipeResolution, and
// SubAggregateLoader run verbatim against the lazy set. Built on first call;
// nil-and-rebuilt after Reset so an edited workspace re-walks.
//
// It builds under a background context, which nothing withdraws, so it always
// answers a shell. A caller holding a context uses recipeCatalogContext.
func (l *LazyLookup) recipeCatalog() *Catalog {
	shell, _ := l.recipeCatalogContext(context.Background())
	return shell
}

// recipeCatalogContext is recipeCatalog under the caller's context. A ctx
// withdrawn while either walk the shell is built from runs stops that walk, and
// the withdrawal is returned with no shell: the shell is never built over a walk
// that did not reach its end.
func (l *LazyLookup) recipeCatalogContext(ctx context.Context) (*Catalog, error) {
	if l.recipeCat != nil {
		return l.recipeCat, nil
	}
	if err := l.buildRecipeIndexContext(ctx); err != nil {
		return nil, err
	}
	if _, stopped := l.buildSchemaLibrariesContext(ctx); stopped != nil {
		return nil, stopped
	}
	l.recipeCat = &Catalog{
		Recipes:                 l.recipes,
		FeatureRecipes:          l.featureRecipes,
		Aggregates:              l.aggregates,
		SchemaLibraryVersions:   l.schemaLibraryVersions,
		MappingLibraryVersions:  l.mappingLibraryVersions,
		WorkloadLibraryVersions: l.workloadLibraryVersions,
		ArtifactLibraryVersions: l.artifactLibraryVersions,
		Plugins:                 l.plugins,
		entityBytes:             l.entityBytes,
		// The one record of where each enumerated entity came from, under the same
		// kind-namespaced identity the eager load claims each entity under — so the
		// shell answers "which file declared this entity", "what are its content
		// paths anchored at", "which tier served it" and "what source does a
		// flattened Aggregate record" from the fold that placed the entity, rather
		// than from records kept beside it and free to disagree. The shell carries no
		// pathByIdentity or aggregateSources of its own: every entity it indexes has
		// a record here.
		origins: l.origins,
		// The pins the same walk recorded, keyed by each entity's authored document,
		// so the shell answers "what was recorded for this entity" from the reading
		// that resolved it rather than from a second one free to disagree. An entity
		// read from a pinned slot is absent here: its slot is a label naming a pin,
		// and a lock sits beside a document.
		recordedPins: l.recordedPins,
		// The locks a reporting run would leave, so an entity row the shell takes
		// is the one the view takes of the same entity.
		unwrittenLocks: l.unwrittenLocks,
		workspaceRoot:  l.workspaceRoot,
		// The lazy backing is the production build/pull resolution path, so it
		// resolves core providers from the binary's embedded set (embedded-wins).
		resolveEmbeddedProviders: true,
		// With no catalog directory, every Recipe and FeatureRecipe the shell holds is
		// one the lockfile pins, so a search over its sets is a search over the pins.
		recipeSetsFromPinsAlone: len(l.catalogDirs) == 0,
		// The shell indexes no Component: the lazy view resolves those through its
		// tiered cascade, so a Component read on the shell halts instead of answering
		// as if none existed.
		componentsNotLoaded: true,
	}
	return l.recipeCat, nil
}

// DefaultLibraries returns, for every library name this view holds on each of the
// four library kinds, the one version a bare reference to the name selects. It is
// the reading for a closure resolved without its library axes, and for a surface
// no Release is in play on. It builds the enumerations the four kinds live in on
// first call.
func (l *LazyLookup) DefaultLibraries() LibrarySet {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.buildSchemaLibraries()
	l.buildRecipeIndex()
	return LibrarySet{
		Schemas:   l.defaultSchemaLibraries(),
		Mappings:  defaultLibrarySelection(l.mappingLibraryVersions, mappingLibraryMeta),
		Workloads: defaultLibrarySelection(l.workloadLibraryVersions, workloadLibraryMeta),
		Artifacts: defaultLibrarySelection(l.artifactLibraryVersions, artifactLibraryMeta),
	}
}

// ClosureLibraries returns the libraries a Release's dependency closure resolved,
// on each of the four library kinds, keyed by library name: for every library the
// closure resolved, exactly the version it resolved, never the version a bare
// reference to the name would select. A resolved library this view does not hold
// at that version is absent from the set, so the reader that needs it reports it
// missing instead of reading another version. cl names libraries only where it
// was resolved with its library axes or built from a lockfile's library rows; a
// reader holding neither reads DefaultLibraries. It builds the enumerations the
// four kinds live in on first call.
func (l *LazyLookup) ClosureLibraries(cl closure.Closure) LibrarySet {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closureLibrariesLocked(cl)
}

// closureLibrariesLocked is ClosureLibraries for a caller already holding the lock.
func (l *LazyLookup) closureLibrariesLocked(cl closure.Closure) LibrarySet {
	_ = l.buildSchemaLibraries()
	l.buildRecipeIndex()
	return LibrarySet{
		Schemas:   closureLibrarySelection(l.schemaLibraryVersions, cl.SchemaLibraries),
		Mappings:  closureLibrarySelection(l.mappingLibraryVersions, cl.MappingLibraries),
		Workloads: closureLibrarySelection(l.workloadLibraryVersions, cl.WorkloadLibraries),
		Artifacts: closureLibrarySelection(l.artifactLibraryVersions, cl.ArtifactLibraries),
	}
}

// RecordedPins returns the content pins in force for every pin-bearing entity
// the lazy enumeration reached, keyed by the document each was read from — the
// render's input for comparing what a build acquired against what the resolution
// recorded. Triggers the recipe-shell enumeration on first call.
//
// It answers through the recipe-catalog shell rather than from the backing's own
// map, so the lazy and eager views expose one reading of the same fact.
func (l *LazyLookup) RecordedPins() recipepin.Lookup {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().RecordedPins()
}

// RecipeLookupWithManifest exposes the catalog matcher's Manifest-aware recipe
// resolution over the lazily-enumerated recipe set. Resolution is mapping-only:
// the Manifest mapping tiers resolve by URI (point-lookup); an unmapped instance
// is a miss — the catalog never chooses a recipe by spec.implements.
func (l *LazyLookup) RecipeLookupWithManifest(manifest *types.Manifest) renderer.RecipeLookup {
	l.mu.Lock()
	defer l.mu.Unlock()
	lookup := l.recipeCatalog().RecipeLookupWithManifest(manifest)
	// The recipe shell holds no Component index, so this lookup answers.
	lookup.ComponentDocument = l.componentDocument
	return lookup
}

// componentDocument reports the file the Component of this identity was read
// from, and whether one is recorded.
func (l *LazyLookup) componentDocument(component types.Component) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buildComponentIndex()
	entry, found := l.componentIndex[entityIndexKey(component.Metadata.Name, component.Metadata.Version)]
	if !found || entry.path == "" {
		return "", false
	}
	return entry.path, true
}

// ResolutionFindings runs the shared resolution-completeness producer over the
// tolerantly-enumerated (complete) recipe set, returning one error per instance
// that does not resolve through an explicit Manifest mapping. The serve daemon
// maps these to resilient diagnostics; the slice is identical to the CLI build's
// halt input (VerifyRecipeResolution joins it), so both surfaces enumerate pin
// candidates by the same logic over the same complete recipe set.
//
// A feature type naming no version has its candidates enumerated at the version
// this lookup's own Feature resolution selects for it: the recipe shell holds no
// Feature index, so the resolution is handed to it rather than read off it.
func (l *LazyLookup) ResolutionFindings(manifest *types.Manifest, graph *types.IRGraph) []error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().resolutionFindings(manifest, graph, l.feature)
}

// SubAggregateLoader exposes the catalog's sub-aggregate loader over the lazily-
// enumerated Aggregate set. A referenced sub-aggregate that is absent (or was
// skipped as broken) is a fatal graph-construction failure, exactly as eager.
func (l *LazyLookup) SubAggregateLoader() topology.SubAggregateLoader {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().SubAggregateLoader()
}

// AggregateLookup exposes the catalog's Release-triad aggregate resolver over the
// lazily-enumerated (Tier-1 + pinned Tier-2) Aggregate set, so a build's top-level
// aggregate resolves from the closure directly — no cache→catalog bridge. A
// registry-published top-level resolves through the pinned Tier-2 enumeration the
// same way a local one resolves through Tier-1.
func (l *LazyLookup) AggregateLookup() resolver.AggregateLookup {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().AggregateLookup()
}

// VerifyManifestImplementsConsistency runs the catalog's manifest-implements
// consistency gate (each mapped type resolves to a recipe whose spec.implements
// matches, directly or through a base the mapped type extends) over the
// lazily-enumerated recipe set, reading the closure rather than a bridged eager
// catalog, and returns one finding per inconsistent mapping.
//
// It returns findings rather than a joined error because the verdict is a
// caller's to reach: a surface that produces a deployable artifact halts on a
// finding, while a surface that reports on a document enumerates it alongside its
// other findings. A gate that could only fail would force the reporting surfaces
// to choose between staying silent and replacing their whole report with one
// line.
//
// The ancestry resolver is this view's own, NOT the recipe shell's. The shell
// carries recipes and libraries but no Component index, so the shell's own
// resolver would find no ancestry and the gate would refuse every mapping onto a
// base's Recipe — silently, and only on this path.
//
// The recipe set is enumerated on first need by walking the catalog directories,
// and that walk runs under ctx. A ctx withdrawn before the walk reaches its end
// stops it and is returned as the error, with no findings: a mapping is never
// judged against part of the set. The findings are the verdict's; the error is
// only ever the withdrawal.
func (l *LazyLookup) VerifyManifestImplementsConsistency(ctx context.Context, manifest *types.Manifest, manifestPath string) ([]error, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	shell, err := l.recipeCatalogContext(ctx)
	if err != nil {
		return nil, err
	}
	return shell.VerifyManifestImplementsConsistency(manifest, manifestPath, l.componentAncestry), nil
}

// AssertManifestImplementsConsistency joins the findings
// VerifyManifestImplementsConsistency produces into a single error, nil when
// every mapping is consistent. It is the halt form for a caller that reaches its
// verdict from the gate alone; a caller that carries the findings onward reads
// them from the verify form instead. The two share one producer, so a halting and
// a reporting surface can never come to disagree about which mappings are
// inconsistent. A withdrawal of ctx the verify form returns is returned as it is.
func (l *LazyLookup) AssertManifestImplementsConsistency(ctx context.Context, manifest *types.Manifest, manifestPath string) error {
	findings, err := l.VerifyManifestImplementsConsistency(ctx, manifest, manifestPath)
	if err != nil {
		return err
	}
	return errors.Join(findings...)
}

// componentAncestry is this view's ComponentAncestryResolver: it walks the
// extends chain over this view's local copies of its Components — the
// catalog-directory index and a cache slot a pin vouches for — and never asks a
// registry, whatever puller the view was built with. The mapping-consistency gate
// it serves runs before any dependency is resolved, and reads only what is
// already on this machine, as the gate over a whole-catalog load reads only that
// load: so a pull, whose view carries the network puller, judges its mapping
// table without reaching out, and a mapped type whose base is known only to a
// registry is judged as the whole-catalog gate judges it.
//
// The walk reads the RAW cascade rather than the extends-merged accessor, for two
// reasons. Ancestry is a property of the authored extends links, and the merge
// preserves those unchanged, so the raw entity answers the question exactly as
// the merged one would. And the merged accessor resolves each ancestor by running
// the merge on it, so a circular chain would recurse back through the merge
// instead of terminating on the chain walk's own visited set — this surface runs
// before graph construction, early enough to be the first reader of a malformed
// chain, so it reports the cycle rather than exhausting the stack on it.
//
// Lock-free by contract, like the other internal cascade readers: the exported
// verify form above already holds l.mu when it hands this method over, and the
// assert form reaches the cascade only through it, so both entries arrive here
// under the lock.
func (l *LazyLookup) componentAncestry(componentType string) ([]string, error) {
	return componentAncestryOver(componentType, l.localComponent, l.localComponentVersion)
}

// lockedComponentAncestry is componentAncestry for a reader that does not hold
// l.mu: the resolver AsCatalogLookupContext hands to a compilation, whose rules
// ask it long after the view was taken and outside every entry that locks. It
// takes the lock and walks the same chain, so the gate and those rules read one
// walk.
func (l *LazyLookup) lockedComponentAncestry(componentType string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.componentAncestry(componentType)
}

// localComponentVersion is the version select over this view's catalog-directory
// Component index, the index localComponent reads first. It answers why a
// reference that index holds under its name did not resolve, for the ancestry
// walk's report; it resolves nothing itself.
func (l *LazyLookup) localComponentVersion(uri string) (string, bool, error) {
	l.buildComponentIndex()
	return selectEntityVersion(l.componentIndex, uri, indexedDocumentMeta)
}

// localFeatureVersion is localComponentVersion over this view's catalog-directory
// Feature index.
func (l *LazyLookup) localFeatureVersion(uri string) (string, bool, error) {
	l.buildFeatureIndex()
	return selectEntityVersion(l.featureIndex, uri, indexedDocumentMeta)
}

// VerifyRecipeResolution exposes the build-side resolution-completeness halt (the
// joined form of ResolutionFindings) over the lazily-enumerated recipe set, so the
// build's pre-render gate reads the closure's complete recipe enumeration.
func (l *LazyLookup) VerifyRecipeResolution(manifest *types.Manifest, graph *types.IRGraph) error {
	return errors.Join(l.ResolutionFindings(manifest, graph)...)
}

// RecipeByURI / FeatureRecipeByURI resolve a recipe / feature-recipe by its
// catalog URI over the lazily-enumerated (Tier-1 + pinned Tier-2) recipe set, for
// the closure-library discovery's mapping-consumer scan.
func (l *LazyLookup) RecipeByURI(uri string) (types.Recipe, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().RecipeByURI(uri)
}

func (l *LazyLookup) FeatureRecipeByURI(uri string) (types.FeatureRecipe, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().FeatureRecipeByURI(uri)
}

// PluginByURI resolves a Plugin entity by its catalog URI over the
// lazily-enumerated (Tier-1 + pinned Tier-2) set. It delegates to the same
// *Catalog matcher the eager backing uses (via the recipeCatalog() shell), so the
// two backings resolve identically — no per-backing matcher.
func (l *LazyLookup) PluginByURI(uri string) (types.Plugin, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().PluginByURI(uri)
}

// PluginFromCacheByURI resolves a Plugin entity from the Tier-2 content cache by
// its entity URI WITHOUT a lockfile pin — the cache-not-pin read a verdict socket
// (policy / linter) uses. A verdict-socket plugin is cached at pull but never
// pinned or drift-gated, so it is absent from the lockfile pin set and the
// pin-driven Tier-2 fold does not surface it; this reads its cache slot directly.
//
// The chain is: entity slot (uri, version) → cached OCI manifest (the root of
// trust) → verify the config blob against the manifest → parse the entity → the
// .wasm layer's content digest from the manifest (the key the artifact cache slot
// is addressed by). It returns the parsed entity and that .wasm content digest.
// ok is false on a clean cache miss (an unset cache dir, an unversioned URI, or an
// absent slot / manifest); a non-nil error is a manifest-verification or parse
// failure that must halt rather than fall through.
//
// It is CachedPluginByURI with the manifest's digest dropped, for the callers that
// take a read of this shape as a function value.
func (l *LazyLookup) PluginFromCacheByURI(uri string) (types.Plugin, string, bool, error) {
	read, ok, err := l.CachedPluginByURI(uri)
	return read.Entity, read.WasmDigest, ok, err
}

// CachedPlugin is what one cache-not-pin read of a Plugin entity reports: the
// parsed entity, the content digest of its .wasm layer, and the digest of the
// manifest the read held the entity to — the manifest a signature on the plugin
// was made for, since the entity and its .wasm are published under that one
// manifest.
type CachedPlugin struct {
	Entity         types.Plugin
	WasmDigest     string
	ManifestDigest string
}

// CachedPluginByURI is the read PluginFromCacheByURI describes, reporting as well
// the digest of the manifest it held the entity to. The digest is derived from the
// manifest bytes the read held, never from a record, so it names the artifact the
// read actually served.
func (l *LazyLookup) CachedPluginByURI(uri string) (CachedPlugin, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cacheDir == "" {
		return CachedPlugin{}, false, nil
	}
	_, version, hasV := resolver.SplitVersionedURI(uri)
	if !hasV || version == "" {
		return CachedPlugin{}, false, nil
	}
	entityBytes, err := oci.ReadCached(l.workspaceRoot, l.cacheDir, pluginKind, uri, version)
	if err != nil {
		if errors.Is(err, oci.ErrFetchNotFound()) {
			return CachedPlugin{}, false, nil
		}
		return CachedPlugin{}, false, fmt.Errorf("catalog: read cached plugin entity %s: %w", uri, err)
	}
	manifestBytes, merr := persistedManifest(l.workspaceRoot, l.cacheDir, pluginKind, uri, version)
	if merr != nil {
		// A content blob with no persisted manifest is an incomplete slot (the rule
		// persistedManifest decides for every cache reader); it is a miss, so the
		// caller surfaces the pull-first remediation rather than trusting a
		// half-populated slot.
		if errors.Is(merr, oci.ErrFetchNotFound()) {
			return CachedPlugin{}, false, nil
		}
		return CachedPlugin{}, false, fmt.Errorf("catalog: cached plugin entity %s: %w", uri, merr)
	}
	// Manifest root of trust: the cached entity (the manifest's CONFIG blob) is
	// trusted only against the descriptor the manifest commits to.
	if err := oci.VerifyConfigAgainstManifest(manifestBytes, entityBytes); err != nil {
		return CachedPlugin{}, false, fmt.Errorf("catalog: cached plugin entity %s: %w", uri, err)
	}
	entity, perr := parsePluginEntity(entityBytes, "cache:"+uri)
	if perr != nil {
		return CachedPlugin{}, false, fmt.Errorf("catalog: parse cached plugin entity %s: %w", uri, perr)
	}
	wasmDigest, werr := oci.PluginWasmLayerDigest(manifestBytes)
	if werr != nil {
		return CachedPlugin{}, false, fmt.Errorf("catalog: cached plugin manifest %s: %w", uri, werr)
	}
	return CachedPlugin{Entity: entity, WasmDigest: wasmDigest, ManifestDigest: contentDigest(manifestBytes)}, true, nil
}

// ProviderPluginByName resolves a provider binding (bare name or version-pinned
// form) to the provider-rendering Plugin entity serving it (via its
// targets and version constraint) over the lazily-enumerated
// (Tier-1 + pinned Tier-2) Plugin set. It delegates to the same *Catalog matcher
// the eager backing uses (via the recipeCatalog() shell), so the two backings
// resolve identically — no per-backing matcher.
func (l *LazyLookup) ProviderPluginByName(ref string) (types.Plugin, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().ProviderPluginByName(ref)
}

// ParserPluginForFormat resolves a source format to the parser Plugin
// advertising parse:<format> over the lazily-enumerated (Tier-1 + pinned Tier-2)
// Plugin set, so a socket that must parse a foreign artifact resolves the same
// format→parser binding from the lazy backing as the eager catalog does. It
// halts loudly on an unadvertised or ambiguous format.
func (l *LazyLookup) ParserPluginForFormat(format string) (types.Plugin, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().ParserPluginForFormat(format)
}

// ProviderPluginCandidates returns every provider-rendering Plugin serving the
// bare capability over the lazily-enumerated (Tier-1 + pinned Tier-2) Plugin
// set, sorted deterministically, for the ambiguity diagnostic and the interactive
// pull binding-helper. Delegates to the same *Catalog matcher the eager backing
// uses.
func (l *LazyLookup) ProviderPluginCandidates(target string) []types.Plugin {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().ProviderPluginCandidates(target)
}

// ProviderPluginForTarget resolves a capability to its provider-rendering
// Plugin entity honoring an explicit plugins.providers selection, over the
// lazily-enumerated (Tier-1 + pinned Tier-2) Plugin set. It delegates to the same
// *Catalog matcher the eager backing uses (via the recipeCatalog() shell), so the
// two backings resolve identically — no per-backing matcher. Pull passes the
// workspace-config bindings; build passes the lockfile-derived bindings.
func (l *LazyLookup) ProviderPluginForTarget(ref string, bindings map[string]string) (types.Plugin, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().ProviderPluginForTarget(ref, bindings)
}

// ProviderBindingFault judges one plugins.providers binding by its shape,
// whether or not a Recipe asks for its capability, over the lazily-enumerated
// (Tier-1 + pinned Tier-2) Plugin set overlaid with the embedded core providers —
// the set a build's provider resolution reads. It delegates to the same *Catalog
// judgement the eager backing uses, which is documented there.
func (l *LazyLookup) ProviderBindingFault(capability, uri string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().ProviderBindingFault(capability, uri)
}

// ClosureRecipeLoader exposes the source-descent recipe loader over the lazily-
// enumerated (Tier-1 + pinned Tier-2) recipe set, so pull's lock-time source
// descent loads a registry-resolved Recipe / FeatureRecipe from the pinned cache.
func (l *LazyLookup) ClosureRecipeLoader() closure.RecipeLoader {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recipeCatalog().ClosureRecipeLoader()
}

// SchemaLibrary / MappingLibrary / WorkloadLibrary / ArtifactLibrary read one
// library by reference over the lazily-walked (Tier-1 + pinned Tier-2) library
// sets — for the closure-library discovery's transitive body access and for a
// by-reference read such as an inspection or a hover. Of the versions held under
// the library's name, the reference selects one as written (selectLibrary): a bare
// name reads the highest, and a name with a version reads the version that floor
// selects. Returns ok=false when the name is not held, or held at no version the
// floor admits.
func (l *LazyLookup) SchemaLibrary(uri string) (types.SchemaLibrary, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.schemaLibraryLocked(uri)
}

func (l *LazyLookup) MappingLibrary(uri string) (types.MappingLibrary, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.mappingLibraryLocked(uri)
}

func (l *LazyLookup) WorkloadLibrary(uri string) (types.WorkloadLibrary, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.workloadLibraryLocked(uri)
}

func (l *LazyLookup) ArtifactLibrary(uri string) (types.ArtifactLibrary, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.artifactLibraryLocked(uri)
}

// defaultSchemaLibraries is the SchemaLibrary set this view has built, one version
// per name — the one a bare reference selects — for a reader that takes a
// name-keyed set. The caller holds the lock and has built the set.
func (l *LazyLookup) defaultSchemaLibraries() map[string]types.SchemaLibrary {
	return defaultLibrarySelection(l.schemaLibraryVersions, schemaLibraryMeta)
}

// schemaLibraryLocked, mappingLibraryLocked, workloadLibraryLocked and
// artifactLibraryLocked are the per-kind reads above for a caller already holding
// the lock: each builds the enumeration its kind lives in, then reads it.
func (l *LazyLookup) schemaLibraryLocked(uri string) (types.SchemaLibrary, bool) {
	_ = l.buildSchemaLibraries()
	lib, _, ok, _ := selectLibrary(l.schemaLibraryVersions, uri, schemaLibraryMeta)
	return lib, ok
}

func (l *LazyLookup) mappingLibraryLocked(uri string) (types.MappingLibrary, bool) {
	l.buildRecipeIndex()
	lib, _, ok, _ := selectLibrary(l.mappingLibraryVersions, uri, mappingLibraryMeta)
	return lib, ok
}

func (l *LazyLookup) workloadLibraryLocked(uri string) (types.WorkloadLibrary, bool) {
	l.buildRecipeIndex()
	lib, _, ok, _ := selectLibrary(l.workloadLibraryVersions, uri, workloadLibraryMeta)
	return lib, ok
}

func (l *LazyLookup) artifactLibraryLocked(uri string) (types.ArtifactLibrary, bool) {
	l.buildRecipeIndex()
	lib, _, ok, _ := selectLibrary(l.artifactLibraryVersions, uri, artifactLibraryMeta)
	return lib, ok
}

// libraryLocked reads, on axis, the library the reference uri selects, reporting
// its declared name and version, for a caller already holding the lock.
//
// This is the single place the axis set is bound to the per-kind reads above. A
// caller that instead reached for those reads directly would have to name each
// axis, and naming them is exactly how a caller comes to cover some and not
// others.
func (l *LazyLookup) libraryLocked(axis closure.LibraryAxis, uri string) (name, version string, ok bool) {
	switch axis.Kind {
	case "SchemaLibrary":
		lib, ok := l.schemaLibraryLocked(uri)
		return lib.Metadata.Name, lib.Metadata.Version, ok
	case "MappingLibrary":
		lib, ok := l.mappingLibraryLocked(uri)
		return lib.Metadata.Name, lib.Metadata.Version, ok
	case "WorkloadLibrary":
		lib, ok := l.workloadLibraryLocked(uri)
		return lib.Metadata.Name, lib.Metadata.Version, ok
	case "ArtifactLibrary":
		lib, ok := l.artifactLibraryLocked(uri)
		return lib.Metadata.Name, lib.Metadata.Version, ok
	}
	return "", "", false
}

// HoldResolvedLibrary makes a library that a dependency resolution has just
// resolved readable through this view, held to the version and content digest the
// resolution recorded, so the discovery can read the library's own body and find
// the libraries it references in turn. A library resolved from a catalog directory
// is in this view already; one resolved from the content cache or fetched from a
// registry is in it only once a pin names it, and a pull pins its closure after
// that discovery has run. Without this, a library reached only through another
// library served by a registry is never discovered, while the same chain resolves
// from a catalog directory.
//
// It does nothing where the view already holds the library at the version the
// resolution recorded, and nothing where a pin already names the library at that
// version, or at no version: a lockfile's pin is what a build holds the library
// to, and a resolution at the pinned version never replaces it — held to other
// bytes, the library stays unreadable. The view holding the library at another
// version does not stop the hold, and neither does a pin naming another version,
// lower or higher: a pin a lockfile recorded before a requirement moved the
// library, or one an earlier round of this discovery recorded, gives way to the
// resolution at another version, which is what a pull then records as it
// re-resolves the library. Otherwise the view's pin for the library becomes the
// resolution's — the projection the closure's pins use for it (libraryPin) — and
// the one pinned slot is folded through the same reading as every other pin
// (foldPinnedSlot), verified against that pin. A version folded under an earlier
// pin stays held beside it, as several versions of one library from one source
// are. A slot that does not verify is not folded, and the library stays
// unreadable, as it would under a lockfile's pin; a slot of a name a catalog
// directory owns is recorded as the pinned duplicate it is, and is not folded
// either.
//
// It returns nil where the view holds the library at the resolved version. Where
// it does not, it returns the refusal that keeps the pinned slot out of the view
// (pinnedSlotRefusal), so the caller can say why the library it resolved cannot
// be read.
//
// The pin set is replaced rather than written into, because SetPins keeps the
// caller's map and that map may be shared beyond this view.
func (l *LazyLookup) HoldResolvedLibrary(axis closure.LibraryAxis, lib closure.ResolvedLibrary) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.holdsResolvedLibraryLocked(axis, lib) {
		return nil
	}
	key := PinKey{Kind: axis.Kind, URI: lib.URI}
	if pinned, ok := l.pins[key]; ok && (lib.ResolvedVersion == "" || pinned.ResolvedVersion == "" || pinned.ResolvedVersion == lib.ResolvedVersion) {
		return l.pinnedSlotRefusal(key, pinned)
	}
	pin := libraryPin(lib)
	pins := make(Pins, len(l.pins)+1)
	maps.Copy(pins, l.pins)
	pins[key] = pin
	l.pins = pins
	l.foldPinnedSlot(key, pin, map[string]bool{axis.Kind: true})
	if l.holdsResolvedLibraryLocked(axis, lib) {
		return nil
	}
	return l.pinnedSlotRefusal(key, pin)
}

// holdsResolvedLibraryLocked reports whether the view holds lib, on axis, at the
// version its resolution recorded, or at any version where it recorded none, for
// a caller already holding the lock.
func (l *LazyLookup) holdsResolvedLibraryLocked(axis closure.LibraryAxis, lib closure.ResolvedLibrary) bool {
	_, version, held := l.libraryLocked(axis, lib.Reference())
	return held && (lib.ResolvedVersion == "" || version == lib.ResolvedVersion)
}

// pinnedSlotRefusal is the refusal that keeps the cache slot pin names for key out
// of this view: the verified read's own (a slot that is absent, or whose manifest
// or bytes are not the pinned ones), and otherwise the refusal folding the slot
// recorded under its label (pinnedSlotLabel), such as a document that does not
// parse or a name a catalog directory owns. It is nil where the slot reads and no
// refusal is recorded against it. The caller holds the lock.
func (l *LazyLookup) pinnedSlotRefusal(key PinKey, pin Pin) error {
	slotURI := versionedSlotURI(key.URI, pin.ResolvedVersion)
	if _, _, err := tier2ReadVerifiedWithManifest(l.workspaceRoot, l.cacheDir, key.Kind, slotURI, pin.Digest, pin.ManifestDigest); err != nil {
		return err
	}
	return l.recipeSkips[pinnedSlotLabel(key)]
}

// Skips returns the tolerant-enumeration skip reasons keyed by file path — every
// catalog file the lazy enumeration refused (a recipe/FR/aggregate/
// provider/mapping-library that failed to parse, a duplicate identity within one
// catalog directory, a schema library that failed its forbidden-keyword /
// template-body checks, a document too malformed for any walk to index, or one
// declaring a kind no catalog holds), plus every Component or Feature file a
// cascade read has refused so far. Each is
// recorded with the refusal the whole-catalog load records for the same file. A
// file shadowed by an earlier catalog directory is not here: its identity is
// held, by that directory's file, so it is no refusal. A refused
// Component or Feature is recorded when its URI is read rather than during an
// enumeration walk, so it appears once the resolution that needed it has been
// attempted — which is exactly when a caller reports the resulting miss. The
// daemon surfaces these as a closure-level diagnostic so an in-closure entity
// that went missing because it was skipped is explained, not silently absent.
func (l *LazyLookup) Skips() map[string]error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buildRecipeIndex()
	_ = l.buildSchemaLibraries()
	return l.recipeSkips
}

// SkippedEntities returns the same record Skips reports, in the shape the
// eager tolerant load reports it — so one annotator can render the skips from
// either catalog backing rather than each backing growing its own. Ordered by
// path, so a rendered note is deterministic.
//
// The identity each refused document declares for itself is recovered by
// re-reading its header, through the same helper the eager tolerant load
// recovers it with. Re-reading a file this backing has already refused to trust
// is deliberate, and it is the whole reason the record is worth producing: a
// consumer matches a failing reference against the identity a refused document
// declares, so a record carrying only a path matches nothing on any input, and a
// refusal nothing can match can never be reported ahead of the failure it
// explains. The cost is one header parse per already-refused file — a path no
// successful load reaches.
//
// A lockfile-pinned cache slot is recorded under its pinned reference rather
// than under a path, so its identity is read from the document the slot
// unwrapped to. A pinned slot that unwrapped to no document, and a document too
// malformed for its header to be read, declare no identity to recover; such a
// refusal stays reported by whatever it was keyed under, which is still enough
// to find it.
func (l *LazyLookup) SkippedEntities() []SkippedEntity {
	skips := l.Skips()
	if len(skips) == 0 {
		return nil
	}
	paths := make([]string, 0, len(skips))
	for p := range skips {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	out := make([]SkippedEntity, 0, len(paths))
	for _, p := range paths {
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			doc, pinned := l.pinnedDocuments[p]
			if !pinned {
				out = append(out, SkippedEntity{Path: p, Err: skips[p]})
				continue
			}
			data = doc
		}
		out = append(out, newSkippedEntity(p, data, skips[p]))
	}
	return out
}

// ValidateClosureScopedPillars runs closure-scoped pillar validation over the
// LAZY backing: it resolves each closure Component/Feature through the cascade
// and validates its schema pillars against the SchemaLibrary set the caller
// hands in (schemas) — the daemon's early-warning gate, and narrower than a
// whole-catalog pillar validation. A broken out-of-closure entity is never resolved here, so it is
// never validated; an in-closure pillar error (a schema-invalid
// Component/Feature, or a $ref to a skipped/missing library) is surfaced.
// Each resolved entity is validated once per identity, and named and sourced by
// it — the key the per-kind index holds its document under, which is also the
// key the eager catalog validates it under — so two versions of one name are two
// validations, each naming its own file. An entity served from a registry tier
// has no document in the index and is reported without one. The resolved
// entities are extends-merged (what the daemon renders); build remains the
// authoritative pre-extends validator.
//
// Each entity is read as ClosureComponent and ClosureFeature read it: a registry
// is asked only for a kind the walk collected the reference as, and under ctx.
//
// schemas is the SchemaLibrary set the schema references resolve against; the
// caller chooses it (ClosureLibraries or DefaultLibraries) and an empty set means
// no library is held.
func (l *LazyLookup) ValidateClosureScopedPillars(ctx context.Context, cl closure.Closure, schemas map[string]types.SchemaLibrary) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.buildSchemaLibraries()
	l.buildComponentIndex()
	l.buildFeatureIndex()
	comps := map[string]types.Component{}
	compSrc := map[string]string{}
	feats := map[string]types.Feature{}
	featSrc := map[string]string{}
	for _, e := range cl.Entities {
		if comp, ok := l.closureComponent(ctx, e); ok {
			key := entityIndexKey(comp.Metadata.Name, comp.Metadata.Version)
			comps[key] = comp
			compSrc[key] = l.componentIndex[key].path
			continue
		}
		if feat, ok := l.closureFeature(ctx, e); ok {
			key := entityIndexKey(feat.Metadata.Name, feat.Metadata.Version)
			feats[key] = feat
			featSrc[key] = l.featureIndex[key].path
		}
	}
	// A schema reference that resolves to nothing has one cause the author cannot
	// see from the file it is reported against: the library sits in the artifact
	// cache with nothing vouching for it, so it was never read. Name it, and name
	// the command that fixes it.
	return ValidateClosurePillars(comps, compSrc, feats, featSrc, schemas, func() string {
		return cachedLibraryRemedy(remedyLockfilePinned, l.unverifiedCachedSchemaLibraries())
	})
}

// PullLibraryRemedy returns the remediation line for a pull whose library
// discovery found nothing for a library reference while the artifact cache holds
// SchemaLibrary content that no lockfile entry pins and no catalog directory
// supplies. It names those libraries and the action that works for the pull that
// failed: offline, a pull can neither fetch the library nor record an entry for
// it, so the line says to run the pull where it can reach a registry; connected,
// no catalog directory or registry the pull reads serves the library, so the line
// says to author it under a catalog directory. Either way it offers authoring the
// library as the alternative.
//
// It reads the cache only when called, so a pull that succeeds never pays for the
// enumeration. Returns "" when the cache holds no such library.
func (l *LazyLookup) PullLibraryRemedy(offline bool) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.buildSchemaLibraries()
	scope := remedyConnectedPull
	if offline {
		scope = remedyOfflinePull
	}
	return cachedLibraryRemedy(scope, l.unverifiedCachedSchemaLibraries())
}

// UnpinnedCachedLibraryRemedy returns the remediation line for a check that reads
// SchemaLibraries from catalog directories only, never through a lockfile entry — a
// whole-catalog validation, or the validation of one entity file — when a schema
// reference in it resolved to nothing while the artifact cache holds SchemaLibrary
// content that none of catalogDirs supplies. Such a check never uses cached
// content, pinned or not, so the line names those libraries, says why they were
// not used, and points to authoring the library under a catalog directory, or to
// pulling the Release and validating it with --release, which checks the Release
// against the libraries its lockfile pins.
//
// workspaceRoot, cacheDir, catalogDirs and named are the arguments
// [NewLazyLookup] takes for the same search stack. The catalog directories are
// read only when the cache is configured, and only for this call, so a check that
// passes never pays for it. Returns "" when the cache holds no such library.
func UnpinnedCachedLibraryRemedy(workspaceRoot, cacheDir string, catalogDirs []string, named ...string) string {
	if cacheDir == "" {
		return ""
	}
	l := NewLazyLookup(workspaceRoot, cacheDir, catalogDirs, nil, named...)
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.buildSchemaLibraries()
	return cachedLibraryRemedy(remedyCatalogDirectoriesOnly, l.unverifiedCachedSchemaLibraries())
}

// unverifiedCachedSchemaLibraries names the SchemaLibraries the artifact cache
// holds that did not reach the resolved set. Cached content is read only where a
// lockfile entry vouches for its digest, so a library sitting in the cache and
// absent from the resolved set is one nothing has verified — the shape a stale
// or hand-placed cache entry takes.
//
// SchemaLibrary is the only kind reported, because this is the set the schema
// reference surface consumes; naming a kind whose index this call has not built
// would report it as unverified purely because nothing asked for it yet.
//
// The cache is read only once a resolution has already failed, so a build that
// succeeds never pays for the enumeration. Names come back sorted for a stable
// diagnostic.
//
// The subtree and each library file are held, before they are read, to the root the
// cache's writes are held to (readscope.CheckCacheRead over
// writescope.RootForCache). One that leads through a link out of that root is
// passed over unread rather than halting: the names only enrich the remedy of a
// resolution that has already failed, which halts on its own account. A subtree
// that is itself a link the hold admits is walked where it leads
// (pathscope.WalkDir), where the cache's own reads of it find each library.
func (l *LazyLookup) unverifiedCachedSchemaLibraries() []string {
	if l.cacheDir == "" {
		return nil
	}
	heldTo := writescope.RootForCache(l.workspaceRoot, l.cacheDir)
	entities := oci.EntitiesRoot(l.workspaceRoot, l.cacheDir)
	if readscope.CheckCacheRead(heldTo, entities) != nil {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	resolved := l.defaultSchemaLibraries()
	_ = pathscope.WalkDir(entities, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "library.yaml" {
			return nil
		}
		if readscope.CheckCacheRead(heldTo, path) != nil {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		var hdr fileHeader
		if uerr := yaml.Unmarshal(data, &hdr); uerr != nil {
			return nil
		}
		if hdr.Kind != "SchemaLibrary" || hdr.Metadata.Name == "" {
			return nil
		}
		if _, held := resolved[hdr.Metadata.Name]; held {
			return nil
		}
		if !seen[hdr.Metadata.Name] {
			seen[hdr.Metadata.Name] = true
			names = append(names, fmt.Sprintf("SchemaLibrary %q", hdr.Metadata.Name))
		}
		return nil
	})
	sort.Strings(names)
	return names
}

// remedyScope says what the surface reporting an unresolved library reads, which
// decides the action its remediation line can truthfully name. Each surface reads
// a different set of places, so one sentence cannot be true on all of them: a
// pull is the fix where a lockfile entry is read, and no fix at all where none is.
type remedyScope int

const (
	// remedyLockfilePinned is a surface that reads the Release's lockfile and
	// counts a cached library its entries pin: closure-scoped validation, which a
	// build and a Release-scoped validation run.
	remedyLockfilePinned remedyScope = iota
	// remedyCatalogDirectoriesOnly is a check that reads libraries from catalog
	// directories only, never through a lockfile entry: whole-catalog validation
	// and the validation of one entity file.
	remedyCatalogDirectoriesOnly
	// remedyOfflinePull is a pull, or a build filling its lockfile, under the
	// offline posture: it reads no registry, so it cannot record an entry for a
	// library it does not already hold.
	remedyOfflinePull
	// remedyConnectedPull is a pull, or a build filling its lockfile, that read the
	// catalog directories and the registries the workspace configures and found
	// the library in none of them.
	remedyConnectedPull
)

// cachedLibraryRemedy is the operator-actionable line appended to a schema
// resolution failure when the artifact cache holds library content that never
// reached the resolved set. It is the one home of that line's wording on every
// surface that reports such a failure, so the surfaces differ only in the clause
// scope selects.
//
// It states the rule in the terms the author works in — the cache holds what a
// fetch put there, and it counts as catalog content only where a lockfile entry
// vouches for its digest — then names the action that works on the surface
// reporting the failure, and the alternative of authoring the library directly.
// Returns "" when there is nothing to say.
func cachedLibraryRemedy(scope remedyScope, names []string) string {
	if len(names) == 0 {
		return ""
	}
	head := "remediation: the artifact cache holds library content that no lockfile entry pins (" +
		strings.Join(names, ", ") + "); "
	switch scope {
	case remedyCatalogDirectoriesOnly:
		return head + "this check reads libraries from catalog directories only, never through a lockfile entry, so it was not used. " +
			"Author the library under a catalog directory, or run `aggrega pull --release <release>` and then " +
			"`aggrega validate --release <release>`, which checks the Release against the libraries its lockfile pins."
	case remedyOfflinePull:
		return head + "cached content counts as catalog content only where a lockfile entry vouches for its digest, " +
			"and this pull runs offline, so it can neither fetch the library nor record an entry for it. " +
			"Run `aggrega pull --release <release>` where it can reach a registry, or author the library under a catalog directory."
	case remedyConnectedPull:
		return head + "cached content counts as catalog content only where a lockfile entry vouches for its digest, " +
			"and no catalog directory or registry this pull reads serves the library, so there is no entry to record. " +
			"Author the library under a catalog directory."
	default:
		return head + "cached content counts as catalog content only where a lockfile entry vouches for its digest, so it was not used. " +
			"Run `aggrega pull --release <release>` to resolve and record it, or author the library under a catalog directory."
	}
}

// ClosureLintWarnings returns the schema-pillar-overlap advisories for every
// Component and Feature the closure reaches — the non-fatal, warning-level
// sibling of ValidateClosureScopedPillars's pillar validation, over the same
// closure-entity set. Whole-catalog pillar validation runs the overlap lint beside
// the pillar validation in one loop; build resolution works over a closure-scoped
// view, where ValidateClosureScopedPillars carries the validation and this method
// carries the overlap lint, so a build surfaces overlap advisories and a
// registry-pinned closure Component gets the same overlap advisory a local one
// does.
//
// Entities are walked in sorted-URI order (deterministic; the warnings never
// enter the lockfile or rendered output, but their emission order must be
// stable).
//
// Each entity is linted ONCE, keyed by the identity it resolved to rather than by
// the reference that reached it. A closure can reach one entity through more than
// one reference — the bare name an Aggregate writes and the versioned reference a
// lockfile pin records — and linting per reference would report the same overlap
// once for each. The notice names the entity by that identity, its name and
// version, which is also the locator a registry-pinned entity is reported by,
// since it has no local file path. Narrowing-on-extend advisories are a separate
// composition surface and are not included here.
//
// Each entity is read as ClosureComponent and ClosureFeature read it: a registry
// is asked only for a kind the walk collected the reference as, and under ctx.
func (l *LazyLookup) ClosureLintWarnings(ctx context.Context, cl closure.Closure) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Self-sufficient: build the Tier-1 indexes the cascade reads, so the
	// accessor does not depend on a prior ValidateClosureScopedPillars call.
	l.buildComponentIndex()
	l.buildFeatureIndex()

	keys := make([]closure.EntityKey, 0, len(cl.Entities))
	refs := map[closure.EntityKey]closure.ResolvedRef{}
	for _, e := range cl.Entities {
		if _, seen := refs[e.Key()]; seen {
			continue
		}
		refs[e.Key()] = e
		keys = append(keys, e.Key())
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Less(keys[j]) })

	var out []string
	linted := map[string]bool{}
	for _, key := range keys {
		if comp, ok := l.closureComponent(ctx, refs[key]); ok {
			identity := entityIndexKey(comp.Metadata.Name, comp.Metadata.Version)
			if linted[entityBytesKey("Component", identity)] {
				continue
			}
			linted[entityBytesKey("Component", identity)] = true
			out = append(out, validator.ValidateSchemaPillarOverlap(
				"Component", comp.Metadata.Name, identity, comp.Spec.Schema, comp.Spec.CrossPillarKeys)...)
			continue
		}
		if feat, ok := l.closureFeature(ctx, refs[key]); ok {
			identity := entityIndexKey(feat.Metadata.Name, feat.Metadata.Version)
			if linted[entityBytesKey("Feature", identity)] {
				continue
			}
			linted[entityBytesKey("Feature", identity)] = true
			out = append(out, validator.ValidateSchemaPillarOverlap(
				"Feature", feat.Metadata.Name, identity, feat.Spec.Schema, feat.Spec.CrossPillarKeys)...)
		}
	}
	return out
}

// ClosureNarrowingWarnings returns the narrowing-on-extend advisory notices
// accumulated while composing the closure's extends chains (a child widening an
// inherited constraint). Populated by ResolveClosureExtends from the same
// composition that produces the effective schema — never recomputed. Returns nil
// for a closure with no extends-narrowing. Signal-only: callers surface these
// informationally; the compiler never halts on narrowing.
func (l *LazyLookup) ClosureNarrowingWarnings() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closureNarrowings
}

// extendsParentComponent is the one resolution of a Component an extends link
// names, as the extends gate reads a chain's parents: the catalog directories,
// then a content-cache slot a pin vouches for, then the registry where this view
// has a puller. A build's view has none, so a build reads a base from the
// directories and the pinned cache only, which is where a pull leaves it.
func (l *LazyLookup) extendsParentComponent(ctx context.Context, uri string) (types.Component, bool) {
	return l.resolveComponentContext(ctx, uri, l.puller)
}

// extendsParentFeature is extendsParentComponent for a Feature's chain.
func (l *LazyLookup) extendsParentFeature(ctx context.Context, uri string) (types.Feature, bool) {
	return l.resolveFeatureContext(ctx, uri, l.puller)
}

// ExtendsChainBound reports the most entities an extends chain may reach,
// counting the one it starts from — the bound the extends rules enforce
// (validator.ExtendsChainBound), handed to the dependency resolution that follows
// chains through this view so that it stops where the rules stop, satisfying
// closure.ExtendsSource.
func (l *LazyLookup) ExtendsChainBound() int { return validator.ExtendsChainBound() }

// extendsParents returns this view's resolution of an extends parent, as the
// extends gate reads one (extendsParentComponent), for a pass that walks chains
// over a catalog of its own and needs a parent that catalog does not hold
// (Catalog.ResolveAllExtendsWithPins). Every read runs under ctx, and each takes
// the view's lock.
func (l *LazyLookup) extendsParents(ctx context.Context) extendsParents {
	return extendsParents{
		component: func(uri string) (types.Component, bool) {
			l.mu.Lock()
			defer l.mu.Unlock()
			return l.extendsParentComponent(ctx, uri)
		},
		feature: func(uri string) (types.Feature, bool) {
			l.mu.Lock()
			defer l.mu.Unlock()
			return l.extendsParentFeature(ctx, uri)
		},
	}
}

// ResolveClosureExtends resolves the extends chain for each Component/Feature the
// closure reaches and returns the collected resolution errors (a dangling parent,
// a cycle, a malformed chain) — the daemon's early-warning extends gate, the lazy
// counterpart to the CLI build's closure-scoped extends. An out-of-closure
// entity's extends is never resolved, so a broken out-of-closure parent never
// produces a diagnostic. Deterministic: closure entity names are deduped + sorted.
// A link whose parent this view's catalog-directory index holds at other versions
// only is reported as the version no entry satisfies, as the eager pass reports
// it (recordExtendsRefusal).
//
// Every read runs under ctx. A closure entity is asked of a registry only as a
// kind the walk collected one of its references as, for the reason
// ClosureComponent gives; a parent in a chain is asked as the kind its child
// names it as.
//
// schemaLibraries is the cross-document $ref context the schema merge composes
// against, chosen by the caller as ValidateClosureScopedPillars' schemas are.
func (l *LazyLookup) ResolveClosureExtends(ctx context.Context, cl closure.Closure, schemaLibraries map[string]types.SchemaLibrary) []error {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Clear what this pass contributed on the last run. The daemon is long-lived
	// and resolves a closure's chains on each inspection, so without this every
	// narrowing advisory would be reported once per inspection since the last
	// reset. This pass is the field's only producer, so clearing the whole slice
	// erases nothing another pass owns.
	l.closureNarrowings = nil
	_ = l.buildSchemaLibraries()

	compLookup := func(uri string) (types.Component, bool) {
		return l.extendsParentComponent(ctx, uri)
	}
	featLookup := func(uri string) (types.Feature, bool) {
		return l.extendsParentFeature(ctx, uri)
	}

	// CatalogEntry chain lookup that compiles each chain entry's authored schema
	// into the JSON-Schema-merge input — identical to the eager ResolveAllExtends,
	// so both surfaces compose through the same ResolveFeatureSchemaChain merge
	// phase (no second merge implementation). Features only: an extending Component inherits
	// its base's pillar block verbatim, so its chain has nothing to compose.
	featEntryLookup := func(uri string) (validator.CatalogEntry, bool) {
		feat, ok := featLookup(uri)
		if !ok {
			return validator.CatalogEntry{}, false
		}
		return validator.CatalogEntry{
			URI:        feat.Metadata.Name,
			Extends:    feat.Spec.Extends,
			JSONSchema: validator.CompileSchemaForMerge(feat.Spec.Schema, schemaLibraries),
		}, true
	}
	storeEffective := func(name string, composition *validator.ExtendsComposition) {
		if composition == nil {
			return
		}
		if composition.EffectiveSchema != nil {
			if l.effectiveSchemas == nil {
				l.effectiveSchemas = map[string]compactform.Schema{}
			}
			l.effectiveSchemas[name] = composition.EffectiveSchema
		}
		// Accumulate the narrowing notices the composition already computed (a child
		// widening an inherited constraint) — surfaced as advisories by the lint
		// closure mode, never enforcement. Appended over the sorted-name closure
		// walk, so the accumulated order is deterministic. Narrowings exist only
		// when a schema merged (EffectiveSchema is then set), so this never strands
		// a notice the nil-EffectiveSchema skip above would drop.
		l.closureNarrowings = append(l.closureNarrowings, composition.Narrowings...)
	}

	// One reference per name and kind — the first the closure lists that the kind
	// may be read for (closure.ResolvedRef.ReadableAs) — with the registry tier open wherever any
	// reference to the name was collected as that kind, since a closure can reach
	// one entity through more than one reference. A Component and a Feature are
	// grouped apart, and an entity of any other kind sharing a name joins neither,
	// so each chain resolved is one the closure reached as that kind.
	type nameRef struct {
		uri      string
		registry bool
	}
	group := func(kind, catalogKind string) map[string]*nameRef {
		byName := map[string]*nameRef{}
		for _, e := range cl.Entities {
			if !e.ReadableAs(kind) {
				continue
			}
			n := lookupNameFromURI(e.URI)
			r, ok := byName[n]
			if !ok {
				r = &nameRef{uri: closureReference(e)}
				byName[n] = r
			}
			r.registry = r.registry || collectedAs(e, catalogKind)
		}
		return byName
	}
	compByName := group(closure.KindComponent, "Component")
	featByName := group(closure.KindFeature, "Feature")
	names := make([]string, 0, len(compByName)+len(featByName))
	for n := range compByName {
		names = append(names, n)
	}
	for n := range featByName {
		if _, both := compByName[n]; !both {
			names = append(names, n)
		}
	}
	sort.Strings(names)

	var errs []error
	for _, n := range names {
		if r, ok := compByName[n]; ok {
			if comp, ok := l.resolveComponentContext(ctx, r.uri, l.registryTier(r.registry)); ok && comp.Spec.Extends != "" {
				// Structural merge (metadata, secrets, uses, inject), plus the base's
				// pillar block copied down verbatim onto Spec.Schema. An extending
				// Component authors no pillar content, so there is nothing to compose
				// afterwards and no second view to store — every Component-schema
				// consumer reads the authored node.
				lookup, refusal := recordExtendsRefusal(compLookup, l.localComponentVersion)
				if _, vErrs := validator.ResolveComponentExtends(comp, lookup); len(vErrs) > 0 {
					name := entityIndexKey(comp.Metadata.Name, comp.Metadata.Version)
					// This gate reads a parent from the pinned cache too, so the pull
					// that fetches and pins a published base changes what it reads.
					for _, ve := range validator.WithPublishedBaseRemedy(refusal.refine(envelope.KindComponent, name, vErrs)) {
						errs = append(errs, ve)
					}
				}
			}
		}
		r, ok := featByName[n]
		if !ok {
			continue
		}
		if feat, ok := l.resolveFeatureContext(ctx, r.uri, l.registryTier(r.registry)); ok {
			if feat.Spec.Extends == "" {
				continue
			}
			lookup, refusal := recordExtendsRefusal(featLookup, l.localFeatureVersion)
			if _, vErrs := validator.ResolveFeatureExtends(feat, lookup); len(vErrs) > 0 {
				name := entityIndexKey(feat.Metadata.Name, feat.Metadata.Version)
				for _, ve := range validator.WithPublishedBaseRemedy(refusal.refine(envelope.KindFeature, name, vErrs)) {
					errs = append(errs, ve)
				}
				continue
			}
			rootEntry := validator.CatalogEntry{
				URI:        feat.Metadata.Name,
				Extends:    feat.Spec.Extends,
				JSONSchema: validator.CompileSchemaForMerge(feat.Spec.Schema, schemaLibraries),
			}
			inh := validator.ResolveFeatureSchemaChain(rootEntry, featEntryLookup)
			storeEffective(feat.Metadata.Name, validator.CompositionFromResult(feat.Metadata.Name, inh))
		}
	}
	return errs
}

// ClosureLookup returns a closure.Lookup that walks a Release's closure over the
// LAZY backing. No catalog is loaded up front. A Component or Feature is answered
// from this view's local copies only — the catalog-directory index (Tier-1) and a
// cache slot a pin vouches for (Tier-2) — and every other kind, and every
// registry read of any kind, is answered by the base: the lookup over the
// tolerantly-enumerated recipe shell, which consults the externals, the registry
// seeds, every other kind's catalog-directory tier and the embedded providers
// before it reads the cache — under the reuse verification where one is supplied
// — or asks a registry through the SUPPLIED puller. So a reference a catalog
// directory holds under any kind is answered from that directory before any
// registry is asked, and a registry entity is resolved by one cascade — the prior
// pins honoured, its manifest digest recorded — whatever its kind. A broken
// out-of-closure entity is never enumerated-fatal; the digests returned hash the
// SAME authored bytes a build/pull hashed (retained in entityBytes), so a serve
// drift verify compares like-for-like. Hermeticity follows the supplied puller: a
// build, a serve and a preview pass nil, so no registry tier exists for them, and
// a pull passes the network puller it fetches through.
//
// The closure walker resolves entity URIs structurally (Aggregate / Manifest /
// Release references); it does not introspect schema bodies or Component extends,
// so the per-URI resolution here deliberately skips extends-merge (the digest is
// of the raw authored entity, exactly as the eager closure lookup hashed).
//
// It is the one way this view builds a closure lookup, and every caller states
// the same four things through it, each nil where the caller has none:
//
//   - registrySeeds pre-resolves a registry entity the caller already fetched — a
//     pull's top-level Aggregate resolved from a registry — so the walk records it
//     as the registry entity it is rather than as a version-less external;
//   - reuse makes the lookup hold a prior lockfile's pins. Its PriorPins are
//     honoured exactly as ClosureLookupWithReuse honours them: a pinned reference
//     resolves to the pinned version, a cache slot is reused only while it still
//     holds the pin, and a registry serving other bytes under a pinned version
//     halts. They also address the content-addressed slot of a pinned plugin .wasm,
//     which a hermetic (nil-puller) consumer can reach no other way, because that
//     slot is keyed by the content digest a pin supplies. The build and serve
//     paths supply none and reuse a complete cache slot without holding it to a
//     pin, against the closure-level drift gate. Held to a pin or not, a slot
//     holding content but no manifest is not an entry and is never reused
//     (persistedManifest).
func (l *LazyLookup) ClosureLookup(puller OCIPuller, workspaceRoot, cacheDir string, externals map[closure.EntityKey][]byte, registrySeeds map[closure.EntityKey]closure.Resolution, reuse *ReuseVerification) closure.Lookup {
	l.mu.Lock()
	defer l.mu.Unlock()
	return &lazyClosureLookup{
		l:    l,
		base: l.recipeCatalog().ClosureLookupWithReuse(puller, workspaceRoot, cacheDir, externals, registrySeeds, reuse),
	}
}

// lazyClosureLookup composes Component/Feature resolution over the view's local
// copies with the recipe-shell-backed catalogLookup (base) for everything else.
// The shell's Components/Features maps are empty (those kinds stay on-demand), so
// the local Component/Feature copies are tried here FIRST; everything else falls
// through to base, which serves Recipe/FR/Aggregate/Plugin at Tier-1 and every
// kind at Tier-2/3.
//
// It holds no puller of its own, and that is what keeps a registry read to one
// cascade. The base holds the puller the lookup was built with; were the probe
// here to ask a registry too, a reference a catalog directory holds as a Recipe,
// a FeatureRecipe or a Plugin entity would be asked of a registry as a Component
// and as a Feature before the base found it locally, and a registry-published
// Component resolved here would skip the base's pin honouring and carry no
// manifest digest for the signature check to verify.
type lazyClosureLookup struct {
	l    *LazyLookup
	base closure.Lookup
	// probing marks the lookup a read ahead probes through (PrefetchRegistryReads):
	// each of its entity resolutions runs with the view probing.
	probing bool
}

// The recipe axis is reached by assertion rather than through the Lookup method
// set, so satisfaction is asserted here. Without it a signature drift would turn
// closure.RequireRecipeLoader into a refusal at every site that passes this
// value, instead of a compile error at the value itself.
var _ closure.RecipeLoaderSource = (*lazyClosureLookup)(nil)

// The pinned-socket resolution is reached by assertion too, through
// closure.ResolvePinnedSocketEntity, which falls back to the general cascade for a
// lookup lacking it — so without this a signature drift would quietly send every
// pinned socket entity down that cascade instead of failing to compile here.
var _ closure.PinnedSocketEntityResolver = (*lazyClosureLookup)(nil)

// The settlement of instance versions is reached by assertion as well, and a walk
// over a lookup lacking it resolves every reference as written — so without this a
// signature drift would quietly stop the walk settling them.
var _ closure.InstanceVersionSelector = (*lazyClosureLookup)(nil)

// Reading ahead is reached by assertion as well, and a walk over a lookup lacking it
// simply reads one reference at a time — so without this a signature drift would
// quietly turn the reading ahead off instead of failing to compile here.
var _ closure.RegistryPrefetcher = (*lazyClosureLookup)(nil)

// SelectInstanceVersions satisfies closure.InstanceVersionSelector over this view.
// It settles the instance-version table (ResolveInstanceVersions) over the versions
// the walk can resolve each Component reference to (resolutionVersions): those the
// view's catalog directories hold, else the one the prior lockfile this lookup
// honours pins, else those the registry this lookup was built to read lists — none
// for a lookup built with no registry, as a build's is. The Recipes the walk has
// resolved are read through a view of their own, pinned to what the walk resolved,
// where a registry may have served them.
//
// It returns, for each instance's reference the table selects a version of, the
// reference at that version as an exact reference (ReferenceAt), under the
// identity the walk records the reference by. A reference the prior lockfile pins
// at the version selected, whose Component no catalog directory holds, is left to
// resolve as written, which honours the pin and verifies its slot as resolving it
// always has. The table's refusals are left to the compilation of the Release,
// which reports them where every surface reports them; the references they
// concern resolve as written. A registry that fails to list a name's versions,
// for any reason but holding none, fails the settlement with the registry's own
// failure.
func (x *lazyClosureLookup) SelectInstanceVersions(ctx context.Context, manifest *types.Manifest, instances []closure.InstanceReference, resolved []closure.ResolvedRef) (map[closure.EntityKey]string, error) {
	var prior Pins
	var puller OCIPuller
	if base, ok := x.base.(*catalogLookup); ok {
		prior, puller = base.priorPins, base.ociPuller
	}
	recipes, err := x.l.recipesResolvedBy(resolved, puller)
	if err != nil {
		return nil, err
	}
	table, err := ResolveInstanceVersions("", instances, manifest, "", x.l.resolutionVersions(ctx, recipes, prior, lockfileRecord{}, puller))
	var listing *versionListingFailure
	if errors.As(err, &listing) {
		return nil, err
	}
	requests := map[closure.EntityKey]string{}
	for _, in := range instances {
		kind, selected := closure.KindComponent, table.Selected
		if in.Feature {
			kind, selected = closure.KindFeature, table.FeatureSelected
		}
		version, held := selected.Get(in.Reference)
		if !held {
			continue
		}
		key := closure.EntityKey{Kind: kind, URI: in.Reference}
		if x.pinHolds(prior, key, version) {
			continue
		}
		requests[key] = ReferenceAt(in.Reference, version)
	}
	return requests, nil
}

// pinHolds reports whether resolving the reference key names as written already
// resolves it to version: a prior pin records it at that version, and no catalog
// directory of this view holds its Component — a catalog directory answers a
// reference before any pin is read, at the version the reference alone selects.
func (x *lazyClosureLookup) pinHolds(prior Pins, key closure.EntityKey, version string) bool {
	pin, pinned := prior[PinKey{Kind: EntityKindForHint(key.Kind), URI: key.URI}]
	if !pinned || pin.ResolvedVersion != version {
		return false
	}
	tier := componentTier
	if key.Kind == closure.KindFeature {
		tier = featureTier
	}
	return len(tier.versions(x.l, types.ParseVersionPin(key.URI).Base())) == 0
}

// recipesResolvedBy returns what the instance-version settlement reads Recipes
// through: this view, or, where the walk reads a registry through puller, a view
// forked from it and pinned besides to the references resolved, so a Recipe the
// walk has just fetched is read from the slot it was fetched into. The fork writes
// no notices; this view writes the ones its own reads meet.
func (l *LazyLookup) recipesResolvedBy(resolved []closure.ResolvedRef, puller OCIPuller) (recipeReader, error) {
	if puller == nil {
		return l, nil
	}
	pins, err := entityPins(resolved)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	for key, pin := range l.pins {
		if _, own := pins[key]; !own {
			pins[key] = pin
		}
	}
	l.mu.Unlock()
	fork := l.ForRequest(pins)
	fork.WriteNoticesTo(io.Discard)
	return fork, nil
}

// recipeReader is what the instance-version settlement reads a mapped Recipe
// through.
type recipeReader interface {
	RecipeByURI(uri string) (types.Recipe, bool)
	FeatureRecipeByURI(uri string) (types.FeatureRecipe, bool)
}

// ResolutionVersions returns the view a pull settles the version of each instance
// over, satisfying InstanceVersionView. The versions a Component reference is
// selected among are those this view's catalog directories hold of its name; where
// they hold none, the version prior pins the reference at — the pins of the
// lockfile a pull reconciles against, written in priorFile, which a conflict over
// it names beside releaseFile, the Release a pull resolves again; and where prior
// pins none, the version a reference naming an exact version names, and for any
// other reference the versions the registry this view reads lists
// (EntityVersionLister). A candidate's extends ancestry is read from the
// local tiers, and, for a candidate only a registry holds, from its document,
// fetched then and kept for every later read; it is the one fetch the settlement
// makes. Recipes are read as RecipeByURI reads them.
func (l *LazyLookup) ResolutionVersions(ctx context.Context, prior Pins, priorFile, releaseFile string) InstanceVersionView {
	return l.resolutionVersions(ctx, l, prior, lockfileRecord{lockfile: priorFile, release: releaseFile}, l.puller)
}

// resolutionVersions is ResolutionVersions reading Recipes through recipes and
// listing a registry through puller where it can (EntityVersionLister); a nil
// puller lists none, and the ancestry of a candidate is then read from the local
// tiers alone.
func (l *LazyLookup) resolutionVersions(ctx context.Context, recipes recipeReader, prior Pins, priorRecord lockfileRecord, puller OCIPuller) *resolutionVersionView {
	v := &resolutionVersionView{ctx: ctx, l: l, recipes: recipes, prior: prior, priorRecord: priorRecord, puller: puller}
	if lister, ok := puller.(EntityVersionLister); ok {
		v.lister = lister
	}
	return v
}

// resolutionVersionView is the view ResolutionVersions returns.
type resolutionVersionView struct {
	ctx         context.Context
	l           *LazyLookup
	recipes     recipeReader
	prior       Pins
	priorRecord lockfileRecord
	puller      OCIPuller
	lister      EntityVersionLister
}

// ComponentVersions lists the versions of name this view's catalog directories
// hold, in the order inVersionOrder gives.
func (v *resolutionVersionView) ComponentVersions(name string) []string {
	return v.l.ComponentVersions(name)
}

// FeatureVersions lists the versions of the Feature name this view's catalog
// directories hold, in the order inVersionOrder gives.
func (v *resolutionVersionView) FeatureVersions(name string) []string {
	return v.l.FeatureVersions(name)
}

// RecordedVersion returns the version the prior lockfile pins reference's
// Component at, satisfying recordedVersions.
func (v *resolutionVersionView) RecordedVersion(kind, reference string) (string, lockfileRecord, bool) {
	pin, ok := v.prior[PinKey{Kind: EntityKindForHint(kind), URI: reference}]
	if !ok || pin.ResolvedVersion == "" {
		return "", lockfileRecord{}, false
	}
	return pin.ResolvedVersion, v.priorRecord, true
}

// ListedVersions lists the versions the registry this view reads publishes the
// Component name at, satisfying listedVersions. A registry holding no version of
// the name lists none; any other failure — the registry refusing the request, or
// the request failing on its way — is returned as the registry's failure, with
// the remediation a fetch of the entity would carry (entityRegistryFailure).
func (v *resolutionVersionView) ListedVersions(kind, name string) ([]string, error) {
	if v.lister == nil {
		return nil, nil
	}
	listed, err := v.lister.ListEntityVersions(v.ctx, name, EntityKindForHint(kind))
	switch {
	case errors.Is(err, oci.ErrFetchNotFound()):
		return nil, nil
	case err != nil:
		return nil, entityRegistryFailure(v.puller, "list the versions of "+name, name, err)
	}
	return listed, nil
}

// RecipeByURI reads a Recipe as the settlement's recipe reader does.
func (v *resolutionVersionView) RecipeByURI(uri string) (types.Recipe, bool) {
	return v.recipes.RecipeByURI(uri)
}

// FeatureRecipeByURI reads a FeatureRecipe as the settlement's recipe reader does.
func (v *resolutionVersionView) FeatureRecipeByURI(uri string) (types.FeatureRecipe, bool) {
	return v.recipes.FeatureRecipeByURI(uri)
}

// ComponentAncestry walks a component type's extends ancestry over the local tiers
// and, where this view lists a registry, over a document fetched from it.
func (v *resolutionVersionView) ComponentAncestry(componentType string) ([]string, error) {
	if v.lister == nil {
		return v.l.ComponentAncestry(componentType)
	}
	v.l.mu.Lock()
	defer v.l.mu.Unlock()
	return componentAncestryOver(componentType, func(uri string) (types.Component, bool) {
		if comp, ok := v.l.localComponent(uri); ok {
			return comp, true
		}
		return v.l.componentContext(v.ctx, uri, true)
	}, v.l.localComponentVersion)
}

func (x *lazyClosureLookup) ResolveCatalogEntity(ctx context.Context, uri, kindHint string) (closure.Resolution, error) {
	return x.resolveEntity(uri, kindHint, func() (closure.Resolution, error) {
		return x.base.ResolveCatalogEntity(ctx, uri, kindHint)
	})
}

// ResolvePinnedSocketEntity satisfies closure.PinnedSocketEntityResolver over this
// view: the same local probes ResolveCatalogEntity makes for a Plugin entity
// reference, then the base's pinned-socket resolution.
func (x *lazyClosureLookup) ResolvePinnedSocketEntity(ctx context.Context, uri string) (closure.Resolution, error) {
	return x.resolveEntity(uri, closure.KindPlugin, func() (closure.Resolution, error) {
		return closure.ResolvePinnedSocketEntity(ctx, x.base, uri)
	})
}

// resolveEntity is the one composition behind both entity resolutions of this view:
// the local Component and Feature probes routed by kindHint, then base, then the
// local half of the reason a reference every tier missed did not resolve.
func (x *lazyClosureLookup) resolveEntity(uri, kindHint string, base func() (closure.Resolution, error)) (closure.Resolution, error) {
	// The closure walker invokes this from pipeline code outside any
	// LazyLookup method, and it re-enters the lookup's lock-free
	// internals (resolveComponentForClosure / the recipe-shell base, which
	// alias the lookup's maps), so it takes the lookup lock here.
	x.l.mu.Lock()
	defer x.l.mu.Unlock()
	if x.probing {
		x.l.probing = true
		defer func() { x.l.probing = false }()
	}
	// Route by the collection-site kind, so a reference is read as the kind it was
	// collected as and as no other: a Component probe answers only a Component
	// reference, a Feature probe only a Feature one, and a reference of any other
	// kind — a Recipe, a Plugin, the Release's own Aggregate or Manifest — goes
	// straight to base, which resolves it as its own kind even where a Component or
	// a Feature shares its name. A reference whose kind its caller does not know is
	// tried at both probes. Neither probe reads a registry, so an answer this path
	// cannot give locally is the base's to give.
	if probesComponent(kindHint) {
		if res, ok, err := x.l.resolveComponentForClosure(uri); err != nil || ok {
			return res, err
		}
	}
	if probesFeature(kindHint) {
		if res, ok, err := x.l.resolveFeatureForClosure(uri); err != nil || ok {
			return res, err
		}
	}
	res, err := base()
	if err == nil && res.NotFound && res.UnsatisfiedPin == nil {
		res.UnsatisfiedPin = x.l.localVersionRefusal(uri, kindHint)
	}
	return res, err
}

// probesComponent reports whether a reference collected under kindHint is read
// at this view's local Component copies (closure.KindReadableAs).
func probesComponent(kindHint string) bool {
	return closure.KindReadableAs(closure.EntityKindOf(kindHint), closure.KindComponent)
}

// probesFeature is probesComponent for the local Feature copies.
func probesFeature(kindHint string) bool {
	return closure.KindReadableAs(closure.EntityKindOf(kindHint), closure.KindFeature)
}

// localVersionRefusal is the Component and Feature half of the reason a reference
// every tier missed did not resolve, which the recipe shell behind this view
// cannot give because its Component and Feature indexes are empty by construction:
// the version select's unsatisfiable-version refusal when this view's
// catalog-directory index holds the entity under the name uri gives and no version
// it holds satisfies uri's pin, and nil otherwise. It reads the indexes the local
// probes above read, under the same kind routing.
func (l *LazyLookup) localVersionRefusal(uri, kindHint string) error {
	if probesComponent(kindHint) {
		if _, _, err := l.localComponentVersion(uri); errors.Is(err, ErrUnsatisfiableEntityVersion()) {
			return err
		}
	}
	if probesFeature(kindHint) {
		if _, _, err := l.localFeatureVersion(uri); errors.Is(err, ErrUnsatisfiableEntityVersion()) {
			return err
		}
	}
	return nil
}

func (x *lazyClosureLookup) ResolveAggregate(ctx context.Context, uri string) (closure.Resolution, error) {
	x.l.mu.Lock()
	defer x.l.mu.Unlock()
	return x.base.ResolveAggregate(ctx, uri)
}

// LoadAggregate loads a resolved sub-aggregate's parsed body over the lazy
// backing, satisfying closure.AggregateLoader so the transitive sub-aggregate
// axis can be computed against this view rather than only against an eagerly
// loaded catalog.
//
// The read delegates to base — the same recipe-shell-backed lookup that already
// serves the Aggregate kind here — so the body comes from the authored catalog
// bytes or the pinned cache slot the eager path reads, at the same point in the
// walk, through the same code. Nothing is loaded up front: the lazy cascade is
// untouched, and this method reads only what the descent asks for.
//
// A base that cannot serve resolved bodies refuses with
// closure.ErrNoAggregateLoader rather than yielding nothing, because the descent
// treats an absent loader as "none was wired" and skips in silence.
func (x *lazyClosureLookup) LoadAggregate(uri, version, digest string) (*types.Aggregate, error) {
	x.l.mu.Lock()
	defer x.l.mu.Unlock()
	loader, err := closure.RequireAggregateLoader(x.base)
	if err != nil {
		return nil, err
	}
	return loader.LoadAggregate(uri, version, digest)
}

// ClosureRecipeLoader hands out the recipe loader over the lazily-enumerated
// (Tier-1 + pinned Tier-2) recipe set, satisfying closure.RecipeLoaderSource so
// the recipe axis can be computed against this view rather than only against an
// eagerly loaded catalog. It is the same loader the underlying view hands out
// directly, reached through the closure surface the walk already carries.
//
// The loader is re-derived from the view on every call rather than taken from
// base: the enumerated recipe set is pin-dependent and a pin change drops it, so
// a loader captured when this lookup was built would keep reading the recipe set
// as it stood before that change.
func (x *lazyClosureLookup) ClosureRecipeLoader() closure.RecipeLoader {
	x.l.mu.Lock()
	defer x.l.mu.Unlock()
	return x.l.recipeCatalog().ClosureRecipeLoader()
}

func (x *lazyClosureLookup) ResolveLibrary(ctx context.Context, axis closure.LibraryAxis, uri string) (closure.LibraryResolution, error) {
	x.l.mu.Lock()
	defer x.l.mu.Unlock()
	return x.base.ResolveLibrary(ctx, axis, uri)
}

func (x *lazyClosureLookup) ResolvePlugin(ctx context.Context, uri, version string) (closure.Resolution, error) {
	x.l.mu.Lock()
	defer x.l.mu.Unlock()
	return x.base.ResolvePlugin(ctx, uri, version)
}

// resolveComponentForClosure resolves a Component URI for the closure walk from
// this view's local copies — Tier-1 (filesystem index) → Tier-2 (a cache slot a
// pin vouches for) — retaining the raw bytes for the digest. No extends-merge
// (the walk is structural). A non-Component cache slot (kind mismatch) falls
// through so the caller routes the URI to the recipe shell. Returns ok=false when
// neither copy holds the Component, which leaves the registry to the base. A
// tier2Skip (drifted cache) returns false — the entity is unavailable for this
// request, surfaced upstream rather than self-healed.
//
// It has no registry tier, and that is deliberate rather than an omission: see
// lazyClosureLookup for why every registry read of the walk belongs to the base.
//
// While the view is probing it answers ok, with no resolution, wherever a copy
// holds the Component, and digests nothing: a probe needs only to know that the
// registry is not asked. A cache slot that verifies against its pin counts as held
// before its document is read, because the probe cannot lay it out
// (layOutRegistryDocument) and the read outside the probe that can is the one that
// would refuse a slot whose document does not parse.
func (l *LazyLookup) resolveComponentForClosure(uri string) (closure.Resolution, bool, error) {
	if comp, doc, ok := l.tier1ReadComponentDocument(uri); ok {
		if l.probing {
			return closure.Resolution{}, true, nil
		}
		res, err := l.closureResolution("Component", entityIndexKey(comp.Metadata.Name, comp.Metadata.Version), doc.path, comp.Metadata.Version)
		return res, err == nil, err
	}
	if bytes, manifest, slot, outcome := l.tier2Verified(componentKind, uri); outcome == tier2Use {
		if l.probing {
			return closure.Resolution{}, true, nil
		}
		if path, doc, ok := l.layOutRegistryDocument(slot, bytes, uri); ok {
			if comp, err := parseComponentEntity(doc, path); err == nil {
				l.retainEntityBytes(entityBytesKey("Component", entityIndexKey(comp.Metadata.Name, comp.Metadata.Version)), bytes)
				res, rerr := cacheHitResolution(closureVersion(uri, comp.Metadata.Version), bytes, manifest)
				return res, rerr == nil, rerr
			}
		}
	}
	return closure.Resolution{}, false, nil
}

// resolveFeatureForClosure mirrors resolveComponentForClosure for the Feature
// surface, and reads no registry for the same reason.
func (l *LazyLookup) resolveFeatureForClosure(uri string) (closure.Resolution, bool, error) {
	if feat, doc, ok := l.tier1ReadFeatureDocument(uri); ok {
		if l.probing {
			return closure.Resolution{}, true, nil
		}
		res, err := l.closureResolution("Feature", entityIndexKey(feat.Metadata.Name, feat.Metadata.Version), doc.path, feat.Metadata.Version)
		return res, err == nil, err
	}
	if bytes, manifest, slot, outcome := l.tier2Verified(featureKind, uri); outcome == tier2Use {
		if l.probing {
			return closure.Resolution{}, true, nil
		}
		if path, doc, ok := l.layOutRegistryDocument(slot, bytes, uri); ok {
			if feat, err := parseFeatureEntity(doc, path); err == nil {
				l.retainEntityBytes(entityBytesKey("Feature", entityIndexKey(feat.Metadata.Name, feat.Metadata.Version)), bytes)
				res, rerr := cacheHitResolution(closureVersion(uri, feat.Metadata.Version), bytes, manifest)
				return res, rerr == nil, rerr
			}
		}
	}
	return closure.Resolution{}, false, nil
}

// closureResolution builds the closure.Resolution for an entity the lazy view read
// from the catalog-directory document at document, mirroring
// catalogLookup.tier1CatalogEntity: the entity row's digest over what a
// publication of it carries — the raw bytes retained under the entity's own
// identity and every file they declare beside them (AuthoredEntityDigest), with
// any lock the view holds as unwritten read in place of the one on disk —
// reported at resolvedVersion as served from a catalog directory, the tag the
// eager path reports, so a drift compare never differs on it. It is reported at
// the version the select chose — its metadata.version, as the eager catalog
// reports it — so a caret reference is recorded at the version it resolved to. A
// cache hit is not described here but through cacheHitResolution, so it reports
// the manifest it holds as every cache-tier read does.
func (l *LazyLookup) closureResolution(kind, identityKey, document, resolvedVersion string) (closure.Resolution, error) {
	d, err := authoredEntityDigest(l.entityBytes[entityBytesKey(kind, identityKey)], document, l.unwrittenLocks)
	if err != nil {
		return closure.Resolution{}, fmt.Errorf("catalog: %s %s: %w", kind, identityKey, err)
	}
	return closure.Resolution{
		ResolvedVersion: resolvedVersion,
		Digest:          d,
		ResolutionPath:  closure.ResolutionPathCatalog,
	}, nil
}

// closureVersion is the version an entity the lazy view read from the content
// cache or a registry is reported at: the version the URI pins when it pins one,
// else the entity's own metadata.version.
func closureVersion(uri, metaVersion string) string {
	if _, v, hasV := resolver.SplitVersionedURI(uri); hasV && v != "" {
		return v
	}
	return metaVersion
}
