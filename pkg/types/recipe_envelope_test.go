// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types_test

import (
	"encoding/json"
	"strings"
	"testing"

	schemas "github.com/aggrega-ai/aggrega-schemas"
	libschema "github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v3"

	jsonvalidator "github.com/aggrega-ai/aggrega-cli/pkg/validator/jsonschema"
)

// recipeEnvelopeValidator constructs a Validator over the shipped Recipe
// JSON Schema. Tests use the validator to assert envelope-level acceptance
// of the supported authoring shapes at workspace-load time.
//
// The schema is compiled into this test binary from a referenced variable,
// so a schema edit invalidates this package's cached result rather than
// serving a stale one.
func recipeEnvelopeValidator(t *testing.T) jsonvalidator.Validator {
	t.Helper()
	schema := &libschema.Schema{}
	if err := json.Unmarshal([]byte(schemas.RecipeV1beta1), schema); err != nil {
		t.Fatalf("unmarshal envelope schema: %v", err)
	}
	v, err := jsonvalidator.New(schema)
	if err != nil {
		t.Fatalf("build validator for envelope schema: %v", err)
	}
	return v
}

func featureRecipeEnvelopeValidator(t *testing.T) jsonvalidator.Validator {
	t.Helper()
	schema := &libschema.Schema{}
	if err := json.Unmarshal([]byte(schemas.FeatureRecipeV1beta1), schema); err != nil {
		t.Fatalf("unmarshal envelope schema: %v", err)
	}
	v, err := jsonvalidator.New(schema)
	if err != nil {
		t.Fatalf("build validator: %v", err)
	}
	return v
}

func yamlInstance(t *testing.T, src string) any {
	t.Helper()
	var raw any
	if err := yaml.Unmarshal([]byte(src), &raw); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	return normaliseYAML(raw)
}

func normaliseYAML(v any) any {
	switch val := v.(type) {
	case map[any]any:
		out := map[string]any{}
		for k, vv := range val {
			if ks, ok := k.(string); ok {
				out[ks] = normaliseYAML(vv)
			}
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, vv := range val {
			out[k] = normaliseYAML(vv)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, vv := range val {
			out[i] = normaliseYAML(vv)
		}
		return out
	default:
		return v
	}
}

// TestRecipeEnvelope_AcceptsInlineValuesMapping verifies the positive
// path: a Recipe with mode-1 inline valuesMapping passes envelope
// validation.
func TestRecipeEnvelope_AcceptsInlineValuesMapping(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: inline-recipe
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  source: ./chart
  valuesMapping: |
    image:
      tag: latest
  locals: {}
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) != 0 {
		t.Errorf("expected envelope acceptance of inline valuesMapping; got %d findings:\n  %v", len(rpt.Findings), rpt.Findings)
	}
}

// TestRecipeEnvelope_AcceptsImportValuesMapping verifies the positive
// path for mode-2 file import: a Recipe with valuesMapping: { $import:
// <path> } passes envelope validation.
func TestRecipeEnvelope_AcceptsImportValuesMapping(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: import-recipe
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  source: ./chart
  valuesMapping:
    $import: ./mappings/values.tmpl
  locals: {}
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) != 0 {
		t.Errorf("expected envelope acceptance of $import valuesMapping; got %d findings:\n  %v", len(rpt.Findings), rpt.Findings)
	}
}

// TestRecipeEnvelope_AcceptsWorkloadImport pins the positive path for
// the WorkloadTemplate mode 2 (file $import:).
func TestRecipeEnvelope_AcceptsWorkloadImport(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: workload-import
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  workload:
    $import: ./workload.yaml
  locals: {}
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) != 0 {
		t.Errorf("expected envelope acceptance of workload: {$import:}; got %d findings: %v", len(rpt.Findings), rpt.Findings)
	}
}

// TestRecipeEnvelope_RejectsWorkloadOCIImport pins the operator-decided
// Mode-3 envelope rejection: oci:// URLs are not supported at workload:.
// The schema's `not: pattern` constraint on the $import: string value
// surfaces the rejection at envelope load with a specific error
// rather than a generic file-not-found at consumption time.
func TestRecipeEnvelope_RejectsWorkloadOCIImport(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: workload-oci-import
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  workload:
    $import: oci://hub.aggrega.ai/aggrega/helpers@1.0.0#/workloads/Default
  locals: {}
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) == 0 {
		t.Fatalf("expected envelope rejection on oci:// URL at workload: site; got no findings")
	}
}

