// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
)

const (
	validateCatalogDir = "testdata/validate/catalog"
	validateRecipePath = "testdata/validate/catalog/recipe/helm/service/1.0.0/recipe.yaml"
	validateCompPath   = "testdata/validate/catalog/component/example/compute/service/1.0.0/component.yaml"
	validateFRPath     = "testdata/validate/featurerecipe.yaml"
	validateBrokenPath = "testdata/validate/broken-recipe.yaml"

	validatePluginPath           = "testdata/validate/plugin.yaml"
	validatePluginBadTypePath    = "testdata/validate/plugin-bad-type.yaml"
	validatePluginBadScopePath   = "testdata/validate/plugin-overclaimed-scope.yaml"
	validatePluginMissingABIPath = "testdata/validate/plugin-missing-abi.yaml"
)

// TestValidateRecipeRendersInIsolation drives the full tiered path for a Recipe
// with no required credential or topology input: schema, shape, resolution, and
// a real isolated render through the embedded provider guest. It asserts the
// render emits the synthesized workload's artifacts. The wasm toolchain is
// present in this environment, so the render tier runs rather than skipping.
func TestValidateRecipeRendersInIsolation(t *testing.T) {
	var buf bytes.Buffer
	if err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validateRecipePath, "", []string{validateCatalogDir}, false, &buf); err != nil {
		t.Fatalf("dispatchValidate: %v", err)
	}
	got := buf.String()
	for _, want := range []string{
		"Kind:   Recipe",
		"Schema: valid",
		"Shape:  valid",
		"Resolution: valid",
		"Render: 2 artifact(s)",
		"kind: Service",
		"kind: Deployment",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\nfull output:\n%s", want, got)
		}
	}
}

// TestValidateRecipeDeterministic proves the report is byte-identical across
// two runs of the same input — the GitOps-diff guarantee the render tier rides
// on, surfaced through validate's own output.
func TestValidateRecipeDeterministic(t *testing.T) {
	t.Parallel()
	var a, b bytes.Buffer
	if err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validateRecipePath, "", []string{validateCatalogDir}, false, &a); err != nil {
		t.Fatalf("run 1: %v", err)
	}
	if err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validateRecipePath, "", []string{validateCatalogDir}, false, &b); err != nil {
		t.Fatalf("run 2: %v", err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Errorf("output differs between runs:\n--- run 1 ---\n%s\n--- run 2 ---\n%s", a.String(), b.String())
	}
}

// TestValidateComponentPillars checks a Component's schema and pillar structure
// (the render tiers do not apply: a Component alone has no workload to render).
func TestValidateComponentPillars(t *testing.T) {
	var buf bytes.Buffer
	if err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validateCompPath, "", []string{validateCatalogDir}, false, &buf); err != nil {
		t.Fatalf("dispatchValidate: %v", err)
	}
	got := buf.String()
	for _, want := range []string{"Kind:   Component", "Schema: valid", "Pillars: valid"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\nfull output:\n%s", want, got)
		}
	}
}

// TestValidateFeatureRecipeShape checks a standalone FeatureRecipe's schema and
// shape. A FeatureRecipe renders only when attached to a host component, so the
// render tiers are reported as skipped rather than attempted.
func TestValidateFeatureRecipeShape(t *testing.T) {
	var buf bytes.Buffer
	if err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validateFRPath, "", []string{validateCatalogDir}, false, &buf); err != nil {
		t.Fatalf("dispatchValidate: %v", err)
	}
	got := buf.String()
	for _, want := range []string{"Kind:   FeatureRecipe", "Schema: valid", "Shape:  valid", "Render: skipped"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\nfull output:\n%s", want, got)
		}
	}
}

