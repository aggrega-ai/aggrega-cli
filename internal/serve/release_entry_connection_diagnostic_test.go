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

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/analyzer"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// A Release entry that configures the attachment the Aggregate declares on a
// component, leaving its type out, and adds a dependency block to it, is the
// Release's to correct: what that block wires is judged against the Feature the
// attachment carries, and a finding about it is published on the Release, at the
// key that wrote it, and not on the Aggregate.

// releaseEntryValidation validates file of the inherited-type workspace with the
// Release entry's dependency block replaced by uses, and returns what the daemon
// publishes on that document.
func releaseEntryValidation(t *testing.T, uses, file string) (diagnostics []Diagnostic, release string) {
	t.Helper()
	ws, releaseName := inheritedAttachmentWorkspace(t)
	const written = "              uses:\n                peer:\n                  p1:\n                    target: model\n"
	if strings.Count(inheritedAttachmentRelease, written) != 1 {
		t.Fatalf("the inherited-type Release no longer writes the dependency block this test replaces")
	}
	release = strings.Replace(inheritedAttachmentRelease, written, uses, 1)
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

// lineOf is the one-based line of the first line of body equal to line.
func lineOf(t *testing.T, body, line string) int {
	t.Helper()
	for i, l := range strings.Split(body, "\n") {
		if l == line {
			return i + 1
		}
	}
	t.Fatalf("no line %q in:\n%s", line, body)
	return 0
}

// withCode keeps the diagnostics carrying the code condition is published
// under.
func withCode(diagnostics []Diagnostic, condition error) []Diagnostic {
	code := conditionCodesOf(condition).Code
	var out []Diagnostic
	for _, d := range diagnostics {
		if d.Code == code {
			out = append(out, d)
		}
	}
	return out
}

// TestAFindingAboutAReleaseEntrysDependencyBlockIsPublishedOnTheRelease proves
// the daemon publishes, on the Release and at the key that wrote it, the
// finding about a connection the entry draws to a component the attached
// Feature's socket refuses, and the finding about a socket the Feature does not
// declare — and publishes neither on the Aggregate, which writes no dependency
// block for the attachment.
func TestAFindingAboutAReleaseEntrysDependencyBlockIsPublishedOnTheRelease(t *testing.T) {
	for _, row := range []struct {
		name      string
		condition error
		uses      string
		key       string
	}{
		{
			name:      "a connection the Feature's selector refuses",
			condition: analyzer.ErrSelectorViolation(),
			uses:      "              uses:\n                peer:\n                  p1:\n                    target: sink\n",
			key:       "                  p1:",
		},
		{
			name:      "a socket the Feature does not declare",
			condition: resolver.ErrUnknownUsesSocket(),
			uses:      "              uses:\n                relay:\n                  p1:\n                    target: model\n",
			key:       "                relay:",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			onRelease, release := releaseEntryValidation(t, row.uses, "release.yaml")
			found := withCode(onRelease, row.condition)
			if len(found) != 1 {
				t.Fatalf("the Release carries %d such diagnostic(s), want one: %+v", len(found), onRelease)
			}
			if want := lineOf(t, release, row.key); found[0].Line != want {
				t.Errorf("the diagnostic sits on line %d of the Release, want line %d (%q): %+v",
					found[0].Line, want, row.key, found[0])
			}
			onAggregate, _ := releaseEntryValidation(t, row.uses, "aggregate.yaml")
			if stray := withCode(onAggregate, row.condition); len(stray) != 0 {
				t.Errorf("the Aggregate, which writes no dependency block for the attachment, carries %+v", stray)
			}
		})
	}
}