// TestRecipeEnvelope_RejectsValuesMappingOCIImport pins the envelope rejection of
// an oci:// URL at the valuesMapping $import site, the sibling of the workload
// rejection above. The control row differs only by a bare library reference, so
// the one finding is the `not` pattern on the $import string, not the field.
func TestRecipeEnvelope_RejectsValuesMappingOCIImport(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	const recipe = `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: values-mapping-import
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  source: ./chart
  valuesMapping:
    $import: IMPORT
  locals: {}
`
	cases := []struct {
		name     string
		imp      string
		findings int
	}{
		{"oci host rejected", "oci://hub.aggrega.ai/aggrega/helpers@1.0.0#/mappings/Default", 1},
		{"bare library reference accepted", "Helpers#/mappings/Default", 0},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(recipe, "IMPORT", tc.imp, 1)
			rpt, err := v.Validate(yamlInstance(t, src), nil)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if len(rpt.Findings) != tc.findings {
				t.Fatalf("findings = %d; want %d: %v", len(rpt.Findings), tc.findings, rpt.Findings)
			}
			if tc.findings == 1 {
				if got := rpt.Findings[0].FieldPath; !strings.Contains(got, "valuesMapping") {
					t.Errorf("finding location = %q; want it to name valuesMapping", got)
				}
				// The valuesMapping oneOf fails on its object arm; the cause is the
				// $import branch's not-pattern (branch[1]), not the type mismatch.
				if got := rpt.Findings[0].Message; !strings.Contains(got, "branch[1]: not:") {
					t.Errorf("finding cause = %q; want the $import branch's not-pattern constraint", got)
				}
			}
		})
	}
}

// TestRecipeEnvelope_RejectsArtifactsOCIImport pins the parallel Mode-3
// rejection for artifacts entries.
func TestRecipeEnvelope_RejectsArtifactsOCIImport(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: artifacts-oci-import
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  source: ./chart
  valuesMapping: |
    {}
  artifacts:
    policy.yaml:
      $import: oci://hub.aggrega.ai/aggrega/policies@1.0.0#/artifacts/Default
  locals: {}
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) == 0 {
		t.Fatalf("expected envelope rejection on oci:// URL at artifacts entry; got no findings")
	}
}

// TestRecipeEnvelope_AcceptsWorkloadBareNameLibraryImport pins that the envelope
// admits a bare-name WorkloadLibrary reference at workload: — the supported
// library-import mode `<Library>#/workloads/<entry>`. The host-bearing `oci://`
// form stays rejected (see TestRecipeEnvelope_RejectsWorkloadOCIImport); the
// bare-name identity form is the library surface a Recipe uses to factor a shared
// Workload template.
func TestRecipeEnvelope_AcceptsWorkloadBareNameLibraryImport(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: workload-bare-name-import
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  workload:
    $import: Helpers#/workloads/Default
  locals: {}
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) != 0 {
		t.Fatalf("expected a bare-name library import at workload: to be accepted; got findings: %v", rpt.Findings)
	}
}

// TestRecipeEnvelope_AcceptsArtifactsBareNameLibraryImport pins that the envelope
// admits a bare-name ArtifactLibrary reference at an artifacts entry — the
// supported library-import mode `<Library>#/artifacts/<entry>` (the entry names a
// bundle). The host-bearing `oci://` form stays rejected (see
// TestRecipeEnvelope_RejectsArtifactsOCIImport); the bare-name identity form is the
// library surface a Recipe uses to factor a shared artifact bundle.
func TestRecipeEnvelope_AcceptsArtifactsBareNameLibraryImport(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: artifacts-bare-name-import
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  source: ./chart
  valuesMapping: |
    {}
  artifacts:
    bundle:
      $import: Policies#/artifacts/Default
  locals: {}
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) != 0 {
		t.Fatalf("expected a bare-name library import at artifacts to be accepted; got findings: %v", rpt.Findings)
	}
}