// TestValidatePluginSchemaAndShape checks that a Plugin is a recognized
// single-entity target and reaches both tiers it has: the envelope gate and the
// shape check that refuses a well-known-annotation scope the provider's own
// contract does not render. It has no pillar surface and no render tier, so
// those must stay absent. It also proves the old refusal for an unrecognized
// single-entity kind no longer applies to a Plugin.
func TestValidatePluginSchemaAndShape(t *testing.T) {
	var buf bytes.Buffer
	if err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validatePluginPath, "", []string{validateCatalogDir}, false, &buf); err != nil {
		t.Fatalf("dispatchValidate: %v", err)
	}
	got := buf.String()
	for _, want := range []string{"Kind:   Plugin", "Schema: valid", "Shape:  valid"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\nfull output:\n%s", want, got)
		}
	}
	for _, absent := range []string{"Pillars:", "Resolution:", "Render:"} {
		if strings.Contains(got, absent) {
			t.Errorf("output unexpectedly contains %q (a Plugin has no such tier)\nfull output:\n%s", absent, got)
		}
	}
	if strings.Contains(got, "not a single-entity validation target") {
		t.Errorf("Plugin is still refused as a validation target\nfull output:\n%s", got)
	}
}

// TestValidatePluginBadTypeHaltsLoudly confirms an invalid pluginType enum value
// halts at the envelope gate with the recoverable sentinel.
func TestValidatePluginBadTypeHaltsLoudly(t *testing.T) {
	var buf bytes.Buffer
	err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validatePluginBadTypePath, "", []string{validateCatalogDir}, false, &buf)
	if err == nil {
		t.Fatalf("expected a schema error, got nil; output:\n%s", buf.String())
	}
	if !errors.Is(err, envelope.ErrEntityEnvelope()) {
		t.Errorf("error does not wrap ErrEntityEnvelope: %v", err)
	}
	if want := envelope.ErrEntityEnvelope().Error(); !strings.Contains(err.Error(), want) {
		t.Errorf("diagnostic does not carry the envelope condition's registered sentence %q: %v", want, err)
	}
}

// TestValidatePluginMissingRequiredHaltsLoudly confirms a Plugin missing a
// required spec field halts at the envelope gate with the recoverable sentinel.
func TestValidatePluginMissingRequiredHaltsLoudly(t *testing.T) {
	var buf bytes.Buffer
	err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validatePluginMissingABIPath, "", []string{validateCatalogDir}, false, &buf)
	if err == nil {
		t.Fatalf("expected a schema error, got nil; output:\n%s", buf.String())
	}
	if !errors.Is(err, envelope.ErrEntityEnvelope()) {
		t.Errorf("error does not wrap ErrEntityEnvelope: %v", err)
	}
}

// TestValidatePluginBinaryOnlyPass drives the binary-only plugin scope: a raw
// .wasm validated against a matching declared type. It asserts the deterministic
// report and a clean exit. The wasm toolchain is present in this environment, so
// the fixture builds rather than skipping.
func TestValidatePluginBinaryOnlyPass(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "parse-go.wasm")
	var buf bytes.Buffer
	if err := validatePluginBinary(context.Background(), pluginPath, "parser", "", &buf); err != nil {
		t.Fatalf("validatePluginBinary: %v", err)
	}
	got := buf.String()
	for _, want := range []string{"Declared type: parser", "Describe: valid", "Type: valid"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\nfull output:\n%s", want, got)
		}
	}
}

// TestValidatePluginBinaryOnlyTypeMismatchHaltsLoudly confirms a declared type
// that disagrees with the binary's describe() self-report halts with the
// plugin-type-mismatch sentinel.
func TestValidatePluginBinaryOnlyTypeMismatchHaltsLoudly(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "parse-go.wasm")
	var buf bytes.Buffer
	err := validatePluginBinary(context.Background(), pluginPath, "provider", "", &buf)
	if err == nil {
		t.Fatalf("expected a type-mismatch error, got nil; output:\n%s", buf.String())
	}
	if !errors.Is(err, wasm.ErrWasmPluginTypeMismatch()) {
		t.Errorf("error does not wrap ErrWasmPluginTypeMismatch: %v", err)
	}
}

