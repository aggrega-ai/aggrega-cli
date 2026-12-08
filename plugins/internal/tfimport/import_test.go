// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"text/template"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
)

// goldenView is the catalog view the imports of these tests read: each
// Component a row of the terraform table names, labelled as its row labels
// it, so a resource a row maps references the Component the row names.
func goldenView(t *testing.T) *aggrega.CatalogProjection {
	t.Helper()
	rows, err := Table().Rows()
	if err != nil {
		t.Fatal(err)
	}
	var out []aggrega.CatalogComponent
	for _, r := range rows {
		if r.Component == "" || slices.ContainsFunc(out, func(c aggrega.CatalogComponent) bool {
			return c.Name == r.Component
		}) {
			continue
		}
		labels := map[string]string{"component.aggrega.ai/category": r.Category}
		for k, v := range r.Traits {
			labels[k] = v
		}
		out = append(out, aggrega.CatalogComponent{Name: r.Component, Version: "1.0.0", Labels: labels})
	}
	slices.SortFunc(out, func(a, b aggrega.CatalogComponent) int { return strings.Compare(a.Name, b.Name) })
	return &aggrega.CatalogProjection{Components: out}
}

// importOf imports sources for the terraform target against goldenView, with
// the settings given, through the host's parsers.
func importOf(t *testing.T, settings json.RawMessage, sources ...aggrega.ImportSource) aggrega.ImportOutput {
	t.Helper()
	return Import(aggrega.ImportInput{Format: formatName, Target: target, Catalog: goldenView(t), Sources: sources,
		Settings: settings}, hostParse)
}

// sourcesOf returns the files named and written by pairs, a name followed by
// its text, as the sources of a directory import.
func sourcesOf(pairs ...string) []aggrega.ImportSource {
	var out []aggrega.ImportSource
	for _, f := range filesOf(pairs...) {
		out = append(out, aggrega.ImportSource{Name: f.Name, Bytes: f.Bytes})
	}
	return out
}

// goldenSources returns the sources of testdata/golden/<name>/source, each
// named by its path there.
func goldenSources(t *testing.T, name string) []aggrega.ImportSource {
	t.Helper()
	var out []aggrega.ImportSource
	for _, f := range fixture(t, filepath.Join("golden", name, "source")) {
		out = append(out, aggrega.ImportSource{Name: f.Name, Bytes: f.Bytes})
	}
	return out
}

// goldenFiles returns what the golden of out holds: each file the import
// writes by its path, its diagnostics in diagnostics.txt and its decisions in
// decisions.txt, each decision with its swap hint where it has one.
func goldenFiles(out aggrega.ImportOutput) map[string]string {
	files := map[string]string{}
	for _, f := range out.Files {
		files[f.Path] = f.Content
	}
	var diags strings.Builder
	for _, d := range out.Diagnostics {
		fmt.Fprintf(&diags, "%s %s [%s]: %s\n", d.Severity, d.Code, d.SourceRef, d.Message)
	}
	files["diagnostics.txt"] = diags.String()
	var decisions strings.Builder
	for _, d := range out.Decisions {
		chosen := "nothing"
		if d.Chosen != nil {
			chosen = d.Chosen.Target + " (" + d.Chosen.Mode + ")"
		}
		fmt.Fprintf(&decisions, "%s (%s) -> %s: %s\n", d.SourceNode.ID, d.SourceNode.Type, chosen, d.Rationale)
		if d.SwapHint != "" {
			fmt.Fprintf(&decisions, "  swap: %s\n", d.SwapHint)
		}
	}
	files["decisions.txt"] = decisions.String()
	return files
}

// importGolden imports the sources of testdata/golden/<name>/source for the
// terraform target against goldenView, twice, failing unless both runs give
// one output, and compares each file the import writes, its diagnostics and
// its decisions with those under testdata/golden/<name>/want, no file missing
// and none left over. Run the tests with UPDATE_GOLDEN=1 to write them there
// instead.
func importGolden(t *testing.T, name string) aggrega.ImportOutput {
	t.Helper()
	sources := goldenSources(t, name)
	out := importOf(t, nil, sources...)
	if again := importOf(t, nil, sources...); fmt.Sprint(goldenFiles(again)) != fmt.Sprint(goldenFiles(out)) {
		t.Fatalf("two imports of %s differ", name)
	}
	for _, d := range out.Diagnostics {
		if d.Severity == aggrega.SeverityHalt {
			t.Fatalf("the import of %s halts: %+v", name, out.Diagnostics)
		}
	}
	compareGolden(t, name, goldenFiles(out))
	return out
}

