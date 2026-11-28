// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package importops

// End-to-end proofs of the terraform importer through the real Import, as the
// core importer the binary carries: the two forms a configuration is written
// in, the root module an import starts from in a directory holding several, a
// configuration mapping Recipes of two clouds, a re-import and a sync of the
// drafts, and a drafted name the catalog already holds. Each case runs over a
// workspace whose catalog folder holds the standard catalog, and reads the
// configurations committed under testdata/terraform.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/internal/authoredcontent"
	"github.com/aggrega-ai/aggrega-cli/internal/embeddedentities"
	"github.com/aggrega-ai/aggrega-cli/internal/importops/importopstest"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// terraformTestdata is where the cases' configurations sit.
const terraformTestdata = "testdata/terraform/"

// terraformWorkspace carries the terraform importer and lays a workspace whose
// catalog folder holds every entity of the standard catalog but its Plugin
// entities, offline, with the importer attached with settings where they are
// given. It returns the workspace and its directory. The carried set is
// process-wide, so no case calling it is parallel.
func terraformWorkspace(t *testing.T, settings map[string]any) (*workspaceconfig.ResolvedWorkspace, string) {
	t.Helper()
	embeddedentities.Require(t)
	importopstest.CarryImporters(t, terraformImporter)
	wsDir := aWorkspaceDir(t)
	for _, kind := range hubCatalogKinds(t) {
		if err := os.CopyFS(filepath.Join(wsDir, "catalog", kind), os.DirFS(filepath.Join(platformHub(t), kind))); err != nil {
			t.Fatalf("copy the standard catalog's %s entities: %v", kind, err)
		}
	}
	var attachments []importopstest.Attachment
	if settings != nil {
		attachments = append(attachments, importopstest.SchemaImporterAttachment(t, terraformImporter, settings))
	}
	importopstest.WriteOfflineConfiguration(t, wsDir, attachments...)
	return resolveWorkspaceAt(t, wsDir), wsDir
}

// terraformSource copies the directory testdata/terraform/<name> into a
// directory of its own, as a user's source sits beside no import, and returns
// the copy.
func terraformSource(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), filepath.Base(name))
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(terraformTestdata, filepath.FromSlash(name)))); err != nil {
		t.Fatalf("copy the configuration directory %s: %v", name, err)
	}
	return dir
}

// terraformImport imports the directory source for target into outputDir,
// with the delivery and the sync given.
func terraformImport(t *testing.T, rw *workspaceconfig.ResolvedWorkspace, source, target, outputDir string, sync bool,
	delivery authoredcontent.Delivery) (Result, error) {
	t.Helper()
	return armImport(t, rw, source, target, outputDir, sync, delivery)
}

// TestTerraformImportTfAndTfJsonDraftAlike imports one configuration written in
// the HCL syntax and in the JSON syntax: the two draft the same Aggregate,
// Release and Manifest, apart from the name of the file each says it read and
// the name each takes from its directory.
func TestTerraformImportTfAndTfJsonDraftAlike(t *testing.T) {
	rw, wsDir := terraformWorkspace(t, nil)
	var drafted []map[string]string
	for _, form := range []string{"tf", "tfjson"} {
		res, err := terraformImport(t, rw, terraformSource(t, "forms/"+form), "", filepath.Join(wsDir, form), false,
			authoredcontent.DeliveryReport)
		if err != nil || res.Halted() {
			t.Fatalf("the import of the %s form: %v %+v", form, err, res.Diagnostics)
		}
		if res.Format != "terraform" {
			t.Errorf("the %s form was read as %q, want terraform", form, res.Format)
		}
		files := map[string]string{}
		for _, name := range []string{"aggregate.yaml", "release.yaml", ManifestFileName} {
			lines := slices.DeleteFunc(strings.Split(fileNamed(t, res, name), "\n"),
				func(line string) bool { return strings.HasPrefix(line, "# Sources read:") })
			files[name] = strings.ReplaceAll(strings.Join(lines, "\n"), "imported/"+form, "imported/flow")
		}
		drafted = append(drafted, files)
	}
	for name, want := range drafted[0] {
		if got := drafted[1][name]; got != want {
			t.Errorf("the JSON form's %s differs from the HCL form's:\n%s\nagainst\n%s", name, got, want)
		}
	}
	if got := drafted[0]["aggregate.yaml"]; !strings.Contains(got, "    orders:\n      type: core/datastore/postgres\n") {
		t.Errorf("the Aggregate is\n%s\nwant the instance drafted as core/datastore/postgres", got)
	}
}

