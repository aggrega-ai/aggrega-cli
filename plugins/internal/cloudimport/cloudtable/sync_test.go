// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template/parse"

	"github.com/aggrega-ai/aggrega-cli/internal/gotmpl"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
)

// hub is the aggrega-hub repository checked out beside this one. The checks
// below read it, and skip, naming the repository, when that checkout is absent.
func hub(t testing.TB) string {
	t.Helper()
	return wasmtest.SiblingPath(t, "aggrega-hub")
}

// committedTable is the generated table f's importer embeds.
func committedTable(f format) string {
	return "../../" + f.pkg + "/table_gen.go"
}

// loadHubOrFail loads f's Recipes of [hub] with what they read.
func loadHubOrFail(t *testing.T, f format) *hubCatalog {
	t.Helper()
	h, err := loadHub(hub(t), f.capability)
	if err != nil {
		t.Fatalf("load %s: %v", hub(t), err)
	}
	return h
}

// shallow reports whether the checkout at dir holds only part of its history.
func shallow(t *testing.T, dir string) bool {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--is-shallow-repository").Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// drift returns where committed differs from regenerated, the first line that
// differs named with both its versions, and empty where the two are one.
func drift(committed, regenerated []byte) string {
	if bytes.Equal(committed, regenerated) {
		return ""
	}
	a, b := strings.Split(string(committed), "\n"), strings.Split(string(regenerated), "\n")
	for i := 0; i < max(len(a), len(b)); i++ {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y || i >= len(a) || i >= len(b) {
			return fmt.Sprintf("line %d is %q committed and %q regenerated", i+1, x, y)
		}
	}
	return "the two differ"
}

// revisionLine matches the line a generated table names its revision on,
// capturing the revision.
var revisionLine = regexp.MustCompile(`(?m)^const TableRevision = "([^"]*)"$`)

// tableDrift returns what is wrong with committed, the text of a generated
// table of f, against rows, images and slot features regenerated from the
// checkout at hub: the first line at which it differs from the regeneration
// rendered with the revision committed itself names — so a row changed by
// hand, or a change to what the table reads, is named, and the hub moving on
// is not — and that revision where it is no commit the checkout holds. A
// checkout without its history cannot say which commits it holds, so there
// the revision is held to nothing.
func tableDrift(t *testing.T, committed []byte, rows []cloudimport.Row, images []cloudimport.ImageRow,
	facts recipeFacts, hub string, f format) []string {
	t.Helper()
	m := revisionLine.FindSubmatch(committed)
	if m == nil {
		return []string{"the committed table names no TableRevision"}
	}
	revision := string(m[1])
	var out []string
	want, err := renderTable(rows, images, facts, revision, f)
	if err != nil {
		t.Fatalf("render the %s table: %v", f.capability, err)
	}
	if d := drift(committed, want); d != "" {
		out = append(out, "its rows are not what the hub's "+f.capability+" Recipes generate ("+d+")")
	}
	if !shallow(t, hub) {
		if err := exec.Command("git", "-C", hub, "cat-file", "-e", revision+"^{commit}").Run(); err != nil {
			out = append(out, fmt.Sprintf("it names the revision %q, which the hub checkout holds no commit of",
				revision))
		}
	}
	return out
}

// TestTheArmTableIsWhatTheHubGenerates regenerates the arm importer's table
// from the hub's arm Recipes and what they read, with the hand file as it is
// committed, renders it naming the revision the committed table names, and
// requires the committed table to be exactly what that writes — so a Recipe
// added, removed or changed in a way a row reads, a Component's labels changed,
// or a library a Recipe imports changed fails here until the table is
// regenerated with `go generate ./plugins/internal/armimport`, and the hub
// committing anything a row does not read never does. The revision committed
// must be a commit the hub checkout holds.
//
// 🔴 PLANTED DEFECTS: edit one generated row of armimport/table_gen.go by hand,
// or name a revision the hub holds no commit of — the cases below do each to a
// copy — and the check names it; a copy naming an older commit that changed
// what the table reads, its rows the same, passes.
func TestTheArmTableIsWhatTheHubGenerates(t *testing.T) {
	t.Parallel()
	checkTableIsWhatTheHubGenerates(t, armFormatOrFail(t))
}

// TestTheCloudFormationTableIsWhatTheHubGenerates is the check of
// TestTheArmTableIsWhatTheHubGenerates for the CloudFormation importer's table,
// its slot features included, regenerated with
// `go generate ./plugins/internal/cfnimport`.
//
// 🔴 PLANTED DEFECTS: edit one generated row of cfnimport/table_gen.go by hand,
// or name a revision the hub holds no commit of — the cases below do each to a
// copy — and the check names it; a copy naming an older commit that changed
// what the table reads, its rows the same, passes.
func TestTheCloudFormationTableIsWhatTheHubGenerates(t *testing.T) {
	t.Parallel()
	checkTableIsWhatTheHubGenerates(t, cfnFormatOrFail(t))
}

// TestTheTerraformTableIsWhatTheHubGenerates is the check of
// TestTheArmTableIsWhatTheHubGenerates for the Terraform importer's table, its
// slot features included, regenerated with
// `go generate ./plugins/internal/tfimport`.
//
// 🔴 PLANTED DEFECTS: edit one generated row of tfimport/table_gen.go by hand,
// or name a revision the hub holds no commit of — the cases below do each to a
// copy — and the check names it; a copy naming an older commit that changed
// what the table reads, its rows the same, passes.
func TestTheTerraformTableIsWhatTheHubGenerates(t *testing.T) {
	t.Parallel()
	checkTableIsWhatTheHubGenerates(t, tfFormatOrFail(t))
}

// checkTableIsWhatTheHubGenerates regenerates f's table from [hub] and
// requires the committed one to be what it writes, and each planted defect
// to be named.
func checkTableIsWhatTheHubGenerates(t *testing.T, f format) {
	t.Helper()
	regenerate := "regenerate it with `go generate ./plugins/internal/" + f.pkg + "` from the aggrega-cli module root"
	rows, notes, err := generateFromHub(hub(t), f, f.table())
	if err != nil {
		t.Fatalf("generate the %s table from %s: %v\n%s", f.capability, hub(t), err, strings.Join(notes, "\n"))
	}
	images, err := generateImagesFromHub(hub(t), f, rows, f.table())
	if err != nil {
		t.Fatalf("generate the %s image rows from %s: %v", f.capability, hub(t), err)
	}
	facts, err := generateFactsFromHub(hub(t), f, f.table())
	if err != nil {
		t.Fatalf("generate the %s Recipe facts from %s: %v", f.capability, hub(t), err)
	}
	got, err := os.ReadFile(committedTable(f))
	if err != nil {
		t.Fatalf("read the committed %s table: %v", f.capability, err)
	}
	for _, d := range tableDrift(t, got, rows, images, facts, hub(t), f) {
		t.Errorf("the committed %s table: %s; %s", f.capability, d, regenerate)
	}

	const field = "\t\tComponent: \""
	at := bytes.Index(got, []byte(field))
	if at < 0 {
		t.Fatalf("the committed %s table holds no row naming a Component, so the planted edit would change "+
			"nothing", f.capability)
	}
	planted := slices.Concat(got[:at+len(field)], []byte("core/planted/needle-"), got[at+len(field):])
	if found := tableDrift(t, planted, rows, images, facts, hub(t), f); !slices.ContainsFunc(found,
		func(d string) bool { return strings.Contains(d, "core/planted/needle-") }) {
		t.Errorf("a generated row edited by hand passes the drift check: %v", found)
	}

	if shallow(t, hub(t)) {
		t.Logf("%s holds no history, so a revision is held to nothing and the revision cases plant nothing", hub(t))
		return
	}
	madeUp := revisionLine.ReplaceAll(slices.Clone(got),
		[]byte(`const TableRevision = "0123456789abcdef0123456789abcdef01234567"`))
	if found := tableDrift(t, madeUp, rows, images, facts, hub(t), f); !slices.ContainsFunc(found,
		func(d string) bool { return strings.Contains(d, "0123456789abcdef0123456789abcdef01234567") }) {
		t.Errorf("a revision the hub holds no commit of passes the drift check: %v", found)
	}
	args := append([]string{"-C", hub(t), "log", "-2", "--format=%H", "--"}, readPaths(f)...)
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		t.Fatalf("read the commits of %s that changed what the %s table reads: %v", hub(t), f.capability, err)
	}
	commits := strings.Fields(string(out))
	if len(commits) < 2 {
		t.Fatalf("%s holds one commit that changed what the %s table reads, so no older one can be named", hub(t),
			f.capability)
	}
	older, err := renderTable(rows, images, facts, commits[1], f)
	if err != nil {
		t.Fatalf("render the %s table naming %s: %v", f.capability, commits[1], err)
	}
	if found := tableDrift(t, older, rows, images, facts, hub(t), f); len(found) > 0 {
		t.Errorf("a table naming the older commit %s, its rows the same, fails the drift check: %v", commits[1],
			found)
	}
}

