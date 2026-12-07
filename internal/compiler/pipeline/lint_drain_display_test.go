// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline_test

import (
	"os"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// lintLabel is the form a binding-lint line takes on the display: two leading
// spaces, then the label.
const lintLabel = "  lint: "

// unindentedLintLines returns every line of text that carries the lint label
// without the two-space indent the display form requires.
func unindentedLintLines(text string) []string {
	var bad []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "lint: ") && !strings.HasPrefix(line, lintLabel) {
			bad = append(bad, line)
		}
	}
	return bad
}

// TestLintDrainPrintsTheIndentedLabelThePublishedTranscriptsShow holds the lint
// line a build displays to the form the warnings page transcripts show: both
// open with two spaces and the label, so neither can drift from the other.
func TestLintDrainPrintsTheIndentedLabelThePublishedTranscriptsShow(t *testing.T) {
	// The comparison is proven to see a missing indent before it scans real output.
	if got := unindentedLintLines("lint: planted\n  lint: fine\n"); len(got) != 1 || got[0] != "lint: planted" {
		t.Fatalf("the comparison missed a planted unindented lint line; found %q", got)
	}

	aggregate := readFixtureBytes(t, advisoryOverrideAggregatePath)
	out, displayed, runErr := tier4OverFixtureWithErr(t, authorBothAdvisoryClasses(t, aggregate))
	if runErr != nil {
		t.Fatalf("the run halted, so no lint line was drained: %v\ndisplayed:\n%s", runErr, displayed)
	}
	if len(out.Advisories) == 0 {
		t.Fatalf("the channel is empty, so the drain printed nothing to compare.\ndisplayed:\n%s", displayed)
	}
	sentence := resolver.ErrUnreadParameter().Error()
	var drained int
	for _, line := range strings.Split(displayed, "\n") {
		if strings.Contains(line, sentence) {
			drained++
			if !strings.HasPrefix(line, lintLabel+sentence) {
				t.Errorf("drained lint line = %q; want it to open with %q", line, lintLabel+sentence)
			}
		}
	}
	if drained == 0 {
		t.Fatalf("no displayed line carries the lint advisory %q.\ndisplayed:\n%s", sentence, displayed)
	}
	if bad := unindentedLintLines(displayed); len(bad) > 0 {
		t.Errorf("displayed lint lines without the two-space indent: %q", bad)
	}

	// The published transcript the page shows for the same drain.
	page := wasmtest.SiblingPath(t, "aggrega-docs", "language-reference", "errors", "warnings.md")
	data, err := os.ReadFile(page)
	if err != nil {
		t.Fatalf("read the warnings page: %v", err)
	}
	text := string(data)
	at := strings.Index(text, "## Binding-map-overlap lint")
	if at < 0 {
		t.Fatal("the warnings page has no Binding-map-overlap lint section")
	}
	section := text[at:]
	emit := strings.Index(section, "```text\n")
	if emit < 0 {
		t.Fatal("the overlap section carries no transcript block")
	}
	first := strings.SplitN(section[emit+len("```text\n"):], "\n", 2)[0]
	if !strings.HasPrefix(first, lintLabel) {
		t.Errorf("first overlap transcript line = %q; want it to open with %q", first, lintLabel)
	}
}