// compareGolden compares got with the files under testdata/golden/<name>/want,
// or writes them there under UPDATE_GOLDEN=1.
func compareGolden(t *testing.T, name string, got map[string]string) {
	t.Helper()
	dir := filepath.Join("testdata", "golden", name, "want")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		for path, content := range got {
			file := filepath.Join(dir, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	held := map[string]bool{}
	err := filepath.WalkDir(dir, func(file string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		path := filepath.ToSlash(rel)
		held[path] = true
		want, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		content, written := got[path]
		switch {
		case !written:
			t.Errorf("%s holds %s, which the import does not write (run with UPDATE_GOLDEN=1 to rewrite it)", dir,
				path)
		case content != string(want):
			t.Errorf("%s differs from its golden in %s (run with UPDATE_GOLDEN=1 to rewrite it):\n%s", path, dir,
				content)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read the golden %s: %v (run with UPDATE_GOLDEN=1 to write it)", dir, err)
	}
	for path := range got {
		if !held[path] {
			t.Errorf("the import writes %s, which %s does not hold (run with UPDATE_GOLDEN=1 to write it)", path, dir)
		}
	}
}

// fileText returns the content of the file of path out writes, failing where
// it writes none.
func fileText(t *testing.T, out aggrega.ImportOutput, path string) string {
	t.Helper()
	for _, f := range out.Files {
		if f.Path == path {
			return f.Content
		}
	}
	t.Fatalf("the import writes no %s; it reports %+v", path, out.Diagnostics)
	return ""
}

// holds fails unless text holds each of parts.
func holds(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%s does not hold %q:\n%s", what, part, text)
		}
	}
}

// lacks fails where text holds any of parts.
func lacks(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(text, part) {
			t.Errorf("%s holds %q:\n%s", what, part, text)
		}
	}
}

// coded returns the diagnostics of out of code.
func coded(out aggrega.ImportOutput, code cloudimport.Code) []aggrega.Diagnostic {
	var found []aggrega.Diagnostic
	for _, d := range out.Diagnostics {
		if d.Code == string(code) {
			found = append(found, d)
		}
	}
	return found
}

// decisionOn returns the decision on the node id, failing where out holds
// none.
func decisionOn(t *testing.T, out aggrega.ImportOutput, id string) aggrega.ImportDecision {
	t.Helper()
	for _, d := range out.Decisions {
		if d.SourceNode.ID == id {
			return d
		}
	}
	t.Fatalf("the import decides nothing on %s; it reports %+v", id, out.Diagnostics)
	return aggrega.ImportDecision{}
}

// TestTerraformImportGoldenAws imports an AWS configuration: the rds module
// and a lambda module, each mapped by its registry address, the function
// reading the database's address into its environment on a connection and
// requiring a runtime the configuration does not give, which is left for the
// author, and an image its Release entry leaves for the answers file; a raw
// RDS instance mapped by its engine, its master password the Recipe has the
// service generate; an Amazon ECS service whose task definition is read in
// place of its reference, its container_definitions reading the instance's
// address; a VPC and the cluster left to the operator, and a data source the
// service's subnets read, the comment above the key left for the answers
// file naming its address and the arguments it is looked up by; the variable
// files read and a variable's validation named in the opening comment.
func TestTerraformImportGoldenAws(t *testing.T) {
	out := importGolden(t, "aws")
	aggregate, release := fileText(t, out, "aggregate.yaml"), fileText(t, out, "release.yaml")
	if n := len(coded(out, cloudimport.CodeParameterFilesNotRead)); n != 1 {
		t.Errorf("the variable files not read are reported %d times: %+v", n, out.Diagnostics)
	}
	holds(t, "the Aggregate", aggregate, "# Sources read: main.tf, terraform.tfvars, .terraform.lock.hcl.",
		"dev.tfvars, prod.tfvars",
		"validates its value in a validation block", "type: core/datastore/postgres", "type: core/compute/function",
		"type: core/compute/server", "# Left for the author, since the source does not give it: values.runtime")
	holds(t, "the Release", release, "the pointer to the resource data.aws_subnets.private (aws_subnets), which the "+
		"configuration looks up as a data source by filter.name = tag:Tier and filter.values = [private]",
		"the pointer to the resource aws_ecs_cluster.main (aws_ecs_cluster), which the draft leaves",
		"# Left for the Release, since the source cannot supply it: infra.image")
	lacks(t, "the Release", release, "arn:aws:ecs", "aws_ecs_cluster.main.arn")
}

// TestTerraformImportGoldenAzure imports an Azure configuration: a flexible
// server folding the database it hosts, its password a sensitive variable,
// which the Recipe refuses at the slot, admitting only core/random-password,
// which the instance declares in its place, the variable named among those
// the draft carries nowhere; a container app reading the
// server's FQDN into its environment on a connection; an Azure Verified
// Module the table maps, the telemetry its call turns on not carried; the
// resource group and the container app environment left to the operator.
func TestTerraformImportGoldenAzure(t *testing.T) {
	out := importGolden(t, "azure")
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"), "database: \"orders\"",
		"type: core/messaging/azure-service-bus", "- in: \"DB_HOST\"\n                  from: host",
		"      features:\n        password:\n          type: core/random-password\n")
	lacks(t, "the Release", fileText(t, out, "release.yaml"), "enable_telemetry", "core/secret-value")
	telemetry := coded(out, cloudimport.CodeValueNotCarried)
	if len(telemetry) != 1 || !strings.Contains(telemetry[0].Message, "sets enable_telemetry, the telemetry input of "+
		"the Azure Verified Module Azure/avm-res-servicebus-namespace/azurerm, which is not carried") {
		t.Errorf("value-not-carried %+v, want one naming the module's telemetry", telemetry)
	}
	holds(t, "the decision on the server", decisionOn(t, out, "azurerm_postgresql_flexible_server.db").Rationale,
		"admits only core/random-password at the slot password, so the instance takes core/random-password there")
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"), "# Parameters the draft carries nowhere: db_password.")
}

// TestTerraformImportGoldenGoogle imports a Google Cloud configuration: a
// Cloud Run service reading the private address of the Cloud SQL module of
// the GoogleCloudPlatform namespace, read as the module the table maps, the
// provider's project and region carried into each instance; and a raw Cloud
// SQL instance folding its database and its user, whose password is not
// carried, as the decision on the user says.
func TestTerraformImportGoldenGoogle(t *testing.T) {
	out := importGolden(t, "google")
	holds(t, "the Release", fileText(t, out, "release.yaml"), "project_id: \"acme-orders\"",
		"region: \"europe-west1\"")
	holds(t, "the decision on the user", decisionOn(t, out, "google_sql_user.ledger").Rationale,
		"its password, written at password, is not carried")
	if n := len(coded(out, cloudimport.CodeProviderConfigurationNotCarried)); n != 0 {
		t.Errorf("the provider's settings, each carried, are reported not carried %d times", n)
	}
}

// TestTerraformImportGoldenFromSource imports resources no row maps, each
// drafted from the source: an AppSync API reading a neighbour's attribute at
// a top-level property and the user pool's identifier inside one block of a
// type, at an object path, and inside the second of two blocks of another, at
// an indexed path, each delivered on the inject property mechanism into a
// module variable set at its path, the module requiring the provider at the
// version the lock file records; and an IP set whose list of literal
// addresses is one input. Each Recipe publishes its identifier, and an
// attribute a neighbour reads.
func TestTerraformImportGoldenFromSource(t *testing.T) {
	out := importGolden(t, "fromsource")
	module := fileText(t, out, "catalog/recipe/terraform/aws-appsync-graphql-api/0.1.0/module/main.tf.json")
	holds(t, "the AppSync module", module, `"user_pool_id": "${var.user_pool_config_user_pool_id}"`,
		`"user_pool_id": "${var.additional_authentication_provider_1_user_pool_config_user_pool_id}"`,
		`"source": "hashicorp/aws"`, `"version": "~> 5.40"`)
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"), "property:\n                - in: \"schema\"")
	holds(t, "the Release", fileText(t, out, "release.yaml"), `addresses: ["203.0.113.0/24", "198.51.100.0/24"]`)
}

// TestTerraformImportGoldenWrapped imports published modules no row maps,
// each drafted as a Recipe sourcing it whole: a public registry module called
// by a version range from the git repository the registry publishes it from,
// at the tag of the version the record of the installed modules gives; a
// private registry module, its url left for the author and the address named;
// and an Azure Verified Module, its Recipe binding its telemetry off, the
// call's own value of it not carried, reported once. A function reads an
// output of each of the first two.
func TestTerraformImportGoldenWrapped(t *testing.T) {
	out := importGolden(t, "wrapped")
	holds(t, "the registry module's Recipe", fileText(t, out,
		"catalog/recipe/terraform/apigateway-v2/0.1.0/recipe.yaml"), "    ref: \"\"\n", "registry version is 5.2.0", "carries for it as the ref: 5.2.0 or v5.2.0")
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"),
		"# Sources read: main.tf, .terraform/modules/modules.json.")
	holds(t, "the private module's Recipe", fileText(t, out,
		"catalog/recipe/terraform/sqs-queue/0.1.0/recipe.yaml"), "    url: \"\"\n    # The module's registry version is 1.4.0.", "    ref: \"\"\n",
		"The module is called at app.terraform.io/acme/sqs-queue/aws in the source")
	holds(t, "the Azure Verified Module's Recipe", fileText(t, out,
		"catalog/recipe/terraform/avm-res-keyvault-vault/0.1.0/recipe.yaml"), "    enable_telemetry: false\n",
		"url: https://github.com/Azure/terraform-azurerm-avm-res-keyvault-vault.git\n    # The module's registry version is 0.9.1.")
	if n := len(coded(out, cloudimport.CodeLinkedSourceNotRead)); n != 1 {
		t.Errorf("%d modules are reported not read: %+v", n, out.Diagnostics)
	}
	if n := len(coded(out, cloudimport.CodeValueNotCarried)); n != 1 {
		t.Errorf("%d values are reported not carried: %+v", n, out.Diagnostics)
	}
}