// TestTerraformEnvsRootSetting imports the directory holding two environments,
// each calling one module kept beside them: with no root setting the importer
// halts source-refused naming both environments and the root setting, drafting
// nothing; with the attachment's root setting naming one environment the
// import starts from it alone, reads the module through the path leaving its
// directory, and names the other environment as not read.
func TestTerraformEnvsRootSetting(t *testing.T) {
	t.Run("no root setting", func(t *testing.T) {
		rw, ws := terraformWorkspace(t, nil)
		res, err := terraformImport(t, rw, terraformSource(t, "envs"), "", filepath.Join(ws, "out"), false,
			authoredcontent.DeliveryReport)
		if err != nil {
			t.Fatalf("the import was refused: %v", err)
		}
		halts := diagnosticsCodedAs(res, "source-refused")
		if !res.Halted() || len(halts) != 1 || !strings.Contains(halts[0].Message, "envs/dev/, envs/prod/") ||
			!strings.Contains(halts[0].Message, "root") {
			t.Fatalf("the import of two environments reports %+v", res.Diagnostics)
		}
		if got := draftPaths(res); len(got) != 0 {
			t.Errorf("the refused import drafted %v", got)
		}
	})

	t.Run("the root setting names one", func(t *testing.T) {
		rw, ws := terraformWorkspace(t, map[string]any{"root": "envs/prod"})
		res, err := terraformImport(t, rw, terraformSource(t, "envs"), "", filepath.Join(ws, "out"), false,
			authoredcontent.DeliveryReport)
		if err != nil || res.Halted() {
			t.Fatalf("the import: %v %+v", err, res.Diagnostics)
		}
		aggregate := fileNamed(t, res, "aggregate.yaml")
		if !strings.Contains(aggregate, "# Sources read: envs/prod/main.tf, modules/db/main.tf.") ||
			!strings.Contains(aggregate, "Not read: envs/dev/") {
			t.Errorf("the Aggregate opens\n%s\nwant envs/prod and the module read and envs/dev named not read", aggregate)
		}
		if !strings.Contains(aggregate, "    db-this:\n      type: core/datastore/postgres\n") {
			t.Errorf("the Aggregate is\n%s\nwant the module's instance drafted as core/datastore/postgres", aggregate)
		}
		if got := fileNamed(t, res, "release.yaml"); strings.Contains(got, "orders-dev") {
			t.Errorf("the Release holds the other environment's value:\n%s", got)
		}
	})
}

// TestTerraformMixedCloudsMapBothRecipes imports one configuration holding an
// Amazon RDS instance and a Cloud SQL instance: both are mapped to the
// PostgreSQL Component, and the Manifest maps each to the Recipe of its own
// cloud.
func TestTerraformMixedCloudsMapBothRecipes(t *testing.T) {
	rw, ws := terraformWorkspace(t, nil)
	res, err := terraformImport(t, rw, terraformSource(t, "mixed"), "", filepath.Join(ws, "out"), false,
		authoredcontent.DeliveryReport)
	if err != nil || res.Halted() {
		t.Fatalf("the import: %v %+v", err, res.Diagnostics)
	}
	manifest := fileNamed(t, res, ManifestFileName)
	for _, want := range []string{"orders: terraform/postgres-rds\n", "sql-database-instance-ledger: terraform/postgres-cloud-sql\n"} {
		if !strings.Contains(manifest, want) {
			t.Errorf("the Manifest is\n%s\nwant it to map %s", manifest, want)
		}
	}
	aggregate := fileNamed(t, res, "aggregate.yaml")
	if strings.Count(aggregate, "type: core/datastore/postgres\n") != 2 {
		t.Errorf("the Aggregate is\n%s\nwant both instances drafted as core/datastore/postgres", aggregate)
	}
}

