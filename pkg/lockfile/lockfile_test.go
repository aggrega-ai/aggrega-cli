// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lockfile_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
)

// writeFixture writes content to a fresh path under t.TempDir and
// returns the path. The helper avoids per-test boilerplate around
// path resolution + cleanup.
func writeFixture(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "release-prod.lock")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

// fullPopulationFixture returns the canonical-form YAML for a
// lockfile populating every section with realistic content. Tests
// that exercise round-trip / round-trip-after-canonicalisation
// re-use this fixture. A plugin row records its content digest as its
// resolved version, because a plugin artifact is pinned by its bytes.
var fullPopulationFixture = `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z

entities:
  - kind: component
    uri: hub.aggrega.ai/component/core/compute/api-server
    resolved_version: 1.2.3
    digest: ` + fixtureDigest("a1b2c3") + `
    referenced_from:
      - aggregate.spec.components.api.type
  - kind: component
    uri: hub.aggrega.ai/component/core/datastore/mariadb
    resolved_version: 1.0.0
    digest: ` + fixtureDigest("d4e5f6") + `
    referenced_from:
      - aggregate.spec.components.db.type

schema_libraries:
  - uri: hub.aggrega.ai/schema-library/core/base-types
    resolved_version: 1.0.0
    digest: ` + fixtureDigest("v2w3x4") + `
    consumers:
      - consumer_uri: hub.aggrega.ai/component/core/compute/api-server
        fragments:
          - "#/schemas/PortSpec"
          - "#/schemas/EndpointSpec"

mapping_libraries:
  - uri: hub.aggrega.ai/mapping-library/core/base-mappings
    resolved_version: 1.0.0
    digest: ` + fixtureDigest("y5z6a7") + `
    consumers:
      - consumer_uri: hub.aggrega.ai/recipe/core/helm/mariadb-bitnami
        fragments:
          - "#/mappings/SimpleValues"

source_artifacts:
  - kind: helm-oci-chart
    url: oci://hub.aggrega.ai/charts/mariadb
    pinned_version: "25.0.8"
    digest: ` + fixtureDigest("abc123def") + `
    mediatype: application/vnd.cncf.helm.chart.content.v1.tar+gzip
    referenced_by:
      - entity: recipe
        uri: hub.aggrega.ai/recipe/helm/mariadb-bitnami:1.0.0
        field: spec.source

plugins:
  - uri: hub.aggrega.ai/plugin/policy/aggrega-security-baseline
    resolved_version: ` + fixtureDigest("s9t0u1") + `
    digest: ` + fixtureDigest("s9t0u1") + `
    referenced_from:
      - .aggrega-config.yaml.plugins.policy
`

func TestLoadReturnsAllFiveSections(t *testing.T) {
	t.Parallel()
	path := writeFixture(t, fullPopulationFixture)
	lf, diagnostics, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Errorf("expected no diagnostics; got %d: %+v", len(diagnostics), diagnostics)
	}
	if lf.Version != 1 {
		t.Errorf("Version: %d", lf.Version)
	}
	if lf.Release != "./release-prod.yaml" {
		t.Errorf("Release: %q", lf.Release)
	}
	if lf.GeneratedAt != "2026-05-22T10:23:14Z" {
		t.Errorf("GeneratedAt: %q", lf.GeneratedAt)
	}
	if len(lf.Entities) != 2 {
		t.Fatalf("Entities len: %d", len(lf.Entities))
	}
	if len(lf.SchemaLibraries) != 1 || len(lf.SchemaLibraries[0].Consumers) != 1 {
		t.Fatalf("SchemaLibraries shape: %+v", lf.SchemaLibraries)
	}
	if len(lf.SchemaLibraries[0].Consumers[0].Fragments) != 2 {
		t.Errorf("SchemaLibrary fragments len: %d", len(lf.SchemaLibraries[0].Consumers[0].Fragments))
	}
	if len(lf.MappingLibraries) != 1 {
		t.Fatalf("MappingLibraries len: %d", len(lf.MappingLibraries))
	}
	if len(lf.Plugins) != 1 {
		t.Fatalf("Plugins len: %d", len(lf.Plugins))
	}
}

