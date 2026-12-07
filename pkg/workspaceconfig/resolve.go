// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/machinedirs"
	"github.com/aggrega-ai/aggrega-cli/pkg/plugintype"
	"github.com/aggrega-ai/aggrega-cli/pkg/readscope"
)

// ConfigFilename is the single canonical basename of the per-directory
// workspace configuration file. Every discovery, cascade, and remediation
// site reads this one constant rather than re-spelling the literal, so the
// filename has exactly one definition across the product.
const ConfigFilename = ".aggrega-config.yaml"

// OfflineSettingKey is the authored key of the offline posture.
//
// It is a TOP-LEVEL key. The `workspace:` block is the root marker and admits
// only the root-defining catalog directories, so a reader told to write this
// key inside that block is told to write something the schema refuses — and
// refuses for the wrong reason, which sends them looking for a problem with the
// value rather than with the position.
//
// It is exported because the surfaces that tell a reader what to change have to
// name the key the loader actually reads: the refusal raised when the posture
// blocks an operation, and any other prose the product emits. A second spelling
// of the key inside a message is a spelling that goes on reading as correct
// after the key moves, which is exactly how the wrong one came to be shipped.
// The definition itself is the yaml tag on Config.Offline, because a struct tag
// cannot be written from a constant; a package guard holds the two together.
const OfflineSettingKey = "offline"

// PinSourcesAtPullKey and PinSourcesAtPushKey are the authored keys of the two
// operations' pin defaults.
//
// They are exported for the reason OfflineSettingKey is: the halt that stops an
// operation over an entity whose lock does not record its pins tells the reader
// which key to set, and it has to name the key the loader actually reads. Both
// are top-level keys. Their definition is the yaml tag on Config.PinSourcesAtPull
// and Config.PinSourcesAtPush, and a package guard holds each constant to its
// tag.
const (
	PinSourcesAtPullKey = "pin_sources_at_pull"
	PinSourcesAtPushKey = "pin_sources_at_push"
)

// AppendCIConfigFilename is the basename of the CI-owned additive overlay that
// sits beside the hand-authored ConfigFilename at any cascade directory. It is
// a separate file so an automated pipeline owns and may overwrite it wholesale
// without ever touching the developer's hand-authored base config.
//
// The overlay is additive-only and validates against the same
// aggrega-config-v1beta1 schema as the base file. For each of the five
// list-valued fields (catalog_dirs, the three plugin
// sockets governance/linter/importer, and the provider bindings) its
// entries — both the base list and any `_append` companion — are concatenated
// onto the resolved list in cascade order. It cannot remove or scalar-override anything the base declares: a
// scalar or map field carried in the overlay has no additive meaning, so it is
// ignored and named in a resolution warning rather than applied. The overlay
// never anchors a workspace root — only ConfigFilename with a top-level
// `workspace:` block does that — so dropping this file into a directory adds
// attachments without changing where the workspace begins.
const AppendCIConfigFilename = ".aggrega-config-append-ci.yaml"

// Marker identifies what anchored a workspace root, for the daemon's
// aggrega/initialize "workspaceMarker" wire token. The zero value
// MarkerNone reports an explicit --workspace-root (no marker consulted).
type Marker int

const (
	// MarkerNone reports that an explicit root was supplied (the
	// --workspace-root flag) and no marker was consulted.
	MarkerNone Marker = iota
	// MarkerConfig reports a `.aggrega-config.yaml` carrying a
	// `workspace:` block anchored the root.
	MarkerConfig
	// MarkerAggregaDir reports a `.aggrega/` directory anchored the root.
	MarkerAggregaDir
	// MarkerAggregateGlob reports an `aggregate*.yaml` file anchored the root.
	MarkerAggregateGlob
	// MarkerReleaseGlob reports a `release*.yaml` file anchored the root.
	MarkerReleaseGlob
	// MarkerManifestGlob reports a `manifest*.yaml` file anchored the root.
	MarkerManifestGlob
	// MarkerCWD reports that no marker was found and the start directory
	// was used as the root.
	MarkerCWD
)

// String returns the stable wire token for m, consumed by
// aggrega/initialize's "workspaceMarker" field. MarkerNone and MarkerCWD
// return "" — there is no marker to report.
func (m Marker) String() string {
	switch m {
	case MarkerConfig:
		return "config"
	case MarkerAggregaDir:
		return "directory"
	case MarkerAggregateGlob:
		return "aggregate-glob"
	case MarkerReleaseGlob:
		return "release-glob"
	case MarkerManifestGlob:
		return "manifest-glob"
	default:
		return ""
	}
}

// ResolvedWorkspace is the opaque result of Resolve: the absolute workspace
// root, the cascade-merged Config, the highest-precedence Source that
// contributed, the marker that anchored the root, and the ordered list of
// config files that contributed (lowest precedence first), which a command may
// present to show the resolution provenance. It is constructed only by Resolve — it has
// no exported fields and no exported constructor — so a caller cannot
// fabricate or mutate a resolved workspace; the only way to obtain one is to
// run the single resolution path.
type ResolvedWorkspace struct {
	root     string
	config   Config
	source   Source
	marker   Marker
	files    []string
	warnings []string

	// configFiles is how many leading entries of files are config file paths.
	// The remainder are the environment overlay's pseudo-entries, which are
	// appended after them. Recording the boundary where it is created keeps the
	// "did a file contribute?" question off the rendering convention that marks
	// an environment entry, so a reader of that question never has to parse one.
	configFiles int

	// start, flagRoot, and lookup capture the exact inputs of the resolution
	// that produced this value, so a second pass can re-run the single merge
	// path with only the global file layer suppressed (the reproducibility
	// provenance in GlobalOnlyBuildCritical). They are not part of the resolved
	// result an ordinary consumer reads.
	start    string
	flagRoot string
	lookup   func(string) string

	// withoutGlobal records that the resolution left the global file layer out
	// (ResolveWithoutGlobal), so a resolution taken again from its inputs for
	// another start (ForSubject) leaves it out too.
	withoutGlobal bool

	// platform is the platform whose conventions place the files that belong to
	// the machine rather than to the workspace — the global configuration file
	// read beneath the cascade and written by a global write, and the root the
	// machine-wide caches live under. It is the host for every production
	// resolution, and it travels with the lookup because the two together are
	// the view of the machine this resolution was taken against.
	platform machinedirs.Platform

	// flags records the command-line layer WithFlags applied on top of the
	// merge, so the per-value provenance report can attribute a setting the
	// invocation determined to the flag that determined it. It is empty on a
	// resolution no surface overlaid, which is every surface that has no
	// command line.
	flags FlagOverlay

	// catalogDirsFrom records where each entry of config.Workspace.CatalogDirs
	// was written, entry for entry (catalogDirEntries), so a refusal of a listed
	// catalog directory names the file and line listing it. It is nil on a
	// resolution that kept no record, and a refusal then names the setting.
	catalogDirsFrom []catalogDirEntry
}