// TestTerraformImportGoldenRepetition imports resources repeated by a count,
// by a for_each over a set, and by a count of one instance or none under a
// boolean variable, written active under that parameter, and a local module
// call repeated by a for_each, flattened once for each key: each instance's
// comment names its Terraform address.
func TestTerraformImportGoldenRepetition(t *testing.T) {
	out := importGolden(t, "repetition")
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"),
		`# Terraform addresses it as "aws_sqs_queue.jobs[1]".`,
		`# Terraform addresses it as "aws_sqs_queue.events[\"payments\"]".`,
		`# Terraform addresses it as "module.tenant[\"globex\"].aws_sqs_queue.this".`,
		`active: "{{ .parameters.with_archive }}"`)
}

// TestTerraformImportGoldenRandomPassword imports a random password a
// flexible server reads at its administrator password, attached as
// core/random-password with its length and symbols read from it.
func TestTerraformImportGoldenRandomPassword(t *testing.T) {
	out := importGolden(t, "randompassword")
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"), "type: core/random-password",
		"length: 24", "symbols: false")
}

// TestTerraformImportGoldenAliasedProvider imports resources selecting
// provider configurations: a Cloud Run service through an alias whose project
// and region are carried into it, warned of nothing; another through an
// alias whose region is carried and whose credentials are not, the warning
// on it and the one on the provider block naming the credentials alike; a
// resource drafted from the source through google-beta, its module requiring
// that provider at the version the lock file records; and a queue through an
// AWS alias, whose region no Recipe takes.
func TestTerraformImportGoldenAliasedProvider(t *testing.T) {
	out := importGolden(t, "aliasedprovider")
	module := fileText(t, out, "catalog/recipe/terraform/google-bigtable-instance/0.1.0/module/main.tf.json")
	holds(t, "the Bigtable module", module, `"source": "hashicorp/google-beta"`, `"version": "~> 6.12"`,
		`"provider": "google-beta"`)
	for _, d := range coded(out, cloudimport.CodeProviderConfigurationNotCarried) {
		if strings.Contains(d.Message, "google_cloud_run_v2_service.api ") || strings.Contains(d.Message, "google.us ") {
			t.Errorf("the service whose alias's settings are each carried is warned: %s", d.Message)
		}
	}
}

// TestTerraformImportGoldenMixedClouds imports a PostgreSQL instance on AWS
// and one on Google Cloud, each referencing the one PostgreSQL Component, the
// Manifest mapping each by its instance name to its own Recipe.
func TestTerraformImportGoldenMixedClouds(t *testing.T) {
	out := importGolden(t, "mixedclouds")
	holds(t, "the Manifest", fileText(t, out, "manifest.yaml"), "orders: terraform/postgres-rds",
		"sql-database-instance-ledger: terraform/postgres-cloud-sql")
}

// oneTopologyTf and oneTopologyJSON write one configuration in the native
// syntax and in JSON, each block's body opening on the line its header opens
// on in the other, so the file and the line every block is named at agree.
const (
	oneTopologyTf = `variable "name" {
  type    = string
  default = "orders"
}

resource "aws_sqs_queue" "jobs" {
  name = "${var.name}-jobs"
  tags = {
    team = "orders"
  }
}

resource "aws_appsync_graphql_api" "api" {
  name                = "orders"
  authentication_type = "AMAZON_COGNITO_USER_POOLS"
  user_pool_config {
    user_pool_id   = aws_sqs_queue.jobs.arn
    default_action = "ALLOW"
  }
}

module "report" {
  source        = "terraform-aws-modules/lambda/aws"
  version       = "7.2.0"
  function_name = "orders-report"
  environment_variables = {
    QUEUE_URL = aws_sqs_queue.jobs.url
  }
}

output "queue" {
  value = aws_sqs_queue.jobs.url
}
`
	oneTopologyJSON = `{"variable": {"name": {
  "type": "string",
  "default": "orders"
}},

"resource": {"aws_sqs_queue": {"jobs": {
  "name": "${var.name}-jobs",
  "tags": {
    "team": "orders"
  }
}},

"aws_appsync_graphql_api": {"api": {
  "name": "orders",
  "authentication_type": "AMAZON_COGNITO_USER_POOLS",
  "user_pool_config": {
    "user_pool_id": "${aws_sqs_queue.jobs.arn}",
    "default_action": "ALLOW"
  }
}}},

"module": {"report": {
  "source": "terraform-aws-modules/lambda/aws",
  "version": "7.2.0",
  "function_name": "orders-report",
  "environment_variables": {
    "QUEUE_URL": "${aws_sqs_queue.jobs.url}"
  }
}},

"output": {"queue": {
  "value": "${aws_sqs_queue.jobs.url}"
}}}
`
)

// TestTfAndTfJsonDraftOneByteSequence imports one configuration written in
// the native syntax as main.tf and in JSON as main.tf.json, and requires the
// two imports to write one byte sequence, each file's name aside: the
// syntax a file is written in changes nothing it drafts.
func TestTfAndTfJsonDraftOneByteSequence(t *testing.T) {
	native := goldenFiles(importOf(t, nil, sourcesOf("main.tf", oneTopologyTf)...))
	json := goldenFiles(importOf(t, nil, sourcesOf("main.tf.json", oneTopologyJSON)...))
	if !strings.Contains(native["aggregate.yaml"], "type: imported/component/aws-appsync-graphql-api") {
		t.Fatalf("the native import drafts no AppSync API:\n%s", native["aggregate.yaml"])
	}
	if len(json) != len(native) {
		t.Errorf("the JSON import writes %d files, the native one %d", len(json), len(native))
	}
	named := func(text string) string { return strings.ReplaceAll(text, "main.tf.json", "main.tf") }
	for path, content := range native {
		if got := named(json[path]); got != named(content) {
			t.Errorf("the JSON import writes %s otherwise:\n%s\nwant\n%s", path, got, named(content))
		}
	}
}

// goldenNames are the goldens of this package, each a directory of
// testdata/golden.
var goldenNames = []string{"aws", "azure", "google", "fromsource", "wrapped", "repetition", "randompassword",
	"aliasedprovider", "mixedclouds"}

// TestImportIsDeterministic imports each golden's sources three times, and
// once handed in the reverse order, and requires every import to write one
// byte sequence.
func TestImportIsDeterministic(t *testing.T) {
	for _, name := range goldenNames {
		sources := goldenSources(t, name)
		want := fmt.Sprint(goldenFiles(importOf(t, nil, sources...)))
		for i := range 2 {
			if got := fmt.Sprint(goldenFiles(importOf(t, nil, sources...))); got != want {
				t.Errorf("%s: import %d differs from the first", name, i+2)
			}
		}
		reversed := slices.Clone(sources)
		slices.Reverse(reversed)
		if got := fmt.Sprint(goldenFiles(importOf(t, nil, reversed...))); got != want {
			t.Errorf("%s: the sources handed in the reverse order import otherwise", name)
		}
	}
}