// The paths of the Component and the Recipe the drafted-from-source
// configuration's parameter resource drafts, beneath the output directory.
const (
	ssmComponent = "catalog/component/imported/component/aws-ssm-parameter/0.1.0/component.yaml"
	ssmRecipe    = "catalog/recipe/terraform/aws-ssm-parameter/0.1.0/recipe.yaml"
)

// TestTerraformReimportDraftsTheSameSet imports a configuration that drafts a
// Component of its own, imports it again over the drafts, and syncs: the sync
// finds the drafts in step and removes nothing, a plain second import is
// refused over the Aggregate it would overwrite, and the Component the
// Aggregate references is still on disk.
func TestTerraformReimportDraftsTheSameSet(t *testing.T) {
	rw, wsDir := terraformWorkspace(t, nil)
	source := terraformSource(t, "forms/tf")

	first, err := terraformImport(t, rw, source, "", wsDir, false, authoredcontent.DeliveryWrite)
	if err != nil || first.Halted() {
		t.Fatalf("the import: %v %+v", err, first.Diagnostics)
	}
	again, err := terraformImport(t, rw, source, "", wsDir, true, authoredcontent.DeliveryReport)
	if err != nil || again.Halted() {
		t.Fatalf("the sync: %v %+v", err, again.Diagnostics)
	}
	if len(again.Drift) != 0 || len(again.Files) != 0 || len(again.Removed) != 0 {
		t.Errorf("the sync drifts %+v, writes %v and removes %v; want it in step", again.Drift, draftPaths(again),
			again.Removed)
	}
	reimport, err := terraformImport(t, rw, source, "", wsDir, false, authoredcontent.DeliveryReport)
	if err == nil || !strings.Contains(err.Error(), `the import would write over the Aggregate "aggregate.yaml"`) ||
		!strings.Contains(err.Error(), "no files were written") || len(reimport.Files) != 0 {
		t.Errorf("a second import over the drafts returned %v and drafted %v; want it refused over the Aggregate it "+
			"would overwrite, writing nothing", err, draftPaths(reimport))
	}

	synced, err := terraformImport(t, rw, source, "", wsDir, true, authoredcontent.DeliveryWrite)
	if err != nil || synced.Halted() {
		t.Fatalf("the written sync: %v %+v", err, synced.Diagnostics)
	}
	if len(synced.Removed) != 0 {
		t.Errorf("the sync removed %v", synced.Removed)
	}
	for _, f := range first.Files {
		if f.Path == RecordFileName {
			continue
		}
		body, err := os.ReadFile(filepath.Join(wsDir, filepath.FromSlash(f.Path)))
		if err != nil {
			t.Errorf("the drafted %s is gone after the sync: %v", f.Path, err)
		} else if string(body) != f.Content {
			t.Errorf("the drafted %s changed through the sync", f.Path)
		}
	}
	if !slices.ContainsFunc(first.Files, func(f abi.ScaffoldFile) bool { return f.Path == ssmComponent }) {
		t.Errorf("the import drafted no Component for the parameter: %v", draftPaths(first))
	}
}

