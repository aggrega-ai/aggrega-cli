// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compilerops_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compilerops"
	"github.com/aggrega-ai/aggrega-cli/internal/pullops"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestContestedDiagnosticPairsFireInTheirDeclaredOrder holds the order of every
// contested pair whose order is decided at a site that computes a closure: two
// conditions that one fault in the input makes both fire, of which only the one
// asked first reaches the author. Which one that is is a decision stated where the
// two are asked, and this table is what fails when the two are reordered.
//
// A row carries one fault, and it is the fault both conditions claim. Each row
// asserts the condition the author is told about through its accessor, and that
// the other condition is not the one told: a reordering that still halted would
// pass a test asserting only that the front end refused.
//
// Each front end that computes a closure is a row of its own, because each asks
// the pair in its own body. The shared resolution serves a build, a validation,
// the editor and the assistant tools; a pull computes its own closure and carries
// the same judgement itself. TestClosureComputeCallSiteCensus is what holds the
// set of such sites, and a site it admits owes a row here.
//
// A pair decided elsewhere is held beside the checks that decide it, by a table of
// this name in that package or by the test that already pins it, because a row
// here could reach those checks only by building a whole Release around a fault
// that a fixture beside them carries in a few lines. A pair whose later condition
// stands down on the input the earlier one owns is not contested: it holds in
// either order and owes no row.
func TestContestedDiagnosticPairsFireInTheirDeclaredOrder(t *testing.T) {
	t.Parallel()

	// The Recipe the fixture's catalog holds for the one component type, and two
	// spellings of a reference to it: one the reference grammar accepts and one it
	// cannot express, carrying a segment past the ceiling.
	const (
		wellShaped = "helm/example-base-server-recipe:1.0.0"
		misShaped  = "example/helm/example-base-server-recipe:1.0.0"
	)

	type frontEnd func(t *testing.T, root, releasePath string) error

	resolveShared := func(t *testing.T, root, releasePath string) error {
		t.Helper()
		wsCfg := workspaceconfig.Default()
		view := catalog.NewLazyLookup(root, wsCfg.ResolvedArtifactCacheDir(),
			[]string{filepath.Join(root, "catalog")}, nil)
		_, cerr := compilerops.ResolveClosure(context.Background(), compilerops.ClosureInputs{
			View:            view.ForRequest(nil),
			ReleasePath:     releasePath,
			WorkspaceRoot:   root,
			WorkspaceConfig: wsCfg,
		})
		if cerr == nil {
			return nil
		}
		return cerr
	}

	pull := func(t *testing.T, root, releasePath string) error {
		t.Helper()
		rw, err := workspaceconfig.ResolveWithoutGlobal(root, "", func(string) string { return "" })
		if err != nil {
			t.Fatalf("resolve the fixture workspace: %v", err)
		}
		_, err = pullops.Run(context.Background(), pullops.Config{
			Workspace:   rw,
			ReleasePath: releasePath,
			DiagOut:     io.Discard,
		})
		return err
	}

	cases := []struct {
		name string
		// fault and control are the Manifest mapping value with the fault and
		// without it; the control is what shows the fault is the only thing the
		// front end refuses.
		fault, control string
		run            frontEnd
		// told is the condition the author meets; withheld is the condition the
		// same fault raises when it is asked first.
		told, withheld error
	}{
		{
			// The reference names a Recipe the catalog holds, so reporting it as
			// an entity the catalog does not hold sends the author looking for a
			// Recipe that is there. The shape is judged before the walk looks the
			// value up.
			name:     "a mapping value no recipe reference can express, at the shared closure resolution",
			fault:    misShaped,
			control:  wellShaped,
			run:      resolveShared,
			told:     resolver.ErrMalformedRecipeReference(),
			withheld: closure.ErrUnresolvableURI(),
		},
		{
			name:     "a mapping value no recipe reference can express, at the closure a pull computes",
			fault:    misShaped,
			control:  wellShaped,
			run:      pull,
			told:     resolver.ErrMalformedRecipeReference(),
			withheld: closure.ErrUnresolvableURI(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root, releasePath := precedenceWorkspace(t, tc.control)
			if err := tc.run(t, root, releasePath); err != nil {
				t.Fatalf("the fixture without the fault must resolve, or the row does not show "+
					"which fault was told: %v", err)
			}

			root, releasePath = precedenceWorkspace(t, tc.fault)
			err := tc.run(t, root, releasePath)
			if err == nil {
				t.Fatal("the fault must halt")
			}
			if !errors.Is(err, tc.told) {
				t.Errorf("the author must be told %v; got %v", tc.told, err)
			}
			if errors.Is(err, tc.withheld) {
				t.Errorf("the author is told %v, which the same fault raises only when it is asked "+
					"first; got %v", tc.withheld, err)
			}
		})
	}
}

// precedenceWorkspace writes a workspace holding the extends-mapping fixture's
// catalog and Aggregate, a Manifest mapping the one component type to mapping,
// a Release naming both, and a workspace configuration reading the catalog
// directory and reaching no network. It returns the workspace root and the
// Release's path.
func precedenceWorkspace(t *testing.T, mapping string) (root, releasePath string) {
	t.Helper()
	root = t.TempDir()
	fixture, err := filepath.Abs(filepath.Join("testdata", "extends-mapping"))
	if err != nil {
		t.Fatalf("fixture path: %v", err)
	}
	if err := os.CopyFS(filepath.Join(root, "catalog"), os.DirFS(filepath.Join(fixture, "catalog"))); err != nil {
		t.Fatalf("copy the fixture catalog: %v", err)
	}
	aggregate, err := os.ReadFile(filepath.Join(fixture, "aggregate.yaml"))
	if err != nil {
		t.Fatalf("read the fixture Aggregate: %v", err)
	}
	files := map[string]string{
		"aggregate.yaml": string(aggregate),
		"manifest.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: precedence-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        example/wrapped-server: ` + mapping + `
`,
		"release.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: precedence-release
  environment: test
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    main:
      directory: ./dist/main
      components:
        app: {}
`,
		workspaceconfig.ConfigFilename: `workspace:
  catalog_dirs:
    - catalog
offline: true
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return root, filepath.Join(root, "release.yaml")
}