// unaccounted returns, for each Recipe and FeatureRecipe of h, of f's
// capability, that table neither reaches by a row nor lists in notImported, a
// line naming it; for each notImported entry naming a Recipe a row reaches, a
// line naming both; and for each notImported entry giving no reason, a line
// naming it.
func unaccounted(h *hubCatalog, table cloudimport.Table, f format) ([]string, error) {
	rows, err := table.Rows()
	if err != nil {
		return nil, err
	}
	reached := map[string]string{}
	for _, r := range rows {
		if _, seen := reached[r.Recipe]; !seen {
			reached[r.Recipe] = r.Key
		}
	}
	listed := map[string]bool{}
	var out []string
	for _, n := range table.NotImported {
		listed[n.Recipe] = true
		if key, ok := reached[n.Recipe]; ok {
			out = append(out, fmt.Sprintf("notImported lists %s, which a row of %s reaches: remove one", n.Recipe, key))
		}
		if strings.TrimSpace(n.Reason) == "" {
			out = append(out, "notImported lists "+n.Recipe+" with no reason: write why no row reaches it")
		}
	}
	for _, name := range h.recipeNames() {
		if _, ok := reached[name]; !ok && !listed[name] {
			out = append(out, "the Recipe "+f.capability+"/"+name+" is reached by no row and listed in no "+
				"notImported entry")
		}
	}
	for _, name := range h.featureRecipeNames() {
		if !listed[name] {
			out = append(out, "the FeatureRecipe "+f.capability+"/"+name+" is listed in no notImported entry")
		}
	}
	return out, nil
}

