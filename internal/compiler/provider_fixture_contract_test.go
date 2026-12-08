// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compiler_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// providerFixtureProbe is the slice of a Plugin document the contract guard
// reads. It decodes loosely so a fixture that is not a Plugin is skipped and a
// provider that omits the contract shows up as an empty mapping.
type providerFixtureProbe struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		PluginType string `yaml:"pluginType"`
	} `yaml:"metadata"`
	Spec struct {
		Provider struct {
			Contract struct {
				InputKinds map[string]bool `yaml:"inputKinds"`
			} `yaml:"contract"`
		} `yaml:"provider"`
	} `yaml:"spec"`
}

// providersWithoutInputKinds returns, slash-separated and relative to root,
// every provider Plugin document under root that declares no input kind.
func providersWithoutInputKinds(t *testing.T, root string) []string {
	t.Helper()
	var offenders []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".yaml") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		for {
			var doc providerFixtureProbe
			if err := dec.Decode(&doc); err != nil {
				if errors.Is(err, io.EOF) {
					return nil
				}
				// Not a document this guard can read; it is not a provider Plugin.
				return nil
			}
			if doc.Kind != "Plugin" || doc.Metadata.PluginType != "provider" {
				continue
			}
			declared := false
			for _, on := range doc.Spec.Provider.Contract.InputKinds {
				declared = declared || on
			}
			if !declared {
				rel, _ := filepath.Rel(root, path)
				offenders = append(offenders, filepath.ToSlash(rel))
				return nil
			}
		}
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return offenders
}

// TestProviderFixturesDeclareTheirInputKinds keeps every provider Plugin
// fixture declaring the input-kind contract a published provider declares, so
// the engine contract reaches the lint detector as production sends it.
func TestProviderFixturesDeclareTheirInputKinds(t *testing.T) {
	if got := providersWithoutInputKinds(t, "testdata"); len(got) > 0 {
		t.Fatalf("provider Plugin fixtures declare no spec.provider.contract.inputKinds:\n  %s",
			strings.Join(got, "\n  "))
	}
}

// TestProviderFixtureGuardReportsAProviderWithoutInputKinds is the planted
// control: a scratch provider without the contract is named, and one that
// declares it is not.
func TestProviderFixtureGuardReportsAProviderWithoutInputKinds(t *testing.T) {
	dir := t.TempDir()
	const head = "apiVersion: aggrega.ai/v1beta1\nkind: Plugin\nmetadata:\n  name: x\n  version: 1.0.0\n  pluginType: provider\nspec:\n  provider:\n    capabilities:\n      - helm\n"
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("bare.yaml", head)
	write("declared.yaml", head+"    contract:\n      inputKinds:\n        sourced: true\n")
	got := providersWithoutInputKinds(t, dir)
	if len(got) != 1 || got[0] != "bare.yaml" {
		t.Fatalf("offenders = %v, want [bare.yaml]", got)
	}
}
