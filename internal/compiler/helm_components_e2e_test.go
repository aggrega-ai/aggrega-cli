// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end coverage of a Recipe that declares the components it renders, through
// the real pipeline: the embedded helm provider sorting what a chart, a Workload and
// the Recipe's artifacts render, and a guest built from source in this module that
// returns the reports a conforming provider does not.
//
// Each cell is one Release over one catalog. What makes a cell fail is one infra
// value, so the Release without it is the control that builds.

package compiler_test

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmfixture"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// helmComponentsInput compiles one Release of the components fixture.
func helmComponentsInput(release string) pipelinetest.Input {
	return pipelinetest.Input{
		ReleasePath:  "testdata/helm-components/" + release,
		CatalogPaths: []string{"testdata/helm-components/catalog"},
	}
}

// TestHelmRecipeComponents_EveryRenderOfTheNodeIsSortedAndJudgedOnce builds the
// Release whose web and back come from the chart, gateway from the Workload and
// worker from the artifacts. No one crossing matches all four selectors, so the
// build completes only where the counts are summed before they are judged. The
// second Release switches back off and leaves its controller out of the chart: the
// component is not required to match, and the controller is in no list.
func TestHelmRecipeComponents_EveryRenderOfTheNodeIsSortedAndJudgedOnce(t *testing.T) {
	t.Parallel()

	sorted := emittedNames(t, pipelinetest.Build(t, helmComponentsInput("release-sorted.yaml")).Artifacts)
	want := []string{
		"Deployment/product", "Deployment/product-back", "Deployment/product-web", "Deployment/product-worker",
		"Service/product-web",
	}
	if !slices.Equal(sorted, want) {
		t.Errorf("the build writes %v, want %v", sorted, want)
	}

	without := emittedNames(t, pipelinetest.Build(t, helmComponentsInput("release-back-off.yaml")).Artifacts)
	want = slices.DeleteFunc(slices.Clone(want), func(n string) bool { return n == "Deployment/product-back" })
	if !slices.Equal(without, want) {
		t.Errorf("the build without back writes %v, want %v", without, want)
	}
}

// TestHelmRecipeComponents_DeclaringThemMovesNoByte builds one Release twice, the
// second time from a catalog whose Recipe has its components block cut out, and
// requires the same files with the same bytes. Among them is what a Feature printed
// of its host's render facts, so the facts of the whole node are the same too. The
// other Feature renders a controller no selector matches, and the build completes:
// what is judged is the Recipe's own render.
func TestHelmRecipeComponents_DeclaringThemMovesNoByte(t *testing.T) {
	declared := pipelinetest.Build(t, helmComponentsInput("release-attached.yaml")).Artifacts

	catalog := filepath.Join(t.TempDir(), "catalog")
	copyDirTree(t, "testdata/helm-components/catalog", catalog)
	recipePath := filepath.Join(catalog, "recipes", "product", "recipe.yaml")
	recipe, err := os.ReadFile(recipePath)
	if err != nil {
		t.Fatalf("read the Recipe: %v", err)
	}
	head, rest, opened := strings.Cut(string(recipe), "  components:\n")
	_, tail, closed := strings.Cut(rest, "  workload: |\n")
	if !opened || !closed {
		t.Fatal("the Recipe no longer writes components: ahead of workload:, so nothing would be cut out")
	}
	if err := os.WriteFile(recipePath, []byte(head+"  workload: |\n"+tail), 0o644); err != nil {
		t.Fatalf("write the Recipe: %v", err)
	}
	input := helmComponentsInput("release-attached.yaml")
	input.CatalogPaths = []string{catalog}
	undeclared := pipelinetest.Build(t, input).Artifacts

	if got, want := slices.Sorted(maps.Keys(declared)), slices.Sorted(maps.Keys(undeclared)); !slices.Equal(got, want) {
		t.Fatalf("the build writes %v, want %v", got, want)
	}
	facts := false
	for path, body := range undeclared {
		if !bytes.Equal(declared[path], body) {
			t.Errorf("%s:\n%s\nwant:\n%s", path, declared[path], body)
		}
		facts = facts || bytes.Contains(body, []byte("pod_template_labels")) && bytes.Contains(body, []byte("product-web"))
	}
	if !facts {
		t.Error("no file carries the host's render facts, so nothing above compared them")
	}
}