// importSafely imports sources as importOf does, failing t, naming what,
// where the import panics.
func importSafely(t *testing.T, what string, sources []aggrega.ImportSource) (out aggrega.ImportOutput) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%s: the import panics: %v", what, r)
		}
	}()
	return importOf(t, nil, sources...)
}

// withFile returns sources with the source of name written as text, added
// where sources hold none.
func withFile(sources []aggrega.ImportSource, name, text string) []aggrega.ImportSource {
	out := slices.Clone(sources)
	for i := range out {
		if out[i].Name == name {
			out[i].Bytes = []byte(text)
			return out
		}
	}
	return append(out, aggrega.ImportSource{Name: name, Bytes: []byte(text)})
}

// TestImportNeverPanicsOnMalformedInput imports the AWS golden with each of
// its files truncated at every length, and requires each import to return,
// any halt it reports the importer kit's parse-failed naming the truncated
// file; then imports it with one file of each kind the import reads holding
// a value of the wrong type, each reporting what that fault is.
func TestImportNeverPanicsOnMalformedInput(t *testing.T) {
	base := goldenSources(t, "aws")
	for _, src := range base {
		for n := 0; n < len(src.Bytes); n++ {
			what := fmt.Sprintf("%s truncated to %d bytes", src.Name, n)
			out := importSafely(t, what, withFile(base, src.Name, string(src.Bytes[:n])))
			for _, d := range out.Diagnostics {
				if d.Severity == aggrega.SeverityHalt && (d.Code != kitParseFailed.Code || d.SourceRef != src.Name) {
					t.Fatalf("%s: halts %+v, want parse-failed naming %s", what, d, src.Name)
				}
			}
		}
	}

	queue := "resource \"aws_sqs_queue\" \"jobs\" {\n  name = \"jobs\"\n}\n"
	for _, c := range []struct {
		name, file, text string
		code             string
		severity         string
		ref              string
	}{
		{"a record of the installed modules of no list", ".terraform/modules/modules.json", `{"Modules": 3}`,
			kitParseFailed.Code, aggrega.SeverityHalt, ".terraform/modules/modules.json"},
		{"a record of the installed modules keyed by a number", ".terraform/modules/modules.json",
			`{"Modules": [{"Key": 3}]}`, kitParseFailed.Code, aggrega.SeverityHalt, ".terraform/modules/modules.json"},
		{"a variable file holding a list", "terraform.tfvars.json", `[1, 2]`,
			string(cloudimport.CodeValueNotCarried), aggrega.SeverityWarn, "terraform.tfvars.json"},
		{"a count of text", "extra.tf", "resource \"aws_sqs_queue\" \"more\" {\n  count = \"three\"\n}\n",
			string(cloudimport.CodeRepetitionNotExpanded), aggrega.SeverityWarn, "extra.tf:1"},
		{"a for_each of a number", "extra.tf", "resource \"aws_sqs_queue\" \"more\" {\n  for_each = 3\n}\n",
			string(cloudimport.CodeRepetitionNotExpanded), aggrega.SeverityWarn, "extra.tf:1"},
		{"a module source of a number", "extra.tf", "module \"more\" {\n  source = 3\n}\n",
			string(cloudimport.CodeLinkedSourceNotRead), aggrega.SeverityWarn, "extra.tf"},
	} {
		out := importSafely(t, c.name, withFile(base, c.file, c.text))
		found := slices.ContainsFunc(out.Diagnostics, func(d aggrega.Diagnostic) bool {
			return d.Code == c.code && d.Severity == c.severity && d.SourceRef == c.ref
		})
		if !found {
			t.Errorf("%s: diagnostics %+v hold no %s %s on %s", c.name, out.Diagnostics, c.severity, c.code, c.ref)
		}
	}

	for _, c := range []struct{ name, file, text string }{
		{"a provider argument of a number", "main.tf", "resource \"aws_sqs_queue\" \"jobs\" {\n  provider = 5\n}\n"},
		{"a lock file naming a provider by an argument", ".terraform.lock.hcl", "provider = 3\n"},
		{"a string variable defaulting to a list", "main.tf", "variable \"name\" {\n  type    = string\n" +
			"  default = [1]\n}\n\n" + queue},
	} {
		out := importSafely(t, c.name, withFile(sourcesOf("main.tf", queue), c.file, c.text))
		for _, d := range out.Diagnostics {
			if d.Severity == aggrega.SeverityHalt || d.Code == string(cloudimport.CodeProviderConfigurationNotCarried) {
				t.Errorf("%s: reports %+v", c.name, d)
			}
		}
		if !strings.Contains(fileText(t, out, "aggregate.yaml"), "type: core/messaging/sqs") {
			t.Errorf("%s: the queue is not drafted", c.name)
		}
	}
}

// TestLiteralWithEscapedInterpolationReadsBack imports literal text written
// with $${, %%{ and a Go template's {{ }}, at a mapped instance's and at a
// resource drafted from the source: the Aggregate writes it so it reads back
// as the text once evaluated as a template, the Release writes it as the
// text, the importer escaping neither ${ nor %{, and the Recipe drafted from
// the source escapes the ${ of a value it receives itself, so Terraform reads
// the text back.
func TestLiteralWithEscapedInterpolationReadsBack(t *testing.T) {
	const text = "a-${b} p-%{x} {{ y }}"
	out := importOf(t, nil, sourcesOf("main.tf", `resource "aws_db_instance" "orders" {
  engine            = "postgres"
  username          = "a-$${b} p-%%{x} {{ y }}"
  allocated_storage = 20
}

resource "aws_appsync_graphql_api" "api" {
  name                = "a-$${b} p-%%{x} {{ y }}"
  authentication_type = "a-$${b} p-%%{x} {{ y }}"
}
`)...)
	aggregate, release := fileText(t, out, "aggregate.yaml"), fileText(t, out, "release.yaml")
	for _, key := range []string{"user", "name"} {
		line := regexp.MustCompile(`(?m)^        ` + key + `: (".*")$`).FindStringSubmatch(aggregate)
		if line == nil {
			t.Fatalf("the Aggregate writes no values.%s:\n%s", key, aggregate)
		}
		written, err := strconv.Unquote(line[1])
		if err != nil {
			t.Fatalf("values.%s is written %s: %v", key, line[1], err)
		}
		var read strings.Builder
		if err := template.Must(template.New(key).Parse(written)).Execute(&read, nil); err != nil {
			t.Fatalf("values.%s, written %s, does not evaluate: %v", key, written, err)
		}
		if read.String() != text {
			t.Errorf("values.%s reads back as %q, want %q", key, read.String(), text)
		}
	}
	holds(t, "the Release", release, `authentication_type: "a-${b} p-%{x} {{ y }}"`)
	lacks(t, "the Release", release, "$${", "%%{")
	holds(t, "the drafted Recipe", fileText(t, out, "catalog/recipe/terraform/aws-appsync-graphql-api/0.1.0/recipe.yaml"),
		`authentication_type: {{ toJson (index .infra "overrides" "authentication_type") | replace "${" "$${" }}`)
}

