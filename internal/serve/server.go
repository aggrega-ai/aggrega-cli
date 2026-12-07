// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package serve implements the long-running compiler-as-service daemon
// invoked by `aggrega serve`. The daemon speaks JSON-RPC 2.0 over
// stdin/stdout under the `aggrega/` method namespace, holds catalog +
// parse-cache + diagnostic state across requests, and serves an
// IDE-aligned operation set for editor integrations.
//
// The package's contract is the wire protocol, not the Go API — no
// public types outside this package consume serve.Run or the handler
// functions. The only intended consumer is the IDE extension that
// spawns the daemon as a subprocess. Because the protocol rather than
// the Go surface is what callers bind to, the sections below state it
// here rather than leaving it to be reassembled from the handlers.
//
// # The protocol is domain-specific, not the Language Server Protocol
//
// The framing is the one editors already speak — Content-Length headers
// over stdin/stdout — and a few shapes borrow LSP's vocabulary, notably
// yamlpos.Position, yamlpos.Range and the position-encoding negotiation
// on aggrega/initialize. The method set is not LSP's. Every method sits
// under the `aggrega/` namespace and operates on Aggregates, Releases,
// catalog entities and the IR graph, which LSP does not model. An editor
// integration translates between the two surfaces; pointing a stock LSP
// client at this daemon does not work.
//
// # The method and notification set
//
// 🔴 The listing below is a READING AID and is not the enumeration to trust. The
// authoritative one is the availability table in availability.go, which the
// routing index is built from and which Methods() reports — so a method exists
// because a row there names it, and nothing here decides anything. The request
// listing is a second copy of that table's method column, and
// TestServerDocListsEveryRoutedMethod holds the two together: it fails when a
// request is named here that no row routes, or routed there that is not named
// here. The notifications are not rows of the table, so the test does not
// reach them.
//
// Requests, each answered with a result or a JSON-RPC error envelope:
//
//	aggrega/initialize             handshake: negotiates the position
//	                               encoding, receives the workspace the
//	                               client declares for pushed diagnostics,
//	                               and reports that workspace's root, the
//	                               configuration layer that supplied it,
//	                               the marker that anchored it, and the
//	                               version of the binary answering
//	aggrega/validate               parses one file and returns its
//	                               diagnostics, adding the semantic checks
//	                               when the request names a Release to run
//	                               them against, and the publishing-conventions
//	                               findings when serve.lint_on_validate is on
//	aggrega/invalidate             drops cached state for one file or for
//	                               the whole workspace
//	aggrega/diagnostics            returns the diagnostics already cached
//	                               for a file
//	aggrega/lint                   checks catalog publishing conventions over
//	                               one entity, over every entity a Release's
//	                               closure reaches, or over every entity under
//	                               the configured catalog directories
//	aggrega/irGraph                returns the IR graph for a Release
//	aggrega/build                  builds a Release with every gate on and
//	                               writes the artifacts it rendered into the
//	                               workspace's output directory
//	aggrega/buildPreview           renders a Release the way a build does,
//	                               with every gate on, and reports the
//	                               artifacts a build would emit without
//	                               writing any of them
//	aggrega/resolveDependencies    resolves a Release's catalog and source
//	                               dependencies into the cache, pins the
//	                               external inputs its render consumes into
//	                               the content-addressed store, writes the
//	                               per-Release lockfile, and reports what it
//	                               pinned
//	aggrega/catalogIndex           lists every workspace-local entity's
//	                               kind, name, description, labels and
//	                               source file
//	aggrega/attachCandidates       lists the Features whose declared
//	                               applicability a label set satisfies, for an
//	                               entity, a graph node, or a label set sent
//	                               outright
//	aggrega/connectionCandidates   lists an entity's dependency sockets and,
//	                               per socket, the components whose declared
//	                               labels satisfy what it declares
//	aggrega/releaseCandidates      lists the workspace's Release documents,
//	                               selected by document kind rather than by
//	                               filename
//	aggrega/activeRelease          reports which Release a client should
//	                               select by default, or the empty path and
//	                               the reason when the workspace offers none
//	aggrega/setActiveRelease       records a Release in the workspace's
//	                               active-Release marker, held to the workspace
//	                               boundary, and answers as activeRelease does
//	aggrega/effectiveConfiguration reports the configuration resolved for
//	                               this session and, per setting, the layer
//	                               that determined it
//	aggrega/pluginAdd              searches the configured registry for a plugin
//	                               of the named type and adds it to the
//	                               configuration — a socket attachment, a
//	                               provider capability binding, or a
//	                               command-extension install
//	aggrega/pluginRemove           drops a configured plugin's entry from the
//	                               configuration, failing rather than reporting
//	                               success when the query matches nothing
//	aggrega/pluginSync             aligns a plugin entity's machine-owned records
//	                               — its host-function set and its command mirror
//	                               — with the module those are derived from,
//	                               leaving an already-current file untouched
//	aggrega/pluginGenCatalog       generates one Plugin entity per selected guest
//	                               from its self-report plus an authored overlay,
//	                               writing them or handing the content back
//	aggrega/import                 converts a foreign source description into
//	                               draft authoring files through the importer the
//	                               catalog resolves for the source's format,
//	                               writing them into a directory the request names
//	                               or handing the content back
//	aggrega/logout                 removes the stored credential for the registry
//	                               the request names, from the store every project
//	                               on the machine shares; a host the store holds
//	                               nothing for is removed successfully
//	aggrega/pin                    resolves one entity's sources and writes the lock beside it,
//	                               pinning what it fetched into the workspace's content cache
//	aggrega/entityDefinition       reads one catalog entity, by workspace name or by registry
//	                               reference, and returns its definition
//	aggrega/releaseClosure         lists the entities and versions a Release's lockfile
//	                               resolves its closure to
//	aggrega/insertionPoint         reports where a document's block at a key path ends and
//	                               what indentation it uses, for an editor placing an entry
//	aggrega/attachmentContainer    names the container a Feature or Component attaches into
//	                               at a position, from the Release's graph
//	aggrega/connectionAtPosition   reports the connection the graph draws at a position in
//	                               a Release document
//	aggrega/editDocument           applies a structured edit to a document and drops the
//	                               state the session held for it
//	aggrega/getSchema              returns the schema for an entity kind, answering in a
//	                               workspace nobody has prepared
//	aggrega/explainError           expands an error code into its explanation
//	aggrega/scaffoldEntity         returns a starter document for an entity kind, or writes
//	                               or lists a runnable example
//	aggrega/search                 searches the offline index of the configured registries
//	aggrega/registryList           reports the registries the session's configuration holds
//	                               and their trust posture, without contacting any
//	aggrega/registryAdd            registers a registry in the configuration
//	aggrega/registryRemove         removes a registry's entry from the configuration,
//	                               failing when the query matches nothing
//	aggrega/registryUpdate         refreshes the offline registry index and reports what
//	                               it could not read
//	aggrega/publishEntity          publishes a catalog entity to a registry
//	aggrega/publishArtifact        publishes a standalone data artifact to a registry
//	aggrega/signArtifacts          signs published artifacts by reference
//	aggrega/deprecateArtifact      signs and attaches a deprecation marker to a published
//	                               version
//	aggrega/cacheStatus            reports what the on-disk caches hold
//	aggrega/cachePrune             reclaims cache space the caches no longer need
//	aggrega/cacheEvict             trims the compiled-module cache to a size cap
//	aggrega/cacheClear             wipes every cache the session addresses
//	aggrega/configInit             seeds a workspace configuration file
//	aggrega/configCapture          writes the effective configuration into the workspace
//	                               at its effective values
//	aggrega/skillsInstall          installs the skills this binary ships for the named
//	                               assistants
//	aggrega/skillsList             lists the skills this binary ships and the assistants
//	                               an installation can write them for
//	aggrega/resolve                position to the definition it names
//	aggrega/findReferences         position to the sites referencing it
//	aggrega/findImplementations    position to the entities implementing it
//	aggrega/hover                  position to hover contents
//	aggrega/completion             position to completion items
//
// Notifications:
//
//	aggrega/shutdown             starts the drain-then-abort sequence
//	                             documented on dispatchLoop
//	aggrega/publishDiagnostics   server-push, carrying diagnostics the
//	                             daemon produced outside any request —
//	                             a lockfile drift finding, for instance
//
// # Validation seeds the per-file state every other file operation reads
//
// aggrega/validate is the only method that populates a file's parse cache entry
// and its diagnostic layers. aggrega/diagnostics, aggrega/hover,
// aggrega/completion, aggrega/resolve, aggrega/findReferences and
// aggrega/findImplementations all read that state and refuse with the
// file-not-validated application code when it is absent, so a client sends
// validate for a file before any of them. That state belongs to the workspace
// the request named — each workspace holds its own parse cache and its own
// diagnostic layers — and within a workspace the entries are keyed by the
// document's canonical path alone; see Paths on the wire below for which
// spelling that is. One daemon serves one client at a time, so the key needs no
// per-client dimension.
//
// The parse cache and the diagnostic layers are TWO stores, seeded at two
// moments inside one validation, and one reader spans both: aggrega/diagnostics
// decides out of the parse cache and answers out of the layers. So a reader of a
// file whose validation is already running WAITS for that validation and is
// answered with what it found. The five other readers decide and answer out of
// the parse cache alone — one store, complete when it is written — so they have
// nothing to wait for and never wait.
//
// Waiting is why the file-not-validated code reports one state rather than two.
// It means nothing has validated this file and nothing is validating it, and a
// client answers it by sending a validation. A file that IS being validated is
// reported by the separate validation-in-flight code, and only when the reader's
// wait ran out of budget; a client answers that one by asking again. See
// handleDiagnostics for the wait, and validationTracker for why it holds nothing
// across a validation and cannot deadlock against the worker pool.
//
// # The workspace is a parameter, not a property of the process
//
// Every request that acts on a workspace names one, in a `workspace`
// parameter carrying that workspace's absolute root. The daemon holds no
// workspace of its own and remembers none between requests, so the same
// question asked about two workspaces gets two answers and neither can
// see the other's entities, Releases or diagnostics. A request that
// names none is refused, naming the parameter. Three methods take no
// such parameter because their subject is not a workspace: the schema
// report and the document skeleton, both derived from the schema set
// compiled into this binary, and the handshake, which declares a
// workspace rather than acting on one.
//
// The state each workspace earns is KEYED rather than replaced, so a
// second workspace gets its own entry instead of evicting the first's.
// A question about somewhere else therefore costs whoever is typing
// nothing.
//
// # Where a pushed diagnostic goes
//
// The daemon pushes aggrega/publishDiagnostics only for the workspace
// the client declared at the handshake — its optional `workspace`
// field, defaulting to the workspace the process was launched over.
// Every other request answers with its findings in its own response and
// pushes nothing. Pushing is what keeps an editor's problem list current
// while somebody types, and it is the wrong thing to do with an answer
// nobody asked to see: without the confinement, a question about a
// second workspace would fill a reader's problem list with findings
// about files they never opened.
//
// # Paths on the wire
//
// Two rules, and which one applies turns on what the path names rather
// than on which method carries it.
//
// A request naming a document the client already holds open — the file
// or uri parameter of aggrega/validate, aggrega/diagnostics,
// aggrega/invalidate, aggrega/hover, aggrega/completion,
// aggrega/resolve, aggrega/findReferences and
// aggrega/findImplementations — may spell it relative to the workspace
// root, by absolute path, or as the file address a language-server client
// sends. All three name one document and are answered alike, because each
// is resolved to one canonical form at the request boundary before
// anything reads it.
// The canonical form is the absolute path, which is forced by two
// consumers rather than preferred: the parse cache stats its own key to
// decide whether an entry has gone stale, and the working directory is
// not guaranteed to be the workspace root; and
// aggrega/publishDiagnostics carries the key as the identifier a client
// matches against its own open documents, resolving it as a filesystem
// path. See canonicalFile, which converts nothing itself. A value naming
// nothing is keyed as it arrived, so such a request still draws
// file-not-validated naming the path it asked about.
//
// Three questions about a path are asked here and each has one home, so a
// caller picks by which question it is asking rather than by which helper
// is nearest. pathscope.Resolve composes a root and a relative name into
// the path to open, refusing one that would escape the root.
// catalog.RelativeToWorkspace normalises a path into the IR's
// workspace-relative coordinate, with no containment check, because that
// is the byte-identity property the IR wire shape requires — a catalog
// outside the root legitimately normalises to a climb there.
// pathscope.ReportedName names a path for a reader outside this process:
// relative to the root for a document inside it, absolute for one outside,
// and never empty for a path the daemon holds.
//
// A parameter naming a document the daemon must LOCATE inside the
// workspace is the other rule: aggrega/irGraph's release names a Release
// relative to the workspace root the handshake reported, and the daemon
// refuses any other form rather than repairing it. An absolute value, or
// one resolving outside that root, draws the standard invalid-params
// error, whose message states the contract and then the specific fault.
// The refusal is load-bearing rather than defensive — filepath.Join
// concatenates an absolute second operand instead of failing, so a value
// quietly joined has the daemon read, and report diagnostics against, a
// path the workspace never held. Repairing such a value here would teach
// every client that the contract is optional, so the request is rejected
// and its sender corrects it. See resolveReleaseParam.
//
// The two differ because the faults differ. A file parameter names
// something the sender already has, so the only question is which
// document it is, and resolving is a lossless answer. A release
// parameter selects a document out of the workspace, where an absolute
// value silently joined would select outside it.
//
// Error envelopes point back at artifacts through fields named for the
// artifact, never through one general-purpose path field. On errorData,
// File is the source document its Line and Column locate, Lockfile is a
// lockfile, and Release is a Release. A client learns what it was handed
// from the field it read, rather than having to branch on the error code
// beside it.
//
// # Where the rest of the contract lives
//
// The wire framing, the worker-pool submission loop and the two-step
// shutdown are on dispatchLoop. The application error codes and the
// condition each one reports are on their declarations in this package.
// Cache staleness is not a client responsibility: cache re-reads the
// file's modification time on every lookup and discards an entry the
// file has outgrown, so external edits — a branch switch, an editor
// writing outside the extension — heal on their own, and
// aggrega/invalidate is a latency optimisation rather than a
// correctness requirement. Diagnostic position fidelity, including the
// authoring shapes that fall back to a position coarser than the key a
// finding named, is on runTier4Validation. Workspace anchoring is in package workspaceconfig,
// whose Marker constants are declared in the order discovery consults
// them; the choice of active Release when a workspace holds several is
// on runManifestCascade.
package serve

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/docsbundle"
	"github.com/aggrega-ai/aggrega-cli/internal/haltref"
	"github.com/aggrega-ai/aggrega-cli/internal/importops"
	"github.com/aggrega-ai/aggrega-cli/internal/pluginops"
	"github.com/aggrega-ai/aggrega-cli/internal/pullops"
	"github.com/aggrega-ai/aggrega-cli/internal/requestcancel"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/digest"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
	"github.com/aggrega-ai/aggrega-cli/pkg/pathscope"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
	"github.com/aggrega-ai/aggrega-cli/pkg/yamlpos"
)

