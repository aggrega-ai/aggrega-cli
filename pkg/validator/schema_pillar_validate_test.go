// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validator

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/compactform"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"go.yaml.in/yaml/v3"
)

// parseSchemaBody hydrates a YAML source into the yaml.Node shape that
// ValidateSchemaPillars receives from the catalog loader — the inner
// content of a `spec.schema:` field, not a top-level DocumentNode. The
// helper unwraps the DocumentNode that yaml.Unmarshal produces so the
// test input mirrors what the unmarshaller stores on FeatureSpec.Schema /
// ComponentSpec.Schema in production.
func parseSchemaBody(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatalf("test setup: yaml.Unmarshal: %v", err)
	}
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		return doc.Content[0]
	}
	return &doc
}

// TestValidateSchemaPillars_NilNode covers the nil-pointer boundary —
// the function must not panic when called with a nil node.
func TestValidateSchemaPillars_NilNode(t *testing.T) {
	if err := ValidateSchemaPillars("Component", "core/x", "fixtures/x.yaml", "", nil, nil); err != nil {
		t.Fatalf("nil node should pass; got %v", err)
	}
}

// TestValidateSchemaPillars_SchemaLess covers the zero-value yaml.Node
// case — an entity that omits spec.schema entirely. Legitimate authoring;
// the validator must skip without error.
func TestValidateSchemaPillars_SchemaLess(t *testing.T) {
	var n yaml.Node // Kind == 0
	if err := ValidateSchemaPillars("Component", "core/x", "fixtures/x.yaml", "", &n, nil); err != nil {
		t.Fatalf("schema-less entity should pass; got %v", err)
	}
}

// TestValidateSchemaPillars_RejectsBlockScalarString rejects an entity whose
// spec.schema is authored as a YAML block-scalar string rather than a
// mapping of pillars. The error message must point at the file, the
// canonical pillar set, and the compact-form authoring doc so a fresh
// author has a direction to investigate.
func TestValidateSchemaPillars_RejectsBlockScalarString(t *testing.T) {
	scalar := &yaml.Node{
		Kind:  yaml.ScalarNode,
		Value: "values: { port: int, default: 8080 }",
		Line:  10,
	}
	err := ValidateSchemaPillars("Component", "core/scalar-schema", "fixtures/scalar.yaml", "", scalar, nil)
	if err == nil {
		t.Fatal("expected rejection for scalar schema; got nil")
	}
	msg := err.Error()
	for _, want := range []string{
		"core/scalar-schema",
		"YAML map of pillars",
		"values / infra / provides",
		"compact-form-authoring.md",
		"fixtures/scalar.yaml",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error should mention %q; got: %s", want, msg)
		}
	}
}

// TestValidateSchemaPillars_RejectsUnknownPillarKey rejects a top-level
// key that isn't one of {values, infra, provides}. The error must name
// the offending key and enumerate the allowed pillar set.
func TestValidateSchemaPillars_RejectsUnknownPillarKey(t *testing.T) {
	node := parseSchemaBody(t, `parameter:
  scrapePath: { type: string, default: "/metrics" }
`)
	err := ValidateSchemaPillars("Feature", "core/prom-exporter", "fixtures/prom.yaml", "", node, nil)
	if err == nil {
		t.Fatal("expected rejection for unknown pillar key 'parameter'; got nil")
	}
	msg := err.Error()
	for _, want := range []string{
		"core/prom-exporter",
		`"parameter"`,
		"allowed: values, infra, provides",
		"fixtures/prom.yaml",
		"data-pillars.md",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error should mention %q; got: %s", want, msg)
		}
	}
}

// TestValidateSchemaPillars_RejectsPropertiesAtTopLevel catches the
// authoring mistake where someone writes JSON Schema YAML directly under
// spec.schema without wrapping it in a pillar. `properties:` at the top
// level is invalid — pillars are required.
func TestValidateSchemaPillars_RejectsPropertiesAtTopLevel(t *testing.T) {
	node := parseSchemaBody(t, `properties:
  port: { type: integer }
`)
	err := ValidateSchemaPillars("Component", "core/wrong", "fixtures/wrong.yaml", "", node, nil)
	if err == nil {
		t.Fatal("expected rejection for 'properties' at top level; got nil")
	}
	if !strings.Contains(err.Error(), `"properties"`) {
		t.Errorf("error should name the offending key; got: %v", err)
	}
}

