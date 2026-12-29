// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"bytes"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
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

// Accepting an item writes the target whole, whatever of it is already written.
func TestExportedTargetCompletionReplacesTheTarget(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, written, want string
		cursor              int
	}{
		{"after the separator", "target: dify.", "target: dify.api", 13},
		{"inside the name", "target: dify.ap", "target: dify.api", 15},
		{"empty", "target: ", "target: dify.api", 8},
		{"quoted", `target: "dify."`, `target: "dify.api"`, 14},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, aggregate, srv := exportedTargetWorkspace(t)
			content := strings.Replace(exportedTargetAggregate, "target: dify.api", row.written, 1)
			validateFile(t, srv, aggregate, content)
			const indent = "            "
			result := completionRequest(t, srv, aggregate, exportedTargetLine, len(indent)+row.cursor)
			item := completionNamed(t, result.Items, "dify.api")
			if item.TextEdit == nil {
				t.Fatal("the item replaces only the word at the cursor")
			}
			line := strings.Split(content, "\n")[exportedTargetLine]
			start, end := item.TextEdit.Range.Start, item.TextEdit.Range.End
			cursor := len(indent) + row.cursor
			if start.Line != exportedTargetLine || end.Line != exportedTargetLine || start.Character > cursor || end.Character < cursor {
				t.Fatalf("range = %v, want one on the line that holds the cursor", item.TextEdit.Range)
			}
			if got := line[:start.Character] + item.TextEdit.NewText + line[end.Character:]; got != indent+row.want {
				t.Errorf("accepting writes %q, want %q", got, indent+row.want)
			}
			if typed := line[start.Character:cursor]; !strings.HasPrefix(item.FilterText, typed) {
				t.Errorf("filterText %q does not match what is written, %q", item.FilterText, typed)
			}
		})
	}
}

func completionNamed(t *testing.T, items []CompletionItem, label string) CompletionItem {
	t.Helper()
	for _, item := range items {
		if item.Label == label {
			return item
		}
	}
	t.Fatalf("no item %q in %q", label, labelsList(items))
	return CompletionItem{}
}

const exportedTargetBoundaryRelease = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: my-app-release
  environment: local
  version: 1.0.0
spec:
  aggregate: my-app
  manifest: my-app-manifest
  boundaries:
    cluster:
      directory: ./dist
      components:
        app:
          uses:
            apis:
              main:
                target: dify.api
`

const exportedTargetFlatRelease = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: my-app-release
  environment: local
  version: 1.0.0
spec:
  aggregate: ./aggregate.yaml
  manifest: my-app-manifest
  components:
    app:
      uses:
        apis:
          main:
            target: dify.api
`

const exportedTargetChildRelease = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: my-app-child
  environment: local
  version: 1.0.0
spec:
  extends: ./release-base.yaml
  components:
    app:
      uses:
        apis:
          main:
            target: dify.api