// defaultDrainTimeout is the tight backstop the SECOND aggrega/shutdown
// (the abort) arms: after the reader cancels serverCtx, this budget
// gives the dispatch loop an exit trigger once cancellation has
// propagated to in-flight handlers. The FIRST shutdown does not arm it —
// that signal drains accepted in-flight work to completion.
const defaultDrainTimeout = 2 * time.Second

// RunConfig carries the I/O streams the daemon reads from and writes
// to plus optional runtime overrides. The cobra-bound entry point
// passes cmd.InOrStdin / OutOrStdout / ErrOrStderr and the
// --workspace-root flag value; tests inject bytes.Buffer (or
// io.Pipe) values to drive the dispatch loop in-memory without
// spawning a subprocess.
type RunConfig struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	// WorkspaceRoot, when non-empty, bypasses parent-walk discovery
	// and anchors the workspace at this absolute path. The cobra
	// wiring validates the path exists and is a directory before
	// passing it through; Run treats an empty string as "use
	// discovery." Empty string is treated as unset (an operator
	// running --workspace-root="" falls through to discovery as if
	// the flag were not passed).
	WorkspaceRoot string

	// DrainTimeout sets the tight backstop the second aggrega/shutdown
	// (the abort) arms after cancelling in-flight work. Zero value
	// defaults to defaultDrainTimeout (2 seconds). Tests pass a short
	// value (e.g., 50ms) so shutdown behavior exercises in subsecond
	// wall time.
	DrainTimeout time.Duration

	// CompilerVersion is the binary's build identity, stamped into the IR
	// provenance the daemon produces for inspect and Tier-4 diagnostics and
	// reported as the version on the aggrega/initialize answer, so both name the
	// same compiler version the CLI reports. The command layer derives it (the
	// daemon cannot, living below the main package); an empty value stamps an
	// empty compiler-version and reports an empty version.
	CompilerVersion string

	// Toolchain is the versions a dependency resolution performed here records
	// into the lockfile it writes: this binary's compiler version and the version
	// of each core plugin it carries. It is supplied by the command layer for the
	// same reason CompilerVersion is — the value describes the binary, which the
	// daemon lives below and cannot read — so a lockfile written here and one
	// written by the command line carry the identical stamp rather than two
	// derivations of it. A nil stamp records none.
	Toolchain *lockfile.ToolchainStamp

	// InstallCLIPlugin installs a command-extension plugin as a top-level command,
	// supplied by the command layer for the same reason CompilerVersion is: the
	// value describes the binary, which the daemon lives below and cannot read.
	//
	// What makes it an injected function rather than something the daemon does
	// itself is the install's collision guard. Installing such a plugin refuses any
	// command name that collides with a built-in, and the authoritative built-in set
	// is the freshly built command tree — which lives in the main package. A second
	// enumeration of it here would drift from the tree that decides them, so the
	// daemon is handed the one implementation instead of reproducing it.
	//
	// Nil for a Server built as a struct literal, which is the in-memory test
	// harness, and nil in any process that did not wire it. A request to add a
	// command-extension plugin is then refused naming that, rather than reporting
	// success over an install that did not happen.
	InstallCLIPlugin pluginops.CLIInstaller

	// ResolveImportPlugin resolves an importer or parser plugin URI to its module
	// bytes, supplied by the command layer for the same reason InstallCLIPlugin
	// is: the resolution it performs is assembled there.
	//
	// The plugin cascade it binds — the entity-fronted resolution, the
	// content-cache tier, and the per-URI pins the installed command-extension
	// plugins carry — is the one the install path, the plugin listing and the
	// runtime plugin runner all build from, so a URI one path accepts every other
	// path resolves identically. A second cascade built here would agree with that
	// one on the day it was written and drift silently afterwards.
	//
	// Nil for a Server built as a struct literal, which is the in-memory test
	// harness, and nil in any process that did not wire it. An import request is
	// then refused naming that, rather than reporting a conversion that did not
	// happen.
	ResolveImportPlugin importops.PluginBytesResolver

	// BuildOnInspect, when non-nil, overrides the serve.build_on_inspect
	// config-file key for this daemon invocation: the command layer sets it
	// from the --build-on-inspect flag only when the operator passed the
	// flag, so an unset flag (nil) leaves the config-file value in force. It
	// controls whether the IR-graph inspection request runs the
	// artifact-rendering stage — true publishes the advisories that stage
	// raises as an additional diagnostic layer; false (the default) returns
	// the graph without running it. Nothing is written to disk either way.
	BuildOnInspect *bool

	// Flags is what the invocation that launched this daemon said about
	// configuration on its command line: the global configuration file it named
	// with --config, and the settings the reader set there, such as --offline.
	// The command layer supplies the value it composed for its own resolution,
	// and every workspace the daemon resolves — the one it was launched over and
	// each one a request names — reads its global layer from that file and has
	// those settings applied on top, so what was typed on that command line is in
	// force for every request exactly as it is for any other command, and each
	// setting is reported as coming from the flag or the file that set it. The
	// zero value carries nothing and changes nothing.
	Flags workspaceconfig.FlagOverlay
}

// resolveWorkspace resolves the workspace at root through the chokepoint every
// command resolves through, with the command line the daemon was launched with
// applied: the global file it names with --config is the one the cascade's
// global layer is read from, and the settings it carries are laid on top. It is
// the one place the daemon resolves a workspace — the launch resolution and
// every workspace a request names both come through here — so that command
// line reaches every one of them by construction rather than by each site
// remembering to apply it.
//
// The root is supplied explicitly as the flag root, so discovery is not
// consulted where one is given; an empty root discovers upward from the working
// directory, which is what the launch resolution with no --workspace-root does.
//
// A workspace whose configuration is held — a configuration file its cascade
// merges is a link leading out of it — comes back as its held view rather than
// as the refusal (workspaceconfig.ResolveOrHold): the process still starts over
// it, and the requests that list what it holds are answered from that view. What
// decides that only those are is the routing path (session.dispatch), which hands
// a held view to no other handler.
func resolveWorkspace(root string, flags workspaceconfig.FlagOverlay) (*workspaceconfig.ResolvedWorkspace, *workspaceconfig.HeldWorkspace, error) {
	return workspaceconfig.ResolveOrHold("", root, flags)
}

// resolveBuildOnInspect applies the build-on-inspect precedence: an explicit
// flag (flag non-nil, set from --build-on-inspect) wins over the config-file
// key; absent the flag, the config-file value applies.
func resolveBuildOnInspect(flag *bool, cfgValue bool) bool {
	if flag != nil {
		return *flag
	}
	return cfgValue
}

