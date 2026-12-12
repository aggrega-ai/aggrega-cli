// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// runtimeOf resolves the workspace at root from start and returns the composed
// plugins.runtime list.
func runtimeOf(t *testing.T, root, start string) workspaceconfig.PluginRuntimeSettings {
	t.Helper()
	rw, err := resolveIsolated(t, root, start)
	if err != nil {
		t.Fatalf("Resolve from %q: %v", start, err)
	}
	return rw.Config().Plugins.Runtime
}

// TestPluginRuntimeAppendOnly: a file writing only plugins.runtime_append, with
// no plugins.runtime anywhere, resolves to the appended entries in author order.
func TestPluginRuntimeAppendOnly(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, workspaceconfig.ConfigFilename), `workspace: {}
plugins:
  runtime_append:
    - uri: provider/helm
      timeoutMs: 600000
    - uri: linter/publishing
      maxMemoryPages: 2048
`)
	want := workspaceconfig.PluginRuntimeSettings{
		{URI: "provider/helm", TimeoutMs: 600000},
		{URI: "linter/publishing", MaxMemoryPages: 2048},
	}
	if got := runtimeOf(t, root, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins.runtime resolved to %+v; want %+v", got, want)
	}
}

// TestPluginRuntimeAppendWithBaseInOneFile: runtime and runtime_append in one
// file compose as the base list followed by the appended entries.
func TestPluginRuntimeAppendWithBaseInOneFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, workspaceconfig.ConfigFilename), `workspace: {}
plugins:
  runtime:
    - uri: provider/helm
      timeoutMs: 600000
  runtime_append:
    - uri: provider/terraform
      timeoutMs: 90000
`)
	want := workspaceconfig.PluginRuntimeSettings{
		{URI: "provider/helm", TimeoutMs: 600000},
		{URI: "provider/terraform", TimeoutMs: 90000},
	}
	if got := runtimeOf(t, root, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins.runtime resolved to %+v; want %+v", got, want)
	}
}

// TestPluginRuntimeAppendComposesInCascadeOrder: a global runtime list, a
// project runtime_append entry for another plugin and a CI-owned overlay's
// runtime_append entry compose in cascade order, and the overlay's `runtime`
// list, which it is not read for, adds nothing.
func TestPluginRuntimeAppendComposesInCascadeOrder(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, "global", "aggrega", "config.yaml"), `plugins:
  runtime:
    - uri: provider/helm
      timeoutMs: 600000
`)
	write(t, filepath.Join(root, workspaceconfig.ConfigFilename), `workspace: {}
plugins:
  runtime_append:
    - uri: provider/terraform
      timeoutMs: 90000
`)
	write(t, filepath.Join(root, workspaceconfig.AppendCIConfigFilename), `plugins:
  runtime:
    - uri: provider/never
      timeoutMs: 1
  runtime_append:
    - uri: linter/publishing
      timeoutMs: 20000
`)
	want := workspaceconfig.PluginRuntimeSettings{
		{URI: "provider/helm", TimeoutMs: 600000},
		{URI: "provider/terraform", TimeoutMs: 90000},
		{URI: "linter/publishing", TimeoutMs: 20000},
	}
	if got := runtimeOf(t, root, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins.runtime resolved to %+v; want %+v", got, want)
	}
}

// TestPluginRuntimeAppendLaterFileReplacesWholeEntry: where two files name one
// plugin identity, the entry of the file read later replaces the earlier entry
// as a whole, in its place — a limit the later entry leaves out is not carried
// over from the earlier one, and a different version pin does not make it a
// different plugin.
func TestPluginRuntimeAppendLaterFileReplacesWholeEntry(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, workspaceconfig.ConfigFilename), `workspace: {}
plugins:
  runtime:
    - uri: provider/helm
      timeoutMs: 600000
      maxMemoryPages: 8192
    - uri: provider/terraform:^1.0.0
      timeoutMs: 90000
`)
	write(t, filepath.Join(root, workspaceconfig.AppendCIConfigFilename), `plugins:
  runtime_append:
    - uri: provider/terraform
      maxMemoryPages: 4096
    - uri: provider/helm
      timeoutMs: 1800000
`)
	want := workspaceconfig.PluginRuntimeSettings{
		{URI: "provider/helm", TimeoutMs: 1800000},
		{URI: "provider/terraform", MaxMemoryPages: 4096},
	}
	if got := runtimeOf(t, root, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins.runtime resolved to %+v; want %+v", got, want)
	}
}

// TestPluginRuntimeAppendLayersWithNearerBase: a nearer file that writes
// runtime replaces the farther list, while runtime_append written in the farther
// file still joins it, as every other companion does.
func TestPluginRuntimeAppendLayersWithNearerBase(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, workspaceconfig.ConfigFilename), `workspace: {}
plugins:
  runtime:
    - uri: provider/helm
      timeoutMs: 600000
  runtime_append:
    - uri: provider/terraform
      timeoutMs: 90000
`)
	write(t, filepath.Join(root, "svc", workspaceconfig.ConfigFilename), `plugins:
  runtime:
    - uri: linter/publishing
      timeoutMs: 20000
`)
	want := workspaceconfig.PluginRuntimeSettings{
		{URI: "linter/publishing", TimeoutMs: 20000},
		{URI: "provider/terraform", TimeoutMs: 90000},
	}
	if got := runtimeOf(t, root, "svc"); !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins.runtime resolved to %+v; want %+v", got, want)
	}
}

