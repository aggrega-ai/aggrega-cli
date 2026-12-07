// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

const fixtureDir = "../../../internal/compiler/testdata/fullstack-app/"

// TestResolveAndValidateRefusesNilWorkspaceConfig holds that the exported resolve
// entry refuses a run that supplied no workspace configuration, with the same
// condition the graph entry refuses it with, instead of dereferencing it.
func TestResolveAndValidateRefusesNilWorkspaceConfig(t *testing.T) {
	rel, err := resolver.LoadRelease(fixtureDir + "release.yaml")
	if err != nil {
		t.Fatalf("load release: %v", err)
	}
	manifest, err := resolver.LoadManifest(fixtureDir + "manifest.yaml")
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	aggBytes, err := os.ReadFile(fixtureDir + "aggregate.yaml")
	if err != nil {
		t.Fatalf("read aggregate: %v", err)
	}
	cat, err := catalog.LoadAll("", fixtureDir+"catalog")
	if err != nil {
		t.Fatalf("catalog load: %v", err)
	}
	if extErrs := cat.ResolveAllExtends(); len(extErrs) > 0 {
		t.Fatalf("catalog extends: %v", extErrs[0])
	}
	inputs := Inputs{
		Release:           rel,
		Manifest:          manifest,
		AggregateRawBytes: aggBytes,
		AggregatePath:     fixtureDir + "aggregate.yaml",
		PluginPins:        pluginpath.NoPins(),
		CompilerVersion:   "0.1.0",
	}
	reached := false
	err = ResolveAndValidate(context.Background(), inputs, cat.CatalogLookup(),
		cat.RecipeLookupWithManifest(manifest).Recipe,
		func(*resolver.ResolveResult) error { reached = true; return nil })
	if !errors.Is(err, errNoWorkspaceConfig) {
		t.Fatalf("err = %v; want the no-workspace-configuration refusal", err)
	}
	if reached {
		t.Fatal("the continuation ran: the refusal did not precede the resolve")
	}

	graphErr := buildGraphCollectingFindings(context.Background(), inputs,
		cat.CatalogLookup(), renderer.RecipeLookup{}, nil, func(*GraphScope) error { return nil })
	if !errors.Is(graphErr, errNoWorkspaceConfig) {
		t.Fatalf("graph entry err = %v; want the same refusal", graphErr)
	}
}