// TestValidatePluginBinaryOnlyRequiresType confirms binary-only mode refuses to
// run without a declared type, since there is no entity to source one from.
func TestValidatePluginBinaryOnlyRequiresType(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "parse-go.wasm")
	var buf bytes.Buffer
	err := validatePluginBinary(context.Background(), pluginPath, "", "", &buf)
	if err == nil {
		t.Fatalf("expected a missing-type error, got nil; output:\n%s", buf.String())
	}
	if !strings.Contains(err.Error(), "--type") {
		t.Errorf("diagnostic does not name --type: %v", err)
	}
}

// TestValidatePluginFullModePass drives the full plugin scope: a Plugin entity
// cross-checked against its matching .wasm through the one publish validation
// door. It asserts the schema gate and the cross-check both report valid.
func TestValidatePluginFullModePass(t *testing.T) {
	_, entityPath, pluginPath, _ := writeAgreeingPlugin(t)
	var buf bytes.Buffer
	if err := validatePluginBinary(context.Background(), pluginPath, "", entityPath, &buf); err != nil {
		t.Fatalf("validatePluginBinary: %v", err)
	}
	got := buf.String()
	for _, want := range []string{"Kind:   Plugin", "Schema: valid", "Plugin: valid"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\nfull output:\n%s", want, got)
		}
	}
}

// TestValidatePluginFullModeTypeDisagreementHaltsLoudly confirms that a --type
// contradicting the entity's metadata.pluginType halts: a Plugin carries one
// declared type, so a second source in disagreement is an authoring error.
func TestValidatePluginFullModeTypeDisagreementHaltsLoudly(t *testing.T) {
	_, entityPath, pluginPath, _ := writeAgreeingPlugin(t)
	var buf bytes.Buffer
	err := validatePluginBinary(context.Background(), pluginPath, "provider", entityPath, &buf)
	if err == nil {
		t.Fatalf("expected a type-disagreement error, got nil; output:\n%s", buf.String())
	}
	if !strings.Contains(err.Error(), "disagrees with the entity's metadata.pluginType") {
		t.Errorf("diagnostic does not name the pluginType disagreement: %v", err)
	}
}

// TestValidatePluginFullModeNonPluginEntityHaltsLoudly confirms --plugin against
// a non-Plugin entity is refused before any cross-check: the flag cross-checks a
// Plugin surface, and a Component (or any other kind) has none.
func TestValidatePluginFullModeNonPluginEntityHaltsLoudly(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "parse-go.wasm")
	var buf bytes.Buffer
	err := validatePluginBinary(context.Background(), pluginPath, "", validateCompPath, &buf)
	if err == nil {
		t.Fatalf("expected a non-Plugin-entity error, got nil; output:\n%s", buf.String())
	}
	if !strings.Contains(err.Error(), "cross-checks a Plugin entity") {
		t.Errorf("diagnostic does not explain the Plugin-entity requirement: %v", err)
	}
}