// TestKeysForSharedNameLabels keys the instances of resources whose names
// Terraform style repeats by the key the import hands the core: two
// resources named main, each by its type and its name; a resource named this
// in two flattened local modules, each by its call's name and its own; and an
// instance a repetition deploys that a declared resource's ID displaces, by
// its ID.
func TestKeysForSharedNameLabels(t *testing.T) {
	out := importOf(t, nil, sourcesOf(
		"main.tf", `resource "aws_db_instance" "main" {
  engine = "postgres"
}

resource "aws_ecs_service" "main" {
  name = "orders"
}

module "billing" {
  source = "./modules/queue"
}

module "shipping" {
  source = "./modules/queue"
}

resource "aws_sqs_queue" "q" {
  for_each = toset(["a"])
}

resource "aws_sqs_queue" "q-a" {}
`,
		"modules/queue/main.tf", `resource "aws_sqs_queue" "this" {}
`)...)
	aggregate := fileText(t, out, "aggregate.yaml")
	for _, key := range []string{"db-instance-main", "ecs-service-main", "billing-this", "shipping-this",
		"sqs-queue-q-a", "aws-sqs-queue-q-a-2"} {
		if !strings.Contains(aggregate, "\n    "+key+":\n") {
			t.Errorf("the Aggregate keys no instance %s:\n%s", key, aggregate)
		}
	}
	holds(t, "the Aggregate", aggregate, "# The resource aws_sqs_queue.q-a-2.\n"+
		`    # Terraform addresses it as "aws_sqs_queue.q[\"a\"]".`+"\n    aws-sqs-queue-q-a-2:\n")
	if n := len(coded(out, cloudimport.CodeReferenceNotWired)); n != 1 {
		t.Errorf("the displaced instance is warned %d times: %+v", n, out.Diagnostics)
	}
}

// TestAliasedResourceCarriedSettingsWarnNothingContradictory reads resources
// selecting aliased provider configurations: one whose alias's every setting
// is carried into it is warned of nothing; one whose alias's region is
// carried and whose credentials are not is warned once, naming both, and the
// provider block's own warning names the credentials alike; every node names
// the provider it belongs to.
func TestAliasedResourceCarriedSettingsWarnNothingContradictory(t *testing.T) {
	g, diags := graphOf(t, filesOf("main.tf", `provider "google" {
  alias   = "us"
  project = "acme-orders"
  region  = "us-central1"
}

provider "google" {
  alias       = "eu"
  region      = "europe-west1"
  credentials = "deploy.json"
}

resource "google_cloud_run_v2_service" "api" {
  provider = google.us
  name     = "api"
}

resource "google_cloud_run_v2_service" "web" {
  provider = google.eu
  name     = "web"
}
`), ".")
	notCarried(t, diags,
		[]string{"resource google_cloud_run_v2_service.web at main.tf:18", "google.eu", "carries region",
			"default configuration for credentials", "configure credentials"},
		[]string{"provider block google.eu at main.tf:7", "sets credentials"})
	want := map[string]cloudimport.Value{"project_id": cloudimport.Text("acme-orders"),
		"region": cloudimport.Text("us-central1")}
	api := nodeOf(t, g, "google_cloud_run_v2_service.api")
	if got := overridesOf(t, g, api, "project_id", "region"); !reflect.DeepEqual(got, want) {
		t.Errorf("the service of google.us places %#v, want %#v", got, want)
	}
	google := schemadraft.ProviderAddress{Namespace: "hashicorp", Type: "google"}
	for _, n := range g.Nodes {
		if n.Provider == nil || *n.Provider != google {
			t.Errorf("%s belongs to the provider %+v, want %+v", n.ID, n.Provider, google)
		}
	}
}

// TestModuleLocatesEachSourceKind locates a published module from each form
// of address a call writes, as the Recipe sourcing it whole takes it.
func TestModuleLocatesEachSourceKind(t *testing.T) {
	for _, c := range []struct {
		ref  cloudimport.ModuleRef
		want cloudimport.ModuleSource
	}{
		{cloudimport.ModuleRef{Path: "terraform-aws-modules/apigateway-v2/aws", Version: "5.2.0"},
			cloudimport.ModuleSource{Kind: "git-repository",
				URL:             "https://github.com/terraform-aws-modules/terraform-aws-apigateway-v2.git",
				RegistryVersion: "5.2.0", Name: "apigateway-v2", TypeName: "aws_apigateway_v2"}},
		{cloudimport.ModuleRef{Path: "registry.opentofu.org/GoogleCloudPlatform/sql-db/google//modules/safer_mysql"},
			cloudimport.ModuleSource{Kind: "git-repository",
				URL:    "https://github.com/terraform-google-modules/terraform-google-sql-db.git",
				Subdir: "modules/safer_mysql", Name: "sql-db", TypeName: "google_sql_db"}},
		{cloudimport.ModuleRef{Path: "Azure/avm-res-keyvault-vault/azurerm", Version: "0.9.1"},
			cloudimport.ModuleSource{Kind: "git-repository",
				URL:             "https://github.com/Azure/terraform-azurerm-avm-res-keyvault-vault.git",
				RegistryVersion: "0.9.1", Name: "avm-res-keyvault-vault", TypeName: "azurerm_avm_res_keyvault_vault",
				Fixed: []importer.Entry{{Key: "enable_telemetry", Value: "false"}}}},
		{cloudimport.ModuleRef{Path: "git::https://example.com/acme/terraform-aws-queue.git//modules/fifo?ref=v1.2.0"},
			cloudimport.ModuleSource{Kind: "git-repository", URL: "https://example.com/acme/terraform-aws-queue.git",
				Subdir: "modules/fifo", Version: "v1.2.0"}},
		{cloudimport.ModuleRef{Path: "github.com/acme/terraform-aws-queue?ref=v1.3.0"},
			cloudimport.ModuleSource{Kind: "git-repository", URL: "https://github.com/acme/terraform-aws-queue.git",
				Version: "v1.3.0", Name: "queue", TypeName: "aws_queue"}},
		{cloudimport.ModuleRef{Path: "oci://registry.example.com/modules/queue?tag=1.2.0"},
			cloudimport.ModuleSource{Kind: "terraform-module-oci", URL: "oci://registry.example.com/modules/queue",
				Version: "1.2.0"}},
		{cloudimport.ModuleRef{Path: "app.terraform.io/acme/sqs-queue/aws", Version: "1.4.0"},
			cloudimport.ModuleSource{Kind: "git-repository", AddressOnly: "app.terraform.io/acme/sqs-queue/aws",
				RegistryVersion: "1.4.0", Name: "sqs-queue", TypeName: "aws_sqs_queue"}},
		{cloudimport.ModuleRef{Path: "s3::https://s3.amazonaws.com/acme-modules/queue.zip"},
			cloudimport.ModuleSource{Kind: "git-repository",
				AddressOnly: "s3::https://s3.amazonaws.com/acme-modules/queue.zip"}},
		{cloudimport.ModuleRef{Path: "https://example.com/modules/queue.zip"},
			cloudimport.ModuleSource{Kind: "git-repository", AddressOnly: "https://example.com/modules/queue.zip"}},
		{cloudimport.ModuleRef{Path: "gcs::https://www.googleapis.com/storage/v1/acme-modules/queue.zip"},
			cloudimport.ModuleSource{Kind: "git-repository",
				AddressOnly: "gcs::https://www.googleapis.com/storage/v1/acme-modules/queue.zip"}},
		{cloudimport.ModuleRef{Path: "hg::https://example.com/acme/queue?ref=1.2.0"},
			cloudimport.ModuleSource{Kind: "git-repository", AddressOnly: "hg::https://example.com/acme/queue?ref=1.2.0"}},
	} {
		if got := module(c.ref); !reflect.DeepEqual(got, c.want) {
			t.Errorf("module(%+v) = %+v, want %+v", c.ref, got, c.want)
		}
	}
}

