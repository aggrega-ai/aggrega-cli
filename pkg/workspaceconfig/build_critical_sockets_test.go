// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// buildCriticalGlobal binds every plugin socket but the importer from the
// global layer: a provider, a label-transform and a verdict governance
// attachment, and a linter. The importer is left unattached, so the widened set
// enumerates one socket that carries nothing.
const buildCriticalGlobal = `plugins:
  providers:
    - capability: helm
      uri: provider/helm:1
  governance:
    - uri: oci://h/mut:1
      role: label-transform
    - uri: oci://h/pol:1
      role: ir-verdict
  linter:
    - uri: oci://h/lint:1
`

// socketURIs is one socket reduced to what the comparison reads: the key its
// attachments are written under, the socket, and the attachments' URIs in order.
type socketURIs struct {
	Key    string
	Socket workspaceconfig.Socket
	URIs   []string
}

// TestExportedBuildCriticalSocketsMatchTheCaptureSet holds the exported
// enumeration of build-critical sockets to the set the capture writer freezes
// and the set the reproducibility guardrail reports, for the default and the
// widened set.
//
// The enumeration is read from outside this package to describe what a capture
// froze, so it is compared with what the write actually put in the file and
// with what the guardrail names when every binding comes from the global layer
// alone. A socket with no attachment is written as nothing and reported as
// nothing, so it takes part in neither comparison; that the widened set still
// enumerates it is pinned on its own.
func TestExportedBuildCriticalSocketsMatchTheCaptureSet(t *testing.T) {
	t.Parallel()

	rw := resolveWithGlobal(t, buildCriticalGlobal, "")
	cfg := rw.Config()

	for _, tc := range []struct {
		name       string
		allPlugins bool
		want       []socketURIs
	}{
		{
			name: "the default set holds what shapes the output bytes",
			want: []socketURIs{
				{"providers", workspaceconfig.SocketProvider, []string{"provider/helm:1"}},
				{"governance", workspaceconfig.SocketGovernance, []string{"oci://h/mut:1"}},
			},
		},
		{
			name:       "the widened set holds every socket, an unattached one included",
			allPlugins: true,
			want: []socketURIs{
				{"providers", workspaceconfig.SocketProvider, []string{"provider/helm:1"}},
				{"governance", workspaceconfig.SocketGovernance, []string{"oci://h/mut:1", "oci://h/pol:1"}},
				{"linter", workspaceconfig.SocketLinter, []string{"oci://h/lint:1"}},
				{"importer", workspaceconfig.SocketImporter, nil},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var enumerated, attached []socketURIs
			for _, s := range workspaceconfig.BuildCriticalSockets(cfg, tc.allPlugins) {
				row := socketURIs{Key: s.Key, Socket: s.Socket, URIs: refURIs(s.Refs)}
				enumerated = append(enumerated, row)
				if len(s.Refs) > 0 {
					attached = append(attached, row)
				}
			}
			if !reflect.DeepEqual(enumerated, tc.want) {
				t.Fatalf("BuildCriticalSockets(allPlugins=%v):\n got %+v\nwant %+v", tc.allPlugins, enumerated, tc.want)
			}

			path := filepath.Join(t.TempDir(), workspaceconfig.ConfigFilename)
			write(t, path, "workspace: {}\n")
			if err := workspaceconfig.CaptureBuildCritical(path, cfg, tc.allPlugins); err != nil {
				t.Fatalf("CaptureBuildCritical: %v", err)
			}
			frozen := frozenPluginKeys(t, path)
			var wantFrozen [][2]any
			for _, s := range attached {
				wantFrozen = append(wantFrozen, [2]any{s.Key, s.URIs})
			}
			if !reflect.DeepEqual(frozen, wantFrozen) {
				t.Errorf("the capture writer froze a different set than the enumeration:\n froze %v\n enumerated %v",
					frozen, wantFrozen)
			}

			bindings, err := rw.GlobalOnlyBuildCritical(tc.allPlugins)
			if err != nil {
				t.Fatalf("GlobalOnlyBuildCritical: %v", err)
			}
			var wantReported []string
			for _, s := range attached {
				for range s.URIs {
					wantReported = append(wantReported, "plugins."+s.Key)
				}
			}
			if got := fieldsOf(bindings); !reflect.DeepEqual(got, wantReported) {
				t.Errorf("the guardrail reported a different set than the enumeration:\n reported %v\n enumerated %v",
					got, wantReported)
			}
		})
	}
}

// refURIs returns the URIs of refs in order, nil for none.
func refURIs(refs []workspaceconfig.PluginRef) []string {
	var out []string
	for _, r := range refs {
		out = append(out, r.URI)
	}
	return out
}

// frozenPluginKeys reads the configuration file at path and returns each key
// under `plugins` with its attachments' URIs, in the order the file holds them.
func frozenPluginKeys(t *testing.T, path string) [][2]any {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var doc struct {
		Plugins yaml.Node `yaml:"plugins"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	var out [][2]any
	for i := 0; i+1 < len(doc.Plugins.Content); i += 2 {
		var refs []workspaceconfig.PluginRef
		if err := doc.Plugins.Content[i+1].Decode(&refs); err != nil {
			t.Fatalf("decode plugins.%s in %s: %v", doc.Plugins.Content[i].Value, path, err)
		}
		out = append(out, [2]any{doc.Plugins.Content[i].Value, refURIs(refs)})
	}
	return out
}
