// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package irtest_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/irtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// recorder is a testing.TB that records failures instead of failing.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func conformingEdge() types.IREdge {
	return types.IREdge{
		Source:            "consumer",
		Target:            "producer",
		Socket:            "databases",
		SocketDeclaration: types.SocketDeclarationDeclared,
	}
}

func TestRequireConformingEdges_FailsOnAnEdgeWithAnEmptyClosedField(t *testing.T) {
	t.Parallel()
	e := conformingEdge()
	e.SocketDeclaration = ""
	r := &recorder{TB: t}
	irtest.RequireConformingEdges(r, e)
	if len(r.failures) != 1 {
		t.Fatalf("want exactly one failure for an empty socket_declaration, got %d: %q", len(r.failures), r.failures)
	}
	if !strings.Contains(r.failures[0], "socket_declaration") {
		t.Errorf("the failure does not name the socket_declaration path: %s", r.failures[0])
	}
}

func TestRequireConformingEdges_AcceptsAConformingEdge(t *testing.T) {
	t.Parallel()
	r := &recorder{TB: t}
	irtest.RequireConformingEdges(r, conformingEdge())
	if len(r.failures) != 0 {
		t.Errorf("a conforming edge recorded failures: %q", r.failures)
	}
}

// edgeLiteralDirs are the test corpora whose hand-written IR edges are held to
// the schema, relative to this package.
var edgeLiteralDirs = []string{"../renderer", "../analyzer"}

// uncheckedEdgeLiterals returns the test files under dirs that contain an
// IR edge literal without calling irtest.RequireConformingEdges.
func uncheckedEdgeLiterals(t *testing.T, dirs []string) []string {
	t.Helper()
	var bad []string
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, "_test.go") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			src := string(raw)
			checked := strings.Contains(src, "irtest.RequireConformingEdges(") || strings.Contains(src, "irtest.ConformingEdge(")
			if strings.Contains(src, "IREdge{") && !checked {
				bad = append(bad, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	return bad
}

func TestEveryTestEdgeLiteralIsChecked(t *testing.T) {
	t.Parallel()
	if bad := uncheckedEdgeLiterals(t, edgeLiteralDirs); len(bad) > 0 {
		t.Errorf("test files hold an IREdge literal and never call irtest.RequireConformingEdges or irtest.ConformingEdge: %v", bad)
	}
}

// TestEveryTestEdgeLiteralIsChecked_ReportsABareLiteral is the planted control:
// the guard's scan reports a scratch file holding a bare literal.
func TestEveryTestEdgeLiteralIsChecked_ReportsABareLiteral(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := "package x\n\nvar _ = types.IREdge{Source: \"a\"}\n"
	if err := os.WriteFile(filepath.Join(dir, "bare_test.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := uncheckedEdgeLiterals(t, []string{dir}); len(got) != 1 {
		t.Errorf("the guard did not report the bare literal: %v", got)
	}
}
