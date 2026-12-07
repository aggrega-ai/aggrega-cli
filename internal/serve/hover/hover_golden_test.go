// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package hover

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

// compareGolden asserts got matches the committed golden at testdata/<name>.
// Regenerate with AGGREGA_UPDATE_GOLDEN=1.
//
// This is a deliberate near-duplicate of compareGoldenKind in cmd/aggrega: that
// helper lives in package main's tests, which another package cannot import, and
// it keeps the same environment variable so one switch regenerates every golden.
func compareGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	golden := filepath.Join("testdata", name)
	if os.Getenv("AGGREGA_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatalf("mkdir golden dir: %v", err)
		}
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden %s (regenerate with AGGREGA_UPDATE_GOLDEN=1): %v", golden, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s drifted from golden (regenerate with AGGREGA_UPDATE_GOLDEN=1).\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

// TestHoverRendersEachKindGolden pins the rendered markdown of one fixture per
// kind byte for byte; the per-kind tests in hover_test.go state intent, this
// one pins the bytes.
func TestHoverRendersEachKindGolden(t *testing.T) {
	t.Parallel()
	const head = "apiVersion: aggrega.ai/v1beta1\nkind: "
	entity := func(kind, body string) string {
		return head + kind + "\nmetadata:\n  name: sample/" + kind + "\n  version: 1.2.3\n  description: A sample " + kind + ".\n" + body
	}
	cases := []struct {
		name   string
		src    string
		render func(Entity) string
	}{
		{"component", entity("Component", "spec:\n  schema:\n    properties:\n      port:\n        type: integer\n"), Component},
		{"feature", entity("Feature", "spec:\n  schema:\n    properties:\n      minReplicas:\n        type: integer\n"), Feature},
		{"recipe", entity("Recipe", "spec:\n  implements: core/server\n  capability: helm\n  pipeline:\n    - id: step1\n      plugin: p1\n      function: f1\n"), Recipe},
		{"featurerecipe", entity("FeatureRecipe", "spec:\n  implements: feature/autoscaler\n  capability: helm\n  pipeline: []\n"), FeatureRecipe},
		{"aggregate", entity("Aggregate", "spec:\n  components:\n    api:\n      type: core/api\n"), Aggregate},
		{"manifest", entity("Manifest", "spec:\n  mappings:\n    components:\n      type:\n        core/server: recipes/helm-server\n"), Manifest},
		{"schemalibrary", entity("SchemaLibrary", "spec:\n  schemas:\n    A: {}\n"), SchemaLibrary},
		{"mappinglibrary", entity("MappingLibrary", "spec:\n  mappings:\n    EntryA: 'tpl1'\n"), MappingLibrary},
		{"workloadlibrary", entity("WorkloadLibrary", "spec:\n  workloads:\n    web: {}\n"), WorkloadLibrary},
		{"artifactlibrary", entity("ArtifactLibrary", "spec:\n  artifacts:\n    bundle: {}\n"), ArtifactLibrary},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			compareGolden(t, tc.name+".golden.md", []byte(tc.render(parseEntity(t, tc.src))))
		})
	}

	t.Run("componentinstance", func(t *testing.T) {
		src := "type: core/server\ndescription: The payment service.\nvalues:\n  port: 8080\nuses:\n  backend:\n    primary:\n      target: db\nfeatures:\n  scaling:\n    type: feature/autoscaler\n"
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
			t.Fatalf("yaml.Unmarshal: %v", err)
		}
		out := RenderComponentInstance(ComponentInstance{Key: "payment-svc", Instance: doc.Content[0]})
		compareGolden(t, "componentinstance.golden.md", []byte(out))
	})
}
