// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package propgen

import (
	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// MustAggregate parses an Aggregate document, failing the test where it does
// not parse.
func MustAggregate(t rapid.TB, document string) *types.Aggregate {
	t.Helper()
	var a types.Aggregate
	if err := yaml.Unmarshal([]byte(document), &a); err != nil {
		t.Fatalf("aggregate parse: %v\n%s", err, document)
	}
	return &a
}

// MustRelease parses a Release document, failing the test where it does not
// parse.
func MustRelease(t rapid.TB, document string) *types.Release {
	t.Helper()
	var r types.Release
	if err := yaml.Unmarshal([]byte(document), &r); err != nil {
		t.Fatalf("release parse: %v\n%s", err, document)
	}
	return &r
}

// MustManifest parses a Manifest document, failing the test where it does not
// parse.
func MustManifest(t rapid.TB, document string) *types.Manifest {
	t.Helper()
	var m types.Manifest
	if err := yaml.Unmarshal([]byte(document), &m); err != nil {
		t.Fatalf("manifest parse: %v\n%s", err, document)
	}
	return &m
}

// DocumentInputs parses an Aggregate document and a Release document, the
// second empty for a build with no Release, into the resolve result and the
// normalized Release a topology build reads, shaped as a real build hands them
// over.
//
// A Release with its components at the root of its spec is folded into the
// synthesized `default` boundary before anything reads it, as loading a Release
// does, and the build and the wiring call below read the one folded document: a
// build handed the raw document while the wiring saw the folded one would read
// a root-level Release as declaring no entries. A Release that declares
// boundaries is left as written.
//
// The resolve result carries the boundary contexts that wiring call produces.
// The Release's edge pass reads each component's boundary path from them, so
// without them every entry would reach no component; the routed-module
// contexts are carried too, because a Release routing a whole module places its
// components only through them.
//
// It names the file the Release was read from, as a real build does, because a
// rule positioning a finding reads it; the name is the same for every document,
// since which name it is carries nothing.
func DocumentInputs(t rapid.TB, aggregate, release string) (*resolver.ResolveResult, types.NormalizedRelease) {
	t.Helper()
	res := &resolver.ResolveResult{Aggregate: MustAggregate(t, aggregate)}
	if release == "" {
		return res, types.NormalizedRelease{}
	}
	normalized := types.NormalizeRelease(MustRelease(t, release))
	res.Release = normalized.Release()
	res.ReleasePath = "release.yaml"
	res.BoundaryInfra, _, res.RoutedAggregateInfra = resolver.WireBoundaryContexts(normalized)
	return res, normalized
}
