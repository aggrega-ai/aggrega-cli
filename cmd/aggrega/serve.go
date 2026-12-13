// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"github.com/aggrega-ai/aggrega-cli/internal/cliargs"
	"github.com/aggrega-ai/aggrega-cli/internal/serve"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"

	"github.com/spf13/cobra"
)

func newServeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "serve",
		Short: "Run as a long-running compiler-as-service over JSON-RPC 2.0 on stdin/stdout",
		Long: `Run the Aggrega compiler as a long-running service. The daemon
reads JSON-RPC 2.0 messages from stdin and writes responses to stdout
under the aggrega/ method namespace. State (parsed YAML, diagnostics,
resolved catalog) holds across requests so IDE clients can issue many
cheap operations without re-paying per-invocation startup cost.

The daemon resolves its workspace root through the same path every
aggrega command uses: --workspace-root when set (used as-is, validated
to exist as a directory), otherwise discovery walking upward from the
current working directory. A directory anchors the workspace when it
holds a .aggrega-config.yaml carrying a workspace: block, or — as a
fallback — any of .aggrega/, aggregate*.yaml, release*.yaml,
manifest*.yaml.

Configuration is the cascade composition of the .aggrega-config.yaml
files from the workspace root down to the working directory (nearer
overrides farther), beneath which the global config file — the one
--config names, else the one the AGGREGA_CONFIG environment variable
names, else the default location when a file is there — and the
built-in defaults apply.

The daemon honors the aggrega/shutdown JSON-RPC notification for a
cooperative cross-platform exit: the daemon completes the in-flight
handler if any, refuses new requests with code 1005, and exits
cleanly within a 2-second drain budget.

Asking the process itself to stop — an interrupt from the terminal, or
a termination request from a supervisor or container runtime — takes
the same path on the same terms: the first request drains the daemon
and it exits cleanly, and a second ends the process at once.`,
		RunE: runServe,
	}
	c.Flags().Bool("build-on-inspect", false,
		"Run the artifact-rendering stage while inspecting an IR graph, so the advisories aggrega "+
			"build raises while rendering also appear as editor problems. It adds none of the "+
			"checks a build halts on. Nothing is written to disk: no rendered artifacts, no "+
			"output directory, no lockfile. Off by default, matching aggrega inspect, which "+
			"raises no such advisory either. When set, overrides the serve.build_on_inspect "+
			"config key.")
	cliargs.Declare(c, cliargs.Positional{Forms: []cliargs.Form{{}}}, nil)
	return c
}

func runServe(cmd *cobra.Command, args []string) error {
	flagRoot, _ := cmd.Flags().GetString(workspaceRootFlagName)
	root, err := validateWorkspaceRootFlag(workspaceRootFromFlagOrEnv(cmd, flagRoot, nil))
	if err != nil {
		return err
	}
	// Pass the flag only when the operator set it, so an unset flag falls
	// through to the config-file key rather than forcing false over it.
	var buildOnInspect *bool
	if cmd.Flags().Changed("build-on-inspect") {
		v, _ := cmd.Flags().GetBool("build-on-inspect")
		buildOnInspect = &v
	}
	// cmd.Context() is the run's context, which ends when the process is first
	// asked to stop. The daemon reads it as the first shutdown signal, so a
	// termination request from a supervisor drains it and ends it on the same
	// terms the cooperative notification does.
	return serve.Run(cmd.Context(), serve.RunConfig{
		Stdin:           cmd.InOrStdin(),
		Stdout:          cmd.OutOrStdout(),
		Stderr:          cmd.ErrOrStderr(),
		WorkspaceRoot:   root,
		CompilerVersion: provenanceCompilerVersion(),
		Toolchain:       toolchainStamp(),
		BuildOnInspect:  buildOnInspect,
		// What this invocation's command line says about configuration — the
		// global file --config names, and the settings such as --offline — handed
		// over so every workspace the daemon resolves reads it: it is in force for
		// every request exactly as it is for any other command.
		Flags: flagOverlayFromContext(cmd.Context()),
		// Supplied for the same reason the compiler version and the toolchain stamp
		// are: the value belongs to this package and the daemon lives below it. The
		// install's collision guard reads the freshly built command tree, which is
		// what authoritatively decides the built-in command names, so handing the
		// daemon this one implementation is what keeps both surfaces installing
		// under the same guard instead of one of them under a copy of it.
		InstallCLIPlugin: installCLIPlugin,
		// Supplied on the same ground: the plugin cascade this binds is assembled
		// in this package and shared with the install path, the plugin listing and
		// the runtime plugin runner, so an importer URI the daemon resolves is
		// resolved by the identical cascade the command line resolves it by.
		ResolveImportPlugin: importPluginBytes,
	})
}

// validateWorkspaceRootFlag enforces the contract on the workspace root a
// server's launch names, by --workspace-root or by AGGREGA_WORKSPACE_ROOT,
// before the server starts serving. Empty string is treated as unset (the server
// falls through to discovery), save that `aggrega mcp` refuses the desktop
// bundle's launch naming no root (emptyDesktopWorkspaceFolder), which is that
// command's to decide rather than this function's. A non-empty value resolves to
// an absolute path, must exist on disk, and must be a directory.
//
// The judgement is the shared resolution's own (workspaceconfig.NamedRootDir),
// the one every resolution handed a named root asks, so a launch and every
// command refuse the same roots. What is this function's is the moment: a server
// resolves a workspace per call, so the launch asks before the first one rather
// than leaving the first call to find out. What a launch does with a refusal is
// its caller's: `aggrega serve` and a listener exit with it, while `aggrega mcp`
// over standard input and output serves it (runMCP).
//
// A refusal names source — the flag, or the variable with the desktop setting
// that sets it, whichever supplied the value, as workspaceRootFromFlagOrEnv
// reports it — and quotes raw exactly as it was given
// (workspaceconfig.NamedRootError), so a launch composed by a client rather than
// typed still says what it was handed.
func validateWorkspaceRootFlag(raw, source string) (string, error) {
	if raw == "" {
		return "", nil
	}
	abs, err := workspaceconfig.NamedRootDir(raw)
	if err != nil {
		return "", workspaceconfig.NameRootSource(err, source)
	}
	return abs, nil
}
