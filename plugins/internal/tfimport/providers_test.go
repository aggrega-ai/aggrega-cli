// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"reflect"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// valueAt returns the value body holds at the path of members path, nil
// where it holds none.
func valueAt(body []cloudimport.Prop, path []string) cloudimport.Value {
	for _, p := range body {
		if p.Name != path[0] {
			continue
		}
		if len(path) == 1 {
			return p.Value
		}
		return valueAt(p.Props, path[1:])
	}
	return nil
}

// overridesOf returns the value the row mapping n in g places under each
// infra.overrides key of keys, by key, failing t where no row maps n.
func overridesOf(t *testing.T, g *cloudimport.Graph, n *cloudimport.Node, keys ...string) map[string]cloudimport.Value {
	t.Helper()
	row, _, ok := Table().Resolve(n, g)
	if !ok {
		t.Fatalf("no row maps %s", n.ID)
	}
	out := map[string]cloudimport.Value{}
	for _, p := range row.Overrides {
		for _, key := range keys {
			if p.Key == key {
				out[key] = valueAt(n.Body, p.From)
			}
		}
	}
	return out
}

// notCarried fails t unless diags are provider-configuration-not-carried
// warnings, one naming each of the texts of named in order, each naming
// that its setting belongs where Terraform runs.
func notCarried(t *testing.T, diags []aggrega.Diagnostic, named ...[]string) {
	t.Helper()
	want := cloudimport.Report(cloudimport.CodeProviderConfigurationNotCarried, "")
	if len(diags) != len(named) {
		t.Fatalf("diagnostics = %+v, want %d provider-configuration-not-carried", diags, len(named))
	}
	for i, d := range diags {
		if d.Code != want.Code || d.Severity != want.Severity || !strings.Contains(d.Message, "where Terraform runs") {
			t.Fatalf("diagnostic %d = %+v, want provider-configuration-not-carried saying where it belongs", i, d)
		}
		for _, text := range named[i] {
			if !strings.Contains(d.Message, text) {
				t.Errorf("diagnostic %d %q does not name %s", i, d.Message, text)
			}
		}
	}
}

func TestProviderSettingsCarriedIntoGoogleInstances(t *testing.T) {
	g, diags := graphOf(t, filesOf("main.tf", `variable "project" {
  type = string
}

provider "google" {
  project = var.project
  region  = "europe-west1"
}

provider "google-beta" {
  project = "beta"
}

resource "google_cloud_run_v2_service" "api" {
  count = 2
  name  = "api-${count.index}"
}

resource "google_memcache_instance" "cache" {
  name   = "cache"
  region = "us-east1"
}

resource "google_cloud_run_v2_job" "migrate" {
  provider = google-beta
  name     = "migrate"
}

resource "google_bigtable_instance" "assets" {
  name = "assets"
}
`), ".")
	noDiagnostics(t, diags)
	if diags := cloudimport.Expand(g); len(diags) != 0 {
		t.Fatalf("Expand reports %+v", diags)
	}
	project, region := cloudimport.Param{Name: "project"}, cloudimport.Text("europe-west1")
	for _, id := range []string{"google_cloud_run_v2_service.api-0", "google_cloud_run_v2_service.api-1"} {
		n := nodeOf(t, g, id)
		want := map[string]cloudimport.Value{"project_id": project, "region": region}
		if got := overridesOf(t, g, n, "project_id", "region"); !reflect.DeepEqual(got, want) {
			t.Errorf("%s places %#v, want the provider's settings, %#v", id, got, want)
		}
		if written := []cloudimport.Prop{{Name: "name", Value: cloudimport.Text("api-" + id[len(id)-1:])}}; !reflect.DeepEqual(n.AsWritten, written) {
			t.Errorf("%s as written = %#v, want its own body, %#v", id, n.AsWritten, written)
		}
	}
	cache := nodeOf(t, g, "google_memcache_instance.cache")
	want := map[string]cloudimport.Value{"project_id": project, "region": cloudimport.Text("us-east1")}
	if got := overridesOf(t, g, cache, "project_id", "region"); !reflect.DeepEqual(got, want) {
		t.Errorf("the cache places %#v, want the provider's project and its own region, %#v", got, want)
	}
	migrate := nodeOf(t, g, "google_cloud_run_v2_job.migrate")
	want = map[string]cloudimport.Value{"project_id": cloudimport.Text("beta"), "region": nil}
	if got := overridesOf(t, g, migrate, "project_id", "region"); !reflect.DeepEqual(got, want) {
		t.Errorf("the job of google-beta places %#v, want the google-beta block's project alone, %#v", got, want)
	}
	assets := nodeOf(t, g, "google_bigtable_instance.assets")
	if written := []cloudimport.Prop{{Name: "name", Value: cloudimport.Text("assets")}}; !reflect.DeepEqual(assets.Body,
		written) || assets.AsWritten != nil {
		t.Errorf("the Bigtable instance, which no row maps, reads %#v as written %#v; want its own body alone", assets.Body,
			assets.AsWritten)
	}
}