// Diagnostic is the wire shape returned by `aggrega/validate` and
// `aggrega/diagnostics` (and pushed via aggrega/publishDiagnostics).
// Line + Column are 1-based per LSP-aligned convention; Severity is
// one of "error" / "warning" / "info".
//
// EndLine + EndColumn carry the 1-based end position of the token the
// diagnostic spans. When both are present (non-zero) the extension
// renders a range spanning the whole token; when absent the extension
// falls back to a point-style range at the start position. omitempty
// keeps the wire backward compatible — pre-end-position clients ignore
// the fields and post-end-position clients consuming an envelope
// without them fall through to point-style.
//
// Source names which of the daemon's diagnostic layers raised the entry, so a
// client can group them instead of showing one undifferentiated list. It is
// always present: a client must never have to tell "no source" apart from one of
// the layers, which is why it is stamped at each layer's own boundary rather
// than at the construction sites.
//
// The layers answer different questions about one file, so an entry from each
// can stand on the same line without either being a duplicate of the other: one
// says the build is not correct, another that the entity is not
// publishable. A client that showed them as one list would report a single
// problem twice; reading Source is what separates them.
//
// Code carries a stable, machine-matchable code for what the entry reports,
// independent of Message, so a client recognises it without matching prose. One
// key carries the code whoever assigned it, because a consumer asking what a
// finding is does not care who named it, and two keys for one question is a
// fracture rather than a distinction. Which kind of code is in hand follows from
// Source, which already names the layer that raised the entry. On the semantic
// layer the value is the string the failing condition is registered under, so it
// is what a Go consumer of the same failure reads with errors.CodeOf. On the
// build layer an advisory's entry carries whatever code the render advisory
// arrived carrying — assigned wherever that advisory was raised, a rendering
// plugin or the render itself, so the code names what the finding is and not who
// found it — and such a code names a class of advisory rather than a registered
// condition, so it is not a value errors.CodeOf ever reports; the build layer's
// entries that report a condition — the refusal a render stopped on, a reference
// declined for want of a pin — carry its registered code, as the semantic layer's
// entries do. On the publishing-conventions layer it is the
// finding's identity — the rule that produced it, or, for a finding naming no
// rule, the code its producer assigned — which is the identifier the command
// line's row prints for that finding and the value the structured output of
// `aggrega lint` carries for it, as ruleId or, naming no rule, as code, so one
// finding keeps one identity across the surfaces. A rule the compiler declares is
// registered as a condition under that identity, so for such a rule it is also
// the value errors.CodeOf reports for the rule's condition; a rule from a
// linter's own rule set names no registered condition, and nor does a finding
// naming no rule.
//
// The wire name is the one a machine-matchable code independent of the message
// already carries on the other structured surfaces here — the publishing linter's
// findings and the plugin diagnostic shape — so one concept keeps one spelling
// across them.
//
// It is absent when nothing that produced the entry assigned a code, which is a
// fact about the entry rather than a gap, and both kinds have that case: a
// failure naming no registered condition — a buffer no YAML parser will read, and
// a stage that reports a failure without naming a condition, have none to report
// — and an advisory whose raiser assigned none. So a client treats the key as
// optional and branches on it only when it is there — the same posture the
// end-position keys ask for.
//
// It is not the numeric code on a JSON-RPC error envelope, which names a state
// of the workspace rather than a condition and travels on a different object.
//
// ShortCode and CodeDescription are what the entry carries for the READER rather
// than for the program, and they are documented on [ConditionCodes], where the
// division between the three keys is stated once.
//
// Classification, Suggest and KeyPath are the facts a producer computed that the
// message does not contain, and they are documented at their declarations below.
// They are keys rather than sentences folded into Message for the reason Message
// itself is carried verbatim: a fact a program can read is worth more than the
// same fact spelled inside prose a program would have to parse.
type Diagnostic struct {
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity string `json:"severity"`
	Message  string `json:"message"`

	// The identifiers of what the entry reports. Embedded so the keys sit on the
	// entry itself rather than nested under one of their own, and so the only way
	// to fill them is a constructor that decides all three together.
	ConditionCodes

	// Classification is the version-impact verdict the entry reports, when the
	// diagnostic it was projected from carried one. It is the producer's verdict
	// passed through rather than recomputed here: deciding what a change does to a
	// version is a rule's judgement, and a second derivation at this boundary
	// would be a copy that agrees until it does not.
	Classification string `json:"classification,omitempty"`

	// Suggest is the remediation the producer offered alongside the diagnostic,
	// carried through as the producer worded it.
	//
	// It is the part of a finding a reader ACTS on, so dropping it leaves a client
	// showing what is wrong and withholding what to do — which makes the reader
	// diagnose the same finding a second time on a surface that already had the
	// answer. It is absent where the producer offered no hint, which is a fact
	// about that producer rather than a gap here.
	Suggest string `json:"suggest,omitempty"`

	// KeyPath is the dotted path into the authored document that the diagnostic's
	// own location carried, when its producer located the issue structurally
	// rather than by line.
	//
	// It is the producer's coordinate, and it answers a different question from
	// the position keys above: those say where the entry is DRAWN, this says what
	// the producer NAMED. A client that re-anchors an entry after an edit, or
	// groups entries by the document element they concern, needs the coordinate
	// and cannot recover it from a line. An entry whose producer carried no such
	// location — a Go condition reported through this wire — carries none.
	KeyPath string `json:"keyPath,omitempty"`

	// Origin is the plugin URI of the linter attachment that raised a
	// publishing-conventions finding, carried as `aggrega lint` carries it under
	// the same key. It is present only when more than one linter attachment ran,
	// which is when a reader needs it to tell one attachment's finding from
	// another's, and absent on every other entry.
	Origin string `json:"origin,omitempty"`

	Source    string `json:"source"`
	EndLine   int    `json:"end_line,omitempty"`
	EndColumn int    `json:"end_column,omitempty"`

	// unplaced reports that the entry is drawn where keyPathSpan draws an entry
	// nothing it carries resolved to a key for: the document's own kind: key, its
	// metadata.name, or the head of the file. Such an entry is placed no more
	// precisely than its document, and its position alone no longer says so,
	// because those keys are also places a finding can genuinely point at.
	//
	// It is the daemon's own fact and never travels on the wire: a client reads
	// where an entry is drawn, and restatesRefusal is what reads whether that
	// position stands in for none. An entry a producer draws at the head of the
	// file as a literal, without asking keyPathSpan, leaves it false and is
	// recognised by that position instead.
	unplaced bool
}

// ConditionCodes are the identifiers a [Diagnostic] carries for what it reports:
// the one a program matches on, the one a reader quotes, and where a reader goes
// for more.
//
// # Why there are three keys and not one
//
// A condition carries two identifiers and they are shaped for two jobs. The
// descriptive code is qualified and hyphenated, so it says what the condition is
// and is what a consumer branches on. The short code is the letter E and four
// digits, so it fits at the head of a printed line and is what a reader can quote
// in a report, type into a search, or look up. Neither replaces the other, and a
// single key carrying whichever one the layer happened to have would be one key
// answering two questions — so a client holding it could not tell which it had.
//
// CodeDescription is the third because it answers neither question: it is where
// the condition is explained, which is a fact about the documentation rather than
// about the entry. It is the protocol's own structure for exactly this, so a
// protocol-aware client renders a "learn more" affordance without being taught
// anything about this compiler, and no client needs its own copy of the
// explanations.
//
// # When each key is absent
//
// All three are optional, and what decides their presence is what UNDERLIES the
// entry rather than which layer published it. That distinction is worth stating
// because the layer is nearly a proxy for it and is not one: an entry whose code
// names a registered halting condition carries all three keys wherever it is
// published, and an entry whose code names something else carries the descriptive
// code alone.
//
// An entry naming no condition at all carries no key. A buffer no YAML parser will
// read has none behind it, and every key would be a claim about a condition that
// does not exist.
//
// The codes that are NOT conditions are a class of render advisory and the
// identity of a conventions finding no condition is registered under — a rule
// from a linter's own rule set rather than one the compiler declares, or the code
// a linter assigned a finding that names no rule. Neither has a
// short code, and neither is documented on the page the pointer resolves to — a
// short code minted for them would be an identifier no lookup resolves, and a
// pointer would resolve to a page that does not describe what the entry
// reported. Advisory classes are the ordinary content of the build layer, which
// is why that layer nearly predicts the keys; it nonetheless carries entries that
// do name a registered condition — the refusal a render stopped on, and a
// reference declined for want of a pin — and those carry all three. A
// conventions rule the compiler declares is registered under its own identity,
// so its entry carries all three as well.
//
// So a client tells the three cases apart from the keys alone, and does it without
// knowing anything about the layers: no code at all, a code that resolves to
// nothing further, and a code with a quotable form and somewhere to read about it.
type ConditionCodes struct {
	// Code is the machine-matchable code, described in full on [Diagnostic].
	Code string `json:"code,omitempty"`

	// ShortCode is the condition's compact code — the letter E and four digits —
	// which is the identifier a reader quotes and looks up.
	//
	// It travels beside Code rather than replacing it because the two reach
	// different consumers, and because Code's contract is that a client matches on
	// it: changing what that key carried would break every consumer of it without
	// a single one failing loudly.
	//
	// The key is spelled the way this wire spells a name of more than one word,
	// which is how nearly every key on it is spelled. The two position keys on the
	// diagnostic are the exception and not the rule — they predate the convention
	// and are the shape a client already binds to — so a new key follows the wire
	// rather than its two nearest neighbours, and sits beside the protocol's own
	// key below without introducing a third spelling into one object.
	ShortCode string `json:"shortCode,omitempty"`

	// CodeDescription is where the condition is explained.
	//
	// The key is spelled as the protocol spells it, rather than in this wire's own
	// convention for its own keys, because it IS the protocol's field: a client
	// that knows the protocol and nothing about this compiler renders it, and a
	// key renamed to match the neighbours would be a bespoke field wearing the
	// protocol's meaning.
	CodeDescription *CodeDescription `json:"codeDescription,omitempty"`
}

// CodeDescription is the protocol's structure for a reference to open for more
// information about a diagnostic.
type CodeDescription struct {
	// Href is the address the reference resolves to.
	Href string `json:"href"`
}

// conditionCodesOf returns the identifiers of the condition err's chain names, or
// the zero value when the chain names none.
//
// It is the one place the three keys are decided together, and that is what it is
// for. Reading the codes at each construction site would let a site report a code
// while omitting the quotable one — which is a diagnostic a reader cannot look up,
// reported by a surface that had the answer in hand. Deciding all three here means
// a site cannot report a partial answer by omission.
//
// The pointer is present exactly when the short code is, because the page it
// resolves to is keyed on the short code: an entry with no short code has nothing
// to look up there, and a pointer sent anyway would resolve to a page that does
// not document what the entry reports.
//
// The second return of each read is deliberately dropped here rather than at each
// caller. On this wire the empty string and the omitted key are the same statement
// — the entry names no condition — so a boolean beside it would carry nothing a
// client could act on, and a per-site choice about it is a choice every
// construction site would have to make the same way.
func conditionCodesOf(err error) ConditionCodes {
	code, _ := cerrors.CodeOf(err)
	shortCode, _ := cerrors.ShortCodeOf(err)
	codes := ConditionCodes{Code: code, ShortCode: shortCode}
	if shortCode != "" {
		codes.CodeDescription = &CodeDescription{Href: haltref.ExplanationURL()}
	}
	return codes
}

// classCode returns the identifiers for an entry whose code names a CLASS rather
// than a registered condition: a render advisory's class, or the identity of a
// publishing-conventions finding no condition is registered under. A conventions
// rule the compiler declares names its condition and takes [conditionCodesOf]
// instead, so that its entry quotes the short code the command line prints.
//
// It carries the descriptive code and nothing else, and the omission is the
// statement rather than a gap. Such a code names no registered condition, so
// there is no short code to quote and nothing on the halting-conditions page to
// point at — an identifier or a pointer invented for it would be one no lookup
// resolves.
//
// It exists as a named constructor rather than as a bare literal so that the
// decision is made once and reads as a decision. The keys cannot be filled in a
// [Diagnostic] literal, so every site that has a code states which of the two
// kinds it holds.
func classCode(code string) ConditionCodes {
	return ConditionCodes{Code: code}
}

// The editor wire's severity tiers: the closed set a [Diagnostic]'s Severity
// field carries.
//
// They are declared rather than written out at each construction site because
// this daemon handles two severity vocabularies that share a word. Rendering
// plugins report halt, warn and info; the editor wire reports error, warning and
// info, and info is spelled the same on both. A bare literal at a construction
// site therefore reads as belonging to either vocabulary, while a named tier says
// which wire the value is going out on.
//
// The values are the JSON strings themselves, so the bytes a client receives are
// a function of these declarations. The [Diagnostic] documentation above names the
// same three strings, because they are the contract a client that reads the
// payload without linking this package works against.
//
// Tests asserting an expected editor severity keep their own literals on purpose.
// An assertion written against these constants would agree with them by
// construction and could no longer catch a change to the value going over the
// wire, so that near-duplicate is deliberate and is not to be unified away.
const (
	editorSeverityError   = "error"
	editorSeverityWarning = "warning"
	editorSeverityInfo    = "info"
)

// The layer sources. DiagnosticSourceSemantic covers everything the resolution
// and analysis stages report about the authored documents;
// DiagnosticSourceBuild covers the advisories a render raises, which are the
// findings `aggrega build` prints; DiagnosticSourceConventions covers the
// publishing-conventions findings, which are the findings `aggrega lint` prints.
// So each value names the command whose output the findings are rather than an
// internal stage, and a client that has run one of those commands already knows
// what an entry under that source is about.
const (
	DiagnosticSourceSemantic    = "aggrega"
	DiagnosticSourceBuild       = "aggrega-build"
	DiagnosticSourceConventions = "aggrega-lint"
)

// stampSource sets src on every entry in diags and returns diags.
//
// It mutates in place, which is deliberate: a caller that both stores a slice
// and returns it on the same request stamps both with one call. The layer is
// authoritative — an entry arriving with some other source is overwritten
// rather than preserved, because a diagnostic's source is a fact about which
// layer published it and no construction site is entitled to claim otherwise.
func stampSource(diags []Diagnostic, src string) []Diagnostic {
	for i := range diags {
		diags[i].Source = src
	}
	return diags
}

