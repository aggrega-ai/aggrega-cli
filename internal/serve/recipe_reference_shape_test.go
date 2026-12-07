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
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestResilientSessionReportsMalformedRecipeReferenceOnce drives the daemon over
// a Manifest whose component mapping value carries more slash-separated segments
// than a recipe reference accepts. The shape is judged over the authored mapping
// entry before any component resolves, so the session shows that one diagnostic,
// carrying the malformed-reference condition and the value the author wrote, and
// no second diagnostic for the same fault rooted at the component instance.
func TestResilientSessionReportsMalformedRecipeReferenceOnce(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	fixtureDir := filepath.Join(cwd, "testdata", "tier4", "manifest-mapping-inconsistent")
	for _, name := range []string{"release.yaml", "manifest.yaml", "aggregate.yaml", ".aggrega-config.yaml"} {
		data, err := os.ReadFile(filepath.Join(fixtureDir, name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		if name == "manifest.yaml" {
			data = []byte(strings.Replace(string(data),
				"example-elsewhere-recipe:1.0.0", "core/example/elsewhere-recipe:1.0.0", 1))
		}
		if err := os.WriteFile(filepath.Join(tmp, name), data, 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
	}
	for _, e := range []struct{ subdir, name string }{
		{"recipes", "elsewhere.yaml"},
		{"components", "unused-server.yaml"},
	} {
		dstDir := filepath.Join(tmp, "catalog", e.subdir)
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			t.Fatalf("mkdir catalog/%s: %v", e.subdir, err)
		}
		data, err := os.ReadFile(filepath.Join(fixtureDir, "catalog", e.subdir, e.name))
		if err != nil {
			t.Fatalf("read catalog/%s/%s: %v", e.subdir, e.name, err)
		}
		if err := os.WriteFile(filepath.Join(dstDir, e.name), data, 0o644); err != nil {
			t.Fatalf("write catalog/%s/%s: %v", e.subdir, e.name, err)
		}
	}

	srv := newTestServer(t, tmp, nil, nil)
	srv.wsConfig.Workspace.CatalogDirs = []string{filepath.Join(tmp, "catalog")}
	srv.lazyCatalog = catalog.NewLazyLookup(tmp, "", []string{filepath.Join(tmp, "catalog")}, nil)

	path := filepath.Join(tmp, "manifest.yaml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var in, out bytes.Buffer
	in.Write(framedRequest(1, "aggrega/validate", validateParams{
		File:    path,
		Content: string(body),
		Release: "release.yaml",
	}))
	resp := runOneRequest(t, srv, &in, &out)
	if resp.Error != nil {
		t.Fatalf("unexpected envelope error: %+v", resp.Error)
	}
	var result validateResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}

	wantCode, ok := cerrors.ShortCodeOf(resolver.ErrMalformedRecipeReference())
	if !ok {
		t.Fatalf("the malformed-reference condition has no short code")
	}
	const value = "core/example/elsewhere-recipe:1.0.0"
	var shape []Diagnostic
	for _, d := range result.Diagnostics {
		if d.ShortCode == wantCode {
			shape = append(shape, d)
		}
	}
	if len(shape) != 1 {
		t.Fatalf("want exactly one malformed-reference diagnostic, got %d in %q", len(shape), diagMessages(result.Diagnostics))
	}
	if !strings.Contains(shape[0].Message, value) {
		t.Errorf("the diagnostic must quote the mapping value %q; got %q", value, shape[0].Message)
	}
}