func TestProviderSettingsReachingNoInstanceNotCarried(t *testing.T) {
	_, diags := graphOf(t, filesOf("main.tf", "provider \"google\" {\n  project = \"acme\"\n}\n\n"+
		"resource \"google_bigtable_instance\" \"assets\" {\n  name = \"assets\"\n}\n"), ".")
	notCarried(t, diags, []string{"provider block google at main.tf:1", "sets project"})
}

func TestAwsRegionNotCarried(t *testing.T) {
	for _, row := range []struct{ file, text string }{
		{"main.tf", `provider "aws" {
  region = "eu-west-1"
  assume_role {
    role_arn = "arn:aws:iam::123456789012:role/deploy"
  }
  default_tags {
    tags = {
      team = "orders"
    }
  }
}

provider "azurerm" {
  features {}
}

resource "aws_sqs_queue" "q" {
  count = 3
}
`},
		{"main.tf.json", `{"provider": {"aws": {"region": "eu-west-1", "assume_role": {"role_arn": "arn"}, ` +
			`"default_tags": {"tags": {"team": "orders"}}}, "azurerm": {"features": {}}}, ` +
			`"resource": {"aws_sqs_queue": {"q": {"count": 3}}}}`},
	} {
		g, diags := graphOf(t, filesOf(row.file, row.text), ".")
		aws, azurerm := "provider block aws at "+row.file+":", "provider block azurerm at "+row.file+":"
		notCarried(t, diags, []string{aws, "sets region"}, []string{aws, "sets assume_role"},
			[]string{aws, "sets default_tags"}, []string{azurerm, "sets features"})
		if n := repeatOfNode(t, g, "aws_sqs_queue.q"); len(n.Keys) != 3 {
			t.Errorf("%s: the queue deploys %q, want three instances", row.file, n.Keys)
		}
	}
	_, diags := graphOf(t, filesOf(
		"main.tf", "module \"q\" {\n  source = \"./q\"\n}\n",
		"q/main.tf", "provider \"aws\" {\n  region = \"eu-west-1\"\n}\n\nresource \"aws_sqs_queue\" \"this\" {}\n",
	), ".")
	notCarried(t, diags, []string{"provider block aws at q/main.tf:1", "sets region"})
}

func TestAliasedProviderWarns(t *testing.T) {
	for _, row := range []struct{ file, text string }{
		{"main.tf", "provider \"aws\" {\n  alias = \"west\"\n}\n\nresource \"aws_s3_bucket\" \"logs\" {\n" +
			"  count    = 2\n  provider = aws.west\n  bucket   = \"logs-${count.index}\"\n}\n"},
		{"main.tf.json", `{"provider": {"aws": {"alias": "west"}}, "resource": {"aws_s3_bucket": {"logs": ` +
			`{"count": 2, "provider": "aws.west", "bucket": "logs-${count.index}"}}}}`},
	} {
		g, diags := graphOf(t, filesOf(row.file, row.text), ".")
		notCarried(t, diags, []string{"resource aws_s3_bucket.logs at " + row.file + ":", "aws.west"})
		if diags := cloudimport.Expand(g); len(diags) != 0 {
			t.Fatalf("%s: Expand reports %+v", row.file, diags)
		}
		if got := propValue(t, nodeOf(t, g, "aws_s3_bucket.logs-1"), "bucket"); !reflect.DeepEqual(got,
			cloudimport.Text("logs-1")) {
			t.Errorf("%s: bucket = %#v, want the instance drafted, logs-1", row.file, got)
		}
	}
}

