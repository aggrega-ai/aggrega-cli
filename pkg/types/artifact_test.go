// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types

import (
	"errors"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestArtifactEntry_RoundTripInline pins mode 1: a string-scalar entry
// value parses into ArtifactEntry.Inline and re-emits as a scalar.
func TestArtifactEntry_RoundTripInline(t *testing.T) {
	t.Parallel()
	in := `artifacts:
  configmap.yaml: |
    apiVersion: v1
    kind: ConfigMap
`
	type wrap struct {
		Artifacts OrderedMap[ArtifactEntry] `yaml:"artifacts"`
	}
	var w wrap
	if err := yaml.Unmarshal([]byte(in), &w); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	entry, ok := w.Artifacts.Get("configmap.yaml")
	if !ok {
		t.Fatal("expected configmap.yaml entry")
	}
	if entry.Inline == "" {
		t.Error("expected Inline populated")
	}
	if entry.Import != "" {
		t.Errorf("expected Import empty; got %q", entry.Import)
	}
	// An inline entry carries no `$import:` at all, so there is no authored
	// reference to keep.
	if entry.AuthoredImport != "" {
		t.Errorf("expected AuthoredImport empty; got %q", entry.AuthoredImport)
	}
}

// TestArtifactEntry_RoundTripImport pins mode 2: {$import: <path>}.
func TestArtifactEntry_RoundTripImport(t *testing.T) {
	t.Parallel()
	in := `artifacts:
  policy.yaml:
    $import: ./extras/policy.yaml
`
	type wrap struct {
		Artifacts OrderedMap[ArtifactEntry] `yaml:"artifacts"`
	}
	var w wrap
	if err := yaml.Unmarshal([]byte(in), &w); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	entry, ok := w.Artifacts.Get("policy.yaml")
	if !ok {
		t.Fatal("expected policy.yaml entry")
	}
	if entry.Import != "./extras/policy.yaml" {
		t.Errorf("expected Import = './extras/policy.yaml'; got %q", entry.Import)
	}
	if entry.AuthoredImport != "./extras/policy.yaml" {
		t.Errorf("expected AuthoredImport = './extras/policy.yaml'; got %q", entry.AuthoredImport)
	}
	out, err := yaml.Marshal(&w)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(out), "$import: ./extras/policy.yaml") {
		t.Errorf("round-trip lost $import; got:\n%s", out)
	}
}

// TestArtifactEntry_RejectsMapWithExtraKeys pins the shape error.
func TestArtifactEntry_RejectsMapWithExtraKeys(t *testing.T) {
	t.Parallel()
	in := `artifacts:
  policy.yaml:
    $import: ./policy.yaml
    extra: not-allowed
`
	type wrap struct {
		Artifacts OrderedMap[ArtifactEntry] `yaml:"artifacts"`
	}
	var w wrap
	err := yaml.Unmarshal([]byte(in), &w)
	if err == nil {
		t.Fatal("expected error on extra keys")
	}
	if !errors.Is(err, ErrArtifactEntryShape()) {
		t.Errorf("expected ErrArtifactEntryShape; got %v", err)
	}
}