// TestPluginRuntimeAppendEntryRefusals drives the real load over a
// plugins.runtime_append list carrying exactly one fault per row, and asserts
// the refusal is the configuration-invalid condition and names the file, the
// key and position, and the uri as written.
func TestPluginRuntimeAppendEntryRefusals(t *testing.T) {
	t.Parallel()
	const identityAdvice = "; an entry names its plugin by its identity, `<pluginType>/<name>` — the Plugin entity's metadata.pluginType and metadata.name joined by a slash, such as `provider/helm` — with an optional `:<version>`: workspace configuration is invalid"
	cases := []struct {
		name, body, want string
	}{
		{
			name: "a registry location",
			body: "  runtime_append:\n    - uri: oci://hub.aggrega.ai/plugin/provider/helm\n      timeoutMs: 600000\n",
			want: `plugins.runtime_append[0] names "oci://hub.aggrega.ai/plugin/provider/helm", which is no plugin identity — a registry location or a file path says where a plugin's bytes are, not which plugin they are` + identityAdvice,
		},
		{
			name: "an entry setting neither limit",
			body: "  runtime_append:\n    - uri: provider/helm\n      timeoutMs: 600000\n    - uri: linter/publishing\n",
			want: "plugins.runtime_append[1] names \"linter/publishing\" and sets no limit; set `timeoutMs`, `maxMemoryPages` or both: workspace configuration is invalid",
		},
		{
			name: "two appended entries naming one plugin",
			body: "  runtime_append:\n    - uri: provider/helm\n      timeoutMs: 600000\n    - uri: provider/helm:^1.0.0\n      maxMemoryPages: 8192\n",
			want: `plugins.runtime_append[0] and plugins.runtime_append[1] both name plugin "provider/helm"; keep one entry per plugin, whose uri may pin the versions it applies to: workspace configuration is invalid`,
		},
		{
			name: "an appended entry naming a plugin the same file's runtime names",
			body: "  runtime:\n    - uri: provider/helm\n      timeoutMs: 600000\n  runtime_append:\n    - uri: provider/helm\n      maxMemoryPages: 8192\n",
			want: `plugins.runtime[0] and plugins.runtime_append[0] both name plugin "provider/helm"; keep one entry per plugin, whose uri may pin the versions it applies to: workspace configuration is invalid`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := filepath.Join(root, workspaceconfig.ConfigFilename)
			write(t, path, "workspace: {}\nplugins:\n"+tc.body)
			_, err := resolveIsolated(t, root, "")
			if err == nil {
				t.Fatal("Resolve accepted the entry; expected a refusal")
			}
			if !errors.Is(err, workspaceconfig.ErrConfigInvalid()) {
				t.Fatalf("the refusal must be ErrConfigInvalid; got: %v", err)
			}
			if got, want := err.Error(), path+": "+tc.want; got != want {
				t.Fatalf("refusal message\n got: %s\nwant: %s", got, want)
			}
		})
	}

	t.Run("an entry in a CI-owned overlay is refused naming the overlay", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		write(t, filepath.Join(root, workspaceconfig.ConfigFilename), "workspace: {}\n")
		path := filepath.Join(root, workspaceconfig.AppendCIConfigFilename)
		write(t, path, "plugins:\n  runtime_append:\n    - uri: helm\n      timeoutMs: 600000\n")
		_, err := resolveIsolated(t, root, "")
		if !errors.Is(err, workspaceconfig.ErrConfigInvalid()) {
			t.Fatalf("the refusal must be ErrConfigInvalid; got: %v", err)
		}
		want := path + `: plugins.runtime_append[0] names "helm", which is no plugin identity — a registry location or a file path says where a plugin's bytes are, not which plugin they are` + identityAdvice
		if got := err.Error(); got != want {
			t.Fatalf("refusal message\n got: %s\nwant: %s", got, want)
		}
	})
}

// TestPluginRuntimeAppendSchemaRefusal: the schema refuses a runtime_append
// entry setting a limit of zero by the same rule as runtime, naming the field.
func TestPluginRuntimeAppendSchemaRefusal(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, workspaceconfig.ConfigFilename)
	write(t, path, "workspace: {}\nplugins:\n  runtime_append:\n    - uri: provider/helm\n      timeoutMs: 0\n")
	_, err := resolveIsolated(t, root, "")
	if !errors.Is(err, workspaceconfig.ErrConfigInvalid()) {
		t.Fatalf("the refusal must be ErrConfigInvalid; got: %v", err)
	}
	want := "workspaceconfig: " + path + ": plugins.runtime_append[0].timeoutMs: minimum: 0/1 is less than 1.000000: workspace configuration is invalid"
	if got := err.Error(); got != want {
		t.Fatalf("refusal message\n got: %s\nwant: %s", got, want)
	}
}

// TestPluginRuntimeAppendOrigin: the provenance report renders the composed
// list, entries from every file that contributed.
func TestPluginRuntimeAppendOrigin(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, workspaceconfig.ConfigFilename), "workspace: {}\nplugins:\n  runtime:\n    - uri: provider/helm\n      timeoutMs: 600000\n")
	write(t, filepath.Join(root, workspaceconfig.AppendCIConfigFilename), "plugins:\n  runtime_append:\n    - uri: linter/publishing\n      timeoutMs: 20000\n")
	rw, err := resolveIsolated(t, root, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	origins, err := rw.ValueOrigins()
	if err != nil {
		t.Fatalf("ValueOrigins: %v", err)
	}
	for _, o := range origins {
		if o.Field == "plugins.runtime" {
			if want := "[provider/helm(timeoutMs=600000), linter/publishing(timeoutMs=20000)]"; o.Value != want {
				t.Errorf("plugins.runtime value = %q; want %q", o.Value, want)
			}
			t.Logf("source %q", o.Source)
			return
		}
	}
	t.Fatal("the provenance report carries no plugins.runtime row")
}