// Root returns the absolute workspace root directory.
func (r *ResolvedWorkspace) Root() string { return r.root }

// Config returns the cascade-merged effective configuration.
func (r *ResolvedWorkspace) Config() Config { return r.config }

// Source returns the highest-precedence layer that contributed.
func (r *ResolvedWorkspace) Source() Source { return r.source }

// Marker returns what anchored the root (for the daemon wire token).
func (r *ResolvedWorkspace) Marker() Marker { return r.marker }

// ContributingFiles returns the layers that contributed to the merge, lowest
// precedence first: the absolute paths of the config files (global, then tree
// files farthest-from-root last), then one entry per environment variable the
// overlay applied, each rendered as its name behind a "$". Empty when only
// Default() applied. This ordered list is the resolution-provenance data surface
// a command may present so an operator can see what applied, and it is a display
// surface — a caller asking whether a config FILE contributed reads
// ConfigFileContributed rather than re-reading the "$" convention.
func (r *ResolvedWorkspace) ContributingFiles() []string {
	out := make([]string, len(r.files))
	copy(out, r.files)
	return out
}

// ConfigFileContributed reports whether any configuration file contributed to
// the merge — the global file or any file in the workspace-tree cascade,
// including a CI-owned overlay. It is false when nothing but Default() and the
// environment overlay applied, which is what a freshly installed binary meets:
// an exported variable is not a configuration file and does not make one exist.
func (r *ResolvedWorkspace) ConfigFileContributed() bool {
	return r != nil && r.configFiles > 0
}

// Warnings returns non-fatal advisories accumulated during resolution, in a
// stable order. The CI-owned additive overlay contributes one entry per
// non-additive key it declared — such a key is ignored (the overlay is
// additive-only) and named here so the CI author learns the file cannot
// scalar-override the base. Empty when nothing warned.
func (r *ResolvedWorkspace) Warnings() []string {
	out := make([]string, len(r.warnings))
	copy(out, r.warnings)
	return out
}

// Resolve performs the whole workspace-resolution job from a starting
// directory: discover the root, cascade-collect the `.aggrega-config.yaml`
// files from the root down to start, merge them (with the global
// $AGGREGA_CONFIG layer beneath and Default() at the base), and return the
// opaque result.
//
// Root precedence: flagRoot (the --workspace-root override), which must be an
// existing folder ([NamedRootDir]) > the nearest
// ancestor whose `.aggrega-config.yaml` carries a `workspace:` block > the
// nearest ancestor carrying a heuristic marker (`.aggrega/`, `aggregate*.yaml`,
// `release*.yaml`, `manifest*.yaml`) > start itself, which
// [ResolvedWorkspace.FoundNoWorkspace] reports. A bare
// `.aggrega-config.yaml` (no `workspace:` block) does NOT anchor a root — it
// still contributes to the cascade, but cannot hijack the root (the failure
// mode where a home/global settings file marks every directory as a root).
// Where that last fallback was taken from the working directory with nothing
// named, a run about a Release or document named by an absolute path asks
// [ResolvedWorkspace.ForSubject] for the workspace that file's folder resolves.
//
// Cascade: every `.aggrega-config.yaml` from the root down to start
// contributes; nearer-to-start overrides farther via the existing
// whole-replace + `_append` semantics, generalized from three fixed layers to
// N. The `workspace:`-bearing root config caps the cascade — files above the
// root are not collected. At each cascade directory a CI-owned overlay
// (AppendCIConfigFilename), when present, folds additively into the same
// `_append` pool in cascade order — it never whole-replaces a base scalar and
// never anchors the root.
//
// Every file the cascade merges is workspace content and is held to the root the
// way every read of workspace content is ([readscope.CheckConfigurationRead]): a
// file that is a link leading out of the workspace is not read, and the
// resolution halts naming the link. The global layer is not a workspace file and
// is read wherever it was named.
//
// Environment overlay: a top layer above the merged config and below any CLI
// flag the command applies, so the effective ladder is flag > environment >
// config > default. The optional look reads the environment; when omitted (or
// nil) the production os.Getenv is used. A test or the daemon passes an
// explicit, frozen lookup so resolution stays deterministic and parallel-safe.
//
// The files that belong to the machine rather than to the workspace are placed
// by the conventions of the platform this program runs on; ResolveOn names
// another.
func Resolve(start, flagRoot string, look ...func(string) string) (*ResolvedWorkspace, error) {
	return ResolveOn(machinedirs.Host(), start, flagRoot, lookupOrGetenv(look))
}

