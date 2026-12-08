// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build integration

package pipeline_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/analyzer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/plugintype"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// The catalog-only example renders a real Docker Compose file (compose = YAML,
// a non-Kubernetes output shape) from standard-library catalog entities. Its
// two services — db (image mariadb:11.4) and web (image adminer:4) — both carry
// bare image references with no registry prefix, so a policy requiring an
// approved-registry prefix rejects the render, while a policy requiring only
// that a service declares an image accepts it.
const (
	// regorusRenderRegistryPolicy denies any Compose service whose image lacks a
	// registry prefix (a '/'). Both rendered services carry bare images, so this
	// fires over the real compose render and halts the build.
	regorusRenderRegistryPolicy = `package aggrega.render

import rego.v1

deny contains msg if {
	some artifact in input.artifacts
	some document in artifact.documents
	some name, service in document.services
	not contains(service.image, "/")
	msg := sprintf("service %v image %v is not from an approved registry", [name, service.image])
}
`

	// regorusRenderImagePresentPolicy denies only a Compose service that declares
	// no image. Both rendered services declare one, so the deny set stays empty
	// and the build proceeds — the compliant path over the real compose render.
	regorusRenderImagePresentPolicy = `package aggrega.render

import rego.v1

deny contains msg if {
	some artifact in input.artifacts
	some document in artifact.documents
	some name, service in document.services
	not service.image
	msg := sprintf("service %v is missing an image", [name])
}
`

	// regorusRenderHTTPSendPolicy calls http.send, which can never return a
	// response inside a plugin, which has no network. The engine is built
	// without it, so the call fails evaluation naming the function rather than
	// evaluating to nothing and leaving this deny silently unfired. The address
	// is one nothing listens on.
	regorusRenderHTTPSendPolicy = `package aggrega.render

import rego.v1

deny contains msg if {
	some artifact in input.artifacts
	response := http.send({"method": "get", "url": "http://127.0.0.1:9/unreachable"})
	msg := sprintf("artifact %v: status %v", [artifact.path, response.status_code])
}
`
)

// loadComposeExampleForSockets loads the catalog-only compose example the way
// a build of it does, returning the inputs and lookups RunPipeline consumes. It
// mirrors the fullstack socket loader but points at the compose example so the
// render-stage policy runs over a real docker-compose.yaml (a non-Kubernetes,
// YAML output shape) rather than Kubernetes manifests.
//
// A build resolves through the lazy backing held to the pins the example's
// release.lock records, so an unversioned type reference lands on the version
// the lockfile pinned rather than the newest the catalog carries, and a core
// provider resolves from the binary's own embedded entity set. This loader does
// the same, over the standard-library catalog as that lockfile saw it
// (catalogAsLocked), so the example keeps exercising the real entities it names.
func loadComposeExampleForSockets(t *testing.T) (pipeline.Inputs, resolver.CatalogLookup, renderer.RecipeLookup, topology.SubAggregateLoader) {
	t.Helper()
	rel, err := resolver.LoadRelease(filepath.Join(catalogOnlyDir(t), "release.yaml"))
	if err != nil {
		t.Fatalf("load release: %v", err)
	}
	manifest, err := resolver.LoadManifest(filepath.Join(catalogOnlyDir(t), "manifest.yaml"))
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	aggPath := filepath.Join(catalogOnlyDir(t), "aggregate.yaml")
	aggBytes, err := os.ReadFile(aggPath)
	if err != nil {
		t.Fatalf("read aggregate: %v", err)
	}
	lf, _, err := lockfile.Load(catalogOnlyDir(t), lockfile.PathFor(filepath.Join(catalogOnlyDir(t), "release.yaml")))
	if err != nil {
		t.Fatalf("load lockfile: %v", err)
	}
	pins, err := catalog.PinsFromLockfile(lf)
	if err != nil {
		t.Fatalf("lockfile pins: %v", err)
	}
	cat := catalog.NewLazyLookup(catalogOnlyDir(t), t.TempDir(), []string{catalogAsLocked(t, hubCatalogPath(t), lf)}, nil)
	cat.SetPins(pins)
	inputs := pipeline.Inputs{
		Release:           rel,
		Manifest:          manifest,
		AggregateRawBytes: aggBytes,
		AggregatePath:     aggPath,
		Lockfile:          lf,
		WorkspaceRoot:     catalogOnlyDir(t),
		WorkspaceConfig:   fixtureWorkspaceConfig(),
		PluginPins:        pluginpath.NoPins(),
		CompilerVersion:   fixtureCompilerVersion,
		Display:           processStderr{},
	}
	return inputs, cat.AsCatalogLookup(), cat.RecipeLookupWithManifest(manifest), cat.SubAggregateLoader()
}

