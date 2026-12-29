// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The grid of connections to a component another one exports, driven through the
// real build.
//
// The composition holds `dify`, of a type exporting `api` and `console`; `db`, of
// a type exporting nothing; `app`, the consumer; and the module `m`, which holds
// a `dify` of its own and exports it whole as `suite` and its `api` as `front`.

const exportingSuite = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/suite
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: "stateful-server"
spec:
  inject: ["env"]
  exportedComponents:
    api:
      provides: [host, port]
    console:
      provides: [console_host, console_port]
  schema:
    provides:
      host: { type: string, required: true }
      port: { type: integer, required: true }
      console_host: { type: string, required: true }
      console_port: { type: integer, required: true }
`

const exportingSuiteRecipe = `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: suite-recipe
  version: "1.0.0"
spec:
  capability: compose
  implements: core/suite
  provides:
    host: "{{ .context.instance_id }}"
    port: 5001
    console_host: "{{ .context.instance_id }}"
    console_port: 3000
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      main:
        image: suite:1.0
        ports:
          p: 5001
`

// exportedWorkspace is one row's workspace: what the row varies, everything else
// being the composition described above.
type exportedWorkspace struct {
	// app is the consuming component's block, beneath its `type:`.
	app string
	// dify is what is written on the exporting component beneath its `type:`.
	dify string
	// subsystemFeatures, when set, is the attachment block of the subsystem the
	// components then sit in.
	subsystemFeatures string
	// boundaryFeatures is the Release boundary's own attachment block, and
	// releaseApp the Release's entry for the consumer beneath its key.
	boundaryFeatures string
	releaseApp       string
	// module is the document of the module `m`, moduleSuite where empty; inner
	// is that of the module it imports as `inner`, for a row that nests one.
	module string
	inner  string
	// innermost is the module `inner` imports in turn, for a row nesting two.
	innermost string
	// rootImports is what is written under the Aggregate's `aggregates:` beside
	// `m`.
	rootImports string
	// releaseModule is what the Release writes on the module `m`.
	releaseModule string
}

// moduleSuite is the module `m`, holding a consumer whose block is userApp.
func moduleSuite(exports, userApp string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: suite-module
  version: "1.0.0"
spec:
  components:
    dify:
      type: core/suite
    user:
      type: core/consumer
` + indented(userApp, 6) + `  exportedComponents:
` + indented(exports, 4)
}

const suiteExports = "suite: dify\nfront: dify.api\n"

func (w exportedWorkspace) aggregate() string {
	head := `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: exported-app
  version: "1.0.0"
spec:
  aggregates:
    m:
      type: suite-module:1.0.0
` + indented(w.rootImports, 4)
	components := "dify:\n  type: core/suite\n" + indented(w.dify, 2) +
		"db:\n  type: core/db\napp:\n  type: core/consumer\n" + indented(w.app, 2)
	if w.subsystemFeatures == "" {
		return head + "  components:\n" + indented(components, 4)
	}
	return head + "  subsystems:\n    core:\n      features:\n" + indented(w.subsystemFeatures, 8) +
		"      components:\n" + indented(components, 8)
}

func (w exportedWorkspace) release() string {
	doc := `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: exported-release
  environment: local
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: alias-manifest
  boundaries:
    cluster:
      directory: ./dist/cluster
      aggregates:
`
	if w.releaseModule == "" {
		doc += "        m: {}\n"
	} else {
		doc += "        m:\n" + indented(w.releaseModule, 10)
	}
	for _, line := range strings.Split(w.rootImports, "\n") {
		if name, found := strings.CutSuffix(line, ":"); found && !strings.HasPrefix(name, " ") {
			doc += "        " + name + ": {}\n"
		}
	}
	if w.boundaryFeatures != "" {
		doc += "      features:\n" + indented(w.boundaryFeatures, 8)
	}
	doc += "      components:\n        db: {}\n"
	if !strings.Contains(w.dify, "active: false") {
		doc += "        dify: {}\n"
	}
	if w.releaseApp == "" {
		return doc + "        app: {}\n"
	}
	return doc + "        app:\n" + indented(w.releaseApp, 10)
}