func TestLoadEmitsSoftDiagnosticForMissingSchemaLibraries(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
mapping_libraries: []
`
	path := writeFixture(t, content)
	_, diagnostics, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	found := false
	for _, d := range diagnostics {
		if d.Field == "schema_libraries" && d.Severity == lockfile.DiagnosticSoft {
			found = true
		}
	}
	if !found {
		t.Errorf("expected soft diagnostic for missing schema_libraries; got %+v", diagnostics)
	}
}

func TestLoadEmitsSoftDiagnosticForMissingMappingLibraries(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
schema_libraries: []
`
	path := writeFixture(t, content)
	_, diagnostics, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	found := false
	for _, d := range diagnostics {
		if d.Field == "mapping_libraries" && d.Severity == lockfile.DiagnosticSoft {
			found = true
		}
	}
	if !found {
		t.Errorf("expected soft diagnostic for missing mapping_libraries; got %+v", diagnostics)
	}
}

func TestLoadEmitsSoftDiagnosticForMissingConsumersList(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
schema_libraries:
  - uri: hub.aggrega.ai/schema-library/core/base-types
    resolved_version: 1.0.0
    digest: ` + fixtureDigest("v2w3x4") + `
mapping_libraries: []
`
	path := writeFixture(t, content)
	_, diagnostics, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	found := false
	for _, d := range diagnostics {
		if d.Severity == lockfile.DiagnosticSoft &&
			strings.Contains(d.Field, "schema_libraries[0].consumers") &&
			strings.Contains(d.Message, "base-types") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected soft diagnostic naming the consumer-less library; got %+v", diagnostics)
	}
}

func TestLoadHaltsOnMalformedField(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
entities: "not-a-list"
`
	path := writeFixture(t, content)
	_, _, err := lockfile.LoadLockfile(path)
	if err == nil {
		t.Fatal("expected error for non-list entities; got nil")
	}
	if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
		t.Errorf("error should wrap ErrLockfileInvalid; got %v", err)
	}
	if !strings.Contains(err.Error(), "entities") {
		t.Errorf("error should name entities; got: %v", err)
	}
}