// TestReadLeavesADirectoryNoCallReachesUnread imports an envs layout from
// the production environment: the module it calls is read, and the other
// environment, whose file does not parse, is never parsed, and is named not
// read.
func TestReadLeavesADirectoryNoCallReachesUnread(t *testing.T) {
	out := importOf(t, json.RawMessage(`{"root": "envs/prod"}`), sourcesOf(
		"envs/prod/main.tf", "module \"jobs\" {\n  source = \"../../modules/queue\"\n}\n",
		"envs/dev/main.tf", "module \"jobs\" {\n  source = \n}\n",
		"modules/queue/main.tf", "resource \"aws_sqs_queue\" \"this\" {}\n",
	)...)
	for _, d := range out.Diagnostics {
		if d.Severity == aggrega.SeverityHalt {
			t.Fatalf("the import halts: %+v", out.Diagnostics)
		}
	}
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"),
		"# Sources read: envs/prod/main.tf, modules/queue/main.tf.", "envs/dev/", "    jobs-this:\n")
}

// TestFormatWritesNoPointerTextOrDeployTimeText holds the terraform format to
// what it writes of the values its graph holds: no pointer, a literal as its
// text, no resource declared for deploy-time text to read, and of a resource
// drafted from the source its identifier alone, under id.
func TestFormatWritesNoPointerTextOrDeployTimeText(t *testing.T) {
	if Format.Pointer != nil || Format.Text != nil || Format.Declares != nil {
		t.Errorf("the format writes a pointer, a text or declares a resource: %v, %v, %v", Format.Pointer != nil,
			Format.Text != nil, Format.Declares != nil)
	}
	want := []schemadraft.Provide{{Key: "id", Attribute: []string{"id"}, Identifier: true}}
	if !reflect.DeepEqual(Format.DraftProvides, want) {
		t.Errorf("a resource drafted from the source publishes %+v, want %+v", Format.DraftProvides, want)
	}
	data := &cloudimport.Node{ID: "data.aws_vpc.shared", Type: "aws_vpc", Existing: true, Body: []cloudimport.Prop{
		{Name: "tags", Props: []cloudimport.Prop{{Name: "Name", Value: cloudimport.Text("shared")}}},
		{Name: "cidr_block", Value: cloudimport.Param{Name: "cidr"}},
	}}
	if got, want := pointerNote(nil, data), "which the configuration looks up as a data source by tags.Name = shared and "+
		"cidr_block = var.cidr"; got != want {
		t.Errorf("the note on a data source is %q, want %q", got, want)
	}
	if got := pointerNote(nil, &cloudimport.Node{ID: "aws_vpc.main", Type: "aws_vpc"}); got != "" {
		t.Errorf("a resource the configuration creates is noted %q", got)
	}
}

// TestPointerNoteLeavesACredentialsValueOut notes a data source looking up an
// address with a bearer token in its request headers, and imports one looked
// up by an argument whose path names a key: each note names such an argument
// with its value left out, and the value is written nowhere in the drafts.
func TestPointerNoteLeavesACredentialsValueOut(t *testing.T) {
	g, diags := graphOf(t, filesOf("main.tf", `data "http" "config" {
  url = "https://config.example.com/orders"
  request_headers = {
    Authorization = "Bearer s3cr3t-t0ken"
  }
}
`), ".")
	noDiagnostics(t, diags)
	if got, want := pointerNote(nil, nodeOf(t, g, "data.http.config")), "which the configuration looks up as a data "+
		"source by url = https://config.example.com/orders and request_headers (its value left out)"; got != want {
		t.Errorf("the note on the data source is %q, want %q", got, want)
	}

	out := importOf(t, nil, sourcesOf("main.tf", `data "aws_kms_key" "orders" {
  key_id = "alias/orders-k3y"
}

resource "aws_sqs_queue" "jobs" {
  name              = "jobs"
  kms_master_key_id = data.aws_kms_key.orders.arn
}
`)...)
	holds(t, "the Release", fileText(t, out, "release.yaml"), "looks up as a data source by key_id (its value left out)")
	for _, path := range []string{"release.yaml", "aggregate.yaml"} {
		lacks(t, path, fileText(t, out, path), "orders-k3y")
	}
}

// TestRepeatedResourceRelatesEachInstance imports an Amazon ECS service
// repeated by a count, whose task definition each instance reads: each
// instance is mapped with the task definition read in place of its
// reference, its image placed, and the task definition drafts nothing.
func TestRepeatedResourceRelatesEachInstance(t *testing.T) {
	out := importOf(t, nil, sourcesOf("main.tf", `resource "aws_ecs_task_definition" "api" {
  family = "api"
  container_definitions = jsonencode([{
    name  = "api"
    image = "123456789012.dkr.ecr.eu-west-1.amazonaws.com/api:1.0.0"
  }])
}

resource "aws_ecs_service" "api" {
  count           = 2
  name            = "api-${count.index}"
  task_definition = aws_ecs_task_definition.api.arn
}
`)...)
	release := fileText(t, out, "release.yaml")
	if n := strings.Count(release, `image: "123456789012.dkr.ecr.eu-west-1.amazonaws.com/api:1.0.0"`); n != 2 {
		t.Errorf("the image is placed %d times, want once for each instance:\n%s", n, release)
	}
	for _, id := range []string{"aws_ecs_service.api-0", "aws_ecs_service.api-1"} {
		holds(t, "the decision on "+id, decisionOn(t, out, id).Rationale, "it references aws_ecs_task_definition.api")
	}
	lacks(t, "the Aggregate", fileText(t, out, "aggregate.yaml"), "type: core/compute/task")
}

// TestResourceBelongsToTheProviderItsModuleRequires names, on each
// resource's node, the provider it belongs to by the sources the
// required_providers of its own module declare, at the version the root
// module's lock file records: a flattened module's resource by its module's,
// the root module's by the root's, and a local name no module declares as
// hashicorp's.
func TestResourceBelongsToTheProviderItsModuleRequires(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"widgets\" {\n  source = \"./widgets\"\n}\n\nresource \"thing_widget\" \"root\" {}\n",
		"widgets/main.tf", "terraform {\n  required_providers {\n    thing = {\n      source = \"acme/thing\"\n"+
			"    }\n  }\n}\n\nresource \"thing_widget\" \"own\" {}\n",
		".terraform.lock.hcl", "provider \"registry.terraform.io/acme/thing\" {\n  version = \"1.2.3\"\n}\n",
	), ".")
	noDiagnostics(t, diags)
	for id, want := range map[string]schemadraft.ProviderAddress{
		"module.widgets.thing_widget.own": {Namespace: "acme", Type: "thing", Version: "~> 1.2"},
		"thing_widget.root":               {Namespace: "hashicorp", Type: "thing"},
	} {
		if n := nodeOf(t, g, id); n.Provider == nil || *n.Provider != want {
			t.Errorf("%s belongs to %+v, want %+v", id, n.Provider, want)
		}
	}
}

