// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package envelope

import (
	"errors"
	"strings"
	"testing"
)

// importKeyDocumentHead returns the opening of a document of kind that its
// schema accepts, ending inside `spec` so a test appends the fields it is
// about.
func importKeyDocumentHead(kind Kind) string {
	switch kind {
	case KindComponent:
		return "apiVersion: aggrega.ai/v1beta1\nkind: Component\nmetadata:\n  name: core/compute/api\n  version: 1.0.0\n" +
			"  labels:\n    component.aggrega.ai/type: server\nspec:\n"
	case KindFeature:
		return "apiVersion: aggrega.ai/v1beta1\nkind: Feature\nmetadata:\n  name: core/probe-guard\n  version: 1.0.0\nspec:\n"
	case KindRecipe:
		return "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: probe\n  version: \"1.0.0\"\nspec:\n"
	case KindFeatureRecipe:
		return "apiVersion: aggrega.ai/v1beta1\nkind: FeatureRecipe\nmetadata:\n  name: probe-guard\n  version: 1.0.0\nspec:\n"
	case KindAggregate:
		return "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\nmetadata:\n  name: probe\n  version: \"1.0.0\"\nspec:\n"
	case KindRelease:
		return "apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: probe\n  environment: development\n  version: \"1.0.0\"\nspec:\n"
	}
	panic("no document head for kind " + string(kind))
}

// importKeyDocumentTail is what each kind needs after the fields under test
// for its schema to accept the document.
func importKeyDocumentTail(kind Kind) string {
	switch kind {
	case KindRecipe:
		return "  capability: helm\n  implements: example/compute/probe\n  workload: |\n    apiVersion: aggrega.ai/v1beta1\n    kind: Workload\n"
	case KindFeatureRecipe:
		return "  capability: helm\n  implements: core/probe-guard:1.0.0\n  injectMapping: |\n    env: {}\n"
	case KindAggregate:
		return "  components:\n    web:\n      type: core/compute/server\n"
	case KindRelease:
		return "  aggregate: probe\n  manifest: probe\n  components:\n    web: {}\n"
	}
	return ""
}

// TestImportKeyWhereNothingImportsIsRefused pins the refusal of a `$import` key
// written as a key of a map whose field does not accept `$import:`, for each such
// map an authored entity may write: the maps directly under `spec`, and a
// Plugin's `runtime.configKV`. Each document carries that one fault and is
// otherwise accepted by its schema, so the refusal can only be this rule's: it
// reports the rule's own condition, which matches the gate's as well, names the
// kind and the file, and carries one finding at the `$import` key naming the
// field.
func TestImportKeyWhereNothingImportsIsRefused(t *testing.T) {
	t.Parallel()

	cases := []struct {
		kind  Kind
		field string
		// body is what the document writes under the field, indented beneath it;
		// empty means the field's whole content is a `$import:` of ref.
		body string
		ref  string
	}{
		{kind: KindComponent, field: "assertions", ref: "Guards#/mappings/Probe"},
		{kind: KindFeature, field: "assertions", ref: "Guards#/mappings/Probe"},
		{kind: KindRecipe, field: "assertions", ref: "Guards#/mappings/Probe"},
		{kind: KindRecipe, field: "provides", ref: "Endpoints#/mappings/Probe"},
		{kind: KindRecipe, field: "provides", body: "    host: \"{{ .context.instance_id }}\"\n    $import: Endpoints#/mappings/Probe\n"},
		{kind: KindRecipe, field: "locals", ref: "Locals#/mappings/Probe"},
		{kind: KindRecipe, field: "outputLabels", ref: "./labels.yaml"},
		{kind: KindRecipe, field: "source", ref: "./source.yaml"},
		{kind: KindFeatureRecipe, field: "assertions", ref: "Guards#/mappings/Probe"},
		{kind: KindFeatureRecipe, field: "provides", ref: "Endpoints#/mappings/Probe"},
		{kind: KindFeatureRecipe, field: "locals", ref: "Locals#/mappings/Probe"},
		{kind: KindFeatureRecipe, field: "source", ref: "./source.yaml"},
		{kind: KindComponent, field: "featuresSchema", body: "    $import:\n      selector: \"feature.aggrega.ai/kind=secret\"\n"},
		{kind: KindFeature, field: "featuresSchema", body: "    $import:\n      selector: \"feature.aggrega.ai/kind=secret\"\n"},
		{kind: KindAggregate, field: "exportedComponents", ref: "./exports.yaml"},
		{kind: KindAggregate, field: "parameters", body: "    $import:\n      type: string\n"},
	}
	for _, tc := range cases {
		name := string(tc.kind) + " " + tc.field
		if tc.body != "" {
			name += " written beside or as a declaration"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			body := tc.body
			if body == "" {
				body = "    $import: " + tc.ref + "\n"
			}
			doc := importKeyDocumentHead(tc.kind) + "  " + tc.field + ":\n" + body + importKeyDocumentTail(tc.kind)

			_, err := ValidateBytes(tc.kind, []byte(doc), "probe.yaml")
			assertImportKeyRefusal(t, err, tc.kind, "probe.yaml", []string{tc.field}, []int{lineOf(t, doc, "    $import:")})
		})
	}

	t.Run("Plugin runtime.configKV", func(t *testing.T) {
		t.Parallel()
		doc := "apiVersion: aggrega.ai/v1beta1\nkind: Plugin\nmetadata:\n  name: probe\n  version: 1.0.0\n  pluginType: linter\n" +
			"spec:\n  abiVersion: v1beta1\n" +
			"  runtime:\n    configKV:\n      $import: ./kv.yaml\n"

		_, err := ValidateBytes(KindPlugin, []byte(doc), "plugin.yaml")
		assertImportKeyRefusal(t, err, KindPlugin, "plugin.yaml", []string{"runtime.configKV"}, []int{lineOf(t, doc, "      $import:")})
	})
}