// TestValidateSchemaPillars_RejectsCompactformError surfaces a pillar
// body that compactform.Compile rejects. We use `min:` on `type: object`
// to drive the ErrConstraintTypeMismatch path. Bodies whose syntax does
// not surface as a compactform error at this layer are caught downstream
// by JSON Schema 2020-12 metaschema validation when the catalog consumer
// eventually parses them; load-time coverage here pins the wiring
// between the validator and compactform so the layer stays connected.
func TestValidateSchemaPillars_RejectsCompactformError(t *testing.T) {
	node := parseSchemaBody(t, `values:
  port: { type: object, min: 5 }
`)
	err := ValidateSchemaPillars("Component", "core/bad-body", "fixtures/bad-body.yaml", "", node, nil)
	if err == nil {
		t.Fatal("expected rejection for 'min' on type: object; got nil")
	}
	msg := err.Error()
	for _, want := range []string{
		"core/bad-body",
		"spec.schema.values",
		"fixtures/bad-body.yaml",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error should mention %q; got: %s", want, msg)
		}
	}
}

// TestValidateSchemaPillars_AcceptsInferredForm covers the canonical
// authoring pattern: pillar keys, inferred-form property declarations,
// no `properties:` wrapper. This is what migrated fixtures use.
func TestValidateSchemaPillars_AcceptsInferredForm(t *testing.T) {
	node := parseSchemaBody(t, `values:
  port: { type: integer, default: 8080 }
provides:
  host: { type: string, required: true }
  service_port: { type: string, required: true }
`)
	if err := ValidateSchemaPillars("Component", "core/api", "fixtures/api.yaml", "", node, nil); err != nil {
		t.Errorf("valid inferred-form schema should pass; got: %v", err)
	}
}

// TestValidateSchemaPillars_AcceptsExplicitForm covers the alternative
// authoring path — explicit `type: object` + `properties:` enumeration.
// Valid per vocabulary/compact-form-authoring.md; the validator accepts
// both forms.
func TestValidateSchemaPillars_AcceptsExplicitForm(t *testing.T) {
	node := parseSchemaBody(t, `values:
  type: object
  properties:
    port: { type: integer, default: 8080 }
  additionalProperties: false
`)
	if err := ValidateSchemaPillars("Feature", "core/x", "fixtures/x.yaml", "", node, nil); err != nil {
		t.Errorf("valid explicit-form schema should pass; got: %v", err)
	}
}

// TestValidateSchemaPillars_AcceptsAllThreePillars confirms that the
// canonical pillar keys (values, infra, provides) are accepted
// simultaneously.
func TestValidateSchemaPillars_AcceptsAllThreePillars(t *testing.T) {
	node := parseSchemaBody(t, `values:
  database: { type: string, default: "app" }
infra:
  replicas: { type: integer, default: 1 }
provides:
  host: { type: string, required: true }
`)
	if err := ValidateSchemaPillars("Component", "core/db", "fixtures/db.yaml", "", node, nil); err != nil {
		t.Errorf("three-pillar schema should pass; got: %v", err)
	}
}

// TestValidateSchemaPillars_AcceptsSensitiveLeafInEveryPillar pins that a
// leaf declared `sensitive: true` clears the catalog-load gate on all three
// free-form pillars. Without this the keyword would compile in isolation and
// still be unauthorable, because this gate compiles each pillar body and a
// key it does not recognise halts the load.
func TestValidateSchemaPillars_AcceptsSensitiveLeafInEveryPillar(t *testing.T) {
	node := parseSchemaBody(t, `values:
  admin_password: { type: string, sensitive: true }
infra:
  backup_token: { type: string, sensitive: true }
provides:
  dsn: { type: string, sensitive: true }
  host: { type: string }
`)
	if err := ValidateSchemaPillars("Component", "core/db", "fixtures/db.yaml", "", node, nil); err != nil {
		t.Errorf("a leaf declared sensitive should pass the pillar gate; got: %v", err)
	}
}