// TestSecretARecipeRefusesTakesTheFeatureItAdmits imports a flexible server
// reading its administrator password from a Key Vault secret, which the
// attach rules write as the kit's referenced secret, and one reading it from
// a sensitive variable: the Recipe admits only core/random-password at the
// slot, so each instance declares a core/random-password there in place of
// the source's secret, its Release entry attaching nothing, and the decisions
// on the server and on the Key Vault secret say so.
func TestSecretARecipeRefusesTakesTheFeatureItAdmits(t *testing.T) {
	out := importOf(t, nil, sourcesOf("main.tf", `variable "db_password" {
  type      = string
  sensitive = true
}

data "azurerm_key_vault_secret" "db" {
  name         = "orders-db"
  key_vault_id = "/subscriptions/0/resourceGroups/rg/providers/Microsoft.KeyVault/vaults/kv"
}

resource "azurerm_postgresql_flexible_server" "orders" {
  name                   = "psql-orders"
  resource_group_name    = "rg-orders"
  location               = "westeurope"
  administrator_login    = "orders"
  administrator_password = data.azurerm_key_vault_secret.db.value
}

resource "azurerm_postgresql_flexible_server" "ledger" {
  name                   = "psql-ledger"
  resource_group_name    = "rg-orders"
  location               = "westeurope"
  administrator_login    = "ledger"
  administrator_password = var.db_password
}
`)...)
	aggregate, release := fileText(t, out, "aggregate.yaml"), fileText(t, out, "release.yaml")
	for _, key := range []string{"orders", "ledger"} {
		holds(t, "the Aggregate", aggregate, "    "+key+":\n      type: core/datastore/postgres\n")
		holds(t, "the decision on "+key, decisionOn(t, out, "azurerm_postgresql_flexible_server."+key).Rationale,
			"the Recipe postgres-flexible-server admits only core/random-password at the slot password, so the "+
				"instance takes core/random-password there, declared with no value, in place of the")
	}
	if n := strings.Count(aggregate, "        password:\n          type: core/random-password\n"); n != 2 {
		t.Errorf("%d instances declare a core/random-password, want both:\n%s", n, aggregate)
	}
	lacks(t, "the Release", release, "core/referenced-secret", "core/secret-value", "orders-db")
	holds(t, "the decision on the Key Vault secret", decisionOn(t, out, "data.azurerm_key_vault_secret.db").Rationale,
		"so the instance orders takes core/random-password there in its place")
}

// TestPointerNoteNamesTheTerraformAddress imports a local module call
// repeated by a for_each whose module reads a data source: the comment above
// the key each instance leaves for the answers file names the data source by
// its ID, the address Terraform gives it, and the arguments it is looked up
// by.
func TestPointerNoteNamesTheTerraformAddress(t *testing.T) {
	out := importOf(t, nil, sourcesOf(
		"main.tf", "module \"tenant\" {\n  source   = \"./tenant\"\n  for_each = toset([\"acme\"])\n  name     = each.key\n}\n",
		"tenant/main.tf", `variable "name" {
  type = string
}

data "aws_ecs_cluster" "shared" {
  cluster_name = "shared"
}

resource "aws_ecs_service" "svc" {
  name    = var.name
  cluster = data.aws_ecs_cluster.shared.arn
}
`)...)
	holds(t, "the Release", fileText(t, out, "release.yaml"), "the pointer to the resource "+
		"module.tenant-acme.data.aws_ecs_cluster.shared (aws_ecs_cluster), which Terraform addresses as "+
		`"module.tenant[\"acme\"].data.aws_ecs_cluster.shared", which the configuration looks up as a data source `+
		"by cluster_name = shared, which the draft leaves to the operator")
}

// TestProviderSettingsCarriedByTheRowMappingTheResource carries a provider's
// settings into a resource only at the paths the row mapping it places them
// from: a Cloud SQL instance of a database version no row maps takes none,
// and each setting is reported not carried.
func TestProviderSettingsCarriedByTheRowMappingTheResource(t *testing.T) {
	g, diags := graphOf(t, filesOf("main.tf", `provider "google" {
  project = "acme-orders"
  region  = "europe-west1"
}

resource "google_sql_database_instance" "legacy" {
  name             = "legacy"
  database_version = "ORACLE_19"
}
`), ".")
	notCarried(t, diags, []string{"provider block google at main.tf:1", "sets project"},
		[]string{"provider block google at main.tf:1", "sets region"})
	legacy := nodeOf(t, g, "google_sql_database_instance.legacy")
	if legacy.AsWritten != nil || len(legacy.Body) != 2 {
		t.Errorf("the instance no row maps takes the provider's settings: %+v", legacy.Body)
	}
}

// TestCloudRunPublicInvokerBindingIsNotCarried imports a Cloud Run service
// and the binding granting everyone its invoker role: the service maps to the
// server Recipe, the binding is read as part of it and not carried, as that
// Recipe binds the role only where the instance takes core/public-ingress, and
// the decision on the binding says to attach it.
func TestCloudRunPublicInvokerBindingIsNotCarried(t *testing.T) {
	out := importOf(t, nil, sourcesOf("main.tf", `resource "google_cloud_run_v2_service" "api" {
  name     = "orders-api"
  location = "europe-west1"

  template {
    containers {
      image = "europe-docker.pkg.dev/acme/apps/orders-api:1.4.2"
    }
  }
}

resource "google_cloud_run_v2_service_iam_member" "public" {
  project  = google_cloud_run_v2_service.api.project
  location = google_cloud_run_v2_service.api.location
  name     = google_cloud_run_v2_service.api.name
  role     = "roles/run.invoker"
  member   = "allUsers"
}
`)...)
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"), "    api:\n      type: core/compute/server\n")
	lacks(t, "the Aggregate", fileText(t, out, "aggregate.yaml"), "public:")
	holds(t, "the decision on the binding", decisionOn(t, out, "google_cloud_run_v2_service_iam_member.public").Rationale,
		"attach core/public-ingress to the instance in the Aggregate")
	holds(t, "the Manifest", fileText(t, out, "manifest.yaml"), "api: terraform/server-cloud-run")
}

// TestContainerAppCustomDomainIsNotCarried imports a container app and the
// custom domain bound to it: the app maps to the server Recipe by its
// ingress, the domain is read as part of it and not carried, as that Recipe
// binds a domain only where the instance takes core/public-ingress with
// infra.host, and the decision on the domain says to attach it.
func TestContainerAppCustomDomainIsNotCarried(t *testing.T) {
	out := importOf(t, nil, sourcesOf("main.tf", `resource "azurerm_container_app" "api" {
  name                         = "orders-api"
  container_app_environment_id = "/subscriptions/0/resourceGroups/rg/providers/Microsoft.App/managedEnvironments/cae"
  resource_group_name          = "rg-orders"
  revision_mode                = "Single"

  template {
    container {
      name   = "api"
      image  = "ghcr.io/acme/orders-api:1.4.2"
      cpu    = 0.5
      memory = "1Gi"
    }
  }

  ingress {
    external_enabled = true
    target_port      = 8080

    traffic_weight {
      percentage      = 100
      latest_revision = true
    }
  }
}

resource "azurerm_container_app_custom_domain" "api" {
  name                                     = "orders.example.com"
  container_app_id                         = azurerm_container_app.api.id
  container_app_environment_certificate_id = "/subscriptions/0/certificates/orders"
  certificate_binding_type                 = "SniEnabled"
}
`)...)
	holds(t, "the Aggregate", fileText(t, out, "aggregate.yaml"), "type: core/compute/server\n")
	holds(t, "the decision on the domain", decisionOn(t, out, "azurerm_container_app_custom_domain.api").Rationale,
		"attach core/public-ingress to the instance in the Aggregate with the host as its infra.host")
	holds(t, "the Manifest", fileText(t, out, "manifest.yaml"), "terraform/server-container-apps")
}