// regorusRenderPolicyInputs clones the compose-example inputs and attaches the
// real render-stage embedded-Rego adapter at the policy socket, writing the
// given Rego to a temp file and naming it as the attachment's source. The guest
// is built on demand from its own source under its pinned toolchain; the
// artifact is not committed.
func regorusRenderPolicyInputs(t *testing.T, rego string) (pipeline.Inputs, resolver.CatalogLookup, renderer.RecipeLookup, topology.SubAggregateLoader) {
	t.Helper()
	inputs, buildLookup, recipeLookup, subAgg := loadComposeExampleForSockets(t)
	srcDir := t.TempDir()
	srcPath := filepath.Join(srcDir, "policy.rego")
	if err := os.WriteFile(srcPath, []byte(rego), 0o644); err != nil {
		t.Fatalf("write rego: %v", err)
	}
	inputs.WorkspaceConfig.Plugins.Governance = []workspaceconfig.PluginRef{{
		URI:  "proof://policy-regorus-render",
		Role: plugintype.RoleRenderVerdict,
		With: &workspaceconfig.PluginRefWith{Sources: []string{srcPath}},
	}}
	inputs.PluginPathLookup = fixtureSocketLookup(t, buildLookup, map[string]string{
		"proof://policy-regorus-render": "policy-regorus-render-rust.wasm",
	})
	return inputs, buildLookup, recipeLookup, subAgg
}

// runRegorusRenderPolicy builds the guest, attaches it, and runs the pipeline.
// It builds the guest first so a toolchain-absent skip lands cleanly before the
// pipeline runs.
func runRegorusRenderPolicy(t *testing.T, rego string) (*pipeline.Result, error) {
	t.Helper()
	wasmtest.EnsureFixtureBuilt(t, "policy-regorus-render-rust.wasm")
	inputs, buildLookup, recipeLookup, subAgg := regorusRenderPolicyInputs(t, rego)
	return runPipelineCompleted(context.Background(), inputs, buildLookup, recipeLookup, subAgg, pipeline.Options{})
}