// TestValidateSchemaPillars_RejectsSequenceAtRoot rejects a YAML sequence
// at spec.schema. Mappings are required; sequences (and any other non-
// mapping node kind) must surface a shape-check error naming the actual
// node kind so the author knows what to change.
func TestValidateSchemaPillars_RejectsSequenceAtRoot(t *testing.T) {
	node := parseSchemaBody(t, `- values
- provides
`)
	err := ValidateSchemaPillars("Component", "core/x", "fixtures/x.yaml", "", node, nil)
	if err == nil {
		t.Fatal("expected rejection for sequence at root; got nil")
	}
	if !strings.Contains(err.Error(), "YAML map of pillars") {
		t.Errorf("error should call out the map requirement; got: %v", err)
	}
	if !strings.Contains(err.Error(), "sequence") {
		t.Errorf("error should name the actual node kind 'sequence'; got: %v", err)
	}
}

// pillarsPhraseIn reports whether text carries the slash-separated rendering of
// pillars, in order.
func pillarsPhraseIn(text string, pillars []string) bool {
	return strings.Contains(text, renderSchemaPillars(pillars, " / "))
}

// pillarsListIn reports whether text carries the comma-separated rendering of
// pillars, in order.
func pillarsListIn(text string, pillars []string) bool {
	return strings.Contains(text, renderSchemaPillars(pillars, ", "))
}

// markdownSection returns the body of the heading-level-three section of page
// whose heading is heading, up to the next heading of that level.
func markdownSection(t *testing.T, page, heading string) string {
	t.Helper()
	_, rest, ok := strings.Cut(page, "\n### "+heading+"\n")
	if !ok {
		t.Fatalf("the page has no section %q", heading)
	}
	body, _, _ := strings.Cut(rest, "\n### ")
	return body
}