// TestEveryArmRecipeIsAccountedFor reads every arm Recipe and FeatureRecipe the
// hub holds as the test runs and requires each to be reached by a row of the
// arm table or listed in its notImported with a reason, and no Recipe both: a
// Recipe the hub gains fails here until the importer maps it or says why not.
//
// 🔴 PLANTED DEFECT: delete a row — the case below does so to a copy of the
// table, dropping a generated row no other row's Recipe shares — and the
// check names its Recipe.
func TestEveryArmRecipeIsAccountedFor(t *testing.T) {
	t.Parallel()
	checkEveryRecipeIsAccountedFor(t, armFormatOrFail(t))
}

// TestEveryCloudFormationRecipeIsAccountedFor is the check of
// TestEveryArmRecipeIsAccountedFor for the CloudFormation importer's table.
//
// 🔴 PLANTED DEFECT: delete a row — the case below does so to a copy of the
// table, dropping a generated row no other row's Recipe shares — and the
// check names its Recipe.
func TestEveryCloudFormationRecipeIsAccountedFor(t *testing.T) {
	t.Parallel()
	checkEveryRecipeIsAccountedFor(t, cfnFormatOrFail(t))
}

// TestEveryTerraformRecipeIsAccountedFor is the check of
// TestEveryArmRecipeIsAccountedFor for the Terraform importer's table.
//
// 🔴 PLANTED DEFECT: delete a row — the case below does so to a copy of the
// table, dropping a generated row no other row's Recipe shares — and the
// check names its Recipe.
func TestEveryTerraformRecipeIsAccountedFor(t *testing.T) {
	t.Parallel()
	checkEveryRecipeIsAccountedFor(t, tfFormatOrFail(t))
}