// TestValidateTypeWithoutPluginGuard confirms --type on its own — with no
// --plugin — is refused at the command layer, so it never silently no-ops on a
// catalog-, release-, or entity-scoped run.
func TestValidateTypeWithoutPluginGuard(t *testing.T) {
	cmd := newValidateCmd()
	cmd.SetArgs([]string{"--type", "parser"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected a guard error for --type without --plugin, got nil")
	}
	if !strings.Contains(err.Error(), "--type applies only with --plugin") {
		t.Errorf("diagnostic does not explain the --type/--plugin coupling: %v", err)
	}
}

// TestValidatePluginReleaseMutuallyExclusiveGuard confirms --plugin and
// --release are refused together: they select different validation scopes.
func TestValidatePluginReleaseMutuallyExclusiveGuard(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "parse-go.wasm")
	cmd := newValidateCmd()
	cmd.SetArgs([]string{"--plugin", pluginPath, "--type", "parser", "--release", "some-release.yaml"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected a guard error for --plugin with --release, got nil")
	}
	if !strings.Contains(err.Error(), "mutually exclusive with --release") {
		t.Errorf("diagnostic does not explain the --plugin/--release exclusivity: %v", err)
	}
}

// TestValidateBrokenEntityHaltsLoudly confirms a schema violation halts at the
// envelope gate with the recoverable sentinel, before any catalog or render
// work.
func TestValidateBrokenEntityHaltsLoudly(t *testing.T) {
	var buf bytes.Buffer
	err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validateBrokenPath, "", []string{validateCatalogDir}, false, &buf)
	if err == nil {
		t.Fatalf("expected a schema error, got nil; output:\n%s", buf.String())
	}
	if !errors.Is(err, envelope.ErrEntityEnvelope()) {
		t.Errorf("error does not wrap ErrEntityEnvelope: %v", err)
	}
	if want := envelope.ErrEntityEnvelope().Error(); !strings.Contains(err.Error(), want) {
		t.Errorf("diagnostic does not carry the envelope condition's registered sentence %q: %v", want, err)
	}
}

// TestValidateImportKeyWhereNothingImportsHaltsLoudly drives a Recipe whose
// assertions map is written as one `$import:` through the single-entity command:
// the shipped validate fixture with that one change. The map holds no import
// form, so the document is refused under its own condition, naming the field,
// rather than read as one assertion named `$import` that never fails.
func TestValidateImportKeyWhereNothingImportsHaltsLoudly(t *testing.T) {
	fixture, err := os.ReadFile(validateRecipePath)
	if err != nil {
		t.Fatalf("read the validate Recipe fixture: %v", err)
	}
	const anchor = "  implements: example/compute/service\n"
	if strings.Count(string(fixture), anchor) != 1 {
		t.Fatalf("the validate Recipe fixture no longer writes %q once", anchor)
	}
	doc := strings.Replace(string(fixture), anchor,
		anchor+"  assertions:\n    $import: Guards#/mappings/Probe\n", 1)
	path := filepath.Join(t.TempDir(), "recipe.yaml")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatalf("write the Recipe: %v", err)
	}

	var buf bytes.Buffer
	err = dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), path, "", []string{validateCatalogDir}, false, &buf)
	if err == nil {
		t.Fatalf("a Recipe writing its assertions map as `$import:` was accepted; output:\n%s", buf.String())
	}
	if !errors.Is(err, envelope.ErrImportKeyWhereNothingImports()) {
		t.Fatalf("the refusal does not carry the import-key-where-nothing-imports condition: %v", err)
	}
	if !strings.Contains(err.Error(), "spec.assertions does not accept `$import:`") {
		t.Errorf("the refusal must name the field it refuses: %v", err)
	}
}

// TestValidatePluginOverclaimedAnnotationScopeHaltsLoudly drives the
// contradiction through the real single-entity command path. A provider
// declaring a well-known annotation on the synthesis path while declaring that
// it renders no synthesized input contradicts itself in one file, and the
// author checking that file before committing it must be told so — the same
// verdict a catalog walk over the same bytes reaches.
func TestValidatePluginOverclaimedAnnotationScopeHaltsLoudly(t *testing.T) {
	var buf bytes.Buffer
	err := dispatchValidate(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{}), validatePluginBadScopePath, "", []string{validateCatalogDir}, false, &buf)
	if err == nil {
		t.Fatal("a scope the provider's contract does not render was accepted")
	}
	if !errors.Is(err, types.ErrWellKnownAnnotationScope()) {
		t.Fatalf("rejection does not carry the halting condition: %v", err)
	}
	for _, want := range []string{"overclaimer", "aggrega.ai/image-registry", "contract.inputKinds.synthesized"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("rejection does not name %q: %v", want, err)
		}
	}
}
