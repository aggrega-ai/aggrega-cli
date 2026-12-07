// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

// What this file can and cannot reach, said once so no assertion below has to be
// read as stronger than it is.
//
// The build preview renders under the posture of a surface that emits an
// artifact, so every gate is on and a drifted lockfile halts it. Most fixtures
// here write a minimal lockfile that does not match their own closure and rely
// on the graph inspection tolerating the divergence. A lockfile derived here
// from the closure the preview just computed would agree with the
// implementation by construction and could no longer witness anything.
//
// The dependency resolution that produces a matching one is reachable from this
// package, but not from this request: the preview refuses to perform it, which
// is asserted in build_auto_pull_test.go alongside the build that does. One test
// here sends that resolution as a request of its own first, as an editor does,
// so the preview and the build it is compared with render against a lockfile
// neither of them wrote: that is how the directory the preview names is held to
// the directory the build writes.
//
// So the other assertions here are about the REFUSING path and the pure
// conversions, and the discriminating one is that this method refuses precisely
// where the graph inspection draws. The rendering half is covered where it
// belongs: the shared computation's own tests run it in this exact posture over
// a fixture workspace, produce artifacts and assert that not one byte of the
// workspace moved.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/artifactout"
	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
)

// buildPreviewResponse is the decoded shape a buildPreview request answers with:
// the result on success, the envelope on a refusal. Both are read from one decode
// so a test can assert on whichever arrived without guessing first.
type buildPreviewResponse struct {
	Result *buildPreviewResult `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// driveBuildPreview runs ONE aggrega/buildPreview request to completion at
// pool=1 over the workspace at ws against the supplied server, and returns the
// decoded response together with everything the handler put on the wire — the
// diagnostic notifications included, which is where its positioned findings
// travel.
func driveBuildPreviewOn(t *testing.T, srv *Server, releaseRel string) (buildPreviewResponse, string) {
	t.Helper()
	var in, out bytes.Buffer
	in.Write(framedRequest(1, "aggrega/buildPreview", buildPreviewParams{Release: releaseRel}))
	srv.in = bufio.NewReader(&in)
	srv.out = &out
	body, err := readMessage(srv.in)
	if err != nil {
		t.Fatalf("readMessage: %v", err)
	}
	var req jsonRPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	driveHandle(t, srv, &req, &out)

	pushed := out.String()
	r := bufio.NewReader(strings.NewReader(pushed))
	for {
		frame, rerr := readMessage(r)
		if rerr != nil {
			t.Fatalf("no buildPreview response was written; the wire carried:\n%s", pushed)
		}
		var probe struct {
			ID *int `json:"id"`
		}
		if json.Unmarshal(frame, &probe) != nil || probe.ID == nil {
			// A server-push notification, not the answer to this request.
			continue
		}
		var resp buildPreviewResponse
		if uerr := json.Unmarshal(frame, &resp); uerr != nil {
			t.Fatalf("decode response: %v (body %s)", uerr, frame)
		}
		return resp, pushed
	}
}

// driveBuildPreview is driveBuildPreviewOn over a server built for ws.
func driveBuildPreview(t *testing.T, ws, releaseRel string) (buildPreviewResponse, string) {
	t.Helper()
	var in, out bytes.Buffer
	return driveBuildPreviewOn(t, newPinIsolationServer(t, ws, &in, &out, 1), releaseRel)
}

// TestBuildPreviewRefusesWhereTheGraphInspectionDraws is the discriminating
// assertion for this method's whole reason to exist, and it needs no clock and no
// fixture the package does not already have: one workspace, two requests, two
// different answers.
//
// The graph inspection draws over a workspace whose lockfile no longer matches
// its closure, because a reader left with no graph is worse off than one left
// with a graph and a diagnostic. A build over that same workspace halts, and the
// preview exists to report what a build would do — so it halts too, naming the
// command that refreshes the lockfile. A handler that had reached for the
// inspection posture would have answered with a file list here, which is what
// makes the pair evidence rather than a restatement of the code.
func TestBuildPreviewRefusesWhereTheGraphInspectionDraws(t *testing.T) {
	ws, releaseRel := renderDialWorkspace(t)

	if graph := irGraphWithDial(t, ws, releaseRel, true); len(graph) == 0 {
		t.Fatal("precondition: the graph inspection produced nothing over this workspace, " +
			"so the two answers cannot be compared")
	}

	resp, pushed := driveBuildPreview(t, ws, releaseRel)
	if resp.Error == nil {
		t.Fatalf("the preview answered a workspace a build would refuse; it renders under the "+
			"posture of a surface that emits an artifact, so a divergence halts\nwire:\n%s", pushed)
	}
	if !strings.Contains(resp.Error.Message, "lockfile") {
		t.Errorf("the refusal does not name what diverged: %s", resp.Error.Message)
	}
	if !strings.Contains(resp.Error.Message, "aggrega pull") {
		t.Errorf("the refusal does not name the command that resolves it: %s", resp.Error.Message)
	}
}

// TestBuildPreviewReplacesTheBuildDiagnosticLayer proves this handler reaches the
// publication rather than only being able to.
//
// A stale entry is seeded on the build layer first; the run then replaces that
// layer with what it raised, so the stale entry disappears and the client is told
// about the file it disappeared from. Without the publication on the handler's
// path the entry would survive, and every other assertion in this file would pass
// unchanged — which is why the check is on the clearing rather than on an
// advisory the fixture cannot raise.
func TestBuildPreviewReplacesTheBuildDiagnosticLayer(t *testing.T) {
	ws, releaseRel := renderDialWorkspace(t)
	var in, out bytes.Buffer
	srv := newPinIsolationServer(t, ws, &in, &out, 1)

	stale := filepath.Join(ws, "app-agg.yaml")
	srv.setBuildDiagnostics(map[string][]Diagnostic{
		stale: {{Line: 1, Column: 1, Severity: editorSeverityWarning, Message: "an advisory from an earlier render"}},
	}, nil)
	if got := srv.snapshotDiagnostics(stale); len(got) != 1 {
		t.Fatalf("precondition: the seeded advisory is not on the layer; got %d", len(got))
	}

	_, pushed := driveBuildPreviewOn(t, srv, releaseRel)

	if got := srv.snapshotDiagnostics(stale); len(got) != 0 {
		t.Errorf("the earlier render's advisory survived this run; the layer is replaced whole, "+
			"so a finding that stopped firing must disappear. Still present: %v", got)
	}
	if !strings.Contains(pushed, "aggrega/publishDiagnostics") {
		t.Errorf("the run pushed no diagnostic notification, so a client is never told the "+
			"advisory was cleared\nwire:\n%s", pushed)
	}
}

// TestBuildPreviewWritesNothingOnTheRefusingPath brackets a real run with a tree
// comparison. It covers the path this package can drive; the rendering path's
// write-freedom is a property of the shared computation and is asserted there,
// over a fixture whose render produces artifacts.
func TestBuildPreviewWritesNothingOnTheRefusingPath(t *testing.T) {
	ws, releaseRel := renderDialWorkspace(t)

	before := treeSnapshot(t, ws)
	// An empty snapshot would make every comparison below vacuous, so the
	// instrument is checked before its reading is trusted.
	if len(before) == 0 {
		t.Fatal("precondition: the workspace snapshot is empty, so a write could not be observed")
	}
	if resp, _ := driveBuildPreview(t, ws, releaseRel); resp.Error == nil && resp.Result == nil {
		t.Fatal("precondition: the preview answered with neither a result nor an envelope, " +
			"so it proves nothing about writes")
	}
	after := treeSnapshot(t, ws)

	for path, sum := range after {
		prev, ok := before[path]
		switch {
		case !ok:
			t.Errorf("the preview created %s; it renders a build's artifacts and persists none of them", path)
		case prev != sum:
			t.Errorf("the preview rewrote %s (%s -> %s)", path, prev, sum)
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			t.Errorf("the preview removed %s", path)
		}
	}
}

// TestBuildPreviewRefusesAWorkspaceWithNoLockfile asserts the gate fires on this
// method's own path rather than only on the graph inspection's. A build renders
// against pinned dependencies and this method fills none — it refuses the
// dependency fill outright — so the absence is named together with the command
// that generates one.
func TestBuildPreviewRefusesAWorkspaceWithNoLockfile(t *testing.T) {
	ws, releaseRel := renderDialWorkspace(t)
	if err := os.Remove(lockfile.PathFor(filepath.Join(ws, releaseRel))); err != nil {
		t.Fatalf("remove lockfile: %v", err)
	}

	resp, pushed := driveBuildPreview(t, ws, releaseRel)
	if resp.Error == nil {
		t.Fatalf("the preview answered a workspace with no lockfile instead of refusing\nwire:\n%s", pushed)
	}
	if resp.Error.Code != errLockfileAbsent {
		t.Errorf("the refusal carries code %d, not the lockfile-absent code %d: %s",
			resp.Error.Code, errLockfileAbsent, resp.Error.Message)
	}
	if !strings.Contains(resp.Error.Message, "aggrega pull") {
		t.Errorf("the refusal does not name the command that generates a lockfile: %s", resp.Error.Message)
	}
}

// TestBuildPreviewRefusesAnUnreadableLockfileWhereTheInspectionCarriesOn is the
// second place the two postures part, and it was measured rather than reasoned
// about: over a workspace whose lockfile is present but unreadable, the command
// line's build stops at the load failure while the graph inspection draws its
// graph with no pins at all.
//
// A preview that took the inspection's route there would render a Release the
// build never reaches and report a list of artifacts nobody can obtain — a
// wrong answer rather than a degraded one, and the worse kind because it reads
// exactly like a right one. So the preview stops where the build stops, and it
// uses the loader's own words for the fault.
func TestBuildPreviewRefusesAnUnreadableLockfileWhereTheInspectionCarriesOn(t *testing.T) {
	ws, releaseRel := renderDialWorkspace(t)
	// An empty document is a lockfile the loader refuses: the file exists, so the
	// absent-lockfile gate above passes and the load is what fails.
	if err := os.WriteFile(lockfile.PathFor(filepath.Join(ws, releaseRel)), nil, 0o644); err != nil {
		t.Fatalf("truncate lockfile: %v", err)
	}

	if graph := irGraphWithDial(t, ws, releaseRel, true); len(graph) == 0 {
		t.Fatal("precondition: the graph inspection refused this workspace too, so the " +
			"two surfaces cannot be told apart here")
	}

	resp, pushed := driveBuildPreview(t, ws, releaseRel)
	if resp.Error == nil {
		t.Fatalf("the preview answered over a lockfile it could not read; a build stops at the "+
			"load failure, so the answer would name artifacts no build produces\nwire:\n%s", pushed)
	}
	if resp.Error.Code != errEntityNotResolvable {
		t.Errorf("the refusal carries code %d, not the entity-not-resolvable code %d: %s",
			resp.Error.Code, errEntityNotResolvable, resp.Error.Message)
	}
	if !strings.Contains(resp.Error.Message, "load lockfile") {
		t.Errorf("the refusal does not word the fault the way the command line words it: %s",
			resp.Error.Message)
	}
}

// TestBuildPreviewRefusesAReleaseOutsideTheWorkspace asserts the Release
// parameter's contract is enforced on this method's path. The check has one home;
// what a per-method test establishes is that this method reaches it, which
// nothing about the helper's own correctness shows.
func TestBuildPreviewRefusesAReleaseOutsideTheWorkspace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		release string
		fault   string
	}{
		{"absolute", "/etc/release.yaml", "absolute path"},
		{"escaping", "../../elsewhere/release.yaml", "outside the workspace root"},
		{"empty", "", "named no Release"},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp, pushed := driveBuildPreview(t, t.TempDir(), tc.release)
			if resp.Error == nil {
				t.Fatalf("the preview accepted %q instead of refusing it\nwire:\n%s", tc.release, pushed)
			}
			if resp.Error.Code != jsonRPCInvalidParams {
				t.Errorf("the refusal carries code %d, not invalid-params %d: %s",
					resp.Error.Code, jsonRPCInvalidParams, resp.Error.Message)
			}
			if !strings.Contains(resp.Error.Message, tc.fault) {
				t.Errorf("the refusal does not name the fault %q: %s", tc.fault, resp.Error.Message)
			}
		})
	}
}

// TestBuildPreviewReportsTheOutputDirectoryABuildWouldUse holds the preview to
// the build's own answer about where the artifacts go: one workspace is
// previewed and then built, and the two answers must name one directory under
// one key, so a reader joining that directory with a name the preview lists
// reaches the file the build wrote.
//
// The Release's boundary directory is itself named after the output directory,
// so every name the preview lists begins with that name too and the build
// writes beneath it twice over. A reader holding the names alone cannot tell
// which of the two the names already carry, which is the case the directory on
// the preview's answer settles.
//
// The preview writes nothing, so the directory it names is not there until the
// build creates it, and the workspace is byte-for-byte what the resolution left;
// both are held before the build runs.
func TestBuildPreviewReportsTheOutputDirectoryABuildWouldUse(t *testing.T) {
	t.Parallel()
	root := releaseCatalogWorkspace(t, "")
	const release = "release-shared.yaml"
	releasePath := filepath.Join(root, release)
	authored, err := os.ReadFile(releasePath)
	if err != nil {
		t.Fatalf("read the fixture Release: %v", err)
	}
	moved := strings.Replace(string(authored), "directory: ./app",
		"directory: ./"+artifactout.DefaultOutputDir+"/app", 1)
	if moved == string(authored) {
		t.Fatalf("precondition: %s declares no boundary directory ./app to move beneath %s/",
			release, artifactout.DefaultOutputDir)
	}
	if err := os.WriteFile(releasePath, []byte(moved), 0o644); err != nil {
		t.Fatalf("write the fixture Release: %v", err)
	}

	sess := newTestSession(t, root, bytes.NewReader(nil), &bytes.Buffer{})
	srv, err := sess.workspaceFor(root)
	if err != nil {
		t.Fatalf("open the workspace at %s: %v", root, err)
	}
	answer := func(id int, method string, params any) jsonRPCResponse {
		t.Helper()
		var in, out bytes.Buffer
		in.Write(framedRequest(id, method, params))
		resp, _ := runOneRequestPastPushes(t, srv, &in, &out)
		if resp.Error != nil {
			t.Fatalf("%s for %s was refused: %d %s", method, release, resp.Error.Code, resp.Error.Message)
		}
		return resp
	}
	// Both answers are read by their wire keys into one shape, so the two are
	// held to one spelling rather than each to a Go field of its own.
	type placedFiles struct {
		OutputDirectory *string  `json:"outputDirectory"`
		Files           []string `json:"files"`
	}
	read := func(resp jsonRPCResponse, method string) placedFiles {
		t.Helper()
		var got placedFiles
		if err := json.Unmarshal(resp.Result, &got); err != nil {
			t.Fatalf("decode the %s answer: %v (body %s)", method, err, resp.Result)
		}
		return got
	}

	answer(1, "aggrega/resolveDependencies", resolveDependenciesParams{Release: release})
	before := treeSnapshot(t, root)
	preview := read(answer(2, "aggrega/buildPreview", buildPreviewParams{Release: release}), "aggrega/buildPreview")
	if preview.OutputDirectory == nil {
		t.Fatalf("the preview answer carries no outputDirectory, so a reader holding its names cannot "+
			"tell where a build puts them: files %v", preview.Files)
	}
	if _, err := os.Stat(*preview.OutputDirectory); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the directory the preview names is there before any build ran (stat: %v); the preview "+
			"writes nothing, so it names the directory without creating it", err)
	}
	if after := treeSnapshot(t, root); !maps.Equal(before, after) {
		t.Errorf("the preview changed the workspace; it writes nothing\nbefore: %v\nafter:  %v", before, after)
	}

	built := read(answer(3, "aggrega/build", buildParams{Release: release}), "aggrega/build")
	if built.OutputDirectory == nil {
		t.Fatalf("the build answer carries no outputDirectory: files %v", built.Files)
	}
	if *preview.OutputDirectory != *built.OutputDirectory {
		t.Errorf("the preview names the output directory %q and the build of the same Release wrote to %q",
			*preview.OutputDirectory, *built.OutputDirectory)
	}
	if len(preview.Files) == 0 || !slices.Equal(preview.Files, built.Files) {
		t.Fatalf("precondition: the preview lists %v and the build wrote %v; the names must agree, and "+
			"there must be one, for a join to be checked", preview.Files, built.Files)
	}
	for _, name := range preview.Files {
		if !strings.HasPrefix(name, artifactout.DefaultOutputDir+"/") {
			t.Fatalf("precondition: %q does not begin with the boundary directory %s/, so the two "+
				"spellings this test separates do not arise", name, artifactout.DefaultOutputDir)
		}
		path := filepath.Join(*preview.OutputDirectory, filepath.FromSlash(name))
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			t.Errorf("the preview's directory joined with %q names %s, which the build did not write (stat: %v)",
				name, path, err)
		}
	}
}

// TestBuildPreviewNamesTheOutputDirectoryOfTheBuildSendingTheSameOutputParent
// holds the preview to the build's own answer when both name an outputParent:
// the directory the preview reports is the one the build with that parent writes
// into, and a parent the build refuses is refused by the preview with the same
// answer.
func TestBuildPreviewNamesTheOutputDirectoryOfTheBuildSendingTheSameOutputParent(t *testing.T) {
	t.Parallel()
	root := releaseCatalogWorkspace(t, "")
	const release = "release-shared.yaml"
	sess := newTestSession(t, root, bytes.NewReader(nil), &bytes.Buffer{})
	srv, err := sess.workspaceFor(root)
	if err != nil {
		t.Fatalf("open the workspace at %s: %v", root, err)
	}
	ask := func(id int, method string, params any) jsonRPCResponse {
		t.Helper()
		var in, out bytes.Buffer
		in.Write(framedRequest(id, method, params))
		resp, _ := runOneRequestPastPushes(t, srv, &in, &out)
		return resp
	}
	if resp := ask(1, "aggrega/resolveDependencies", resolveDependenciesParams{Release: release}); resp.Error != nil {
		t.Fatalf("resolve dependencies: %d %s", resp.Error.Code, resp.Error.Message)
	}
	directoryOf := func(resp jsonRPCResponse, method string) string {
		t.Helper()
		if resp.Error != nil {
			t.Fatalf("%s was refused: %d %s", method, resp.Error.Code, resp.Error.Message)
		}
		var got struct {
			OutputDirectory string `json:"outputDirectory"`
		}
		if err := json.Unmarshal(resp.Result, &got); err != nil {
			t.Fatalf("decode the %s answer: %v (body %s)", method, err, resp.Result)
		}
		return got.OutputDirectory
	}

	const parent = "docs"
	preview := directoryOf(ask(2, "aggrega/buildPreview", buildPreviewParams{Release: release, OutputParent: parent}), "aggrega/buildPreview")
	built := directoryOf(ask(3, "aggrega/build", buildParams{Release: release, OutputParent: parent}), "aggrega/build")
	if preview != built {
		t.Errorf("the preview naming outputParent %q names %q and the build naming it wrote to %q", parent, preview, built)
	}
	if rooted := directoryOf(ask(4, "aggrega/buildPreview", buildPreviewParams{Release: release}), "aggrega/buildPreview"); rooted == preview {
		t.Errorf("the preview naming outputParent %q names the directory %q a request naming none names", parent, rooted)
	}

	for _, refused := range []string{"../elsewhere", filepath.Join(t.TempDir(), "abs")} {
		pre := ask(5, "aggrega/buildPreview", buildPreviewParams{Release: release, OutputParent: refused})
		bld := ask(6, "aggrega/build", buildParams{Release: release, OutputParent: refused})
		if bld.Error == nil {
			t.Fatalf("precondition: the build did not refuse outputParent %q", refused)
		}
		if pre.Error == nil {
			t.Errorf("the preview accepted outputParent %q, which the build refuses", refused)
			continue
		}
		if pre.Error.Code != bld.Error.Code || pre.Error.Message != bld.Error.Message {
			t.Errorf("outputParent %q: the preview answered %d %q, the build %d %q",
				refused, pre.Error.Code, pre.Error.Message, bld.Error.Code, bld.Error.Message)
		}
	}
}