func (w exportedWorkspace) write(t *testing.T) pipelinetest.Input {
	t.Helper()
	dir := t.TempDir()
	module := w.module
	if module == "" {
		module = moduleSuite(suiteExports, "")
	}
	files := map[string]string{
		"aggregate.yaml":                      w.aggregate(),
		"manifest.yaml":                       strings.Replace(aliasManifest, "        core/db:", "        core/suite: suite-recipe:1.0.0\n        core/db:", 1),
		"release.yaml":                        w.release(),
		"catalog/components/consumer.yaml":    identityConsumer,
		"catalog/components/suite.yaml":       exportingSuite,
		"catalog/features/marker.yaml":        aliasMarker,
		"catalog/recipes/consumer.yaml":       aliasConsumerRecipe,
		"catalog/recipes/suite.yaml":          exportingSuiteRecipe,
		"catalog/feature-recipes/marker.yaml": aliasMarkerRecipe,
		"catalog/aggregates/suite.yaml":       module,
	}
	if w.inner != "" {
		files["catalog/aggregates/inner.yaml"] = w.inner
	}
	if w.innermost != "" {
		files["catalog/aggregates/innermost.yaml"] = w.innermost
	}
	for rel, content := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return pipelinetest.Input{
		ReleasePath:  filepath.Join(dir, "release.yaml"),
		CatalogPaths: []string{filepath.Join(dir, "catalog"), aliasSharedCatalog},
	}
}

// connection returns the edge the built graph holds from source under alias.
func connection(t *testing.T, w exportedWorkspace, source, alias string) types.IREdge {
	t.Helper()
	result, err := pipelinetest.BuildE(t, w.write(t))
	if err != nil {
		t.Fatalf("the workspace must build, got halt: %v", err)
	}
	for _, edge := range result.IRGraph.Spec.Edges {
		if edge.Source == source && edge.Alias == alias {
			return edge
		}
	}
	t.Fatalf("the graph holds no connection from %q under %q; it holds %v", source, alias, result.IRGraph.Spec.Edges)
	return types.IREdge{}
}

// refusedTarget is what a refused row's one finding must carry.
type refusedTarget struct {
	condition error
	names     []string
	// at, where set, is the location the finding must be positioned at.
	at string
}

// assertOneRefusal holds a build's halt to one finding of the expected condition
// and to no finding of the other conditions a target can be refused under.
func assertOneRefusal(t *testing.T, err error, want refusedTarget) {
	t.Helper()
	if err == nil {
		t.Fatalf("the workspace built; want a halt on %v", want.condition)
	}
	total := 0
	for _, condition := range []error{
		topology.ErrUsesTargetNotExported(), topology.ErrDanglingUsesTarget(), topology.ErrUsesPrunedComponent(),
	} {
		found := pipelinetest.Findings(err, condition)
		total += len(found)
		if !errors.Is(condition, want.condition) {
			continue
		}
		if len(found) != 1 {
			t.Fatalf("the halt carries %d finding(s) of %v; want exactly 1; got %v", len(found), condition, err)
		}
		if at := found[0].Source().Locator; want.at != "" && at != want.at {
			t.Errorf("the finding is positioned at %q; want %q", at, want.at)
		}
		for _, name := range want.names {
			if !strings.Contains(found[0].Error(), name) {
				t.Errorf("the finding does not name %s; got: %s", name, found[0].Error())
			}
		}
	}
	if total != 1 {
		t.Errorf("one wrong target was reported %d times; got %v", total, err)
	}
}

// TestExportedTargetResolution enumerates what a target's name can be against
// what a connection reaches: the whole component, one it exports, either of them
// through a module's alias, or nothing. A refused name is reported once.
func TestExportedTargetResolution(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		target   string
		node     string
		exported string
		refused  *refusedTarget
	}{
		{target: "dify", node: "dify"},
		{target: "dify.api", node: "dify", exported: "api"},
		{target: "dify.console", node: "dify", exported: "console"},
		{target: "m.suite", node: "m.dify"},
		{target: "m.suite.console", node: "m.dify", exported: "console"},
		{target: "m.front", node: "m.dify", exported: "api"},

		{target: "dify.apii", refused: &refusedTarget{topology.ErrUsesTargetNotExported(),
			[]string{`"dify.apii"`, `component "dify"`, `which exports "api, console"`, `wired into socket "databases"`}, ""}},
		{target: "db.api", refused: &refusedTarget{topology.ErrUsesTargetNotExported(),
			[]string{`"db.api"`, `component "db"`, `which exports "nothing"`}, ""}},
		{target: "m.suite.apii", refused: &refusedTarget{topology.ErrUsesTargetNotExported(),
			[]string{`"m.suite.apii"`, `component "m.suite"`, `which exports "api, console"`}, ""}},
		{target: "m.dify.api", refused: &refusedTarget{topology.ErrUsesTargetNotExported(),
			[]string{`"m.dify.api"`, `module "m"`, `which exports "suite, front"`}, ""}},
		{target: "nope.api", refused: &refusedTarget{topology.ErrDanglingUsesTarget(), []string{`"nope.api"`}, ""}},
		{target: "dify.api.port", refused: &refusedTarget{topology.ErrDanglingUsesTarget(), []string{`"dify.api.port"`}, ""}},
		{target: "m.front.api", refused: &refusedTarget{topology.ErrDanglingUsesTarget(), []string{`"m.front.api"`}, ""}},
	} {
		t.Run(tc.target, func(t *testing.T) {
			t.Parallel()
			workspace := exportedWorkspace{app: databases(tc.target)}
			if tc.refused != nil {
				_, err := pipelinetest.BuildE(t, workspace.write(t))
				assertOneRefusal(t, err, *tc.refused)
				return
			}
			edge := connection(t, workspace, "app", "main")
			if edge.Target != tc.node || edge.ExportedComponent != tc.exported {
				t.Errorf("the connection reaches %q, exported component %q; want %q, %q",
					edge.Target, edge.ExportedComponent, tc.node, tc.exported)
			}
		})
	}
}

