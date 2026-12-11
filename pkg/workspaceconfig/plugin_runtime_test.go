// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// resolveIsolated resolves the workspace at root from start (relative to root),
// with the global layer looked for under root/global so no file on the machine
// running the test takes part.
func resolveIsolated(t *testing.T, root, start string) (*workspaceconfig.ResolvedWorkspace, error) {
	t.Helper()
	return workspaceconfig.Resolve(filepath.Join(root, start), "", frozenLookup(map[string]string{
		"XDG_CONFIG_HOME": filepath.Join(root, "global"),
	}))
}

// TestPluginRuntimeEntriesLoad drives the real configuration load over a
// plugins.runtime list carrying each shape an entry takes — both limits, one
// limit, and a uri pinned in each of the two pin forms — and asserts the list
// resolves entry for entry, in author order, with the values as written.
func TestPluginRuntimeEntriesLoad(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, workspaceconfig.ConfigFilename), `workspace: {}
plugins:
  runtime:
    - uri: provider/helm
      timeoutMs: 600000
      maxMemoryPages: 8192
    - uri: linter/publishing
      timeoutMs: 20000
    - uri: governance/redact:1.2.0
      maxMemoryPages: 2048
    - uri: parser/hcl:^1.0.0
      timeoutMs: 15000
`)
	rw, err := resolveIsolated(t, root, "")
	if err != nil {
		t.Fatalf("Resolve refused a valid plugins.runtime list: %v", err)
	}
	want := workspaceconfig.PluginRuntimeSettings{
		{URI: "provider/helm", TimeoutMs: 600000, MaxMemoryPages: 8192},
		{URI: "linter/publishing", TimeoutMs: 20000},
		{URI: "governance/redact:1.2.0", MaxMemoryPages: 2048},
		{URI: "parser/hcl:^1.0.0", TimeoutMs: 15000},
	}
	if got := rw.Config().Plugins.Runtime; !reflect.DeepEqual(got, want) {
		t.Fatalf("plugins.runtime resolved to\n  %+v\nwant\n  %+v", got, want)
	}
}

// TestPluginRuntimeListReplacesPerLayer pins the list's layering: a nearer file
// that writes plugins.runtime replaces the list a farther file wrote, rather than
// adding to it, and a nearer file that does not write it leaves the farther list
// in force. A CI-owned overlay writing the list is not read for it, and the
// resolution warns naming the key.
func TestPluginRuntimeListReplacesPerLayer(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, workspaceconfig.ConfigFilename), `workspace: {}
plugins:
  runtime:
    - uri: provider/helm
      timeoutMs: 600000
`)
	write(t, filepath.Join(root, "svc", workspaceconfig.ConfigFilename), `plugins:
  runtime:
    - uri: provider/terraform
      timeoutMs: 90000
`)
	write(t, filepath.Join(root, "other", workspaceconfig.ConfigFilename), "parse_cache:\n  max_entries: 10\n")
	write(t, filepath.Join(root, "ci", workspaceconfig.AppendCIConfigFilename), `plugins:
  runtime:
    - uri: provider/compose
      timeoutMs: 1
`)

	for _, tc := range []struct {
		start string
		want  workspaceconfig.PluginRuntimeSettings
	}{
		{start: "svc", want: workspaceconfig.PluginRuntimeSettings{{URI: "provider/terraform", TimeoutMs: 90000}}},
		{start: "other", want: workspaceconfig.PluginRuntimeSettings{{URI: "provider/helm", TimeoutMs: 600000}}},
		{start: "ci", want: workspaceconfig.PluginRuntimeSettings{{URI: "provider/helm", TimeoutMs: 600000}}},
	} {
		rw, err := resolveIsolated(t, root, tc.start)
		if err != nil {
			t.Fatalf("Resolve from %s: %v", tc.start, err)
		}
		if got := rw.Config().Plugins.Runtime; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("from %s plugins.runtime resolved to %+v; want %+v", tc.start, got, tc.want)
		}
		if tc.start != "ci" {
			continue
		}
		ciPath := filepath.Join(root, "ci", workspaceconfig.AppendCIConfigFilename)
		wantWarning := ciPath + `: ignoring non-additive key "plugins.runtime" (the CI-owned overlay is additive-only and cannot override the base config)`
		if got := rw.Warnings(); !reflect.DeepEqual(got, []string{wantWarning}) {
			t.Errorf("the overlay's plugins.runtime must be named in a warning;\ngot  %q\nwant %q", got, []string{wantWarning})
		}
	}
}

