// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
)

// The export lists whose values name aliases of the same list, driven through
// the real build on both routes into a module: a connection the importing
// Aggregate draws to the module's alias, and a module importing it that
// re-publishes the alias and is connected to in turn.
//
// The catalog is the shared fixture directory (the `core/db` type, its recipe
// and the renderer plugin) and the consumer the alias grid declares. The module
// `own-module` holds the components and the export list a row writes; the
// module `republisher` imports it as `m` and exports the row's re-exports.

// ownListCase is one row: the module's components and export list, the
// re-exports of the module importing it where the route passes through one, the
// target the Aggregate's consumer names, and the condition the build halts on,
// nil for a row that must build.
type ownListCase struct {
	name string
	// module is own-module's spec, beneath `spec:`.
	module string
	// reexports, when set, is the republisher's export list, beneath
	// `exportedComponents:`; the Aggregate then imports the republisher as `q`
	// rather than own-module as `m`.
	reexports string
	target    string
	// releaseUses, when set, is the Release's entry for the consumer, beneath
	// its `app:` key.
	releaseUses string
	halt        error
	// absent, when set, is a condition the halt must not carry beside halt.
	absent error
}

func (c ownListCase) aggregate() string {
	module := "    m:\n      type: own-module:1.0.0\n"
	if c.reexports != "" {
		module = "    q:\n      type: republisher:1.0.0\n"
	}
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: own-list-app
  version: "1.0.0"
spec:
  components:
    app:
      type: core/consumer
` + indented(databases(c.target), 6) + `  aggregates:
` + module
}

func (c ownListCase) release() string {
	module := "m"
	if c.reexports != "" {
		module = "q"
	}
	consumer := "        app: {}\n"
	if c.releaseUses != "" {
		consumer = "        app:\n" + indented(c.releaseUses, 10)
	}
	return `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: own-list-release
  environment: local
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: alias-manifest
  boundaries:
    cluster:
      directory: ./dist/cluster
      aggregates:
        ` + module + `: {}
      components:
` + consumer
}

// documents is the workspace's files by path; the republisher is written only
// where the route passes through it.
func (c ownListCase) documents() map[string]string {
	out := map[string]string{
		"aggregate.yaml":                     c.aggregate(),
		"manifest.yaml":                      aliasManifest,
		"release.yaml":                       c.release(),
		"catalog/components/consumer.yaml":   aliasConsumer,
		"catalog/recipes/consumer.yaml":      aliasConsumerRecipe,
		"catalog/aggregates/own-module.yaml": "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\nmetadata:\n  name: own-module\n  version: \"1.0.0\"\nspec:\n" + indented(c.module, 2),
	}
	if c.reexports != "" {
		out["catalog/aggregates/republisher.yaml"] = "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\nmetadata:\n  name: republisher\n  version: \"1.0.0\"\nspec:\n" +
			"  aggregates:\n    m:\n      type: own-module:1.0.0\n  exportedComponents:\n" + indented(c.reexports, 4)
	}
	return out
}

func writeOwnListWorkspace(t *testing.T, c ownListCase) pipelinetest.Input {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range c.documents() {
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

// TestAModuleExportListIsFollowedThroughItsOwnAliasesOnBothRoutes holds a
// module's export list to one resolution whichever route reaches it. An alias
// naming another alias of the same list resolves through it; two aliases naming
// each other halt the build as the module is merged, whether anything uses them
// or not; and an alias naming a component under its own name (`db: db`) names
// that component, so where a false toggle removed the component the alias goes
// with it, and only a connection to it halts. A connection reaching a removed
// component through an alias, under any name and on either route, halts naming
// the toggle, and a Release entry naming that component by its id names the
// component the connection reaches. Each halting row carries one fault.
func TestAModuleExportListIsFollowedThroughItsOwnAliasesOnBothRoutes(t *testing.T) {
	t.Parallel()

	const (
		chain = "components:\n  x:\n    type: core/db\nexportedComponents:\n  a: b\n  b: x\n"
		loop  = "components:\n  x:\n    type: core/db\nexportedComponents:\n  a: b\n  b: a\n  out: x\n"
		// selfNamedOff publishes `db` under its own name and removes it with a
		// false toggle, beside a component the module keeps.
		selfNamedOff = "components:\n  db:\n    type: core/db\n    active: false\n  keep:\n    type: core/db\n" +
			"exportedComponents:\n  db: db\n  keep: keep\n"
		// shadowOff publishes `other` under the name of a component a false
		// toggle removes.
		shadowOff = "components:\n  db:\n    type: core/db\n    active: false\n  other:\n    type: core/db\n" +
			"exportedComponents:\n  db: other\n"
		// renamedOff publishes `db` under another name and removes it with a
		// false toggle, beside a component the module keeps.
		renamedOff = "components:\n  db:\n    type: core/db\n    active: false\n  keep:\n    type: core/db\n" +
			"exportedComponents:\n  x: db\n  keep: keep\n"
	)
	cases := []ownListCase{
		{name: "an alias naming another alias of the list, used directly", module: chain, target: "m.a"},
		{name: "an alias naming another alias of the list, re-exported", module: chain, reexports: "c: m.a\n", target: "q.c"},

		{name: "a loop nothing uses, imported directly", module: loop, target: "m.out", halt: topology.ErrReexportCycle()},
		{name: "a loop nothing uses, under a module re-exporting another alias", module: loop, reexports: "k: m.out\n", target: "q.k", halt: topology.ErrReexportCycle()},

		{name: "an alias naming its own removed component, unused, imported directly", module: selfNamedOff, target: "m.keep"},
		{name: "an alias naming its own removed component, re-exported and unused", module: selfNamedOff, reexports: "k: m.keep\nd: m.db\n", target: "q.k"},
		{name: "an alias naming its own removed component, connected to directly", module: selfNamedOff, target: "m.db", halt: topology.ErrUsesPrunedComponent()},
		{name: "an alias naming its own removed component, connected to through a re-export", module: selfNamedOff, reexports: "k: m.keep\nd: m.db\n", target: "q.d", halt: topology.ErrUsesPrunedComponent()},
		{name: "an alias renaming a removed component, connected to directly", module: renamedOff, target: "m.x", halt: topology.ErrUsesPrunedComponent()},
		{name: "an alias renaming a removed component, connected to through a re-export", module: renamedOff, reexports: "k: m.keep\nd: m.x\n", target: "q.d", halt: topology.ErrUsesPrunedComponent()},
		{name: "an alias renaming a removed component, configured by a Release entry naming the component", module: renamedOff, target: "m.x",
			releaseUses: "uses:\n  databases:\n    main:\n      target: m.db\n", halt: topology.ErrUsesPrunedComponent(), absent: topology.ErrReleaseEdgeRetarget()},

		{name: "an alias named as a removed component, used directly", module: shadowOff, target: "m.db"},
		{name: "an alias named as a removed component, re-exported", module: shadowOff, reexports: "d: m.db\n", target: "q.d"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, writeOwnListWorkspace(t, tc))
			if tc.halt == nil {
				if err != nil {
					t.Fatalf("the workspace must build, got halt: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.halt) {
				t.Fatalf("the workspace must halt on %v; got %v", tc.halt, err)
			}
			if findings := pipelinetest.Findings(err, tc.halt); len(findings) != 1 {
				t.Errorf("the halt carries %d finding(s) of its condition; want exactly 1; got %v", len(findings), err)
			}
			if tc.absent != nil && errors.Is(err, tc.absent) {
				t.Errorf("the halt must not carry %v; got %v", tc.absent, err)
			}
		})
	}
}