// session is the daemon's process-level state: everything one running daemon
// holds that is NOT about a workspace. One session exists per process, for the
// life of the dispatch loop.
//
// The split between this and [Server] is the daemon's central shape. A workspace
// is an argument to each request rather than a property of the process, so the
// state a workspace owns cannot live here: putting it here is what would make
// two callers asking about two workspaces share one answer. What lives here is
// the transport, the negotiated protocol state, the injected build identity, and
// the registry of the workspaces this process has been asked about.
//
// Concurrency. The daemon dispatches handlers through a bounded worker pool
// whose size is configurable via concurrency.pool_size (default 4). When the
// pool size is greater than 1, handlers run concurrently, so every field a
// handler touches is synchronized to support that. The synchronized surfaces
// here are:
//
//   - positionEncoding is held in an atomic value: the handshake handler stores
//     it, every position-mapping site loads it.
//
//   - workDoneProgress is an atomic bool, for the same reason.
//
//   - pushRoot is held in an atomic value: the handshake handler stores what the
//     client declared, and every publication site loads it to decide whether the
//     workspace it is about is the one pushes are allowed for.
//
//   - shuttingDown is an atomic bool: the dispatch loop's acceptance gate and
//     the shutdown handler store it, the acceptance gate loads it.
//
//   - The per-request cancel registry (cancelTracker) is internally
//     synchronized by its own mutex: each in-flight handler tracks and untracks
//     its id under the lock, so concurrent Track / Untrack across the pool need
//     no external lock.
//
//   - The workspace registry is internally synchronized by its own mutex, which
//     it needs because it is the one map here that grows during handler
//     execution: a request naming a workspace nothing has asked about yet
//     installs an entry for it.
//
// The remaining fields (compilerVersion, toolchain, the injected functions, the
// launch resolution, serverCtx/serverCancel, the cancelTracker and registry
// pointers, the streams) are written once at construction before the worker pool
// starts, then only read during handler execution, so they are immutable
// snapshots needing no lock. The reader goroutine reads stdin and writes
// channels; it never touches mutable state. The id-order stdout serializer is
// the sole owner of the output writer, so no worker touches out directly.
type session struct {
	// compilerVersion is the binary build identity injected from the command
	// layer (RunConfig.CompilerVersion), stamped into the IR provenance the
	// daemon produces and reported on the handshake's answer, so inspect output,
	// Tier-4 output and the handshake report the same version the CLI does.
	compilerVersion string
	// toolchain is the stamp a dependency resolution performed here records into
	// the lockfile it writes, injected from the command layer
	// (RunConfig.Toolchain) for the same reason compilerVersion is. Nil for a
	// session built as a struct literal, which is the in-memory test harness: the
	// stamp is advisory, so a lockfile written without one is complete and simply
	// records nothing about which binary produced it.
	toolchain *lockfile.ToolchainStamp

	// launchRoot and launchCfg are the workspace resolution the process performed
	// when it started, from --workspace-root or from discovery upward out of the
	// working directory.
	//
	// This is NOT the workspace any request acts on: a request names its own, and
	// neither field is consulted to answer one. Between them they have exactly
	// two jobs. launchCfg sizes the worker pool, which is a property of the
	// process and cannot be a property of a request — a pool cannot be resized
	// per request, so a request naming a workspace whose configuration asks for a
	// different pool would be asking for one. And launchRoot is the DEFAULT
	// DECLARATION for pushes: a client that declares no workspace at the
	// handshake is pushed the diagnostics of the workspace the process was
	// pointed at, which is what the operator declared by pointing it there.
	//
	// They are the resolution's two derived values rather than the resolution
	// itself, because nothing at this level needs the whole of it: each workspace
	// entry keeps its own, which is what answers a request for the effective
	// configuration.
	launchRoot string
	launchCfg  workspaceconfig.Config

	// buildOnInspectFlag is the --build-on-inspect flag as the operator passed
	// it, or nil when they did not. It is a property of how the process was
	// launched rather than of a workspace, which is why it lives here while the
	// dial it resolves into lives on each workspace: the flag overrides whatever
	// that workspace's own configuration says.
	buildOnInspectFlag *bool

	// flags is the command line the daemon was launched with, as it bears on
	// configuration. Like the flag above it is a property of the launch rather
	// than of a workspace, and every workspace resolveWorkspace resolves is
	// resolved with it. The zero value changes nothing, which is the in-memory
	// test harness's shape.
	flags workspaceconfig.FlagOverlay

	// installCLIPlugin installs a command-extension plugin as a top-level command,
	// injected from the command layer (RunConfig.InstallCLIPlugin) because the
	// install's collision guard reads the freshly built command tree, which lives
	// in the main package. Nil for a Server built as a struct literal, and nil in
	// any process that did not wire it; the handler refuses rather than reporting
	// an install that did not happen.
	installCLIPlugin pluginops.CLIInstaller
	// resolveImportPlugin resolves an importer or parser plugin URI to its module
	// bytes, injected from the command layer (RunConfig.ResolveImportPlugin)
	// because the plugin cascade it binds is assembled there and shared with the
	// install path, the listing and the runtime plugin runner. Nil for a Server
	// built as a struct literal, and nil in any process that did not wire it; the
	// handler refuses rather than reporting a conversion that did not happen.
	resolveImportPlugin importops.PluginBytesResolver

	// docs is what the context the process was launched with states about the
	// documentation bundle — the cache root it is kept under, the target an
	// acquisition reaches — stated again on each request's context before an
	// explanation reads the bundle. A request's context derives from serverCtx
	// rather than from the launch context, so without this a launch's statement
	// would reach no request. No production launch states anything, and the zero
	// value, which a session built as a struct literal carries, states nothing.
	docs docsbundle.Declarations

	// shuttingDown is set at the dispatch loop's acceptance of the first
	// aggrega/shutdown message — on the single-threaded main loop, so
	// every message accepted afterward strictly observes the flag. The
	// acceptance-boundary gate consults it to reject subsequent requests
	// with errShuttingDown and drop subsequent notifications before they
	// reach a worker. It stays atomic because the shutdown handler stores
	// it and the gate loads it; both run on the main loop today, and the
	// atomic keeps the surface safe if a store ever moves onto a worker.
	shuttingDown atomic.Bool

	// serverCtx is the session-level context every per-request context
	// derives from; serverCancel cancels it. The reader goroutine calls
	// serverCancel on the SECOND aggrega/shutdown (the abort), which
	// cancels the derived context of any in-flight handler so it returns
	// at its next phase boundary within the drain budget. The FIRST
	// shutdown does not cancel — it drains in-flight work to completion.
	// Both are initialised in dispatchLoop. serverCancel is idempotent —
	// the dispatch loop also defers it as an exit backstop.
	serverCtx    context.Context
	serverCancel context.CancelFunc

	// cancelTracker maps an in-flight request's id to its per-request
	// cancel func, so a specific running request is addressable by id.
	// It stores the same per-request cancel handle handle already owns
	// (a second address, not a second cancel authority); Track / Untrack
	// run inside handle for every id-bearing request. The per-id cancel
	// pickup it exposes is wired to the $/cancelRequest notification,
	// which the dispatch loop takes inline at its acceptance boundary
	// rather than submitting to the pool — see requestcancel.Registry.
	// Constructed lazily in dispatchLoop alongside serverCtx; the
	// in-memory test harness may construct it earlier.
	cancelTracker *requestcancel.Registry

	// pushRootValue holds the workspace root the daemon may push diagnostics
	// for: the one the client declared at the handshake, or the launch
	// resolution's root when it declared none.
	//
	// It is the whole of the push rule, and the rule is about who asked. A
	// diagnostic that arrives unasked-for belongs on the problem list of the
	// workspace whoever is reading has open; a diagnostic about some other
	// workspace, produced because a second caller asked a question, does not. So
	// a publication whose workspace is not this one is dropped and the findings
	// travel on that request's own response instead — which keeps one client's
	// question out of another client's problem list.
	//
	// The empty string means no workspace may be pushed for, which is what a
	// client that declares the empty root has asked for. Held in an atomic value
	// because the handshake handler that stores it and the publication sites that
	// load it run on different worker goroutines under the pool.
	pushRootValue atomic.Value

	// workspaces is every workspace this process has been asked about, each with
	// the state held for it. It is the one map here that grows during handler
	// execution, and it carries its own lock for that reason.
	//
	// Entries are KEYED rather than replaced, which is the difference between
	// this and anchoring. A second workspace gets its own entry; it does not
	// evict the first's. So a developer whose editor has been open for an hour
	// does not pay a cold start because something else asked a question about
	// somewhere else.
	workspaces *workspaceRegistry

	in     *bufio.Reader
	out    io.Writer
	stderr io.Writer

	// display is the one display every run this process makes shows on, over
	// stderr, for the life of the process: an advisory a run shows once — a plugin
	// resolved with no recorded digest, a catalog view's advisory — reaches the
	// launch stream once, however many requests raise it, while each run still
	// records it on the advisory channel the editor reads. Run sets it; a session
	// built without Run has none, and its runs show on stderr directly (runDisplay).
	display *pipeline.OperationDisplay

	// positionEncodingValue holds the negotiated position encoding,
	// which selects how Position.Character offsets are interpreted in
	// JSON-RPC requests + responses. Defaults to UTF-16 (LSP 3.17
	// protocol default). The aggrega/initialize handler stores a new
	// value when the client negotiates a different encoding via the
	// general.positionEncodings capability; every position-mapping
	// site loads it via the positionEncoding accessor. Held in an
	// atomic value because the initialize handler that stores it and
	// the read sites run on different worker goroutines under the pool.
	positionEncodingValue atomic.Value

	// workDoneProgressValue holds whether the client said it can handle
	// the work-in-progress notifications a progress token would produce.
	// Defaults to false — an undeclared capability is an unsupported one,
	// which is the protocol's own reading — so a session that negotiates
	// nothing is never sent a notification it did not ask for. The
	// aggrega/initialize handler stores it from the client's
	// window.workDoneProgress capability, and the dispatch path loads it
	// via the workDoneProgress accessor to decide whether a request may
	// carry a token at all. Held in an atomic value for the same reason
	// the position encoding is: the initialize handler that stores it and
	// the read site run on different worker goroutines under the pool.
	workDoneProgressValue atomic.Bool

	// testInDispatchHook, when non-nil, runs at the top of handle()
	// before per-method dispatch. The production setup never sets
	// this field — it is the test seam tests use to inject
	// controllable handler latency for timing-sensitive coverage
	// (e.g., distinguishing arrival-based from observation-based
	// drain-timer semantics). A nil hook is a no-op.
	testInDispatchHook func()

	// testCtxHook, when non-nil, runs inside handle() with the request's
	// per-request context and id after both are established, so a test
	// can observe the live per-request context (e.g. block on its
	// Done() to assert shutdown or per-id cancellation propagates). The
	// production setup never sets this field. A nil hook is a no-op.
	testCtxHook func(ctx context.Context, id json.RawMessage)

	// testValidateGateHook, when non-nil, runs inside handleValidate at the
	// moment the parse cache has been seeded and the diagnostic layers have not
	// — the window a concurrent reader of the same file used to be answered
	// from. The production setup never sets this field; it exists so a test can
	// hold a validation open exactly there and drive readers into that window
	// deterministically, rather than racing for it and covering the window only
	// on the runs that happened to land. A nil hook is a no-op.
	testValidateGateHook func(file string)

	// testDiagnosticsDecideHook, when non-nil, runs inside handleDiagnostics
	// after the wait for the validations running when the request arrived and
	// before its first parse-cache lookup. The production setup never sets this
	// field; it exists so a test can hold a reader there while a validation that
	// registered after the wait seeds the parse cache, which is the interleaving
	// the wait after the lookup closes, and which concurrent traffic reaches only
	// on the runs that happen to land in it. A nil hook is a no-op.
	testDiagnosticsDecideHook func(file string)

	// testDiagnosticsFoundHook, when non-nil, runs inside handleDiagnostics after
	// its first parse-cache lookup has found the buffer and before its second
	// wait. The production setup never sets this field; it exists so a test can
	// hold a reader that has found one text while a validation of another text
	// seeds the parse cache and is cancelled, which is the interleaving the
	// parse-cache read after the second wait closes. A nil hook is a no-op.
	testDiagnosticsFoundHook func(file string)

	// testLockfileHoldHook, when non-nil, runs inside runTier4Validation each time
	// the validation holds the named Release to its lockfile, which it does only
	// once a gate over the Release's dependencies has refused on account of the
	// library versions the lockfile records. The production setup never sets this
	// field; it exists so a test can tell which validations ran a drift check. A
	// nil hook is a no-op.
	testLockfileHoldHook func()

	// testWorkspaceDocHook, when non-nil, runs inside the definition and hover
	// lookups for each workspace document their projection visits, with the
	// document's path. The production setup never sets this field; it exists so
	// a test can have the projection call back into the session's parse cache
	// and assert it is not running under the cache's own lock. A nil hook is a
	// no-op.
	testWorkspaceDocHook func(path string)

	// resolveDependencies performs the dependency resolution the resolution,
	// build and import operations run. Nil, the production value, runs
	// pullops.Run; a test supplies one to put a chosen failure through those
	// operations' answers.
	resolveDependencies func(ctx context.Context, cfg pullops.Config) (pullops.Result, error)

	// validationWaitBudget overrides how long a diagnostics request waits for a
	// validation of its file that is already running. Zero — the production
	// value, since nothing outside the in-memory test harness sets it — means
	// the package default, so a real daemon always waits that. Tests pass a
	// short value so the deadline's own behaviour exercises in subsecond wall
	// time instead of holding a test open for the real budget.
	validationWaitBudget time.Duration
}