// TestPluginRuntimeEntryRefusals drives the real configuration load over a
// plugins.runtime list carrying exactly one fault per row, and asserts the
// refusal is the configuration-invalid condition with the exact message naming
// the file, the entry and what is wrong with it. Each row's only fault is the
// one it names; every other entry and field in it is valid.
func TestPluginRuntimeEntryRefusals(t *testing.T) {
	t.Parallel()
	const identityAdvice = "; an entry names its plugin by its identity, `<pluginType>/<name>` — the Plugin entity's metadata.pluginType and metadata.name joined by a slash, such as `provider/helm` — with an optional `:<version>`: workspace configuration is invalid"
	const notAnIdentity = "which is no plugin identity — a registry location or a file path says where a plugin's bytes are, not which plugin they are"
	cases := []struct {
		name string
		list string
		// want is the refusal's message after the configuration file's path and
		// the colon and space that follow it.
		want string
	}{
		{
			name: "a registry location",
			list: "    - uri: oci://hub.aggrega.ai/plugin/provider/helm\n      timeoutMs: 600000\n",
			want: `plugins.runtime[0] names "oci://hub.aggrega.ai/plugin/provider/helm", ` + notAnIdentity + identityAdvice,
		},
		{
			name: "a file path",
			list: "    - uri: ./plugins/helm.wasm\n      timeoutMs: 600000\n",
			want: `plugins.runtime[0] names "./plugins/helm.wasm", ` + notAnIdentity + identityAdvice,
		},
		{
			name: "a bare name",
			list: "    - uri: helm\n      timeoutMs: 600000\n",
			want: `plugins.runtime[0] names "helm", ` + notAnIdentity + identityAdvice,
		},
		{
			name: "a first segment that is no plugin type",
			list: "    - uri: provder/helm\n      timeoutMs: 600000\n",
			want: `plugins.runtime[0] names "provder/helm", whose first segment "provder" is no plugin type (the plugin types are provider, linter, pipeline-step, governance, cli, parser, importer)` + identityAdvice,
		},
		{
			name: "a malformed version pin",
			list: "    - uri: provider/helm:latest\n      timeoutMs: 600000\n",
			want: `plugins.runtime[0]: reference carries a malformed version pin (reference "provider/helm:latest", pin "latest", an exact pin must be a semantic version). write the reference as <name>, as <name>:<version> with a semantic version such as 1.0.0, or as <name>:^<version> for the highest version compatible with it: workspace configuration is invalid`,
		},
		{
			name: "an entry setting neither limit",
			list: "    - uri: provider/helm\n",
			want: "plugins.runtime[0] names \"provider/helm\" and sets no limit; set `timeoutMs`, `maxMemoryPages` or both: workspace configuration is invalid",
		},
		{
			name: "two entries naming one plugin at two versions",
			list: "    - uri: provider/helm\n      timeoutMs: 600000\n    - uri: provider/helm:^1.0.0\n      maxMemoryPages: 8192\n",
			want: `plugins.runtime[0] and plugins.runtime[1] both name plugin "provider/helm"; keep one entry per plugin, whose uri may pin the versions it applies to: workspace configuration is invalid`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := filepath.Join(root, workspaceconfig.ConfigFilename)
			write(t, path, "workspace: {}\nplugins:\n  runtime:\n"+tc.list)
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
}

// TestPluginRuntimeEntrySchemaRefusals drives the real configuration load over
// the entry shapes the schema refuses — a limit written as zero, and an entry
// with no uri — each the only fault in its file, and asserts each is refused as
// configuration-invalid with the schema's message naming the file and the field.
// It then holds the schema alone, as an independent validator reads it, to the
// one rule the load reports ahead of it: an entry setting neither limit.
func TestPluginRuntimeEntrySchemaRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, list, want string
	}{
		{name: "a timeout of zero", list: "    - uri: provider/helm\n      timeoutMs: 0\n",
			want: "plugins.runtime[0].timeoutMs: minimum: 0/1 is less than 1.000000: workspace configuration is invalid"},
		{name: "a memory cap of zero", list: "    - uri: provider/helm\n      maxMemoryPages: 0\n",
			want: "plugins.runtime[0].maxMemoryPages: minimum: 0/1 is less than 1.000000: workspace configuration is invalid"},
		{name: "an entry with no uri", list: "    - timeoutMs: 600000\n      maxMemoryPages: 8192\n",
			want: "plugins.runtime[0].uri: missing required property: uri: workspace configuration is invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := filepath.Join(root, workspaceconfig.ConfigFilename)
			write(t, path, "workspace: {}\nplugins:\n  runtime:\n"+tc.list)
			_, err := resolveIsolated(t, root, "")
			if err == nil {
				t.Fatal("Resolve accepted the entry; expected the schema to refuse it")
			}
			if !errors.Is(err, workspaceconfig.ErrConfigInvalid()) {
				t.Fatalf("the refusal must be ErrConfigInvalid; got: %v", err)
			}
			if got, want := err.Error(), "workspaceconfig: "+path+": "+tc.want; got != want {
				t.Fatalf("refusal message\n got: %s\nwant: %s", got, want)
			}
		})
	}

	t.Run("the schema alone refuses an entry setting neither limit", func(t *testing.T) {
		t.Parallel()
		doc := []byte("workspace: {}\nplugins:\n  runtime:\n    - uri: provider/helm\n")
		_, err := envelope.ValidateBytes(envelope.KindAggregaConfig, doc, "config.yaml")
		var envErr *envelope.Error
		if !errors.As(err, &envErr) {
			t.Fatalf("the schema accepted an entry setting neither limit; got %v", err)
		}
		if got := envErr.Findings[0].FieldPath; got != "plugins.runtime[0]" {
			t.Fatalf("the schema refused at %q; want plugins.runtime[0]: %v", got, err)
		}
		// Control: the same entry with one limit is admitted.
		ok := []byte("workspace: {}\nplugins:\n  runtime:\n    - uri: provider/helm\n      timeoutMs: 1\n")
		if _, err := envelope.ValidateBytes(envelope.KindAggregaConfig, ok, "config.yaml"); err != nil {
			t.Fatalf("the schema refused an entry setting one limit: %v", err)
		}
	})
}

