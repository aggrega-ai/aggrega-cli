// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
)

// TestFoldsReadInPlaceAndByParent reads an Amazon ECS service running a task
// definition, and a PostgreSQL flexible server with a database and a
// configuration: the service reads the task definition in place of its
// reference, keeping its body as written, and the task definition is folded
// into the service's instance; the database and the configuration name the
// server as their parent, the database written into the server's instance at
// values.database and the configuration not carried. A service whose body as
// written the reader kept already, as it keeps one it writes a provider's
// settings into, keeps that body.
func TestFoldsReadInPlaceAndByParent(t *testing.T) {
	g := related(t, filesOf("main.tf", `resource "aws_ecs_task_definition" "app" {
  family                = "app"
  container_definitions = jsonencode([{ name = "app", image = "registry.example/app:1.4" }])
}

resource "aws_ecs_service" "app" {
  name            = "app"
  task_definition = aws_ecs_task_definition.app.arn

  load_balancer {
    target_group_arn = "arn:aws:elasticloadbalancing:eu-west-1:111122223333:targetgroup/app/1"
    container_name   = "app"
    container_port   = 8080
  }
}

resource "azurerm_postgresql_flexible_server" "pg" {
  name                = "pg"
  resource_group_name = "rg"
  location            = "westeurope"
  administrator_login = "app"
}

resource "azurerm_postgresql_flexible_server_database" "orders" {
  name      = "orders"
  server_id = azurerm_postgresql_flexible_server.pg.id
}

resource "azurerm_postgresql_flexible_server_configuration" "timezone" {
  name      = "timezone"
  server_id = azurerm_postgresql_flexible_server.pg.id
  value     = "UTC"
}
`))
	service, td := nodeOf(t, g, "aws_ecs_service.app"), nodeOf(t, g, "aws_ecs_task_definition.app")
	ref := cloudimport.Ref{Node: td.ID, Attr: []string{"arn"}}
	if got := valueAt(service.AsWritten, []string{"task_definition"}); !reflect.DeepEqual(got, ref) {
		t.Errorf("the service's body as written reads %#v at task_definition, want %#v", got, ref)
	}
	if got := propAt(service.Body, container(propPath("task_definition"), "image")).valueOf(); !reflect.DeepEqual(got,
		cloudimport.Text("registry.example/app:1.4")) {
		t.Errorf("the service reads %#v as its task definition's image, want the image read in place", got)
	}
	if !reflect.DeepEqual(td.ReadIn, []string{service.ID}) {
		t.Errorf("the task definition is read in %q, want %q", td.ReadIn, service.ID)
	}
	for _, id := range []string{"azurerm_postgresql_flexible_server_database.orders",
		"azurerm_postgresql_flexible_server_configuration.timezone"} {
		if p := nodeOf(t, g, id).Parent; p != "azurerm_postgresql_flexible_server.pg" {
			t.Errorf("%s names the parent %q, want the server", id, p)
		}
	}

	by, _ := classified(t, inputOf(t, ""), testFormat(), g)
	if cl := by[td.ID]; cl.Class != cloudimport.ClassFolded || cl.Into != service.ID {
		t.Errorf("the task definition is classed %s into %q, want folded into the service", cl.Class, cl.Into)
	}
	if cl := by[service.ID]; cl.Class != cloudimport.ClassMapped || cl.Row == nil || cl.Row.Recipe != "server-ecs" {
		t.Errorf("the service is classed %s, want mapped to server-ecs", cl.Class)
	}
	db := by["azurerm_postgresql_flexible_server_database.orders"]
	if db.Class != cloudimport.ClassFolded || db.Into != "azurerm_postgresql_flexible_server.pg" ||
		!strings.Contains(db.Decision.Rationale, "values.database") {
		t.Errorf("the database is classed %s into %q (%q), want folded into the server at values.database",
			db.Class, db.Into, db.Decision.Rationale)
	}
	if cl := by["azurerm_postgresql_flexible_server_configuration.timezone"]; cl.Class != cloudimport.ClassNotCarried {
		t.Errorf("the configuration is classed %s, want not carried", cl.Class)
	}

	kept := []cloudimport.Prop{{Name: "task_definition", Value: cloudimport.Text("as the source writes it")}}
	again, diags := graphOf(t, filesOf("main.tf", `resource "aws_ecs_task_definition" "app" {
  family = "app"
}

resource "aws_ecs_service" "app" {
  name            = "app"
  task_definition = aws_ecs_task_definition.app.arn
}
`), ".")
	noDiagnostics(t, diags)
	svc := nodeOf(t, again, "aws_ecs_service.app")
	svc.AsWritten = slices.Clone(kept)
	relate(again)
	if !reflect.DeepEqual(svc.AsWritten, kept) {
		t.Errorf("a service whose body as written was kept already keeps %+v, want %+v", svc.AsWritten, kept)
	}
	if got := propAt(svc.Body, propPath("task_definition", "family")).valueOf(); !reflect.DeepEqual(got,
		cloudimport.Text("app")) {
		t.Errorf("the service reads %#v as its task definition's family, want it read in place all the same", got)
	}
}