`

// A Release's target names an instance of the Aggregate it deploys.
func TestExportedTargetInRelease(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"boundaries": exportedTargetBoundaryRelease,
		"flat":       exportedTargetFlatRelease,
		"extends":    exportedTargetChildRelease,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, _, srv := exportedTargetWorkspace(t)
			writeFile(t, dir, "release-base.yaml", exportedTargetFlatRelease)
			release := writeFile(t, dir, "release.yaml", content)
			validateFile(t, srv, release, content)
			lines := strings.Split(content, "\n")
			line := len(lines) - 2
			character := strings.Index(lines[line], "dify") + 1

			hover := hoverRequest(t, srv, release, line, character)
			if hover.Contents == nil || !strings.Contains(hover.Contents.Value, "Provides: port, host") {
				t.Errorf("hover = %+v", hover.Contents)
			}
			loc, rpcErr := srv.resolveDefinitionSite(t.Context(), release,
				yamlpos.Position{Line: line, Character: character}, srv.workspaceTerms())
			if rpcErr != nil || loc == nil {
				t.Errorf("location = %v, error = %v", loc, rpcErr)
			} else if !strings.HasSuffix(loc.URI, "suite/1.0.0/component.yaml") || loc.Range.Start.Line != 11 {
				t.Errorf("location = %s:%d", loc.URI, loc.Range.Start.Line)
			}
			want := []string{"app", "dify", "dify.admin", "dify.console", "dify.api", "dify.worker"}
			if got := labelsList(completionRequest(t, srv, release, line, character).Items); !reflect.DeepEqual(got, want) {
				t.Errorf("completion = %q, want %q", got, want)
			}
		})
	}
}

// Two versions of the Component and of its base are in the catalog, the first of
// each lacking the name the target uses.
func TestExportedTargetDefinitionInItsVersion(t *testing.T) {
	t.Parallel()
	const older = "catalog/component/example/%s/1.0.0/component.yaml"
	for _, row := range []struct {
		target, file string
		line         int
	}{
		{"dify.api", "catalog/component/example/suite/2.0.0/component.yaml", 11},
		{"dify.admin", "catalog/component/example/base/2.0.0/component.yaml", 9},
	} {
		t.Run(row.target, func(t *testing.T) {
			t.Parallel()
			dir, aggregate, _ := exportedTargetWorkspace(t)
			second := func(s string) string {
				s = strings.Replace(s, "version: 1.0.0", "version: 2.0.0", 1)
				return strings.Replace(s, "example/base:1.0.0", "example/base:2.0.0", 1)
			}
			writeFile(t, dir, "catalog/component/example/base/2.0.0/component.yaml", second(exportedTargetBase))
			writeFile(t, dir, "catalog/component/example/suite/2.0.0/component.yaml", second(exportedTargetSuite))
			writeFile(t, dir, fmt.Sprintf(older, "base"), strings.Replace(exportedTargetBase, "    admin:", "    former:", 1))
			writeFile(t, dir, fmt.Sprintf(older, "suite"), strings.Replace(exportedTargetSuite, "    api:", "    former:", 1))
			srv := newTestServer(t, dir, nil, nil)
			srv.stderr = drainStderr()
			srv.lazyCatalog = catalog.NewLazyLookup(dir, "", []string{filepath.Join(dir, "catalog")}, nil)
			content := strings.Replace(exportedTargetAggregate, "example/suite:1.0.0", "example/suite:2.0.0", 1)
			content = strings.Replace(content, "dify.api", row.target, 1)
			validateFile(t, srv, aggregate, content)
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

// A base that cannot be merged in is said, and the Component's own exports are
// still listed.
func TestExportedTargetCandidatesUnderAMissingBase(t *testing.T) {
	t.Parallel()
	dir, _, srv := exportedTargetWorkspace(t)
	writeFile(t, dir, "catalog/component/example/suite/1.0.0/component.yaml",
		strings.Replace(exportedTargetSuite, "example/base:1.0.0", "example/gone:1.0.0", 1))
	var said bytes.Buffer
	srv.stderr = &said
	_, _, sockets := connectionCandidatesOverWire(t, srv, map[string]any{"node": "example/reader"})
	var names []string
	for _, item := range socketNamed(t, sockets, "apis")["targets"].([]any) {
		names = append(names, item.(map[string]any)["name"].(string))
	}
	if !slices.Contains(names, "example/suite.api") {
		t.Errorf("targets = %q", names)
	}
	if want := "example/suite extends a base that does not merge"; !strings.Contains(said.String(), want) {
		t.Errorf("stderr lacks %q:\n%s", want, said.String())
	}
}

// The build folds a Release's chain and reads the Aggregate from the directory
// of the Release it was asked for, so the target is read from there too.
func TestExportedTargetInReleaseReadsBesideTheRelease(t *testing.T) {
	t.Parallel()
	const child = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: my-app-child
  environment: local
  version: 1.0.0
spec:
  extends: ../../release-base.yaml
  components:
    app:
      uses:
        apis:
          main:
            target: dify.api
`
	dir, _, srv := exportedTargetWorkspace(t)
	writeFile(t, dir, "release-base.yaml", exportedTargetFlatRelease)
	// The Aggregate beside the base has no component of this name.
	writeFile(t, dir, "aggregate.yaml", strings.ReplaceAll(exportedTargetAggregate, "dify", "other"))
	writeFile(t, dir, "envs/prod/aggregate.yaml", exportedTargetAggregate)
	release := writeFile(t, dir, "envs/prod/release.yaml", child)
	validateFile(t, srv, release, child)
	lines := strings.Split(child, "\n")
	line := len(lines) - 2
	character := strings.Index(lines[line], "dify") + 1
	if hover := hoverRequest(t, srv, release, line, character); hover.Contents == nil {
		t.Error("no hover")
	}
	want := []string{"app", "dify", "dify.admin", "dify.console", "dify.api", "dify.worker"}
	if got := labelsList(completionRequest(t, srv, release, line, character).Items); !reflect.DeepEqual(got, want) {
		t.Errorf("completion = %q, want %q", got, want)
	}
}

// What the open Release says unsaved is what is read, and a base it names by a
// bare token is followed by neither the build nor the editor.
func TestExportedTargetInReleaseReadsTheOpenText(t *testing.T) {
	t.Parallel()
	for name, row := range map[string]struct {
		written string
		offered bool
	}{
		"unsaved aggregate": {"aggregate: ./aggregate.yaml", true},
		"bare extends":      {"extends: release-base.yaml", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, _, srv := exportedTargetWorkspace(t)
			writeFile(t, dir, "release-base.yaml", exportedTargetFlatRelease)
			release := writeFile(t, dir, "release.yaml",
				strings.Replace(exportedTargetFlatRelease, "./aggregate.yaml", "./missing.yaml", 1))
			content := strings.Replace(exportedTargetFlatRelease, "aggregate: ./aggregate.yaml", row.written, 1)
			validateFile(t, srv, release, content)
			lines := strings.Split(content, "\n")
			line := len(lines) - 2
			labels := labelsList(completionRequest(t, srv, release, line, strings.Index(lines[line], "dify")+1).Items)
			if got := slices.Contains(labels, "dify.api"); got != row.offered {
				t.Errorf("completion = %q, offers dify.api = %v", labels, got)
			}
		})
	}
}

