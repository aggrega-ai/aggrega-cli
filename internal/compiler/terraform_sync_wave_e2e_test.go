// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end proof that a Release boundary's declared sync wave orders the
// module blocks of the Terraform root configuration it assembles into, and that a
// build declaring no wave emits no dependency.

package compiler_test

import (
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
)

const (
	terraformSyncWaveDir    = "testdata/terraform-sync-wave/"
	terraformSyncWaveGolden = terraformSyncWaveDir + "golden/no-wave-modules.tf"
)

// terraformSyncWaveRoot compiles one of the fixture's Releases and returns the
// root configuration its two boundaries collapse into.
func terraformSyncWaveRoot(t *testing.T, release string) []byte {
	t.Helper()
	result := pipelinetest.Build(t, pipelinetest.Input{
		ReleasePath:  terraformSyncWaveDir + release,
		CatalogPaths: []string{terraformSyncWaveDir + "catalog"},
	})
	return []byte(terraformRoot(t, result.Artifacts))
}

// terraformModuleDependsOn parses the root configuration and returns, per module
// block, the module names its depends_on lists in written order; a block without
// the attribute maps to nil. Parsing rather than searching the text is what says
// which block an attribute belongs to.
func terraformModuleDependsOn(t *testing.T, src []byte) map[string][]string {
	t.Helper()
	file, diags := hclsyntax.ParseConfig(src, "aggrega.modules.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("the root configuration does not parse: %s\n%s", diags.Error(), src)
	}
	out := map[string][]string{}
	for _, block := range file.Body.(*hclsyntax.Body).Blocks {
		if block.Type != "module" || len(block.Labels) != 1 {
			continue
		}
		var deps []string
		if attr, ok := block.Body.Attributes["depends_on"]; ok {
			tuple, ok := attr.Expr.(*hclsyntax.TupleConsExpr)
			if !ok {
				t.Fatalf("module %q depends_on is not a list", block.Labels[0])
			}
			for _, item := range tuple.Exprs {
				traversal, diags := hcl.AbsTraversalForExpr(item)
				if diags.HasErrors() || len(traversal) != 2 || traversal.RootName() != "module" {
					t.Fatalf("module %q depends_on entry is not a module reference", block.Labels[0])
				}
				deps = append(deps, traversal[1].(hcl.TraverseAttr).Name)
			}
		}
		out[block.Labels[0]] = deps
	}
	return out
}

// TestTerraformSyncWaveOrdersModuleBlocksEndToEnd builds a Release whose two
// boundaries share a directory at waves -1 and 4 and asserts the later wave's
// module block waits on exactly the earlier one, in the form the assembler's own
// unit test pins. The waves are non-contiguous and the lower one negative, so the
// ordering follows the declared values and not a count from zero.
func TestTerraformSyncWaveOrdersModuleBlocksEndToEnd(t *testing.T) {
	t.Parallel()
	raw := terraformSyncWaveRoot(t, "release.yaml")
	deps := terraformModuleDependsOn(t, raw)

	for _, id := range []string{"network", "store"} {
		if _, ok := deps[id]; !ok {
			t.Fatalf("module %q missing from the root configuration:\n%s", id, raw)
		}
	}
	if len(deps["network"]) != 0 {
		t.Errorf("the lowest wave must name nothing; network's depends_on = %v\n%s", deps["network"], raw)
	}
	if got := deps["store"]; len(got) != 1 || got[0] != "network" {
		t.Errorf("store's depends_on = %v, want [network]\n%s", got, raw)
	}
	want := "module \"store\" {\n  source = \"./modules/store\"\n\n  depends_on = [module.network]\n}\n"
	if !strings.Contains(string(raw), want) {
		t.Errorf("the store block is not in the assembler's wire form; want\n%s\ngot:\n%s", want, raw)
	}
}

// TestTerraformSyncWaveNoWaveBuildIsByteIdenticalToTheGolden compares the root
// configuration of the Release declaring no wave with the committed golden, so the
// inert-when-unused claim is checked against bytes and not against the same
// build's output. The wave-declaring build must differ from the golden, or the
// comparison could not tell the ordering from its absence.
func TestTerraformSyncWaveNoWaveBuildIsByteIdenticalToTheGolden(t *testing.T) {
	t.Parallel()
	plain := terraformSyncWaveRoot(t, "release-no-wave.yaml")
	armCompareGolden(t, terraformSyncWaveGolden, plain)
	if os.Getenv("AGGREGA_UPDATE_GOLDENS") == "1" {
		return
	}
	for id, deps := range terraformModuleDependsOn(t, plain) {
		if len(deps) != 0 {
			t.Errorf("a build declaring no wave emitted depends_on for %q: %v", id, deps)
		}
	}
	if waved := terraformSyncWaveRoot(t, "release.yaml"); string(waved) == string(plain) {
		t.Fatal("the wave-declaring build matches the no-wave build, so the comparison cannot detect the ordering")
	}
}