// terraformTakenNameTree lays the Component and the Recipe, with the module
// beside it, that the parameter resource drafts, as a catalog author holds
// them with the Component labelled by its category, in a fresh directory and
// returns it.
func terraformTakenNameTree(t *testing.T, drafts Result, label bool) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "catalog")
	laid := 0
	for _, f := range drafts.Files {
		if !strings.HasPrefix(f.Path, "catalog/") || !strings.Contains(f.Path, "aws-ssm-parameter") {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(f.Path, "catalog/")))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		content := f.Content
		if label && f.Path == ssmComponent {
			// A drafted Component carries no category label, which the kit
			// matches a mapping's category against: the catalog author labels it.
			content = strings.Replace(content, "  labels:\n", "  labels:\n    component.aggrega.ai/category: configuration\n", 1)
			if content == f.Content {
				t.Fatalf("the drafted Component holds no labels to add the category to:\n%s", content)
			}
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		laid++
	}
	if laid < 2 {
		t.Fatalf("the import drafted %d files for the parameter, want its Component and its Recipe: %v", laid, draftPaths(drafts))
	}
	return dir
}

// terraformHeldBackEntry is the mapping_overrides setting the warning of a
// held-back parameter prints.
var terraformHeldBackEntry = map[string]any{"terraform": map[string]any{"aws_ssm_parameter": map[string]any{
	"component": "imported/component/aws-ssm-parameter", "category": "configuration",
	"traits": map[string]any{"component.aggrega.ai/hosting": "managed", "component.aggrega.ai/type": "resource"},
	"vendor": "parameter"}}}

// TestTerraformTakenNameHeldBack imports a configuration whose parameter no
// row maps where the catalog already holds the Component that draft would
// take: the resource is held back, warned component-exists, and drafts no
// Component of its own. Handed the mapping_overrides entry the warning prints,
// the import references the Component and the Manifest maps it to the Recipe
// the catalog holds.
func TestTerraformTakenNameHeldBack(t *testing.T) {
	rw, wsDir := terraformWorkspace(t, nil)
	drafted, err := terraformImport(t, rw, terraformSource(t, "forms/tf"), "", filepath.Join(wsDir, "first"), false,
		authoredcontent.DeliveryReport)
	if err != nil || drafted.Halted() {
		t.Fatalf("the first import: %v %+v", err, drafted.Diagnostics)
	}
	tree := terraformTakenNameTree(t, drafted, true)
	unlabelled := terraformTakenNameTree(t, drafted, false)

	lay := func(t *testing.T, settings map[string]any) (*workspaceconfig.ResolvedWorkspace, string) {
		t.Helper()
		rw, ws := terraformWorkspace(t, settings)
		if err := os.CopyFS(filepath.Join(ws, "catalog"), os.DirFS(tree)); err != nil {
			t.Fatal(err)
		}
		return rw, ws
	}

	t.Run("the catalog holds it, unlabelled", func(t *testing.T) {
		rw, ws := terraformWorkspace(t, nil)
		if err := os.CopyFS(filepath.Join(ws, "catalog"), os.DirFS(unlabelled)); err != nil {
			t.Fatal(err)
		}
		res, err := terraformImport(t, rw, terraformSource(t, "forms/tf"), "", filepath.Join(ws, "out"), false,
			authoredcontent.DeliveryReport)
		if err != nil || res.Halted() {
			t.Fatalf("the import: %v %+v", err, res.Diagnostics)
		}
		held := diagnosticsCodedAs(res, "component-exists")
		if len(held) != 1 || held[0].Severity != abi.SeverityWarn ||
			!strings.Contains(held[0].Message, "imported/component/aws-ssm-parameter carries no "+
				"component.aggrega.ai/category label, and the importer kit references the Component a mapping names "+
				"only where that label matches the mapping's category: label it in the catalog; to reference it") {
			t.Fatalf("component-exists diagnostics are %+v", held)
		}
	})

	t.Run("the catalog holds it", func(t *testing.T) {
		rw, ws := lay(t, nil)
		res, err := terraformImport(t, rw, terraformSource(t, "forms/tf"), "", filepath.Join(ws, "out"), false,
			authoredcontent.DeliveryReport)
		if err != nil || res.Halted() {
			t.Fatalf("the import: %v %+v", err, res.Diagnostics)
		}
		held := diagnosticsCodedAs(res, "component-exists")
		if len(held) != 1 || held[0].Severity != abi.SeverityWarn ||
			!strings.HasPrefix(held[0].Message, "aws_ssm_parameter.greeting (aws_ssm_parameter) is held back: the catalog holds the "+
				"Component imported/component/aws-ssm-parameter") ||
			!strings.Contains(held[0].Message, `"mapping_overrides"`) ||
			!strings.Contains(held[0].Message, `"category":"configuration"`) {
			t.Fatalf("component-exists diagnostics are %+v", held)
		}
		for _, path := range draftPaths(res) {
			if strings.Contains(path, "ssm") {
				t.Errorf("the import drafted %s for a name the catalog holds", path)
			}
		}
		if got := fileNamed(t, res, "aggregate.yaml"); strings.Contains(got, "    greeting:") {
			t.Errorf("the Aggregate holds the held-back resource:\n%s", got)
		}
	})

	t.Run("the catalog holds it, and the setting maps the type", func(t *testing.T) {
		rw, ws := lay(t, map[string]any{"mapping_overrides": terraformHeldBackEntry})
		res, err := terraformImport(t, rw, terraformSource(t, "forms/tf"), "", filepath.Join(ws, "out"), false,
			authoredcontent.DeliveryReport)
		if err != nil || res.Halted() {
			t.Fatalf("the import: %v %+v", err, res.Diagnostics)
		}
		if held := diagnosticsCodedAs(res, "component-exists"); len(held) != 0 {
			t.Errorf("the import held back with the setting given: %+v", held)
		}
		for _, path := range draftPaths(res) {
			if strings.Contains(path, "ssm") {
				t.Errorf("the import drafted %s though it references the Component the catalog holds", path)
			}
		}
		if got := fileNamed(t, res, "aggregate.yaml"); !strings.Contains(got,
			"    greeting:\n      type: imported/component/aws-ssm-parameter\n") {
			t.Errorf("the Aggregate does not reference the Component the catalog holds:\n%s", got)
		}
		if got := fileNamed(t, res, ManifestFileName); !strings.Contains(got,
			"imported/component/aws-ssm-parameter: terraform/aws-ssm-parameter\n") {
			t.Errorf("the Manifest does not map the Component to the Recipe the catalog holds:\n%s", got)
		}
	})
}