// checkEveryRecipeIsAccountedFor requires every Recipe and FeatureRecipe of
// f's capability [hub] holds to be accounted for by f's table, and a deleted
// row to be named.
func checkEveryRecipeIsAccountedFor(t *testing.T, f format) {
	t.Helper()
	h := loadHubOrFail(t, f)
	table := f.table()
	findings, err := unaccounted(h, table, f)
	if err != nil {
		t.Fatalf("read the %s table's rows: %v", f.capability, err)
	}
	for _, finding := range findings {
		t.Errorf("%s: map it in plugins/internal/%s/table.go, or list it in notImported there with why, then "+
			"run `go generate ./plugins/internal/%s`", finding, f.pkg, f.pkg)
	}

	recipes := map[string]int{}
	for _, r := range table.Generated {
		recipes[r.Recipe]++
	}
	for _, r := range table.Hand {
		recipes[r.Recipe]++
	}
	drop := -1
	for i, r := range table.Generated {
		if recipes[r.Recipe] == 1 {
			drop = i
			break
		}
	}
	if drop < 0 {
		t.Fatalf("every generated row shares its Recipe with another, so deleting one would change nothing")
	}
	planted := table
	planted.Generated = slices.Delete(slices.Clone(table.Generated), drop, drop+1)
	findings, err = unaccounted(h, planted, f)
	if err != nil {
		t.Fatalf("read the planted table's rows: %v", err)
	}
	name := f.capability + "/" + table.Generated[drop].Recipe + " "
	if !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, name) }) {
		t.Errorf("a table without the row of %s passes the coverage check: %v", name, findings)
	}
}

// missingEntities returns a line for each hand row of table that names a
// Component or a Recipe h does not hold, gives a category other than its
// Component's category label, or a trait its Component's labels do not carry
// with that value; for each notImported entry naming a Recipe or FeatureRecipe
// of f's capability h does not hold; and for each Recipe f's hand Whens are
// written for that h does not hold. A hand row leaving its Component, category
// or Recipe unset takes the generated row's of its identity, as merging it
// does.
func missingEntities(h *hubCatalog, table cloudimport.Table, f format) []string {
	generated := map[string]cloudimport.Row{}
	for _, g := range table.Generated {
		generated[g.Identity()] = g
	}
	recipes := map[string]bool{}
	for _, name := range h.recipeNames() {
		recipes[name] = true
	}
	var out []string
	for _, r := range table.Hand {
		g := generated[r.Identity()]
		component, category, recipe := cmp.Or(r.Component, g.Component), cmp.Or(r.Category, g.Category),
			cmp.Or(r.Recipe, g.Recipe)
		row := "the hand row of " + r.Key + cloudimport.WhenText(r.When)
		if labels, ok := h.labels[component]; !ok {
			out = append(out, fmt.Sprintf("%s names the Component %q, which the hub holds no version of", row,
				component))
		} else {
			if category != labels[schemadraft.LabelCategory] {
				out = append(out, fmt.Sprintf("%s gives the category %q, and the hub's %s carries %q", row,
					category, component, labels[schemadraft.LabelCategory]))
			}
			for _, label := range slices.Sorted(maps.Keys(r.Traits)) {
				want, carried := labels[label]
				if label == schemadraft.LabelCategory || !carried || want != r.Traits[label] {
					out = append(out, fmt.Sprintf("%s gives the trait %s=%q, and the hub's %s carries %q under "+
						"it, the category being no trait", row, label, r.Traits[label], component, want))
				}
			}
		}
		if !recipes[recipe] {
			out = append(out, fmt.Sprintf("%s names the Recipe %s/%s, which the hub holds no version of", row,
				f.capability, recipe))
		}
	}
	featureRecipes := map[string]bool{}
	for _, name := range h.featureRecipeNames() {
		featureRecipes[name] = true
	}
	for _, n := range table.NotImported {
		if !recipes[n.Recipe] && !featureRecipes[n.Recipe] {
			out = append(out, "notImported lists "+n.Recipe+", which the hub holds no "+f.capability+" Recipe or "+
				"FeatureRecipe of")
		}
	}
	if f.whens != nil {
		for _, name := range slices.Sorted(maps.Keys(f.whens())) {
			if !recipes[name] {
				out = append(out, "Whens are written for the Recipe "+f.capability+"/"+name+", which the hub holds "+
					"no version of")
			}
		}
	}
	return out
}

