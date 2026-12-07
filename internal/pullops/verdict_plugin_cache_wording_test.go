// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pullops

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/verdicttest"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// answeredLookup is the lookup the walk over verdict plugins resolves through,
// with each of its two plugin questions answered as the row says and every other
// question left to the lookup it wraps.
type answeredLookup struct {
	closure.Lookup
	entity     closure.Resolution
	entityErr  error
	plugin     closure.Resolution
	pluginErr  error
	answerWasm bool
}

func (l answeredLookup) ResolveCatalogEntity(ctx context.Context, uri, kind string) (closure.Resolution, error) {
	if l.entityErr != nil {
		return closure.Resolution{}, l.entityErr
	}
	return l.entity, nil
}

func (l answeredLookup) ResolvePlugin(ctx context.Context, uri, version string) (closure.Resolution, error) {
	if l.answerWasm {
		return l.plugin, l.pluginErr
	}
	return l.Lookup.ResolvePlugin(ctx, uri, version)
}

// TestVerdictPluginCacheFailuresDoNotSaySocket drives each of the four refusals
// the walk over verdict plugins returns — the entity read, the artifact read, the
// resolved entity whose .wasm did not resolve, and the verification of the cached
// plugin — and holds each to naming the plugin as a verdict plugin, the word the
// trust diagnostics use, and never as a "socket plugin".
func TestVerdictPluginCacheFailuresDoNotSaySocket(t *testing.T) {
	t.Parallel()
	alteredWasm := append(append([]byte(nil), verdicttest.HeaderOnlyWasm...), 0x00, 0x01, 0x00)
	cached := closure.Resolution{ResolvedVersion: "1.0.0", ResolutionPath: closure.ResolutionPathCache}
	for _, tc := range []struct {
		name       string
		registries verdictPluginLookup
		lookup     func(base closure.Lookup, seeded verdicttest.Cached) closure.Lookup
		alter      bool
		wantPhrase string
	}{
		{name: "the entity read", registries: askEachRegistry,
			lookup: func(base closure.Lookup, _ verdicttest.Cached) closure.Lookup {
				return answeredLookup{Lookup: base, entityErr: errors.New("entity read failed")}
			}, wantPhrase: "verdict plugin"},
		{name: "the artifact read", registries: askEachRegistry,
			lookup: func(base closure.Lookup, _ verdicttest.Cached) closure.Lookup {
				return answeredLookup{Lookup: base, entity: cached, answerWasm: true, pluginErr: errors.New("artifact read failed")}
			}, wantPhrase: "verdict plugin artifact"},
		{name: "the .wasm that did not resolve", registries: askEachRegistry,
			lookup: func(base closure.Lookup, _ verdicttest.Cached) closure.Lookup {
				return answeredLookup{Lookup: base, entity: cached, answerWasm: true, plugin: closure.Resolution{NotFound: true}}
			}, wantPhrase: "verdict plugin artifact"},
		{name: "the verification", registries: askNoRegistry, alter: true,
			lookup: func(base closure.Lookup, seeded verdicttest.Cached) closure.Lookup {
				return answeredLookup{Lookup: base, entity: closure.Resolution{ResolvedVersion: "1.0.0",
					ManifestDigest: seeded.ManifestDigest, ResolutionPath: closure.ResolutionPathCache}}
			}, wantPhrase: "verdict plugin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			seeded := verdicttest.SeedCached(t, root, filepath.Join(root, "unsearched-catalog"), "linter", "wording-probe", "1.0.0")
			cacheDir := workspaceconfig.Config{}.ResolvedArtifactCacheDir()
			if tc.alter {
				if err := oci.WriteCached(root, cacheDir, oci.PluginArtifactKind(), seeded.Coordinate, seeded.WasmDigest, alteredWasm); err != nil {
					t.Fatalf("alter the cached .wasm: %v", err)
				}
			}
			lazy := catalog.NewLazyLookup(root, cacheDir, nil, nil)
			lookup := tc.lookup(lazy.ClosureLookup(nil, root, cacheDir, nil, nil, nil), seeded)
			cfg := verdictSignatureConfig(nil, true)
			cfg.Plugins.Linter = []workspaceconfig.PluginRef{{URI: seeded.URI}}
			asked := 0
			_, err := cacheVerdictSocketPlugins(context.Background(), cfg, lookup,
				pipeline.CatalogPluginArtifacts(root, cfg, lazy.PluginColocatedDirs()), lazy, root, cacheDir,
				countingTarget(&asked), tc.registries, &bytes.Buffer{})
			if err == nil {
				t.Fatal("the walk must refuse")
			}
			if got := err.Error(); !strings.Contains(got, tc.wantPhrase) || strings.Contains(got, "socket plugin") {
				t.Errorf("the refusal must say %q and never \"socket plugin\"; got %q", tc.wantPhrase, got)
			}
		})
	}
}