// TestTerraformConditionOnAnOptionalVariableCarriesNoToggle imports a
// configuration whose resource is created under a condition reading a boolean
// variable whose default is null and which no variable file supplies: Terraform
// needs a value there, and the Aggregate has none to give, so the instance is
// drafted with no active toggle and condition-not-carried names the variable.
func TestTerraformConditionOnAnOptionalVariableCarriesNoToggle(t *testing.T) {
	rw, ws := terraformWorkspace(t, nil)
	res, err := terraformImport(t, rw, terraformSource(t, "conditions"), "", filepath.Join(ws, "out"), false,
		authoredcontent.DeliveryReport)
	if err != nil || res.Halted() {
		t.Fatalf("the import: %v %+v", err, res.Diagnostics)
	}
	warned := diagnosticsCodedAs(res, "condition-not-carried")
	if len(warned) != 1 || warned[0].Severity != abi.SeverityWarn ||
		!strings.Contains(warned[0].Message, "reading the parameter audit_enabled, which is optional and which no file supplies") {
		t.Fatalf("condition-not-carried diagnostics are %+v", warned)
	}
	aggregate := fileNamed(t, res, "aggregate.yaml")
	if strings.Contains(aggregate, "active:") || strings.Contains(aggregate, "parameters.audit_enabled") ||
		!strings.Contains(aggregate, "    audit-0:\n      type: core/messaging/sqs\n") {
		t.Errorf("the Aggregate is\n%s\nwant the instance drafted with no active toggle", aggregate)
	}
}