// TestExportedTargetOnEverySurface holds every place a connection's target is
// written to one reading: the component's own block in both forms, an attachment
// on the component, one on its subsystem, one on its boundary, the Release's entry
// and a module's own document. On the four that draw one connection, a name the
// component does not export is one finding.
func TestExportedTargetOnEverySurface(t *testing.T) {
	t.Parallel()

	marker := func(target string) string { return attachment("marker", "databases", "main", target) }
	for _, tc := range []struct {
		surface       string
		write         func(target string) exportedWorkspace
		source, alias string
		node          string
		drawsMany     bool
	}{
		{surface: "the component's own block, keyed", source: "app", alias: "main", node: "dify",
			write: func(target string) exportedWorkspace { return exportedWorkspace{app: databases(target)} }},
		{surface: "the component's own block, listed", source: "app", alias: "dify.api", node: "dify",
			write: func(target string) exportedWorkspace {
				return exportedWorkspace{app: "uses:\n  databases: [" + target + "]\n"}
			}},
		{surface: "an attachment on the component", source: "app", alias: "main", node: "dify",
			write: func(target string) exportedWorkspace {
				return exportedWorkspace{app: "features:\n" + indented(marker(target), 2)}
			}},
		{surface: "an attachment on the subsystem", source: "app", alias: "main", node: "dify", drawsMany: true,
			write: func(target string) exportedWorkspace { return exportedWorkspace{subsystemFeatures: marker(target)} }},
		{surface: "an attachment on the boundary", source: "app", alias: "main", node: "dify", drawsMany: true,
			write: func(target string) exportedWorkspace { return exportedWorkspace{boundaryFeatures: marker(target)} }},
		{surface: "the Release's entry", source: "app", alias: "main", node: "dify",
			write: func(target string) exportedWorkspace { return exportedWorkspace{releaseApp: databases(target)} }},
		{surface: "a module's own document", source: "m.user", alias: "main", node: "m.dify",
			write: func(target string) exportedWorkspace {
				return exportedWorkspace{module: moduleSuite(suiteExports, databases(target))}
			}},
	} {
		t.Run(tc.surface, func(t *testing.T) {
			t.Parallel()
			edge := connection(t, tc.write("dify.api"), tc.source, tc.alias)
			if edge.Target != tc.node || edge.ExportedComponent != "api" {
				t.Errorf("the connection reaches %q, exported component %q; want %q, %q",
					edge.Target, edge.ExportedComponent, tc.node, "api")
			}
			if tc.drawsMany {
				return
			}
			_, err := pipelinetest.BuildE(t, tc.write("dify.apii").write(t))
			assertOneRefusal(t, err, refusedTarget{topology.ErrUsesTargetNotExported(),
				[]string{`"dify.apii"`, `component "dify"`, `which exports "api, console"`}, ""})
		})
	}
}