// Server is what one request is answered against: the process-level [session],
// shared by every request, together with the ONE workspace that request named.
//
// It is constructed per request, from the workspace the request carries, and it
// is where every handler's receiver points. **Nothing here is a property of the
// process.** The daemon remembers no workspace between requests and holds none
// as the answer to "which workspace is this about" — a request that acts on a
// workspace names it, so two requests naming two workspaces are answered
// against two of these and cannot see each other's entities, Releases or
// diagnostics.
//
// Concurrency. The workspace fields are written once when the workspace's entry
// is created, before it is published into the registry, then only read during
// handler execution — so they are immutable snapshots needing no lock, exactly
// as they were when there was one of them. What each entry owns and synchronizes
// for itself:
//
//   - The parse cache and the catalog lookup are each internally synchronized by
//     their own mutex; callers need no external lock. A handler resolving a
//     Release does NOT pin the workspace's catalog: it forks a request-scoped
//     view (ForRequest) carrying its own lockfile-pin snapshot and pin-dependent
//     caches, so one request's pins can never interleave into another's
//     multi-step resolution. The workspace's catalog holds only the
//     pin-independent, workspace-stable Tier-1 indexes, snapshotted into each
//     view; it is reset only on invalidation of that workspace.
//
//   - The per-file diagnostics maps are guarded by diagMu, which is this
//     workspace's own. Publication copies the file's slice under the lock and
//     marshals outside it. Two workspaces answered concurrently take two
//     different locks, so neither waits on the other.
//
//   - The in-flight validation tracker is internally synchronized by its own
//     mutex and holds it for O(1) map work only — never across a validation,
//     which would serialize the daemon behind one file and undo the pool. It is
//     what makes the two stores above readable as one answer: a diagnostics
//     request for a file whose validation is running waits for that validation
//     rather than reading between its two writes.
//
// No field holds a Release. A request that acts on one names it, and the
// resolution is request-scoped from end to end, so there is no shared Release
// state for the pool to synchronize.
type Server struct {
	*session

	// workspaceRoot is the absolute, cleaned root of the workspace this request
	// acts on: the value the request named, resolved through the same chokepoint
	// the process's own launch resolution runs through. Empty only for a request
	// whose subject is not a workspace at all.
	workspaceRoot string

	// configSource names the configuration layer that supplied this workspace's
	// settings. Surfaced on the handshake for the workspace a client declared.
	configSource string

	// workspaceMarker names the marker tier that anchored this root via
	// discovery. The zero value (no marker) when the root was supplied
	// explicitly, since no marker was consulted in that path — unless the root
	// names the directory the process was launched over, which reports what
	// anchored the launch (session.workspaceOrHeldFor). Surfaced on the
	// handshake via its String() wire token.
	workspaceMarker workspaceconfig.Marker

	wsConfig workspaceconfig.Config

	// resolvedWorkspace is this workspace's resolution kept whole rather than
	// only as the values derived from it above. It is what answers a request for
	// the effective configuration and each setting's originating layer, so that
	// answer is the same resolution the handshake's workspace root and
	// configuration layer report for the same root and cannot disagree with it.
	//
	// Nil only for a Server built as a struct literal, which is the in-memory
	// test harness, and for a request whose subject is not a workspace.
	resolvedWorkspace *workspaceconfig.ResolvedWorkspace

	// buildOnInspect is the resolved serve build-on-inspect dial (the
	// --build-on-inspect flag overriding this workspace's serve.build_on_inspect
	// config key). When false (the default), handleIrGraph returns the IR graph
	// without running the artifact-rendering stage; when true that stage runs,
	// so the advisories it raises surface as an additional diagnostic layer.
	// It selects that stage and nothing else: the preview posture is the
	// inspection one under either value, so the dial turns no gate on.
	//
	// It is resolved per workspace because the config key is a workspace's own,
	// while the flag that overrides it is the process's — so two workspaces
	// answered by one daemon read their own key and both honour the flag.
	buildOnInspect bool

	// lintOnValidate is the resolved serve.lint_on_validate dial for this
	// workspace. When false — the default — a validation reports the correctness
	// layers alone and no publishing-conventions finding reaches a client. When
	// true, a validation of a catalog entity also runs the conventions rules over
	// the buffer it validated and publishes what they found as a third layer.
	//
	// It gates that layer and nothing else. aggrega/lint answers whatever the
	// request asks for under either value, because a caller sending it has asked
	// for the check by name; the dial decides only whether the check also runs
	// where nobody asked for it.
	//
	// There is no flag counterpart, unlike buildOnInspect. The question the dial
	// answers is about a workspace's own content, and whoever has that question
	// is authoring the workspace rather than launching the daemon — an author
	// never passes this process its arguments, their editor does.
	lintOnValidate bool

	// lazyCatalog is this workspace's catalog lookup: the per-URI Tier-1/2/3
	// cascade for the WHOLE catalog surface — Component + Feature (on-demand
	// cascade) plus the tolerantly-enumerated Recipe / FeatureRecipe / Aggregate /
	// Plugin / SchemaLibrary / MappingLibrary / WorkloadLibrary / ArtifactLibrary shell. Constructed once when
	// the workspace's entry is created, via catalog.NewLazyLookup; no
	// per-request reconstruction, no eager whole-catalog load. It holds the
	// workspace-stable, pin-independent Tier-1 filesystem indexes; Reset() on
	// invalidation re-walks that changed workspace and leaves every other
	// workspace's indexes standing.
	//
	// A Release-resolving handler does NOT read or pin this lookup directly. It
	// asks catalogFor for the lookup over that Release's catalog search stack —
	// this one, where the stack is the workspace's own list — and forks a
	// request-scoped view of it via ForRequest, seeded with that request's
	// lockfile pins and snapshotting the lookup's Tier-1 indexes, and threads
	// the view through closure compute and the render pipeline (AsCatalogLookup,
	// RecipeLookupWithManifest, SubAggregateLoader, MappingLibraries, ClosureLookup,
	// the closure-scoped extends + Pass-2). Each request therefore resolves against
	// its own immutable pin snapshot, so a concurrent request's pins never perturb
	// it — the consistency the worker pool depends on.
	//
	// What reads this lookup directly is what concerns no one Release. A request
	// that may name a Release reads it where it names none (workspaceTerms): the
	// workspace's entity index with the catalog directories' Features in it, the
	// by-name definition, completion, and hover and go-to-definition where neither
	// the parse cache nor the walk of the workspace declares the name. The
	// candidacy surfaces addressed by a workspace document's name or by a label
	// set name no Release, and read it always. A request naming a Release reads
	// that Release's lookup through catalogFor instead.
	lazyCatalog *catalog.LazyLookup

	// releaseCatalogs holds the lookup over each distinct Release catalog stack
	// catalogFor has been asked for, seeded with lazyCatalog under the
	// workspace's own list. It is the one piece of this entry written after the
	// entry is published, and it carries its own lock for that reason.
	releaseCatalogs *releaseCatalogs

	parseCache *cache

	// diagMu guards every read and write of this workspace's diagnostics maps.
	// The critical section is O(1) map work plus, at publish time, a copy of one
	// file's slice header; it never spans a pipeline run or any I/O. Writers
	// always reassign a whole slice (never mutate one in place), so a header copy
	// taken under the lock is a safe snapshot to marshal after releasing it.
	diagMu      sync.Mutex
	diagnostics map[string]semanticEntry

	// buildDiags is the second diagnostic layer, guarded by the same diagMu:
	// the coded advisories the render step raises, keyed by the file they are
	// attributed to. It is kept apart from diagnostics rather than merged into it
	// because the two layers refresh on different events — the semantic layer on
	// every buffer validation, the render layer only when an inspection actually
	// renders — so one overwriting the other would make each request erase the
	// other's findings. Reads compose every layer; writes only ever touch one.
	buildDiags map[string][]Diagnostic

	// buildRefusals holds, per file and guarded by the same diagMu, the entries
	// of buildDiags that are a refusal's findings rather than advisories. It is
	// replaced in the same call and under the same lock as buildDiags, so the two
	// never describe different builds. It is read only by the composition, which
	// does not report a document's own finding again where one of these already
	// reports it — see snapshotDiagnostics.
	buildRefusals map[string][]Diagnostic

	// operationRefusals holds, per Release and guarded by the same diagMu, the
	// refusal the latest answer to a build, a preview or a graph request for that
	// Release carried when it refused because a dependency does not resolve — the
	// one refusal of those requests a client files on a document itself, because
	// it is answered and never published. Each answer for the Release replaces it,
	// and it is forgotten with what the client was told at the handshake. Like
	// buildRefusals it is read only by the composition.
	operationRefusals map[string]operationRefusal

	// validations records which of this workspace's files are being validated
	// right now, so a diagnostics request naming one of them waits for the
	// validation and is answered with its findings rather than from a store that
	// validation is halfway through writing. It carries its own mutex and its
	// zero value is usable, so a workspace nothing has validated needs no
	// construction step. See validationTracker for why only the diagnostics
	// reader waits, and for why this cannot deadlock against the worker pool.
	//
	// It is per workspace for the same reason the stores above are: two
	// workspaces can hold a file at one relative path, and a shared tracker
	// would make a reader in one wait out a validation in the other.
	validations validationTracker

	// conventionDiags is the third diagnostic layer, guarded by the same diagMu:
	// the publishing-conventions findings for one authored file, keyed by that
	// file. It is kept apart from the semantic layer even though both refresh on
	// the same event, and what separates them is the source stamp rather than the
	// refresh schedule: the semantic write stamps its whole slice, so a
	// conventions finding appended to it would be published as a finding about
	// correctness and a client could no longer tell the two questions apart.
	conventionDiags map[string][]Diagnostic

	// publishMu serializes this workspace's publications and guards published.
	// It is a second lock rather than diagMu because it is held across the frame
	// write, which diagMu deliberately never is: a publication composes the
	// layers under diagMu, releases it, and marshals outside it.
	//
	// Holding it across the write is what keeps published in step with the wire.
	// Two concurrent publications about one file would otherwise be free to
	// compose, record, and then write in the opposite order, leaving the record
	// describing a frame the client never received and the client holding one the
	// record says was superseded — after which a later recomputation of the
	// recorded state is suppressed and the client keeps the stale entry forever.
	//
	// The lock order is publishMu then diagMu, and it is the only order taken
	// anywhere: nothing that holds diagMu publishes.
	publishMu sync.Mutex

	// published is what this workspace has told the client about each file: the
	// composed diagnostic state the last frame for that file carried, keyed the
	// way every per-file store here is keyed. A file no frame has been sent for
	// is absent, which is distinct from one whose last frame carried nothing —
	// the first has never been reported, the second is reported clean.
	//
	// It is what lets a publication that would restate the client's current view
	// be dropped rather than sent. That is not an optimisation: a client that
	// re-asks on being told something has changed turns a restatement into a
	// request, and the request produces the same restatement, so a publication
	// carrying no news is the whole engine of a loop that compiles forever
	// without an edit.
	//
	// It is forgotten at the handshake, where forgetPublished says why.
	published map[string][]Diagnostic

	// held is set on the state built for a workspace whose configuration is held —
	// a configuration file its cascade merges is a link leading out of it — and is
	// nil on every workspace whose configuration was read. Such a state carries no
	// configuration at all: wsConfig is the zero value, there is no resolution to
	// read, and the catalog lookup reads no directory. It is built per request and
	// never kept in the registry, so a link that is removed is read on the next
	// request, and only the requests that list what a workspace holds are ever
	// handed it (session.dispatch); every other request is answered with the
	// hold's refusal (heldRefusal).
	held *workspaceconfig.HeldWorkspace
}

