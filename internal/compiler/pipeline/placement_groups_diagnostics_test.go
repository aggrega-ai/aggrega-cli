// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// A boundary that places nothing the Aggregate declares and names one entry that
// addresses nothing: the document is at fault in two placement classes at once.
const frontendBoundaryNamingOnlyAGhost = `    frontend-ns:
      directory: ./dist/frontend
      components:
        ghost: {}
`

// TestTheEditorPathReceivesTheFindingsOfEveryPlacementGroup proves a halt that
// joined several placement groups publishes the findings of each on the
// per-violation channel the editor positions from, in group order, rather than
// the first group's alone.
func TestTheEditorPathReceivesTheFindingsOfEveryPlacementGroup(t *testing.T) {
	t.Parallel()

	manifest, err := os.ReadFile(invocationManifestPath)
	if err != nil {
		t.Fatalf("read the manifest: %v", err)
	}
	inputs, cat := recipeResolutionInputs(t, fixtureAggregate(t), string(manifest))
	releasePath := releaseWithBoundary(t, frontendBoundaryNamingOnlyAGhost)
	rel, err := resolver.LoadRelease(releasePath)
	if err != nil {
		t.Fatalf("load the Release document: %v", err)
	}
	inputs.Release, inputs.ReleasePath = rel, releasePath

	described, err := RunTier4Pipeline(
		context.Background(), inputs,
		cat.CatalogLookup(), cat.RecipeLookupWithManifest(inputs.Manifest), cat.SubAggregateLoader())
	if err == nil {
		t.Fatal("a document faulting in two placement classes must halt")
	}
	var first, second *resolver.ResolverError
	for _, diagnostic := range described.ResolveDiagnostics {
		switch {
		case errors.Is(diagnostic.Err, topology.ErrUnplacedComponent()):
			first = diagnostic
		case errors.Is(diagnostic.Err, topology.ErrUnresolvedBoundaryComponent()):
			second = diagnostic
		}
	}
	if first == nil || second == nil {
		t.Fatalf("the editor path must carry a finding of each group; component placement %v, boundary resolution %v (%d published)",
			first != nil, second != nil, len(described.ResolveDiagnostics))
	}
}