// ResolveOn is Resolve for a stated platform rather than the one this program
// runs on. The platform decides where the global configuration file is looked
// for when nothing names one, which file a global write goes to, and where the
// machine-wide caches are kept (see machinedirs). Every production resolution
// passes the host, which is what Resolve does; a caller states another platform
// to resolve a whole machine of that kind from a frozen lookup. A nil lookup
// reads the process environment.
func ResolveOn(platform machinedirs.Platform, start, flagRoot string, lookup func(string) string) (*ResolvedWorkspace, error) {
	lookup = lookupOrGetenv([]func(string) string{lookup})
	rw, err := resolve(start, flagRoot, lookup, platform, false, nil)
	if err != nil {
		return nil, err
	}
	rw.start = start
	rw.flagRoot = flagRoot
	rw.lookup = lookup
	return rw, nil
}

// ResolveWithoutGlobal resolves the workspace root and tree cascade without
// reading the global config layer, for a command that is about to write the
// global config and therefore must not fail when that file does not yet exist.
// It otherwise mirrors Resolve — the same root discovery, tree cascade,
// defaults, and environment overlay — and shares its variadic-lookup default of
// the process environment. Only the global-layer read is skipped; a command
// that needs the merged global config must use Resolve instead.
func ResolveWithoutGlobal(start, flagRoot string, look ...func(string) string) (*ResolvedWorkspace, error) {
	return ResolveWithoutGlobalOn(machinedirs.Host(), start, flagRoot, lookupOrGetenv(look))
}

// ResolveWithoutGlobalOn is ResolveWithoutGlobal for a stated platform, as
// ResolveOn is Resolve for one. A nil lookup reads the process environment.
func ResolveWithoutGlobalOn(platform machinedirs.Platform, start, flagRoot string, lookup func(string) string) (*ResolvedWorkspace, error) {
	lookup = lookupOrGetenv([]func(string) string{lookup})
	rw, err := resolve(start, flagRoot, lookup, platform, true, nil)
	if err != nil {
		return nil, err
	}
	rw.start = start
	rw.flagRoot = flagRoot
	rw.lookup = lookup
	rw.withoutGlobal = true
	return rw, nil
}

// lookupOrGetenv returns the first lookup look carries, or the process
// environment's when it carries none or a nil one — the default every
// resolution entry point shares.
func lookupOrGetenv(look []func(string) string) func(string) string {
	if len(look) > 0 && look[0] != nil {
		return look[0]
	}
	return os.Getenv
}

