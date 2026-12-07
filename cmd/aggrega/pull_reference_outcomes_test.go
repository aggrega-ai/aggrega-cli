// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
)

// outcomeParagraphAnchor opens the paragraph of the pull reference that teaches
// what a given pull did with each entity.
const outcomeParagraphAnchor = "What a given pull *did*"

// outcomeWordShape is the form every resolution-outcome word takes: lower-case
// words joined by hyphens, or a single lower-case word.
var outcomeWordShape = regexp.MustCompile(`^[a-z]+(-[a-z]+)*$`)

var codeSpan = regexp.MustCompile("`([^`]+)`")

// outcomeParagraph returns the paragraph of page that begins with the anchor.
func outcomeParagraph(page string) (string, bool) {
	for _, para := range strings.Split(page, "\n\n") {
		if strings.HasPrefix(strings.TrimSpace(para), outcomeParagraphAnchor) {
			return para, true
		}
	}
	return "", false
}

// checkOutcomeParagraph reports every way the paragraph's code spans disagree
// with the words: a word the paragraph lacks, and a hyphenated or listed word
// shape that names an outcome the words do not include. Spans that begin with
// a dash (flags) or hold spaces or a Go-looking token are not outcome words.
func checkOutcomeParagraph(page string, words []string) []string {
	para, ok := outcomeParagraph(page)
	if !ok {
		return []string{"no paragraph begins " + outcomeParagraphAnchor}
	}
	var spans []string
	for _, m := range codeSpan.FindAllStringSubmatch(para, -1) {
		spans = append(spans, m[1])
	}
	var problems []string
	for _, w := range words {
		if !slices.Contains(spans, w) {
			problems = append(problems, "outcome word "+w+" is not a code span in the paragraph")
		}
	}
	for _, s := range spans {
		if outcomeWordShape.MatchString(s) && !slices.Contains(words, s) && !isNonOutcomeSpan(s) {
			problems = append(problems, "code span "+s+" looks like an outcome word that ResolutionSources() lacks")
		}
	}
	return problems
}

// isNonOutcomeSpan names the code spans of the paragraph that are not outcome
// words: the command and the key it points a reader at.
func isNonOutcomeSpan(s string) bool {
	return s == "aggrega" || s == "inspect"
}

func resolutionSourceWords() []string {
	var words []string
	for _, s := range closure.ResolutionSources() {
		words = append(words, string(s))
	}
	return words
}

// TestPullReferenceNamesEveryResolutionSource holds the pull reference's outcome
// paragraph against closure.ResolutionSources(). The checker is first run on a
// copy of the page with one word removed, so a checker that reports nothing is
// caught before the real page is judged.
func TestPullReferenceNamesEveryResolutionSource(t *testing.T) {
	words := resolutionSourceWords()
	path := filepath.Join(wasmtest.SiblingPath(t, "aggrega-docs", "language-reference", "cli"), "aggrega-pull.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)

	planted := strings.Replace(page, "(`in-binary`)", "(in-binary)", 1)
	if planted == page {
		t.Fatal("the planted fault did not change the page; the calibration is not exercising the checker")
	}
	got := checkOutcomeParagraph(planted, words)
	if len(got) != 1 || !strings.Contains(got[0], "in-binary") {
		t.Fatalf("the checker should report exactly the missing in-binary word on the planted page; got %v", got)
	}
	extra := checkOutcomeParagraph(page, words[:len(words)-1])
	if len(extra) != 1 || !strings.Contains(extra[0], "external") {
		t.Fatalf("the checker should report a page word the constants lack; got %v", extra)
	}

	for _, p := range checkOutcomeParagraph(page, words) {
		t.Error(p)
	}
}
