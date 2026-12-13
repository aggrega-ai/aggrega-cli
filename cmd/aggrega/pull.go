// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/aggrega-ai/aggrega-cli/internal/cliargs"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/dryrunreport"
	"github.com/aggrega-ai/aggrega-cli/internal/pullops"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// pullFlags carries the `pull` command's flag state. It is constructed per
// command so two invocations in one process cannot observe each other's flag
// values. It is distinct from pullConfig, which is the input contract pullRun
// reads.
type pullFlags struct {
	releasePath       string
	catalogDirs       []string
	upgrade           bool
	verify            bool
	includePrerelease bool
	detail            bool
	quiet             bool
	progress          bool
	assumeYes         bool
	dryRun            bool
	pinSources        bool
}

func newPullCmd() *cobra.Command {
	opts := &pullFlags{}
	c := &cobra.Command{
		Use:   "pull [<uri>...]",
		Short: "Resolve catalog and source dependencies into the cache and write the per-Release lockfile",
		Long: `Resolve the Release's catalog and source dependencies into the cache and write the per-Release lockfile.

By default, pull reconciles the lockfile against the current dependency resolution while honoring
the pins it already records. That pin discipline governs what a registry or the content cache
serves: such an entity is fetched at its pinned version and verified against its pinned digest,
and if the registry no longer serves the pinned bytes, pull halts rather than silently re-pinning.
An entity a local catalog directory supplies is resolved from that directory instead, at the
version its file declares, and its recorded pin is not consulted — so editing a pin by hand does
not hold a locally-supplied entity at that version, and the reconcile rewrites the entry to match
the file. A reference with no pin — newly added, or removed from the lockfile by hand — is
resolved fresh and added. Entities no longer among the resolved dependencies are pruned.
Re-running pull on an unchanged dependency set is a no-op.

Use --upgrade with no positional arguments to discard the existing lockfile and re-resolve
every entity from current registry state, floating each dependency to the highest available
version. That form drops every recorded pin, so it asks for confirmation first; --yes answers in
advance, and on a non-interactive stdin it refuses rather than waiting for an answer nobody can
give. Pass one or more entity URIs after --upgrade to upgrade only those: each named pin
is dropped and re-resolved fresh while every other pin — and the recorded external inputs —
is held unchanged. A named target may also be a plugin that returns an accept-or-reject verdict;
such a plugin carries no lockfile pin, and its identity is recorded beside the lockfile instead.
Naming one the workspace still attaches adopts the identity it resolves to. Naming one the
workspace no longer attaches drops its recorded identity — the one way to clear an entry that
outlived the attachment it was recorded for. A bare --upgrade does both for every plugin at once.
A URI given without --upgrade is a usage error.

Each Recipe and FeatureRecipe this Release builds from one of your catalog directories carries
the pins for its own inputs in the entity.lock beside it: a remote source: written out in full,
a file an artifacts entry imports, and each file of a local source:. Recording them is the
entity author's step, aggrega pin.
By default pull records none of them, and halts on an entity whose lock is missing any, naming
the entity, each input and its class, and the command that records them. A local source's files
are held to their pins as one set: a file added, changed or removed since the pin halts the pull
the same way.
Pass --pin-sources, or set pin_sources_at_pull in the workspace configuration, to have pull run
that same step instead; --pin-sources=false restores the halt for one run.

Which files of a local source directory belong to its entity was decided when the entity was
pinned, by the ignore rules of the plugin that served its capability for the author, and its
entity.lock records that decision. Where the plugin this workspace binds for that capability
declares different rules, pull prints a warning naming both plugins and the difference, and
carries on: the entity's files are the ones its recorded rules kept.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// configFor is the one place this invocation's flags become a pullConfig,
			// so the check below and the run judge the same request.
			configFor := func(ws *workspaceconfig.ResolvedWorkspace) pullConfig {
				return pullConfig{
					ReleasePath:       opts.releasePath,
					CatalogDirs:       opts.catalogDirs,
					Upgrade:           opts.upgrade,
					UpgradeTargets:    args,
					Verify:            opts.verify,
					IncludePrerelease: opts.includePrerelease,
					Detail:            opts.detail,
					DryRun:            opts.dryRun,
					PinSources:        explicitBool(cmd, "pin-sources", opts.pinSources),
					diag:              withProcessDisplay(buildDiagOptions{quiet: opts.quiet, progress: opts.progress}),
					ws:                ws,
				}
			}
			// A verify asked for something it cannot also do is refused first, ahead of
			// the confirmation and the workspace resolution below, so nothing has
			// happened by the time the reader is told. Which pairs those are is the
			// shared resolution's rule, the one every surface reads; what is written here
			// is only this command's sentence for each. The check is handed no workspace:
			// it reads the request's own fields alone, and resolving the workspace here
			// would put resolution output or a configuration error ahead of the refusal.
			if err := verifyConflictRefusal(configFor(nil).resolutionRequest().VerifyConflict()); err != nil {
				return err
			}
			if len(args) > 0 && !opts.upgrade {
				return errors.New(targetsNeedUpgrade)
			}
			// Only the bare form is confirmed: naming targets holds every pin not
			// named, so there is nothing here for a person to lose. The gate sits
			// ahead of the workspace resolution because what it guards is the
			// operator's intent, which no resolved state can change.
			//
			// A dry run is the same case by that criterion rather than an exception to
			// it: it drops no pin, so there is nothing for a person to lose and
			// nothing to confirm. That also leaves the one form a reader reaches for
			// precisely to find out what a refresh would cost them runnable without an
			// answer nobody is there to give.
			if opts.upgrade && len(args) == 0 && !opts.dryRun {
				if err := confirmDestructiveRefresh(cmd.OutOrStdout(), cmd.InOrStdin(), "aggrega pull", opts.assumeYes); err != nil {
					return err
				}
			}
			rw, err := workspaceForSubject(cmd.Context(), opts.releasePath)
			if err != nil {
				return err
			}
			return pullRun(cmd.Context(), configFor(rw))
		},
	}
	c.Flags().StringVar(&opts.releasePath, "release", "", helpReleasePath)
	c.Flags().StringArrayVar(&opts.catalogDirs, "catalog", nil, helpCatalogDir)
	c.Flags().BoolVar(&opts.upgrade, "upgrade", false, "Re-resolve dependencies from current registry state, floating each to the highest available version. Bare (no positional URIs) discards the lockfile and re-resolves every entity, and asks for confirmation first because it drops every recorded pin; with one or more entity URIs, re-resolves only those, holding all other pins and the recorded external inputs unchanged, and asks nothing (mutually exclusive with --verify)")
	c.Flags().BoolVar(&opts.verify, "verify", false, "Verify the existing lockfile against the dependency resolution a pull would perform now, without writing the lockfile, the plugin trust record or any entity.lock; exits non-zero on drift or missing lockfile. The resolution honors the pins the lockfile records exactly as a pull does: a reference whose registry has published a newer version since the pull is not drift, because a pull would hold its pin, and a registry now serving different bytes under a pinned version halts the verify as it halts a pull. The content cache is read and filled as a pull reads and fills it: an entry the cache holds under its pin is read from there without asking a registry, one it does not hold is fetched, and one that no longer matches its pin is treated exactly as a pull treats it. Also holds the entity.lock beside each Recipe and FeatureRecipe in your catalog directories that the Release reaches to what a build compares it with, and exits non-zero on a pin a build would refuse: an imported file that no longer matches its recorded digest, a local source whose files no longer match their recorded digests, or a source pin that disagrees with the lockfile. Also compares the signature the lockfile records for each artifact, and the plugin trust record for each plugin, with the one a pull would record now, and exits non-zero where a pull would record, replace or clear one: a signature a requirement asks for that is not recorded, and one made for another artifact, are reported without asking a registry, because a pull rewrites them whatever it answers; a signature a pull looks up again and might record unchanged — the artifact was fetched, or its cached signature bundle was removed or altered — is asked about at its registry, or under the offline posture left unchecked with a line saying so; and each plugin the plugin trust record covers is verified at its registry, as every pull verifies it, except under the offline posture, where it is read from the content cache as a build reads it, its identity and host functions are still checked, and its signature is left unchecked with a line saying so, unless a build refuses it for recording none or one made for another artifact, which is reported. Deprecation markers are not compared. Also reports the compiler and core-plugin versions the lockfile records — reported for audit and never compared against this binary, so a toolchain difference is never drift. Not accepted with --pin-sources, whichever value it is given: a verify neither records a pin an entity.lock is missing nor halts on one, so the flag would change nothing (mutually exclusive with --upgrade)")
	c.Flags().BoolVar(&opts.includePrerelease, "include-prerelease", false, "Not yet implemented: accepted and ignored, so a script that passes it keeps working when it starts having an effect")
	c.Flags().BoolVar(&opts.detail, "detail", false, "Print, per resolved entity, what this pull did — fetched fresh from a registry, reused a cache slot, found in a local catalog, served from inside the compiler binary, or external (the Release's own Aggregate or Manifest, read from the file or entry the Release names) — then each component and feature reference selected below the newest version held, with the constraints that hold it there. The newest held is the newest among the versions the reference was selected from: those your catalog directories hold, or else those its registry lists. A registry reference an existing lockfile pins is offered that pinned version alone while its constraints admit it, so it is not listed unless --upgrade re-selects it. Stdout only; not written to the lockfile")
	c.Flags().BoolVar(&opts.quiet, "quiet", false, "Silence the pull-progress surface on stderr. Does not affect stdout. Takes precedence over --progress")
	c.Flags().BoolVar(&opts.progress, "progress", false, "Force the pull-progress surface on even when stderr is not a terminal, printing one plain line per step as it completes, with its time. The default is auto: the interactive phase checklist is shown only when stderr is a terminal that interprets escape sequences, a terminal that does not gets the same plain lines, and redirected or piped output gets none")
	c.Flags().BoolVar(&opts.assumeYes, "yes", false, "Answer the bare --upgrade confirmation in advance, for non-interactive use. It reaches that one prompt and nothing else: every other form of pull asks nothing, so passing it changes no behaviour there")
	c.Flags().BoolVar(&opts.dryRun, "dry-run", false, "Resolve the dependencies and print what this pull would write instead of writing it: each file's path and the content it would hold go to stdout, and the lockfile, the entity.lock beside every Recipe and FeatureRecipe whose recorded pins would move under --pin-sources, and the plugin trust record are all left untouched. Only the files that would actually change are named. The resolution itself runs exactly as it would otherwise, so the content cache still fills, a pull that would halt on an unpinned entity halts here too, and a bare --upgrade asks nothing because it drops no pin — what a dry run shows is what a pull would write. Not accepted with --verify, which already writes none of them")
	c.Flags().BoolVar(&opts.pinSources, "pin-sources", false, helpPullPinSources)
	if err := c.MarkFlagRequired("release"); err != nil {
		panic(err)
	}
	cliargs.Declare(c, cliargs.Positional{Forms: []cliargs.Form{{Args: []cliargs.Arg{{Name: "uri", Optional: true, Repeated: true}}}}}, nil)
	return c
}

// pullConfig is the input contract for this command's dependency-resolution
// workflow. cobra-bound flag handling reads the command-line values into a
// pullConfig instance; build's automatic-fill integration constructs one
// directly.
//
// It is the command's own shape and stops at the command's edge: the resolution
// itself is internal/pullops, whose Config is what pullRun assembles from this.
// The two are separate because they answer different questions — this one carries
// flag values and a terminal, that one carries the inputs the operation needs
// however it was reached.
type pullConfig struct {
	ReleasePath string
	// CatalogDirs holds the repeatable --catalog flag directories (UNresolved):
	// the resolution prepends them to the rest of the workspace's search stack.
	// build's automatic-fill integration forwards its own flag dirs so the
	// resolution re-derives the identical stack under the same config.
	CatalogDirs []string
	Upgrade     bool
	// UpgradeTargets names the entity URIs to upgrade when Upgrade is set. Empty
	// with Upgrade set is a full refresh (float every dependency); non-empty is a
	// targeted upgrade — only the named pins are dropped and re-resolved, every
	// other pin and the recorded external inputs are held. Each URI is matched by
	// exact string, in the authored bare form (e.g. core/database, not a versioned
	// form), against a lockfile pin key OR against a configured attachment whose
	// plugin carries no pin because its identity is recorded beside the lockfile
	// instead; a URI matching neither halts. The second case reduces no pin — there
	// is none to drop — and re-resolves the attachment it names.
	UpgradeTargets    []string
	Verify            bool
	IncludePrerelease bool
	Detail            bool
	// DryRun reports what this pull would write instead of writing it: each file's
	// path and the content it would hold go to Out, and the lockfile, the entity
	// locks and the plugin trust record are left as they were. It is the
	// command's own spelling of the resolution's reporting mode and carries nothing
	// beyond it.
	DryRun bool

	// PinSources is this invocation's --pin-sources answer: nil where the flag was
	// not passed, so the workspace's pin_sources_at_pull decides, and the value
	// passed otherwise, which overrides that setting in either direction. Build's
	// automatic fill leaves it nil, so a fill follows the workspace's setting.
	PinSources *bool

	// ws is the resolved workspace, threaded in by the command's RunE from the
	// shared resolution chokepoint. Required: the shared layer refuses a nil, so a
	// test invoking pullRun directly declares the workspace it resolves.
	ws *workspaceconfig.ResolvedWorkspace

	// DiagOut is the sink for the resolution's reuse/verify diagnostic notices.
	// Nil defaults to os.Stderr where the resolution is driven (production); tests
	// pass a buffer to capture diagnostics without mutating a process global.
	DiagOut io.Writer

	// Out is the sink for this command's user-facing status output (the --detail
	// table, the "Verify:" line, and "Pull complete"). Nil defaults to os.Stdout
	// where the resolution is driven (production); tests pass a buffer to capture
	// the output without mutating a process global.
	Out io.Writer

	// puller overrides the production OCI puller; tests inject an in-memory
	// implementation to exercise a remote-library fetch without the network. Nil
	// builds the production puller, which is nil when the workspace is offline:
	// the network-egress gate refuses before any dial, so no registry tier exists
	// and unresolved references surface as NotFound rather than as a fetch error.
	puller catalog.OCIPuller

	// sourceResolver overrides the production source-resolver shim; tests inject
	// a recording/stub implementation to assert the source identity computed from
	// the materialized pillars without a real artifact fetch. Nil uses the shim.
	sourceResolver closure.SourceResolver

	// diag carries the pull-progress surface choices (quiet / progress). The pull
	// command's RunE populates it from the flags; build's automatic fill leaves it
	// quiet so only the build's own surface shows during an implicit resolution.
	diag buildDiagOptions

	// renderOptions is the option set the external-input discovery render runs
	// under. It is unexported and has no flag behind it because this command has
	// none to offer: a person running the resolution on its own asks for a
	// lockfile, not for a rendered tree, so its discovery render carries the zero
	// value and every knob is off. Build's automatic fill is what fills it — with
	// the very option set that build would have rendered under, so the discovery
	// render and the build's render are one render under one set of knobs.
	renderOptions pipeline.Options

	// display is where the resolution's runs show what they raise. Build's
	// automatic fill hands its own command display, so an advisory the fill and
	// the build's render both raise is shown once for the command; nil gives the
	// pull a display of its own over the process's error stream.
	display io.Writer
}

// resolutionRequest is the part of the resolution's input contract this
// invocation's own choices decide: which Release, which catalog directories, and
// what it asks the resolution to do.
//
// It is one mapping rather than a literal at each use because two readers consume
// it: the command's refusal of a request that contradicts itself, which runs
// before anything else, and the run itself. Built twice, the refusal could come to
// judge a request the run was never handed.
func (cfg pullConfig) resolutionRequest() pullops.Config {
	return pullops.Config{
		Workspace:         cfg.ws,
		ReleasePath:       cfg.ReleasePath,
		CatalogDirs:       cfg.CatalogDirs,
		Upgrade:           cfg.Upgrade,
		UpgradeTargets:    cfg.UpgradeTargets,
		Verify:            cfg.Verify,
		DryRun:            cfg.DryRun,
		PinSources:        cfg.PinSources,
		IncludePrerelease: cfg.IncludePrerelease,
	}
}

// targetsNeedUpgrade refuses positional arguments given without --upgrade.
//
// It has one spelling for two checks: the command's own, and this command's
// sentence for a verify given upgrade targets. On this command targets can reach
// the second only without --upgrade, since --verify beside --upgrade is refused
// first, so what the reader acts on is the arguments' own refusal.
const targetsNeedUpgrade = "positional arguments name upgrade targets and require --upgrade"

// pullRefusal is a refusal this command words in its own flags while the rule it
// reports belongs to the shared resolution. Error is the sentence a reader sees,
// and Unwrap hands back the refusal the rule raised, so the chain still says which
// rule it was.
type pullRefusal struct {
	sentence string
	rule     error
}

func (r *pullRefusal) Error() string { return r.sentence }

func (r *pullRefusal) Unwrap() error { return r.rule }

// verifyConflictRefusal renders the shared resolution's refusal of a verify asked
// for something it cannot also do, in this command's flags. Any other error, nil
// included, is returned as it is.
//
// Only the sentences are this command's. Which pairs are refused, and which one a
// request carrying several is refused for, is decided by the rule and nowhere here.
func verifyConflictRefusal(err error) error {
	var conflict *pullops.VerifyConflictError
	if !errors.As(err, &conflict) {
		return err
	}
	var sentence string
	switch conflict.With {
	case pullops.VerifyWithUpgrade:
		sentence = "--verify and --upgrade are mutually exclusive"
	case pullops.VerifyWithDryRun:
		sentence = "--verify and --dry-run are mutually exclusive: --verify already writes no lockfile, entity.lock or plugin trust record"
	case pullops.VerifyWithPinSources:
		sentence = "--verify and --pin-sources are mutually exclusive: --verify writes no entity.lock, so it neither records a pin an entity.lock is missing nor halts on one"
	case pullops.VerifyWithUpgradeTargets:
		sentence = targetsNeedUpgrade
	default:
		return err
	}
	return &pullRefusal{sentence: sentence, rule: err}
}

// Pull phase indices into the pull progress spine's labels.
const (
	pullPhaseLoadCatalog = iota
	pullPhaseDependencies
	pullPhaseClosure
	pullPhaseLibraries
	pullPhaseValidate
	pullPhaseSources
	pullPhaseExternalInputs
	pullPhaseLockfile
)

// pullProgressSpine returns the ordered pull phase spine.
//
// It carries no per-node counter and no plugin-compile step (renderIdx -1),
// which is a statement about this surface rather than about the operation: the
// resolution does render, to find out which external inputs the Release consumes,
// but that render's artifacts are discarded and its rows would put a per-node
// counter in the middle of a spine whose last step is the lockfile write. The
// external-input step therefore draws as one row like the others.
//
// Each row names what its step does, so no two rows share a name. The step that
// finds the Aggregate the Release names — in a registry where it is not local —
// and decides which pins an existing lockfile records are honoured is "resolving
// aggregate"; the walk over the Release's dependencies that follows is
// "resolving dependencies", the same name the build gives the same walk.
func pullProgressSpine() progressSpine {
	return progressSpine{
		labels: []string{
			pullPhaseLoadCatalog:    "loading catalog",
			pullPhaseDependencies:   "resolving aggregate",
			pullPhaseClosure:        "resolving dependencies",
			pullPhaseLibraries:      "resolving libraries",
			pullPhaseValidate:       "validating",
			pullPhaseSources:        "resolving sources",
			pullPhaseExternalInputs: "pinning external inputs",
			pullPhaseLockfile:       "writing lockfile",
		},
		renderIdx: -1,
	}
}

// pullPhaseStep maps a stage of the shared resolution onto this command's
// progress spine. The two are deliberately separate vocabularies: the spine
// carries layout the shared layer knows nothing about, and the shared layer
// names stages a surface is free to draw as one row or several.
func pullPhaseStep(p pullops.Phase) int {
	switch p {
	case pullops.PhaseLoadCatalog:
		return pullPhaseLoadCatalog
	case pullops.PhaseDependencies:
		return pullPhaseDependencies
	case pullops.PhaseClosure:
		return pullPhaseClosure
	case pullops.PhaseLibraries:
		return pullPhaseLibraries
	case pullops.PhaseValidate:
		return pullPhaseValidate
	case pullops.PhaseSources:
		return pullPhaseSources
	case pullops.PhaseExternalInputs:
		return pullPhaseExternalInputs
	case pullops.PhaseLockfile:
		return pullPhaseLockfile
	}
	return pullPhaseLoadCatalog
}

// pullRun drives the shared dependency resolution and reports what it did,
// discarding what the resolution computed. It is the form every caller that
// wants the resolution performed rather than examined uses.
//
// ctx is the caller's and is carried into every step that leaves the process, so
// a caller that withdraws stops the resolution rather than only the reply. This
// form differs from pullRunWithResult on one axis only — the result — and
// carries no render knobs of its own, so a caller whose own render knobs must
// reach the discovery render hands its context to that form instead.
func pullRun(ctx context.Context, cfg pullConfig) error {
	_, err := pullRunWithResult(ctx, cfg)
	return err
}

// pullRunWithResult drives the shared dependency resolution from the command
// line, reports what it did on this surface's own streams, and hands back what
// the resolution computed.
//
// What stays here is what belongs to a surface a person drives: the progress
// spine, the interactive fork the resolution cannot settle from its inputs, this
// binary's identity, and the report. The resolution itself — the artifact-store
// client, the egress gate, the trust surface, the lockfile write, and the account
// of the catalog files skipped and of where local entities are read from that a
// failure carries — is internal/pullops, which every surface runs.
//
// ctx is the caller's. The resolution carries it into every step that leaves the
// process, and it also carries the render knobs that ride on a context rather
// than on an option struct — so a caller whose own render knobs must reach the
// discovery render hands its context in here rather than letting this layer
// invent one.
func pullRunWithResult(ctx context.Context, cfg pullConfig) (pullops.Result, error) {
	diagOut := cfg.DiagOut
	if diagOut == nil {
		diagOut = os.Stderr
	}
	out := cfg.Out
	if out == nil {
		out = os.Stdout
	}
	// Verify returns before the lockfile and the files beside it are written, so it
	// carries no progress surface; the default and --upgrade paths walk the full spine.
	diag := cfg.diag
	if cfg.Verify {
		diag.quiet = true
	}
	progress, ctx := newOwnProgress(ctx, "pull", diagOut, diag, pullProgressSpine())
	defer progress.finish()
	// Every line this run writes while its checklist is drawn goes through the
	// reporter's beside, so it lands whole above the block rather than under the
	// next redraw. Where nothing is drawn in place — a plain or silent surface, or
	// the block finished — the lines pass straight through, so what each stream
	// carries is the same either way. A build's fill runs with its own surface
	// silenced, so its lines pass through to the streams the build handed it,
	// which go through the build's reporter in turn.
	diagOut = progress.beside(diagOut)
	out = progress.beside(out)

	opts := cfg.resolutionRequest()
	opts.CompilerVersion = provenanceCompilerVersion()
	opts.Toolchain = toolchainStamp()
	opts.DiagOut = diagOut
	// The compiler runs the resolution makes show their advisories on this
	// command's error stream, whatever collects the resolution's own account,
	// through one display for the command, so a line the graph resolution and the
	// discovery render both raise is shown once.
	opts.Display = cfg.display
	if opts.Display == nil {
		opts.Display = pipeline.NewOperationDisplay(progress.beside(os.Stderr))
	}
	// A failure the resolution reports and survives is printed in the rendering
	// this command's own refusals use, so it carries the same head and condition
	// code a validate or build of the same Release prints for it.
	opts.FormatFailure = formatCompilerError
	opts.Puller = cfg.puller
	opts.SourceResolver = cfg.sourceResolver
	opts.RenderOptions = cfg.renderOptions
	opts.Report = pullops.Reporter{
		Phase: func(p pullops.Phase) { progress.phase(pullPhaseStep(p)) },
	}
	// The per-entity resolution report is requested by attaching the printer, so
	// the presence of the callback IS the request and there is no second switch
	// beside it that could disagree with it. It prints where the resolution
	// reaches it, which keeps its rows in the same place relative to the
	// diagnostics as they have always been.
	if cfg.Detail {
		opts.Report.Resolved = func(cl closure.Closure) { printPullDetail(out, cl) }
		opts.Report.Held = func(held []catalog.HeldReference) { printHeldBelowNewest(out, held) }
	}
	// The interactive fork is attached only where a person can answer it: stderr is
	// a terminal, stdin is interactive, and the progress surface is not silenced.
	// Left unattached — a piped invocation, a --quiet one, or any caller with
	// nobody watching — an ambiguously-served capability halts loudly instead, so
	// the run never hangs waiting on input.
	//
	// The question is put to a person at the terminal, so the checklist is taken
	// out of their way first (hold): a prompt left waiting on the same line as a
	// drawn block would be drawn over by the next redraw.
	if providerBindingHelperEligible(cfg) {
		opts.ResolveProviderAmbiguity = func(target string, candidates []types.Plugin, rw *workspaceconfig.ResolvedWorkspace, wsCfg *workspaceconfig.Config, prompt io.Writer) error {
			progress.hold()
			return runProviderBindingHelper(target, candidates, rw, wsCfg, prompt)
		}
	}

	// The resolution takes the caller's context so a caller that withdraws stops
	// the work rather than only the reply. What reaches it depends on the route
	// in: the pull command hands over the context its command body inherited,
	// which ends when the process is asked to stop, a build's auto-pull hands over
	// the same thing from its own command body, and a request on the daemon or a
	// tool invocation supplies its own request context.
	res, err := pullops.Run(ctx, opts)
	if err != nil {
		return pullops.Result{}, err
	}

	if res.Verified {
		fmt.Fprintf(out, "Verify: lockfile %s matches current dependency resolution (entities=%d)\n",
			res.LockfilePath, len(res.Closure.Entities))
		// Report the toolchain the lockfile records. Verify is the surface a user
		// reaches to find out what a lockfile says, so the stamp is reported here
		// rather than through a command of its own. It is reported and never
		// compared against this binary: the toolchain is not part of the pinned
		// closure, and checking it would pin the compiler by proxy.
		printLockfileToolchain(out, res.Toolchain)
		return res, nil
	}

	// Clear the in-place surface before the stdout summary so the progress lines
	// never linger beside the final output.
	progress.finish()
	if cfg.DryRun {
		// The files first and the count after them, so a reader scrolling back from
		// the summary reaches the content it counts. The report is rendered here
		// rather than in the shared resolution because how it reads belongs to the
		// surface a person is looking at — a surface answering in a structured
		// payload takes the same material and renders none of this.
		dryrunreport.Write(out, res.DryRunFiles)
		fmt.Fprintf(out, "Dry run: %s would be written; nothing was written\n", countOfNoun(len(res.DryRunFiles), "file", "files"))
		if res.ExternalInputDiscovery != nil {
			fmt.Fprintf(out, "The reported lockfile is short of what a pull would write: its external-input pins could not all be discovered (see the diagnostics above). Every other pin it carries, and every other file named above, is what a pull would produce\n")
		}
		return res, nil
	}
	fmt.Fprintf(out, "Pull complete: %s (entities=%d, source_artifacts=%d, external_inputs=%d%s)\n",
		res.LockfilePath, len(res.Closure.Entities), len(res.Closure.SourceArtifacts), res.ExternalInputs,
		trustedPluginsSummary(res.TrustedPlugins))
	// A completion line that says nothing about a discovery that did not finish
	// would read as a complete pin set, which is the one thing this run cannot
	// promise. The detail — what stopped, what landed, what a build will do about
	// it — is already on the diagnostic stream, so what belongs beside the
	// completion is the fact that the two streams disagree about completeness.
	if res.ExternalInputDiscovery != nil {
		fmt.Fprintf(out, "External inputs were not fully discovered: dependency pins are complete, external-input pins may not be (see the diagnostics above)\n")
	}
	return res, nil
}

// trustedPluginsSummary renders the trailing field this command's completion
// line carries when plugin identities were recorded, and nothing at all when
// none were.
//
// Nothing rather than a zero: a workspace that attaches no verdict-returning
// plugin has no such identities to have, so reporting `=0` would answer a
// question that was never asked of that workspace.
//
// It is a fragment of one sentence on one surface, so it lives with the sentence
// rather than in the shared layer. A surface reporting the same fact in a
// structured payload reads the count off the result and renders nothing.
func trustedPluginsSummary(recorded int) string {
	if recorded == 0 {
		return ""
	}
	return fmt.Sprintf(", trusted_plugins=%d", recorded)
}
