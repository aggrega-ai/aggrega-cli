// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// This test reads catalog entities from the aggrega-hub repository checked out
// beside this one, as the compose-bridge end-to-end test does.

package compiler_test

import (
	"strings"
	"testing"
)

// TestBridgeDecisionAgreesWithNodeNetworkPlacement builds the compose-bridge
// fixture under several namespace placements and holds the shipped
// compose/bridge FeatureRecipe's "is this edge bridged" comparison equal to the
// network placement the Compose assembler writes: a consumer is rewritten to
// the gateway exactly when it and its provider join no network in common in the
// emitted file. The two sides each restate the rule that two nodes share a
// network exactly where the namespace, else the assembly path, they select is
// the same, so only this test notices one of them moving without the other.
func TestBridgeDecisionAgreesWithNodeNetworkPlacement(t *testing.T) {
	t.Parallel()
	const (
		servicesBlock = "          annotations:\n            aggrega.ai/namespace: \"services\"\n"
		dataBlock     = "          annotations:\n            aggrega.ai/namespace: \"data\"\n"
	)
	drop := func(blocks ...string) func(string) string {
		return func(release string) string {
			for _, block := range blocks {
				if strings.Count(release, block) != 1 {
					t.Fatalf("the fixture Release carries %q %d time(s), want 1", block, strings.Count(release, block))
				}
				release = strings.Replace(release, block, "", 1)
			}
			return release
		}
	}
	sameNamespace := func(release string) string {
		if strings.Count(release, dataBlock) != 1 {
			t.Fatalf("the fixture Release carries the data namespace %d time(s), want 1", strings.Count(release, dataBlock))
		}
		return strings.Replace(release, dataBlock, servicesBlock, 1)
	}
	for _, tc := range []struct {
		name string
		edit func(string) string
	}{
		{"different namespaces", func(r string) string { return r }},
		{"same namespace on both boundaries", sameNamespace},
		{"no namespace on either boundary", drop(servicesBlock, dataBlock)},
		{"a namespace on the consumer's boundary only", drop(dataBlock)},
		{"a namespace on the providers' boundary only", drop(servicesBlock)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body, shape := buildComposeBridgeVariant(t, tc.edit)
			consumer, ok := shape.Services["api"]
			if !ok {
				t.Fatalf("no api service\n%s", body)
			}
			for _, edge := range []struct{ provider, variable string }{
				{"db", "DB_HOST"},
				{"cache", "CACHE_HOST"},
			} {
				svc, ok := shape.Services[edge.provider]
				if !ok {
					t.Fatalf("no %s service\n%s", edge.provider, body)
				}
				shared := false
				for _, a := range consumer.Networks {
					for _, b := range svc.Networks {
						if a == b {
							shared = true
						}
					}
				}
				v := consumer.Environment[edge.variable]
				bridged := v == "aggrega-gw" || strings.HasPrefix(v, "aggrega-gw:")
				if bridged == shared {
					t.Errorf("api -> %s: bridged %v while the services share a network %v (api %v, %s %v); want bridged exactly when they share none\n%s",
						edge.provider, bridged, shared, consumer.Networks, edge.provider, svc.Networks, body)
				}
			}
		})
	}
}
