// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package composecore_test

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/composecore"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/helmcore"
	"go.yaml.in/yaml/v3"
)

// TestEnvOrderParity_ComposeMatchesHelm is the cross-provider guard for a
// container's environment order: every attachment-read entry (`as: env`) first,
// then every plain variable, each kind in its authored order. Helm needs that
// order, because Kubernetes expands a `$(NAME)` reference in an env value from
// the entries listed before it, so the Secret-read entries must precede the
// plain values that reference them; compose writes the same sequence so one
// Workload renders one environment order on every target. The compose and helm
// synthesizers are independent implementations, so a shared Workload fixture is
// run through both and the rendered env-key sequences are asserted equal to the
// expected sequence AND to each other.
//
// The fixture is built so a wrong rule cannot pass: the variables and the
// attachment-read entries are each authored out of alphabetical order, so a
// sort fails; an `as: file` attachment sits between the two env entries, so a
// file entry leaking into the environment fails; and the expected sequence puts
// both attachment-read entries ahead of every variable, so writing the plain
// variables first fails.
//
// The two providers emit different env shapes (compose `environment:` map, helm
// `env:` list), so the keys are read out of the rendered YAML node tree, where
// document order is authoritative regardless of any map round-trip.
//
// The import of the helm provider's core from the compose provider's core is
// DELIBERATE, and it is the only place one provider's core reaches into
// another's. It is what makes this a cross-check rather than a restatement:
// the two implementations are compared precisely because neither delegates to
// the other, and routing them through a shared helper to satisfy a layering
// preference would blind the comparison — the shared helper would agree with
// itself whatever either provider then did. The import is test-only and reaches
// no production path, so it is invisible to the host binary's dependency
// closure. Do not "fix" the layering here: deleting or rerouting this import
// removes the only test that compares the two.
//
// This import is also why the provider cores share one internal segment of the
// plugin tree instead of each sitting under the guest that consumes it. Go
// admits an internal package only from the subtree that contains it, so a
// per-guest segment would put this import outside the subtree it reaches into
// and the cross-check would stop compiling.
func TestEnvOrderParity_ComposeMatchesHelm(t *testing.T) {
	t.Parallel()

	// Written out literally rather than derived from the fixture, so the rule is
	// stated once here and both providers are compared against it.
	expected := []string{"DB_PASSWORD", "API_TOKEN", "ZEBRA", "ALPHA", "MIDDLE"}

	makeWorkload := func() *types.Workload {
		w := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload"}
		c := types.ContainerSpec{Image: "app:1.0"}
		c.Variables.Set("ZEBRA", "z")
		c.Variables.Set("ALPHA", "a")
		c.Variables.Set("MIDDLE", "m")
		c.Attachments.Set("DB_PASSWORD", types.AttachmentRef{From: "db-credentials", As: "env"})
		c.Attachments.Set("tls-cert", types.AttachmentRef{From: "tls", As: "file", Path: "/etc/tls/cert.pem"})
		c.Attachments.Set("API_TOKEN", types.AttachmentRef{From: "api-credentials", As: "env"})
		w.Containers.Set("main", c)
		return w
	}

	nodeCtx := renderer.NodeRenderContext{
		NodeID:       "api",
		BoundaryPath: "default",
		Provenance: renderer.ProvenanceContext{
			CompilerVersion: "test", AggregateName: "test-agg", ReleaseName: "test-rel",
			Environment: "test-env", AggregateVersion: "1.0.0",
		},
	}

	composeFiles, _, err := composecore.SynthesizeWorkloadCore(makeWorkload(), nodeCtx)
	if err != nil {
		t.Fatalf("compose SynthesizeWorkloadCore: %v", err)
	}
	helmFiles, _, err := helmcore.SynthesizeWorkloadCore(makeWorkload(), renderer.AttachmentProvidesFromContext(nil), nodeCtx)
	if err != nil {
		t.Fatalf("helm SynthesizeWorkloadCore: %v", err)
	}

	composeOrder := composeEnvKeys(t, composeFiles[0].Body)
	helmOrder := helmEnvKeys(t, helmFiles[0].Body)

	if !equalSeq(composeOrder, expected) {
		t.Errorf("compose env order = %v, want %v (attachment-read entries, then variables, each in authored order)", composeOrder, expected)
	}
	if !equalSeq(helmOrder, expected) {
		t.Errorf("helm env order = %v, want %v (attachment-read entries, then variables, each in authored order)", helmOrder, expected)
	}
	if !equalSeq(composeOrder, helmOrder) {
		t.Errorf("cross-engine env order divergence:\n  compose = %v\n  helm    = %v", composeOrder, helmOrder)
	}
}

// composeEnvKeys reads the first service's environment: keys in document order.
func composeEnvKeys(t *testing.T, body []byte) []string {
	t.Helper()
	root := parseDocRoot(t, body)
	services := mapValue(root, "services")
	if services == nil || len(services.Content) < 2 {
		t.Fatalf("compose body has no services: %s", body)
	}
	firstService := services.Content[1] // [0]=key, [1]=value mapping
	env := mapValue(firstService, "environment")
	if env == nil {
		t.Fatalf("compose body has no environment: %s", body)
	}
	keys := make([]string, 0, len(env.Content)/2)
	for i := 0; i < len(env.Content); i += 2 {
		keys = append(keys, env.Content[i].Value)
	}
	return keys
}

// helmEnvKeys reads the first container's env[].name list in document order.
func helmEnvKeys(t *testing.T, body []byte) []string {
	t.Helper()
	root := parseDocRoot(t, body)
	containers := mapValue(mapValue(mapValue(mapValue(root, "spec"), "template"), "spec"), "containers")
	if containers == nil || len(containers.Content) == 0 {
		t.Fatalf("helm body has no containers: %s", body)
	}
	env := mapValue(containers.Content[0], "env")
	if env == nil {
		t.Fatalf("helm body has no env: %s", body)
	}
	keys := make([]string, 0, len(env.Content))
	for _, entry := range env.Content {
		if name := mapValue(entry, "name"); name != nil {
			keys = append(keys, name.Value)
		}
	}
	return keys
}

func parseDocRoot(t *testing.T, body []byte) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		t.Fatalf("yaml unmarshal: %v\n%s", err, body)
	}
	if len(doc.Content) == 0 {
		t.Fatalf("empty yaml document: %s", body)
	}
	return doc.Content[0]
}

// mapValue returns the value node for key in a mapping node, or nil.
func mapValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func equalSeq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
