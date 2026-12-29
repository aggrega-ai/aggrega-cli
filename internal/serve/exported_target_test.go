// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/yamlpos"
)

// The workspace: `example/suite` exports, in this author order, `console` (which
// carries no list of keys), `api` (which lists two) and `worker` (whose list is
// empty), and inherits `admin` from the base it extends.

const exportedTargetBase = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/base
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  exportedComponents:
    admin:
      description: The administration port.
      provides: [port]
  schema:
    provides:
      port: { type: string }
      host: { type: string }
`

const exportedTargetSuite = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/suite
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  extends: example/base:1.0.0
  exportedComponents:
    console: {}
    api:
      description: The API an application calls.
      provides: [port, host]
    worker:
      provides: []
  schema: inherited
`

const exportedTargetReader = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/reader
  version: 1.0.0
  labels:
    component.aggrega.ai/type: worker
spec:
  usesSchema:
    apis:
      selector: component.aggrega.ai/type=server
`

const exportedTargetAggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: my-app
  version: 1.0.0
spec:
  components:
    dify:
      type: example/suite:1.0.0
    app:
      type: example/reader:1.0.0
      uses:
        apis:
          main:
            target: dify.api
`

// exportedTargetLine and exportedTargetColumn place the cursor on the target.
const (
	exportedTargetLine   = 14
	exportedTargetColumn = 22
)

func exportedTargetWorkspace(t *testing.T) (dir, aggregate string, srv *Server) {
	t.Helper()
	dir = t.TempDir()
	writeFile(t, dir, "catalog/component/example/base/1.0.0/component.yaml", exportedTargetBase)
	writeFile(t, dir, "catalog/component/example/suite/1.0.0/component.yaml", exportedTargetSuite)
	writeFile(t, dir, "catalog/component/example/reader/1.0.0/component.yaml", exportedTargetReader)
	aggregate = writeFile(t, dir, "aggregate.yaml", exportedTargetAggregate)
	srv = newTestServer(t, dir, nil, nil)
	srv.stderr = drainStderr()
	srv.lazyCatalog = catalog.NewLazyLookup(dir, "", []string{filepath.Join(dir, "catalog")}, nil)
	validateFile(t, srv, aggregate, exportedTargetAggregate)
	return dir, aggregate, srv
}

func TestExportedTargetCandidates(t *testing.T) {
	t.Parallel()
	_, _, srv := exportedTargetWorkspace(t)
	_, _, sockets := connectionCandidatesOverWire(t, srv, map[string]any{"node": "example/reader"})
	apis := socketNamed(t, sockets, "apis")

	var got []string
	for _, item := range apis["targets"].([]any) {
		entry := item.(map[string]any)
		description, _ := entry["description"].(string)
		got = append(got, entry["name"].(string)+"|"+description+"|"+entry["file"].(string))
	}
	want := []string{
		"example/base||catalog/component/example/base/1.0.0/component.yaml",
		"example/base.admin|The administration port.|catalog/component/example/base/1.0.0/component.yaml",
		"example/suite||catalog/component/example/suite/1.0.0/component.yaml",
		"example/suite.admin|The administration port.|catalog/component/example/suite/1.0.0/component.yaml",
		"example/suite.console||catalog/component/example/suite/1.0.0/component.yaml",
		"example/suite.api|The API an application calls.|catalog/component/example/suite/1.0.0/component.yaml",
		"example/suite.worker||catalog/component/example/suite/1.0.0/component.yaml",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %q, want %q", got, want)
	}
}

func TestExportedTargetCompletion(t *testing.T) {
	t.Parallel()
	_, aggregate, srv := exportedTargetWorkspace(t)
	result := completionRequest(t, srv, aggregate, exportedTargetLine, exportedTargetColumn)

	// The base's name first, then the Component's own in its author order.
	want := []string{"app", "dify", "dify.admin", "dify.console", "dify.api", "dify.worker"}
	if got := labelsList(result.Items); !reflect.DeepEqual(got, want) {
		t.Fatalf("completion = %q, want %q", got, want)
	}
	for i := 1; i < len(result.Items); i++ {
		if result.Items[i-1].SortText >= result.Items[i].SortText {
			t.Errorf("sortText %q does not sort before %q", result.Items[i-1].SortText, result.Items[i].SortText)
		}
	}
	api := result.Items[4]
	if api.Detail != "The API an application calls." || api.Documentation != "Provides: port, host" {
		t.Errorf("dify.api detail = %q, documentation = %q", api.Detail, api.Documentation)
	}
}

func TestExportedTargetHover(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		target string
		want   []string
	}{
		{"dify.api", []string{"**Exported component** `dify.api`", "The API an application calls.", "Provides: port, host"}},
		{"dify.console", []string{"`dify.console`", "Provides: every key the Component declares (host, port)"}},
		{"dify.worker", []string{"`dify.worker`", "Provides: none"}},
		{"dify.admin", []string{"The administration port.", "Provides: port"}},
		{"dify.nothing", nil},
	} {
		t.Run(row.target, func(t *testing.T) {
			t.Parallel()
			_, aggregate, srv := exportedTargetWorkspace(t)
			validateFile(t, srv, aggregate, strings.Replace(exportedTargetAggregate, "dify.api", row.target, 1))
			result := hoverRequest(t, srv, aggregate, exportedTargetLine, exportedTargetColumn)
			if row.want == nil {
				if result.Contents != nil {
					t.Fatalf("hover = %q, want none", result.Contents.Value)
				}
				return
			}
			if result.Contents == nil {
				t.Fatal("no hover")
			}
			for _, fragment := range row.want {
				if !strings.Contains(result.Contents.Value, fragment) {
					t.Errorf("hover lacks %q:\n%s", fragment, result.Contents.Value)
				}
			}
		})
	}
}

func TestExportedTargetDefinition(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		target, file string
		line         int
	}{
		{"dify.api", "catalog/component/example/suite/1.0.0/component.yaml", 11},
		{"dify.admin", "catalog/component/example/base/1.0.0/component.yaml", 9},
	} {
		t.Run(row.target, func(t *testing.T) {
			t.Parallel()
			_, aggregate, srv := exportedTargetWorkspace(t)
			validateFile(t, srv, aggregate, strings.Replace(exportedTargetAggregate, "dify.api", row.target, 1))
			loc, rpcErr := srv.resolveDefinitionSite(t.Context(), aggregate,
				yamlpos.Position{Line: exportedTargetLine, Character: exportedTargetColumn}, srv.workspaceTerms())
			if rpcErr != nil || loc == nil {
				t.Fatalf("location = %v, error = %v", loc, rpcErr)
			}
			if !strings.HasSuffix(loc.URI, row.file) || loc.Range.Start.Line != row.line {
				t.Errorf("location = %s:%d, want %s:%d", loc.URI, loc.Range.Start.Line, row.file, row.line)
			}
		})
	}
}