// TestExportedTargetThroughModuleExports enumerates what a module's export list
// may publish an exported component by: its own component's, one of its own
// aliases', and one a module it imports publishes whole or alone. The aliases of
// one component a false toggle removed reach the removed component.
func TestExportedTargetThroughModuleExports(t *testing.T) {
	t.Parallel()

	const inner = "aggregates:\n  inner:\n    type: inner-module:1.0.0\n"
	innerModule := strings.Replace(moduleSuite(suiteExports, ""), "name: suite-module", "name: inner-module", 1)
	withInner := func(exports string) exportedWorkspace {
		return exportedWorkspace{
			module: strings.Replace(moduleSuite(exports, ""), "  exportedComponents:\n", indented(inner, 2)+"  exportedComponents:\n", 1),
			inner:  innerModule,
		}
	}
	removed := func(exports string) exportedWorkspace {
		return exportedWorkspace{module: strings.Replace(moduleSuite(exports, ""),
			"      type: core/suite\n", "      type: core/suite\n      active: false\n", 1)}
	}

	for _, tc := range []struct {
		name      string
		workspace exportedWorkspace
		target    string
		node      string
		exported  string
		refused   *refusedTarget
	}{
		{name: "through an alias of the module's own list",
			workspace: exportedWorkspace{module: moduleSuite("whole: dify\nfront: whole.api\n", "")},
			target:    "m.front", node: "m.dify", exported: "api"},
		{name: "one a nested module publishes whole, named in the export",
			workspace: withInner("front: inner.suite.console\n"),
			target:    "m.front", node: "m.inner.dify", exported: "console"},
		{name: "one a nested module publishes alone",
			workspace: withInner("front: inner.front\n"),
			target:    "m.front", node: "m.inner.dify", exported: "api"},
		{name: "one a nested module publishes whole, named in the target",
			workspace: withInner("suite: inner.suite\n"),
			target:    "m.suite.api", node: "m.inner.dify", exported: "api"},
		{name: "one published alone, re-published through three modules",
			workspace: threeModules("front: inner.front\n", "front: innermost.front\n", "front: dify.api\n"),
			target:    "m.front", node: "m.inner.innermost.dify", exported: "api"},
		{name: "one published whole, re-published through three modules",
			workspace: threeModules("whole: inner.whole\n", "whole: innermost.whole\n", "whole: dify\n"),
			target:    "m.whole.console", node: "m.inner.innermost.dify", exported: "console"},

		{name: "a name the component does not export",
			workspace: exportedWorkspace{module: moduleSuite("apii: dify.apii\n", "")},
			target:    "m.apii", refused: &refusedTarget{topology.ErrUsesTargetNotExported(),
				[]string{`"m.apii"`, `an alias of "m.dify.apii"`, `component "m.dify"`, `which exports "api, console"`}, ""}},
		{name: "a loop through an exported name",
			workspace: exportedWorkspace{module: moduleSuite("a: b.api\nb: a\n", "")},
			target:    "m.a", refused: &refusedTarget{topology.ErrDanglingUsesTarget(), []string{`"m.b.api"`}, ""}},
		{name: "one of a removed component",
			workspace: removed(suiteExports),
			target:    "m.front", refused: &refusedTarget{topology.ErrUsesPrunedComponent(), []string{`"m.dify"`}, ""}},
		{name: "one of a removed component, under the component's own name",
			workspace: removed("dify: dify.api\n"),
			target:    "m.dify", refused: &refusedTarget{topology.ErrUsesPrunedComponent(), []string{`"m.dify"`}, ""}},
		{name: "one the target names on a removed component",
			workspace: exportedWorkspace{dify: "active: false\n"},
			target:    "dify.api", refused: &refusedTarget{topology.ErrUsesPrunedComponent(), []string{`"dify"`}, ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.workspace.app = databases(tc.target)
			if tc.refused != nil {
				_, err := pipelinetest.BuildE(t, tc.workspace.write(t))
				assertOneRefusal(t, err, *tc.refused)
				return
			}
			edge := connection(t, tc.workspace, "app", "main")
			if edge.Target != tc.node || edge.ExportedComponent != tc.exported {
				t.Errorf("the connection reaches %q, exported component %q; want %q, %q",
					edge.Target, edge.ExportedComponent, tc.node, tc.exported)
			}
		})
	}
}

