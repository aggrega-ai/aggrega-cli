// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// TestDispatchReleaseCandidatesByContentKind pins the behavior the IDE
// delegates to: the candidate set is every `kind: Release` document under the
// workspace root, determined by content — not by filename. A Release named
// without a conventional prefix (prod.yaml) IS included; a non-Release file
// named like one (release-notes.yaml) is NOT; a Release in a subdirectory is
// found (the walk is recursive). This is exactly what a basename glob got wrong
// in both directions.
func TestDispatchReleaseCandidatesByContentKind(t *testing.T) {
	root := t.TempDir()
	writeFile := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const release = "apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: x\n"
	// A Release with no conventional prefix — the glob missed it.
	writeFile("prod.yaml", release)
	// A Release in a subdirectory — the shallow glob missed it.
	writeFile("envs/staging.yaml", release)
	// Named like a Release but NOT one — the glob wrongly matched it.
	writeFile("release-notes.yaml", "title: notes\nbody: changelog\n")

	out := &bytes.Buffer{}
	srv := newTestServer(t, root, nil, out)
	req := framedRequest(1, "aggrega/releaseCandidates", map[string]any{})
	var reqBody jsonRPCRequest
	bodyStart := bytes.Index(req, []byte("\r\n\r\n")) + 4
	if err := json.Unmarshal(req[bodyStart:], &reqBody); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	driveHandle(t, srv, &reqBody, out)
	resp := decodeOneResponse(t, out)
	var result releaseCandidatesResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}

	got := append([]string(nil), result.Releases...)
	sort.Strings(got)
	want := []string{"envs/staging.yaml", "prod.yaml"}
	if len(got) != len(want) {
		t.Fatalf("releases: got %v; want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("releases[%d]: got %q; want %q (full: %v)", i, got[i], want[i], got)
		}
	}
}

// TestReleaseCandidatesAnswerWorkspaceRelativePaths holds aggrega/releaseCandidates
// to the form every request naming a Release takes: each listed Release, and each
// lockfile beside it, is a path relative to the workspace root spelled with forward
// slashes, so a client sends a listed Release back unchanged. Each one is then sent
// to aggrega/irGraph exactly as listed, and must pass that request's parameter check
// and reach the lockfile gate, which names the file the answer named.
//
// The answer is also the listing the assistant-facing Release listing gives for the
// same workspace, in the same order. The fixture lays a-b.yaml beside a directory a
// holding b.yaml, which the walk meets in one order and a sorted listing gives in
// the other, so an answer built from its own reading of the walk lists them apart.
func TestReleaseCandidatesAnswerWorkspaceRelativePaths(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, rel := range []string{"prod.yaml", "envs/eu/west.yml", "a/b.yaml", "a-b.yaml"} {
		writeRelease(t, root, rel, "release/"+strings.NewReplacer("/", "-", ".", "-").Replace(rel))
	}
	srv := newTestServer(t, root, nil, nil)

	var got releaseCandidatesResult
	decodeDaemonResult(t, callDaemonMethod(t, srv, "aggrega/releaseCandidates", map[string]any{}), &got)

	want := []string{"a-b.yaml", "a/b.yaml", "envs/eu/west.yml", "prod.yaml"}
	if !slices.Equal(got.Releases, want) {
		t.Errorf("releases = %q; want %q — each relative to the workspace root, with forward slashes", got.Releases, want)
	}
	if walked := WalkReleaseCandidates(root, srv.wsConfig).Releases; !slices.Equal(got.Releases, walked) {
		t.Errorf("releases = %q; the assistant-facing listing of the same workspace reads %q", got.Releases, walked)
	}
	if len(got.Lockfiles) != len(got.Releases) {
		t.Errorf("lockfiles = %q; want one entry per listed Release %q", got.Lockfiles, got.Releases)
	}
	for _, release := range got.Releases {
		lock, listed := got.Lockfiles[release]
		if !listed {
			t.Errorf("lockfiles names nothing under %q, the string releases lists it as", release)
			continue
		}
		if filepath.IsAbs(lock) || strings.Contains(lock, `\`) {
			t.Errorf("lockfiles[%q] = %q; want a path relative to the workspace root, with forward slashes", release, lock)
		}

		var in, out bytes.Buffer
		in.Write(framedRequest(1, "aggrega/irGraph", irGraphParams{Release: release}))
		resp, _ := runOneRequestPastPushes(t, srv, &in, &out)
		if resp.Error == nil || resp.Error.Code != errLockfileAbsent || resp.Error.Data == nil {
			t.Errorf("aggrega/irGraph with the listed %q: want the lockfile gate's refusal (%d), the stage after the "+
				"parameter check; got %+v", release, errLockfileAbsent, resp.Error)
			continue
		}
		if gate := resp.Error.Data.Lockfile; filepath.Join(root, lock) != gate {
			t.Errorf("lockfiles[%q] = %q; the graph request's gate requires %q", release, lock, gate)
		}
	}
}
