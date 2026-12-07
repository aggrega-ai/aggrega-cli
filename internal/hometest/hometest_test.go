// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package hometest

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// ambientToolchainCache is what the Go toolchain reports for its build cache
// before TestMain redirects anything: package-level initializers run before
// TestMain, so this is the pre-redirect answer. Empty when the toolchain cannot
// be asked.
var ambientToolchainCache = func() string {
	out, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}()

func TestMain(m *testing.M) { os.Exit(RunHermetic(m)) }

func TestRunHermeticRedirectsTheCacheHome(t *testing.T) {
	got := os.Getenv("XDG_CACHE_HOME")
	if got == "" || got == throwawayRoot || !within(got, throwawayRoot) {
		t.Fatalf("XDG_CACHE_HOME = %q, want a directory inside the throwaway root %q", got, throwawayRoot)
	}
	if info, err := os.Stat(got); err != nil || !info.IsDir() {
		t.Fatalf("XDG_CACHE_HOME %q is not an existing directory: %v", got, err)
	}
}

func TestRunHermeticKeepsTheToolchainCache(t *testing.T) {
	if ambientToolchainCache == "" {
		t.Skip("the toolchain could not be asked for its build cache")
	}
	if got := os.Getenv("GOCACHE"); got != ambientToolchainCache {
		t.Fatalf("GOCACHE = %q, want the pre-redirect resolution %q", got, ambientToolchainCache)
	}
}

func TestIsolateRedirectsTheCacheHome(t *testing.T) {
	Isolate(t)
	got := os.Getenv("XDG_CACHE_HOME")
	if !within(got, os.Getenv("HOME")) || got == os.Getenv("HOME") {
		t.Fatalf("XDG_CACHE_HOME = %q, want a directory inside the per-test home %q", got, os.Getenv("HOME"))
	}
}

func TestAssertRedirectedCoversTheCacheHome(t *testing.T) {
	AssertRedirected(t)
}

func TestWithinAgreesWithPathscope(t *testing.T) {
	for _, tc := range []struct {
		name      string
		path, dir string
		want      bool
	}{
		{"the directory itself", "/w/a", "/w/a", true},
		{"a descendant", "/w/a/b", "/w/a", true},
		{"a sibling whose name extends the directory's", "/w/ab", "/w/a", false},
		{"a trailing separator on the directory", "/w/a/b", "/w/a/", true},
		{"a relative path is never inside an absolute directory", "b", "/w/a", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := within(tc.path, tc.dir); got != tc.want {
				t.Errorf("within(%q, %q) = %v, want %v", tc.path, tc.dir, got, tc.want)
			}
		})
	}
}