// TestRegorusRenderPolicyDenyHaltsE2E proves the adapter evaluates operator Rego
// over a real, non-Kubernetes compose render and halts the build when the policy
// rejects: a policy requiring an approved-registry image prefix rejects both
// rendered services (bare mariadb/adminer images), which halts loudly carrying
// ErrPolicyViolation and a message naming a real rendered service and its image
// — proving the adapter parsed the actual compose output, not an empty payload.
func TestRegorusRenderPolicyDenyHaltsE2E(t *testing.T) {
	_, err := runRegorusRenderPolicy(t, regorusRenderRegistryPolicy)
	if err == nil {
		t.Fatalf("violating compose render: expected a halt, got nil")
	}
	if !errors.Is(err, analyzer.ErrPolicyViolation()) {
		t.Fatalf("violating halt not errors.Is ErrPolicyViolation: %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "is not from an approved registry") {
		t.Errorf("violating halt does not carry the policy deny message:\n%v", msg)
	}
	// The message must prove the policy evaluated the real parsed compose output:
	// the deny interpolates a real service name and its rendered image.
	if !strings.Contains(msg, "mariadb") && !strings.Contains(msg, "adminer") {
		t.Errorf("violating halt does not name a real rendered service image (mariadb/adminer):\n%v", msg)
	}
}

// TestRegorusRenderPolicyCompliantProceedsE2E proves a compliant policy — one
// whose deny guard never holds over the real compose render — passes: the build
// completes and produces artifacts, and a second build of identical input is
// byte-identical (the policy emits no verdict and does not perturb output).
func TestRegorusRenderPolicyCompliantProceedsE2E(t *testing.T) {
	res, err := runRegorusRenderPolicy(t, regorusRenderImagePresentPolicy)
	if err != nil {
		t.Fatalf("compliant compose render: unexpected halt: %v", err)
	}
	if res == nil || len(res.Artifacts) == 0 {
		t.Fatalf("compliant compose render produced no artifacts")
	}
	// Prove the render is really the compose output the policy reasoned over.
	var sawCompose bool
	for path := range res.Artifacts {
		if strings.HasSuffix(path, "compose/docker-compose.yaml") {
			sawCompose = true
		}
	}
	if !sawCompose {
		t.Fatalf("compliant build did not render a docker-compose.yaml; artifacts: %v", artifactPaths(res.Artifacts))
	}

	res2, err := runRegorusRenderPolicy(t, regorusRenderImagePresentPolicy)
	if err != nil {
		t.Fatalf("compliant compose render (second build): %v", err)
	}
	assertArtifactsByteIdentical(t, res.Artifacts, res2.Artifacts)
}

// TestRegorusRenderPolicyHTTPSendFaultsNamingItE2E proves a render-stage policy
// calling http.send halts the build as a fault naming the function — not as a
// deny verdict, and not as a silent pass with the deny rule never firing.
func TestRegorusRenderPolicyHTTPSendFaultsNamingItE2E(t *testing.T) {
	res, err := runRegorusRenderPolicy(t, regorusRenderHTTPSendPolicy)
	if err == nil {
		t.Fatalf("http.send render policy: expected a halt, got nil (the deny rule silently not firing is the exact failure this guards)")
	}
	if errors.Is(err, analyzer.ErrPolicyViolation()) {
		t.Fatalf("http.send halt was routed as a policy verdict (ErrPolicyViolation); it must be a build fault:\n%v", err)
	}
	if !strings.Contains(err.Error(), "http.send") {
		t.Errorf("http.send halt does not name the function:\n%v", err)
	}
	if res != nil && len(res.Artifacts) > 0 {
		t.Errorf("http.send render policy produced artifacts; the build must have halted")
	}
}

// artifactPaths returns the artifact paths for a diagnostic message.
func artifactPaths(files map[string][]byte) []string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	return paths
}

// catalogAsLocked copies the catalog tree at src into a temporary directory,
// leaving out every version of a Component, Feature, Recipe or FeatureRecipe
// that lf pins another version of. A build resolves through the registry, which
// serves the pinned versions; the catalog directory carries every published
// version, and a directory is read ahead of the pins, so an unversioned
// reference would otherwise resolve to the newest one.
func catalogAsLocked(t testing.TB, src string, lf *lockfile.Lockfile) string {
	t.Helper()
	kindDirs := map[string]string{
		"component":      "component",
		"feature":        "feature",
		"recipe":         "recipe",
		"feature_recipe": "feature-recipe",
	}
	pinned := map[string]map[string]bool{}
	for _, e := range lf.Entities {
		kindDir, ok := kindDirs[e.Kind]
		if !ok || e.ResolvedVersion == "" {
			continue
		}
		dir := filepath.Join(kindDir, filepath.FromSlash(types.ParseVersionPin(e.URI).Base()))
		if pinned[dir] == nil {
			pinned[dir] = map[string]bool{}
		}
		pinned[dir][e.ResolvedVersion] = true
	}
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if versions, ok := pinned[filepath.Dir(rel)]; ok && !versions[d.Name()] {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatalf("copy catalog as locked: %v", err)
	}
	return dst
}

// catalogOnlyDir is the standard-library compose example, in the aggrega-docs
// repository checked out beside this one. It skips t, naming the repository,
// when that checkout is absent.
func catalogOnlyDir(t testing.TB) string {
	t.Helper()
	return wasmtest.SiblingPath(t, "aggrega-docs", "language-reference", "examples", "catalog-only")
}

// hubCatalogPath is the standard-library catalog the compose example resolves
// against, exactly as the example's documented build command (`aggrega build
// --catalog <hub>`) loads it, in the aggrega-hub repository checked out beside
// this one. It skips t, naming the repository, when that checkout is absent.
func hubCatalogPath(t testing.TB) string {
	t.Helper()
	return wasmtest.SiblingPath(t, "aggrega-hub", "aggrega-catalog")
}
