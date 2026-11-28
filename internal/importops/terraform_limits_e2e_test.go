// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package importops

// The terraform importer reads a configuration of many files: a root module
// calling local modules, and the tree terraform init installs beside it. The
// case here runs the real Import over a directory of two hundred files, as the
// core importer the binary carries, under the limits the importer's Plugin
// entity records.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/internal/embeddedentities"
	"github.com/aggrega-ai/aggrega-cli/internal/importops/importopstest"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

const (
	terraformImporter = "importer/terraform"

	// terraformModules is how many local modules the configuration calls, and
	// terraformRootFiles how many further configuration files its root module
	// holds; with the three files of each module and the files beside them they
	// make at least minimumTerraformFiles files.
	terraformModules      = 60
	terraformRootFiles    = 14
	minimumTerraformFiles = 200

	// The floors of the importer's limits, and the margins its overlay keeps
	// over what the case's configuration measured: the pages are the smallest
	// memory limit under which the configuration imports, found by lowering the
	// limit until the guest trapped, and the time is the slowest of the runs,
	// in milliseconds. The runtime reports no peak, so the measured values are
	// recorded here and the limits are held to the margins over them.
	terraformMinimumPages, terraformMinimumTimeoutMs = 2048, 60000
	terraformMeasuredPeakPages                       = 256
	terraformMeasuredGuestMs                         = 4245
)

// writeLargeTerraformConfiguration writes a configuration of at least
// minimumTerraformFiles files under dir and returns how many it wrote: a root
// module calling terraformModules local modules, each of a main, a variables
// and an outputs file and each referring to the module before it, further root
// files of queues and buckets, the variable and lock files, and an initialised
// .terraform tree recording and holding an installed registry module.
func writeLargeTerraformConfiguration(t *testing.T, dir string) int {
	t.Helper()
	files := 0
	write := func(name, body string) {
		importopstest.WriteSource(t, filepath.Join(dir, filepath.FromSlash(name)), body)
		files++
	}
	var root strings.Builder
	root.WriteString("provider \"aws\" {\n  region = var.region\n}\n\n")
	for i := range terraformModules {
		fmt.Fprintf(&root, "module \"m%03d\" {\n  source = \"./modules/m%03d\"\n  name   = \"${var.env}-m%03d\"\n", i, i, i)
		if i > 0 {
			fmt.Fprintf(&root, "  after  = module.m%03d.queue_arn\n", i-1)
		}
		root.WriteString("  tags = {\n    env = var.env\n    index = \"")
		fmt.Fprintf(&root, "%03d\"\n  }\n}\n\n", i)
		write(fmt.Sprintf("modules/m%03d/main.tf", i), fmt.Sprintf(`resource "aws_sqs_queue" "this" {
  name = var.name
  tags = var.tags
}

resource "aws_s3_bucket" "this" {
  bucket = "${var.name}-bucket"
  tags   = var.tags
}

locals {
  upstream = var.after
}

resource "aws_sns_topic" "this" {
  name = "${var.name}-topic-%03d"
  tags = merge(var.tags, { upstream = local.upstream })
}
`, i))
		write(fmt.Sprintf("modules/m%03d/variables.tf", i), `variable "name" {
  type = string
}

variable "after" {
  type    = string
  default = ""
}

variable "tags" {
  type    = map(string)
  default = {}
}
`)
		write(fmt.Sprintf("modules/m%03d/outputs.tf", i), `output "queue_arn" {
  value = aws_sqs_queue.this.arn
}

output "bucket" {
  value = aws_s3_bucket.this.id
}
`)
	}
	write("main.tf", root.String())
	for i := range terraformRootFiles {
		write(fmt.Sprintf("extra%02d.tf", i), fmt.Sprintf(`resource "aws_sqs_queue" "extra%02d" {
  name = "${var.env}-extra-%02d"
}

resource "aws_s3_bucket" "extra%02d" {
  bucket = "${var.env}-extra-%02d"
}
`, i, i, i, i))
	}
	write("variables.tf", `variable "region" {
  type    = string
  default = "eu-central-1"
}

variable "env" {
  type = string
}
`)
	write("outputs.tf", `output "first_queue" {
  value = module.m000.queue_arn
}
`)
	write("terraform.tfvars", "env = \"prod\"\n")
	write(".terraform.lock.hcl", `provider "registry.terraform.io/hashicorp/aws" {
  version     = "5.0.0"
  constraints = "~> 5.0"
}
`)
	write(".terraform/modules/modules.json", `{"Modules":[{"Key":"","Source":"","Dir":"."},`+
		`{"Key":"db","Source":"registry.terraform.io/terraform-aws-modules/rds/aws","Version":"6.1.0","Dir":".terraform/modules/db"}]}`)
	for _, name := range []string{"main.tf", "variables.tf", "outputs.tf"} {
		write(".terraform/modules/db/"+name, "# installed by terraform init\n")
	}
	return files
}