// TestExportedTargetAliasBearingAComponentsName enumerates what a module's alias
// `dify` may stand for in a module that holds a component `dify`. The name
// reaches the component, whatever the alias stands for, so a document importing
// the module is refused where the alias is written as one component of another
// rather than a whole one, whether or not that other exports it and whether the
// composition kept that other or a false toggle removed it. Where neither the alias
// nor the target names anything exported, the one finding is the component's. An
// alias standing for no component refuses nothing, and the module's own components
// reach `dify` freely.
func TestExportedTargetAliasBearingAComponentsName(t *testing.T) {
	t.Parallel()

	publishes := func(exports string) exportedWorkspace {
		return exportedWorkspace{module: strings.Replace(moduleSuite(exports, "uses:\n  databases:\n    own:\n      target: dify\n"),
			"    user:\n", "    other:\n      type: core/db\n    user:\n", 1)}
	}
	nested := publishes("dify: inner.front\n")
	nested.module = strings.Replace(nested.module, "  exportedComponents:\n",
		"  aggregates:\n    inner:\n      type: inner-module:1.0.0\n  exportedComponents:\n", 1)
	nested.inner = strings.Replace(moduleSuite(suiteExports, ""), "name: suite-module", "name: inner-module", 1)
	refused := func(target, standsFor string) *refusedTarget {
		return &refusedTarget{topology.ErrUsesTargetNotExported(), []string{
			`"` + target + `"`, `module "m"`, `which lists the alias "dify"`, `standing for "` + standsFor + `"`,
			"Give the alias a name none of the module's components has, and check that what it stands for is exported"},
			".spec.components.app.uses.databases.main"}
	}
	removingOther := func(exports string) exportedWorkspace {
		w := publishes(exports)
		w.module = strings.Replace(w.module, "    other:\n", "    other:\n      active: false\n", 1)
		return w
	}
	sharingItsModulesName := exportedWorkspace{
		rootImports: "dify:\n  type: inner-module:1.0.0\n",
		inner:       strings.Replace(moduleSuite("dify: api\n", ""), "name: suite-module", "name: inner-module", 1),
	}

	for _, tc := range []struct {
		name          string
		workspace     exportedWorkspace
		target        string
		source, alias string
		node          string
		exported      string
		refused       *refusedTarget
	}{
		{name: "one of the component, the target naming it alone", workspace: publishes("dify: dify.api\n"),
			target: "m.dify", refused: refused("m.dify", "dify.api")},
		{name: "one of the component, the target naming another", workspace: publishes("dify: dify.api\n"),
			target: "m.dify.console", refused: refused("m.dify.console", "dify.api")},
		{name: "one of the component, the target naming the same", workspace: publishes("dify: dify.api\n"),
			target: "m.dify.api", refused: refused("m.dify.api", "dify.api")},
		{name: "one of the component, the target naming nothing it exports", workspace: publishes("dify: dify.api\n"),
			target: "m.dify.apii", refused: refused("m.dify.apii", "dify.api")},
		{name: "one of the component, through another alias", workspace: publishes("whole: dify\ndify: whole.api\n"),
			target: "m.dify", refused: refused("m.dify", "dify.api")},
		{name: "one a nested module publishes", workspace: nested,
			target: "m.dify", refused: refused("m.dify", "inner.dify.api")},
		{name: "a name the component does not export, the target naming it alone", workspace: publishes("dify: dify.apii\n"),
			target: "m.dify", refused: refused("m.dify", "dify.apii")},
		{name: "a name the component does not export, the target naming one it does", workspace: publishes("dify: dify.apii\n"),
			target: "m.dify.console", refused: refused("m.dify.console", "dify.apii")},
		{name: "a name another component does not export", workspace: publishes("dify: other.api\n"),
			target: "m.dify", refused: refused("m.dify", "other.api")},
		{name: "one of a removed component", workspace: removingOther("dify: other.api\n"),
			target: "m.dify", refused: refused("m.dify", "other.api")},
		{name: "one of a removed component, through another alias", workspace: removingOther("whole: other\ndify: whole.api\n"),
			target: "m.dify", refused: refused("m.dify", "other.api")},
		{name: "a name the component does not export, the target naming it too", workspace: publishes("dify: dify.apii\n"),
			target: "m.dify.apii", refused: &refusedTarget{topology.ErrUsesTargetNotExported(),
				[]string{`"m.dify.apii"`, `component "m.dify"`, `which exports "api, console"`}, ""}},

		{name: "the component itself", workspace: publishes("dify: dify\n"),
			target: "m.dify", source: "app", alias: "main", node: "m.dify"},
		{name: "the component itself, the target naming one it exports", workspace: publishes("dify: dify\n"),
			target: "m.dify.console", source: "app", alias: "main", node: "m.dify", exported: "console"},
		{name: "another component", workspace: publishes("dify: other\n"),
			target: "m.dify", source: "app", alias: "main", node: "m.dify"},
		{name: "no component", workspace: publishes("dify: nope\n"),
			target: "m.dify", source: "app", alias: "main", node: "m.dify"},
		{name: "one of no component", workspace: publishes("dify: nope.api\n"),
			target: "m.dify", source: "app", alias: "main", node: "m.dify"},
		{name: "no component, beside a component with the module's name exporting one of that name", workspace: sharingItsModulesName,
			target: "dify.dify", source: "app", alias: "main", node: "dify.dify"},
		{name: "one of the component, from inside the module", workspace: publishes("dify: dify.api\n"),
			target: "db", source: "m.user", alias: "own", node: "m.dify"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.workspace.app = databases(tc.target)
			if tc.refused != nil {
				_, err := pipelinetest.BuildE(t, tc.workspace.write(t))
				assertOneRefusal(t, err, *tc.refused)
				return
			}
			edge := connection(t, tc.workspace, tc.source, tc.alias)
			if edge.Target != tc.node || edge.ExportedComponent != tc.exported {
				t.Errorf("the connection reaches %q, exported component %q; want %q, %q",
					edge.Target, edge.ExportedComponent, tc.node, tc.exported)
			}
		})
	}
}

