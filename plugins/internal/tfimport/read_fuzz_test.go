// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
)

// FuzzReadDir reads a fuzzed document as a .tf and as a .tf.json file of the
// imported directory, as the file of a directory a module call of the root
// reaches, and beneath .terraform/ beside a variable file holding it, and as
// the record of the installed modules beside a root calling a registry
// module, and as the dependency lock file beside a root module of itself,
// each read into the graph where its directories read; it is seeded
// with every file of the testdata. No input panics, and two reads of one
// input give one result.
func FuzzReadDir(f *testing.F) {
	err := filepath.WalkDir("testdata", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f.Add(b)
		return nil
	})
	if err != nil {
		f.Fatal(err)
	}
	calling := []byte("module \"child\" {\n  source = \"./child\"\n}\n")
	published := []byte("module \"db\" {\n  source = \"terraform-aws-modules/rds/aws\"\n}\n")
	f.Fuzz(func(t *testing.T, doc []byte) {
		requests := [][]file{
			{{Name: "main.tf", Bytes: doc}},
			{{Name: "main.tf.json", Bytes: doc}},
			{{Name: "main.tf", Bytes: calling}, {Name: "child/main.tf", Bytes: doc}},
			{{Name: "main.tf", Bytes: calling}, {Name: "child/main.tf.json", Bytes: doc}},
			{{Name: "main.tf", Bytes: calling}, {Name: ".terraform/modules/child/main.tf", Bytes: doc},
				{Name: "terraform.tfvars", Bytes: doc}},
			{{Name: "main.tf", Bytes: published}, {Name: ".terraform/modules/modules.json", Bytes: doc}},
			{{Name: "main.tf", Bytes: doc}, {Name: ".terraform.lock.hcl", Bytes: doc}},
		}
		for _, files := range requests {
			if once, twice := readAll(files), readAll(files); once != twice {
				t.Fatalf("two reads of one input differ:\n%s\n%s", once, twice)
			}
		}
	})
}

// readAll reads files as an import does, choosing the root through
// selectRoot and reading each unit's directory, then, where a root is chosen
// and every directory reads, its variables, its record of the installed
// modules, its providers and the graph of the root and the local modules it
// reaches, with each node's label, its repetitions expanded as the core
// expands them, and writes what it reads as text.
func readAll(files []file) string {
	var b strings.Builder
	root, others, diags := selectRoot(files, cloudimport.Settings{})
	fmt.Fprintf(&b, "root %+v, others %+v, diagnostics %+v\n", root, others, diags)
	dirs := map[string]*config{}
	for _, u := range units(files) {
		cfg, diags := readDir(u.Path, files)
		fmt.Fprintf(&b, "%s: %+v\n", u.Path, diags)
		if cfg != nil {
			b.WriteString(render(cfg.Blocks, true))
			fmt.Fprintf(&b, "not read: %q, skipped: %q\n", cfg.NotRead, cfg.Skipped)
			dirs[cfg.Dir] = cfg
		}
	}
	top := dirs[path.Clean(root.Path)]
	if len(diags) != 0 || top == nil || len(dirs) != len(units(files)) {
		return b.String()
	}
	vars, diags := readParams(top, files, hostParse)
	installed, installedDiags := readInstalled(top.Dir, files, hostParse)
	provs, providerDiags := readProviders(top, lockOf(top.Dir, files), hostParse)
	g, graphDiags := buildGraph(top, dirs, installed, vars, provs)
	fmt.Fprintf(&b, "parameters %+v, installed %+v, diagnostics %+v %+v %+v %+v\n", vars, installed, diags,
		installedDiags, providerDiags, graphDiags)
	if g == nil {
		return b.String()
	}
	labels := keyLabels(g)
	fmt.Fprintf(&b, "expanded %+v\n", cloudimport.Expand(g))
	for _, n := range g.Nodes {
		fmt.Fprintf(&b, "%s %s %s %v %s %q %q %+v %+v %+v", n.ID, labels[n.ID], n.Type, n.Existing, n.Source, n.Form,
			n.DependsOn, n.Body, n.AsWritten, n.Condition)
		if n.Module != nil {
			fmt.Fprintf(&b, " %+v", *n.Module)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "outputs %+v, read %q, not read %q, notes %q\n", g.Outputs, g.Read, g.NotRead, g.Notes)
	return b.String()
}
