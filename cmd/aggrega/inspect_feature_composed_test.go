// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

const composedBaseFeatureFixture = `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: probe/base
  version: "1.0.0"
spec:
  schema:
    values:
      basekey: { type: string }
`

const composedChildFeatureFixture = `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: probe/child
  version: "1.0.0"
spec:
  extends: probe/base:1.0.0
  schema:
    values:
      childkey: { type: string }
`

const composedOrphanFeatureFixture = `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: probe/orphan
  version: "1.0.0"
spec:
  extends: probe/missing:1.0.0
  schema:
    values:
      orphankey: { type: string }
`

// TestInspectFeatureShowsBaseValuesThroughExtends proves an extending Feature
// inspected by catalog identifier or by file path prints the schema it has
// after composing onto its base, and that --output yaml stays the authored
// document.
func TestInspectFeatureShowsBaseValuesThroughExtends(t *testing.T) {
	t.Parallel()
	catDir := writeBareNameCatalog(t, map[string]string{
		"base.yaml":  composedBaseFeatureFixture,
		"child.yaml": composedChildFeatureFixture,
	})
	rw := resolveTempWorkspace(t, tempWorkspaceOptions{})
	for _, row := range []struct{ name, subject string }{
		{"by identifier", "probe/child"},
		{"by file path", filepath.Join(catDir, "child.yaml")},
	} {
		t.Run(row.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := dispatchInspect(context.Background(), rw, row.subject, []string{catDir}, testInspectOptions(&buf)); err != nil {
				t.Fatalf("inspect: %v", err)
			}
			out := buf.String()
			for _, want := range []string{"basekey", "childkey"} {
				if !strings.Contains(out, want) {
					t.Errorf("output missing %q; got:\n%s", want, out)
				}
			}
			if strings.Contains(out, "__source_origin") {
				t.Errorf("output carries merge provenance, which is not schema; got:\n%s", out)
			}
		})
	}

	t.Run("yaml output stays the authored document", func(t *testing.T) {
		var buf bytes.Buffer
		opts := testInspectOptions(&buf)
		opts.output = outputYAML
		if err := dispatchInspect(context.Background(), rw, filepath.Join(catDir, "child.yaml"), []string{catDir}, opts); err != nil {
			t.Fatalf("inspect: %v", err)
		}
		out := buf.String()
		if !strings.Contains(out, "childkey") || strings.Contains(out, "basekey") {
			t.Errorf("--output yaml must carry the authored schema only; got:\n%s", out)
		}
	})
}

// TestInspectFeatureNamesAnExtendsTheCatalogLacks proves a Feature that extends
// something absent from the catalog does not print a partial schema silently:
// inspection halts with an error that names the missing base.
func TestInspectFeatureNamesAnExtendsTheCatalogLacks(t *testing.T) {
	t.Parallel()
	catDir := writeBareNameCatalog(t, map[string]string{"orphan.yaml": composedOrphanFeatureFixture})
	var buf bytes.Buffer
	err := dispatchInspect(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}),
		filepath.Join(catDir, "orphan.yaml"), []string{catDir}, testInspectOptions(&buf))
	if err == nil {
		t.Fatalf("want an error naming the missing base; got output:\n%s", buf.String())
	}
	if !strings.Contains(err.Error(), "probe/missing") {
		t.Errorf("error must name the missing base probe/missing; got: %v", err)
	}
}

// TestInspectFeatureOutsideTheCatalogNamesTheBaseItCouldNotFoldIn proves a
// Feature file the catalog does not hold by its own identifier says that its
// inherited schema is not shown, naming the base, instead of printing only the
// authored part as if it were whole.
func TestInspectFeatureOutsideTheCatalogNamesTheBaseItCouldNotFoldIn(t *testing.T) {
	t.Parallel()
	catDir := writeBareNameCatalog(t, map[string]string{"base.yaml": composedBaseFeatureFixture})
	elsewhere := writeBareNameCatalog(t, map[string]string{"child.yaml": composedChildFeatureFixture})
	var buf bytes.Buffer
	if err := dispatchInspect(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}),
		filepath.Join(elsewhere, "child.yaml"), []string{catDir}, testInspectOptions(&buf)); err != nil {
		t.Fatalf("inspect: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "Not composed") || !strings.Contains(out, "probe/base:1.0.0") {
		t.Errorf("output must say the schema is not composed and name probe/base:1.0.0; got:\n%s", out)
	}
	if !strings.Contains(out, "childkey") {
		t.Errorf("output must still print the file's authored schema; got:\n%s", out)
	}
}

// TestInspectFeatureCopyOfACatalogFeatureShowsItsOwnSchema proves a file outside
// the catalog that shares its identifier with a catalog Feature, and authors a
// key the catalog copy lacks, shows its own schema and not the catalog copy's
// composition.
func TestInspectFeatureCopyOfACatalogFeatureShowsItsOwnSchema(t *testing.T) {
	t.Parallel()
	catDir := writeBareNameCatalog(t, map[string]string{
		"base.yaml":  composedBaseFeatureFixture,
		"child.yaml": composedChildFeatureFixture,
	})
	copyBody := strings.Replace(composedChildFeatureFixture, "childkey: { type: string }",
		"childkey: { type: string }\n      copykey: { type: string }", 1)
	elsewhere := writeBareNameCatalog(t, map[string]string{"child.yaml": copyBody})
	var buf bytes.Buffer
	if err := dispatchInspect(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}),
		filepath.Join(elsewhere, "child.yaml"), []string{catDir}, testInspectOptions(&buf)); err != nil {
		t.Fatalf("inspect: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "copykey") {
		t.Errorf("output must show the copy's own key copykey; got:\n%s", out)
	}
	if strings.Contains(out, "basekey") {
		t.Errorf("output must not show the catalog copy's composition; got:\n%s", out)
	}
}