// TestHelmRecipeComponents_AFaultyDeclarationHalts holds each refusal to the one
// value that causes it. says is what the message tells the Recipe's author, and
// never what it must not carry.
func TestHelmRecipeComponents_AFaultyDeclarationHalts(t *testing.T) {
	t.Parallel()

	const plaintext = "components-withheld-plaintext"
	for _, tc := range []struct {
		name, release string
		condition     error
		says, never   []string
	}{
		{
			name:      "a selector matching nothing",
			release:   "release-web-stale.yaml",
			condition: renderer.ErrComponentSelectorMatchedNothing(),
			says: []string{
				"recipe.yaml at .spec.components.web.selector",
				`node "product"`, `"components-product" components.web`, `selector "tier=frontend"`,
				`in no component: Deployment "product-web" with pod labels tier=web`,
			},
			never: []string{"product-back", "product-worker"},
		},
		{
			name:      "a component whose only workload an omits entry left out",
			release:   "release-back-left-out.yaml",
			condition: renderer.ErrComponentSelectorMatchedNothing(),
			says: []string{
				"recipe.yaml at .spec.components.back.selector", `"components-product" components.back`, `selector "tier=back"`,
			},
			never: []string{"in no component", "product-back"},
		},
		{
			name:      "a workload of the chart in no component, its own switched off",
			release:   "release-back-unmatched.yaml",
			condition: renderer.ErrWorkloadNotInOneComponent(),
			says: []string{
				`"components-product" components "web", "gateway", "worker"`,
				`in no component: Deployment "product-back" with pod labels tier=back`,
			},
			never: []string{"in several", "product-web", ".spec.components"},
		},
		{
			name:      "a workload the artifacts add in no component",
			release:   "release-stray.yaml",
			condition: renderer.ErrWorkloadNotInOneComponent(),
			says:      []string{`in no component: Deployment "product-stray" with pod labels tier=stray, team=payments`},
			never:     []string{"in several", "product-worker"},
		},
		{
			name:      "a workload in two components",
			release:   "release-shared.yaml",
			condition: renderer.ErrWorkloadNotInOneComponent(),
			says: []string{
				`in several components: Deployment "product-web", matched by components "web", "back", with pod labels tier=web`,
			},
			never: []string{"in no component"},
		},
		{
			name:      "a selector resolving to nothing",
			release:   "release-web-empty.yaml",
			condition: resolver.ErrRecipeComponentsMismatch(),
			says:      []string{`component "web"`, `its selector resolved to ""`, ".spec.components.web.selector", "recipe.yaml"},
		},
		{
			name:      "a selector resolving to something else",
			release:   "release-web-malformed.yaml",
			condition: resolver.ErrRecipeComponentsMismatch(),
			says:      []string{`component "web"`, `its selector resolved to "tier in web"`, ".spec.components.web.selector", "recipe.yaml"},
		},
		{
			name:      "a provider that does not sort what it renders",
			release:   "release-unsorted.yaml",
			condition: renderer.ErrUnsupportedComponents(),
			says:      []string{`provider does not support components ("compose", node "product")`, "remove the components key"},
		},
		{
			name:      "a workload in two components, one selected by a sensitive value",
			release:   "release-secret-shared.yaml",
			condition: renderer.ErrWorkloadNotInOneComponent(),
			says: []string{
				`matched by components "main", "other", with pod labels part=` + redact.Placeholder() + ", " +
					redact.Placeholder() + "=" + redact.Placeholder(),
			},
			never: []string{plaintext, "part=main", "tier"},
		},
		{
			name:      "a workload in no component, one label holding a sensitive value no selector names",
			release:   "release-secret-unnamed.yaml",
			condition: renderer.ErrComponentSelectorMatchedNothing(),
			says: []string{
				`selector "part=elsewhere"`,
				`in no component: Deployment "product" with pod labels part=` + redact.Placeholder() + ", tier=" + redact.Placeholder(),
			},
			never: []string{plaintext, "part=main"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, helmComponentsInput(tc.release))
			if !errors.Is(err, tc.condition) {
				t.Fatalf("%s: want %v, got %s", tc.release, tc.condition, cerrors.CauseChain(err))
			}
			chain := cerrors.CauseChain(err)
			for _, want := range tc.says {
				if !strings.Contains(chain, want) {
					t.Errorf("the halt does not carry %q:\n%s", want, chain)
				}
			}
			for _, unwanted := range tc.never {
				if strings.Contains(chain, unwanted) {
					t.Errorf("the halt carries %q:\n%s", unwanted, chain)
				}
			}
		})
	}
}