// TestRecipeEnvelope_AcceptsAssertions pins the new spec.assertions:
// field — an OrderedMap of named Go template strings carrying Recipe-
// level implementation-invariant rules. Evaluated at Step 5b.
func TestRecipeEnvelope_AcceptsAssertions(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: bitnami/datastore/mariadb/k8s
  version: "1.0.0"
spec:
  capability: helm
  implements: core/datastore/mariadb:^1.0.0
  source:
    chart: oci://registry-1.docker.io/bitnamicharts/mariadb
    version: "20.0.0"
  valuesMapping: |
    {}
  locals: {}
  assertions:
    chart-replication-arm-incompatible: |
      {{- if and (eq .values.architecture "replication") (contains "arm" .infra.architecture) -}}
        {{- fail "Bitnami chart 20.x is incompatible with ARM replication" -}}
      {{- end -}}
    metrics-namespace-required: |
      {{- if and (eq .values.architecture "replication") .values.metrics.serviceMonitor.enabled -}}
        {{- if not .values.metrics.serviceMonitor.namespace -}}
          {{- fail "metrics.serviceMonitor.namespace required" -}}
        {{- end -}}
      {{- end -}}
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) != 0 {
		t.Errorf("expected acceptance of named assertions; got %d findings: %v",
			len(rpt.Findings), rpt.Findings)
	}
}

// TestRecipeEnvelope_RejectsNonStringAssertionValue pins the
// additionalProperties: { type: string } constraint on Recipe assertions.
func TestRecipeEnvelope_RejectsNonStringAssertionValue(t *testing.T) {
	t.Parallel()
	v := recipeEnvelopeValidator(t)

	src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: bitnami/datastore/mariadb/k8s
  version: "1.0.0"
spec:
  capability: helm
  implements: core/datastore/mariadb:^1.0.0
  source:
    chart: oci://registry-1.docker.io/bitnamicharts/mariadb
    version: "20.0.0"
  valuesMapping: |
    {}
  locals: {}
  assertions:
    bad-rule:
      nested: object
`
	rpt, err := v.Validate(yamlInstance(t, src), nil)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(rpt.Findings) == 0 {
		t.Fatalf("expected envelope rejection on non-string assertion value; got no findings")
	}
}

// TestRecipeEnvelope_RejectsArtifactKeyOutsideFilenameAlphabet pins the
// propertyNames constraint on spec.artifacts. The key names the entry's
// output, so it is bounded to a single filename: a path separator would make
// one key name a path rather than a file, and a leading dot would admit the
// parent-directory segment, which names a location outside the output
// directory.
//
// The assertion names the keyword and the offending key rather than counting
// findings, because a document can fail envelope validation for reasons that
// have nothing to do with its artifact keys — and a test satisfied by any
// finding at all would keep passing after the constraint was removed.
func TestRecipeEnvelope_RejectsArtifactKeyOutsideFilenameAlphabet(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		key  string
	}{
		{"path separator", "nested/policy.yaml"},
		{"leading dot", ".hidden.yaml"},
		{"parent directory", ".."},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			v := recipeEnvelopeValidator(t)

			src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: artifact-key-alphabet
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  source: ./chart
  valuesMapping: |
    {}
  artifacts:
    "` + tc.key + `": |
      apiVersion: v1
      kind: ConfigMap
  locals: {}
`
			rpt, err := v.Validate(yamlInstance(t, src), nil)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			var named bool
			for _, f := range rpt.Findings {
				if f.Keyword == "propertyNames" && strings.Contains(f.Message, tc.key) {
					named = true
				}
			}
			if !named {
				t.Fatalf("expected a propertyNames finding naming the artifact key %q; got %d findings: %v",
					tc.key, len(rpt.Findings), rpt.Findings)
			}
		})
	}
}

// TestRecipeEnvelope_AcceptsArtifactKeyInFilenameAlphabet is the acceptance
// half of the constraint above, and it is not decoration: a rejection-only
// test is satisfied by a pattern that matches nothing, so a pattern that
// over-constrained the alphabet — refusing the extensions artifact keys
// conventionally carry — would pass the rejection arm and be caught only here.
func TestRecipeEnvelope_AcceptsArtifactKeyInFilenameAlphabet(t *testing.T) {
	t.Parallel()

	keys := []string{
		"main.tf",
		"template.yaml",
		"serviceaccount.yaml",
		"a",
		"with-hyphen.yaml",
		"with_underscore.yaml",
	}

	for _, key := range keys {
		key := key
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			v := recipeEnvelopeValidator(t)

			src := `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: artifact-key-alphabet
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  source: ./chart
  valuesMapping: |
    {}
  artifacts:
    "` + key + `": |
      apiVersion: v1
      kind: ConfigMap
  locals: {}
`
			rpt, err := v.Validate(yamlInstance(t, src), nil)
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if len(rpt.Findings) != 0 {
				t.Fatalf("expected the artifact key %q to be admitted; got %d findings: %v",
					key, len(rpt.Findings), rpt.Findings)
			}
		})
	}
}