// workspaceRegistry holds the state the daemon keeps for each workspace it has
// been asked about, keyed by that workspace's root.
//
// # The key, and where it is derived
//
// The key is the workspace root in ONE canonical spelling: its cleaned absolute
// path. It is derived at the request boundary, in [session.workspaceFor], from
// the value the request named — and nowhere else, for the same reason the
// per-file stores fix their key at the boundary rather than per handler. Two
// spellings of one root would otherwise install two entries, and a client would
// then be answered from a cold cache for a workspace the daemon already had warm.
//
// A root reached through a link is the exception, and keeps an entry of its own:
// it is the workspace the link leads to, but every answer is spelled from the root
// the request names, and the entry's caches hold paths in that spelling.
//
// A relative or empty value is refused rather than resolved. A file parameter has
// a workspace root to be relative to, so resolving one is lossless; a workspace
// root has nothing, so a relative value names no workspace and repairing it would
// mean guessing which one.
//
// # Why keyed rather than cleared
//
// Each entry holds a catalog lookup with its Tier-1 filesystem indexes, a parse
// cache and three diagnostic layers — all of it earned by walking a tree. An
// entry that were replaced whenever a different workspace was named would turn
// one question about somewhere else into a cold start for whoever is typing.
type workspaceRegistry struct {
	// mu guards byRoot. The critical section is a map read plus, on a miss, the
	// workspace resolution and the construction of one entry. That resolution
	// reads configuration files, so the lock is held across I/O — deliberately:
	// two concurrent first requests for one root would otherwise each build an
	// entry and one would be discarded along with whatever it had already cached.
	mu     sync.Mutex
	byRoot map[string]*Server
}

// newWorkspaceRegistry returns an empty registry.
func newWorkspaceRegistry() *workspaceRegistry {
	return &workspaceRegistry{byRoot: map[string]*Server{}}
}

// get returns the entry held for key, or nil when none is.
func (r *workspaceRegistry) get(key string) *Server {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byRoot[key]
}

// roots returns every key the registry holds, sorted, so a caller enumerating
// the workspaces reports the same sequence on every run rather than one
// reshuffled by map iteration.
func (r *workspaceRegistry) roots() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.byRoot))
	for root := range r.byRoot {
		out = append(out, root)
	}
	sort.Strings(out)
	return out
}

// positionEncoding returns the negotiated position encoding. It loads
// the atomic value the initialize handler set; an unset value (a session
// constructed without setPositionEncoding) reports the UTF-16 protocol
// default rather than an empty encoding.
func (s *session) positionEncoding() yamlpos.PositionEncoding {
	v, ok := s.positionEncodingValue.Load().(yamlpos.PositionEncoding)
	if !ok {
		return yamlpos.PositionEncodingUTF16
	}
	return v
}

// setPositionEncoding stores the negotiated position encoding. Called
// by the initialize handler when the client negotiates an encoding.
func (s *session) setPositionEncoding(enc yamlpos.PositionEncoding) {
	s.positionEncodingValue.Store(enc)
}

// workDoneProgress reports whether this session may be sent
// work-in-progress notifications. A session that never handled an
// initialize, or one whose client declared nothing, reports false.
func (s *session) workDoneProgress() bool {
	return s.workDoneProgressValue.Load()
}

// setWorkDoneProgress stores whether the client can handle
// work-in-progress notifications. Called by the initialize handler with
// what the client declared.
func (s *session) setWorkDoneProgress(supported bool) {
	s.workDoneProgressValue.Store(supported)
}

// pushRoot returns the workspace root the daemon may push diagnostics for: the
// one the client declared at the handshake, or the launch resolution's root when
// it declared none.
//
// The empty string means none may be pushed for. That is what a client asking
// for no pushes gets, and it is also what a session holding no launch
// resolution reports — the in-memory test harness, where a push has no declared
// workspace to belong to until a test declares one.
func (s *session) pushRoot() string {
	root, _ := s.pushRootValue.Load().(string)
	return root
}

// setPushRoot stores the workspace root pushes are confined to. Called by the
// initialize handler with what the client declared, and at construction with the
// launch resolution's root as the default declaration.
func (s *session) setPushRoot(root string) {
	s.pushRootValue.Store(root)
}

// pushesAllowed reports whether this workspace is the one the client declared at
// the handshake, and therefore whether an unasked-for diagnostic about it
// belongs on that client's problem list.
//
// A workspace-free request reports false, since there is no workspace for a
// publication to be about.
func (s *Server) pushesAllowed() bool {
	return s.workspaceRoot != "" && s.workspaceRoot == s.pushRoot()
}

// workspaceFor returns the state held for the workspace root a request named,
// creating it on first use.
//
// This is the single place a workspace root becomes a workspace, and the single
// place the registry key is derived — the cleaned absolute path. A handler never
// resolves one for itself, which is what keeps two handlers from installing two
// entries for one root under two spellings.
//
// The resolution goes through resolveWorkspace, the same chokepoint every
// aggrega command and the process's own launch resolution use, with the root
// supplied explicitly so discovery is not consulted: the caller named a root, so
// walking upward from somewhere else to find a different one would answer a
// question nobody asked. A root whose tree carries its own configuration file
// therefore contributes that file's settings exactly as it would on the command
// line, and the command line the daemon was launched with sits on top of them.
//
// Three refusals, each naming what to send instead:
//
//   - An empty value. The parameter states which workspace the request is about,
//     and no value states none.
//   - A relative value. A file parameter has a workspace root to be relative to,
//     so resolving one is lossless; a workspace root has nothing, so a relative
//     value names no workspace and repairing it would mean guessing which one.
//   - A value that is not an existing directory. A workspace is a tree, so a
//     path naming a file or naming nothing cannot be one, and answering from it
//     would report an empty workspace where the fault is a mistyped path.
//
// A workspace whose configuration is held is refused here too, with the hold's
// refusal: this is the resolution every request the configuration decides is
// answered against. The held view itself is workspaceOrHeldFor's, and only the
// routing path hands it on, to the requests that list what a workspace holds.
func (s *session) workspaceFor(root string) (*Server, error) {
	ws, err := s.workspaceOrHeldFor(root)
	if err != nil {
		return nil, err
	}
	if ws.held != nil {
		return nil, ws.heldRefusal()
	}
	return ws, nil
}

// workspaceOrHeldFor is workspaceFor with a held workspace answered by its held
// view (heldWorkspace) rather than refused. It is the one resolution of a
// workspace a request names; workspaceFor and the routing path both read it, so
// the refusal a held workspace draws and the view a listing is answered from come
// from one resolution of one root.
//
// A held view is built afresh on each request and never kept in the registry: a
// workspace's state is kept because it is earned by walking a tree, while a held
// view earns nothing worth keeping and would go on answering after the link that
// held it was removed.
func (s *session) workspaceOrHeldFor(root string) (*Server, error) {
	if root == "" {
		return nil, fmt.Errorf("the `workspaceRoot` parameter is required: send the absolute path of " +
			"the workspace root this request is about")
	}
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("the `workspaceRoot` parameter must be an absolute path, and %q is "+
			"relative: a workspace root has nothing to be relative to", root)
	}
	key := filepath.Clean(root)
	if ws := s.workspaces.get(key); ws != nil {
		return ws, nil
	}
	// Whether the root can be one is the shared resolution's judgement, the one
	// every resolution handed a named root asks; the sentence is this surface's,
	// naming the parameter the request sent.
	if _, rerr := workspaceconfig.NamedRootDir(key); rerr != nil {
		var named *workspaceconfig.NamedRootError
		if !errors.As(rerr, &named) {
			return nil, rerr
		}
		if named.NotADirectory() {
			return nil, fmt.Errorf("the `workspaceRoot` parameter names %s, which is not a directory: a "+
				"workspace root is a tree", key)
		}
		return nil, fmt.Errorf("the `workspaceRoot` parameter names %s, which cannot be read: %w", key, named.Unwrap())
	}

	s.workspaces.mu.Lock()
	defer s.workspaces.mu.Unlock()
	// Re-check under the lock: two concurrent first requests for one root both
	// reach here, and the second must be handed the entry the first installed
	// rather than a fresh one whose caches start cold.
	if ws := s.workspaces.byRoot[key]; ws != nil {
		return ws, nil
	}
	resolved, held, err := resolveWorkspace(key, s.flags)
	if err != nil {
		return nil, workspaceRefusal(key, err)
	}
	if held != nil {
		return s.heldWorkspace(held), nil
	}
	ws := s.newWorkspace(resolved)
	// A root naming the directory the process was launched over — through a link,
	// or spelled otherwise than the working directory was — is that workspace, so
	// it reports what anchored the launch, as the launch's own spelling of it does.
	// Its entry stays its own: every answer is spelled from the root it names.
	if launch := s.workspaces.byRoot[filepath.Clean(s.launchRoot)]; launch != nil && pathscope.SamePlace(key, launch.workspaceRoot) {
		ws.workspaceMarker = launch.workspaceMarker
	}
	s.workspaces.byRoot[key] = ws
	return ws, nil
}

// workspaceRefusal is the refusal a request naming the workspace at root draws
// when that workspace cannot be resolved: the resolution's own failure, in the
// frame naming which workspace it was, carried as the failure so the condition it
// names is identified on the answer.
func workspaceRefusal(root string, err error) error {
	return fmt.Errorf("resolve the workspace at %s: %w", root, err)
}

// heldRefusal is the refusal every request this held workspace's configuration
// decides is answered with: exactly the refusal the workspace draws where its held
// view is not taken (workspaceFor), so a request is refused alike whichever way it
// reached the hold.
func (s *Server) heldRefusal() error {
	return workspaceRefusal(s.workspaceRoot, s.held.Refusal())
}

// runDisplay is the display this process's runs show on: the process-lifetime
// display Run built over the launch stream, or, for a session built without Run,
// that stream itself.
func (s *session) runDisplay() io.Writer {
	if s.display != nil {
		return s.display
	}
	return s.stderr
}

// heldWorkspace builds the state a request listing a held workspace is answered
// from: the root, what anchored it, and nothing configured. There is no
// configuration to keep and no resolution to answer from; the catalog lookup
// reads no directory, because which directories a catalog reads is what the held
// configuration decides; and the caches start empty.
//
// The configuration layer the handshake reports for it is the built-in defaults',
// because no configuration file contributed anything this view answers with —
// and the handshake is all it is reported on, since nothing the defaults decide
// is answered from a held view.
func (s *session) heldWorkspace(held *workspaceconfig.HeldWorkspace) *Server {
	root := held.Root()
	heldCatalog := catalog.NewLazyLookup(root, "", nil, nil)
	heldCatalog.WriteNoticesTo(s.stderr)
	return &Server{
		session:         s,
		workspaceRoot:   root,
		configSource:    workspaceconfig.SourceDefaults.String(),
		workspaceMarker: held.Marker(),
		held:            held,
		lazyCatalog:     heldCatalog,
		parseCache:      newCache(0, 0),
		diagnostics:     map[string]semanticEntry{},
		buildDiags:      map[string][]Diagnostic{},
		conventionDiags: map[string][]Diagnostic{},
		published:       map[string][]Diagnostic{},
	}
}

// newWorkspace builds the state held for one resolved workspace. Every field is
// written here, before the entry is published into the registry, which is what
// makes the entry an immutable snapshot a concurrent reader needs no lock for.
//
// The catalog lookup takes a nil puller, so Tier-3 is disabled and no resolution
// through it reaches a registry — the same posture the command-line build
// resolves under, and the same one the daemon's two other acquisition seams
// hold. An editor session inspects a workspace as it stands; acquiring is what
// the verbs a user runs deliberately are for. Pins are deliberately not threaded
// here either: this lookup is shared across concurrently-served requests for
// this workspace, so a pin set installed on it would resolve another request's
// reads against the wrong Release. Each request forks its own pinned view via
// ForRequest.
func (s *session) newWorkspace(resolved *workspaceconfig.ResolvedWorkspace) *Server {
	cfg := resolved.Config()
	root := resolved.Root()
	// The session lookup reads the workspace's own configured list, every entry of
	// which the configuration names, so the list is its own named part. Both are
	// asked of the resolver like every other stack's rather than read off the
	// configuration here: the resolver is where a directory the configuration lists
	// twice becomes one entry, and a lookup handed the raw list would read it twice.
	//
	// A list the resolver refuses — it names a directory that is not one — does not
	// stop the workspace being served: the configuration still loads, and a request
	// that reads no catalog is still answered. The lookup is built over the list as
	// listed and treats the refused directory as it treats any directory it cannot
	// walk, and every request that refuses such a directory refuses this one with the
	// resolver's refusal, asked of it per request (catalogDirsRefusal,
	// runEntityValidation).
	sessionNamed, _ := resolved.NamedCatalogDirs("", nil)
	sessionCatalog := catalog.NewLazyLookup(root, cfg.ArtifactCacheDir, sessionNamed, nil, sessionNamed...)
	// The lookup's notices go where the process says what it has to say, and each
	// request's view forked from it writes there too.
	sessionCatalog.WriteNoticesTo(s.stderr)
	return &Server{
		session:           s,
		workspaceRoot:     root,
		configSource:      resolved.Source().String(),
		workspaceMarker:   resolved.Marker(),
		wsConfig:          cfg,
		resolvedWorkspace: resolved,
		buildOnInspect:    resolveBuildOnInspect(s.buildOnInspectFlag, cfg.Serve.BuildOnInspect),
		lintOnValidate:    cfg.Serve.LintOnValidate,
		lazyCatalog:       sessionCatalog,
		releaseCatalogs:   newReleaseCatalogs(sessionNamed, sessionNamed, sessionCatalog),
		parseCache:        newCache(cfg.ParseCache.MaxEntries, cfg.ParseCache.MaxBytes),
		diagnostics:       map[string]semanticEntry{},
		buildDiags:        map[string][]Diagnostic{},
		conventionDiags:   map[string][]Diagnostic{},
		published:         map[string][]Diagnostic{},
	}
}

