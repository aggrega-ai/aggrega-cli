// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end proof of the terraform provider's rule for a values mapping whose
// output depends on a value an author declared sensitive. Every build runs the
// real pipeline and the real compiled Wasm guest against the fixture-local
// catalog under testdata/terraform-sensitive-mapping: a sign-in service whose
// api_key is declared sensitive and whose domain is not, and one consumer bound
// to it through three Recipes that differ only in what their mapping reads and
// how they bind it.

package compiler_test

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

const terraformSensitiveMappingDir = "testdata/terraform-sensitive-mapping/"

func terraformSensitiveMappingInput(release string) pipelinetest.Input {
	return pipelinetest.Input{
		ReleasePath:  terraformSensitiveMappingDir + release,
		CatalogPaths: []string{terraformSensitiveMappingDir + "catalog"},
	}
}

// terraformRoot returns the boundary's root configuration, failing when the
// build wrote none.
func terraformRoot(t *testing.T, artifacts map[string][]byte) string {
	t.Helper()
	for k, v := range artifacts {
		if strings.HasSuffix(k, "/aggrega.modules.tf") {
			return string(v)
		}
	}
	keys := make([]string, 0, len(artifacts))
	for k := range artifacts {
		keys = append(keys, k)
	}
	t.Fatalf("no root configuration among the artifacts: %v", keys)
	return ""
}

// TestTerraformSensitiveMappingRefusesALiteral builds the consumer whose mapping
// writes the declared-sensitive api_key into an object. The object is a literal
// the root configuration writes as it stands, so the build halts naming that
// module input, and not the input the mapping binds to one interpolation.
func TestTerraformSensitiveMappingRefusesALiteral(t *testing.T) {
	t.Parallel()
	_, err := pipelinetest.BuildE(t, terraformSensitiveMappingInput("release-object.yaml"))
	if err == nil {
		t.Fatal("a values mapping writing a declared-sensitive key into an object built cleanly")
	}
	findings := pipelinetest.Findings(err, plugincondition.ErrPluginValueNotRepresentable())
	if len(findings) != 1 {
		t.Fatalf("want one plugin-value-not-representable finding, got %d: %s", len(findings), cerrors.CauseChain(err))
	}
	msg := cerrors.CauseChain(findings[0])
	for _, want := range []string{"terraform-provider:", `"app"`, `module input "config"`, "declared sensitive", "root configuration"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the halt does not say %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, `"domain"`) {
		t.Errorf("the halt names the input bound to one interpolation: %s", msg)
	}
	chain := cerrors.CauseChain(err)
	for _, value := range []string{"module.idp", "LOGIN_API_KEY", "zq-placeholder-key"} {
		if strings.Contains(chain, value) {
			t.Errorf("the halt quotes %q: %s", value, chain)
		}
	}
}

// TestTerraformSensitiveMappingReadingNoSensitiveKeyBuilds builds the consumer
// whose mapping reads only the domain, which nothing declares sensitive, into the
// same object: the mapping is not marked, and the object reaches the root.
func TestTerraformSensitiveMappingReadingNoSensitiveKeyBuilds(t *testing.T) {
	t.Parallel()
	result := pipelinetest.Build(t, terraformSensitiveMappingInput("release-plain.yaml"))
	root := terraformRoot(t, result.Artifacts)
	if want := `config = {"environment":{"LOGIN_DOMAIN":"${module.idp.domain}"}}`; !strings.Contains(root, want) {
		t.Errorf("the root configuration does not carry %s:\n%s", want, root)
	}
}

// TestTerraformSensitiveMappingWholeInterpolationBuilds builds the consumer whose
// marked mapping binds the declared-sensitive api_key to a module input as one
// interpolation, which Terraform evaluates: the root carries the reference.
func TestTerraformSensitiveMappingWholeInterpolationBuilds(t *testing.T) {
	t.Parallel()
	result := pipelinetest.Build(t, terraformSensitiveMappingInput("release-whole.yaml"))
	root := terraformRoot(t, result.Artifacts)
	if want := `api_key = "${module.idp.api_key}"`; !strings.Contains(root, want) {
		t.Errorf("the root configuration does not carry %s:\n%s", want, root)
	}
}