// TestFoldsIntoTheParentsRow reads a schedule starting a task definition, an
// S3 bucket with a policy and a versioning configuration, an Aurora cluster
// with an instance, and a Cloud SQL instance with a database and a user, each
// child naming its parent: the schedule is folded into the task's instance,
// its time zone under infra.overrides.schedule_expression_timezone, saying
// its expression is not carried; the policy into the bucket's at
// infra.overrides.policy, the versioning not carried; the Aurora instance's
// class into the cluster's at infra.overrides.instance_class; the database
// and the user into the Cloud SQL instance's at values.database and
// values.user, the user saying its password is not carried.
func TestFoldsIntoTheParentsRow(t *testing.T) {
	g := related(t, filesOf("main.tf", `resource "aws_ecs_task_definition" "nightly" {
  family                = "nightly"
  container_definitions = jsonencode([{ name = "job", image = "registry.example/job:1" }])
}

resource "aws_scheduler_schedule" "nightly" {
  name                         = "nightly"
  schedule_expression          = "cron(0 3 * * ? *)"
  schedule_expression_timezone = "Europe/Rome"

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = "arn:aws:ecs:eu-west-1:111122223333:cluster/jobs"
    role_arn = "arn:aws:iam::111122223333:role/scheduler"

    ecs_parameters {
      task_definition_arn = aws_ecs_task_definition.nightly.arn
    }
  }
}

resource "aws_s3_bucket" "assets" {
  bucket = "assets"
}

resource "aws_s3_bucket_policy" "assets" {
  bucket = aws_s3_bucket.assets.id
  policy = jsonencode({ Version = "2012-10-17", Statement = [] })
}

resource "aws_s3_bucket_versioning" "assets" {
  bucket = aws_s3_bucket.assets.id

  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_rds_cluster" "orders" {
  cluster_identifier = "orders"
  engine             = "aurora-postgresql"
}

resource "aws_rds_cluster_instance" "orders" {
  cluster_identifier = aws_rds_cluster.orders.id
  instance_class     = "db.r6g.large"
  engine             = "aurora-postgresql"
}

resource "google_sql_database_instance" "main" {
  name             = "main"
  database_version = "POSTGRES_16"
  region           = "europe-west1"
}

resource "google_sql_database" "orders" {
  name     = "orders"
  instance = google_sql_database_instance.main.name
}

resource "google_sql_user" "app" {
  name     = "app"
  instance = google_sql_database_instance.main.name
  password = "not-written"
}
`))
	by, _ := classified(t, inputOf(t, ""), testFormat(), g)
	for _, c := range []struct{ id, into, at, says string }{
		{"aws_scheduler_schedule.nightly", "aws_ecs_task_definition.nightly",
			"infra.overrides.schedule_expression_timezone", "schedule_expression is not carried"},
		{"aws_s3_bucket_policy.assets", "aws_s3_bucket.assets", "infra.overrides.policy", ""},
		{"aws_rds_cluster_instance.orders", "aws_rds_cluster.orders", "infra.overrides.instance_class", ""},
		{"google_sql_database.orders", "google_sql_database_instance.main", "values.database", ""},
		{"google_sql_user.app", "google_sql_database_instance.main", "values.user",
			"is not carried: the instance it is folded into takes its name alone"},
	} {
		cl := by[c.id]
		if cl.Class != cloudimport.ClassFolded || cl.Into != c.into || !strings.Contains(cl.Decision.Rationale, c.at) ||
			!strings.Contains(cl.Decision.Rationale, c.says) {
			t.Errorf("%s is classed %s into %q (%q), want folded into %s at %s, saying %q", c.id, cl.Class, cl.Into,
				cl.Decision.Rationale, c.into, c.at, c.says)
		}
	}
	for _, c := range []struct{ id, recipe string }{
		{"aws_ecs_task_definition.nightly", "task-ecs"},
		{"aws_s3_bucket.assets", "s3-object-store-amazon-s3"},
		{"aws_rds_cluster.orders", "postgres-aurora"},
		{"google_sql_database_instance.main", "postgres-cloud-sql"},
	} {
		if cl := by[c.id]; cl.Class != cloudimport.ClassMapped || cl.Row == nil || cl.Row.Recipe != c.recipe {
			t.Errorf("%s is classed %s, want mapped to %s", c.id, cl.Class, c.recipe)
		}
	}
	if cl := by["aws_s3_bucket_versioning.assets"]; cl.Class != cloudimport.ClassNotCarried {
		t.Errorf("the bucket's versioning is classed %s, want not carried", cl.Class)
	}
}