// resolve is the single workspace-resolution merge path Resolve wraps. It runs
// the whole job — root discovery, the tree cascade, the global layer, the
// `_append` composition, and the environment overlay — against an already-
// resolved lookup, on the platform whose conventions place the global file.
// When skipGlobal is true it omits the global file layer
// (leaving the tree cascade, defaults, and environment overlay untouched), so a
// second pass can attribute which build-critical bindings originated only in the
// global file. There is no re-implemented merge: both the full and the tree-only
// resolution run this one function.
//
// hold is nil for every resolution but the one a held view is built from
// ([ResolveOrHold]). With it nil, a configuration file leading out of the
// workspace halts the resolution, as above. With it set, such a file is recorded
// in hold and passed over unread, and the cascade goes on: every other held file
// is recorded the same way, and every other file is read as above, so one that
// does not load fails the resolution here too. Where any file was recorded the
// resolution stops after the cascade and returns a nil workspace and a nil error:
// what the remaining layers would merge to is not a configuration anybody wrote,
// so their merge is used for nothing and is never validated as a whole.
func resolve(start, flagRoot string, lookup func(string) string, platform machinedirs.Platform, skipGlobal bool, hold *configurationHold) (*ResolvedWorkspace, error) {
	if platform == "" {
		platform = machinedirs.Host()
	}
	if start == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("workspaceconfig: getwd: %w", err)
		}
		start = cwd
	}
	absStart, err := filepath.Abs(start)
	if err != nil {
		return nil, fmt.Errorf("workspaceconfig: resolve start %s: %w", start, err)
	}

	root, marker, err := discoverRoot(absStart, flagRoot)
	if err != nil {
		return nil, err
	}

	// An explicit --workspace-root pins the root; the cascade then collects
	// only that root's config (not a walk from a working directory that may
	// sit outside the pinned root). Discovery mode cascades from root→start.
	if flagRoot != "" {
		absStart = root
	}

	merged := Default()
	source := SourceDefaults
	var contributing []string
	var appendLayers []appendSlices
	var warnings []string
	var signingPolicy signingPolicyAccumulator
	// Where each plugin-attachment entry the composition below assembles was
	// written, recorded as each layer is read and before any path in it is
	// anchored.
	attachmentsFrom := newAttachmentOrigins()
	// Where each catalog directory of the workspace's composed list was written,
	// recorded the same way.
	var catalogDirsFrom catalogDirEntries

	// Global layer (the explicitly named file, or the platform's default
	// location), beneath all tree files. Suppressed for the tree-only provenance
	// pass so the same merge path yields the workspace-tree-only view against
	// which the full resolution is diffed.
	if !skipGlobal {
		globalCfg, globalLoaded, globalPath, err := loadGlobalLayer(platform, lookup)
		if err != nil {
			return nil, err
		}
		if globalLoaded {
			gdir := filepath.Dir(globalPath)
			attachmentsFrom.fromConfigFile(globalPath, globalCfg)
			catalogDirsFrom.fromConfigFile(globalPath, globalCfg)
			ga := captureAppends(globalCfg)
			resolveAppendPaths(&ga, gdir)
			appendLayers = append(appendLayers, ga)
			signingPolicy.add(globalCfg.Signing)
			stripAppends(&globalCfg)
			resolveConfigPaths(&globalCfg, gdir)
			merged = globalCfg
			source = SourceGlobal
			contributing = append(contributing, globalPath)
		}
	}

	// Tree layers, farthest-from-start first (lowest precedence) to
	// nearest-to-start last (highest precedence). Relative path fields resolve
	// against the directory of the file that declared them (per layer), so the
	// merged Config carries absolute paths. Each directory contributes its base
	// `.aggrega-config.yaml` (whole-replace + `_append`) first, then its CI-owned
	// overlay (additive-only), so a CI attachment always lands after the base
	// entries it sits beside.
	//
	// Every file the cascade merges is workspace content, so each is held to the
	// workspace root before it is read: a file that is a link leading out of the
	// workspace — or one reached through a directory link leading out — is neither
	// read nor used, and the resolution halts naming the link rather than carrying
	// on without it. Carrying on would configure the workspace from what remained,
	// the defaults among it, and every command would then run on a configuration
	// nobody wrote while reading as though it ran on the one somebody did.
	//
	// A resolution keeping a held view (hold set) records such a file instead and
	// passes it over unread; it is the same judgement, asked here in both cases.
	for _, dir := range cascadeDirs(root, absStart) {
		basePath := filepath.Join(dir, ConfigFilename)
		baseReadable := true
		if err := readscope.CheckConfigurationRead(root, basePath); err != nil {
			if hold == nil {
				return nil, err
			}
			hold.record(basePath)
			baseReadable = false
		}
		if baseReadable && configFilePresent(basePath) {
			raw, lerr := load(basePath)
			if lerr != nil {
				return nil, lerr
			}
			attachmentsFrom.fromConfigFile(basePath, raw)
			catalogDirsFrom.fromConfigFile(basePath, raw)
			la := captureAppends(raw)
			resolveAppendPaths(&la, dir)
			appendLayers = append(appendLayers, la)
			signingPolicy.add(raw.Signing)

			overlaid, oerr := loadOverlayInto(basePath, merged)
			if oerr != nil {
				return nil, oerr
			}
			stripAppends(&overlaid)
			// Absolute values carried from prior (farther) layers skip; only the
			// relative fields this layer wrote resolve against this layer's dir.
			resolveConfigPaths(&overlaid, dir)
			merged = overlaid
			source = SourceWorkspace
			contributing = append(contributing, basePath)
		}

		ciPath := filepath.Join(dir, AppendCIConfigFilename)
		ciReadable := true
		if err := readscope.CheckConfigurationRead(root, ciPath); err != nil {
			if hold == nil {
				return nil, err
			}
			hold.record(ciPath)
			ciReadable = false
		}
		if ciReadable && configFilePresent(ciPath) {
			ciCfg, ignored, cerr := loadCIOverlay(ciPath)
			if cerr != nil {
				return nil, cerr
			}
			attachmentsFrom.fromCIOverlay(ciPath, ciCfg)
			catalogDirsFrom.fromCIOverlay(ciPath, ciCfg)
			ci := foldCIAdditive(ciCfg)
			resolveAppendPaths(&ci, dir)
			appendLayers = append(appendLayers, ci)
			signingPolicy.add(ciCfg.Signing)
			contributing = append(contributing, ciPath)
			for _, key := range ignored {
				warnings = append(warnings, fmt.Sprintf(
					"%s: ignoring non-additive key %q (the CI-owned overlay is additive-only and cannot override the base config)", ciPath, key))
			}
		}
	}

	if hold.holds() {
		hold.root, hold.marker = root, marker
		return nil, nil
	}

	applyAppends(&merged, appendLayers...)
	composeRepeats(&merged, &attachmentsFrom, &catalogDirsFrom)

	// A capability may bind exactly one provider plugin. Duplicates can arise
	// only after compose — within one layer's base list, or across the cascade
	// and its `_append` companions — so the check runs on the composed list.
	if err := checkUniqueProviderTargets(merged.Plugins.Providers, attachmentsFrom.providers.composed()); err != nil {
		return nil, err
	}

	// An importer is attached by exactly one importer entry, the one that chooses
	// its version and hands it its with-config, so a second entry naming it would
	// be read by nothing. Duplicates arise as the provider ones do, so the check
	// runs on the composed list too — and names the file each entry was written
	// in, which the composed list no longer carries. The governance and linter
	// lists are not judged: a plugin may be attached to them more than once.
	if err := checkUniqueImporterAttachments(merged.Plugins.Importer, attachmentsFrom.importer.composed()); err != nil {
		return nil, err
	}

	// The cross-cutting sockets attach by uri; their plugins serve no
	// capability, so a capability binding on one of them can never resolve.
	// Catch it at load on the composed lists rather than as a late resolve miss.
	if err := checkCrossCuttingSocketAttach(merged.Plugins, &attachmentsFrom); err != nil {
		return nil, err
	}

	// The provider socket drives a fixed set of phase-keyed exports and takes
	// its render configuration from the Recipe, so `function` and `with` have no
	// referent on a provider binding. Reject them at authoring on the composed
	// list rather than silently dropping them.
	if err := checkInertProviderFields(merged.Plugins.Providers, attachmentsFrom.providers.composed()); err != nil {
		return nil, err
	}

	// The importer socket reads no role either: the governance role is read on a
	// governance entry only. Reject it on the composed list, where the append
	// companions have already joined the base.
	if err := checkInertImporterFields(merged.Plugins.Importer, attachmentsFrom.importer.composed()); err != nil {
		return nil, err
	}

	// A binding is consulted under the bare capability a Recipe asks for, and a
	// Recipe's reference is split at its last colon, so a capability carrying one
	// is a binding nothing can reach. Refuse it on the composed list, where the
	// append companions have already joined the base.
	if err := checkProviderCapabilityNames(merged.Plugins.Providers); err != nil {
		return nil, err
	}

	// Each governance attachment's role fixes which pipeline runner (and facet)
	// dispatches it; the dispatch reads attachments by role, so a missing or
	// unknown role would silently attach to no runner. Reject it at authoring on
	// the composed list rather than letting the attachment drop out unnoticed.
	if err := checkGovernanceRoles(merged.Plugins.Governance, attachmentsFrom.governance.composed()); err != nil {
		return nil, err
	}

	// Environment overlay: the top config layer, above the merged file cascade
	// and below the CLI flags the command applies. A SET variable wins over the
	// config value; an unset one falls through.
	envContributing, err := applyEnvOverlay(&merged, lookup)
	if err != nil {
		return nil, err
	}
	catalogDirsFrom.fromEnvironment(envContributing, merged.Workspace.CatalogDirs)
	// Everything collected so far is a config file path. The environment
	// pseudo-entries start here, so this is the boundary between the two and the
	// one place it can be recorded without re-deriving it from how an entry reads.
	configFiles := len(contributing)
	for _, name := range envContributing {
		contributing = append(contributing, "$"+name)
	}

	// The default registry may name a registries entry rather than a host. It is
	// resolved to the host it stands for here, once, over every layer: the entry
	// may be declared by any layer and the environment sets the default after all
	// of them, so this is the first point at which both are known. Every reader of
	// the resolved configuration then reads that one location.
	if err := resolveDefaultRegistry(&merged, contributing, lookup); err != nil {
		return nil, err
	}

	// Compose the org signing policy across every layer plus the environment
	// overlay. This is a scoped exception to the whole-replace-per-layer rule:
	// `required` OR-folds and `kinds` unions, so a lower-precedence layer cannot
	// shadow a higher one and the policy cannot be removed by an ordinary config
	// edit. Kept separate from applyAppends, which owns the six list fields.
	signingPolicy.composeInto(&merged)

	return &ResolvedWorkspace{
		root:            root,
		config:          merged,
		source:          source,
		marker:          marker,
		files:           contributing,
		warnings:        warnings,
		configFiles:     configFiles,
		platform:        platform,
		catalogDirsFrom: catalogDirsFrom.composed(),
	}, nil
}