func TestLoadRejectsUnknownTopLevelKey(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
unknown_section: true
`
	path := writeFixture(t, content)
	_, _, err := lockfile.LoadLockfile(path)
	if err == nil {
		t.Fatal("expected error for unknown top-level key; got nil")
	}
	if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
		t.Errorf("error should wrap ErrLockfileInvalid; got %v", err)
	}
}

func TestLoadHandlesFileAbsenceAsError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "does-not-exist.lock")
	_, _, err := lockfile.LoadLockfile(path)
	if err == nil {
		t.Fatal("expected file-absence error; got nil")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("error should wrap os.ErrNotExist; got %v", err)
	}
}

func TestWriteCanonicalIsDeterministic(t *testing.T) {
	t.Parallel()
	lf := &lockfile.Lockfile{
		Version:     1,
		Release:     "./release-prod.yaml",
		GeneratedAt: "2026-05-22T10:23:14Z",
		Entities: []lockfile.Entity{
			{Kind: "component", URI: "hub.aggrega.ai/component/core/z-late", ResolvedVersion: "1.0.0", Digest: fixtureDigest("z")},
			{Kind: "component", URI: "hub.aggrega.ai/component/core/a-early", ResolvedVersion: "1.0.0", Digest: fixtureDigest("a")},
		},
		SchemaLibraries: []lockfile.SchemaLibrary{
			{
				URI:             "hub.aggrega.ai/schema-library/core/base-types",
				ResolvedVersion: "1.0.0",
				Digest:          fixtureDigest("v2w3x4"),
				Consumers: []lockfile.LibraryConsumer{
					{ConsumerURI: "hub.aggrega.ai/component/core/z-late", Fragments: []string{"#/schemas/Z", "#/schemas/A"}},
					{ConsumerURI: "hub.aggrega.ai/component/core/a-early", Fragments: []string{"#/schemas/B"}},
				},
			},
		},
	}

	dir := t.TempDir()
	path1 := filepath.Join(dir, "first.lock")
	path2 := filepath.Join(dir, "second.lock")

	if err := lockfile.WriteLockfile(path1, lf); err != nil {
		t.Fatalf("first WriteLockfile: %v", err)
	}
	if err := lockfile.WriteLockfile(path2, lf); err != nil {
		t.Fatalf("second WriteLockfile: %v", err)
	}

	b1, _ := os.ReadFile(path1)
	b2, _ := os.ReadFile(path2)
	if string(b1) != string(b2) {
		t.Errorf("two WriteLockfile runs produced different bytes:\n--- first ---\n%s\n--- second ---\n%s", b1, b2)
	}

	// Caller's *Lockfile must retain its original (deliberately-shuffled)
	// ordering after WriteLockfile. canonicalise deep-copies before
	// sorting; this assertion guards against a future regression where
	// sorting leaks back into the caller's value.
	if lf.Entities[0].URI != "hub.aggrega.ai/component/core/z-late" {
		t.Errorf("WriteLockfile mutated caller's lf.Entities ordering: %+v", lf.Entities)
	}
	if lf.SchemaLibraries[0].Consumers[0].ConsumerURI != "hub.aggrega.ai/component/core/z-late" {
		t.Errorf("WriteLockfile mutated caller's Consumers ordering: %+v", lf.SchemaLibraries[0].Consumers)
	}
	if lf.SchemaLibraries[0].Consumers[0].Fragments[0] != "#/schemas/Z" {
		t.Errorf("WriteLockfile mutated caller's Fragments ordering: %+v", lf.SchemaLibraries[0].Consumers[0].Fragments)
	}
}

func TestWriteSortsSlicesByCanonicalKey(t *testing.T) {
	t.Parallel()
	lf := &lockfile.Lockfile{
		Version:     1,
		Release:     "./release-prod.yaml",
		GeneratedAt: "2026-05-22T10:23:14Z",
		Entities: []lockfile.Entity{
			{Kind: "component", URI: "hub.aggrega.ai/component/core/z-late", ResolvedVersion: "1.0.0", Digest: fixtureDigest("z"),
				ReferencedFrom: []string{"z-second-site", "a-first-site"}},
			{Kind: "component", URI: "hub.aggrega.ai/component/core/a-early", ResolvedVersion: "1.0.0", Digest: fixtureDigest("a")},
		},
		SchemaLibraries: []lockfile.SchemaLibrary{
			{
				URI:             "hub.aggrega.ai/schema-library/core/z-lib",
				ResolvedVersion: "1.0.0",
				Digest:          fixtureDigest("zlib"),
				Consumers: []lockfile.LibraryConsumer{
					{ConsumerURI: "hub.aggrega.ai/component/core/z-late", Fragments: []string{"#/schemas/Z", "#/schemas/A"}},
					{ConsumerURI: "hub.aggrega.ai/component/core/a-early", Fragments: []string{"#/schemas/B"}},
				},
			},
			{
				URI:             "hub.aggrega.ai/schema-library/core/a-lib",
				ResolvedVersion: "1.0.0",
				Digest:          fixtureDigest("alib"),
			},
		},
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "sorted.lock")
	if err := lockfile.WriteLockfile(path, lf); err != nil {
		t.Fatalf("WriteLockfile: %v", err)
	}

	roundTripped, _, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}

	if roundTripped.Entities[0].URI != "hub.aggrega.ai/component/core/a-early" {
		t.Errorf("Entities not sorted: %+v", roundTripped.Entities)
	}
	if roundTripped.Entities[1].URI != "hub.aggrega.ai/component/core/z-late" {
		t.Errorf("Entities not sorted: %+v", roundTripped.Entities)
	}
	if !sort.StringsAreSorted(roundTripped.Entities[1].ReferencedFrom) {
		t.Errorf("ReferencedFrom not sorted: %+v", roundTripped.Entities[1].ReferencedFrom)
	}
	if roundTripped.SchemaLibraries[0].URI != "hub.aggrega.ai/schema-library/core/a-lib" {
		t.Errorf("SchemaLibraries not sorted: %+v", roundTripped.SchemaLibraries)
	}
	consumers := roundTripped.SchemaLibraries[1].Consumers
	if consumers[0].ConsumerURI != "hub.aggrega.ai/component/core/a-early" {
		t.Errorf("Consumers not sorted by ConsumerURI: %+v", consumers)
	}
	if !sort.StringsAreSorted(consumers[1].Fragments) {
		t.Errorf("Fragments not sorted: %+v", consumers[1].Fragments)
	}
}

func TestRoundTripPreservesData(t *testing.T) {
	t.Parallel()
	// Load full-population fixture, write it back, load again,
	// assert structural equality on the URI-keyed fields (slice
	// ordering canonicalises through the round-trip).
	path1 := writeFixture(t, fullPopulationFixture)
	first, _, err := lockfile.LoadLockfile(path1)
	if err != nil {
		t.Fatalf("first load: %v", err)
	}

	dir := t.TempDir()
	path2 := filepath.Join(dir, "roundtrip.lock")
	if err := lockfile.WriteLockfile(path2, first); err != nil {
		t.Fatalf("WriteLockfile: %v", err)
	}

	second, _, err := lockfile.LoadLockfile(path2)
	if err != nil {
		t.Fatalf("second load: %v", err)
	}

	if first.Version != second.Version || first.Release != second.Release {
		t.Errorf("scalar fields drifted: %+v vs %+v", first, second)
	}
	if len(first.Entities) != len(second.Entities) {
		t.Fatalf("entity count drifted: %d vs %d", len(first.Entities), len(second.Entities))
	}
	for _, want := range first.Entities {
		found := false
		for _, got := range second.Entities {
			if got.URI == want.URI && got.Digest == want.Digest {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("entity %q missing after round-trip", want.URI)
		}
	}
	if len(first.SchemaLibraries) != len(second.SchemaLibraries) {
		t.Errorf("schema_libraries count drifted")
	}
}

func TestLoadRequiresVersionReleaseGeneratedAt(t *testing.T) {
	t.Parallel()
	// Three sub-cases, each omitting one required key.
	cases := []struct {
		name    string
		content string
		field   string
	}{
		{
			name: "missing_version",
			content: `release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
`,
			field: "version",
		},
		{
			name: "missing_release",
			content: `version: 1
generated_at: 2026-05-22T10:23:14Z
`,
			field: "release",
		},
		{
			name: "missing_generated_at",
			content: `version: 1
release: ./release-prod.yaml
`,
			field: "generated_at",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := writeFixture(t, tc.content)
			_, _, err := lockfile.LoadLockfile(path)
			if err == nil {
				t.Fatalf("expected error for missing %s; got nil", tc.field)
			}
			if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
				t.Errorf("error should wrap ErrLockfileInvalid; got %v", err)
			}
		})
	}
}

// TestLoadHoldsGeneratedAtToRFC3339 pins that the schema's pattern on
// generated_at refuses a value that is not an RFC 3339 timestamp when the
// lockfile loads, and admits the shapes a pull writes and an author may quote.
func TestLoadHoldsGeneratedAtToRFC3339(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "a word", value: "yesterday", valid: false},
		{name: "a date alone", value: `"2026-05-22"`, valid: false},
		{name: "no offset", value: `"2026-05-22T10:23:14"`, valid: false},
		{name: "what a pull writes", value: "2026-05-22T10:23:14Z", valid: true},
		{name: "quoted, with fractional seconds and an offset", value: `"2026-05-22T10:23:14.5+02:00"`, valid: true},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			path := writeFixture(t, "version: 1\nrelease: ./release-prod.yaml\ngenerated_at: "+r.value+"\n")
			_, _, err := lockfile.LoadLockfile(path)
			if r.valid {
				if err != nil {
					t.Fatalf("generated_at %s: want the lockfile to load; got %v", r.value, err)
				}
				return
			}
			if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
				t.Fatalf("generated_at %s: want ErrLockfileInvalid; got %v", r.value, err)
			}
			if !strings.Contains(err.Error(), "generated_at") {
				t.Errorf("the refusal does not name generated_at: %v", err)
			}
		})
	}
}

func TestLoadDoesNotEmitDiagnosticForExplicitlyEmptySchemaLibraries(t *testing.T) {
	t.Parallel()
	// Explicit empty list (schema_libraries: []) is distinct from
	// absent-from-document. The tolerant-load diagnostic fires only
	// when the section is absent; explicit empty is silent. This
	// test pins that distinction.
	content := `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
schema_libraries: []
mapping_libraries: []
`
	path := writeFixture(t, content)
	_, diagnostics, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	for _, d := range diagnostics {
		if d.Field == "schema_libraries" || d.Field == "mapping_libraries" {
			t.Errorf("explicit empty list should not emit diagnostic; got %+v", d)
		}
	}
}

// fullPopulationFixture's source_artifacts entry exercises the
// single-Recipe shape. Tests that need multi-Recipe dedupe or
// multi-kind canonical-ordering coverage write their own fixtures.

func TestLoadParsesSourceArtifactsSection(t *testing.T) {
	t.Parallel()
	path := writeFixture(t, fullPopulationFixture)
	lf, _, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	if len(lf.SourceArtifacts) != 1 {
		t.Fatalf("SourceArtifacts len: %d; want 1", len(lf.SourceArtifacts))
	}
	sa := lf.SourceArtifacts[0]
	if sa.Kind != "helm-oci-chart" {
		t.Errorf("Kind = %q; want helm-oci-chart", sa.Kind)
	}
	if sa.URL != "oci://hub.aggrega.ai/charts/mariadb" {
		t.Errorf("URL = %q", sa.URL)
	}
	if sa.PinnedVersion != "25.0.8" {
		t.Errorf("PinnedVersion = %q", sa.PinnedVersion)
	}
	if sa.Digest != fixtureDigest("abc123def") {
		t.Errorf("Digest = %q", sa.Digest)
	}
	if sa.Mediatype != "application/vnd.cncf.helm.chart.content.v1.tar+gzip" {
		t.Errorf("Mediatype = %q", sa.Mediatype)
	}
	if len(sa.ReferencedBy) != 1 {
		t.Fatalf("ReferencedBy len: %d; want 1", len(sa.ReferencedBy))
	}
	ref := sa.ReferencedBy[0]
	if ref.Entity != "recipe" || ref.URI != "hub.aggrega.ai/recipe/helm/mariadb-bitnami:1.0.0" || ref.Field != "spec.source" {
		t.Errorf("ReferencedBy[0] = %+v", ref)
	}
}

func TestLoadEmitsSoftDiagnosticForMissingSourceArtifacts(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
entities: []
schema_libraries: []
mapping_libraries: []
plugins: []
`
	path := writeFixture(t, content)
	_, diagnostics, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	found := false
	for _, d := range diagnostics {
		if d.Field == "source_artifacts" && d.Severity == lockfile.DiagnosticSoft {
			found = true
			if !strings.Contains(d.Message, "source-artifact closure") {
				t.Errorf("message: %q", d.Message)
			}
		}
	}
	if !found {
		t.Errorf("expected soft diagnostic for missing source_artifacts; got %+v", diagnostics)
	}
}