// TestExportedTargetIsReadInTheDocumentThatWroteIt holds what a name is cut
// against: the document that wrote it. The module `dify` stands beside a component
// `dify` exporting `api`, at the root and again inside `m`, so a name `api` written
// in the module is spelled in the composition as the component's exported one is.
// Written alone it names a component of the module, which has none, and the
// component beside the module is never reached; written `dify.api` in the document
// holding both, it reaches that component.
func TestExportedTargetIsReadInTheDocumentThatWroteIt(t *testing.T) {
	t.Parallel()

	module := func(exports, userApp string) string {
		doc := strings.Replace(moduleSuite(exports, userApp), "name: suite-module", "name: inner-module", 1)
		return strings.Replace(doc, "    user:\n", "    web:\n      type: core/suite\n    user:\n", 1)
	}
	beside := func(exports, userApp string) exportedWorkspace {
		return exportedWorkspace{rootImports: "dify:\n  type: inner-module:1.0.0\n", inner: module(exports, userApp)}
	}
	insideM := func(exports, inner string) exportedWorkspace {
		return exportedWorkspace{
			module: strings.Replace(moduleSuite(exports, ""), "  exportedComponents:\n",
				"  aggregates:\n    dify:\n      type: inner-module:1.0.0\n  exportedComponents:\n", 1),
			inner: module(inner, ""),
		}
	}
	drawnBy := func(w exportedWorkspace, app, releaseApp string) exportedWorkspace {
		w.app, w.releaseApp = app, releaseApp
		return w
	}
	missing := func(id string) *refusedTarget {
		return &refusedTarget{topology.ErrDanglingUsesTarget(), []string{`"` + id + `"`}, ""}
	}
	// missingThrough is a target an export alias leads nowhere: the finding
	// names what the author wrote and what it stands for.
	missingThrough := func(written, id string) *refusedTarget {
		return &refusedTarget{topology.ErrDanglingUsesTarget(),
			[]string{`("` + written + `", an alias of "` + id + `",`}, ""}
	}
	const sized = "      infra:\n        pool_size: 7\n"

	for _, tc := range []struct {
		name      string
		workspace exportedWorkspace
		node      string
		exported  string
		sized     bool
		refused   *refusedTarget
	}{
		{name: "a connection in the module, written alone",
			workspace: beside("suite: dify\n", databases("api")), refused: missing("dify.api")},
		{name: "the module's list, written alone",
			workspace: drawnBy(beside("x: api\n", ""), databases("dify.x"), ""), refused: missingThrough("dify.x", "dify.api")},
		{name: "the module's list, written alone behind another alias",
			workspace: drawnBy(beside("x: y\ny: api\n", ""), databases("dify.x"), ""), refused: missingThrough("dify.x", "dify.api")},
		{name: "the module's list, written alone beside a removed component",
			workspace: func() exportedWorkspace {
				w := drawnBy(beside("x: api\n", ""), databases("dify.x"), "")
				w.dify = "active: false\n"
				return w
			}(), refused: missingThrough("dify.x", "dify.api")},
		{name: "the list of a module inside another, written alone and published again",
			workspace: drawnBy(insideM("relay: dify.leak\n", "leak: api\n"), databases("m.relay"), ""), refused: missingThrough("m.relay", "m.dify.api")},
		{name: "the list of a module inside another, naming itself and published again",
			workspace: drawnBy(insideM("relay: dify.api\n", "api: api\n"), databases("m.relay"), ""), refused: missingThrough("m.relay", "m.dify.api")},

		{name: "a connection in a module, through the list of the module it imports",
			workspace: func() exportedWorkspace {
				w := insideM("suite: dify\n", "leak: api\n")
				w.module = moduleSuite("suite: dify\n", databases("inner.leak"))
				w.module = strings.Replace(w.module, "  exportedComponents:\n",
					"  aggregates:\n    inner:\n      type: inner-module:1.0.0\n  exportedComponents:\n", 1)
				return w
			}(), refused: missingThrough("inner.leak", "m.inner.api")},
		{name: "a subsystem's attachment in the module, written alone",
			workspace: exportedWorkspace{rootImports: "dify:\n  type: inner-module:1.0.0\n", inner: attachingSubsystem("api")},
			refused:   missing("dify.api")},

		{name: "a connection beside the module",
			workspace: drawnBy(beside("suite: dify\n", ""), databases("dify.api"), ""), node: "dify", exported: "api"},
		{name: "a list beside the module",
			workspace: drawnBy(insideM("relay: dify.api\n", "suite: dify\n"), databases("m.relay"), ""), node: "m.dify", exported: "api"},
		{name: "the list of a module inside another, naming the component and published again",
			workspace: drawnBy(insideM("relay: dify.leak\n", "leak: web.api\n"), databases("m.relay"), ""), node: "m.dify.web", exported: "api"},
		{name: "a Release entry drawing the connection",
			workspace: drawnBy(beside("suite: dify\n", ""), "", databases("dify.api")+sized), node: "dify", exported: "api", sized: true},
		{name: "a Release entry configuring the connection",
			workspace: drawnBy(beside("suite: dify\n", ""), databases("dify.api"), databases("dify.api")+sized), node: "dify", exported: "api", sized: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.refused != nil {
				_, err := pipelinetest.BuildE(t, tc.workspace.write(t))
				assertOneRefusal(t, err, *tc.refused)
				return
			}
			edge := connection(t, tc.workspace, "app", "main")
			if edge.Target != tc.node || edge.ExportedComponent != tc.exported {
				t.Errorf("the connection reaches %q, exported component %q; want %q, %q",
					edge.Target, edge.ExportedComponent, tc.node, tc.exported)
			}
			if _, configured := edge.Infra.Get("pool_size"); configured != tc.sized {
				t.Errorf("the connection carries the Release's sizing: %v; want %v", configured, tc.sized)
			}
		})
	}
}