// TestEveryHandRowNamesAHubEntity requires every Component and Recipe a hand
// row of the arm table names, and every Recipe its notImported lists, to be
// one the hub holds, and every hand row's category and traits to be its
// Component's labels, which the importer scores a candidate by.
//
// 🔴 PLANTED DEFECTS: name a Component the hub does not hold in a hand row,
// give one a category other than its Component's, or a trait its Component
// does not carry — the cases below add each to a copy of the table — and the
// check names it.
func TestEveryHandRowNamesAHubEntity(t *testing.T) {
	t.Parallel()
	checkEveryHandRowNamesAHubEntity(t, armFormatOrFail(t), "Microsoft.Planted/needles")
}

// TestEveryCloudFormationHandRowNamesAHubEntity is the check of
// TestEveryHandRowNamesAHubEntity for the CloudFormation importer's table, the
// Recipes its hand Whens are written for included.
//
// 🔴 PLANTED DEFECTS: name a Component the hub does not hold in a hand row,
// give one a category other than its Component's, a trait its Component does
// not carry, or write Whens for a Recipe the hub does not hold — the cases
// below add each to a copy of the table — and the check names it.
func TestEveryCloudFormationHandRowNamesAHubEntity(t *testing.T) {
	t.Parallel()
	f := cfnFormatOrFail(t)
	checkEveryHandRowNamesAHubEntity(t, f, "AWS::Planted::Needle")
	checkHandWhensNameHubRecipes(t, f, []string{"Properties", "X"})
}

// TestEveryTerraformHandRowNamesAHubEntity is the check of
// TestEveryCloudFormationHandRowNamesAHubEntity for the Terraform importer's
// table.
//
// 🔴 PLANTED DEFECTS: name a Component the hub does not hold in a hand row,
// give one a category other than its Component's, a trait its Component does
// not carry, or write Whens for a Recipe the hub does not hold — the cases
// below add each to a copy of the table — and the check names it.
func TestEveryTerraformHandRowNamesAHubEntity(t *testing.T) {
	t.Parallel()
	f := tfFormatOrFail(t)
	checkEveryHandRowNamesAHubEntity(t, f, "aws_planted_needle")
	checkHandWhensNameHubRecipes(t, f, []string{"planted"})
	checkWholeHandRowsCarryTheirRequirements(t, f)
}

// unrequired returns a line for each hand row of table written whole — naming
// a Recipe, and sharing its key and When with no generated row — that leaves
// out of its Requires a values key its Component requires and declares no
// default for, with its type, as a generated row carries it; and for each such
// row that neither places nor requires, with why, an infra key its Recipe's
// assertions halt the build without ([requiredInfra]).
func unrequired(t *testing.T, h *hubCatalog, table cloudimport.Table) []string {
	t.Helper()
	generated := map[string]bool{}
	for _, g := range table.Generated {
		generated[g.Identity()] = true
	}
	var out []string
	for _, r := range table.Hand {
		if r.Recipe == "" || generated[r.Identity()] {
			continue
		}
		row := fmt.Sprintf("the hand row of %s%s, written whole,", r.Key, cloudimport.WhenText(r.When))
		for _, req := range h.requires[r.Component] {
			if !slices.Contains(r.Requires, req) {
				out = append(out, fmt.Sprintf("%s requires no %s of type %q, which its Component %s requires and "+
					"declares no default for", row, req.Key, req.Type, r.Component))
			}
		}
		recipe, ok := h.recipe(r.Recipe)
		if !ok {
			continue
		}
		src, err := h.read(recipe)
		if err != nil {
			t.Fatalf("read the Recipe %s: %v", r.Recipe, err)
		}
		for _, key := range requiredInfra(src) {
			placed := slices.ContainsFunc(r.Infra, func(p cloudimport.Placement) bool { return p.Key == key }) ||
				slices.ContainsFunc(r.Folds, func(f cloudimport.Fold) bool {
					return slices.Equal(f.Key, []string{"infra", key})
				})
			required := slices.ContainsFunc(r.Requires, func(q cloudimport.Requirement) bool {
				return q.Key == "infra."+key && q.Why != ""
			})
			if !placed && !required {
				out = append(out, fmt.Sprintf("%s neither places infra.%s nor requires it with why, and its Recipe "+
					"%s halts the build without it", row, key, r.Recipe))
			}
		}
	}
	return out
}

