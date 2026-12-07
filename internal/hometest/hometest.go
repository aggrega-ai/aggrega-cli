// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package hometest redirects the per-user homes a test binary would otherwise
// resolve, for the lifetime of that binary, so a suite never reads from or
// writes to the developer's own configuration or registry credentials.
//
// Two homes are resolved beneath every workspace tree, and a suite that leaves
// either of them ambient produces a verdict that depends on the machine it ran
// on rather than on the code under test.
//
// The configuration home. The workspaceconfig package resolves a global
// configuration layer beneath every workspace tree: it reads $AGGREGA_CONFIG
// when that is set, otherwise the platform's default location —
// %APPDATA%\aggrega\config.yaml on Windows, and elsewhere
// $XDG_CONFIG_HOME/aggrega/config.yaml, falling back to
// $HOME/.config/aggrega/config.yaml. That layer loads unconditionally, so a test
// that resolves a workspace would otherwise merge the developer's global
// configuration beneath its temporary fixtures. Pointing both $XDG_CONFIG_HOME
// and $APPDATA at one empty throwaway directory and clearing $AGGREGA_CONFIG
// makes the default global file absent on every platform (so reads stay clean)
// and confines any default-scoped write to the throwaway (so writes stay
// contained). The two variables name the same directory because the file sits at
// the same place beneath either — aggrega/config.yaml — so ConfigHome answers
// for whichever one the platform reads.
//
// The credential home. Every remote registry target authenticates through the
// container-registry credential file: $DOCKER_CONFIG/config.json when
// $DOCKER_CONFIG is set, otherwise $HOME/.docker/config.json. Left ambient, a
// suite reads whatever the developer is logged in to — and follows whatever
// credential helper that file names, executing a binary the suite never chose.
// Pointing $DOCKER_CONFIG at an empty throwaway directory makes the store empty
// and helper-free.
//
// The netrc file. A source fetched over HTTP — a classic Helm chart repository,
// a compose fragment, a Git repository over HTTPS — sends the credential the
// netrc file holds for its host: $NETRC when that is set, otherwise $HOME/.netrc.
// Left ambient, a suite sends the developer's own credentials to its test
// servers, and a netrc file of theirs that does not parse fails it. Pointing
// $NETRC at a path inside the throwaway where no file exists leaves the suite
// with no credentials.
//
// The cache home. The per-user cache root is $XDG_CACHE_HOME when that is set,
// otherwise $HOME/.cache, and a suite that exercises the cache would write its
// test sibling directory beside the developer's real caches. Pointing
// $XDG_CACHE_HOME at a subdirectory of the throwaway confines those writes. The
// Go toolchain resolves its build cache from $GOCACHE, else
// $XDG_CACHE_HOME/go-build, else $HOME/.cache/go-build, so a bare redirect would
// turn a warm toolchain cache cold for every subprocess build the suite starts.
// RunHermetic therefore pins $GOCACHE to the location it resolves to before the
// redirect, when the variable is unset, and only then moves $XDG_CACHE_HOME.
//
// $HOME itself is deliberately left untouched in RunHermetic, and that is a
// decision rather than an omission. Each home above is reached through its own
// variable, which wins over the $HOME fallback in the resolution rule this
// mirrors, so redirecting the variables covers every read the redirect exists
// to cover. $HOME is also where the Go module cache lives (beneath $HOME/go),
// and a suite that builds a binary in a subprocess inherits the redirected
// value — so moving $HOME would silently turn a warm toolchain cache cold on
// every run, buying no isolation for a large and recurring cost.
package hometest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/pathscope"
)