// TestMainContainerOmittedEssentialIsEssential reads a container whose
// essential is omitted as essential, as Amazon ECS does, and a container whose
// essential is false or a reference as not.
func TestMainContainerOmittedEssentialIsEssential(t *testing.T) {
	for _, c := range []struct{ case_, first, main string }{
		{"omitted", "", "first"},
		{"false", ", essential = false", "second"},
		{"a reference", ", essential = var.flag", "second"},
	} {
		t.Run(c.case_, func(t *testing.T) {
			text := `variable "flag" {
  type = bool
}

resource "aws_ecs_task_definition" "app" {
  family = "app"
  container_definitions = jsonencode([
    { name = "first", image = "registry.example/first:1"` + c.first + ` },
    { name = "second", image = "registry.example/second:1", essential = true },
  ])
}

resource "aws_ecs_service" "app" {
  name            = "app"
  task_definition = aws_ecs_task_definition.app.arn
}
`
			g := related(t, filesOf("main.tf", text))
			var got []string
			for _, d := range propAt(nodeOf(t, g, "aws_ecs_service.app").Body, []string{"task_definition", "container_definitions"}).Items {
				name, _ := literalText(propAt(d.Props, propPath("name")).valueOf())
				got = append(got, name)
			}
			if !slices.Equal(got, []string{c.main}) {
				t.Errorf("the service reads the containers %q, want %s alone", got, c.main)
			}
		})
	}
}

// TestMainContainerIsReadAlone imports an Amazon ECS service running a task
// definition of several containers: the service reads the one its load
// balancer names, else the first essential one, else the first, alone, its
// image placed, and each other container is reported not carried; the task
// definition keeps its containers as written.
func TestMainContainerIsReadAlone(t *testing.T) {
	for _, c := range []struct {
		case_, balancer, essential, main string
		others                           []string
	}{
		{"named by the load balancer", "\n  load_balancer {\n    container_name = \"app\"\n    container_port = 8080\n  }\n",
			"false", "app", []string{"log_router", "agent"}},
		{"the first essential", "", "true", "app", []string{"log_router", "agent"}},
		{"the first", "", "false", "log_router", []string{"app", "agent"}},
	} {
		t.Run(c.case_, func(t *testing.T) {
			text := `resource "aws_ecs_task_definition" "app" {
  family = "app"
  container_definitions = jsonencode([
    { name = "log_router", image = "registry.example/fluent-bit:3", essential = false },
    { name = "app", image = "registry.example/app:1.4", essential = ` + c.essential + ` },
    { name = "agent", image = "registry.example/agent:2", essential = false },
  ])
}

resource "aws_ecs_service" "app" {
  name            = "app"
  task_definition = aws_ecs_task_definition.app.arn` + c.balancer + `
}
`
			g := related(t, filesOf("main.tf", text))
			names := func(body []cloudimport.Prop, path ...string) []string {
				var out []string
				for _, d := range propAt(body, path).Items {
					name, _ := literalText(propAt(d.Props, propPath("name")).valueOf())
					out = append(out, name)
				}
				return out
			}
			service, td := nodeOf(t, g, "aws_ecs_service.app"), nodeOf(t, g, "aws_ecs_task_definition.app")
			if got := names(service.Body, "task_definition", "container_definitions"); !slices.Equal(got,
				[]string{c.main}) {
				t.Errorf("the service reads the containers %q, want %s alone", got, c.main)
			}
			if got := names(td.AsWritten, "container_definitions"); !slices.Equal(got,
				[]string{"log_router", "app", "agent"}) {
				t.Errorf("the task definition keeps the containers %q as written", got)
			}

			out := importOf(t, nil, sourcesOf("main.tf", text)...)
			holds(t, "the Release", fileText(t, out, "release.yaml"), `image: "registry.example/`+
				map[string]string{"app": "app:1.4", "log_router": "fluent-bit:3"}[c.main]+`"`)
			var notCarried []string
			for _, d := range coded(out, cloudimport.CodeResourceNotCarried) {
				if strings.Contains(d.Message, "beside its main container "+c.main) {
					notCarried = append(notCarried, d.Message)
				}
			}
			if len(notCarried) != 2 || !strings.Contains(notCarried[0], "the container "+c.others[0]+" ") ||
				!strings.Contains(notCarried[1], "the container "+c.others[1]+" ") {
				t.Errorf("the containers not carried are reported as %q, want %q", notCarried, c.others)
			}
			holds(t, "the decision on the service", decisionOn(t, out, "aws_ecs_service.app").Rationale,
				"its main container is "+c.main+", which the instance runs, and "+c.others[0]+" and "+c.others[1]+
					" are not carried")
		})
	}
}

// TestDraftedRegistryModuleLeavesItsRefForTheAuthor drafts a module of a
// public registry and one of a private registry, each at an exact version:
// the Recipe writes no ref, as the repository carries the version under
// either spelling and an offline import cannot tell which, and its comment
// names the version and both spellings. A git address keeps the ref it names.
func TestDraftedRegistryModuleLeavesItsRefForTheAuthor(t *testing.T) {
	recipeOf := func(t *testing.T, source string) string {
		t.Helper()
		out := importOf(t, nil, sourcesOf("main.tf", source)...)
		for _, f := range out.Files {
			if strings.HasSuffix(f.Path, "/recipe.yaml") && strings.HasPrefix(f.Path, "catalog/recipe/") {
				return f.Content
			}
		}
		t.Fatalf("the import drafts no Recipe; it reports %+v", out.Diagnostics)
		return ""
	}
	for _, c := range []struct{ what, source, version string }{
		{"a public registry module", "module \"label\" {\n  source  = \"cloudposse/label/null\"\n  version = \"0.25.0\"\n}\n",
			"0.25.0"},
		{"a private registry module", "module \"jobs\" {\n  source  = \"app.terraform.io/acme/sqs-queue/aws\"\n" +
			"  version = \"1.4.0\"\n}\n", "1.4.0"},
	} {
		recipe := recipeOf(t, c.source)
		lacks(t, c.what+"'s Recipe", recipe, "\n    ref: v"+c.version+"\n", "\n    ref: "+c.version+"\n")
		holds(t, c.what+"'s Recipe", recipe, "    ref: \"\"\n",
			"registry version is "+c.version+".", "carries for it as the ref: "+c.version+" or v"+c.version+",")
	}
	holds(t, "a git module's Recipe", recipeOf(t,
		"module \"q\" {\n  source = \"git::https://example.com/acme/terraform-aws-queue.git?ref=x\"\n}\n"), "    ref: x\n")
}