// TestImportKeyWhereNothingImportsNamesEveryField pins that a document writing
// the key in more than one field is refused once, with one finding per field in
// the order the fields are written, and that a field written as an alias is
// read as the map the alias names.
func TestImportKeyWhereNothingImportsNamesEveryField(t *testing.T) {
	t.Parallel()

	doc := importKeyDocumentHead(KindRecipe) +
		"  locals: &shared\n    $import: Locals#/mappings/Probe\n" +
		"  assertions: *shared\n" +
		importKeyDocumentTail(KindRecipe)

	_, err := ValidateBytes(KindRecipe, []byte(doc), "probe.yaml")
	assertImportKeyRefusal(t, err, KindRecipe, "probe.yaml", []string{"locals", "assertions"},
		[]int{lineOf(t, doc, "    $import:"), 0})
}

// TestImportKeyMergedIntoAFieldIsRefused pins that a `$import` key a merge key
// brings into a field is read as a decode reads it: a field decoded into a plain
// Go map, as a Recipe's outputLabels is, receives the merged keys, so `$import`
// reaches it all the same. The anchored map sits below the root of a Recipe's
// source keys, where a key is the author's own content and is not read.
func TestImportKeyMergedIntoAFieldIsRefused(t *testing.T) {
	t.Parallel()

	cases := []struct{ name, fields string }{
		{"a merged map", "  outputLabels:\n    <<:\n      $import: ./labels.yaml\n"},
		{"a merged alias in a list", "  source:\n    chart: oci://registry.example/probe\n    shared: &labels\n      $import: ./labels.yaml\n" +
			"  outputLabels:\n    <<: [*labels]\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := importKeyDocumentHead(KindRecipe) + tc.fields + importKeyDocumentTail(KindRecipe)

			_, err := ValidateBytes(KindRecipe, []byte(doc), "probe.yaml")
			assertImportKeyRefusal(t, err, KindRecipe, "probe.yaml", []string{"outputLabels"}, []int{0})
		})
	}
}

// TestImportKeyWhereSomethingImportsPasses pins the fields that accept
// `$import:`: the gate leaves each of them to the reader that resolves it, so a
// document writing it there passes. It also pins that only a field's root is
// read: a key spelled `$import` inside a field's own content is the author's.
func TestImportKeyWhereSomethingImportsPasses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		kind Kind
		body string
	}{
		{"a Recipe's valuesMapping", KindRecipe, "  valuesMapping:\n    $import: Helpers#/mappings/Probe\n"},
		{"a FeatureRecipe's valuesMapping", KindFeatureRecipe, "  valuesMapping:\n    $import: Helpers#/mappings/Probe\n"},
		{"a Release's parameters", KindRelease, "  parameters:\n    $import: ./production.yaml\n"},
		{"a Component's schema", KindComponent, "  schema:\n    $import: ./schema.yaml\n"},
		{"one pillar of a Component's schema", KindComponent, "  schema:\n    values:\n      $import: ./values.yaml\n"},
		{"a Feature's schema", KindFeature, "  schema:\n    $import: ./schema.yaml\n"},
		{"a key inside a Recipe's source keys", KindRecipe, "  source:\n    chart: oci://registry.example/probe\n    extra:\n      $import: ./extra.yaml\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := importKeyDocumentHead(tc.kind) + tc.body + importKeyDocumentTail(tc.kind)
			if _, err := ValidateBytes(tc.kind, []byte(doc), "probe.yaml"); err != nil {
				t.Fatalf("the gate refused a document writing `$import:` where it is accepted: %v", err)
			}
		})
	}

	// A Recipe's workload accepts `$import:` too; it is a Recipe's one
	// required content field here, so it is written in place of the tail.
	doc := importKeyDocumentHead(KindRecipe) +
		"  capability: helm\n  implements: example/compute/probe\n  workload:\n    $import: Workloads#/workloads/Probe\n"
	if _, err := ValidateBytes(KindRecipe, []byte(doc), "probe.yaml"); err != nil {
		t.Fatalf("the gate refused a Recipe's workload written as `$import:`: %v", err)
	}
}