const (
	// envConfigHome is the variable carrying the redirected configuration home.
	envConfigHome = "XDG_CONFIG_HOME"

	// envWindowsConfigHome is the variable the configuration home is read from
	// on Windows. The redirect points it at the same directory as envConfigHome.
	envWindowsConfigHome = "APPDATA"

	// envConfigOverride is the variable that, when set, overrides the
	// configuration home outright with a single file path. The redirect clears
	// it so the redirected home is the only global layer in play.
	envConfigOverride = "AGGREGA_CONFIG"

	// envCredentialHome is the variable carrying the redirected
	// container-registry credential home.
	envCredentialHome = "DOCKER_CONFIG"

	// envNetrc is the variable naming the netrc file source fetches read their
	// credentials from. The redirect points it at a file that does not exist.
	envNetrc = "NETRC"

	// envCacheHome is the variable carrying the redirected per-user cache root.
	envCacheHome = "XDG_CACHE_HOME"

	// envToolchainCache is the variable that fixes the Go build cache location.
	// RunHermetic pins it before moving envCacheHome so the redirect leaves the
	// toolchain's cache where it was.
	envToolchainCache = "GOCACHE"
)

// throwawayRoot is the directory RunHermetic created to hold this binary's
// redirected homes. It is recorded so the assertion below can check containment
// against the redirect's own answer rather than re-deriving where a throwaway
// ought to live — a second derivation could agree with this one today and
// disagree after either side moves. Empty when the redirect has not run.
var throwawayRoot string

// RunHermetic isolates the per-user homes for a whole test binary and runs its
// suite. It creates one throwaway directory, points the configuration home and
// the credential home and the cache home at separate subdirectories of it
// (first pinning the Go build cache, so the cache redirect does not cool it),
// clears the configuration-override variable, runs m.Run, removes the throwaway, and
// returns the suite's exit code so a caller can propagate it. Drive it from
// TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(hometest.RunHermetic(m)) }
//
// The redirect governs the ambient default only. A test that injects its own
// environment lookup, or that sets one of these variables for its own duration,
// is unaffected.
//
// It cannot cover a read that happens before it runs. Package-level variable
// initializers execute before TestMain, so a package variable whose initializer
// resolves a workspace or a credential store reads the developer's real
// environment no matter what this does — such an initializer has to become lazy
// instead.
func RunHermetic(m *testing.M) int {
	dir, err := os.MkdirTemp("", "aggrega-home-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hometest: create throwaway home: %v\n", err)
		return 1
	}
	defer os.RemoveAll(dir)
	throwawayRoot = dir

	if err := pinToolchainCache(); err != nil {
		fmt.Fprintf(os.Stderr, "hometest: pin %s: %v\n", envToolchainCache, err)
		return 1
	}

	for _, redirect := range []struct {
		name string
		path string
	}{
		{envConfigHome, filepath.Join(dir, "config")},
		{envWindowsConfigHome, filepath.Join(dir, "config")},
		{envCredentialHome, filepath.Join(dir, "credentials")},
		{envCacheHome, filepath.Join(dir, "cache")},
	} {
		if err := os.MkdirAll(redirect.path, 0o700); err != nil {
			fmt.Fprintf(os.Stderr, "hometest: create %s: %v\n", redirect.name, err)
			return 1
		}
		if err := os.Setenv(redirect.name, redirect.path); err != nil {
			fmt.Fprintf(os.Stderr, "hometest: redirect %s: %v\n", redirect.name, err)
			return 1
		}
	}
	if err := os.Unsetenv(envConfigOverride); err != nil {
		fmt.Fprintf(os.Stderr, "hometest: clear %s: %v\n", envConfigOverride, err)
		return 1
	}
	if err := os.Setenv(envNetrc, filepath.Join(dir, "credentials", "netrc")); err != nil {
		fmt.Fprintf(os.Stderr, "hometest: redirect %s: %v\n", envNetrc, err)
		return 1
	}

	return m.Run()
}

// pinToolchainCache fixes $GOCACHE to the Go build cache location the toolchain
// reports now, when the variable is unset, so a later move of the cache root
// leaves the build cache in place. The location is the toolchain's own answer
// (go env GOCACHE) rather than a restatement of its rule here. When the
// toolchain cannot be asked, nothing is pinned: a suite that builds in a
// subprocess then needs the toolchain and finds it as it would anyway.
func pinToolchainCache() error {
	if os.Getenv(envToolchainCache) != "" {
		return nil
	}
	out, err := exec.Command("go", "env", envToolchainCache).Output()
	if err != nil {
		return nil
	}
	if cache := strings.TrimSpace(string(out)); filepath.IsAbs(cache) {
		return os.Setenv(envToolchainCache, cache)
	}
	return nil
}

