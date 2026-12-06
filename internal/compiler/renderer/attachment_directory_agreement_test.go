// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"encoding/json"
	"path"
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// capturingAssembler is a nesting provider that records every BoundaryInfo its
// group's assembler is handed, so a test can compare the directory the render
// reports for a contributor with where the render wrote that contributor's files.
type capturingAssembler struct {
	*heldPassProvider
	infos []BoundaryInfo
}

func (c *capturingAssembler) AssembleBoundary(ctx context.Context, info BoundaryInfo) (map[string]AssembledFile, error) {
	c.infos = append(c.infos, info)
	return c.heldPassProvider.AssembleBoundary(ctx, info)
}

// attachmentContributor names the one contributor the groups reported a directory
// for that is not one of the components' own ids: the attachment, whose key is the
// compiler's own and not a name the author wrote.
func attachmentContributor(t *testing.T, infos []BoundaryInfo, componentIDs ...string) string {
	t.Helper()
	var found []string
	for _, info := range infos {
		for id := range info.NodeOutputDirectory {
			if !slices.Contains(componentIDs, id) && !slices.Contains(found, id) {
				found = append(found, id)
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("want exactly one attachment contributor reported a directory, got %q", found)
	}
	return found[0]
}

// requirePlacedUnderReportedDirectory fails unless every contributor holding
// placed files and a reported directory has each of those files written directly
// beneath that directory in the render's output.
func requirePlacedUnderReportedDirectory(
	t *testing.T, result *RenderResult, infos []BoundaryInfo, wantContributor string,
) {
	t.Helper()
	checked := false
	for _, info := range infos {
		dir, ok := info.NodeOutputDirectory[wantContributor]
		if !ok {
			continue
		}
		if len(info.PlacedByNode[wantContributor]) == 0 {
			t.Fatalf("contributor %q reports directory %q but placed no files; nothing to compare", wantContributor, dir)
		}
		prefix := ""
		if info.BoundaryPath != "" {
			prefix = info.BoundaryPath + "/"
		}
		for _, f := range info.PlacedByNode[wantContributor] {
			want := prefix + dir + "/" + f.Name
			if _, present := result.Files[want]; !present {
				t.Errorf("contributor %q reports directory %q, yet its file %q is not written at %q; output paths %v",
					wantContributor, dir, f.Name, want, heldPassFileKeys(result.Files))
			} else if path.Dir(want) != path.Clean(prefix+dir) { // a bundle entry named "key/file" nests one level deeper
				t.Errorf("file %q is not directly under %q", want, dir)
			}
		}
		checked = true
	}
	if !checked {
		t.Fatalf("no group reported a directory for contributor %q", wantContributor)
	}
}

// TestNesting_ComponentAttachmentFilesSitUnderTheDirectoryReported renders a
// component-scope attachment through a nesting group and holds that the files it
// placed sit directly under the directory the group told its assembler for it.
func TestNesting_ComponentAttachmentFilesSitUnderTheDirectoryReported(t *testing.T) {
	t.Parallel()

	prov := &capturingAssembler{heldPassProvider: &heldPassProvider{assembly: "nest"}}
	result := renderHeldPassWith(t, prov, []heldPassNode{
		{id: "api", attachments: []heldPassAttachment{{instance: "guard"}}},
		{id: "db"},
	}, nil, parityTemplate)

	requirePlacedUnderReportedDirectory(t, result, prov.infos, attachmentContributor(t, prov.infos, "api", "db"))
}

// TestNesting_BoundaryAttachmentFilesSitUnderTheDirectoryReported does the same
// for a boundary-scope attachment, whose directory is composed from its instance
// name alone, beside a component sharing its group.
func TestNesting_BoundaryAttachmentFilesSitUnderTheDirectoryReported(t *testing.T) {
	t.Parallel()

	const (
		boundary = "cluster"
		featType = "core/feature/aux"
	)
	nodes := types.OrderedMap[types.IRNode]{}
	nodes.Set("api", types.IRNode{Component: "core/probe/api", ResolvedVersion: "1.0.0", BoundaryPath: boundary})

	boundaryFeatures := types.OrderedMap[types.BoundaryFeature]{}
	boundaryFeatures.Set("aux", types.BoundaryFeature{Type: featType, Infra: types.OrderedMap[any]{}})
	cluster := types.Boundary{
		Directory:  "dist/cluster",
		Features:   boundaryFeatures,
		Components: types.OrderedMap[types.BoundaryComponent]{},
		Boundaries: types.OrderedMap[types.Boundary]{},
	}
	cluster.Components.Set("api", types.BoundaryComponent{})
	boundaries := types.OrderedMap[types.Boundary]{}
	boundaries.Set(boundary, cluster)

	proj := types.OrderedMap[types.IRBoundaryFeature]{}
	proj.Set("aux", types.IRBoundaryFeature{Type: featType, Infra: types.OrderedMap[any]{}})
	bfProj := types.OrderedMap[types.OrderedMap[types.IRBoundaryFeature]]{}
	bfProj.Set(boundary, proj)

	apiFV := types.OrderedMap[types.IRFeatureEntry]{}
	apiFV.Set("aux", types.IRFeatureEntry{Type: featType})
	fvm := types.OrderedMap[types.OrderedMap[types.IRFeatureEntry]]{}
	fvm.Set("api", apiFV)

	input := RendererInput{
		Graph: &types.IRGraph{
			Metadata: types.IRMetadata{AggregateName: "boundary-directory"},
			Spec: types.IRSpec{
				Nodes:                nodes,
				ValuesMapping:        types.OrderedMap[json.RawMessage]{},
				InfraMapping:         types.OrderedMap[json.RawMessage]{},
				FeatureValuesMapping: fvm,
				BoundaryFeatures:     bfProj,
				Provenance:           types.IRProvenance{CompilerVersion: "test"},
			},
		},
		FeatureOrder: ir.FeatureOrder{"api": []string{"aux"}},
		ResolveResult: &resolver.ResolveResult{
			Aggregate: &types.Aggregate{Metadata: types.AggregateMetadata{Name: "boundary-directory"}},
			Release:   &types.Release{Spec: types.ReleaseSpec{Boundaries: boundaries}},
			BoundaryInfra: map[string]*resolver.BoundaryInfra{
				"api": {BoundaryPath: boundary, Directory: "dist/cluster"},
			},
		},
	}

	apiArtifacts := types.OrderedMap[types.ArtifactEntry]{}
	apiArtifacts.Set("api.yaml", types.ArtifactEntry{Inline: "kind: Probe\n"})
	auxArtifacts := types.OrderedMap[types.ArtifactEntry]{}
	auxArtifacts.Set("aux.yaml", types.ArtifactEntry{Inline: "kind: Aux\n"})
	lookup := RecipeLookup{
		Recipe: func(_, componentType string) (*types.Recipe, bool) {
			if componentType != "core/probe/api" {
				return nil, false
			}
			return &types.Recipe{
				Metadata: types.RecipeMetadata{Name: "api-recipe", Version: "1.0.0"},
				Spec:     types.RecipeSpec{Capability: "probe", Implements: componentType, Artifacts: apiArtifacts},
			}, true
		},
		FeatureRecipe: func(_, featureType string) (*types.FeatureRecipe, bool) {
			if featureType != featType {
				return nil, false
			}
			return &types.FeatureRecipe{
				Metadata: types.FeatureRecipeMetadata{Name: "aux-fr", Version: "1.0.0"},
				Spec: types.FeatureRecipeSpec{
					Capability: "probe", Implements: featureType, ExecutionScope: "boundary",
					ValuesMapping: types.ValuesMapping{Inline: `{}`}, Artifacts: auxArtifacts,
				},
			}, true
		},
	}

	prov := &capturingAssembler{heldPassProvider: &heldPassProvider{assembly: "nest"}}
	result, err := RenderAll(context.Background(), input, lookup, func(string) (Provider, error) { return prov, nil })
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	contributor := attachmentContributor(t, prov.infos, "api")
	requirePlacedUnderReportedDirectory(t, result, prov.infos, contributor)
}