func TestLoadDoesNotEmitDiagnosticForExplicitlyEmptySourceArtifacts(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./release-prod.yaml
generated_at: 2026-05-22T10:23:14Z
entities: []
schema_libraries: []
mapping_libraries: []
source_artifacts: []
plugins: []
`
	path := writeFixture(t, content)
	_, diagnostics, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	for _, d := range diagnostics {
		if d.Field == "source_artifacts" {
			t.Errorf("explicit empty list should not emit diagnostic; got %+v", d)
		}
	}
}

func TestWriteSourceArtifactsCanonicalOrdering(t *testing.T) {
	t.Parallel()
	lf := &lockfile.Lockfile{
		Version:     1,
		Release:     "./r.yaml",
		GeneratedAt: "2026-05-22T10:23:14Z",
		SourceArtifacts: []lockfile.SourceArtifact{
			{Kind: "git-repository", URL: "https://example.com/mod.git", PinnedVersion: "abc123", Digest: fixtureDigest("1"), Mediatype: "application/gzip", ReferencedBy: []lockfile.SourceArtifactReference{{Entity: "recipe", URI: "u1", Field: "spec.source"}}},
			{Kind: "helm-oci-chart", URL: "oci://r/c", PinnedVersion: "26.0.0", Digest: fixtureDigest("2"), Mediatype: "application/vnd.cncf.helm.chart.content.v1.tar+gzip", ReferencedBy: []lockfile.SourceArtifactReference{{Entity: "recipe", URI: "u2", Field: "spec.source"}}},
			{Kind: "helm-oci-chart", URL: "oci://r/c", PinnedVersion: "25.0.0", Digest: fixtureDigest("3"), Mediatype: "application/vnd.cncf.helm.chart.content.v1.tar+gzip", ReferencedBy: []lockfile.SourceArtifactReference{{Entity: "recipe", URI: "u3", Field: "spec.source"}}},
			{Kind: "compose-https-fragment", URL: "https://example.com/a.yaml", PinnedVersion: "1.0.0", Digest: fixtureDigest("4"), Mediatype: "application/x-yaml", ReferencedBy: []lockfile.SourceArtifactReference{{Entity: "recipe", URI: "u4", Field: "spec.source"}}},
		},
	}
	path := filepath.Join(t.TempDir(), "out.lock")
	if err := lockfile.WriteLockfile(path, lf); err != nil {
		t.Fatalf("WriteLockfile: %v", err)
	}
	out, _ := os.ReadFile(path)
	// Expected order by (Kind, URL, PinnedVersion):
	//   compose-https-fragment / https://example.com/a.yaml / 1.0.0
	//   git-repository / https://example.com/mod.git / abc123
	//   helm-oci-chart / oci://r/c / 25.0.0
	//   helm-oci-chart / oci://r/c / 26.0.0
	composeIdx := strings.Index(string(out), "compose-https-fragment")
	gitIdx := strings.Index(string(out), "git-repository")
	helmIdx := strings.Index(string(out), "helm-oci-chart")
	helm25Idx := strings.Index(string(out), "25.0.0")
	helm26Idx := strings.Index(string(out), "26.0.0")
	if !(composeIdx < gitIdx && gitIdx < helmIdx) {
		t.Errorf("SourceArtifacts not sorted by Kind: compose=%d git=%d helm=%d", composeIdx, gitIdx, helmIdx)
	}
	if !(helm25Idx < helm26Idx) {
		t.Errorf("within same Kind+URL, PinnedVersion should sort lexicographically: 25.0.0@%d 26.0.0@%d", helm25Idx, helm26Idx)
	}
}

// TestWriteSourceArtifactManifestDigestPresenceAndDeterminism proves the
// resolver-written manifest_digest pin lands on an OCI source-artifact row, stays
// absent on a non-OCI row (omitempty), survives a write→read→schema-validate
// round-trip, and does not perturb byte-output determinism.
func TestWriteSourceArtifactManifestDigestPresenceAndDeterminism(t *testing.T) {
	t.Parallel()
	lf := &lockfile.Lockfile{
		Version:     1,
		Release:     "./r.yaml",
		GeneratedAt: "2026-05-22T10:23:14Z",
		SourceArtifacts: []lockfile.SourceArtifact{
			{
				Kind:           "helm-oci-chart",
				URL:            "oci://hub.aggrega.ai/charts/mariadb",
				PinnedVersion:  "25.0.8",
				Digest:         fixtureDigest("aaaa"),
				ManifestDigest: fixtureDigest("bbbb"),
				Mediatype:      "application/vnd.cncf.helm.chart.content.v1.tar+gzip",
				ReferencedBy:   []lockfile.SourceArtifactReference{{Entity: "recipe", URI: "u-oci", Field: "spec.source"}},
			},
			{
				Kind:          "helm-https-chart",
				URL:           "https://charts.example.com/mariadb-25.0.8.tgz",
				PinnedVersion: "25.0.8",
				Digest:        fixtureDigest("cccc"),
				Mediatype:     "application/vnd.cncf.helm.chart.content.v1.tar+gzip",
				ReferencedBy:  []lockfile.SourceArtifactReference{{Entity: "recipe", URI: "u-https", Field: "spec.source"}},
			},
		},
	}

	dir := t.TempDir()
	path1 := filepath.Join(dir, "a.lock")
	path2 := filepath.Join(dir, "b.lock")
	if err := lockfile.WriteLockfile(path1, lf); err != nil {
		t.Fatalf("first WriteLockfile: %v", err)
	}
	if err := lockfile.WriteLockfile(path2, lf); err != nil {
		t.Fatalf("second WriteLockfile: %v", err)
	}
	b1, _ := os.ReadFile(path1)
	b2, _ := os.ReadFile(path2)
	if !bytes.Equal(b1, b2) {
		t.Errorf("two WriteLockfile runs produced different bytes:\n--- first ---\n%s\n--- second ---\n%s", b1, b2)
	}

	// The OCI row carries manifest_digest; the non-OCI row omits it entirely.
	if n := strings.Count(string(b1), "manifest_digest:"); n != 1 {
		t.Errorf("manifest_digest occurrences = %d; want exactly 1 (OCI row only)\n%s", n, b1)
	}
	if !strings.Contains(string(b1), "manifest_digest: "+fixtureDigest("bbbb")) {
		t.Errorf("OCI row missing its manifest_digest pin:\n%s", b1)
	}

	// Round-trip through the schema-validating loader: proves the schema accepts
	// the new optional property and the field survives read-back.
	got, _, err := lockfile.LoadLockfile(path1)
	if err != nil {
		t.Fatalf("LoadLockfile (schema validation must accept manifest_digest): %v", err)
	}
	var oci, https *lockfile.SourceArtifact
	for i := range got.SourceArtifacts {
		switch got.SourceArtifacts[i].Kind {
		case "helm-oci-chart":
			oci = &got.SourceArtifacts[i]
		case "helm-https-chart":
			https = &got.SourceArtifacts[i]
		}
	}
	if oci == nil || https == nil {
		t.Fatalf("round-trip lost a source artifact: %+v", got.SourceArtifacts)
	}
	if want := fixtureDigest("bbbb"); oci.ManifestDigest != want {
		t.Errorf("OCI ManifestDigest round-trip = %q; want %s", oci.ManifestDigest, want)
	}
	if https.ManifestDigest != "" {
		t.Errorf("non-OCI ManifestDigest = %q; want empty", https.ManifestDigest)
	}
}

func TestWriteSourceArtifactsReferencedByDeterministic(t *testing.T) {
	t.Parallel()
	lf := &lockfile.Lockfile{
		Version:     1,
		Release:     "./r.yaml",
		GeneratedAt: "2026-05-22T10:23:14Z",
		SourceArtifacts: []lockfile.SourceArtifact{
			{
				Kind: "helm-oci-chart", URL: "oci://r/c", PinnedVersion: "1.0.0",
				Digest: fixtureDigest("x"), Mediatype: "application/vnd.cncf.helm.chart.content.v1.tar+gzip",
				ReferencedBy: []lockfile.SourceArtifactReference{
					{Entity: "recipe", URI: "z-uri", Field: "spec.source"},
					{Entity: "recipe", URI: "a-uri", Field: "spec.source"},
					{Entity: "feature_recipe", URI: "m-uri", Field: "spec.source"},
				},
			},
		},
	}
	path := filepath.Join(t.TempDir(), "out.lock")
	if err := lockfile.WriteLockfile(path, lf); err != nil {
		t.Fatalf("WriteLockfile: %v", err)
	}
	out, _ := os.ReadFile(path)
	aIdx := strings.Index(string(out), "a-uri")
	mIdx := strings.Index(string(out), "m-uri")
	zIdx := strings.Index(string(out), "z-uri")
	if !(aIdx < mIdx && mIdx < zIdx) {
		t.Errorf("ReferencedBy not sorted by URI: a=%d m=%d z=%d", aIdx, mIdx, zIdx)
	}
}

func TestRoundTripPreservesSourceArtifacts(t *testing.T) {
	t.Parallel()
	path := writeFixture(t, fullPopulationFixture)
	lf, _, err := lockfile.LoadLockfile(path)
	if err != nil {
		t.Fatalf("LoadLockfile: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "out.lock")
	if err := lockfile.WriteLockfile(outPath, lf); err != nil {
		t.Fatalf("WriteLockfile: %v", err)
	}
	lf2, _, err := lockfile.LoadLockfile(outPath)
	if err != nil {
		t.Fatalf("LoadLockfile (round-trip): %v", err)
	}
	if len(lf2.SourceArtifacts) != len(lf.SourceArtifacts) {
		t.Fatalf("SourceArtifacts len mismatch: got %d want %d",
			len(lf2.SourceArtifacts), len(lf.SourceArtifacts))
	}
	a, b := lf.SourceArtifacts[0], lf2.SourceArtifacts[0]
	if a.Kind != b.Kind || a.URL != b.URL || a.PinnedVersion != b.PinnedVersion ||
		a.Digest != b.Digest || a.Mediatype != b.Mediatype {
		t.Errorf("SourceArtifact scalar fields differ:\n  got  %+v\n  want %+v", b, a)
	}
	if len(a.ReferencedBy) != len(b.ReferencedBy) {
		t.Fatalf("ReferencedBy len: got %d want %d", len(b.ReferencedBy), len(a.ReferencedBy))
	}
	for i := range a.ReferencedBy {
		if a.ReferencedBy[i] != b.ReferencedBy[i] {
			t.Errorf("ReferencedBy[%d] differs:\n  got  %+v\n  want %+v",
				i, b.ReferencedBy[i], a.ReferencedBy[i])
		}
	}
}

func TestSchemaRejectsUnknownEntity(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./r.yaml
generated_at: 2026-05-22T10:23:14Z
entities: []
schema_libraries: []
mapping_libraries: []
source_artifacts:
  - kind: helm-oci-chart
    url: oci://r/c
    pinned_version: 1.0.0
    digest: ` + fixtureDigest("x") + `
    mediatype: application/vnd.cncf.helm.chart.content.v1.tar+gzip
    referenced_by:
      - entity: aggregate
        uri: u
        field: spec.source
plugins: []
`
	path := writeFixture(t, content)
	_, _, err := lockfile.LoadLockfile(path)
	if err == nil {
		t.Fatal("expected schema rejection for unknown entity")
	}
	if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
		t.Errorf("error should wrap ErrLockfileInvalid; got %v", err)
	}
}