// schemaFieldDescription reads the description of spec.schema in the published
// entity schema file.
func schemaFieldDescription(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var doc struct {
		Properties struct {
			Spec struct {
				Properties struct {
					Schema struct {
						Description string `json:"description"`
					} `json:"schema"`
				} `json:"properties"`
			} `json:"spec"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	if doc.Properties.Spec.Properties.Schema.Description == "" {
		t.Fatalf("%s carries no spec.schema description at properties.spec.properties.schema", path)
	}
	return doc.Properties.Spec.Properties.Schema.Description
}

// TestSchemaPillarSetIsStatedOnceAndCompared holds the pillar set to its one
// declaration: both diagnostics are rendered from it, and the published pages
// and the two entity schemas' descriptions carry its rendering.
func TestSchemaPillarSetIsStatedOnceAndCompared(t *testing.T) {
	declared := schemaPillars

	scalar := &yaml.Node{Kind: yaml.ScalarNode, Value: "x", Line: 3}
	shape := ValidateSchemaPillars("Component", "core/x", "fixtures/x.yaml", "", scalar, nil)
	if shape == nil || !pillarsPhraseIn(shape.Error(), declared) {
		t.Errorf("the mapping-shape diagnostic must carry %q; got: %v", renderSchemaPillars(declared, " / "), shape)
	}
	unknown := ValidateSchemaPillars("Feature", "core/x", "fixtures/x.yaml", "", parseSchemaBody(t, "parameter: {}\n"), nil)
	if unknown == nil || !pillarsListIn(unknown.Error(), declared) {
		t.Errorf("the unknown-pillar diagnostic must carry %q; got: %v", renderSchemaPillars(declared, ", "), unknown)
	}

	pillarsPage, err := os.ReadFile(wasmtest.SiblingPath(t, "aggrega-docs", "language-reference", "vocabulary", "data-pillars.md"))
	if err != nil {
		t.Fatal(err)
	}
	haltsPage, err := os.ReadFile(wasmtest.SiblingPath(t, "aggrega-docs", "language-reference", "errors", "fatal-halts.md"))
	if err != nil {
		t.Fatal(err)
	}
	entry := markdownSection(t, string(haltsPage), "A schema block names a key that is not a data pillar")
	surfaces := map[string]string{
		"data-pillars.md":               string(pillarsPage),
		"fatal-halts.md unknown-pillar": entry,
		"component schema spec.schema":  schemaFieldDescription(t, wasmtest.SiblingPath(t, "aggrega-schemas", "json", "component-v1beta1.schema.json")),
		"feature schema spec.schema":    schemaFieldDescription(t, wasmtest.SiblingPath(t, "aggrega-schemas", "json", "feature-v1beta1.schema.json")),
	}
	for name, text := range surfaces {
		if !pillarsPhraseIn(text, declared) {
			t.Errorf("%s must carry %q", name, renderSchemaPillars(declared, " / "))
		}
	}
	if !pillarsListIn(entry, declared) {
		t.Errorf("the fatal-halts.md unknown-pillar entry must carry the diagnostic's %q", renderSchemaPillars(declared, ", "))
	}

	// A planted fourth pillar in a copy of the declaration: every comparison
	// above must fail against it, or the comparison cannot fail at all.
	planted := append(append([]string{}, declared...), "extras")
	if pillarsPhraseIn(shape.Error(), planted) || pillarsListIn(unknown.Error(), planted) {
		t.Error("a diagnostic carries a fourth pillar the declaration does not")
	}
	for name, text := range surfaces {
		if pillarsPhraseIn(text, planted) {
			t.Errorf("%s matched a planted fourth pillar; the comparison cannot fail", name)
		}
	}
}

// TestPillarBodyCompileFailureRaisesItsOwnCondition holds a pillar body that
// does not compile to its own registered condition, with the compiler's own
// identity still beneath it.
func TestPillarBodyCompileFailureRaisesItsOwnCondition(t *testing.T) {
	node := parseSchemaBody(t, `values:
  port: { type: object, min: 5 }
`)
	err := ValidateSchemaPillars("Component", "core/bad-body", "fixtures/bad-body.yaml", "", node, nil)
	if err == nil {
		t.Fatal("expected a refusal for a pillar body that does not compile; got nil")
	}
	if !errors.Is(err, ErrSchemaPillarBodyCompile()) {
		t.Errorf("a pillar body that fails to compile must raise ErrSchemaPillarBodyCompile; got: %v", err)
	}
	if !errors.Is(err, compactform.ErrConstraintTypeMismatch()) {
		t.Errorf("compactform's own identity must stay beneath the condition; got: %v", err)
	}
}

// TestPillarBodyCompileFailureStatesTheCompactFormFailureOnce holds the one-line
// form of the refusal, which a surface reporting the failure as a sentence prints,
// to stating the compact-form failure once: the chain beneath the refusal already
// carries it, so a refusal sentence repeating it would print it twice.
func TestPillarBodyCompileFailureStatesTheCompactFormFailureOnce(t *testing.T) {
	node := parseSchemaBody(t, `values:
  port: { type: object, min: 5 }
`)
	err := ValidateSchemaPillars("Component", "core/bad-body", "fixtures/bad-body.yaml", "", node, nil)
	if err == nil {
		t.Fatal("expected a refusal for a pillar body that does not compile; got nil")
	}
	var compileErr *compactform.CompileError
	if !errors.As(err, &compileErr) {
		t.Fatalf("the compact-form failure must stay in the chain; got: %v", err)
	}
	failure := compileErr.Error()
	chain := cerrors.CauseChain(err)
	if n := strings.Count(chain, failure); n != 1 {
		t.Errorf("the one-line refusal states the compact-form failure %d times, want once:\n%s", n, chain)
	}
	if !strings.Contains(chain, "spec.schema.values body failed to compile to JSON Schema 2020-12") {
		t.Errorf("the one-line refusal must name the pillar whose body failed; got:\n%s", chain)
	}
}

// TestSpecSchemaDescriptionStatesModeThreePosition pins that the spec.schema
// description of the Component and Feature schemas says a cross-document
// reference is written inside a single pillar and not at spec.schema, the
// position the validator admits, as the file-replacement mode states both of
// its positions.
func TestSpecSchemaDescriptionStatesModeThreePosition(t *testing.T) {
	for name, file := range map[string]string{
		"component": "component-v1beta1.schema.json",
		"feature":   "feature-v1beta1.schema.json",
	} {
		t.Run(name, func(t *testing.T) {
			desc := schemaFieldDescription(t, wasmtest.SiblingPath(t, "aggrega-schemas", "json", file))
			_, modeThree, ok := strings.Cut(desc, "(3) ")
			if !ok {
				t.Fatalf("the %s spec.schema description has no mode 3: %q", name, desc)
			}
			modeThree, _, _ = strings.Cut(modeThree, "(4) ")
			modeThree, _, _ = strings.Cut(modeThree, "The companion fields")
			if !strings.Contains(modeThree, "inside a single pillar") || !strings.Contains(modeThree, "not at spec.schema") {
				t.Errorf("mode 3 must state it is written inside a single pillar and not at spec.schema; got: %q", modeThree)
			}
		})
	}
}

// TestSpecSchemaRefAtBlockPositionIsRefusedNamingItsPosition pins the halt a
// cross-document reference written at spec.schema meets: the unknown-pillar
// condition, naming the key and the position it was written at.
func TestSpecSchemaRefAtBlockPositionIsRefusedNamingItsPosition(t *testing.T) {
	err := ValidateSchemaPillars("Component", "core/x", "fixtures/x.yaml", "",
		parseSchemaBody(t, "$ref: Lib#/schemas/shape\n"), nil)
	if err == nil {
		t.Fatal("a $ref written at spec.schema must be refused; got nil")
	}
	if !errors.Is(err, ErrUnknownSchemaPillar()) {
		t.Fatalf("the refusal must carry the unknown-pillar condition; got: %v", err)
	}
	var ce *cerrors.CompilerError
	if !errors.As(err, &ce) {
		t.Fatalf("the refusal must be a compiler error carrying its source location; got: %v", err)
	}
	if want := ".spec.schema.$ref"; ce.Source().Locator != want {
		t.Errorf("the refusal must name the position %q; got %q", want, ce.Source().Locator)
	}
}

// TestUnknownSchemaPillarKeysReportEveryKey holds the pillar check to naming every
// key that is no pillar, each as a finding positioned at its own key, in the order
// the author wrote them.
func TestUnknownSchemaPillarKeysReportEveryKey(t *testing.T) {
	node := parseSchemaBody(t, `alpha: {}
values: {}
beta: {}
gamma: {}
`)
	err := ValidateSchemaPillars("Feature", "core/x", "fixtures/x.yaml", "", node, nil)
	if err == nil {
		t.Fatal("three unknown pillar keys were accepted")
	}
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		t.Fatalf("the result is not a join of its findings: %T", err)
	}
	elements := joined.Unwrap()
	keys := []string{"alpha", "beta", "gamma"}
	if len(elements) != len(keys) {
		t.Fatalf("got %d findings, want %d: %v", len(elements), len(keys), err)
	}
	for i, el := range elements {
		var ce *cerrors.CompilerError
		if !errors.As(el, &ce) {
			t.Fatalf("finding %d is no envelope: %v", i, el)
		}
		if !strings.Contains(ce.Source().Locator, keys[i]) {
			t.Errorf("finding %d is positioned at %q, want the locator of key %q", i, ce.Source().Locator, keys[i])
		}
		if ce.Source().File != "fixtures/x.yaml" {
			t.Errorf("finding %d names file %q", i, ce.Source().File)
		}
		if !errors.Is(el, ErrUnknownSchemaPillar()) {
			t.Errorf("finding %d does not match the unknown-pillar condition", i)
		}
	}
}