// configFilePresent reports whether a configuration file is present at path. It
// is asked only of a file the read judgement let through, so a held file is not
// even looked at.
func configFilePresent(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// discoverRoot determines the workspace root and the marker that anchored it,
// honoring the precedence documented on Resolve. absStart must be absolute.
//
// A named root is the root as it stands, so it must be a folder that exists: one
// that does not is refused here (NamedRootDir), before anything else the
// resolution does, rather than resolved as an empty workspace in which nothing is
// found and the fault reads as a configuration problem rather than a mistyped
// path.
func discoverRoot(absStart, flagRoot string) (root string, marker Marker, err error) {
	if flagRoot != "" {
		abs, nerr := NamedRootDir(flagRoot)
		if nerr != nil {
			return "", MarkerNone, nerr
		}
		return abs, MarkerNone, nil
	}

	// Walk up from start. The nearest `workspace:`-bearing config wins
	// outright. Otherwise remember the nearest heuristic marker as a
	// fallback and keep climbing in case a `workspace:` config sits above.
	fallbackRoot := ""
	fallbackMarker := MarkerNone
	dir := absStart
	for {
		cfgPath := filepath.Join(dir, ConfigFilename)
		if data, rerr := os.ReadFile(cfgPath); rerr == nil {
			if hasWorkspaceKey(data) {
				return dir, MarkerConfig, nil
			}
		}
		if fallbackRoot == "" {
			if hm := heuristicMarker(dir); hm != MarkerNone {
				fallbackRoot = dir
				fallbackMarker = hm
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	if fallbackRoot != "" {
		return fallbackRoot, fallbackMarker, nil
	}
	return absStart, MarkerCWD, nil
}

// heuristicMarker reports the highest-priority heuristic marker present in
// dir, or MarkerNone. Lockfile-suffixed glob matches (*.lock.yaml) are
// excluded so a generated lockfile never anchors a root.
func heuristicMarker(dir string) Marker {
	if fi, err := os.Stat(filepath.Join(dir, ".aggrega")); err == nil && fi.IsDir() {
		return MarkerAggregaDir
	}
	for _, m := range []struct {
		prefix string
		marker Marker
	}{
		{"aggregate", MarkerAggregateGlob},
		{"release", MarkerReleaseGlob},
		{"manifest", MarkerManifestGlob},
	} {
		if globPrefixPresent(dir, m.prefix) {
			return m.marker
		}
	}
	return MarkerNone
}

// globPrefixPresent reports whether dir contains a file matching
// `<prefix>*.yaml` or `<prefix>*.yml`, excluding `*.lock.yaml` lockfiles.
func globPrefixPresent(dir, prefix string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := filepath.Ext(name)
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if strings.HasSuffix(name, ".lock.yaml") || strings.HasSuffix(name, ".lock.yml") {
			continue
		}
		return true
	}
	return false
}

// cascadeDirs returns the directories from root down to start (inclusive),
// ordered farthest-from-start (root) first so the caller applies them
// lowest-precedence first. start and root must both be absolute, with root an
// ancestor of (or equal to) start. Every such directory is a cascade layer
// whether or not it holds a config file — the caller stats each candidate file
// per directory, so a directory carrying only a CI-owned overlay still
// contributes.
func cascadeDirs(root, start string) []string {
	var dirs []string
	dir := start
	for {
		dirs = append(dirs, dir)
		if dir == root {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	// dirs is start..root (nearest first); reverse to root..start.
	sort.Sort(sort.Reverse(byPathDepth(dirs)))
	return dirs
}

// byPathDepth orders paths by descending depth (more separators first), so a
// reverse sort yields shallowest (root) first. Paths share a common ancestor
// chain, so separator count is a faithful depth proxy.
type byPathDepth []string

func (b byPathDepth) Len() int      { return len(b) }
func (b byPathDepth) Swap(i, j int) { b[i], b[j] = b[j], b[i] }
func (b byPathDepth) Less(i, j int) bool {
	return strings.Count(b[i], string(os.PathSeparator)) > strings.Count(b[j], string(os.PathSeparator))
}

// resolveFilesystemPath resolves a relative catalog directory against dir,
// returning an absolute path. Empty and already-absolute values pass through.
// This is the cascade's counterpart to the entity-source convention catalog
// loading uses: "relative" always means relative to the config file that wrote
// the value.
func resolveFilesystemPath(dir, v string) string {
	if v == "" || filepath.IsAbs(v) {
		return v
	}
	if abs, err := filepath.Abs(filepath.Join(dir, v)); err == nil {
		return abs
	}
	return v
}

// LooksLikeOCIURI reports whether uri is a registry reference rather than a
// filesystem path: an `oci://` scheme, an aggrega-hub host, or the
// `<host>/<path>:<tag>` shape (a slash and a colon, not absolute). Such URIs
// are NOT declaring-file-relative paths and are left untouched by resolution;
// every consumer that must distinguish a registry plugin from a local one
// shares this one predicate.
func LooksLikeOCIURI(uri string) bool {
	if strings.HasPrefix(uri, "oci://") {
		return true
	}
	if strings.Contains(uri, ".aggrega.ai") || strings.Contains(uri, "hub.aggrega.ai") {
		return true
	}
	if !filepath.IsAbs(uri) && strings.Contains(uri, "/") && strings.Contains(uri, ":") {
		return true
	}
	return false
}

// resolveConfigPaths resolves a layer's relative BASE path fields against dir,
// the directory of the config file that declared them. Which fields those are is
// stated by the body below and is deliberately not repeated here: a list beside
// the calls it describes goes stale at the next field that joins them, and
// nothing compares the two.
//
// Absolute values carried from a farther-out layer pass through, so calling this
// after each layer's overlay is idempotent: only the relative fields this layer
// wrote are anchored.
func resolveConfigPaths(cfg *Config, dir string) {
	for i, d := range cfg.Workspace.CatalogDirs {
		cfg.Workspace.CatalogDirs[i] = resolveFilesystemPath(dir, d)
	}
	resolvePluginURIs(cfg.Plugins.Governance, dir)
	resolvePluginURIs(cfg.Plugins.Linter, dir)
	resolvePluginURIs(cfg.Plugins.Importer, dir)
	// The listener's certificate and key are declaring-file-relative on the same
	// terms as every path above: the reader who wrote them named a file beside
	// the configuration that names it, and resolving them anywhere else would
	// make where the process looks depend on the directory it happened to be
	// launched from.
	cfg.MCP.TLS.CertFile = resolveFilesystemPath(dir, cfg.MCP.TLS.CertFile)
	cfg.MCP.TLS.KeyFile = resolveFilesystemPath(dir, cfg.MCP.TLS.KeyFile)
	cfg.MCP.Authorization.JWKSFile = resolveFilesystemPath(dir, cfg.MCP.Authorization.JWKSFile)
}

// resolveAppendPaths resolves a captured layer's relative `_append` path fields
// against dir before the cascade concatenates them, so each layer's appended
// entries anchor to their own declaring file rather than the merge's.
func resolveAppendPaths(a *appendSlices, dir string) {
	for i, d := range a.CatalogDirs {
		a.CatalogDirs[i] = resolveFilesystemPath(dir, d)
	}
	resolvePluginURIs(a.Governance, dir)
	resolvePluginURIs(a.Linter, dir)
	resolvePluginURIs(a.Importer, dir)
}

// resolvePluginURIs resolves each ref's relative filesystem URI against dir,
// and likewise each of the ref's declared With.Sources entries. Registry
// references (LooksLikeOCIURI) and already-absolute paths are left untouched —
// only a local, declaring-file-relative path is anchored. Source entries are
// always local files (never a registry reference), so they are anchored on the
// absolute/relative test alone. Anchoring against dir here means an append
// layer's sources anchor to their own declaring file, exactly as its URI does.
func resolvePluginURIs(refs []PluginRef, dir string) {
	for i := range refs {
		u := refs[i].URI
		if u != "" && !filepath.IsAbs(u) && !LooksLikeOCIURI(u) {
			if abs, err := filepath.Abs(filepath.Join(dir, u)); err == nil {
				refs[i].URI = abs
			}
		}
		if refs[i].With != nil {
			for j, src := range refs[i].With.Sources {
				refs[i].With.Sources[j] = resolveFilesystemPath(dir, src)
			}
		}
	}
}

// loadGlobalLayer reads the global config layer that sits beneath every
// tree file. When AGGREGA_CONFIG is set — directly, or by the --config flag the
// lookup carries — it names an explicit path: the path overrides the default
// location, so a missing file is an error rather than a silent fallback. When
// it is unset the platform's default location (machinedirs.GlobalConfigFile) is
// auto-loaded if that file exists; if it does not, there is no global layer
// (the cascade's tree files and Default() suffice). Every environment read goes
// through lookup so resolution is deterministic and parallel-safe.
func loadGlobalLayer(platform machinedirs.Platform, lookup func(string) string) (cfg Config, loaded bool, path string, err error) {
	if v := lookup(EnvConfigOverride); v != "" {
		if _, statErr := os.Stat(v); statErr != nil {
			if errors.Is(statErr, fs.ErrNotExist) {
				return Config{}, false, "", &GlobalConfigNotFoundError{path: v}
			}
			return Config{}, false, "", fmt.Errorf("cannot read the global configuration file named by --config or %s at %s: %w", EnvConfigOverride, v, statErr)
		}
		cfg, err = load(v)
		if err != nil {
			return Config{}, false, "", fmt.Errorf("load the global configuration file %s: %w", v, err)
		}
		return cfg, true, v, nil
	}

	defaultPath, ok := machinedirs.GlobalConfigFile(platform, lookup)
	if !ok {
		return Default(), false, "", nil
	}
	if _, statErr := os.Stat(defaultPath); statErr != nil {
		return Default(), false, "", nil
	}
	cfg, err = load(defaultPath)
	if err != nil {
		return Config{}, false, "", fmt.Errorf("load the global configuration file %s: %w", defaultPath, err)
	}
	return cfg, true, defaultPath, nil
}

// GlobalConfigNotFoundError reports that the global configuration file named
// explicitly for this run — by the --config flag or the AGGREGA_CONFIG
// environment variable — does not exist.
//
// A file named on purpose and not there is a loud error rather than a fall back
// to the default location, because the reader asked for that file. Its message
// is one sentence ending with the path, so a reader can copy it, and it carries
// neither the system call that looked nor the operating system's own wording,
// which varies with the machine's language. It unwraps to fs.ErrNotExist.
//
// It is a type so a caller that is about to create the file — or that can do its
// work without the global layer, such as registering the commands a project's
// own files declare — can tell this condition apart from every other failure to
// resolve, with errors.As.
type GlobalConfigNotFoundError struct{ path string }

func (e *GlobalConfigNotFoundError) Error() string {
	return fmt.Sprintf("the global configuration file named by --config or %s does not exist: %s", EnvConfigOverride, e.path)
}

// Path is the named file that does not exist.
func (e *GlobalConfigNotFoundError) Path() string { return e.path }

// Unwrap reports the condition as fs.ErrNotExist.
func (e *GlobalConfigNotFoundError) Unwrap() error { return fs.ErrNotExist }

// checkUniqueProviderTargets returns a wrapped ErrDuplicateProviderTarget when
// the composed provider list binds one capability more than once. The walk
// is in list order so the error names the first target seen twice, keeping the
// diagnostic deterministic for a given composed list.
//
// written is where each entry of providers was written, entry for entry. The
// refusal is annotated with the file that wrote the second entry binding the
// capability, the one the walk reports; nil written leaves it unannotated.
func checkUniqueProviderTargets(providers []PluginRef, written []attachmentEntry) error {
	seen := make(map[string]struct{}, len(providers))
	for i, ref := range providers {
		if _, dup := seen[ref.Capability]; dup {
			return locateEntry(fmt.Errorf("workspaceconfig: capability %q is bound to more than one provider plugin; keep exactly one plugins.providers entry per capability: %w", ref.Capability, ErrDuplicateProviderTarget()), written, len(providers), i)
		}
		seen[ref.Capability] = struct{}{}
	}
	return nil
}

// checkCrossCuttingSocketAttach returns a wrapped
// ErrCapabilityOnCrossCuttingSocket when any of the three cross-cutting socket
// lists (governance, linter, importer) carries a capability-bound entry.
// Those sockets attach their plugin directly by uri; the attached plugin serves
// no capability, so a capability lookup matches nothing. The lists are walked in
// a fixed order (governance, linter, importer) and each in list order, so
// the error names the first offending binding deterministically for a given
// composed config. The check keys only on the socket identity and a non-empty
// Capability — it never resolves, loads, or describes the referenced plugin.
//
// origins is where each entry of the three lists was written. The refusal is
// annotated with the file that wrote the offending entry; a nil origins leaves
// it unannotated.
func checkCrossCuttingSocketAttach(plugins PluginsConfig, origins *attachmentOrigins) error {
	sockets := []struct {
		name    string
		refs    []PluginRef
		written []attachmentEntry
	}{
		{"governance", plugins.Governance, nil},
		{"linter", plugins.Linter, nil},
		{"importer", plugins.Importer, nil},
	}
	if origins != nil {
		sockets[0].written = origins.governance.composed()
		sockets[1].written = origins.linter.composed()
		sockets[2].written = origins.importer.composed()
	}
	for _, socket := range sockets {
		for i, ref := range socket.refs {
			if ref.Capability != "" {
				return locateEntry(fmt.Errorf("workspaceconfig: the %s socket is bound by capability %q, but the cross-cutting sockets attach by uri: their plugin serves no capability, so a capability lookup matches nothing; attach it with `uri:` instead: %w", socket.name, ref.Capability, ErrCapabilityOnCrossCuttingSocket()), socket.written, len(socket.refs), i)
			}
		}
	}
	return nil
}

// checkInertProviderFields returns a wrapped ErrInertFieldOnProviderSocket when
// a provider-socket binding sets a field that has no referent on that socket:
// `function`, `with` or `role`. This enforces a general inert-by-design stance — a
// PluginRef field with no referent on a socket is rejected at authoring rather
// than silently dropped, so the operator learns the field is inert instead of
// quietly seeing it ignored.
//
// On the provider socket both fields are inert. A provider drives a fixed set of
// phase-keyed exports rather than one selectable entry, so `function` has no
// entry to name; and provider render configuration belongs in the Recipe, not
// the workspace provider binding, so `with` would misplace render config across
// the authoring boundary. The composed provider list is walked in list order,
// and each binding's `function` is checked before its `with`, so the wrapped
// error names the first offending binding deterministically for a given composed
// config. The check keys only on field presence; it never resolves, loads, or
// describes the referenced plugin.
//
// The two fields reach this check differently, and the difference is worth
// stating because only one of them can still produce the message below. The
// config schema declares `with` on a provider binding, so this check is the only
// gate for it. The schema does not declare `function` there, and every config
// file is validated against the schema before its typed decode, so a `function`
// authored in a file is refused by that validation first and the branch below
// does not run for it. The branch stays as the layer behind: the schema
// distribution is a separately versioned artifact this module pins, so a build
// resolving an older pin has no schema-level refusal, and this check is then the
// only thing standing between the author and a field that names nothing.
//
// written is where each entry of providers was written, entry for entry; the
// refusal is annotated with the file that wrote the offending binding, and nil
// written leaves it unannotated.
func checkInertProviderFields(providers []PluginRef, written []attachmentEntry) error {
	for i, ref := range providers {
		if ref.Function != "" {
			return locateEntry(fmt.Errorf("workspaceconfig: the provider socket binding for capability %q sets `function:`, but a provider drives a fixed set of phase-keyed exports rather than one selectable entry, so `function:` names nothing there; remove it: %w", ref.Capability, ErrInertFieldOnProviderSocket()), written, len(providers), i)
		}
		if ref.With != nil {
			return locateEntry(fmt.Errorf("workspaceconfig: the provider socket binding for capability %q sets `with:`, but provider render configuration belongs in the Recipe, not the workspace provider binding; remove it: %w", ref.Capability, ErrInertFieldOnProviderSocket()), written, len(providers), i)
		}
		if ref.Role != "" {
			return locateEntry(fmt.Errorf("the provider socket binding for capability %q sets `role:`, but the governance attachment role is read on a `governance` entry only, so `role:` names nothing on a provider binding; remove it: %w", ref.Capability, ErrInertFieldOnProviderSocket()), written, len(providers), i)
		}
	}
	return nil
}

// checkInertImporterFields returns a wrapped ErrInertFieldOnImporterSocket when
// an entry of the composed importer list sets `role`. The governance attachment
// role is read on a `governance` entry only, so on an importer entry it names
// nothing; it is rejected at authoring rather than silently dropped. The list is
// walked in list order, so the error names the first offending entry
// deterministically for a given composed config. The check keys only on field
// presence; it never resolves, loads, or describes the referenced plugin.
//
// written is where each entry of importers was written, entry for entry; a nil
// written, or one of a different length, leaves the refusal unannotated.
func checkInertImporterFields(importers []PluginRef, written []attachmentEntry) error {
	if len(written) != len(importers) {
		written = nil
	}
	for i, ref := range importers {
		if ref.Role != "" {
			return locateEntry(fmt.Errorf("the importer socket attachment for %q sets `role:`, but the governance attachment role is read on a `governance` entry only, so `role:` names nothing on an importer entry; remove it: %w", ref.URI, ErrInertFieldOnImporterSocket()), written, len(importers), i)
		}
	}
	return nil
}

// checkProviderCapabilityNames returns a wrapped
// ErrColonInProviderBindingCapability when a provider-socket binding names a
// capability containing a colon. A Recipe's capability reference is read as the
// capability name up to its last colon and a version pin after it, and a binding
// is looked up by that name, so a colon-bearing capability is one no Recipe can
// ever ask for. The composed list is walked in order, so the error names the
// first offending binding deterministically. The check keys only on the
// capability's text; it never resolves, loads, or describes the referenced
// plugin, and the binding's `uri`, which may legitimately end in `:<version>`,
// is not read.
func checkProviderCapabilityNames(providers []PluginRef) error {
	for _, ref := range providers {
		if strings.Contains(ref.Capability, ":") {
			return fmt.Errorf("the provider socket binding for capability %q: a Recipe's capability reference is read as the capability up to its last colon and a version pin after it, so the capability a binding names carries no colon; bind the capability name alone and let each Recipe pin the version it needs: %w",
				ref.Capability, ErrColonInProviderBindingCapability())
		}
	}
	return nil
}

// checkGovernanceRoles returns a wrapped ErrGovernanceRoleInvalid when a
// governance attachment carries no role, or a role that is not a known
// governance role. The role — not the plugin's declared kind — selects which
// pipeline runner (and therefore which facet) an attachment feeds, and the
// dispatch reads attachments by role, so an attachment with a missing or
// unknown role would attach to no runner and be silently ignored. This rejects
// it at authoring on the composed list, so a hand-edited config with a typo'd
// or absent role halts loudly rather than dropping the plugin. The list is
// walked in order so the error names the first offending attachment
// deterministically. The check keys only on the role value; it never resolves,
// loads, or describes the referenced plugin.
//
// written is where each attachment was written, entry for entry; the refusal is
// annotated with the file that wrote the offending attachment, and nil written
// leaves it unannotated.
func checkGovernanceRoles(governance []PluginRef, written []attachmentEntry) error {
	for i, ref := range governance {
		if _, ok := plugintype.GovernanceRoleTier(ref.Role); ok {
			continue
		}
		roles := plugintype.GovernanceRoles()
		names := make([]string, len(roles))
		for i, r := range roles {
			names[i] = string(r)
		}
		if ref.Role == "" {
			return locateEntry(fmt.Errorf("workspaceconfig: governance attachment %q declares no role; set `role:` to one of %s: %w",
				ref.URI, strings.Join(names, ", "), ErrGovernanceRoleInvalid()), written, len(governance), i)
		}
		return locateEntry(fmt.Errorf("workspaceconfig: governance attachment %q declares unknown role %q; use one of %s: %w",
			ref.URI, ref.Role, strings.Join(names, ", "), ErrGovernanceRoleInvalid()), written, len(governance), i)
	}
	return nil
}

// hasWorkspaceKey reports whether a config document carries a top-level
// `workspace:` key. Presence — not content — is the root marker: the typed
// Config cannot distinguish `workspace: {}` from an omitted block (yaml.v3
// treats them identically), so the decision is made on the raw document.
func hasWorkspaceKey(data []byte) bool {
	var probe map[string]any
	if err := yaml.Unmarshal(data, &probe); err != nil {
		return false
	}
	_, present := probe["workspace"]
	return present
}
