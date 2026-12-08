// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// TestABinaryWithoutAnEmbeddedGuestRunsNoCommand holds the root to refusing
// every invocation of a binary compiled without one of the guests it embeds,
// before any command runs: help and version included, and the language and
// assistant servers' entry commands with them. The refusal goes to the error
// stream as one plain message, with no stack trace, naming the absent guest
// under the directory it is generated into and the commands that build a binary
// carrying it.
//
// The tree here carries every guest, so the absence is stated through the seam
// the root reads. A control run with nothing absent proves the command writes
// to the captured output, so an empty capture under the refusal means the
// command never ran.
func TestABinaryWithoutAnEmbeddedGuestRunsNoCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	run := func(argv ...string) (code int, out, stderr string) {
		root := newRootCmd()
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(&buf)
		root.SetIn(strings.NewReader(""))
		root.SetArgs(argv)
		stderr = captureStderr(t, func() { code = executeRoot(context.Background(), root) })
		return code, buf.String(), stderr
	}

	if code, out, _ := run("version"); code != 0 || out == "" {
		t.Fatalf("control: with every guest present, version exited %d and wrote %q; the capture cannot tell a refused command from one that ran", code, out)
	}

	saved := embeddedGuestsMissing
	t.Cleanup(func() { embeddedGuestsMissing = saved })
	embeddedGuestsMissing = func() []string { return []string{"plugins/json.wasm.gz"} }

	for _, argv := range [][]string{{"version"}, {"--help"}, {"build", "--help"}, {"serve", "--help"}, {"mcp", "--help"}} {
		t.Run(strings.Join(argv, " "), func(t *testing.T) {
			code, out, stderr := run(argv...)
			if code != 1 {
				t.Errorf("exited %d; want 1", code)
			}
			if out != "" {
				first, _, _ := strings.Cut(out, "\n")
				t.Errorf("the command ran and wrote %d bytes, the first line %q", len(out), first)
			}
			for _, want := range []string{
				"internal/wasm/embedded/plugins/json.wasm.gz",
				"go generate ./internal/wasm/embedded/... && go build ./cmd/aggrega",
			} {
				if !strings.Contains(stderr, want) {
					t.Errorf("the refusal does not name %q:\n%s", want, stderr)
				}
			}
			if strings.Contains(stderr, "goroutine") || strings.Contains(stderr, "panic") {
				t.Errorf("the refusal carries a stack trace:\n%s", stderr)
			}
		})
	}
}