// workspaceFree returns a Server for a request whose subject is not a workspace
// at all — the schema report, the document skeleton, and the handshake, which
// declares a workspace rather than acting on one.
//
// Its workspace fields are the zero value, so a handler that read one would read
// an empty root rather than some other caller's workspace. Which methods reach
// it is declared in the availability table and nowhere else.
func (s *session) workspaceFree() *Server {
	return &Server{session: s}
}

// canonicalFile renders a value naming a document into the one spelling every
// per-file store here is keyed by: that document's absolute path. A request may
// name a file relative to the workspace root, by absolute path, or by its file
// address, and all three name the same document, so what a request is answered
// with depends on the document it named rather than on how it spelled it. The
// address is read first, through documentPath, and from then on it is a path like
// any other; a value that is not an address reaches the steps below exactly as it
// arrived.
//
// Absolute is the canonical form because two consumers of the key require it and
// a workspace-relative one satisfies neither. The parse cache stats its own key
// to decide whether an entry went stale, and the daemon's working directory is
// not guaranteed to be the workspace root — root discovery walks upward from
// that directory, and an explicit root overrides discovery outright — so a
// workspace-relative key can resolve against some other directory or against
// nothing, and every entry then reads as stale. And the publishDiagnostics
// notification carries the key as the identifier a client matches against its
// own open documents, which it does by resolving it as a filesystem path.
//
// No path conversion is implemented here. pathscope.Resolve is the single home
// for the relative-to-absolute direction, the same one the Release parameter is
// resolved through, and catalog.RelativeToWorkspace is the single home for the
// opposite direction, which runTier4Validation uses where the comparison wanted
// is against the IR's own coordinate system. An absolute value is only cleaned,
// so two absolute spellings of one document — one of them carrying an interior
// traversal or a doubled separator — agree on a key.
//
// A value naming nothing is left where it stands, so such a request still
// answers as it did before: the empty string names no document; an absolute path
// stays absolute whether or not it resolves to a file, which is what keeps a
// request for a path outside the workspace answering as it did; and a relative
// path climbing out of the workspace is refused by pathscope.Resolve rather than
// silently joined onto the root, so resolving cannot turn an unknown path into a
// match for some other document. A Server holding no workspace root leaves a
// relative value untouched for the same reason — there is nothing to resolve it
// against.
func (s *Server) canonicalFile(file string) string {
	file = documentPath(file)
	if file == "" {
		return file
	}
	if filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	if abs, ok := pathscope.Resolve(s.workspaceRoot, file); ok {
		return abs
	}
	return file
}

// semanticEntry is what the semantic diagnostic layer holds for one file: the
// findings, and the text they describe.
type semanticEntry struct {
	diags   []Diagnostic
	checked checkedText
	// cascade marks a finding the Release cascade set about a document it loaded
	// from disk. It identifies the entries a later cascade call may withdraw when
	// the document no longer fails; an entry a validation wrote is never marked,
	// so the cascade never withdraws it.
	cascade bool
}

// checkedText names the text a semantic entry's findings describe, by its content
// address. The zero value names no text: it is what findings carry that describe
// a file as some other reader loaded it from disk rather than a buffer the daemon
// parsed, so they answer no diagnostics read (validatedDiagnostics).
//
// It is a digest rather than the text itself so that the comparison a
// diagnostics read makes under diagMu stays a constant-size compare, and so that
// an entry does not keep a superseded buffer alive after the parse cache has let
// it go.
type checkedText struct {
	digest string
}

// textChecked returns the checkedText naming content. It is the one derivation
// both sides of the comparison use — a validation storing what it found, and a
// diagnostics read naming the parse it holds — so the two cannot spell the same
// text two ways.
func textChecked(content []byte) checkedText {
	return checkedText{digest: digest.ContentDigest(content)}
}

// setDiagnostics records the diagnostics slice for file under diagMu, together
// with the text it describes: checked is textChecked of the buffer a validation
// checked, or the zero checkedText for findings bound to no buffer the daemon
// parsed. A nil slice is stored verbatim (it reads back as an empty result).
// This is the single write entry point for the diagnostics map; all
// handler write sites route through it so the locking discipline has
// one home — which is also why the semantic layer's source is stamped
// here rather than at each construction site, and why the key's
// coordinate system is fixed here too: a write site cannot key the map
// by a spelling the matching read would then miss. The binding is an argument
// rather than a default for the same reason: each write site states what its
// findings describe.
func (s *Server) setDiagnostics(file string, checked checkedText, diags []Diagnostic) {
	s.storeDiagnostics(file, semanticEntry{diags: diags, checked: checked})
}

// setCascadeDiagnostics records findings the Release cascade made about file as
// it loaded it from disk. They are bound to no buffer, like any entry stored
// with the zero checkedText, and are marked so dropStaleCascadeDiagnostics can
// withdraw them once the cascade no longer finds the document failed.
func (s *Server) setCascadeDiagnostics(file string, diags []Diagnostic) {
	s.storeDiagnostics(file, semanticEntry{diags: diags, cascade: true})
}

// storeDiagnostics is the one write into the semantic map, so the source stamp,
// the lock and the key's coordinate system have one home.
func (s *Server) storeDiagnostics(file string, entry semanticEntry) {
	stampSource(entry.diags, DiagnosticSourceSemantic)
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	s.diagnostics[s.canonicalFile(file)] = entry
}

// dropStaleCascadeDiagnostics removes every entry the cascade set whose file is
// not among keep, and returns the files it removed in path order so the caller
// can republish each as empty. An entry a validation wrote is left alone.
func (s *Server) dropStaleCascadeDiagnostics(keep []string) []string {
	kept := make(map[string]bool, len(keep))
	for _, f := range keep {
		kept[s.canonicalFile(f)] = true
	}
	s.diagMu.Lock()
	var dropped []string
	for file, entry := range s.diagnostics {
		if entry.cascade && !kept[file] {
			delete(s.diagnostics, file)
			dropped = append(dropped, file)
		}
	}
	s.diagMu.Unlock()
	// Notification order only; nothing rendered depends on it.
	sort.Strings(dropped)
	return dropped
}

// dropDiagnostics removes file's diagnostics entry under diagMu. No-op
// when the entry is absent.
func (s *Server) dropDiagnostics(file string) {
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	delete(s.diagnostics, s.canonicalFile(file))
}

// setConventionDiagnostics records the publishing-conventions findings for file
// under diagMu, replacing whatever that layer held for it. A nil or empty slice
// clears the entry rather than storing one, so a document whose findings were all
// fixed stops carrying them — and so does a document validated while the dial is
// off, which is what keeps the off position an absence rather than a stale
// memory of an earlier on position.
//
// It is the single write entry point for that layer, which is why the layer's
// source is stamped here rather than at the mapping site: the stamp is a fact
// about which layer published the entry, and a construction site is not entitled
// to claim otherwise.
func (s *Server) setConventionDiagnostics(file string, diags []Diagnostic) {
	key := s.canonicalFile(file)
	stampSource(diags, DiagnosticSourceConventions)
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	if s.conventionDiags == nil {
		s.conventionDiags = map[string][]Diagnostic{}
	}
	if len(diags) == 0 {
		delete(s.conventionDiags, key)
		return
	}
	s.conventionDiags[key] = diags
}

// snapshotDiagnostics returns a copy of file's composed diagnostics taken under
// diagMu: the semantic layer first, then the render layer, then the
// publishing-conventions layer. The copy is what callers marshal or return on
// the wire, so the marshal runs off the lock and never races a concurrent
// writer's whole-slice reassignment. It and validatedDiagnostics are the read
// entry points for what reaches the wire, and both compose through
// composedLocked, so no caller can publish one layer and silently drop another.
// Every layer empty returns nil.
//
// The layers are read at the one key canonicalFile fixes, so they are looked up
// in a single coordinate system. That matters here more than at any other site:
// the layers are written by different requests — the semantic and conventions
// layers by a validation, the render layer by an inspection — and each request
// names the file in whatever spelling its sender chose, so a key carrying a
// per-request spelling would compose one layer with nothing.
//
// # A fault is reported once
//
// A document's own validation and a build can both report one fault about one
// document: the single-entity check renders a Recipe the build renders too, the
// validation composes the graph the build composes, and a Release whose
// dependencies do not resolve fails both. Reported by both, the one fault reads as
// two entries, at two places, in two sets of words. So the composition omits a
// semantic-layer entry that restates a build refusal standing on the same document
// (restatesRefusal) — a refusal's finding on the build layer, or the refusal the
// latest build, preview or graph answer for a Release carried because a
// dependency does not resolve, which a client files itself. The build's report is
// the one kept: it is the better placed, and an answer cannot be withdrawn.
//
// It is an omission at composition and never a write: the semantic layer keeps
// what the validation found, so the moment no build reports the fault the
// document's own entry is composed again, and where no build has run nothing is
// omitted at all.
func (s *Server) snapshotDiagnostics(file string) []Diagnostic {
	key := s.canonicalFile(file)
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	return s.composedLocked(key)
}

// validatedDiagnostics is snapshotDiagnostics for a reader that must first know
// the answer standing for the file is a validation's answer for the text it
// holds: it reports whether the semantic layer holds an entry for file whose
// findings describe held — the text of the parse the reader holds, named by
// textChecked — and, when it does, the composed diagnostics. The comparison and
// the composition run in one hold of diagMu, so the verdict and the answer
// describe one state.
//
// The semantic entry, not the parse cache, is what says a validation reached an
// answer, and the text it carries is what says which buffer that answer was
// about. A validation seeds the parse cache as soon as the buffer parses, because
// hover, completion and the other readers of the buffer need it at once, so a
// parse-cache entry also stands for a validation still running or one cancelled
// partway. Every path by which a validation answers writes a semantic entry naming
// the text it checked, an empty entry included; a validation cancelled partway
// writes nothing on any layer, so whatever an earlier one wrote stands — and
// answers only while the buffer is still the text that earlier validation
// checked. Findings bound to no text (the lockfile drift check, a Release the
// cascade could not load) answer no read.
//
// The entry is the answer written LAST, which is not always the answer for the
// text the parse cache kept: two validations of different texts that overlap can
// leave one's text cached and the other's answer standing, and the read is then
// refused although the cached text was checked. That errs toward a client asking
// again, never toward an answer for a text nobody checked. A validation stores
// its conventions findings and its semantic answer under two holds, so the same
// overlap can also let a read pair the semantic answer for the text it holds with
// another text's conventions findings, until that validation stores its semantic
// answer and the read is refused instead. An empty entry and an
// absent one compose to the same nothing, which is why the entry is read here
// rather than recovered from the composition.
func (s *Server) validatedDiagnostics(file string, held checkedText) (diags []Diagnostic, validated bool) {
	key := s.canonicalFile(file)
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	entry, ok := s.diagnostics[key]
	if !ok || entry.checked == (checkedText{}) || entry.checked != held {
		return nil, false
	}
	return s.composedLocked(key), true
}