// TestExportedTargetYieldsToAModulesComponent holds the order a dotted name is
// read in: where a module `dify` publishes a component of its own as `api`, the
// target `dify.api` names that component, and never what the component `dify`
// exports under the same name.
func TestExportedTargetYieldsToAModulesComponent(t *testing.T) {
	t.Parallel()
	workspace := exportedWorkspace{
		app:         databases("dify.api"),
		rootImports: "dify:\n  type: inner-module:1.0.0\n",
		inner: `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: inner-module
  version: "1.0.0"
spec:
  components:
    store:
      type: core/db
  exportedComponents:
    api: store
`,
	}
	edge := connection(t, workspace, "app", "main")
	if edge.Target != "dify.store" || edge.ExportedComponent != "" {
		t.Errorf("the connection reaches %q, exported component %q; want the module's %q, whole",
			edge.Target, edge.ExportedComponent, "dify.store")
	}
}

// TestExportedTargetRetarget holds a Release's entry to the connection it
// configures: repeating the target, or spelling what it reached by its id, is a
// configuration, and naming the whole component or another it exports redirects
// the connection and halts.
func TestExportedTargetRetarget(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		drawn, named string
		redirects    bool
	}{
		{drawn: "dify.api", named: "dify.api"},
		{drawn: "m.front", named: "m.front"},
		{drawn: "m.front", named: "m.dify.api"},
		{drawn: "m.suite.console", named: "m.dify.console"},

		{drawn: "dify.api", named: "dify.console", redirects: true},
		{drawn: "dify.api", named: "dify", redirects: true},
		{drawn: "dify", named: "dify.api", redirects: true},
		{drawn: "m.front", named: "m.dify", redirects: true},
	} {
		t.Run(tc.drawn+" named "+tc.named, func(t *testing.T) {
			t.Parallel()
			workspace := exportedWorkspace{app: databases(tc.drawn), releaseApp: databases(tc.named)}
			_, err := pipelinetest.BuildE(t, workspace.write(t))
			if !tc.redirects {
				if err != nil {
					t.Fatalf("the workspace must build, got halt: %v", err)
				}
				return
			}
			findings := pipelinetest.Findings(err, topology.ErrReleaseEdgeRetarget())
			if len(findings) != 1 {
				t.Fatalf("the halt carries %d retarget finding(s); want exactly 1; got %v", len(findings), err)
			}
			for _, want := range []string{`declared target "` + tc.drawn + `"`, `target the Release names "` + tc.named + `"`} {
				if !strings.Contains(findings[0].Error(), want) {
					t.Errorf("the finding does not name %s; got: %s", want, findings[0].Error())
				}
			}
		})
	}
}