// TestTerraformImportLargeConfigurationWithinLimits imports a directory of at
// least 200 files, a root module calling 60 local modules with an initialised
// .terraform tree beside them, through the real Import as the terraform core
// importer, naming no format, so the directory is read by the host's
// recognition and again by the importer. It halts nowhere and drafts an
// Aggregate, under the limits the carried entity records, which are the ones
// the hub's overlay for the importer states.
//
// The carried set is process-wide, so the case is not parallel.
func TestTerraformImportLargeConfigurationWithinLimits(t *testing.T) {
	embeddedentities.Require(t)
	importopstest.CarryImporters(t, terraformImporter)

	var carried []byte
	for _, p := range embedded.PublishedPlugins() {
		if p.URI == terraformImporter {
			carried = p.Entity
		}
	}
	var entity types.Plugin
	if err := yaml.Unmarshal(carried, &entity); err != nil || entity.Spec.Runtime == nil {
		t.Fatalf("the entity %s carries records no runtime limits (%v)", terraformImporter, err)
	}
	var overlay types.Plugin
	raw, err := os.ReadFile(wasmtest.SiblingPath(t, "aggrega-hub", "plugin-overlays", "importer", "terraform.yaml"))
	if err != nil {
		t.Fatalf("read the overlay: %v", err)
	}
	if err := yaml.Unmarshal(raw, &overlay); err != nil || overlay.Spec.Runtime == nil {
		t.Fatalf("the overlay records no runtime limits (%v)", err)
	}
	if got, want := *entity.Spec.Runtime, *overlay.Spec.Runtime; got.MaxMemoryPages != want.MaxMemoryPages ||
		got.TimeoutMs != want.TimeoutMs {
		t.Fatalf("the carried entity records %d pages and %d ms; the overlay states %d pages and %d ms",
			got.MaxMemoryPages, got.TimeoutMs, want.MaxMemoryPages, want.TimeoutMs)
	}

	limits := *overlay.Spec.Runtime
	if limits.MaxMemoryPages < terraformMinimumPages || limits.TimeoutMs < terraformMinimumTimeoutMs {
		t.Errorf("the overlay states %d pages and %d ms; the floors are %d pages and %d ms",
			limits.MaxMemoryPages, limits.TimeoutMs, terraformMinimumPages, terraformMinimumTimeoutMs)
	}
	if float64(limits.MaxMemoryPages) < 1.25*terraformMeasuredPeakPages {
		t.Errorf("the overlay states %d pages, under 1.25 times the %d the configuration measured",
			limits.MaxMemoryPages, terraformMeasuredPeakPages)
	}
	if limits.TimeoutMs < 4*terraformMeasuredGuestMs {
		t.Errorf("the overlay states %d ms, under 4 times the %d ms the configuration measured",
			limits.TimeoutMs, terraformMeasuredGuestMs)
	}

	source := filepath.Join(t.TempDir(), "stack")
	if written := writeLargeTerraformConfiguration(t, source); written < minimumTerraformFiles {
		t.Fatalf("the configuration is %d files, below the %d the case imports", written, minimumTerraformFiles)
	}

	wsDir := aWorkspaceDir(t)
	if err := os.MkdirAll(filepath.Join(wsDir, "catalog"), 0o755); err != nil {
		t.Fatalf("create the catalog folder: %v", err)
	}
	importopstest.WriteOfflineConfiguration(t, wsDir)
	rw := resolveWorkspaceAt(t, wsDir)

	started := time.Now()
	res, err := Import(context.Background(), rw, Options{
		SourcePath: source, SourceName: "stack", OutputDir: filepath.Join(t.TempDir(), "drafts"),
		ResolvePlugin: (&recordingCascade{}).resolve,
	})
	took := time.Since(started)
	t.Logf("the import took %d ms", took.Milliseconds())
	if took.Milliseconds() >= int64(limits.TimeoutMs) {
		t.Errorf("the import took %v, not within the importer's %d ms", took, limits.TimeoutMs)
	}
	if err != nil {
		t.Fatalf("the import was refused: %v", err)
	}
	if res.Halted() {
		t.Fatalf("the importer halted: %+v", res.Diagnostics)
	}
	if res.Format != "terraform" {
		t.Errorf("the configuration was read as %q, want terraform", res.Format)
	}
	if !slices.ContainsFunc(res.Files, func(f abi.ScaffoldFile) bool { return filepath.Base(f.Path) == "aggregate.yaml" }) {
		t.Errorf("the import drafted no Aggregate; its files are %d, its diagnostics %+v", len(res.Files), res.Diagnostics)
	}
}