// requiredInfra returns the infra keys r's assertions halt the build without,
// each once in the order written: each a branch calling fail reads where a
// condition not (optional .infra "<key>" <default>) or not .infra.<key>
// holds. An infra.overrides key is not one of them.
func requiredInfra(r recipeSource) []string {
	var out []string
	var walk func(n *parse.ListNode)
	walk = func(n *parse.ListNode) {
		if n == nil {
			return
		}
		for _, c := range n.Nodes {
			switch c := c.(type) {
			case *parse.IfNode:
				if key, ok := unsetInfra(c.Pipe); ok && fails(c.List) && !slices.Contains(out, key) {
					out = append(out, key)
				}
				walk(c.List)
				walk(c.ElseList)
			case *parse.WithNode:
				walk(c.List)
				walk(c.ElseList)
			case *parse.RangeNode:
				walk(c.List)
				walk(c.ElseList)
			}
		}
	}
	for _, text := range r.assertions {
		if root, err := gotmpl.ParseTree(text, "{{", "}}"); err == nil {
			if l, ok := root.(*parse.ListNode); ok {
				walk(l)
			}
		}
	}
	return out
}

// unsetInfra returns the infra key the condition p tests is unset: not
// (optional .infra "<key>" <default>), or not .infra.<key>.
func unsetInfra(p *parse.PipeNode) (string, bool) {
	if p == nil || len(p.Decl) > 0 || len(p.Cmds) != 1 || len(p.Cmds[0].Args) != 2 {
		return "", false
	}
	args := p.Cmds[0].Args
	if fn, ok := args[0].(*parse.IdentifierNode); !ok || fn.Ident != "not" {
		return "", false
	}
	switch a := args[1].(type) {
	case *parse.FieldNode:
		if len(a.Ident) == 2 && a.Ident[0] == "infra" && a.Ident[1] != "overrides" {
			return a.Ident[1], true
		}
	case *parse.PipeNode:
		if len(a.Decl) > 0 || len(a.Cmds) != 1 || len(a.Cmds[0].Args) != 4 {
			return "", false
		}
		c := a.Cmds[0].Args
		fn, isFn := c[0].(*parse.IdentifierNode)
		field, isField := c[1].(*parse.FieldNode)
		key, isKey := c[2].(*parse.StringNode)
		if isFn && fn.Ident == "optional" && isField && slices.Equal(field.Ident, []string{"infra"}) && isKey &&
			key.Text != "overrides" {
			return key.Text, true
		}
	}
	return "", false
}

// checkWholeHandRowsCarryTheirRequirements requires each hand row of f's
// table written whole to carry the values keys its Component requires and the
// infra keys its Recipe halts without, and a hand row leaving one out to be
// named.
//
// 🔴 PLANTED DEFECTS: a copy of the table whose hand row of a Component
// requiring a values key leaves its Requires out, and one whose hand row of a
// Recipe halting without an infra key neither places nor requires it, are
// each named.
func checkWholeHandRowsCarryTheirRequirements(t *testing.T, f format) {
	t.Helper()
	h := loadHubOrFail(t, f)
	table := f.table()
	for _, finding := range unrequired(t, h, table) {
		t.Errorf("%s: write it under Requires in plugins/internal/%s/table.go", finding, f.pkg)
	}
	generated := map[string]bool{}
	for _, g := range table.Generated {
		generated[g.Identity()] = true
	}
	i := slices.IndexFunc(table.Hand, func(r cloudimport.Row) bool {
		return r.Recipe != "" && !generated[r.Identity()] && len(h.requires[r.Component]) > 0
	})
	if i < 0 {
		t.Fatalf("no hand row of the %s table written whole names a Component requiring a values key, so the "+
			"planted row would plant nothing", f.capability)
	}
	planted := table
	planted.Hand = slices.Clone(table.Hand)
	planted.Hand[i].Requires = nil
	if found := unrequired(t, h, planted); !slices.ContainsFunc(found, func(s string) bool {
		return strings.Contains(s, "which its Component "+table.Hand[i].Component+" requires")
	}) {
		t.Errorf("a hand row written whole requiring nothing of its Component %s passes the requirement check",
			table.Hand[i].Component)
	}
	j := slices.IndexFunc(table.Hand, func(r cloudimport.Row) bool {
		if r.Recipe == "" || generated[r.Identity()] || len(r.Infra) == 0 {
			return false
		}
		recipe, ok := h.recipe(r.Recipe)
		if !ok {
			return false
		}
		src, err := h.read(recipe)
		return err == nil && slices.ContainsFunc(requiredInfra(src), func(key string) bool {
			return slices.ContainsFunc(r.Infra, func(p cloudimport.Placement) bool { return p.Key == key })
		})
	})
	if j < 0 {
		t.Fatalf("no hand row of the %s table written whole places an infra key its Recipe halts without, so the "+
			"planted row would plant nothing", f.capability)
	}
	planted.Hand = slices.Clone(table.Hand)
	planted.Hand[j].Infra, planted.Hand[j].Requires = nil, nil
	if found := unrequired(t, h, planted); !slices.ContainsFunc(found, func(s string) bool {
		return strings.Contains(s, "neither places infra.") && strings.Contains(s, table.Hand[j].Recipe)
	}) {
		t.Errorf("a hand row written whole placing no infra key its Recipe %s halts without passes the "+
			"requirement check: %v", table.Hand[j].Recipe, found)
	}
}

