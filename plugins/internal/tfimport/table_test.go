// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft/terraform"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/tfimport/tfaddr"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// viewOf is the catalog view the tests below classify against: each
// Component a row of the terraform table names, labelled as its row labels
// it, so a resource a row maps references the Component the row names.
func viewOf(t *testing.T) *aggrega.CatalogProjection {
	t.Helper()
	rows, err := Table().Rows()
	if err != nil {
		t.Fatal(err)
	}
	var out []aggrega.CatalogComponent
	for _, r := range rows {
		if slices.ContainsFunc(out, func(c aggrega.CatalogComponent) bool { return c.Name == r.Component }) {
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

// inputOf is an import of the terraform format for the terraform target
// against viewOf, with the settings document given, none where it is empty.
func inputOf(t *testing.T, settings string) aggrega.ImportInput {
	t.Helper()
	in := aggrega.ImportInput{Format: formatName, Target: formatName, Catalog: viewOf(t)}
	if settings != "" {
		in.Settings = json.RawMessage(settings)
	}
	return in
}

// testFormat is the terraform format's table, type rules and attach rules,
// drafting a resource no row maps as the terraform-schema format drafts one,
// with the attach rules given in place of the format's where any are.
func testFormat(rules ...cloudimport.AttachRule) cloudimport.Format {
	if rules == nil {
		rules = attachRules
	}
	return cloudimport.Format{Name: formatName, Target: formatName, Table: Table(), Types: typeRules, Attach: rules,
		Draft: terraform.Format}
}

// related reads files as graphOf does, the root module in the imported
// directory, failing t on what the read or expanding reports, expands its
// repetitions and relates its resources as the reader does.
func related(t *testing.T, files []file) *cloudimport.Graph {
	t.Helper()
	g, diags := graphOf(t, files, ".")
	noDiagnostics(t, diags)
	noDiagnostics(t, cloudimport.Expand(g))
	relate(g)
	return g
}

// classified classes g as an import of in through f, failing t on a halt,
// and returns each node's class by ID.
func classified(t *testing.T, in aggrega.ImportInput, f cloudimport.Format, g *cloudimport.Graph) (
	map[string]cloudimport.Classified, []cloudimport.Classified) {
	t.Helper()
	cls, diags := cloudimport.Classify(in, f, g)
	for _, d := range diags {
		if d.Severity == aggrega.SeverityHalt {
			t.Fatalf("classifying halts: %+v", d)
		}
	}
	out := map[string]cloudimport.Classified{}
	for _, cl := range cls {
		if cl.Node != nil {
			out[cl.Node.ID] = cl
		}
	}
	return out, cls
}

// nodeWriting returns a node of the type typ in form, writing each text of
// texts — paths and values alternating, a path's segments joined by dots — at
// its path, each segment a member of an object.
func nodeWriting(typ string, form cloudimport.Form, texts ...string) *cloudimport.Node {
	n := &cloudimport.Node{ID: typ + ".test", Type: typ, Form: form}
	for i := 0; i+1 < len(texts); i += 2 {
		n.Body = written(n.Body, dotted(texts[i]), cloudimport.Text(texts[i+1]))
	}
	return n
}

// written returns body with v written at path, each segment a member of an
// object.
func written(body []cloudimport.Prop, path []string, v cloudimport.Value) []cloudimport.Prop {
	for i := range body {
		if body[i].Name == path[0] {
			if len(path) == 1 {
				body[i].Value = v
			} else {
				body[i].Props = written(body[i].Props, path[1:], v)
			}
			return body
		}
	}
	if len(path) == 1 {
		return append(body, cloudimport.Prop{Name: path[0], Value: v})
	}
	return append(body, cloudimport.Prop{Name: path[0], Props: written(nil, path[1:], v)})
}

// mapsTo fails t unless Table resolves n to the row of the Component and the
// Recipe given, and returns that row.
func mapsTo(t *testing.T, n *cloudimport.Node, component, recipe string) cloudimport.Row {
	t.Helper()
	row, could, ok := Table().Resolve(n, &cloudimport.Graph{Nodes: []*cloudimport.Node{n}})
	if !ok {
		t.Fatalf("%s %+v resolves to no row (could take %d)", n.Type, n.Body, len(could))
	}
	if row.Component != component || row.Recipe != recipe {
		t.Fatalf("%s %+v resolves to %s on %s, want %s on %s", n.Type, n.Body, row.Component, row.Recipe, component,
			recipe)
	}
	return row
}

// TestHandRowsResolveEachDesignRow resolves one node of each row the
// importer's design names — a resource or a module call, with the values its
// When tests — to its Component and its Recipe; a module address written under
// a namespace that publishes under another resolves as the module does, and a
// type whose Recipe the hub does not hold resolves to no row.
func TestHandRowsResolveEachDesignRow(t *testing.T) {
	raw, module := cloudimport.FormRaw, cloudimport.FormModule
	for _, c := range []struct {
		node              *cloudimport.Node
		component, recipe string
	}{
		{nodeWriting("aws_db_instance", raw, "engine", "postgres"), "core/datastore/postgres", "postgres-rds"},
		{nodeWriting("aws_db_instance", raw, "engine", "mysql"), "core/datastore/mysql", "mysql-rds"},
		{nodeWriting("aws_db_instance", raw, "engine", "mariadb"), "core/datastore/mariadb", "mariadb-rds"},
		{nodeWriting("aws_db_instance", raw, "engine", "sqlserver-se"), "core/datastore/sql-server", "sql-server-rds"},
		{nodeWriting("terraform-aws-modules/rds/aws", module, "engine", "postgres"), "core/datastore/postgres",
			"postgres-rds-terraform-aws-modules"},
		{nodeWriting("terraform-aws-modules/rds/aws", module, "engine", "mysql"), "core/datastore/mysql",
			"mysql-rds-terraform-aws-modules"},
		{nodeWriting("terraform-aws-modules/rds/aws", module, "engine", "mariadb"), "core/datastore/mariadb",
			"mariadb-rds-terraform-aws-modules"},
		{nodeWriting("terraform-aws-modules/rds-aurora/aws", module, "engine", "aurora-postgresql"),
			"core/datastore/postgres", "postgres-aurora"},
		{nodeWriting("terraform-aws-modules/rds-aurora/aws", module, "engine", "aurora-mysql"), "core/datastore/mysql",
			"mysql-aurora"},
		{nodeWriting("aws_rds_cluster", raw, "engine", "aurora-postgresql"), "core/datastore/postgres", "postgres-aurora"},
		{nodeWriting("aws_rds_cluster", raw, "engine", "aurora-mysql"), "core/datastore/mysql", "mysql-aurora"},
		{nodeWriting("terraform-aws-modules/elasticache/aws", module, "engine", "redis"), "core/datastore/redis",
			"redis-elasticache"},
		{nodeWriting("terraform-aws-modules/elasticache/aws", module, "engine", "valkey"), "core/datastore/valkey",
			"valkey-elasticache"},
		{nodeWriting("terraform-aws-modules/elasticache/aws", module, "engine", "memcached"),
			"core/datastore/memcached", "memcached-elasticache"},
		{nodeWriting("aws_elasticache_replication_group", raw, "engine", "redis"), "core/datastore/redis",
			"redis-elasticache"},
		{nodeWriting("aws_elasticache_replication_group", raw, "engine", "valkey"), "core/datastore/valkey",
			"valkey-elasticache"},
		{nodeWriting("aws_elasticache_cluster", raw, "engine", "memcached"), "core/datastore/memcached",
			"memcached-elasticache"},
		{nodeWriting("terraform-aws-modules/msk-kafka-cluster/aws", module), "core/messaging/kafka", "kafka-msk"},
		{nodeWriting("aws_msk_cluster", raw), "core/messaging/kafka", "kafka-msk"},
		{nodeWriting("terraform-aws-modules/opensearch/aws", module), "core/datastore/opensearch", "opensearch-service"},
		{nodeWriting("aws_opensearch_domain", raw), "core/datastore/opensearch", "opensearch-service"},
		{nodeWriting("terraform-aws-modules/s3-bucket/aws", module), "core/storage/s3-object-store",
			"s3-object-store-amazon-s3"},
		{nodeWriting("aws_s3_bucket", raw), "core/storage/s3-object-store", "s3-object-store-amazon-s3"},
		{nodeWriting("terraform-aws-modules/lambda/aws", module), "core/compute/function", "function-lambda"},
		{nodeWriting("aws_lambda_function", raw), "core/compute/function", "function-lambda"},
		{nodeWriting("aws_mq_broker", raw, "engine_type", "RabbitMQ"), "core/messaging/rabbitmq", "rabbitmq-amazon-mq"},
		{nodeWriting("aws_ecs_service", raw, "load_balancer.container_port", "8080"), "core/compute/server",
			"server-ecs"},
		{nodeWriting("aws_ecs_service", raw), "core/compute/worker", "worker-ecs"},
		{nodeWriting("aws_ecs_task_definition", raw), "core/compute/task", "task-ecs"},
		{nodeWriting("azurerm_postgresql_flexible_server", raw), "core/datastore/postgres", "postgres-flexible-server"},
		{nodeWriting("Azure/avm-res-dbforpostgresql-flexibleserver/azurerm", module), "core/datastore/postgres",
			"postgres-flexible-server"},
		{nodeWriting("azurerm_mysql_flexible_server", raw), "core/datastore/mysql", "mysql-flexible-server"},
		{nodeWriting("azurerm_managed_redis", raw), "core/datastore/redis", "redis-azure-managed"},
		{nodeWriting("azurerm_container_app", raw, "ingress.target_port", "8080"), "core/compute/server",
			"server-container-apps"},
		{nodeWriting("azurerm_container_app", raw), "core/compute/worker", "worker-container-apps"},
		{nodeWriting("azurerm_container_app_job", raw), "core/compute/task", "task-container-apps"},
		{nodeWriting("azurerm_linux_web_app", raw), "core/compute/server", "server-app-service"},
		{nodeWriting("azurerm_linux_function_app", raw), "core/compute/function", "function-azure-functions"},
		{nodeWriting("azurerm_cognitive_deployment", raw, "cognitive_account_id.kind", "OpenAI", "model.name",
			"gpt-4o"), "core/ai-model/azure-openai", "azure-openai"},
		{nodeWriting("azurerm_cognitive_deployment", raw, "cognitive_account_id.kind", "OpenAI", "model.name",
			"text-embedding-3-small"), "core/ai-model/azure-openai-embedding", "azure-openai-embedding"},
		{nodeWriting("azurerm_api_management_api", raw), "core/gateway/azure-api-management", "azure-api-management"},
		{nodeWriting("google_sql_database_instance", raw, "database_version", "POSTGRES_16"), "core/datastore/postgres",
			"postgres-cloud-sql"},
		{nodeWriting("google_sql_database_instance", raw, "database_version", "MYSQL_8_0"), "core/datastore/mysql",
			"mysql-cloud-sql"},
		{nodeWriting("google_sql_database_instance", raw, "database_version", "SQLSERVER_2022_STANDARD"),
			"core/datastore/sql-server", "sql-server-cloud-sql"},
		{nodeWriting(tfaddr.Parse("GoogleCloudPlatform/sql-db/google//modules/postgresql").Key(), module),
			"core/datastore/postgres", "postgres-cloud-sql"},
		{nodeWriting("terraform-google-modules/sql-db/google//modules/mysql", module), "core/datastore/mysql",
			"mysql-cloud-sql"},
		{nodeWriting("terraform-google-modules/sql-db/google//modules/mssql", module), "core/datastore/sql-server",
			"sql-server-cloud-sql"},
		{nodeWriting("GoogleCloudPlatform/alloy-db/google", module), "core/datastore/postgres", "postgres-alloydb"},
		{nodeWriting("google_alloydb_cluster", raw), "core/datastore/postgres", "postgres-alloydb"},
		{nodeWriting("google_redis_instance", raw), "core/datastore/redis", "redis-memorystore"},
		{nodeWriting("google_memorystore_instance", raw), "core/datastore/valkey", "valkey-memorystore"},
		{nodeWriting("google_memcache_instance", raw), "core/datastore/memcached", "memcached-memorystore"},
		{nodeWriting("google_cloud_run_v2_service", raw), "core/compute/server", "server-cloud-run"},
		{nodeWriting("google_cloud_run_v2_worker_pool", raw), "core/compute/worker", "worker-cloud-run"},
		{nodeWriting("google_cloud_run_v2_job", raw), "core/compute/task", "task-cloud-run"},
		{nodeWriting("google_storage_bucket", raw), "core/storage/gcs", "gcs"},
		{nodeWriting("terraform-google-modules/cloud-storage/google", module), "core/storage/gcs", "gcs"},
	} {
		mapsTo(t, c.node, c.component, c.recipe)
	}
	kafka := nodeWriting("google_managed_kafka_cluster", raw)
	if row, _, ok := Table().Resolve(kafka, &cloudimport.Graph{Nodes: []*cloudimport.Node{kafka}}); ok {
		t.Errorf("google_managed_kafka_cluster resolves to %s on %s, want no row, as the hub holds no Recipe of "+
			"Managed Service for Apache Kafka", row.Component, row.Recipe)
	}
}

// TestRawAndModuleFormsMapAlike requires each resource type a module of a
// row deploys as its own to resolve to the module row's Component and Recipe,
// and every placement of the row derived for it, before a hand row merges
// into it, to place a key the module row places, read at the resource's own
// path; a queue written raw and the
// queue module's call place the same keys, a PostgreSQL flexible server takes
// its password in the module's slot, and a function lists its environment as
// an object of names to values.
func TestRawAndModuleFormsMapAlike(t *testing.T) {
	rows, err := Table().Rows()
	if err != nil {
		t.Fatal(err)
	}
	keys := func(r cloudimport.Row) []string {
		var out []string
		for _, l := range [][]cloudimport.Placement{r.Values, r.Infra, r.Overrides, r.Secrets, r.Provides} {
			for _, p := range l {
				out = append(out, p.Key)
			}
		}
		return out
	}
	identity := func(key string, when []cloudimport.Pred) cloudimport.Row {
		id := (cloudimport.Row{Key: key, When: when}).Identity()
		i := slices.IndexFunc(rows, func(r cloudimport.Row) bool { return r.Identity() == id })
		if i < 0 {
			t.Fatalf("the table holds no row of %s%s", key, cloudimport.WhenText(when))
		}
		return rows[i]
	}
	for _, f := range rawForms {
		mod := identity(f.Module, f.ModuleWhen)
		read := mod
		read.Equivalences = f.Equivalences
		derivedWhen := read.For(cloudimport.FormRaw).When
		raw := identity(f.Raw, slices.Concat(derivedWhen, f.When))
		if raw.Component != mod.Component || raw.Recipe != mod.Recipe || raw.Form != cloudimport.FormRaw {
			t.Errorf("%s maps to %s on %s (%s), want %s's %s on %s", f.Raw, raw.Component, raw.Recipe, raw.Form,
				f.Module, mod.Component, mod.Recipe)
		}
		id := raw.Identity()
		i := slices.IndexFunc(derived, func(r cloudimport.Row) bool { return r.Identity() == id })
		if i < 0 {
			t.Errorf("no row is derived for %s", f.Raw)
			continue
		}
		for _, k := range keys(derived[i]) {
			if !slices.Contains(keys(mod), k) {
				t.Errorf("the row derived for %s places %s, which the row of %s does not", f.Raw, k, f.Module)
			}
		}
	}
	queue := identity("aws_sqs_queue", nil)
	queueModule := identity("terraform-aws-modules/sqs/aws", nil)
	if got, want := keys(queue), keys(queueModule); !reflect.DeepEqual(got, want) {
		t.Errorf("a queue written raw places %q, the queue module's call %q", got, want)
	}
	if got := identity("aws_sqs_queue", nil).Provides; !slices.ContainsFunc(got, func(p cloudimport.Placement) bool {
		return p.Key == "arn" && slices.Equal(p.From, []string{"arn"})
	}) {
		t.Errorf("a queue written raw provides %+v, want arn from its attribute arn", got)
	}
	pg := identity("azurerm_postgresql_flexible_server", nil)
	if want := []cloudimport.Placement{{From: []string{"administrator_password"}, Key: "password"}}; !reflect.DeepEqual(
		pg.Secrets, want) {
		t.Errorf("a PostgreSQL flexible server written raw takes the secrets %+v, want %+v", pg.Secrets, want)
	}
	fn := identity("aws_lambda_function", nil)
	if fn.Env == nil || !slices.Equal(fn.Env.Path, []string{"environment", "variables"}) || fn.Env.Name != "" {
		t.Errorf("a function written raw lists its environment at %+v, want the object environment.variables", fn.Env)
	}
}

// TestEcsServerAndWorker reads an Amazon ECS task definition and two services
// running it: each service reads the task definition in place of its
// reference, the one registering its tasks with a load balancer is a server
// placing its main container's image, its count and its port, and the other a
// worker, which says the ports its task definition maps serve no traffic.
func TestEcsServerAndWorker(t *testing.T) {
	g := related(t, filesOf("main.tf", `resource "aws_ecs_task_definition" "app" {
  family                = "app"
  container_definitions = jsonencode([{ name = "app", image = "registry.example/app:1.4", portMappings = [{ containerPort = 8080 }] }])
}

resource "aws_ecs_service" "web" {
  name            = "web"
  task_definition = aws_ecs_task_definition.app.arn
  desired_count   = 2

  load_balancer {
    target_group_arn = "arn:aws:elasticloadbalancing:eu-west-1:111122223333:targetgroup/web/1"
    container_name   = "app"
    container_port   = 8080
  }
}

resource "aws_ecs_service" "jobs" {
  name            = "jobs"
  task_definition = aws_ecs_task_definition.app.arn
}
`))
	web, jobs := nodeOf(t, g, "aws_ecs_service.web"), nodeOf(t, g, "aws_ecs_service.jobs")
	server := mapsTo(t, web, "core/compute/server", "server-ecs")
	mapsTo(t, jobs, "core/compute/worker", "worker-ecs")
	image := container(propPath("task_definition"), "image")
	if !slices.ContainsFunc(server.Infra, func(p cloudimport.Placement) bool {
		return p.Key == "image" && slices.Equal(p.From, image)
	}) {
		t.Errorf("the server's row places %+v, want the image at %q", server.Infra, image)
	}
	if got := propAt(web.Body, image).valueOf(); !reflect.DeepEqual(got, cloudimport.Text("registry.example/app:1.4")) {
		t.Errorf("the server reads %#v at %q, want its task definition's image", got, image)
	}
	if got := nodeOf(t, g, "aws_ecs_task_definition.app").ReadIn; !reflect.DeepEqual(got,
		[]string{"aws_ecs_service.jobs", "aws_ecs_service.web"}) {
		t.Errorf("the task definition is read in %q, want each service", got)
	}
	if !slices.ContainsFunc(jobs.SaysIfMapped, func(s string) bool {
		return strings.Contains(s, "portMappings") && strings.Contains(s, "worker")
	}) {
		t.Errorf("the worker says %q, want the ports its task definition maps named", jobs.SaysIfMapped)
	}
	if slices.ContainsFunc(web.SaysIfMapped, func(s string) bool { return strings.Contains(s, "worker") }) {
		t.Errorf("the server says %q, which names it a worker", web.SaysIfMapped)
	}
}

// TestEcsServicesOfOneProductImageMapToTheProductOfTheirHost reads two Amazon
// ECS services running one task definition whose image names a repository
// that a server product names on server-ecs, a worker product on worker-ecs
// and another server product on server-cloud-run: the service registering its
// tasks with a load balancer maps to the product on server-ecs, the other to
// the product on worker-ecs, and neither to the product on Cloud Run.
func TestEcsServicesOfOneProductImageMapToTheProductOfTheirHost(t *testing.T) {
	g := related(t, filesOf("main.tf", `resource "aws_ecs_task_definition" "app" {
  family                = "app"
  container_definitions = jsonencode([{ name = "app", image = "langgenius/dify-api:1.4.0" }])
}

resource "aws_ecs_service" "web" {
  name            = "web"
  task_definition = aws_ecs_task_definition.app.arn

  load_balancer {
    target_group_arn = "arn:aws:elasticloadbalancing:eu-west-1:111122223333:targetgroup/web/1"
    container_name   = "app"
    container_port   = 5001
  }
}

resource "aws_ecs_service" "jobs" {
  name            = "jobs"
  task_definition = aws_ecs_task_definition.app.arn
}
`))
	table := Table()
	table.Images = []cloudimport.ImageRow{
		{Repository: "langgenius/dify-api", Component: "core/ai-agent/dify", Recipe: "dify-cloud-run",
			ImageKey: "image", Host: "server-cloud-run"},
		{Repository: "langgenius/dify-api", Component: "core/ai-agent/dify", Recipe: "dify-ecs", ImageKey: "image",
			Host: "server-ecs"},
		{Repository: "langgenius/dify-api", Component: "core/ai-agent/dify-worker", Recipe: "dify-worker-ecs",
			ImageKey: "image", Host: "worker-ecs"},
	}
	for id, want := range map[string]string{"aws_ecs_service.web": "dify-ecs", "aws_ecs_service.jobs": "dify-worker-ecs"} {
		n := nodeOf(t, g, id)
		row, _, ok := table.Resolve(n, &cloudimport.Graph{Nodes: []*cloudimport.Node{n}})
		if !ok || row.Recipe != want {
			t.Errorf("%s resolves to %s by %s (%v), want the Recipe %s", id, row.Component, row.Recipe, ok, want)
		}
	}
}

// TestContainerAppIngressDecides reads two container apps: the one taking
// ingress is a server, placing its main container's image and its ingress's
// target port, and the other a worker.
func TestContainerAppIngressDecides(t *testing.T) {
	g := related(t, filesOf("main.tf", `resource "azurerm_container_app" "web" {
  name                         = "web"
  resource_group_name          = "rg"
  container_app_environment_id = "env-id"
  revision_mode                = "Single"

  ingress {
    target_port      = 8080
    external_enabled = true
  }

  template {
    container {
      name   = "web"
      image  = "registry.example/web:2"
      cpu    = 0.5
      memory = "1Gi"
    }
  }
}

resource "azurerm_container_app" "queue" {
  name                         = "queue"
  resource_group_name          = "rg"
  container_app_environment_id = "env-id"
  revision_mode                = "Single"

  template {
    container {
      name   = "queue"
      image  = "registry.example/queue:2"
      cpu    = 0.5
      memory = "1Gi"
    }
  }
}
`))
	server := mapsTo(t, nodeOf(t, g, "azurerm_container_app.web"), "core/compute/server", "server-container-apps")
	mapsTo(t, nodeOf(t, g, "azurerm_container_app.queue"), "core/compute/worker", "worker-container-apps")
	for _, want := range []cloudimport.Placement{
		{From: propPath("template", "container", "image"), Key: "image"},
		{From: propPath("ingress", "target_port"), Key: "port"},
	} {
		if !slices.ContainsFunc(server.Infra, func(p cloudimport.Placement) bool { return reflect.DeepEqual(p, want) }) {
			t.Errorf("the server's row places %+v, want %+v among them", server.Infra, want)
		}
	}
}

// TestSqlServerRdsTakesItsEnginesAlone resolves an RDS instance of each SQL
// Server edition to sql-server-rds, an instance of another engine to that
// engine's Recipe, and one whose engine only begins as SQL Server's do to no
// row.
func TestSqlServerRdsTakesItsEnginesAlone(t *testing.T) {
	for _, engine := range []string{"sqlserver-ex", "sqlserver-web", "sqlserver-se", "sqlserver-ee"} {
		mapsTo(t, nodeWriting("aws_db_instance", cloudimport.FormRaw, "engine", engine), "core/datastore/sql-server",
			"sql-server-rds")
	}
	mapsTo(t, nodeWriting("aws_db_instance", cloudimport.FormRaw, "engine", "postgres"), "core/datastore/postgres",
		"postgres-rds")
	mapsTo(t, nodeWriting("aws_db_instance", cloudimport.FormRaw, "engine", "mysql"), "core/datastore/mysql",
		"mysql-rds")
	n := nodeWriting("aws_db_instance", cloudimport.FormRaw, "engine", "sqlserver")
	if row, _, ok := Table().Resolve(n, &cloudimport.Graph{Nodes: []*cloudimport.Node{n}}); ok {
		t.Errorf("an engine sqlserver resolves to %s, want no row", row.Recipe)
	}
}

// ruleCovers reports whether the type rule r rules every type the rule of
// typ, an exact type or a prefix ending in *, rules: its Type, regardless of
// case, or where it ends in *, the text before the * opening typ. It restates
// the core's matching of a type rule, as an independent check of the rules'
// order.
func ruleCovers(r cloudimport.TypeRule, typ string) bool {
	if prefix, wild := strings.CutSuffix(r.Type, "*"); wild {
		return prefix != "" && strings.HasPrefix(strings.ToLower(strings.TrimSuffix(typ, "*")), strings.ToLower(prefix))
	}
	return strings.EqualFold(r.Type, typ)
}

// misordered returns a line for each rule of rules a rule before it covers,
// which no node could then take, and for each key of rows a rule covers,
// whose row no node could then take.
func misordered(rules []cloudimport.TypeRule, rows []cloudimport.Row) []string {
	var out []string
	for i, r := range rules {
		for _, before := range rules[:i] {
			if ruleCovers(before, r.Type) {
				out = append(out, "the rule of "+r.Type+" follows the rule of "+before.Type+", which covers it")
			}
		}
	}
	for _, row := range rows {
		for _, r := range rules {
			if ruleCovers(r, row.Key) {
				out = append(out, "the rule of "+r.Type+" covers "+row.Key+", which a row of the table keys")
			}
		}
	}
	return out
}

// TestSubstrateTypes classes one resource of each family the type rules leave
// to the operator — the network, identity and access, a cluster or a virtual
// machine, a log group or workspace, a subnet group, a load balancer, scaling,
// an invoke permission, a DNS zone, an environment, a resource group or
// project, the API Management service — and of each they carry none of, on
// each provider, and requires a type no rule covers to be classed as any
// other is. Every rule is reached: an exact rule, and a longer prefix,
// precede a shorter prefix covering them, and no rule covers a type a row
// keys.
//
// 🔴 PLANTED DEFECT: a rule of aws_* written first covers every later AWS rule
// and every AWS row's key, and the order check names them.
func TestSubstrateTypes(t *testing.T) {
	cases := []struct {
		typ   string
		class cloudimport.Class
		says  string
	}{
		{"aws_vpc", cloudimport.ClassSubstrate, networkSays},
		{"aws_vpc_endpoint", cloudimport.ClassSubstrate, networkSays},
		{"aws_security_group_rule", cloudimport.ClassSubstrate, networkSays},
		{"azurerm_subnet_network_security_group_association", cloudimport.ClassSubstrate, networkSays},
		{"google_compute_subnetwork", cloudimport.ClassSubstrate, networkSays},
		{"aws_iam_role", cloudimport.ClassSubstrate, identitySays},
		{"azurerm_user_assigned_identity", cloudimport.ClassSubstrate, identitySays},
		{"google_service_account", cloudimport.ClassSubstrate, identitySays},
		{"google_project_iam_member", cloudimport.ClassSubstrate, identitySays},
		{"aws_eks_cluster", cloudimport.ClassSubstrate, hostSays},
		{"aws_instance", cloudimport.ClassSubstrate, hostSays},
		{"azurerm_kubernetes_cluster", cloudimport.ClassSubstrate, hostSays},
		{"azurerm_linux_virtual_machine_scale_set", cloudimport.ClassSubstrate, hostSays},
		{"google_container_cluster", cloudimport.ClassSubstrate, hostSays},
		{"google_compute_instance_template", cloudimport.ClassSubstrate, hostSays},
		{"aws_ecs_cluster", cloudimport.ClassSubstrate, clusterSays},
		{"aws_cloudwatch_log_group", cloudimport.ClassSubstrate, logSays},
		{"azurerm_log_analytics_workspace", cloudimport.ClassSubstrate, logSays},
		{"aws_db_subnet_group", cloudimport.ClassSubstrate, subnetGroupSays},
		{"aws_lb", cloudimport.ClassSubstrate, loadBalancerSays},
		{"aws_appautoscaling_policy", cloudimport.ClassSubstrate, scalingSays},
		{"aws_lambda_permission", cloudimport.ClassSubstrate, permissionSays},
		{"aws_route53_zone", cloudimport.ClassSubstrate, zoneSays},
		{"google_dns_managed_zone", cloudimport.ClassSubstrate, zoneSays},
		{"azurerm_container_app_environment", cloudimport.ClassSubstrate, environmentSays},
		{"azurerm_service_plan", cloudimport.ClassSubstrate, environmentSays},
		{"azurerm_resource_group", cloudimport.ClassSubstrate, resourceGroupSays},
		{"google_project_service", cloudimport.ClassSubstrate, resourceGroupSays},
		{"azurerm_api_management", cloudimport.ClassSubstrate, apiManagementSays},
		{"aws_lb_target_group", cloudimport.ClassNotCarried, targetGroupSays},
		{"aws_db_parameter_group", cloudimport.ClassNotCarried, parameterGroupSays},
		{"azurerm_cdn_frontdoor_origin", cloudimport.ClassNotCarried, frontDoorSays},
		{"azurerm_management_lock", cloudimport.ClassNotCarried, lockSays},
		{"azurerm_monitor_diagnostic_setting", cloudimport.ClassNotCarried, diagnosticsSays},
	}
	g := &cloudimport.Graph{}
	for _, c := range cases {
		g.Nodes = append(g.Nodes, &cloudimport.Node{ID: c.typ + ".this", Type: c.typ, Form: cloudimport.FormRaw})
	}
	g.Nodes = append(g.Nodes, &cloudimport.Node{ID: "aws_route53_record.www", Type: "aws_route53_record",
		Form: cloudimport.FormRaw, Body: []cloudimport.Prop{{Name: "type", Value: cloudimport.Text("A")}}})
	slices.SortFunc(g.Nodes, func(a, b *cloudimport.Node) int { return strings.Compare(a.ID, b.ID) })
	by, _ := classified(t, inputOf(t, ""), testFormat(), g)
	for _, c := range cases {
		cl := by[c.typ+".this"]
		if cl.Class != c.class || !strings.Contains(cl.Decision.Rationale, c.says) {
			t.Errorf("%s is classed %s (%q), want %s saying %q", c.typ, cl.Class, cl.Decision.Rationale, c.class,
				c.says)
		}
	}
	if cl := by["aws_route53_record.www"]; cl.Class != cloudimport.ClassMapped || cl.Row == nil ||
		cl.Row.Recipe != "dns-record-route-53" {
		t.Errorf("a Route 53 record is classed %s, want mapped to dns-record-route-53 by its row", cl.Class)
	}

	rows, err := Table().Rows()
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range misordered(typeRules, rows) {
		t.Errorf("%s: order the rules so an exact rule, and a longer prefix, come first, and no rule covers a "+
			"type a row keys", finding)
	}
	planted := append([]cloudimport.TypeRule{{Type: "aws_*", Class: cloudimport.ClassSubstrate}}, typeRules...)
	found := misordered(planted, rows)
	if !slices.ContainsFunc(found, func(f string) bool { return strings.Contains(f, "follows the rule of aws_*") }) ||
		!slices.ContainsFunc(found, func(f string) bool { return strings.Contains(f, "covers aws_db_instance") }) {
		t.Errorf("a rule of aws_* written first passes the order check: %v", found)
	}
}

// TestCloudRunEnvironmentOfOneAndOfTwoBlocks drafts a Cloud Run service
// setting its environment in one env block and in two: each block is an entry
// of the environment list, whether one block writes it as an object or two as
// a list, so the Release names each variable no connection delivers and never
// the list as one value, and a block reading another resource is wired as the
// instance's connection and named nowhere.
func TestCloudRunEnvironmentOfOneAndOfTwoBlocks(t *testing.T) {
	service := func(envs string) string {
		return "resource \"google_redis_instance\" \"cache\" {\n  name           = \"cache\"\n" +
			"  memory_size_gb = 1\n}\n\nresource \"google_cloud_run_v2_service\" \"api\" {\n  name     = \"api\"\n" +
			"  location = \"europe-west1\"\n\n  template {\n    containers {\n      image = \"registry.example/api:1\"\n" +
			envs + "    }\n  }\n}\n"
	}
	env := func(name, value string) string {
		return "\n      env {\n        name  = \"" + name + "\"\n        value = " + value + "\n      }\n"
	}
	for _, c := range []struct {
		name, envs     string
		named, unnamed []string
	}{
		{"one block", env("MODE", `"prod"`), []string{"MODE"}, nil},
		{"two blocks", env("MODE", `"prod"`) + env("LEVEL", `"debug"`), []string{"MODE", "LEVEL"}, nil},
		{"one block reading another resource", env("REDIS_HOST", "google_redis_instance.cache.host"), nil,
			[]string{"REDIS_HOST"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := related(t, filesOf("main.tf", service(c.envs)))
			in, f := inputOf(t, ""), testFormat()
			_, cls := classified(t, in, f, g)
			aggregate, diags := cloudimport.Aggregate(in, f, g, cls)
			_, more := cloudimport.Release(in, f, g, cls, aggregate)
			diags = append(diags, more...)
			for _, d := range diags {
				if strings.Contains(d.Message, "as one value") {
					t.Errorf("the environment is reported as one value: %s", d.Message)
				}
			}
			says := func(variable string) bool {
				return slices.ContainsFunc(diags, func(d aggrega.Diagnostic) bool {
					return d.Code == string(cloudimport.CodeValueNotCarried) &&
						strings.Contains(d.Message, "sets the variable "+variable+" in the environment")
				})
			}
			for _, v := range c.named {
				if !says(v) {
					t.Errorf("the variable %s is not named as one no connection delivers: %+v", v, diags)
				}
			}
			for _, v := range c.unnamed {
				if says(v) {
					t.Errorf("the variable %s, read from another resource, is named as one no connection delivers", v)
				}
			}
		})
	}
}
