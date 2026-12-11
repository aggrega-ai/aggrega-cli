// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// runtimeEntity returns a Plugin entity of identity provider/helm at version,
// declaring runtime as its spec.runtime block (nil for none).
func runtimeEntity(version string, runtime *types.PluginRuntime) types.Plugin {
	var p types.Plugin
	p.Metadata.PluginType = "provider"
	p.Metadata.Name = "helm"
	p.Metadata.Version = version
	p.Spec.Runtime = runtime
	return p
}

// TestPluginRuntimeLimitsComposesTheWorkspaceSetting pins the effective-limits
// composition: a field a plugins.runtime entry sets is the limit, above or below
// the entity's own value; a field it leaves out keeps the entity's value; an
// entry that does not apply to the plugin — another identity, or a pin the
// plugin's version falls outside — changes nothing; and with neither an entity
// block nor an entry there are no limits, so the loader's platform default caps
// apply.
func TestPluginRuntimeLimitsComposesTheWorkspaceSetting(t *testing.T) {
	t.Parallel()
	authored := &types.PluginRuntime{MaxMemoryPages: 4096, TimeoutMs: 5000}
	for _, tc := range []struct {
		name     string
		entity   types.Plugin
		settings workspaceconfig.PluginRuntimeSettings
		want     *pluginpath.PluginRuntimeLimits
	}{
		{
			name:   "no entry: the entity's limits",
			entity: runtimeEntity("0.10.6", authored),
			want:   &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 4096, TimeoutMs: 5000},
		},
		{
			name:     "an entry raising the timeout keeps the entity's memory cap",
			entity:   runtimeEntity("0.10.6", authored),
			settings: workspaceconfig.PluginRuntimeSettings{{URI: "provider/helm", TimeoutMs: 300000}},
			want:     &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 4096, TimeoutMs: 300000},
		},
		{
			name:     "an entry lowering the timeout is the limit too",
			entity:   runtimeEntity("0.10.6", authored),
			settings: workspaceconfig.PluginRuntimeSettings{{URI: "provider/helm", TimeoutMs: 1}},
			want:     &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 4096, TimeoutMs: 1},
		},
		{
			name:     "an entry setting both limits replaces both",
			entity:   runtimeEntity("0.10.6", authored),
			settings: workspaceconfig.PluginRuntimeSettings{{URI: "provider/helm", TimeoutMs: 600000, MaxMemoryPages: 8192}},
			want:     &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 8192, TimeoutMs: 600000},
		},
		{
			name:     "an entry over an entity declaring no runtime block",
			entity:   runtimeEntity("0.10.6", nil),
			settings: workspaceconfig.PluginRuntimeSettings{{URI: "provider/helm", MaxMemoryPages: 8192}},
			want:     &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 8192},
		},
		{
			name:     "an entry for another plugin changes nothing",
			entity:   runtimeEntity("0.10.6", authored),
			settings: workspaceconfig.PluginRuntimeSettings{{URI: "provider/terraform", TimeoutMs: 1}},
			want:     &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 4096, TimeoutMs: 5000},
		},
		{
			name:     "an entry whose pin the plugin's version falls outside changes nothing",
			entity:   runtimeEntity("0.10.6", authored),
			settings: workspaceconfig.PluginRuntimeSettings{{URI: "provider/helm:^1.0.0", TimeoutMs: 1}},
			want:     &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 4096, TimeoutMs: 5000},
		},
		{
			name:     "an entry whose exact pin is the plugin's version applies",
			entity:   runtimeEntity("0.10.6", authored),
			settings: workspaceconfig.PluginRuntimeSettings{{URI: "provider/helm:0.10.6", TimeoutMs: 1}},
			want:     &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 4096, TimeoutMs: 1},
		},
		{
			name:   "neither an entity block nor an entry: no limits",
			entity: runtimeEntity("0.10.6", nil),
			want:   nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := PluginRuntimeLimits(tc.entity, tc.settings)
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("PluginRuntimeLimits = %+v; want nil, so the platform default caps apply", *got)
			case tc.want != nil && got == nil:
				t.Fatalf("PluginRuntimeLimits = nil; want %+v", *tc.want)
			case tc.want != nil && *got != *tc.want:
				t.Fatalf("PluginRuntimeLimits = %+v; want %+v", *got, *tc.want)
			}
		})
	}
}

// TestUnauthoredRuntimeLimitsReadsOnlyAnUnversionedEntry pins the limits of a
// plugin the compiler loads by identity without an entity: an entry written
// without a version applies, and a pinned entry does not, since such a plugin
// carries no version for the pin to admit.
func TestUnauthoredRuntimeLimitsReadsOnlyAnUnversionedEntry(t *testing.T) {
	t.Parallel()
	if got := UnauthoredRuntimeLimits("linter/publishing", workspaceconfig.PluginRuntimeSettings{{URI: "linter/publishing", TimeoutMs: 20000}}); got == nil || *got != (pluginpath.PluginRuntimeLimits{TimeoutMs: 20000}) {
		t.Errorf("an unversioned entry: got %+v; want TimeoutMs 20000", got)
	}
	if got := UnauthoredRuntimeLimits("linter/publishing", workspaceconfig.PluginRuntimeSettings{{URI: "linter/publishing:^0.10.0", TimeoutMs: 20000}}); got != nil {
		t.Errorf("a pinned entry: got %+v; want nil", *got)
	}
	if got := UnauthoredRuntimeLimits("linter/publishing", nil); got != nil {
		t.Errorf("no entry: got %+v; want nil", *got)
	}
}
