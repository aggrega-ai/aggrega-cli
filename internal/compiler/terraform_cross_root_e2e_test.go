// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end proof of the terraform provider's rule for a module input that reads
// a module its root configuration does not declare. Every build runs the real
// pipeline and the real compiled Wasm guest against the fixture-local catalog
// under testdata/terraform-cross-root: a sign-in service providing one output as
// a module reference and one as a literal, and a consumer injecting one of them.

package compiler_test

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

const terraformCrossRootDir = "testdata/terraform-cross-root/"

func terraformCrossRootInput(release string) pipelinetest.Input {
	return pipelinetest.Input{
		ReleasePath:  terraformCrossRootDir + release,
		CatalogPaths: []string{terraformCrossRootDir + "catalog"},
	}
}

// TestTerraformCrossRootRefusesAReferenceToAModuleAnotherRootDeclares builds the
// consumer into a directory of its own, injecting the producer's module
// reference: the producer's module is declared in the other directory's root.
func TestTerraformCrossRootRefusesAReferenceToAModuleAnotherRootDeclares(t *testing.T) {
	t.Parallel()
	_, err := pipelinetest.BuildE(t, terraformCrossRootInput("release-two-url.yaml"))
	if err == nil {
		t.Fatal("a reference to a module the root does not declare built cleanly")
	}
	findings := pipelinetest.Findings(err, plugincondition.ErrPluginRequiredInputUnresolved())
	if len(findings) != 1 {
		t.Fatalf("want one plugin-required-input-unresolved finding, got %d: %s", len(findings), cerrors.CauseChain(err))
	}
	msg := cerrors.CauseChain(findings[0])
	for _, want := range []string{"terraform-provider:", `"app"`, `module input "config"`, "module.idp.oidc_discovery_url", "app -> idp", "another root configuration"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the halt does not say %q: %s", want, msg)
		}
	}
	t.Logf("halt: %s", msg)
}

// TestTerraformCrossRootOneDirectoryBuilds builds both components into one
// directory: the root declares the producer's module beside the reference.
func TestTerraformCrossRootOneDirectoryBuilds(t *testing.T) {
	t.Parallel()
	result := pipelinetest.Build(t, terraformCrossRootInput("release-one-url.yaml"))
	root := terraformRoot(t, result.Artifacts)
	for _, want := range []string{`module "idp"`, `${module.idp.oidc_discovery_url}`} {
		if !strings.Contains(root, want) {
			t.Errorf("the root configuration does not carry %s:\n%s", want, root)
		}
	}
}

// TestTerraformCrossRootLiteralAcrossRootsBuilds builds the consumer into its own
// directory injecting only the producer's literal output: nothing in it names a
// module, so the root carries the literal.
func TestTerraformCrossRootLiteralAcrossRootsBuilds(t *testing.T) {
	t.Parallel()
	result := pipelinetest.Build(t, terraformCrossRootInput("release-two-endpoint.yaml"))
	found := false
	for k, v := range result.Artifacts {
		if strings.HasSuffix(k, "/main/terraform/aggrega.modules.tf") || strings.HasSuffix(k, "main/aggrega.modules.tf") {
			found = true
			if !strings.Contains(string(v), "https://login.example.com") {
				t.Errorf("the root configuration does not carry the literal:\n%s", v)
			}
		}
	}
	if !found {
		t.Fatalf("no root configuration for the consumer's directory among the artifacts")
	}
}

// TestTerraformCrossRootRefusesAReferenceDeliveredThroughInject builds the
// consumer that receives the producer's module reference through the inject
// block of its connection, across two directories: one halt, naming the input
// the consumer's Recipe wrote the entry into.
func TestTerraformCrossRootRefusesAReferenceDeliveredThroughInject(t *testing.T) {
	t.Parallel()
	_, err := pipelinetest.BuildE(t, terraformCrossRootInput("release-two-inject.yaml"))
	if err == nil {
		t.Fatal("an injected reference to a module the root does not declare built cleanly")
	}
	findings := pipelinetest.Findings(err, plugincondition.ErrPluginRequiredInputUnresolved())
	if len(findings) != 1 {
		t.Fatalf("want one plugin-required-input-unresolved finding, got %d: %s", len(findings), cerrors.CauseChain(err))
	}
	msg := cerrors.CauseChain(findings[0])
	for _, want := range []string{`component "app"`, `module input "config"`, "module.idp.oidc_discovery_url", "app -> idp"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the halt does not say %q: %s", want, msg)
		}
	}
}