// TestHelmRecipeComponents_ASensitiveSelectorStillMatches builds the control of the
// sensitive cell above: the selector reads the sensitive value, and matches by it.
func TestHelmRecipeComponents_ASensitiveSelectorStillMatches(t *testing.T) {
	t.Parallel()
	got := emittedNames(t, pipelinetest.Build(t, helmComponentsInput("release-secret.yaml")).Artifacts)
	if want := []string{"Deployment/product"}; !slices.Equal(got, want) {
		t.Errorf("the build writes %v, want %v", got, want)
	}
}

// TestHelmRecipeComponents_SortingIsDeterministic builds the sorted Release
// repeatedly and requires byte-identical output.
func TestHelmRecipeComponents_SortingIsDeterministic(t *testing.T) {
	t.Parallel()
	pipelinetest.AssertDeterministic(t, helmComponentsInput("release-sorted.yaml"))
}

// componentsReportCatalog stages the catalog of the guest that sorts two fixed
// workloads, the guest beside its Plugin entity.
func componentsReportCatalog(t *testing.T) []string {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("..", "wasm", "testdata", "components-provider"))
	if err != nil {
		t.Fatalf("resolve guest source: %v", err)
	}
	return stageColocatedGuests(t, []string{"testdata/recipe-components-report/catalog"}, map[string]func() []byte{
		"provider/components-example": func() []byte {
			b, err := os.ReadFile(wasmfixture.EnsureLocalGuestBuilt(t, src, "components-provider.wasm"))
			if err != nil {
				t.Fatalf("read the built guest: %v", err)
			}
			return b
		},
	})
}

// TestRecipeComponents_ASelectorReadingASensitiveValueReachesTheProviderMarked reads
// the marks from the file the guest writes about the input it received. The second
// component reads a value nothing declares sensitive, so the mark is decided per
// component.
func TestRecipeComponents_ASelectorReadingASensitiveValueReachesTheProviderMarked(t *testing.T) {
	catalogPaths := componentsReportCatalog(t)
	t.Parallel()

	artifacts := pipelinetest.Build(t, pipelinetest.Input{
		ReleasePath:  "testdata/recipe-components-report/release-readable.yaml",
		CatalogPaths: catalogPaths,
	}).Artifacts
	for path, body := range artifacts {
		if !strings.HasSuffix(path, "received-components.txt") {
			continue
		}
		if want := "components[0] api sensitive=true\ncomponents[1] worker sensitive=false\n"; string(body) != want {
			t.Errorf("the provider received %q, want %q", body, want)
		}
		return
	}
	t.Fatalf("the provider wrote no account of what it received; files: %v", slices.Sorted(maps.Keys(artifacts)))
}

// TestRecipeComponents_AFeatureOfTheNodeIsHandedNone attaches a Feature rendered by
// the same provider as its host. Both write the workloads the guest renders, and only
// the host's render writes an account of components it received.
func TestRecipeComponents_AFeatureOfTheNodeIsHandedNone(t *testing.T) {
	catalogPaths := componentsReportCatalog(t)
	t.Parallel()

	artifacts := pipelinetest.Build(t, pipelinetest.Input{
		ReleasePath:  "testdata/recipe-components-report/release-attached.yaml",
		CatalogPaths: catalogPaths,
	}).Artifacts
	var written []string
	for path := range artifacts {
		written = append(written, filepath.Base(path))
	}
	slices.Sort(written)
	want := []string{
		"api.yaml", "product--twin--api.yaml", "product--twin--worker.yaml", "received-components.txt", "worker.yaml",
	}
	if !slices.Equal(written, want) {
		t.Errorf("the build writes %v, want %v", written, want)
	}
}

// TestRecipeComponents_AMalformedReportHalts builds one Release per way the guest
// can return a report that does not answer for the components it was handed. The
// Release of the test above is the control.
func TestRecipeComponents_AMalformedReportHalts(t *testing.T) {
	catalogPaths := componentsReportCatalog(t)
	t.Parallel()

	for _, tc := range []struct{ name, says string }{
		{"absent", "returned no component report"},
		{"short", "returned 1 matched counts"},
		{"negative", `returned a matched count of -1 for component "worker"`},
		{"missing-list", "returned a report without its shared list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, pipelinetest.Input{
				ReleasePath:  "testdata/recipe-components-report/release-" + tc.name + ".yaml",
				CatalogPaths: catalogPaths,
			})
			chain := cerrors.CauseChain(err)
			if !errors.Is(err, renderer.ErrComponentReportMismatch()) {
				t.Fatalf("want the report refused, got %s", chain)
			}
			for _, want := range []string{`node "product"`, `provider "components-example"`, "handed 2 components", tc.says} {
				if !strings.Contains(chain, want) {
					t.Errorf("the halt does not carry %q:\n%s", want, chain)
				}
			}
		})
	}
}