func TestSchemaRejectsUnknownKind(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./r.yaml
generated_at: 2026-05-22T10:23:14Z
entities: []
schema_libraries: []
mapping_libraries: []
source_artifacts:
  - kind: made-up-kind
    url: x://r/c
    pinned_version: 1.0.0
    digest: ` + fixtureDigest("x") + `
    mediatype: x
    referenced_by:
      - entity: recipe
        uri: u
        field: spec.source
plugins: []
`
	path := writeFixture(t, content)
	_, _, err := lockfile.LoadLockfile(path)
	if err == nil {
		t.Fatal("expected schema rejection for unknown kind")
	}
	if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
		t.Errorf("error should wrap ErrLockfileInvalid; got %v", err)
	}
}

// TestLoadLockfileRefusesTheRetiredArtifactLibrarySectionKey pins that the
// artifact-library section is read under one key only. Each library kind's
// section is the snake-case plural of its kind name, so the section is
// artifact_libraries; a lockfile still carrying the plural-of-plural spelling
// is refused where it is loaded, naming the key, rather than read as a second
// spelling of the same section. The rows share one fixture and differ only in
// that key, so the first row is the positive control that makes the refusal
// attributable to the key alone.
//
// The retired key is derived from the current one rather than written out, so
// the tree carries no literal copy of a key the schema no longer admits.
func TestLoadLockfileRefusesTheRetiredArtifactLibrarySectionKey(t *testing.T) {
	t.Parallel()
	const current = "artifact_libraries"
	retired := strings.Replace(current, "artifact_", "artifacts_", 1)
	fixture := func(key string) string {
		return `version: 1
release: ./r.yaml
generated_at: 2026-05-22T10:23:14Z
entities: []
` + key + `:
  - uri: Bundles
    resolved_version: 1.0.0
    digest: ` + fixtureDigest("a") + `
    consumers:
      - consumer_uri: helm/web:1.0.0
        fragments:
          - '#/artifacts/Pair'
`
	}
	cases := []struct {
		name    string
		key     string
		refused bool
	}{
		{"current key loads", current, false},
		{"retired key is refused", retired, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lf, _, err := lockfile.LoadLockfile(writeFixture(t, fixture(tc.key)))
			if !tc.refused {
				if err != nil {
					t.Fatalf("a lockfile carrying %s must load: %v", tc.key, err)
				}
				if len(lf.ArtifactLibraries) != 1 || lf.ArtifactLibraries[0].URI != "Bundles" {
					t.Fatalf("the %s section must decode into ArtifactLibraries; got %+v", tc.key, lf.ArtifactLibraries)
				}
				return
			}
			if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
				t.Fatalf("a lockfile carrying %s must be refused with ErrLockfileInvalid; got %v", tc.key, err)
			}
			if !strings.Contains(err.Error(), tc.key) {
				t.Errorf("the refusal must name the key it did not admit, %q; got %v", tc.key, err)
			}
		})
	}
}

func TestSchemaRequiresAtLeastOneReferencedBy(t *testing.T) {
	t.Parallel()
	content := `version: 1
release: ./r.yaml
generated_at: 2026-05-22T10:23:14Z
entities: []
schema_libraries: []
mapping_libraries: []
source_artifacts:
  - kind: helm-oci-chart
    url: oci://r/c
    pinned_version: 1.0.0
    digest: ` + fixtureDigest("x") + `
    mediatype: application/vnd.cncf.helm.chart.content.v1.tar+gzip
    referenced_by: []
plugins: []
`
	path := writeFixture(t, content)
	_, _, err := lockfile.LoadLockfile(path)
	if err == nil {
		t.Fatal("expected schema rejection for empty referenced_by")
	}
	if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
		t.Errorf("error should wrap ErrLockfileInvalid; got %v", err)
	}
}