// TestImportKeyOnOneEntryStaysTheSchemasRefusal pins the other spelling of the
// same mistake, one entry written as `{$import: …}`: the schema refuses it, so it
// stays a schema refusal under the gate's condition, positioned at the entry,
// and this rule adds nothing in front of it.
func TestImportKeyOnOneEntryStaysTheSchemasRefusal(t *testing.T) {
	t.Parallel()

	doc := importKeyDocumentHead(KindRecipe) +
		"  assertions:\n    guard:\n      $import: Guards#/mappings/Probe\n" +
		importKeyDocumentTail(KindRecipe)

	_, err := ValidateBytes(KindRecipe, []byte(doc), "probe.yaml")
	var violation *Error
	if !errors.As(err, &violation) {
		t.Fatalf("want a schema violation for an assertion written as an import; got %v", err)
	}
	if !violation.SchemaRefuses() {
		t.Errorf("an assertion written as an import must stay the schema's refusal; got %v", err)
	}
	if violation.Condition() != ErrEntityEnvelope() {
		t.Errorf("condition = %v, want ErrEntityEnvelope", violation.Condition())
	}
	found := false
	for _, f := range violation.Findings {
		if f.FieldPath == "spec.assertions.guard" {
			found = true
		}
	}
	if !found {
		t.Errorf("want a finding at spec.assertions.guard; got %+v", violation.Findings)
	}
	if strings.Contains(err.Error(), adviceWriteEntriesInPlace) {
		t.Errorf("the schema's refusal must carry the schema's advice, not this rule's; got %v", err)
	}
}

// lineOf returns the one-based line of doc that begins with prefix, failing the
// test when no line or more than one does, so a document that stopped carrying
// the line cannot be asserted against a position it no longer has.
func lineOf(t *testing.T, doc, prefix string) int {
	t.Helper()
	at := 0
	for i, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, prefix) {
			if at != 0 {
				t.Fatalf("more than one line begins with %q in:\n%s", prefix, doc)
			}
			at = i + 1
		}
	}
	if at == 0 {
		t.Fatalf("no line begins with %q in:\n%s", prefix, doc)
	}
	return at
}

// assertImportKeyRefusal asserts that err is this rule's refusal of a document
// of kind at path, with one finding per field in order. lines gives the line of
// each finding's `$import` key, 0 where the key sits in the map an alias names,
// whose position is not the field's own.
func assertImportKeyRefusal(t *testing.T, err error, kind Kind, path string, fields []string, lines []int) {
	t.Helper()
	if err == nil {
		t.Fatal("want a refusal of `$import` written where nothing imports; the document passed")
	}
	if !errors.Is(err, ErrImportKeyWhereNothingImports()) {
		t.Fatalf("want the import-key-where-nothing-imports condition; got %v", err)
	}
	if !errors.Is(err, ErrEntityEnvelope()) {
		t.Errorf("every refusal of the gate must match ErrEntityEnvelope as well; got %v", err)
	}
	var violation *Error
	if !errors.As(err, &violation) {
		t.Fatalf("want an envelope violation; got %T: %v", err, err)
	}
	if violation.Condition() != ErrImportKeyWhereNothingImports() {
		t.Errorf("condition = %v, want ErrImportKeyWhereNothingImports", violation.Condition())
	}
	if violation.SchemaRefuses() {
		t.Errorf("the schema accepts this document, so the refusal must not read as the schema's")
	}
	if violation.Kind != kind || violation.Path != path {
		t.Errorf("violation names %s at %q, want %s at %q", violation.Kind, violation.Path, kind, path)
	}
	if len(violation.Findings) != len(fields) {
		t.Fatalf("want one finding per field %v; got %+v", fields, violation.Findings)
	}
	for i, field := range fields {
		f := violation.Findings[i]
		wantPath := "spec." + field + ".$import"
		if f.FieldPath != wantPath {
			t.Errorf("finding %d is at %q, want %q", i, f.FieldPath, wantPath)
		}
		if !strings.Contains(f.Message, "spec."+field+" does not accept `$import:`") {
			t.Errorf("finding %d must name the field it refuses; got %q", i, f.Message)
		}
		if lines[i] > 0 {
			loc, ok := violation.Positions[wantPath]
			if !ok || loc.Line != lines[i] || loc.File != path {
				t.Errorf("finding %d is positioned at %+v (found %v), want %s line %d", i, loc, ok, path, lines[i])
			}
		}
	}
	msg := err.Error()
	if want := ErrImportKeyWhereNothingImports().Error(); !strings.HasPrefix(msg, want) {
		t.Errorf("the refusal must open with the condition's registered sentence %q; got %v", want, msg)
	}
	for _, want := range []string{string(kind), path, adviceWriteEntriesInPlace} {
		if !strings.Contains(msg, want) {
			t.Errorf("the rendered refusal must carry %q; got %v", want, msg)
		}
	}
	if strings.Contains(msg, adviceCorrectDocument) {
		t.Errorf("the schema accepts this document, so the refusal must not send the author to it; got %v", msg)
	}
}