// A completion asked over text the server has not been sent has no range to
// replace, and offers no dotted name: a client writing one over the word at its
// cursor would leave what stands before the last dot.
func TestExportedTargetCompletionOverOlderText(t *testing.T) {
	t.Parallel()
	_, aggregate, srv := exportedTargetWorkspace(t)
	validateFile(t, srv, aggregate, strings.Replace(exportedTargetAggregate, "target: dify.api", "target: ", 1))
	items := completionRequest(t, srv, aggregate, exportedTargetLine, len("            target: d")).Items
	if got, want := labelsList(items), []string{"app", "dify"}; !reflect.DeepEqual(got, want) {
		t.Errorf("completion = %q, want %q", got, want)
	}
}

// Text no parser reads leaves the server holding no older tree of the document
// to offer from.
func TestExportedTargetCompletionOverUnparsableText(t *testing.T) {
	t.Parallel()
	_, aggregate, srv := exportedTargetWorkspace(t)
	validateFile(t, srv, aggregate, strings.Replace(exportedTargetAggregate, "target: dify.api", "target: [dify.a", 1))
	var in, out bytes.Buffer
	in.Write(framedRequest(2, "aggrega/completion", completionParams{
		URI:      aggregate,
		Position: yamlpos.Position{Line: exportedTargetLine, Character: exportedTargetColumn},
	}))
	if resp := runOneRequest(t, srv, &in, &out); resp.Error == nil || resp.Error.Code != errFileNotValidated {
		t.Errorf("response = %s, error = %+v; want the file not validated", resp.Result, resp.Error)
	}
}

// The open Release's own spec.aggregate is the one a build deploys, whatever its
// extends says.
func TestExportedTargetInReleaseNamingItsAggregateOverABrokenChain(t *testing.T) {
	t.Parallel()
	for name, extends := range map[string]string{
		"half typed": "./release-b",
		"missing":    "./gone.yaml",
		"looping":    "./release.yaml",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, _, srv := exportedTargetWorkspace(t)
			content := strings.Replace(exportedTargetFlatRelease, "spec:\n", "spec:\n  extends: "+extends+"\n", 1)
			release := writeFile(t, dir, "release.yaml", content)
			validateFile(t, srv, release, content)
			lines := strings.Split(content, "\n")
			line := len(lines) - 2
			labels := labelsList(completionRequest(t, srv, release, line, strings.Index(lines[line], "dify")+1).Items)
			if !slices.Contains(labels, "dify.api") {
				t.Errorf("completion = %q, want dify.api offered", labels)
			}
		})
	}
}

// Nothing is offered where writing a target would not leave a key and its value.
func TestExportedTargetCompletionWhereNoValueFits(t *testing.T) {
	t.Parallel()
	for name, row := range map[string]struct {
		written, after string
		offered        bool
	}{
		"space after target":   {"target: ", "target: ", true},
		"colon of target":      {"target:", "target:", false},
		"colon of shorthand":   {"", "main:", false},
		"in a comment":         {"target: # c", "target: # c", false},
		"against a comment":    {"target: # c", "target: ", false},
		"past a closing brace": {"", "main: {target: }", false},
		"past a comma":         {"", "main: {target: , infra: {}}", false},
		"inside braces":        {"", "main: {target: |}", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, aggregate, srv := exportedTargetWorkspace(t)
			content := exportedTargetAggregate
			var line, character int
			if row.written != "" {
				content = strings.Replace(content, "target: dify.api", row.written, 1)
				line, character = exportedTargetLine, len("            ")+len(row.after)
			} else {
				text := strings.Replace(row.after, "|", "", 1)
				content = strings.Replace(content, "main:\n            target: dify.api", text, 1)
				line = exportedTargetLine - 1
				cursor := strings.Index(row.after, "|")
				switch {
				case cursor >= 0:
				case strings.HasSuffix(row.after, "infra: {}}"):
					cursor = strings.Index(row.after, ",") + 1
				default:
					cursor = len(row.after)
				}
				character = len("          ") + cursor
			}
			validateFile(t, srv, aggregate, content)
			items := completionRequest(t, srv, aggregate, line, character).Items
			if (len(items) > 0) != row.offered {
				t.Errorf("completion = %q, offered = %v", labelsList(items), row.offered)
			}
		})
	}
}
