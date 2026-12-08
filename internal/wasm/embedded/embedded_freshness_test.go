// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build !wasip1 && !light

package embedded

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// freshnessReport runs the freshness script at scriptPath with moduleRoot as its
// working directory. It returns the script's combined output and whether it
// exited zero; a script that cannot start at all is a test failure.
func freshnessReport(t *testing.T, scriptPath, moduleRoot string) (string, bool) {
	t.Helper()
	cmd := exec.Command("bash", scriptPath)
	cmd.Dir = moduleRoot
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), true
	}
	if _, isExit := err.(*exec.ExitError); !isExit {
		t.Fatalf("freshness script did not run: %v\n%s", err, out)
	}
	return string(out), false
}

// TestEmbeddedGuestsAreFresh fails when any core guest is missing or older than
// the sources it is built from, so a plain go test refuses a stale embedded
// guest the way the build gate does. It needs bash and the Go toolchain, and is
// skipped, naming the missing tool, when either is absent.
func TestEmbeddedGuestsAreFresh(t *testing.T) {
	for _, tool := range []string{"bash", "go", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH; the freshness script cannot run", tool)
		}
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "scripts", "check-embedded-guests.sh")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("freshness script missing: %v", err)
	}
	report, fresh := freshnessReport(t, script, root)
	if !fresh {
		t.Fatalf("an embedded guest is stale or missing; regenerate with `go generate ./internal/wasm/embedded/...`:\n%s", report)
	}
}

// TestFreshnessReportRefusesNonZeroExit pins the helper's contract with a stub
// script standing in for a stale tree: a non-zero exit is reported as not fresh
// with the script's own output.
func TestFreshnessReportRefusesNonZeroExit(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not on PATH")
	}
	dir := t.TempDir()
	stub := filepath.Join(dir, "stale.sh")
	if err := os.WriteFile(stub, []byte("echo 'STALE  demo — source newer than artifact'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	report, fresh := freshnessReport(t, stub, dir)
	if fresh {
		t.Fatalf("a script exiting 1 read as fresh: %q", report)
	}
	if want := "STALE  demo"; len(report) < len(want) || report[:len(want)] != want {
		t.Fatalf("report lost the script's output: %q", report)
	}
	ok := filepath.Join(dir, "ok.sh")
	if err := os.WriteFile(ok, []byte("echo all core guests fresh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, fresh := freshnessReport(t, ok, dir); !fresh {
		t.Fatal("a script exiting 0 read as stale")
	}
}