// Isolate points the same homes at fresh directories for the duration of one
// test, and restores the surrounding values when it ends. It is the per-test
// form of the redirect above, for a case that constructs a whole command tree or
// writes configuration and wants its own scratch rather than the one the binary
// shares.
//
// It additionally points $HOME at the scratch directory, which RunHermetic
// deliberately does not do. The difference is scope: RunHermetic governs a whole
// binary including any subprocess it spawns, where moving $HOME would relocate
// the Go toolchain's caches; Isolate governs one in-process case, where nothing
// is spawned and covering the $HOME fallback costs nothing.
func Isolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(envConfigHome, filepath.Join(home, "config"))
	t.Setenv(envWindowsConfigHome, filepath.Join(home, "config"))
	t.Setenv(envCredentialHome, filepath.Join(home, "credentials"))
	t.Setenv(envConfigOverride, "")
	t.Setenv(envNetrc, filepath.Join(home, "credentials", "netrc"))
	t.Setenv(envCacheHome, filepath.Join(home, "cache"))
}

// ConfigHome returns the redirected configuration home, so a test can plant a
// value where the production resolver will look for it. It is the accessor
// rather than a second spelling of the variable name, so a test that plants a
// fixture and the redirect that decides where fixtures live cannot disagree.
// Empty when the redirect has not run.
func ConfigHome() string { return os.Getenv(envConfigHome) }

// CredentialHome returns the redirected container-registry credential home, for
// the same reason and with the same guarantee as ConfigHome. Empty when the
// redirect has not run.
func CredentialHome() string { return os.Getenv(envCredentialHome) }

// AssertRedirected is the regression floor for the binary-wide redirect: it
// asserts that this test binary is running under it. Each redirected home must
// sit inside the throwaway the redirect created, and must not be the developer's
// own home or a directory inside it; the configuration-override variable must be
// empty. The second check is not implied by the first — it is what fails loudly
// if the throwaway is ever rooted somewhere it should not be.
//
// It is an environment-level check, so it proves the redirect ran — not that
// the code under test reads the redirected location. A suite that needs the
// stronger claim plants a distinguishable value in the redirected home and
// asserts a production read returns it; a redirect that is wired but ineffective
// passes this and fails that.
func AssertRedirected(t *testing.T) {
	t.Helper()

	if throwawayRoot == "" {
		t.Fatal("no throwaway home was created; the redirect did not run — drive it from TestMain")
	}
	realHome, homeErr := os.UserHomeDir()

	for _, redirect := range []struct {
		name string
		path string
	}{
		{envConfigHome, ConfigHome()},
		{envWindowsConfigHome, os.Getenv(envWindowsConfigHome)},
		{envCredentialHome, CredentialHome()},
		{envNetrc, os.Getenv(envNetrc)},
		{envCacheHome, os.Getenv(envCacheHome)},
	} {
		if redirect.path == "" {
			t.Errorf("$%s is empty; the redirect did not run", redirect.name)
			continue
		}
		if !within(redirect.path, throwawayRoot) {
			t.Errorf("$%s = %q is not inside the throwaway home %q; the redirect is not isolating", redirect.name, redirect.path, throwawayRoot)
		}
		if homeErr == nil && realHome != "" && within(redirect.path, realHome) {
			t.Errorf("$%s = %q points inside the developer's own home %q; the redirect is not isolating", redirect.name, redirect.path, realHome)
		}
	}

	if v := os.Getenv(envConfigOverride); v != "" {
		t.Errorf("$%s = %q; the redirect must clear it", envConfigOverride, v)
	}
}

// within reports whether path is dir itself or sits beneath it. The descendant
// test is pathscope's, so a sibling whose name merely starts with dir's, or a dir
// with a trailing separator, is judged as the production code judges it; the
// equal-path case stays here because pathscope.Relative refuses the root itself.
// A relative path is never inside an absolute dir.
func within(path, dir string) bool {
	if path == dir {
		return true
	}
	if !filepath.IsAbs(path) {
		return false
	}
	_, ok := pathscope.Relative(dir, path)
	return ok
}