func TestLockFileConstrainsProviders(t *testing.T) {
	config := `terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
    thing = {
      source = "example.com/acme/thing"
    }
    cloud = {
      source = "acme/cloud"
    }
  }
}
`
	lock := `provider "registry.terraform.io/hashicorp/aws" {
  version     = "5.40.0"
  constraints = "~> 5.0"
  hashes = [
    "h1:abc=",
  ]
}

provider "registry.opentofu.org/hashicorp/google" {
  version = "6.1.2"
}

provider "example.com/acme/thing" {
  version = "1.2.3"
}
`
	files := filesOf("main.tf", config, ".terraform.lock.hcl", lock)
	cfg, diags := readDir(".", files)
	noDiagnostics(t, diags)
	provs, diags := readProviders(cfg, lockOf(".", files), hostParse)
	noDiagnostics(t, diags)
	for _, row := range []struct {
		typ, ref string
		want     schemadraft.ProviderAddress
	}{
		{"aws_sqs_queue", "", schemadraft.ProviderAddress{Namespace: "hashicorp", Type: "aws", Version: "~> 5.40"}},
		{"aws_s3_bucket", "aws.west", schemadraft.ProviderAddress{Namespace: "hashicorp", Type: "aws",
			Version: "~> 5.40"}},
		{"google_storage_bucket", "", schemadraft.ProviderAddress{Namespace: "hashicorp", Type: "google",
			Version: "~> 6.1"}},
		{"google_cloud_run_v2_job", "google-beta", schemadraft.ProviderAddress{Namespace: "hashicorp",
			Type: "google-beta"}},
		{"thing_widget", "", schemadraft.ProviderAddress{Host: "example.com", Namespace: "acme", Type: "thing",
			Version: "~> 1.2"}},
		{"cloud_server", "", schemadraft.ProviderAddress{Namespace: "acme", Type: "cloud"}},
		{"random_password", "", schemadraft.ProviderAddress{Namespace: "hashicorp", Type: "random"}},
	} {
		if got := provs.address(row.typ, row.ref); got != row.want {
			t.Errorf("address(%s, %q) = %+v, want %+v", row.typ, row.ref, got, row.want)
		}
	}
	unlocked, diags := readProviders(cfg, file{}, hostParse)
	noDiagnostics(t, diags)
	if got := unlocked.address("aws_sqs_queue", ""); got.Version != "" {
		t.Errorf("with no lock file the version is %q, want none", got.Version)
	}
	g, diags := graphOf(t, append(files, file{Name: "envs/dev/.terraform.lock.hcl", Bytes: []byte(lock)}), ".")
	noDiagnostics(t, diags)
	if want := []string{"main.tf", ".terraform.lock.hcl"}; !reflect.DeepEqual(g.Read, want) {
		t.Errorf("read %q, want %q", g.Read, want)
	}
	broken := filesOf("main.tf", config, ".terraform.lock.hcl", "provider \"registry.terraform.io/hashicorp/aws\" {\n")
	_, diags = readProviders(cfg, lockOf(".", broken), hostParse)
	if len(diags) != 1 || diags[0].Code != kitParseFailed.Code || diags[0].Severity != kitParseFailed.Severity ||
		diags[0].SourceRef != ".terraform.lock.hcl" {
		t.Fatalf("diagnostics = %+v, want parse-failed naming .terraform.lock.hcl", diags)
	}
}
