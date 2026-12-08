// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package enginefactory_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer/enginefactory"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// embeddedHelmRoute is a catalog serving one provider-rendering Plugin for the
// "helm" capability and a plugin lookup resolving every coordinate to the
// embedded helm guest, so an engine the factory hands out loads a real guest.
func embeddedHelmRoute(t *testing.T) (resolver.CatalogLookup, pluginpath.Lookup) {
	t.Helper()
	var uri string
	for _, u := range embedded.URIs() {
		if strings.HasSuffix(u, "/helm") {
			uri = u
		}
	}
	if uri == "" {
		t.Fatalf("no embedded helm guest; embedded URIs: %v", embedded.URIs())
	}
	catalog := resolver.CatalogLookup{
		ProviderPlugin: func(string) (types.Plugin, bool, error) {
			return types.Plugin{
				APIVersion: "aggrega.ai/v1beta1",
				Kind:       "Plugin",
				Metadata:   types.PluginMetadata{Name: "helm-runtest", Version: "1.0.0", PluginType: "provider"},
				Spec: types.PluginSpec{
					AbiVersion: "v1beta1",
					Provider:   types.PluginProvider{Capabilities: []string{"helm"}},
					Exports:    []types.PluginExport{{Name: "render_node"}},
				},
			}, true, nil
		},
	}
	lookup := func(string) (pluginpath.ResolvedPlugin, error) {
		b, ok := embedded.Lookup(uri)
		if !ok {
			return pluginpath.ResolvedPlugin{}, fmt.Errorf("no embedded guest for %q", uri)
		}
		return pluginpath.ResolvedPlugin{
			Bytes:  b,
			URI:    uri,
			Tier:   pluginpath.TierEmbed,
			Limits: &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 4096},
		}, nil
	}
	return catalog, lookup
}

// TestAStoppedRunsCapabilityQueryDescribesNothing holds the capability queries
// of an engine the factory hands out to the run's context. A capability query
// can be the first thing to reach a provider — one only a FeatureRecipe binds is
// neither warmed nor asked for a rendered name — and a query made after the run
// stopped describes nothing and claims nothing, where a live run's query
// describes the guest once.
//
// The live control comes first and is fatal: it shows the count moves at all,
// so the stopped arm's zero is the stop's doing rather than a counter that never
// fires.
//
// A planted defect makes this fail: describe a capability query under a
// background context rather than the run's, and the stopped run's query
// describes the guest to completion.
func TestAStoppedRunsCapabilityQueryDescribesNothing(t *testing.T) {
	catalog, lookup := embeddedHelmRoute(t)
	var describes int64
	loader := wasm.NewCachingLoader(nil)
	loader.OnDescribe = func(string) { atomic.AddInt64(&describes, 1) }

	factory, _, closeEngines := enginefactory.NewHybrid(t.Context(), catalog, lookup, loader)
	t.Cleanup(func() { _ = closeEngines(context.Background()) })
	engine, err := factory("helm")
	if err != nil {
		t.Fatalf("the live run's factory handed out no engine: %v", err)
	}
	if caps := engine.Contract(); !caps.Synthesized {
		t.Fatalf("the live run's query claims no synthesized input kind (%+v); the helm guest "+
			"renders a workload, so the arm below would measure nothing", caps)
	}
	if got := atomic.LoadInt64(&describes); got != 1 {
		t.Fatalf("the live run's query described the guest %d times; want 1, or the stopped arm "+
			"below measures nothing", got)
	}

	run, stop := context.WithCancel(context.Background())
	stopped, _, closeStopped := enginefactory.NewHybrid(run, catalog, lookup, loader)
	t.Cleanup(func() { _ = closeStopped(context.Background()) })
	engine, err = stopped("helm")
	if err != nil {
		t.Fatalf("the factory handed out no engine: %v", err)
	}
	stop()
	if caps := engine.Contract(); caps.Sourced || caps.Synthesized || caps.ArtifactsStandalone {
		t.Errorf("a stopped run's query reported a claim (%+v): its describe did not see the stop", caps)
	}
	if got := atomic.LoadInt64(&describes) - 1; got != 0 {
		t.Errorf("a stopped run's capability query described the guest %d times; want 0: the "+
			"query described under a context the run's stop could not end", got)
	}
}

// TestHandingAnEngineOutLoadsNothing holds the factory to handing engines out
// without loading their guests. A build that reports plugin compilation warms
// each provider its Recipes bind before rendering, and the warm is where a cold
// guest compiles and where the build's progress shows that compilation; a guest
// loaded or described when its engine is handed out would compile ahead of the
// warm, leaving the warm a cache hit the progress never shows.
//
// A planted defect makes this fail: describe the guest when the factory hands
// its engine out, and the hand-out loads and describes it before any warm runs.
func TestHandingAnEngineOutLoadsNothing(t *testing.T) {
	catalog, lookup := embeddedHelmRoute(t)
	var loads, describes int64
	loader := wasm.NewCachingLoader(nil)
	loader.OnLoad = func(string) { atomic.AddInt64(&loads, 1) }
	loader.OnDescribe = func(string) { atomic.AddInt64(&describes, 1) }

	factory, _, closeEngines := enginefactory.NewHybrid(t.Context(), catalog, lookup, loader)
	t.Cleanup(func() { _ = closeEngines(context.Background()) })
	engine, err := factory("helm")
	if err != nil {
		t.Fatalf("the factory handed out no engine: %v", err)
	}
	if l, d := atomic.LoadInt64(&loads), atomic.LoadInt64(&describes); l != 0 || d != 0 {
		t.Errorf("handing the engine out loaded the guest %d times and described it %d times; want "+
			"neither, so the warm is where a cold guest compiles", l, d)
	}

	warmer, ok := engine.(interface{ Warm(context.Context) error })
	if !ok {
		t.Fatalf("the engine the factory handed out (%T) cannot be warmed", engine)
	}
	if err := warmer.Warm(t.Context()); err != nil {
		t.Fatalf("warm: %v", err)
	}
	if got := atomic.LoadInt64(&loads); got == 0 {
		t.Errorf("the warm loaded nothing: the hand-out already held the guest the warm compiles")
	}
}
