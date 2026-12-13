// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/aggrega-ai/aggrega-cli/internal/cliargs"
	"github.com/aggrega-ai/aggrega-cli/internal/publishops"
)

// signFlags carries the `sign` command's flag state. It is constructed per
// command so two invocations in one process cannot observe each other's flag
// values. It is distinct from signConfig, which is the input contract signRun
// reads.
type signFlags struct {
	keyPath   string
	fulcio    string
	rekor     string
	timestamp string
	idToken   string
	jobs      int
}

// signConfig is the signing operation's input contract, which lives with the
// operation rather than with this command.
type signConfig = publishops.SignConfig

// signingURLFallback describes where a keyless endpoint comes from when its
// flag is omitted: the workspace signing configuration, the registry's block
// first and then the top-level block, and the public-good instance when neither
// sets it. push, sign and deprecate share it so the three help texts cannot
// drift apart.
func signingURLFallback(service string) string {
	return "When omitted, the workspace signing configuration supplies it, from the block of the registry " +
		"the reference names and then the top-level signing block; the public-good " + service +
		" instance is used when neither sets it."
}

func newSignCmd() *cobra.Command {
	opts := &signFlags{}
	c := &cobra.Command{
		Use:   "sign <reference>...",
		Short: "Sign one or more already-published artifacts and attach their signatures",
		Long: "Sign amends already-published artifacts by attaching a signature to each as an OCI referrer. " +
			"It does not re-push, re-tag, or otherwise mutate the published bytes — the artifacts are immutable; " +
			"each signature is a sibling manifest pointing back at its artifact. With --key signatures are produced " +
			"offline from a held ECDSA P-256 key; without --key the keyless flow is used, which requires a live " +
			"identity provider, Fulcio, and Rekor. Multiple references are signed in one invocation: the keyless " +
			"identity is acquired once and reused across every artifact, and a fresh short-lived certificate is " +
			"issued per artifact. Every reference in one invocation is signed with one credential: where the " +
			"configuration names a held key (signing.key_path) for one reference's registry and none for another's, " +
			"or two different keys, nothing is signed and the command says to run one invocation per credential; " +
			"--key applies its key to every reference. A reference that already carries a signature its registry's trust policy verifies " +
			"is reported as already signed, naming who signed it and when, and nothing is attached to it; a registry " +
			"whose policy pins no public key or trusted identity gives nothing to judge a signature against, so a " +
			"reference there is signed. Every other signable reference is signed; failures are collected and reported " +
			"at the end, and the command exits non-zero if any reference failed — including one whose existing " +
			"signatures could not be read, which is not signed. With --jobs N up to N references are signed at once; " +
			"each is still signed exactly as it would be alone — when keyless, with its own certificate and its own " +
			"transparency-log entry — and the output lists the references in the order they were given. The default, " +
			"1, signs one reference after another, because keyless signing reaches the public certificate authority " +
			"and transparency log by default, and those limit how many requests they accept.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.jobs < 1 {
				return fmt.Errorf("aggrega sign: --jobs must be at least 1, got %d", opts.jobs)
			}
			rw, err := workspaceFromContext(cmd.Context())
			if err != nil {
				return err
			}
			return signRun(cmd.Context(), signConfig{
				References:   args,
				KeyPath:      opts.keyPath,
				FulcioURL:    opts.fulcio,
				RekorURL:     opts.rekor,
				TimestampURL: opts.timestamp,
				IDToken:      opts.idToken,
				Workspace:    rw,
				Jobs:         opts.jobs,
			})
		},
	}
	c.Flags().StringVar(&opts.keyPath, "key", "", "Path to a held ECDSA P-256 private key PEM for offline keyed signing. When omitted, keyless signing is used.")
	c.Flags().StringVar(&opts.fulcio, "fulcio-url", "", "Fulcio certificate-authority URL for keyless signing. "+signingURLFallback("Fulcio"))
	c.Flags().StringVar(&opts.rekor, "rekor-url", "", "Rekor transparency-log URL for keyless signing. "+signingURLFallback("Rekor"))
	c.Flags().StringVar(&opts.timestamp, "timestamp-url", "", "Optional RFC3161 timestamp-authority URL for keyless signing.")
	c.Flags().StringVar(&opts.idToken, "identity-token", "", "OIDC identity token for keyless signing. Optional at an interactive terminal (a browser flow acquires one) and on GitHub Actions (the workflow OIDC token is minted automatically); required for other non-interactive/CI use, where it may instead be exported as AGGREGA_IDENTITY_TOKEN or SIGSTORE_ID_TOKEN.")
	c.Flags().IntVar(&opts.jobs, "jobs", 1, "Number of references signed at once. Each is still signed exactly as it would be alone, and the output keeps the order the references were given. At least 1.")
	cliargs.Declare(c, cliargs.Positional{Forms: []cliargs.Form{{Args: []cliargs.Arg{{Name: "reference", Repeated: true}}}}}, nil)
	return c
}

// signRun is the command line's adapter onto the signing operation. It fills the
// seams whose production value belongs to a terminal — the interactive identity
// rung and the terminal check — and names the command in any failure.
//
// The facts the operation reports are discarded here because the operation has
// already written them: each reference is reported once it is signed, or found
// already signed, with the digest its signature commits to, in the order the
// references were given, and the batch records that same pair for that same
// reference. There is a line for every reference the batch signed and a reference
// for every line, so the result holds nothing this surface has not already shown —
// including on a batch that failed partway, where the successes were reported as
// the batch ran and the failures are named in the error rather than in the result.
func signRun(ctx context.Context, cfg signConfig) error {
	cfg.TokenGetter = signInGetter(ctx, cfg.TokenGetter)
	cfg.IsTTY = ttyOrDefault(cfg.IsTTY)
	cfg.EnvLookup = envLookupOrGetenv(cfg.EnvLookup)
	cfg.IdentitySupply = commandLineIdentitySupply
	// projection-omits SignResult: every reference the batch signs is written to this surface's own status output once it is signed, carrying the same digest the result records for it, so the result holds nothing the terminal has not already been shown
	if _, err := publishops.Sign(ctx, cfg); err != nil {
		return fmt.Errorf("aggrega sign: %w", err)
	}
	return nil
}
