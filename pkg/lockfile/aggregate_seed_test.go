// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lockfile

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestAggregateSeedExcludesARegistryResolvedAggregate pins the one rule for the
// closure's external tier: an Aggregate resolved through the registry is seeded
// through the registry tier, so it is absent here, while the Manifest (which has
// no registry tier) is always present.
func TestAggregateSeedExcludesARegistryResolvedAggregate(t *testing.T) {
	rel := &types.Release{}
	rel.Spec.Aggregate = "shop"
	rel.Spec.Manifest = "shop-manifest"
	aggKey := closure.EntityKey{Kind: closure.KindAggregate, URI: "shop"}
	manKey := closure.EntityKey{Kind: closure.KindManifest, URI: "shop-manifest"}

	got := AggregateSeed(rel, []byte("agg"), []byte("man"), true)
	if _, ok := got[aggKey]; ok {
		t.Errorf("registry-resolved: Aggregate key must be omitted, got %v", got)
	}
	if string(got[manKey]) != "man" {
		t.Errorf("registry-resolved: Manifest key must be kept, got %v", got)
	}

	got = AggregateSeed(rel, []byte("agg"), []byte("man"), false)
	if string(got[aggKey]) != "agg" || string(got[manKey]) != "man" {
		t.Errorf("not registry-resolved: both keys expected, got %v", got)
	}
}
