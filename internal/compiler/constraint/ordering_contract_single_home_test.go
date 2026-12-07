// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// nameOrderReasonMarker is the phrase that carries the reason the emitted-name
// axes fix a name order: the order a render's passes place files in is not a
// property of the input. It is the sentence's one identifying phrase, matched
// whitespace-insensitively across a wrapped comment.
const nameOrderReasonMarker = "first pass to reach it"

// commentsCarrying returns the comment groups of one Go source that contain the
// marker, with comment markers and line wrapping removed.
func commentsCarrying(t *testing.T, name, src, marker string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	var out []string
	for _, group := range allCommentGroups(file) {
		if text := strings.Join(strings.Fields(group.Text()), " "); strings.Contains(text, marker) {
			out = append(out, text)
		}
	}
	return out
}

func allCommentGroups(file *ast.File) []*ast.CommentGroup { return file.Comments }

// TestTheNameOrderSentenceHasOneHome asserts the reason the emitted-name axes fix
// their order is written once, on the node-rooted axis, and that the sibling axes
// and the traversals delegate to it instead of restating it.
func TestTheNameOrderSentenceHasOneHome(t *testing.T) {
	t.Parallel()

	// The checker must see a restatement: a planted comment carrying the phrase,
	// wrapped as a real godoc is, is reported.
	planted := "package p\n\n// An axis that restates the reason: a name two passes both emitted would\n// appear at whichever position the first pass\n// to reach it happened to run at.\ntype X interface{}\n"
	if got := commentsCarrying(t, "planted.go", planted, nameOrderReasonMarker); len(got) != 1 {
		t.Fatalf("the checker missed a planted restatement: %d match(es)", len(got))
	}

	sources := map[string]string{}
	for _, name := range []string{"enumerator.go", "traversal.go"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		sources[name] = string(data)
	}
	total := 0
	for name, src := range sources {
		hits := commentsCarrying(t, name, src, nameOrderReasonMarker)
		total += len(hits)
		if name == "traversal.go" && len(hits) > 0 {
			t.Errorf("traversal.go restates the name-order reason %d time(s); it points at the axis instead", len(hits))
		}
	}
	if total != 1 {
		t.Errorf("the name-order reason is written %d times across enumerator.go and traversal.go; want exactly one, on NodeEmittedPaths", total)
	}
}