// checkHandWhensNameHubRecipes requires Whens written by hand for a Recipe
// [hub] does not hold, each a When at the path given, to be named.
func checkHandWhensNameHubRecipes(t *testing.T, f format, path []string) {
	t.Helper()
	h := loadHubOrFail(t, f)
	whens := f.whens()
	f.whens = func() map[string][][]cloudimport.Pred {
		out := maps.Clone(whens)
		out["planted-needle"] = [][]cloudimport.Pred{{{Path: path, Op: cloudimport.OpPresent}}}
		return out
	}
	if found := missingEntities(h, f.table(), f); !slices.ContainsFunc(found, func(d string) bool {
		return strings.Contains(d, "Whens are written for the Recipe "+f.capability+"/planted-needle")
	}) {
		t.Errorf("Whens written for a Recipe the hub does not hold pass the existence check: %v", found)
	}
}

// checkEveryHandRowNamesAHubEntity requires every entity f's table names to be
// one [hub] holds, and a hand row keyed key naming a Component the hub does
// not hold, a category other than its Component's or a trait its Component
// does not carry to be named.
func checkEveryHandRowNamesAHubEntity(t *testing.T, f format, key string) {
	t.Helper()
	h := loadHubOrFail(t, f)
	table := f.table()
	for _, finding := range missingEntities(h, table, f) {
		t.Errorf("%s: correct plugins/internal/%s/table.go", finding, f.pkg)
	}

	recipes := h.recipeNames()
	const component = "core/datastore/postgres"
	labels, ok := h.labels[component]
	if len(recipes) == 0 || !ok || labels[schemadraft.LabelCategory] != "datastore" {
		t.Fatalf("the hub holds no %s Recipe, or no %s in the datastore category, so the planted rows would "+
			"plant nothing", f.capability, component)
	}
	for _, c := range []struct {
		name string
		row  cloudimport.Row
		want string
	}{
		{"a Component the hub does not hold", cloudimport.Row{Component: "core/planted/needle",
			Category: "datastore"}, `the Component "core/planted/needle"`},
		{"a category not its Component's", cloudimport.Row{Component: component, Category: "planted-needle"},
			`the category "planted-needle"`},
		{"a trait its Component does not carry", cloudimport.Row{Component: component, Category: "datastore",
			Traits: map[string]string{"component.aggrega.ai/type": "planted-needle"}},
			`the trait component.aggrega.ai/type="planted-needle"`},
	} {
		planted := table
		c.row.Key, c.row.Recipe = key, recipes[0]
		planted.Hand = append(slices.Clone(table.Hand), c.row)
		findings := missingEntities(h, planted, f)
		if !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, c.want) }) {
			t.Errorf("a hand row with %s passes the existence check: %v", c.name, findings)
		}
	}
}