// TestExportedTargetConnectionsAreCountedApart holds two connections of one
// component to two components one target exports to being two connections: they
// build under two aliases, and share one only as a repeated alias, each named by
// what it reaches.
func TestExportedTargetConnectionsAreCountedApart(t *testing.T) {
	t.Parallel()

	listed := exportedWorkspace{app: "uses:\n  databases: [dify.api, dify.console]\n"}
	for alias, exported := range map[string]string{"dify.api": "api", "dify.console": "console"} {
		if edge := connection(t, listed, "app", alias); edge.Target != "dify" || edge.ExportedComponent != exported {
			t.Errorf("the connection under %q reaches %q, exported component %q; want %q, %q",
				alias, edge.Target, edge.ExportedComponent, "dify", exported)
		}
	}

	shared := exportedWorkspace{app: "uses:\n  databases:\n    main:\n      target: dify.api\n" +
		"  models:\n    main:\n      target: dify.console\n"}
	_, err := pipelinetest.BuildE(t, shared.write(t))
	findings := pipelinetest.Findings(err, topology.ErrDuplicateConnectionAlias())
	if len(findings) != 1 {
		t.Fatalf("the halt carries %d repeated-alias finding(s); want exactly 1; got %v", len(findings), err)
	}
	for _, want := range []string{`with target "dify.console"`, `with target "dify.api"`} {
		if !strings.Contains(findings[0].Error(), want) {
			t.Errorf("the finding does not name %s; got: %s", want, findings[0].Error())
		}
	}
}

// threeModules is the module `m` importing `inner`, which imports `innermost`,
// each publishing what it lists.
func threeModules(m, inner, innermost string) exportedWorkspace {
	imports := func(doc, name string) string {
		return strings.Replace(doc, "  exportedComponents:\n",
			"  aggregates:\n    "+name+":\n      type: "+name+"-module:1.0.0\n  exportedComponents:\n", 1)
	}
	named := func(name, exports string) string {
		return strings.Replace(moduleSuite(exports, ""), "name: suite-module", "name: "+name+"-module", 1)
	}
	return exportedWorkspace{
		module:    imports(moduleSuite(m, ""), "inner"),
		inner:     imports(named("inner", inner), "innermost"),
		innermost: named("innermost", innermost),
	}
}

// attachingSubsystem is the module `inner-module` whose one component sits in a
// subsystem attaching a connection to target.
func attachingSubsystem(target string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: inner-module
  version: "1.0.0"
spec:
  subsystems:
    core:
      features:
` + indented(attachment("marker", "databases", "main", target), 8) + `      components:
        user:
          type: core/consumer
`
}

// TestExportedTargetOfAModuleImportedTwice holds two imports of one module to
// being two instances: each name reaches the component its own import
// contributed.
func TestExportedTargetOfAModuleImportedTwice(t *testing.T) {
	t.Parallel()
	workspace := exportedWorkspace{
		app:         "uses:\n  databases:\n    main:\n      target: m.front\n    other:\n      target: m2.front\n",
		rootImports: "m2:\n  type: suite-module:1.0.0\n",
	}
	for alias, node := range map[string]string{"main": "m.dify", "other": "m2.dify"} {
		if edge := connection(t, workspace, "app", alias); edge.Target != node || edge.ExportedComponent != "api" {
			t.Errorf("the connection under %q reaches %q, exported component %q; want %q, %q",
				alias, edge.Target, edge.ExportedComponent, node, "api")
		}
	}
}

// TestExportedTargetConfiguredInsideAModule holds a Release's entry naming, by
// its id, the component a connection drawn in a module reaches: it configures
// that connection.
func TestExportedTargetConfiguredInsideAModule(t *testing.T) {
	t.Parallel()
	workspace := exportedWorkspace{
		module: moduleSuite(suiteExports, databases("dify.api")),
		releaseModule: "components:\n  user:\n" + indented(databases("m.dify.api")+
			"      infra:\n        pool_size: 7\n", 4),
	}
	edge := connection(t, workspace, "m.user", "main")
	if edge.Target != "m.dify" || edge.ExportedComponent != "api" {
		t.Errorf("the connection reaches %q, exported component %q; want %q, %q",
			edge.Target, edge.ExportedComponent, "m.dify", "api")
	}
	if _, configured := edge.Infra.Get("pool_size"); !configured {
		t.Errorf("the connection carries no sizing of the Release's: %v", edge.Infra)
	}
}
