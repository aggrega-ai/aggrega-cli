// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
)

// An attachment a Release boundary writes with an empty type names no Feature a
// feature recipe could be chosen for. The refusal is the Release's to correct, so
// the daemon publishes it on the Release, on the attachment's own key, and not on
// the Aggregate, which writes no such attachment.

// boundaryAttachmentNoTypeValidation validates file of the connection-site
// workspace with a boundary attachment of empty type added to its Release, and
// returns what the daemon publishes on that document with the Release text.
func boundaryAttachmentNoTypeValidation(t *testing.T, file string) (diagnostics []Diagnostic, release string) {
	t.Helper()
	ws, releaseName := connectionSiteWorkspace(t)
	b, err := os.ReadFile(filepath.Join(ws, releaseName))
	if err != nil {
		t.Fatalf("read the Release: %v", err)
	}
	const anchor = "      directory: ./dist/cluster\n"
	if strings.Count(string(b), anchor) != 1 {
		t.Fatal("the connection-site Release no longer writes the boundary line this test adds an attachment after")
	}
	release = strings.Replace(string(b), anchor,
		anchor+"      features:\n        peering:\n          type: \"\"\n", 1)
	if err := os.WriteFile(filepath.Join(ws, releaseName), []byte(release), 0o644); err != nil {
		t.Fatalf("write the Release: %v", err)
	}
	path := filepath.Join(ws, file)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	srv := connectionSiteServer(t, ws)
	var in, out bytes.Buffer
	in.Write(framedRequestIn(t, srv, 1, "aggrega/validate", validateParams{
		File: path, Content: string(content), Release: releaseName,
	}))
	resp := runOneRequest(t, srv, &in, &out)
	if resp.Error != nil {
		t.Fatalf("validate %s errored: %+v", file, resp.Error)
	}
	var result validateResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("unmarshal the result: %v (body: %s)", err, resp.Result)
	}
	return result.Diagnostics, release
}

// TestAFindingAboutABoundaryAttachmentWithNoTypeIsPublishedOnTheRelease proves the
// daemon publishes the no-recipe-resolved finding for a boundary attachment with
// an empty type on the Release, on the line of the attachment's key, and publishes
// none on the Aggregate.
func TestAFindingAboutABoundaryAttachmentWithNoTypeIsPublishedOnTheRelease(t *testing.T) {
	onRelease, release := boundaryAttachmentNoTypeValidation(t, "release.yaml")
	found := withCode(onRelease, catalog.ErrNoRecipeResolved())
	if len(found) != 1 {
		t.Fatalf("the Release carries %d no-recipe-resolved diagnostic(s), want one: %+v", len(found), onRelease)
	}
	if want := lineOf(t, release, "        peering:"); found[0].Line != want {
		t.Errorf("the diagnostic sits on line %d of the Release, want line %d, the attachment's key: %+v",
			found[0].Line, want, found[0])
	}
	onAggregate, _ := boundaryAttachmentNoTypeValidation(t, "aggregate.yaml")
	if stray := withCode(onAggregate, catalog.ErrNoRecipeResolved()); len(stray) != 0 {
		t.Errorf("the Aggregate, which writes no boundary attachment, carries %+v", stray)
	}
}