// TestArtifactEntry_IsLibraryImport pins mode-3 discrimination on the
// `#/artifacts/` fragment surface, mirroring WorkloadTemplate.IsLibraryImport:
// only a host-less bare-name ArtifactLibrary reference is a library import; an
// inline body, a local-file import, and a host-bearing oci:// form are not.
func TestArtifactEntry_IsLibraryImport(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		entry ArtifactEntry
		want  bool
	}{
		{"bare-name library", ArtifactEntry{Import: "SharedCRDs#/artifacts/WidgetCRD"}, true},
		{"versioned library", ArtifactEntry{Import: "SharedCRDs:1.2.0#/artifacts/WidgetCRD"}, true},
		{"local file", ArtifactEntry{Import: "./crd.yaml"}, false},
		{"oci host", ArtifactEntry{Import: "oci://hub.aggrega.ai/SharedCRDs#/artifacts/WidgetCRD"}, false},
		{"inline", ArtifactEntry{Inline: "kind: ConfigMap"}, false},
		{"wrong fragment", ArtifactEntry{Import: "SharedCRDs#/workloads/WidgetCRD"}, false},
	}
	for _, tc := range cases {
		if got := tc.entry.IsLibraryImport(); got != tc.want {
			t.Errorf("%s: IsLibraryImport() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestArtifactEntry_HasOCIPrefix pins that a host-bearing reference is reported
// for rejection and a bare-name / local-file import is not.
func TestArtifactEntry_HasOCIPrefix(t *testing.T) {
	t.Parallel()
	if !(ArtifactEntry{Import: "oci://hub/SharedCRDs#/artifacts/X"}).HasOCIPrefix() {
		t.Error("expected HasOCIPrefix true for oci:// form")
	}
	if (ArtifactEntry{Import: "SharedCRDs#/artifacts/X"}).HasOCIPrefix() {
		t.Error("expected HasOCIPrefix false for bare-name form")
	}
	if (ArtifactEntry{Import: "./crd.yaml"}).HasOCIPrefix() {
		t.Error("expected HasOCIPrefix false for local file")
	}
}

// TestImportNamesLocalFile pins the one reading of whether an `$import:` value
// names a file: only a non-empty value that is neither a library reference nor
// a registry-host reference does, for each of the three import-bearing fields.
func TestImportNamesLocalFile(t *testing.T) {
	t.Parallel()
	type field struct {
		name string
		lib  string
		ref  func(string) interface {
			IsLibraryImport() bool
			HasOCIPrefix() bool
		}
	}
	fields := []field{
		{"ArtifactEntry", "Lib#/artifacts/x", func(s string) interface {
			IsLibraryImport() bool
			HasOCIPrefix() bool
		} {
			return ArtifactEntry{Import: s}
		}},
		{"ValuesMapping", "Lib#/mappings/x", func(s string) interface {
			IsLibraryImport() bool
			HasOCIPrefix() bool
		} {
			return ValuesMapping{Import: s}
		}},
		{"WorkloadTemplate", "Lib#/workloads/x", func(s string) interface {
			IsLibraryImport() bool
			HasOCIPrefix() bool
		} {
			return WorkloadTemplate{Import: s}
		}},
	}
	for _, f := range fields {
		cases := []struct {
			name, target string
			want         bool
		}{
			{"empty", "", false},
			{"relative path", "files/x.yaml", true},
			{"library reference", f.lib, false},
			{"registry host", "oci://hub.example/" + f.lib, false},
		}
		for _, tc := range cases {
			if got := ImportNamesLocalFile(tc.target, f.ref(tc.target)); got != tc.want {
				t.Errorf("%s %s: ImportNamesLocalFile(%q) = %v, want %v", f.name, tc.name, tc.target, got, tc.want)
			}
		}
	}
	for _, tc := range []struct {
		target string
		want   bool
	}{{"", false}, {"files/x.yaml", true}, {"Lib#/artifacts/x", false}, {"oci://hub.example/Lib#/artifacts/x", false}} {
		if got := (ArtifactEntry{Import: tc.target}).ImportsLocalFile(); got != tc.want {
			t.Errorf("ArtifactEntry.ImportsLocalFile(%q) = %v, want %v", tc.target, got, tc.want)
		}
	}
}

// TestArtifactEntryMarshalRoundTripKeepsTheAuthoredImport pins that an entry
// whose Import a catalog load rewrote to an absolute path still marshals the
// value the author wrote, so marshalling then unmarshalling gives back the same
// entry. The same holds for the two other import-bearing fields.
func TestArtifactEntryMarshalRoundTripKeepsTheAuthoredImport(t *testing.T) {
	t.Parallel()
	type doc struct {
		Entry    ArtifactEntry    `yaml:"entry"`
		Mapping  ValuesMapping    `yaml:"mapping"`
		Workload WorkloadTemplate `yaml:"workload"`
	}
	const in = "entry:\n  $import: files/x.yaml\nmapping:\n  $import: files/m.yaml\nworkload:\n  $import: files/w.yaml\n"
	var first doc
	if err := yaml.Unmarshal([]byte(in), &first); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// The rewrite a catalog load performs: Import becomes absolute, the authored
	// value stays.
	first.Entry.Import = "/machine/dir/files/x.yaml"
	first.Mapping.Import = "/machine/dir/files/m.yaml"
	first.Workload.Import = "/machine/dir/files/w.yaml"

	out, err := yaml.Marshal(first)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(out), "/machine/dir") {
		t.Errorf("the marshalled document carries the resolved path:\n%s", out)
	}
	var second doc
	if err := yaml.Unmarshal(out, &second); err != nil {
		t.Fatalf("unmarshal the marshalled document: %v", err)
	}
	if second.Entry.AuthoredImport != "files/x.yaml" || second.Mapping.AuthoredImport != "files/m.yaml" ||
		second.Workload.AuthoredImport != "files/w.yaml" {
		t.Errorf("the authored values did not survive: %+v", second)
	}
	again, err := yaml.Marshal(second)
	if err != nil {
		t.Fatalf("marshal again: %v", err)
	}
	if string(again) != string(out) {
		t.Errorf("marshalling is not idempotent:\n%s\nthen\n%s", out, again)
	}
}