// TestPluginRuntimeSettingsFor pins which entry governs a plugin: the entry
// whose uri, with any pin split off, is the plugin's coordinate and whose pin
// admits the plugin's version.
func TestPluginRuntimeSettingsFor(t *testing.T) {
	t.Parallel()
	settings := workspaceconfig.PluginRuntimeSettings{
		{URI: "provider/helm", TimeoutMs: 600000},
		{URI: "governance/redact:1.2.0", MaxMemoryPages: 2048},
		{URI: "parser/hcl:^1.0.0", TimeoutMs: 15000},
	}
	for _, tc := range []struct {
		coordinate, version string
		want                bool
		uri                 string
	}{
		{coordinate: "provider/helm", version: "0.10.6", want: true, uri: "provider/helm"},
		{coordinate: "provider/helm", version: "0.11.0-rc.1", want: true, uri: "provider/helm"},
		{coordinate: "provider/helm", version: "", want: true, uri: "provider/helm"},
		{coordinate: "governance/redact", version: "1.2.0", want: true, uri: "governance/redact:1.2.0"},
		{coordinate: "governance/redact", version: "1.2.1", want: false},
		{coordinate: "governance/redact", version: "", want: false},
		{coordinate: "parser/hcl", version: "1.4.2", want: true, uri: "parser/hcl:^1.0.0"},
		{coordinate: "parser/hcl", version: "2.0.0", want: false},
		{coordinate: "parser/hcl", version: "1.5.0-rc.1", want: false},
		{coordinate: "provider/terraform", version: "0.10.6", want: false},
		{coordinate: "provider", version: "", want: false},
	} {
		got, ok := settings.For(tc.coordinate, tc.version)
		if ok != tc.want || got.URI != tc.uri {
			t.Errorf("For(%q, %q) = (%q, %v); want (%q, %v)", tc.coordinate, tc.version, got.URI, ok, tc.uri, tc.want)
		}
	}
}

// TestPluginRuntimeOrigin pins that the provenance report attributes the
// plugins.runtime list, as a unit, to the file that wrote it, rendering each
// entry with the limits it sets.
func TestPluginRuntimeOrigin(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, workspaceconfig.ConfigFilename)
	write(t, path, "workspace: {}\nplugins:\n  runtime:\n    - uri: provider/helm\n      timeoutMs: 600000\n      maxMemoryPages: 8192\n    - uri: linter/publishing\n      timeoutMs: 20000\n")
	rw, err := resolveIsolated(t, root, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	origins, err := rw.ValueOrigins()
	if err != nil {
		t.Fatalf("ValueOrigins: %v", err)
	}
	for _, o := range origins {
		if o.Field != "plugins.runtime" {
			continue
		}
		if want := "[provider/helm(timeoutMs=600000 maxMemoryPages=8192), linter/publishing(timeoutMs=20000)]"; o.Value != want {
			t.Errorf("plugins.runtime value = %q; want %q", o.Value, want)
		}
		if o.Source != path {
			t.Errorf("plugins.runtime source = %q; want %q", o.Source, path)
		}
		return
	}
	t.Fatal("the provenance report carries no plugins.runtime row")
}