// composedLocked composes the layers standing on the file keyed key, as
// snapshotDiagnostics describes, into a fresh slice. diagMu must be held. It is
// the one composition, so a document compared on either side of a change made
// under the same hold is compared in exactly the terms a publication carries.
func (s *Server) composedLocked(key string) []Diagnostic {
	semantic := withoutRestatedFaults(s.diagnostics[key].diags, s.buildRefusalsOnLocked(key))
	render := s.buildDiags[key]
	conventions := s.conventionDiags[key]
	if len(semantic)+len(render)+len(conventions) == 0 {
		return nil
	}
	out := make([]Diagnostic, 0, len(semantic)+len(render)+len(conventions))
	out = append(out, semantic...)
	out = append(out, render...)
	out = append(out, conventions...)
	return out
}

// setBuildDiagnostics replaces the whole build-advisory layer with byFile and
// returns the sorted set of files whose entry the replacement touched — the union
// of the files that had an advisory on this layer and the files that now do.
// Whole-layer replacement is what a whole-closure build calls for: a per-file
// merge would strand an advisory on a file that stopped raising one, and the
// union is what makes a cleared advisory reach the caller as reliably as a new
// one does.
//
// 🔴 THE UNION IS THE SET OF FILES WORTH LOOKING AT, NOT THE SET WHOSE STATE
// CHANGED, and the two are the same set only while the advisories are in motion.
// Nothing here compares what the old entry held against what the new one holds:
// a layer that raises the same advisory twice names its file both times. Whether
// a file is actually reported to the client is decided at the publication, which
// compares the whole composed state against what that client was last told —
// see publishDiagnostics. Reading this function as though it performed that
// comparison is the mistake its result is shaped to invite.
//
// The layer carries every advisory a build raised, not the render's alone, which
// is what the source it publishes under names.
//
// Each incoming key is canonicalised, so this layer and the semantic one are
// keyed alike however an advisory was attributed. The returned file set is
// therefore in the canonical spelling too, which is what the caller publishes —
// the notification's file identifier and the store's key are then the same
// string, rather than two spellings of one document.
//
// refusals names, per file, which of byFile's entries are a refusal's findings,
// and replaces the record of them in the same step — see buildRefusals.
func (s *Server) setBuildDiagnostics(byFile, refusals map[string][]Diagnostic) []string {
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	touched := map[string]bool{}
	for f := range s.buildDiags {
		touched[f] = true
	}
	next := make(map[string][]Diagnostic, len(byFile))
	for f, d := range byFile {
		if len(d) == 0 {
			continue
		}
		key := s.canonicalFile(f)
		next[key] = stampSource(d, DiagnosticSourceBuild)
		touched[key] = true
	}
	s.buildDiags = next
	nextRefusals := make(map[string][]Diagnostic, len(refusals))
	for f, d := range refusals {
		if len(d) == 0 {
			continue
		}
		nextRefusals[s.canonicalFile(f)] = stampSource(d, DiagnosticSourceBuild)
	}
	s.buildRefusals = nextRefusals
	files := make([]string, 0, len(touched))
	for f := range touched {
		files = append(files, f)
	}
	sort.Strings(files)
	return files
}

// diagnosticsFiles returns the keys of every diagnostic layer, deduplicated and
// sorted, under diagMu. Used by the initialize startup-flush so the whole-map
// range does not race a concurrent writer. Every layer is walked so a file
// carrying only render advisories, or only conventions findings, is flushed like
// any other.
func (s *Server) diagnosticsFiles() []string {
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	seen := make(map[string]bool, len(s.diagnostics)+len(s.buildDiags)+len(s.conventionDiags))
	for f := range s.diagnostics {
		seen[f] = true
	}
	for f := range s.buildDiags {
		seen[f] = true
	}
	for f := range s.conventionDiags {
		seen[f] = true
	}
	files := make([]string, 0, len(seen))
	for f := range seen {
		files = append(files, f)
	}
	sort.Strings(files)
	return files
}

// publicationIsNews reports whether a frame carrying diags for key would tell the
// client something it has not already been told. It reads and records nothing;
// recordPublished is what moves the record, and it is called after the frame is
// written rather than before, so a write that failed leaves the state unrecorded
// and the next publication carries it again.
//
// The comparison is a deep one over the whole composed slice, which is what the
// frame carries. It is deliberately not a comparison of lengths, of messages, or
// of any summary: a summary agrees on the day it is written and then reports two
// genuinely different states as one, which suppresses a finding the author needs
// to see. A change anywhere in any entry — a position moved by an edit above it,
// a remedy reworded, a reference added — is news.
//
// An absent record is news whatever diags holds, including nothing. A client that
// has been told nothing about a file is not the same as one that has been told
// the file is clean, and the startup flush depends on the difference: it publishes
// the current state of every file a layer holds, and a file it never reported
// would otherwise be silently skipped.
func (s *Server) publicationIsNews(key string, diags []Diagnostic) bool {
	prev, seen := s.published[key]
	return !seen || !reflect.DeepEqual(prev, diags)
}

// recordPublished records diags as what this client has been told about key.
// Called with publishMu held, immediately after the frame carrying diags reached
// the wire.
//
// The map is built on demand because a workspace entry assembled as a struct
// literal — which is what the in-memory harness does — carries none, and a
// publication is the first thing that needs one.
func (s *Server) recordPublished(key string, diags []Diagnostic) {
	if s.published == nil {
		s.published = map[string][]Diagnostic{}
	}
	s.published[key] = diags
}

// forgetPublished drops everything recorded about what a client has been told,
// so the next publication for each file is news again.
//
// It is called at the handshake, and the reason is that the record describes a
// CLIENT's view rather than this workspace's state. A workspace entry outlives
// the connection that populated it — the registry keeps it so a reconnecting
// editor is answered from a warm catalog rather than a cold start — and the
// client that reconnects holds an empty problem list. Keeping the record across
// that boundary would let the startup flush conclude it had already reported
// every file and send nothing, leaving the editor showing no problems on a
// workspace full of them.
func (s *Server) forgetPublished() {
	s.publishMu.Lock()
	defer s.publishMu.Unlock()
	s.published = map[string][]Diagnostic{}
}

// Run resolves the workspace the process was launched over, constructs the
// process-level session, and enters the JSON-RPC dispatch loop. Returns when
// stdin reaches EOF, the drain-then-abort shutdown sequence completes (the first
// aggrega/shutdown drains accepted in-flight work; a second aborts it), or an
// unrecoverable I/O error occurs.
//
// ctx is the context the process was launched with, which ends when the process
// is first asked to stop. Its withdrawal reaches the dispatch loop as the first
// shutdown signal: the daemon stops accepting work, lets accepted work finish,
// and returns. It is passed to the loop rather than made the parent of the
// session context, because the session context's cancellation is the abort that
// cuts accepted work short and the two steps must stay distinct.
//
// # The launch resolution is not the workspace requests act on
//
// A request that acts on a workspace names one, and the state held for it is
// created when that root is first named. So this resolution anchors nothing: no
// handler reads it, and a request naming a workspace other than this one is
// answered from that workspace with no reference to this one.
//
// It has two jobs and no others. It sizes the worker pool, which is a property
// of the process — a pool cannot be resized per request. And it is the default
// declaration for pushes: a client that declares no workspace at the handshake
// is pushed the diagnostics of the workspace the process was pointed at, which
// is the workspace the operator declared by pointing it there.
//
// Launch anchoring:
//   - When cfg.WorkspaceRoot is non-empty, Run uses the explicit path and skips
//     discovery. The command validates the path before Run is reached, naming the
//     flag or the variable that supplied it; a path that is not an existing
//     folder by the time Run resolves it is refused by that resolution itself
//     (workspaceconfig.NamedRootDir), the one judgement every named root meets.
//   - When cfg.WorkspaceRoot is empty, Run walks upward from the daemon's cwd
//     looking for any of the five marker types per discoverWorkspaceRoot.
//
// Config loading uses the precedence cascade per resolveWorkspace — the flags
// the daemon was launched with > environment > workspace file > global file >
// built-in defaults, the global file being the one --config named at launch
// where it named one — and every workspace a request later names is resolved
// through that same call, so one workspace's settings are read the way the
// command line reads them rather than inherited from whichever tree the process
// happened to start in.
//
// On unrecoverable startup failure (root not discoverable, config malformed,
// an explicit --config or AGGREGA_CONFIG pointing at a missing file), Run
// returns an error before entering the dispatch loop. The cobra entry point
// surfaces that error to the process exit code; the IDE client interprets
// non-zero exit as a "language server failed to start" condition.
//
// A launch workspace whose configuration is held — a configuration file its
// cascade merges is a link leading out of it — is not such a failure. The process
// starts, says so on its error stream, and answers each request as it would
// answer one naming that workspace: the requests listing what it holds from its
// held view, every other one with the hold's refusal.
func Run(ctx context.Context, cfg RunConfig) error {
	// Single resolution path shared with the CLI and with every workspace a
	// request names: discover the root (or honor the explicit one),
	// cascade-merge the config tree, and lay the launch's command line on top.
	resolved, held, err := resolveWorkspace(cfg.WorkspaceRoot, cfg.Flags)
	if err != nil {
		return err
	}

	stderr := cfg.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	// A launch over a workspace whose configuration is held still starts, so the
	// requests that list what it holds can answer and name the held file; every
	// request its configuration decides is refused with the hold, request by
	// request. The pool is sized by the built-in default, the one property of the
	// process a held configuration leaves nothing else to size it by, and the hold
	// is said once on the error stream, which is where a person launching the
	// process reads.
	var launchRoot string
	var launchCfg workspaceconfig.Config
	if held != nil {
		launchRoot, launchCfg = held.Root(), workspaceconfig.Default()
		fmt.Fprintf(stderr, "warning: %v; only the requests listing what the workspace holds are answered, "+
			"and they name the file as not read\n", held.Refusal())
	} else {
		launchRoot, launchCfg = resolved.Root(), resolved.Config()
	}
	// The render pipeline's per-request Loaders draw on the process-wide shared
	// compilation cache (see wasm.NewCachingLoaderFromContext): a guest's
	// expensive compilation is paid once for the daemon's life and served warm on
	// every later request, and the single cache is safe for concurrent use across
	// the worker pool. It is a process-lifetime singleton the daemon neither
	// creates, injects, nor closes — it is reclaimed at process exit. It keys on
	// the guest bytes, so it is shared across workspaces for the same reason it is
	// shared across requests: it memoizes a pure function of those bytes.
	sess := &session{
		compilerVersion:     cfg.CompilerVersion,
		toolchain:           cfg.Toolchain,
		launchRoot:          launchRoot,
		launchCfg:           launchCfg,
		buildOnInspectFlag:  cfg.BuildOnInspect,
		flags:               cfg.Flags,
		installCLIPlugin:    cfg.InstallCLIPlugin,
		resolveImportPlugin: cfg.ResolveImportPlugin,
		docs:                docsbundle.DeclarationsOf(ctx),
		workspaces:          newWorkspaceRegistry(),
		in:                  bufio.NewReader(cfg.Stdin),
		out:                 cfg.Stdout,
		stderr:              stderr,
		display:             pipeline.NewOperationDisplay(stderr),
	}
	sess.setPositionEncoding(yamlpos.PositionEncodingUTF16)
	// The default push declaration. A client that declares a workspace at the
	// handshake replaces it; one that declares nothing keeps it, and is pushed
	// the diagnostics of the workspace this process was pointed at.
	sess.setPushRoot(launchRoot)
	// The launch workspace's entry is installed eagerly, and only so that the
	// default push declaration names a workspace that exists. It walks nothing:
	// the catalog lookup is lazy and the caches start empty, exactly as they do
	// for a workspace a request names later. A held workspace has no entry to
	// install: its view is built per request, so it is never kept.
	if resolved != nil {
		sess.workspaces.byRoot[filepath.Clean(launchRoot)] = sess.newWorkspace(resolved)
	}

	// No workspace-wide walk runs here. The daemon holds no Release of
	// its own, so there is nothing to resolve at construction: a request
	// that acts on a Release names one, and the query reporting which
	// Release a client should select by default performs the walk when it
	// is asked. That keeps the answer to aggrega/initialize independent of
	// tree size.
	drainTimeout := cfg.DrainTimeout
	if drainTimeout == 0 {
		drainTimeout = defaultDrainTimeout
	}
	return sess.dispatchLoop(ctx, drainTimeout)
}
