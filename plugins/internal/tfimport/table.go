// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
)

// propPath is a property or attribute path, its segments given in order: a
// nested block a resource writes once is a segment of its type, and one of
// several blocks of a type is followed by a segment of its index, as an
// expression's own list keeps its index.
func propPath(segs ...string) []string { return segs }

// dotted is the path its segments joined by dots write.
func dotted(path string) []string { return strings.Split(path, ".") }

// overrides returns the instance key of the infra.overrides key key.
func overrides(key string) []string {
	return propPath("infra", "overrides", key)
}

// The predicates the Whens below test: an Amazon ECS service registering its
// tasks with a load balancer, a container app taking ingress, an Azure OpenAI
// account an azurerm_cognitive_deployment reads in place of its reference,
// the model it serves, and the engine of an RDS instance running SQL Server,
// of any edition.
var (
	loadBalancer   = cloudimport.Pred{Path: propPath("load_balancer"), Op: cloudimport.OpPresent}
	noLoadBalancer = cloudimport.Pred{Path: propPath("load_balancer"), Op: cloudimport.OpAbsent}
	ingress        = cloudimport.Pred{Path: propPath("ingress"), Op: cloudimport.OpPresent}
	noIngress      = cloudimport.Pred{Path: propPath("ingress"), Op: cloudimport.OpAbsent}
	openAIAccount  = cloudimport.Pred{Path: propPath("cognitive_account_id", "kind"), Op: cloudimport.OpEquals,
		Value: "OpenAI"}
	embeddingModel = cloudimport.Pred{Path: propPath("model", "name"), Op: cloudimport.OpContains, Value: "embedding"}
	chatModel      = cloudimport.Pred{Path: propPath("model", "name"), Op: cloudimport.OpLacks, Value: "embedding"}
	sqlServer      = cloudimport.Pred{Path: propPath("engine"), Op: cloudimport.OpPrefix, Value: "sqlserver-"}
)

// recipeWhens are the Whens written by hand for the generated rows of the
// Recipes whose text gives one key and no When telling their resources apart:
// the generator writes, of each Recipe named, one row for each When listed,
// its text's When followed by that one. The server and the worker on Amazon
// ECS render one shared body, so a service is a server where it registers its
// tasks with a load balancer and a worker where it does not; the server and
// the worker on Container Apps likewise, an app being a server where it takes
// ingress; and the chat and the embedding model on Azure OpenAI write one
// body, an azurerm_cognitive_deployment serving an embedding model where its
// model's name says so, each reading an account of kind OpenAI.
var recipeWhens = map[string][][]cloudimport.Pred{
	"server-ecs":             {{loadBalancer}},
	"worker-ecs":             {{noLoadBalancer}},
	"server-container-apps":  {{ingress}},
	"worker-container-apps":  {{noIngress}},
	"azure-openai":           {{openAIAccount, chatModel}},
	"azure-openai-embedding": {{openAIAccount, embeddingModel}},
}

// container returns the path of the main container's member member of the
// task definition whose attributes begin at the path at: the first item of
// its container definitions, which a task definition writes as an encoded
// list, and the one item the reader keeps of several ([mainContainer]).
func container(at []string, member ...string) []string {
	return slices.Concat(at, propPath("container_definitions", "0"), member)
}

// ecsRow returns the hand row merged into the generated row of the Amazon ECS
// resource keyed key and of the When given, whose task definition's
// attributes begin at the path at: its main container's image and
// environment, and for a service its count of tasks and, where port is set,
// the port its main container maps.
func ecsRow(key string, when []cloudimport.Pred, at []string, service, port bool) cloudimport.Row {
	r := cloudimport.Row{Key: key, When: when,
		Infra: []cloudimport.Placement{{From: container(at, "image"), Key: "image"}},
		Env:   &cloudimport.EnvList{Path: container(at, "environment"), Name: "name", Value: "value"},
	}
	if service {
		r.Infra = append(r.Infra, cloudimport.Placement{From: propPath("desired_count"), Key: "replicas"})
	}
	if port {
		r.Infra = append(r.Infra, cloudimport.Placement{From: container(at, "portMappings", "0", "containerPort"),
			Key: "port"})
	}
	return r
}

// containerRow returns the hand row merged into the generated row of a
// compute resource keyed key and of the When given, whose main container's
// arguments begin at the path at: the image it runs, its environment, and
// where portAt is set, the port it serves at that path.
func containerRow(key string, when []cloudimport.Pred, at []string, portAt []string) cloudimport.Row {
	r := cloudimport.Row{Key: key, When: when,
		Infra: []cloudimport.Placement{{From: slices.Concat(at, propPath("image")), Key: "image"}},
		Env:   &cloudimport.EnvList{Path: slices.Concat(at, propPath("env")), Name: "name", Value: "value"},
	}
	if portAt != nil {
		r.Infra = append(r.Infra, cloudimport.Placement{From: portAt, Key: "port"})
	}
	return r
}

// withCustomDomain returns r, the hand row of a container app, folding the
// custom domain bound to the app as not carried: the Recipe binds one only
// where the instance takes core/public-ingress with infra.host, reading the
// host and the certificate from the attachment.
func withCustomDomain(r cloudimport.Row) cloudimport.Row {
	r.Folds = append(r.Folds, carriesNone("azurerm_container_app_custom_domain", "the Recipe binds a custom "+
		"domain to the app only where the instance takes core/public-ingress with infra.host, reading the host "+
		"and the certificate from the attachment, so the domain is not carried: where the app serves the host, "+
		"attach core/public-ingress to the instance in the Aggregate with the host as its infra.host"))
	return r
}

// oneOf returns the folds of the child type typ, one for each pair given,
// each writing the attribute of the child the pair reads under the instance
// key it names, the first taking one child, the first by ID: the Recipe
// writes one resource of the child's type, so each child would write the
// same keys, and each other child is reported not carried, naming the one
// written.
func oneOf(typ string, pairs ...[2][]string) []cloudimport.Fold {
	var out []cloudimport.Fold
	for i, p := range pairs {
		out = append(out, cloudimport.Fold{Type: typ, Key: p[1], From: p[0], One: i == 0})
	}
	return out
}

// at pairs the path a fold reads a child at with the instance key it writes
// it under.
func at(from, key []string) [2][]string { return [2][]string{from, key} }

// carriesNone is the fold of a child type no Recipe takes, and why.
func carriesNone(typ, why string) cloudimport.Fold {
	return cloudimport.Fold{Type: typ, NotCarried: why}
}

// The labels of the Components the rows written whole below name, as the hub
// holds them: each Component's labels but its category.
var (
	managedResource = map[string]string{
		"component.aggrega.ai/type":               "resource",
		"component.aggrega.ai/hosting":            "managed",
		"component.aggrega.ai/upstream-licensing": "proprietary",
	}
	managedServer = map[string]string{
		"component.aggrega.ai/type":               "stateful-server",
		"component.aggrega.ai/hosting":            "managed",
		"component.aggrega.ai/upstream-licensing": "proprietary",
	}
)

// dnsRecordRow returns the row of an Azure DNS record set of the record type
// whose resource type is typ: the Recipe writes the one record set of the
// type its values name, so a record set of each type is a row of its own,
// and where records is set the record set's records are read as the
// Component's.
func dnsRecordRow(typ string, records bool) cloudimport.Row {
	r := cloudimport.Row{
		Key: typ, Component: "core/network/dns-record", Category: "network", Recipe: "dns-record-azure-dns",
		Traits: managedResource, Form: cloudimport.FormRaw,
		Values: []cloudimport.Placement{{From: propPath("ttl"), Key: "ttl", Conv: "integer"}},
		Overrides: []cloudimport.Placement{
			{From: propPath("zone_name"), Key: "zone_name"},
			{From: propPath("resource_group_name"), Key: "resource_group_name"},
			{From: propPath("tags"), Key: "tags"},
		},
		Provides: []cloudimport.Placement{{From: propPath("fqdn"), Key: "host"}},
		Requires: []cloudimport.Requirement{
			{Key: "values.name", Type: "string"},
			{Key: "values.type", Type: "string"},
			{Key: "values.records", Type: "array"},
		},
	}
	if records {
		r.Values = append(r.Values, cloudimport.Placement{From: propPath("records"), Key: "records"})
	}
	return r
}

// bucketRegion, functionImage and backendAuthentication say what the infra
// keys the Recipes of an S3 bucket, a Lambda function and an API Management
// API require are, where a configuration gives none: a bucket's AWS Region,
// which a configuration states in its provider configuration and never on the
// bucket; a function's container image, which a function run from a .zip
// package names none of; and how the gateway authenticates to the model API
// its backend serves, which an API states nowhere.
const (
	backendAuthentication = "how the gateway authenticates to the model API at infra.backend_url — " +
		"managed_identity, provider_key with the provider_key slot attached, or none — which the Recipe requires " +
		"and an API Management API states nowhere"
	bucketRegion = "the AWS Region the configuration's provider deploys the bucket to, which the Recipe holds " +
		"the bucket to and the bucket never states"
	functionImage = "the container image in Amazon ECR the function runs, which the Recipe requires and the " +
		"source names none of"
)

// handRows are the mapping table's rows written by hand, each keyed like a
// generated row: a row of a generated row's key and When merges into it,
// a generated row or a row derived for a resource type ([rawForms]), and any
// other stands beside the generated rows, written whole. A fold writing a
// child's attributes takes one child, as oneOf says.
var handRows = []cloudimport.Row{
	ecsRow("aws_ecs_service", []cloudimport.Pred{loadBalancer}, propPath("task_definition"), true, true),
	ecsRow("aws_ecs_service", []cloudimport.Pred{noLoadBalancer}, propPath("task_definition"), true, false),
	func() cloudimport.Row {
		r := ecsRow("aws_ecs_task_definition", nil, nil, false, false)
		network := propPath("target", "ecs_parameters", "network_configuration")
		r.Folds = oneOf("aws_scheduler_schedule",
			at(propPath("schedule_expression_timezone"), overrides("schedule_expression_timezone")),
			at(propPath("target", "arn"), overrides("cluster")),
			at(propPath("target", "role_arn"), overrides("scheduler_role_arn")),
			at(slices.Concat(network, propPath("subnets")), overrides("subnet_ids")),
			at(slices.Concat(network, propPath("security_groups")), overrides("vpc_security_groups")),
			at(slices.Concat(network, propPath("assign_public_ip")), overrides("assign_public_ip")),
		)
		return r
	}(),
	withCustomDomain(containerRow("azurerm_container_app", []cloudimport.Pred{ingress},
		propPath("template", "container"), propPath("ingress", "target_port"))),
	withCustomDomain(containerRow("azurerm_container_app", []cloudimport.Pred{noIngress},
		propPath("template", "container"), nil)),
	containerRow("azurerm_container_app_job", nil, propPath("template", "container"), nil),
	func() cloudimport.Row {
		r := containerRow("google_cloud_run_v2_service", nil, propPath("template", "containers"),
			propPath("template", "containers", "ports", "container_port"))
		r.Folds = []cloudimport.Fold{carriesNone("google_cloud_run_v2_service_iam_member", "the Recipe binds a "+
			"role on the service only where the instance takes core/public-ingress, binding the Cloud Run Invoker "+
			"role to everyone, and the FeatureRecipe realizing it fronts the service with a load balancer the "+
			"configuration does not declare, so the binding is not carried: where the service is public, attach "+
			"core/public-ingress to the instance in the Aggregate")}
		return r
	}(),
	containerRow("google_cloud_run_v2_worker_pool", nil, propPath("template", "containers"), nil),
	func() cloudimport.Row {
		r := containerRow("google_cloud_run_v2_job", nil, propPath("template", "template", "containers"), nil)
		r.Folds = oneOf("google_cloud_scheduler_job", at(propPath("time_zone"), overrides("time_zone")))
		return r
	}(),
	openAIRow(chatModel),
	openAIRow(embeddingModel),
	{
		Key: "google_vertex_ai_index_endpoint_deployed_index",
		Overrides: []cloudimport.Placement{
			{From: propPath("index", "metadata", "config", "shard_size"), Key: "shard_size"},
			{From: propPath("index", "metadata", "contents_delta_uri"), Key: "contents_delta_uri"},
		},
		Supersedes: map[string]string{
			"Overrides.shard_size": "the Recipe's header names the index's own path, which the deployed index " +
				"reads beneath index, in place of its reference to the index",
			"Overrides.contents_delta_uri": "the Recipe's header names the index's own path, which the deployed " +
				"index reads beneath index, in place of its reference to the index",
		},
	},
	{
		Key:     "aws_mq_broker",
		When:    []cloudimport.Pred{{Path: propPath("engine_type"), Op: cloudimport.OpEquals, Value: "RabbitMQ"}},
		Secrets: []cloudimport.Placement{{From: propPath("user", "password"), Key: "password"}},
	},

	// The rows merged into the generated rows of the Recipes writing, beside
	// the resource their provides read, a child a parent link reads as part
	// of it: what the generator does not read of them.
	{
		Key:   "azurerm_mysql_flexible_server",
		Infra: []cloudimport.Placement{{From: propPath("storage", "size_gb"), Key: "storage.size", Conv: "unit:Gi"}},
		Overrides: []cloudimport.Placement{
			{From: propPath("resource_group_name"), Key: "resource_group_name"},
			{From: propPath("tags"), Key: "tags"},
		},
		Secrets: []cloudimport.Placement{{From: propPath("administrator_password"), Key: "root_password"}},
		Folds: slices.Concat(
			oneOf("azurerm_mysql_flexible_database",
				at(propPath("name"), propPath("values", "database")),
				at(propPath("charset"), propPath("values", "charset")),
				at(propPath("collation"), propPath("values", "collation"))),
			[]cloudimport.Fold{
				carriesNone("azurerm_mysql_flexible_server_configuration", "the Recipe writes the server's "+
					"parameters from the map infra.overrides.server_configuration, which a parameter of its own "+
					"does not fill, so set each parameter there in the Release"),
				carriesNone("azurerm_mysql_flexible_server_firewall_rule", "the Recipe writes a server reached "+
					"through the delegated subnet alone, with public access turned off, so it takes no firewall "+
					"rule"),
			}),
	},
	{
		Key: "azurerm_mssql_managed_instance",
		Values: []cloudimport.Placement{
			{From: propPath("administrator_login"), Key: "user", Conv: "string"},
			{From: propPath("collation"), Key: "collation", Conv: "string"},
		},
		Infra: []cloudimport.Placement{{From: propPath("storage_size_in_gb"), Key: "storage.size", Conv: "unit:Gi"}},
		Overrides: []cloudimport.Placement{
			{From: propPath("resource_group_name"), Key: "resource_group_name"},
			{From: propPath("tags"), Key: "tags"},
		},
		Secrets: []cloudimport.Placement{{From: propPath("administrator_login_password"), Key: "password"}},
		Folds:   oneOf("azurerm_mssql_managed_database", at(propPath("name"), propPath("values", "database"))),
	},
	{
		Key:       "aws_bedrock_guardrail",
		Overrides: []cloudimport.Placement{{From: propPath("tags"), Key: "tags"}},
		Folds: []cloudimport.Fold{
			carriesNone("aws_bedrock_guardrail_version", "the Recipe publishes a version of its own guardrail, "+
				"which the instance's guardrail_version provides"),
		},
	},
	{
		Key:       "aws_bedrockagent_knowledge_base",
		Overrides: []cloudimport.Placement{{From: propPath("tags"), Key: "tags"}},
		Folds: oneOf("aws_bedrockagent_data_source",
			at(dotted("data_source_configuration.s3_configuration.bucket_arn"), overrides("bucket_arn")),
			at(dotted("data_source_configuration.s3_configuration.inclusion_prefixes"), overrides("inclusion_prefixes"))),
	},
	{
		Key: "aws_cognito_user_pool",
		Overrides: []cloudimport.Placement{
			{From: propPath("user_pool_tier"), Key: "user_pool_tier"},
			{From: propPath("tags"), Key: "tags"},
		},
		Folds: oneOf("aws_cognito_user_pool_client",
			at(propPath("explicit_auth_flows"), propPath("values", "explicit_auth_flows"))),
		Supersedes: map[string]string{
			"Overrides.user_pool_tier": "the Recipe's header names the path after the resource's type, " +
				"aws_cognito_user_pool.user_pool_tier, where the resource writes user_pool_tier at its own top level",
		},
	},
	{
		Key: "google_firestore_database",
		Overrides: []cloudimport.Placement{
			{From: propPath("project"), Key: "project_id"},
			{From: propPath("delete_protection_state"), Key: "deletion_protection",
				Conv: "map:DELETE_PROTECTION_ENABLED=true,DELETE_PROTECTION_DISABLED=false"},
		},
		Folds: []cloudimport.Fold{
			carriesNone("google_firestore_backup_schedule", "the Recipe writes the database's backup schedule from "+
				"the core/backup attachment of the instance, so attach core/backup to it in the Aggregate"),
		},
		Supersedes: map[string]string{
			"Overrides.deletion_protection": "the resource writes DELETE_PROTECTION_ENABLED or " +
				"DELETE_PROTECTION_DISABLED, which the Recipe's boolean deletion_protection reads through the map",
		},
	},
	{
		Key: "awscc_lex_bot",
		Overrides: []cloudimport.Placement{
			{From: propPath("role_arn"), Key: "role_arn"},
			{From: propPath("bot_tags"), Key: "tags"},
		},
		Folds: []cloudimport.Fold{
			carriesNone("awscc_lex_bot_version", "the Recipe publishes a version of its own bot"),
			carriesNone("awscc_lex_bot_alias", "the Recipe writes its own alias of that version, whose ID the "+
				"instance's bot_alias_id provides"),
		},
	},

	// The rows written whole, keyed by the resource the Recipe's provides read,
	// the others it writes folded into it.
	{
		Key: "aws_db_instance", When: []cloudimport.Pred{sqlServer},
		Component: "core/datastore/sql-server", Category: "datastore", Recipe: "sql-server-rds",
		Traits: managedServer, Form: cloudimport.FormRaw,
		Values: []cloudimport.Placement{
			{From: propPath("username"), Key: "user", Conv: "string"},
			{From: propPath("character_set_name"), Key: "collation", Conv: "string"},
		},
		Infra: []cloudimport.Placement{
			{From: propPath("port"), Key: "port"},
			{From: propPath("allocated_storage"), Key: "storage.size", Conv: "unit:Gi"},
		},
		Overrides: []cloudimport.Placement{
			{From: propPath("engine"), Key: "engine"},
			{From: propPath("license_model"), Key: "license_model"},
			{From: propPath("instance_class"), Key: "instance_class"},
			{From: propPath("multi_az"), Key: "multi_az"},
			{From: propPath("db_subnet_group_name"), Key: "subnet_group"},
			{From: propPath("parameter_group_name"), Key: "parameter_group"},
			{From: propPath("vpc_security_group_ids"), Key: "vpc_security_groups"},
			{From: propPath("kms_key_id"), Key: "kms_key_id"},
			{From: propPath("deletion_protection"), Key: "deletion_protection"},
			{From: propPath("tags"), Key: "tags"},
		},
		Provides: []cloudimport.Placement{{From: propPath("address"), Key: "host"}},
	},
	{
		Key:       "aws_apigatewayv2_api",
		When:      []cloudimport.Pred{{Path: propPath("protocol_type"), Op: cloudimport.OpEquals, Value: "HTTP"}},
		Component: "core/gateway/amazon-api-gateway", Category: "gateway", Recipe: "amazon-api-gateway",
		Traits: managedResource, Form: cloudimport.FormRaw,
		Overrides: []cloudimport.Placement{{From: propPath("tags"), Key: "tags"}},
		Provides:  []cloudimport.Placement{{From: propPath("api_endpoint"), Key: "endpoint"}},
		Folds: slices.Concat(
			oneOf("aws_apigatewayv2_integration",
				at(propPath("connection_id"), overrides("connection_id")),
				at(propPath("integration_uri"), overrides("integration_uri"))),
			[]cloudimport.Fold{
				carriesNone("aws_apigatewayv2_route", "the Recipe writes the API's one default route, forwarding "+
					"every request to its integration"),
				carriesNone("aws_apigatewayv2_stage", "the Recipe writes the API's one default stage, deploying "+
					"each change"),
				carriesNone("aws_apigatewayv2_api_mapping", "the Recipe maps its API to the custom domain "+
					"infra.overrides.host names, which the Release sets"),
			}),
	},
	{
		Key: "azurerm_api_management_api", Component: "core/gateway/azure-api-management", Category: "gateway",
		Recipe: "azure-api-management", Form: cloudimport.FormRaw,
		Traits: map[string]string{
			"component.aggrega.ai/type":               "resource",
			"component.aggrega.ai/hosting":            "mixed",
			"component.aggrega.ai/upstream-licensing": "proprietary",
			"gateway.aggrega.ai/intelligence":         "semantic",
			"dataplane.aggrega.ai/period-budget":      "tokens",
		},
		Infra: []cloudimport.Placement{
			{From: propPath("api_management_name"), Key: "api_management_name"},
			{From: propPath("path"), Key: "api_path"},
			{From: propPath("resource_group_name"), Key: "resource_group_name"},
			{From: propPath("service_url"), Key: "backend_url"},
		},
		Folds: []cloudimport.Fold{
			carriesNone("azurerm_api_management_api_operation", "the Recipe writes the API's one chat completions "+
				"operation, which forwards to the model the Component names"),
			carriesNone("azurerm_api_management_api_policy", "the Recipe writes the API's policy from the Features "+
				"attached to the instance"),
		},
		Requires: []cloudimport.Requirement{
			{Key: "values.model", Type: "string"},
			{Key: "infra.backend_authentication", Why: backendAuthentication},
		},
	},
	{
		Key: "azurerm_cdn_frontdoor_profile", Component: "core/network/azure-front-door", Category: "network",
		Recipe: "azure-front-door", Traits: managedResource, Form: cloudimport.FormRaw,
		Overrides: []cloudimport.Placement{
			{From: propPath("resource_group_name"), Key: "resource_group_name"},
			{From: propPath("sku_name"), Key: "sku_name"},
			{From: propPath("tags"), Key: "tags"},
		},
		Provides: []cloudimport.Placement{{From: propPath("host_name"), Key: "host"}},
		Folds: []cloudimport.Fold{
			{Type: "azurerm_cdn_frontdoor_endpoint", Instances: true},
			carriesNone("azurerm_cdn_frontdoor_route", "the Recipe writes its endpoint's one route, forwarding every "+
				"request to the host the Aggregate's upstream connection publishes"),
		},
	},
	dnsRecordRow("azurerm_dns_a_record", true),
	dnsRecordRow("azurerm_dns_aaaa_record", true),
	dnsRecordRow("azurerm_dns_cname_record", false),
	dnsRecordRow("azurerm_dns_ns_record", true),
	dnsRecordRow("azurerm_dns_ptr_record", true),
	dnsRecordRow("azurerm_dns_mx_record", false),
	dnsRecordRow("azurerm_dns_srv_record", false),
	dnsRecordRow("azurerm_dns_caa_record", false),
	dnsRecordRow("azurerm_dns_txt_record", false),

	// The rows merged into the rows of the module forms, which the rows of
	// their raw forms are derived from, and those merged into the rows derived.
	{
		Key:     "Azure/avm-res-dbforpostgresql-flexibleserver/azurerm",
		Secrets: []cloudimport.Placement{{From: propPath("administrator_password"), Key: "password"}},
	},
	{
		Key: "azurerm_postgresql_flexible_server",
		Folds: []cloudimport.Fold{
			{Type: "azurerm_postgresql_flexible_server_database", Key: propPath("values", "database"),
				From: propPath("name"), One: true},
			carriesNone("azurerm_postgresql_flexible_server_configuration", "the Recipe writes the server's "+
				"parameters from the map infra.overrides.server_configuration, which a parameter of its own does "+
				"not fill, so set each parameter there in the Release"),
			carriesNone("azurerm_postgresql_flexible_server_firewall_rule", "the Recipe writes a server reached "+
				"through the delegated subnet alone, so it takes no firewall rule"),
		},
	},
	{
		Key:     "Azure/avm-res-documentdb-mongocluster/azurerm",
		Secrets: []cloudimport.Placement{{From: propPath("administrator_login_password"), Key: "password"}},
	},
	{
		Key:     "Azure/avm-res-sql-server/azurerm",
		Secrets: []cloudimport.Placement{{From: propPath("administrator_login_password"), Key: "password"}},
	},
	{
		Key:   "azurerm_mssql_server",
		Folds: oneOf("azurerm_mssql_database", at(propPath("name"), propPath("values", "database"))),
	},
	{
		Key:     "GoogleCloudPlatform/alloy-db/google",
		Secrets: []cloudimport.Placement{{From: propPath("cluster_initial_user", "password"), Key: "password"}},
	},
	{
		Key: "google_alloydb_cluster",
		Folds: oneOf("google_alloydb_instance",
			at(propPath("gce_zone"), overrides("zone")),
			at(propPath("database_flags"), overrides("database_flags"))),
	},
	{
		Key:     "terraform-aws-modules/elasticache/aws",
		When:    []cloudimport.Pred{{Path: propPath("engine"), Op: cloudimport.OpEquals, Value: "redis"}},
		Secrets: []cloudimport.Placement{{From: propPath("auth_token"), Key: "password"}},
	},
	{
		Key:     "terraform-aws-modules/elasticache/aws",
		When:    []cloudimport.Pred{{Path: propPath("engine"), Op: cloudimport.OpEquals, Value: "valkey"}},
		Secrets: []cloudimport.Placement{{From: propPath("auth_token"), Key: "password"}},
	},
	{
		Key:      "terraform-aws-modules/s3-bucket/aws",
		Requires: []cloudimport.Requirement{{Key: "infra.region", Why: bucketRegion}},
	},
	{
		Key: "aws_s3_bucket",
		Folds: []cloudimport.Fold{
			{Type: "aws_s3_bucket_policy", Key: overrides("policy"), From: propPath("policy"), One: true},
			carriesNone("aws_s3_bucket_versioning", "the Recipe writes the bucket's versioning itself"),
			carriesNone("aws_s3_bucket_public_access_block", "the Recipe blocks every form of public access to "+
				"the bucket itself"),
			carriesNone("aws_s3_bucket_server_side_encryption_configuration", "the Recipe keeps the bucket's "+
				"default encryption, which S3 applies to every object"),
			carriesNone("aws_s3_bucket_ownership_controls", "the Recipe keeps the bucket's default object "+
				"ownership, the bucket owner enforced"),
			carriesNone("aws_s3_bucket_lifecycle_configuration", "the Recipe writes no lifecycle rule, so apply "+
				"one to the deployed bucket outside the draft"),
		},
	},
	{
		Key:      "terraform-aws-modules/lambda/aws",
		Env:      &cloudimport.EnvList{Path: propPath("environment_variables")},
		Requires: []cloudimport.Requirement{{Key: "infra.image", Why: functionImage}},
	},
	{
		Key: "aws_lambda_function",
		Folds: oneOf("aws_lambda_provisioned_concurrency_config",
			at(propPath("provisioned_concurrent_executions"), propPath("infra", "min_replicas"))),
	},
	auroraInstances("aurora-postgresql"),
	auroraInstances("aurora-mysql"),
	sqlInstance("POSTGRES_"),
	sqlInstance("MYSQL_"),
	sqlInstance("SQLSERVER_"),
	{
		Key: "google_storage_bucket",
		Values: []cloudimport.Placement{
			{From: propPath("name"), Key: "bucket", Conv: "string"},
		},
		Infra: []cloudimport.Placement{
			{From: propPath("location"), Key: "location"},
			{From: propPath("storage_class"), Key: "storage_class"},
			{From: propPath("versioning", "enabled"), Key: "versioning"},
		},
	},
	{
		Key: "google_kms_key_ring",
		Folds: oneOf("google_kms_crypto_key",
			at(propPath("purpose"), propPath("values", "purpose")),
			at(propPath("version_template", "algorithm"), propPath("values", "algorithm"))),
	},
}

// openAIRow returns the hand row merged into the generated row of an
// azurerm_cognitive_deployment serving the model the predicate given tests
// for: the account it reads in place of its reference is the instance's own,
// so its resource group, location, subdomain and network access are the
// instance's overrides, beside its model version, its type and capacity and
// how its model version is upgraded; and its name is the model a consumer
// addresses.
func openAIRow(model cloudimport.Pred) cloudimport.Row {
	account := func(attr string) []string { return propPath("cognitive_account_id", attr) }
	return cloudimport.Row{Key: "azurerm_cognitive_deployment", When: []cloudimport.Pred{openAIAccount, model},
		Overrides: []cloudimport.Placement{
			{From: account("resource_group_name"), Key: "resource_group_name"},
			{From: account("location"), Key: "location"},
			{From: account("custom_subdomain_name"), Key: "custom_subdomain_name"},
			{From: account("public_network_access_enabled"), Key: "public_network_access_enabled"},
			{From: propPath("model", "version"), Key: "model_version"},
			{From: propPath("sku", "name"), Key: "sku_name"},
			{From: propPath("sku", "capacity"), Key: "sku_capacity"},
			{From: propPath("version_upgrade_option"), Key: "version_upgrade_option"},
		},
		Provides: []cloudimport.Placement{{From: propPath("name"), Key: "model"}},
	}
}

// auroraInstances returns the hand row merged into the row derived for an
// Aurora cluster of the engine given: the instance class its first instance
// runs, which the Recipe gives every instance it writes.
func auroraInstances(engine string) cloudimport.Row {
	return cloudimport.Row{Key: "aws_rds_cluster",
		When:  []cloudimport.Pred{{Path: propPath("engine"), Op: cloudimport.OpEquals, Value: engine}},
		Folds: oneOf("aws_rds_cluster_instance", at(propPath("instance_class"), overrides("instance_class"))),
	}
}

// sqlInstance returns the hand row merged into the row derived for a Cloud
// SQL instance of the database version prefix given: the name of its
// database and of its user, each written as the Component's.
func sqlInstance(prefix string) cloudimport.Row {
	return cloudimport.Row{Key: "google_sql_database_instance", When: []cloudimport.Pred{databaseVersion(prefix)},
		Folds: slices.Concat(
			oneOf("google_sql_database", at(propPath("name"), propPath("values", "database"))),
			oneOf("google_sql_user", at(propPath("name"), propPath("values", "user"))),
		),
	}
}

// databaseVersion is the predicate a Cloud SQL instance of the database
// engine the prefix given names meets.
func databaseVersion(prefix string) cloudimport.Pred {
	return cloudimport.Pred{Path: propPath("database_version"), Op: cloudimport.OpPrefix, Value: prefix}
}

// rawForm is a resource type whose resource a published module, which a row
// of the module form keys, deploys as its own: the row derived for Raw maps a
// resource of that type as the module row maps a call of the module — its
// Component, its Recipe, its labels and its requirements — each of its
// placements, its When and its environment list read through Equivalences,
// the resource's path each module parameter or output reads, and dropped
// where none covers it, its When followed by When.
type rawForm struct {
	Raw, Module  string
	ModuleWhen   []cloudimport.Pred
	When         []cloudimport.Pred
	Equivalences []cloudimport.Equivalence
}

// eq is one equivalence of a resource's path, its segments joined by dots,
// and a module parameter's or output's path.
func eq(raw, module string) cloudimport.Equivalence {
	return cloudimport.Equivalence{Raw: dotted(raw), Module: dotted(module)}
}

// alike are the equivalences of paths a resource and a module write alike.
func alike(paths ...string) []cloudimport.Equivalence {
	out := make([]cloudimport.Equivalence, len(paths))
	for i, p := range paths {
		out[i] = eq(p, p)
	}
	return out
}

// engineIs is the When of a module row the engine given keys.
func engineIs(engine string) []cloudimport.Pred {
	return []cloudimport.Pred{{Path: propPath("engine"), Op: cloudimport.OpEquals, Value: engine}}
}

// The equivalences several raw forms share: an RDS or Aurora database's, an
// ElastiCache cluster's, an Azure resource's placement and a Cloud SQL
// instance's.
var (
	auroraEqs = slices.Concat(alike("database_name", "master_username", "engine", "engine_version", "port",
		"db_subnet_group_name", "vpc_security_group_ids", "kms_key_id", "deletion_protection", "tags",
		"master_password_wo"), []cloudimport.Equivalence{eq("endpoint", "cluster_endpoint")})
	cacheEqs = alike("engine", "port", "transit_encryption_enabled", "subnet_group_name", "security_group_ids",
		"node_type", "auth_token")
	azurePlaced = alike("resource_group_name", "location", "tags")
	sqlEqs      = []cloudimport.Equivalence{
		eq("project", "project_id"), eq("region", "region"),
		eq("settings.ip_configuration.private_network", "ip_configuration.private_network"),
		eq("settings.ip_configuration.allocated_ip_range", "ip_configuration.allocated_ip_range"),
		eq("settings.tier", "tier"), eq("settings.edition", "edition"),
		eq("settings.database_flags", "database_flags"), eq("deletion_protection", "deletion_protection"),
		eq("settings.user_labels", "user_labels"), eq("encryption_key_name", "encryption_key_name"),
		eq("settings.location_preference.zone", "zone"),
		eq("private_ip_address", "private_ip_address"), eq("private_ip_address", "private_address"),
	}
)

// rawForms are the resource types a published module of a row deploys as its
// own, read from each module at the version its Recipe sources: the AWS,
// Azure and Google Cloud modules of the catalog's Recipes. An Azure Verified
// Module that deploys its resource through the AzAPI provider maps the azurerm
// resource of the same Azure resource type, whose arguments it writes under
// the same names.
var rawForms = []rawForm{
	{Raw: "aws_rds_cluster", Module: "terraform-aws-modules/rds-aurora/aws", ModuleWhen: engineIs("aurora-postgresql"),
		Equivalences: auroraEqs},
	{Raw: "aws_rds_cluster", Module: "terraform-aws-modules/rds-aurora/aws", ModuleWhen: engineIs("aurora-mysql"),
		Equivalences: auroraEqs},
	{Raw: "aws_elasticache_replication_group", Module: "terraform-aws-modules/elasticache/aws",
		ModuleWhen: engineIs("redis"), Equivalences: slices.Concat(cacheEqs, []cloudimport.Equivalence{
			eq("primary_endpoint_address", "replication_group_primary_endpoint_address")})},
	{Raw: "aws_elasticache_replication_group", Module: "terraform-aws-modules/elasticache/aws",
		ModuleWhen: engineIs("valkey"), Equivalences: slices.Concat(cacheEqs, []cloudimport.Equivalence{
			eq("primary_endpoint_address", "replication_group_primary_endpoint_address")})},
	{Raw: "aws_elasticache_cluster", Module: "terraform-aws-modules/elasticache/aws",
		ModuleWhen: engineIs("memcached"), Equivalences: slices.Concat(cacheEqs, alike("num_cache_nodes",
			"cluster_address"))},
	{Raw: "aws_msk_cluster", Module: "terraform-aws-modules/msk-kafka-cluster/aws",
		Equivalences: []cloudimport.Equivalence{
			eq("broker_node_group_info.client_subnets", "broker_node_client_subnets"),
			eq("broker_node_group_info.security_groups", "broker_node_security_groups"),
			eq("broker_node_group_info.instance_type", "broker_node_instance_type"),
		}},
	{Raw: "aws_opensearch_domain", Module: "terraform-aws-modules/opensearch/aws", Equivalences: alike(
		"vpc_options.subnet_ids", "vpc_options.security_group_ids", "cluster_config.instance_type",
		"domain_endpoint_options.custom_endpoint_certificate_arn")},
	{Raw: "aws_s3_bucket", Module: "terraform-aws-modules/s3-bucket/aws", Equivalences: alike("bucket")},
	{Raw: "aws_lambda_function", Module: "terraform-aws-modules/lambda/aws", Equivalences: []cloudimport.Equivalence{
		eq("image_uri", "image_uri"), eq("reserved_concurrent_executions", "reserved_concurrent_executions"),
		eq("role", "lambda_role"), eq("logging_config.log_group", "logging_log_group"), eq("timeout", "timeout"),
		eq("vpc_config.subnet_ids", "vpc_subnet_ids"), eq("vpc_config.security_group_ids", "vpc_security_group_ids"),
		eq("environment.variables", "environment_variables"), eq("runtime", "runtime"),
	}},
	{Raw: "aws_acm_certificate", Module: "terraform-aws-modules/acm/aws", Equivalences: slices.Concat(
		alike("domain_name", "tags"), []cloudimport.Equivalence{eq("arn", "acm_certificate_arn")})},
	{Raw: "aws_kms_key", Module: "terraform-aws-modules/kms/aws", Equivalences: slices.Concat(
		alike("customer_master_key_spec", "key_usage", "enable_key_rotation", "deletion_window_in_days", "tags",
			"key_id"), []cloudimport.Equivalence{eq("arn", "key_arn")})},
	{Raw: "aws_cloudfront_distribution", Module: "terraform-aws-modules/cloudfront/aws", Equivalences: slices.Concat(
		alike("viewer_certificate.acm_certificate_arn", "price_class", "default_cache_behavior.cache_policy_id",
			"tags"), []cloudimport.Equivalence{eq("domain_name", "cloudfront_distribution_domain_name")})},
	{Raw: "aws_dynamodb_table", Module: "terraform-aws-modules/dynamodb-table/aws", Equivalences: slices.Concat(
		alike("billing_mode", "deletion_protection_enabled", "tags"),
		[]cloudimport.Equivalence{eq("id", "dynamodb_table_id"), eq("arn", "dynamodb_table_arn")})},
	{Raw: "aws_ecr_repository", Module: "terraform-aws-modules/ecr/aws", Equivalences: []cloudimport.Equivalence{
		eq("image_tag_mutability", "repository_image_tag_mutability"),
		eq("image_scanning_configuration.scan_on_push", "repository_image_scan_on_push"), eq("tags", "tags"),
		eq("repository_url", "repository_url"), eq("arn", "repository_arn"),
	}},
	{Raw: "aws_efs_file_system", Module: "terraform-aws-modules/efs/aws", Equivalences: alike("performance_mode",
		"throughput_mode", "provisioned_throughput_in_mibps", "tags", "id", "dns_name", "arn")},
	{Raw: "aws_cloudwatch_event_bus", Module: "terraform-aws-modules/eventbridge/aws", Equivalences: slices.Concat(
		alike("kms_key_identifier", "tags"), []cloudimport.Equivalence{eq("arn", "eventbridge_bus_arn")})},
	{Raw: "aws_sns_topic", Module: "terraform-aws-modules/sns/aws", Equivalences: slices.Concat(
		alike("fifo_topic", "content_based_deduplication", "kms_master_key_id", "tags"),
		[]cloudimport.Equivalence{eq("arn", "topic_arn")})},
	{Raw: "aws_sqs_queue", Module: "terraform-aws-modules/sqs/aws", Equivalences: slices.Concat(
		alike("fifo_queue", "content_based_deduplication", "kms_master_key_id", "tags"),
		[]cloudimport.Equivalence{eq("url", "queue_url"), eq("arn", "queue_arn")})},
	{Raw: "aws_sfn_state_machine", Module: "terraform-aws-modules/step-functions/aws", Equivalences: slices.Concat(
		alike("type", "logging_configuration", "tags"), []cloudimport.Equivalence{eq("arn", "state_machine_arn")})},
	{Raw: "azurerm_postgresql_flexible_server", Module: "Azure/avm-res-dbforpostgresql-flexibleserver/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("administrator_login", "administrator_password",
			"delegated_subnet_id", "private_dns_zone_id", "sku_name", "zone", "fqdn"))},
	{Raw: "azurerm_container_registry", Module: "Azure/avm-res-containerregistry-registry/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("sku", "public_network_access_enabled", "login_server"))},
	{Raw: "azurerm_databricks_workspace", Module: "Azure/avm-res-databricks-workspace/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("custom_parameters", "public_network_access_enabled"),
			[]cloudimport.Equivalence{eq("workspace_url", "databricks_workspace_url")})},
	{Raw: "azurerm_data_factory", Module: "Azure/avm-res-datafactory-factory/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("public_network_enabled"), []cloudimport.Equivalence{
			eq("identity.identity_ids", "managed_identities.user_assigned_resource_ids")})},
	{Raw: "azurerm_cosmosdb_account", Module: "Azure/avm-res-documentdb-databaseaccount/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("consistency_policy.consistency_level",
			"public_network_access_enabled", "endpoint"))},
	{Raw: "azurerm_mongo_cluster", Module: "Azure/avm-res-documentdb-mongocluster/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("compute_tier", "shard_count", "public_network_access"),
			[]cloudimport.Equivalence{eq("administrator_username", "administrator_login"),
				eq("administrator_password", "administrator_login_password")})},
	{Raw: "azurerm_logic_app_workflow", Module: "Azure/avm-res-logic-workflow/azurerm",
		Equivalences: slices.Concat(azurePlaced, []cloudimport.Equivalence{
			eq("identity.identity_ids", "managed_identities.user_assigned_resource_ids")})},
	{Raw: "azurerm_search_service", Module: "Azure/avm-res-search-searchservice/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("semantic_search_sku", "sku", "replica_count",
			"partition_count", "public_network_access_enabled"))},
	{Raw: "azurerm_servicebus_namespace", Module: "Azure/avm-res-servicebus-namespace/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("public_network_access_enabled"))},
	{Raw: "azurerm_mssql_server", Module: "Azure/avm-res-sql-server/azurerm",
		Equivalences: slices.Concat(azurePlaced, alike("public_network_access_enabled", "administrator_login",
			"administrator_login_password"))},
	{Raw: "google_alloydb_cluster", Module: "GoogleCloudPlatform/alloy-db/google", Equivalences: []cloudimport.Equivalence{
		eq("project", "project_id"), eq("location", "location"), eq("network_config.network", "network_self_link"),
		eq("network_config.allocated_ip_range", "allocated_ip_range"), eq("deletion_protection", "deletion_protection"),
		eq("initial_user.user", "cluster_initial_user.user"), eq("initial_user.password", "cluster_initial_user.password"),
	}},
	{Raw: "google_storage_bucket", Module: "terraform-google-modules/cloud-storage/google",
		Equivalences: []cloudimport.Equivalence{eq("project", "project_id")}},
	{Raw: "google_kms_key_ring", Module: "terraform-google-modules/kms/google",
		Equivalences: []cloudimport.Equivalence{eq("id", "keyring")}},
	{Raw: "google_pubsub_topic", Module: "terraform-google-modules/pubsub/google",
		Equivalences: []cloudimport.Equivalence{eq("name", "topic"), eq("id", "id")}},
	{Raw: "google_sql_database_instance", Module: "terraform-google-modules/sql-db/google//modules/postgresql",
		When: []cloudimport.Pred{databaseVersion("POSTGRES_")}, Equivalences: sqlEqs},
	{Raw: "google_sql_database_instance", Module: "terraform-google-modules/sql-db/google//modules/mysql",
		When: []cloudimport.Pred{databaseVersion("MYSQL_")}, Equivalences: sqlEqs},
	{Raw: "google_sql_database_instance", Module: "terraform-google-modules/sql-db/google//modules/mssql",
		When: []cloudimport.Pred{databaseVersion("SQLSERVER_")}, Equivalences: sqlEqs},
}

// derive returns the row f derives from r, the module row of f's Module and
// ModuleWhen, the hand rows merged into it.
func (f rawForm) derive(r cloudimport.Row) cloudimport.Row {
	withEqs := r
	withEqs.Equivalences = f.Equivalences
	out := withEqs.For(cloudimport.FormRaw)
	out.Key = f.Raw
	out.When = slices.Concat(out.When, f.When)
	out.Folds = nil
	out.Supersedes = nil
	out.Origin = "derived for " + f.Raw + " from the row of " + f.Module + cloudimport.WhenText(f.ModuleWhen) +
		", the module deploying a resource of that type as its own; that row " + r.Origin
	return out
}

// derivedRows returns the rows derived from rows, the generated rows with the
// hand rows merged into them, in the order rawForms lists them; a raw form
// whose module row rows do not hold derives none.
func derivedRows(rows []cloudimport.Row) []cloudimport.Row {
	var out []cloudimport.Row
	for _, f := range rawForms {
		id := (cloudimport.Row{Key: f.Module, When: f.ModuleWhen}).Identity()
		i := slices.IndexFunc(rows, func(r cloudimport.Row) bool { return r.Identity() == id })
		if i < 0 {
			continue
		}
		out = append(out, f.derive(rows[i]))
	}
	return out
}

// derived are the rows derived from the generated rows, the hand rows merged
// into them ([rawForms]); none where those rows cannot be merged, which the
// core then refuses by name.
var derived = func() []cloudimport.Row {
	rows, err := cloudimport.Table{Generated: generatedRows, Hand: handRows}.Rows()
	if err != nil {
		return nil
	}
	return derivedRows(rows)
}()

// referenceRealization is why a reference realization gives no row: it
// publishes an endpoint the operator names and writes no resource.
const referenceRealization = "a reference realization: it writes no resource and publishes the endpoint " +
	"infra.endpoint names, so no resource of a configuration is an instance of it"

// attachedFeature is why a FeatureRecipe writing resources of its own gives
// no row, after what it writes.
const attachedFeature = ": a Feature is attached to an instance, so no resource of a configuration is an " +
	"instance of it"

// notImported are the hub's terraform Recipes and FeatureRecipes no row
// reaches, each with the reason. A Recipe listed here generates no row.
var notImported = []cloudimport.NotImported{
	{Recipe: "a2a-remote", Reason: referenceRealization},
	{Recipe: "adminer-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders; its " +
		"literal default image adminer:4 gives it an image row, so a service running an Adminer image maps to it " +
		"through that row, and no row of its own reaches it"},
	{Recipe: "adminer-container-apps", Reason: "renders the Container Apps app body server-container-apps renders; " +
		"its literal default image adminer:4 gives it an image row, so an app running an Adminer image maps to it " +
		"through that row, and no row of its own reaches it"},
	{Recipe: "adminer-ecs", Reason: "renders the Amazon ECS service body server-ecs renders; its literal default " +
		"image adminer:4 gives it an image row, so a service running an Adminer image maps to it through that " +
		"row, and no row of its own reaches it"},
	{Recipe: "agent-framework-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes tells " +
		"an application built on Agent Framework from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "agent-framework-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders, internal ingress on the application's port included, and names no default image, the Release " +
		"naming the application's, so nothing a configuration writes tells an application built on Agent Framework " +
		"from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "agent-framework-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Agent Framework from the generic worker; a service registered with no load balancer " +
		"maps to worker-ecs"},
	{Recipe: "agent-invocation-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the tool's, so nothing a configuration writes tells the " +
		"agent-invocation tool from the generic server; a service maps to server-cloud-run"},
	{Recipe: "agent-invocation-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the agent-invocation tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "agent-invocation-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the agent-invocation tool from the generic function; a function maps to " +
		"function-lambda"},
	{Recipe: "agenta-api-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Agenta control-plane API from the generic server; a " +
		"service maps to server-cloud-run"},
	{Recipe: "agenta-api-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta control-plane API from the generic server; an app " +
		"with ingress maps to server-container-apps"},
	{Recipe: "agenta-api-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default " +
		"image by a template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta control-plane API from the generic server; a service " +
		"registered with a load balancer maps to server-ecs"},
	{Recipe: "agenta-cron-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Agenta scheduler from the generic worker; a " +
		"worker pool maps to worker-cloud-run"},
	{Recipe: "agenta-migrations-cloud-run", Reason: "renders the Cloud Run job body task-cloud-run renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Agenta database migrations from the generic task; a " +
		"job maps to task-cloud-run"},
	{Recipe: "agenta-cron-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Agenta scheduler from the " +
		"generic worker; an app with no ingress maps to worker-container-apps"},
	{Recipe: "agenta-migrations-container-apps", Reason: "renders the Container Apps job body task-container-apps renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta database migrations from the generic task; a job " +
		"maps to task-container-apps"},
	{Recipe: "agenta-cron-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Agenta scheduler from the generic worker; a service " +
		"registered with no load balancer maps to worker-ecs"},
	{Recipe: "agenta-migrations-ecs", Reason: "renders the Amazon ECS task definition body task-ecs renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Agenta database migrations from the generic task; " +
		"a task definition maps to task-ecs"},
	{Recipe: "agenta-runner-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Agenta runner from the generic server; a service " +
		"registered with a load balancer maps to server-ecs"},
	{Recipe: "agenta-services-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the Agenta model-facing service from the " +
		"generic server; a service maps to server-cloud-run"},
	{Recipe: "agenta-services-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta model-facing service from the generic server; an app " +
		"with ingress maps to server-container-apps"},
	{Recipe: "agenta-services-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Agenta model-facing service from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "agenta-web-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Agenta front end from the generic server; a service " +
		"maps to server-cloud-run"},
	{Recipe: "agenta-web-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta front end from the generic server; an app with " +
		"ingress maps to server-container-apps"},
	{Recipe: "agenta-web-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default " +
		"image by a template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta front end from the generic server; a service registered " +
		"with a load balancer maps to server-ecs"},
	{Recipe: "agenta-web-mobile-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the Agenta mobile front end from the generic " +
		"server; a service maps to server-cloud-run"},
	{Recipe: "agenta-web-mobile-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta mobile front end from the generic server; an app " +
		"with ingress maps to server-container-apps"},
	{Recipe: "agenta-web-mobile-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Agenta mobile front end from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "agenta-worker-queues-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Agenta queue worker from the " +
		"generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "agenta-worker-queues-container-apps", Reason: "renders the Container Apps app body worker-container-apps renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta queue worker from the generic worker; an app with no " +
		"ingress maps to worker-container-apps"},
	{Recipe: "agenta-worker-queues-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Agenta queue worker from the generic worker; a service " +
		"registered with no load balancer maps to worker-ecs"},
	{Recipe: "agenta-worker-streams-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Agenta stream worker from the " +
		"generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "agenta-worker-streams-container-apps", Reason: "renders the Container Apps app body worker-container-apps renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Agenta stream worker from the generic worker; an app with " +
		"no ingress maps to worker-container-apps"},
	{Recipe: "agenta-worker-streams-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Agenta stream worker from the generic worker; a " +
		"service registered with no load balancer maps to worker-ecs"},
	{Recipe: "ai21", Reason: "a reference realization: it writes no resource and publishes the service's " +
		"fixed address, so no resource of a configuration is an instance of it"},
	{Recipe: "anthropic", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "anthropic-agent", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "audit-logging-azure-api-management", Reason: "a FeatureRecipe, binding core/audit-logging on the " +
		"API Management gateway's Recipe to a halt: it emits nothing, so no resource of a configuration is an " +
		"instance of it"},
	{Recipe: "autogen-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on AutoGen from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "autogen-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on AutoGen from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "autogen-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names " +
		"no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on AutoGen from the generic worker; a service registered with no load balancer maps to " +
		"worker-ecs"},
	{Recipe: "autogpt-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on AutoGPT from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "autogpt-container-apps", Reason: "renders the Container Apps app body worker-container-apps renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes tells " +
		"an AutoGPT application from the generic worker; an app with no ingress maps to worker-container-apps"},
	{Recipe: "autogpt-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on AutoGPT from the generic worker; a service registered with no load balancer maps to " +
		"worker-ecs"},
	{Recipe: "azure-managed", Reason: referenceRealization},
	{Recipe: "backup-aws-backup", Reason: "a FeatureRecipe, realizing core/backup with an AWS Backup vault, plan " +
		"and selection" + attachedFeature},
	{Recipe: "backup-azure-backup", Reason: "a FeatureRecipe, realizing core/backup with an Azure Backup policy " +
		"and backup instance in the operator's Data Protection backup vault" + attachedFeature},
	{Recipe: "backup-native", Reason: "a FeatureRecipe, realizing core/backup as the automated backups the " +
		"database's own Recipe configures: it emits nothing, so no resource of a configuration is an instance " +
		"of it"},
	{Recipe: "bedrock", Reason: referenceRealization},
	{Recipe: "bedrock-agent", Reason: referenceRealization},
	{Recipe: "bedrock-embedding", Reason: referenceRealization},
	{Recipe: "bland", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "browser-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the browser tool from " +
		"the generic server; a service maps to server-cloud-run"},
	{Recipe: "browser-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the browser tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "browser-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the browser-driving " +
		"tool from the generic server; a service registered with a load balancer maps to server-ecs"},
	{Recipe: "claude-agent-sdk-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes tells " +
		"an application built on the Claude Agent SDK from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "claude-agent-sdk-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration writes " +
		"tells an application built on the Claude Agent SDK from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "claude-agent-sdk-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on the Claude Agent SDK from the generic worker; a service registered with no load " +
		"balancer maps to worker-ecs"},
	{Recipe: "cloud-vision", Reason: referenceRealization},
	{Recipe: "cloudwatch", Reason: "a log group is substrate in an import, since the compute Recipes read one by " +
		"name as an override, awslogs_group, so an instance of it could not be wired to them"},
	{Recipe: "code-interpreter-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the tool's, so nothing a configuration writes tells the " +
		"code-interpreter tool from the generic server; a service maps to server-cloud-run"},
	{Recipe: "code-interpreter-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the code-interpreter tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "code-interpreter-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the code-interpreter tool from the generic function; a function maps to " +
		"function-lambda"},
	{Recipe: "cohere", Reason: "a reference realization: it writes no resource and publishes the service's " +
		"fixed address, so no resource of a configuration is an instance of it"},
	{Recipe: "computer-use-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the tool's, so nothing a configuration writes tells the " +
		"computer-use tool from the generic server; a service maps to server-cloud-run"},
	{Recipe: "computer-use-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the computer-use tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "computer-use-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the virtual-desktop " +
		"tool from the generic server; a service registered with a load balancer maps to server-ecs"},
	{Recipe: "concurrency-limit-nginx", Reason: "a FeatureRecipe, realizing core/concurrency-limit as a " +
		"limit_conn setting the NGINX server configuration carries" + attachedFeature},
	{Recipe: "crewai-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on CrewAI from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "crewai-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders, internal ingress on the application's port included, and names no default image, the Release " +
		"naming the application's, so nothing a configuration writes tells an application built on CrewAI from " +
		"the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "crewai-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on CrewAI from the generic worker; a service registered with no load balancer maps to " +
		"worker-ecs"},
	{Recipe: "databricks", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, so no resource of a configuration is an instance of it"},
	{Recipe: "datastore-query-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the tool's, so nothing a configuration writes tells the " +
		"datastore-query tool from the generic server; a service maps to server-cloud-run"},
	{Recipe: "datastore-query-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the datastore-query tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "datastore-query-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the datastore-query tool from the generic function; a function maps to " +
		"function-lambda"},
	{Recipe: "dify-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Dify server from the generic server; a service maps to " +
		"server-cloud-run"},
	{Recipe: "dify-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table reads " +
		"as no image, so nothing a configuration writes tells the Dify API server from the generic server; an app " +
		"with ingress maps to server-container-apps"},
	{Recipe: "dify-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default image " +
		"by a template, its tag read from infra.engine_version, which the image table reads as no image, so nothing " +
		"a configuration writes tells the Dify server from the generic server; a service registered with a load " +
		"balancer maps to server-ecs"},
	{Recipe: "dify-sandbox-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the Dify code sandbox from the generic " +
		"server; a service maps to server-cloud-run"},
	{Recipe: "dify-sandbox-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Dify code sandbox from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "dify-sandbox-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Dify code sandbox from the generic server; a service " +
		"registered with a load balancer maps to server-ecs"},
	{Recipe: "dify-ssrf-proxy-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Dify egress proxy from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "dify-web-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Dify front end from the generic server; a service " +
		"maps to server-cloud-run"},
	{Recipe: "dify-web-container-apps", Reason: "renders the Container Apps app body server-container-apps renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the Dify front end from the generic server; an " +
		"app with ingress maps to server-container-apps"},
	{Recipe: "dify-web-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default " +
		"image by a template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells the Dify front end from the generic server; a service registered " +
		"with a load balancer maps to server-ecs"},
	{Recipe: "dify-worker-beat-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Dify scheduler from the " +
		"generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "dify-worker-beat-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the image " +
		"table reads as no image, so nothing a configuration writes tells the Dify scheduler from the generic " +
		"worker; an app with no ingress maps to worker-container-apps"},
	{Recipe: "dify-worker-beat-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Dify scheduler from the generic worker; a service " +
		"registered with no load balancer maps to worker-ecs"},
	{Recipe: "dify-worker-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the Dify task worker from the generic worker; " +
		"a worker pool maps to worker-cloud-run"},
	{Recipe: "dify-worker-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the image " +
		"table reads as no image, so nothing a configuration writes tells the Dify task worker from the generic " +
		"worker; an app with no ingress maps to worker-container-apps"},
	{Recipe: "dify-worker-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Dify task worker from the generic worker; a service " +
		"registered with no load balancer maps to worker-ecs"},
	{Recipe: "documentdb-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, " +
		"so nothing a configuration writes tells the DocumentDB server from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "dynamiq-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Dynamiq from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "dynamiq-container-apps", Reason: "renders the Container Apps app body worker-container-apps renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes tells a " +
		"Dynamiq application from the generic worker; an app with no ingress maps to worker-container-apps"},
	{Recipe: "dynamiq-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Dynamiq from the generic worker; a service registered with no load balancer maps to " +
		"worker-ecs"},
	{Recipe: "elasticsearch-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, " +
		"so nothing a configuration writes tells the Elasticsearch server from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "email-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the email tool from " +
		"the generic server; a service maps to server-cloud-run"},
	{Recipe: "email-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the email tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "email-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the email tool from the generic function; a function maps to function-lambda"},
	{Recipe: "event-publisher-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the tool's, so nothing a configuration writes tells the " +
		"event-publisher tool from the generic server; a service maps to server-cloud-run"},
	{Recipe: "event-publisher-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the event-publisher tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "event-publisher-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the event-publisher tool from the generic function; a function maps to " +
		"function-lambda"},
	{Recipe: "external-object-store", Reason: "realizes an example Component, and an import maps to no example"},
	{Recipe: "ferretdb-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default image by a " +
		"template, its tag read from infra.engine_version, which the image table reads as no image, " +
		"so nothing a configuration writes tells the FerretDB proxy from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "file-parser-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names " +
		"no default image, the Release naming the tool's, so nothing a configuration writes tells the file-parser " +
		"tool from the generic server; a service maps to server-cloud-run"},
	{Recipe: "file-parser-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the file-parser tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "file-parser-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the file-parser tool from the generic function; a function maps to " +
		"function-lambda"},
	{Recipe: "filesystem-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names no default image, the " +
		"Release naming the tool's, so nothing a configuration writes tells the file-tree tool from " +
		"the generic server; a service maps to server-cloud-run"},
	{Recipe: "filesystem-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no default " +
		"image, the Release naming the tool's, so nothing a configuration writes tells the file-tree " +
		"tool from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "filesystem-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names no default image, the " +
		"Release naming the tool's, so nothing a configuration writes tells the file-tree tool from " +
		"the generic server; a service registered with a load balancer maps to server-ecs"},
	{Recipe: "flowise-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names no default image, the " +
		"Release naming Flowise's, so nothing a configuration writes tells the Flowise platform from " +
		"the generic server; a service registered with a load balancer maps to server-ecs"},
	{Recipe: "fluent-bit-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the Fluent Bit forwarder from the generic " +
		"server; a service maps to server-cloud-run"},
	{Recipe: "fluent-bit-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Fluent Bit forwarder from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "fluentd-container-apps", Reason: "renders the Container Apps app body server-container-apps renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the Fluentd aggregator from the generic " +
		"server; an app with ingress maps to server-container-apps"},
	{Recipe: "fms-guardrails-orchestrator-cloud-run", Reason: "renders the Cloud Run service body " +
		"server-cloud-run renders and names no default image, the Release naming the orchestrator's, so nothing a " +
		"configuration writes tells the FMS Guardrails Orchestrator from the generic server; a service maps to " +
		"server-cloud-run"},
	{Recipe: "fms-guardrails-orchestrator-container-apps", Reason: "renders the Container Apps app body " +
		"server-container-apps renders and names no default image, the Release naming the image, so nothing a " +
		"configuration writes tells the FMS Guardrails Orchestrator from the generic server; an app with ingress " +
		"maps to server-container-apps"},
	{Recipe: "foundry-agent-service", Reason: referenceRealization},
	{Recipe: "function-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders, and " +
		"nothing a configuration writes tells a function from a server, so a service maps to server-cloud-run; " +
		"the importer's mapping_overrides setting maps one to this Recipe"},
	{Recipe: "gemini", Reason: "a reference realization: it writes no resource and publishes the service's " +
		"fixed address, so no resource of a configuration is an instance of it"},
	{Recipe: "gemini-agent", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "generated-secret", Reason: "a FeatureRecipe, realizing core/generated-secret: it emits nothing, the " +
		"service owning its credential, so no resource of a configuration is an instance of it"},
	{Recipe: "google-adk-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on ADK from the generic server; a service maps to server-cloud-run"},
	{Recipe: "google-adk-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on ADK from the generic server; an app with ingress maps to " +
		"server-container-apps"},
	{Recipe: "google-adk-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on ADK from the generic server; a service registered with a load balancer maps to " +
		"server-ecs"},
	{Recipe: "google-cloud-observability", Reason: referenceRealization},
	{Recipe: "google-secret-manager-secret", Reason: "a FeatureRecipe, realizing core/referenced-secret as a " +
		"reference to a version of a Google Cloud Secret Manager secret that exists, by its resource name: it " +
		"emits nothing, so no resource of a configuration is an instance of it"},
	{Recipe: "griptape-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Griptape from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "griptape-container-apps", Reason: "renders the Container Apps app body worker-container-apps renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes tells a " +
		"Griptape application from the generic worker; an app with no ingress maps to worker-container-apps"},
	{Recipe: "griptape-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Griptape from the generic worker; a service registered with no load balancer maps to " +
		"worker-ecs"},
	{Recipe: "grpc-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the grpc tool from " +
		"the generic server; a service maps to server-cloud-run"},
	{Recipe: "grpc-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the grpc tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "grpc-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the gRPC tool from the generic function; a function maps to function-lambda"},
	{Recipe: "gumloop", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "haystack-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Haystack from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "haystack-container-apps", Reason: "renders the Container Apps app body worker-container-apps renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes tells a " +
		"Haystack application from the generic worker; an app with no ingress maps to worker-container-apps"},
	{Recipe: "haystack-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Haystack from the generic worker; a service registered with no load balancer maps to " +
		"worker-ecs"},
	{Recipe: "http-request-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the tool's, so nothing a configuration writes tells the " +
		"http-request tool from the generic server; a service maps to server-cloud-run"},
	{Recipe: "http-request-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the http-request tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "http-request-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the HTTP-request tool from the generic function; a function maps to " +
		"function-lambda"},
	{Recipe: "huggingface", Reason: "a reference realization: it writes no resource and publishes the service's " +
		"fixed address, so no resource of a configuration is an instance of it"},
	{Recipe: "key-vault-secret", Reason: "a FeatureRecipe, realizing core/referenced-secret as a reference to an " +
		"Azure Key Vault secret that exists, by its resource ID: it emits nothing, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "keycloak-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells Keycloak from the generic server; a service maps to " +
		"server-cloud-run"},
	{Recipe: "keycloak-container-apps", Reason: "renders the Container Apps app body server-container-apps renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells Keycloak from the generic server; an app with " +
		"ingress maps to server-container-apps"},
	{Recipe: "keycloak-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default " +
		"image by a template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells Keycloak from the generic server; a service registered with a load " +
		"balancer maps to server-ecs"},
	{Recipe: "kong-ai-pii-service-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run " +
		"renders and names no default image, the Release naming the service's, so nothing a configuration writes " +
		"tells the Kong AI PII service from the generic server; a service maps to server-cloud-run"},
	{Recipe: "kong-ai-pii-service-container-apps", Reason: "renders the Container Apps app body " +
		"server-container-apps renders and names no default image, the Release naming the image, so nothing a " +
		"configuration writes tells the Kong AI PII service from the generic server; an app with ingress maps to " +
		"server-container-apps"},
	{Recipe: "kong-ai-pii-service-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names " +
		"no default image, the Release naming the service's, so nothing a configuration writes tells the Kong AI " +
		"PII service from the generic server; a service registered with a load balancer maps to server-ecs"},
	{Recipe: "langgraph-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on LangGraph from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "langgraph-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders, internal ingress on the application's port included, and names no default image, the Release " +
		"naming the application's, so nothing a configuration writes tells an application built on LangGraph " +
		"from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "langgraph-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names " +
		"no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on LangGraph from the generic worker; a service registered with no load balancer maps " +
		"to worker-ecs"},
	{Recipe: "letta", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "lindy", Reason: referenceRealization},
	{Recipe: "livekit-agent-worker-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration writes " +
		"tells an application built on LiveKit Agents from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "livekit-agent-worker-container-apps", Reason: "renders the Container Apps app body " +
		"server-container-apps renders, internal ingress on the worker's health port included, and names no default " +
		"image, the Release naming the application's, so nothing a configuration writes tells an application built " +
		"on LiveKit Agents from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "livekit-agent-worker-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names " +
		"no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on LiveKit Agents from the generic worker; a service registered with no load balancer " +
		"maps to worker-ecs"},
	{Recipe: "livekit-server-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the LiveKit media server from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "livekit-sip-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the LiveKit SIP bridge from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "llamaindex-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on LlamaIndex from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "llamaindex-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on LlamaIndex from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "llamaindex-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on LlamaIndex from the generic worker; a service registered with no load balancer maps " +
		"to worker-ecs"},
	{Recipe: "manual-trigger", Reason: "a FeatureRecipe, realizing core/manual-trigger: it emits nothing, and the " +
		"Recipe realizing the task deploys a task it starts without starting it, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "mariadb-rds-module", Reason: "renders the RDS instance of the literal engine mariadb that " +
		"mariadb-rds renders for the same Component, so such an instance maps to mariadb-rds"},
	{Recipe: "mastra-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Mastra from the generic server; a service maps to server-cloud-run"},
	{Recipe: "mastra-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Mastra from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "mastra-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Mastra from the generic server; a service registered with a load balancer maps to " +
		"server-ecs"},
	{Recipe: "mcp-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the MCP server tool " +
		"from the generic server; a service maps to server-cloud-run"},
	{Recipe: "mcp-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the MCP server tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "mcp-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names no " +
		"default image, the Release naming the server's, so nothing a configuration writes tells the Model Context " +
		"Protocol server tool from the generic server; a service registered with a load balancer maps to " +
		"server-ecs"},
	{Recipe: "metagpt-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on MetaGPT from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "metagpt-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on MetaGPT from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "metagpt-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no default " +
		"image, the Release naming the application's, so nothing a configuration writes tells an application built " +
		"on MetaGPT from the generic worker; a service registered with no load balancer maps to worker-ecs"},
	{Recipe: "mistral", Reason: "a reference realization: it writes no resource and publishes the service's " +
		"fixed address, so no resource of a configuration is an instance of it"},
	{Recipe: "model-invocation-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names no default image, the Release naming the tool's, so nothing a configuration writes tells the " +
		"model-invocation tool from the generic server; a service maps to server-cloud-run"},
	{Recipe: "model-invocation-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the model-invocation tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "model-invocation-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the model-invocation tool from the generic function; a function maps to " +
		"function-lambda"},
	{Recipe: "mysql-rds-module", Reason: "renders the RDS instance of the literal engine mysql that mysql-rds " +
		"renders for the same Component, so such an instance maps to mysql-rds"},
	{Recipe: "n8n-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names no " +
		"default image, the Release naming n8n's, so nothing a configuration writes tells the n8n platform from " +
		"the generic server; a service maps to server-cloud-run"},
	{Recipe: "n8n-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and " +
		"names no default image, the Release naming n8n's, so nothing a configuration writes tells the n8n platform " +
		"from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "n8n-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names no default image, " +
		"the Release naming n8n's, so nothing a configuration writes tells the n8n platform from the generic " +
		"server; a service registered with a load balancer maps to server-ecs"},
	{Recipe: "nats-container-apps", Reason: "renders the Container Apps app body server-container-apps renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image " +
		"table reads as no image, so nothing a configuration writes tells the NATS server from the generic " +
		"server; an app with ingress maps to server-container-apps"},
	{Recipe: "nats-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default " +
		"image by a template, its tag read from infra.engine_version, which the image table reads as no image, " +
		"so nothing a configuration writes tells the NATS server from the generic server; a service registered " +
		"with a load balancer maps to server-ecs"},
	{Recipe: "nemo-guardrails-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names no default image, the Release naming the image, so nothing a configuration writes tells " +
		"NeMo Guardrails from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "nemoguard-jailbreak-detect-container-apps", Reason: "renders the Container Apps app body " +
		"server-container-apps renders and names its default image by a template, read from infra.image, which the " +
		"image table reads as no image, so nothing a configuration writes tells the NemoGuard JailbreakDetect " +
		"classifier from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "nginx-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the NGINX gateway from the generic server; a service maps to " +
		"server-cloud-run"},
	{Recipe: "nginx-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table reads " +
		"as no image, so nothing a configuration writes tells NGINX from the generic server; an app with ingress " +
		"maps to server-container-apps"},
	{Recipe: "nvidia-api", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "openai", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "openai-agents-sdk-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes tells " +
		"an application built on the OpenAI Agents SDK from the generic worker; a worker pool maps to " +
		"worker-cloud-run"},
	{Recipe: "openai-agents-sdk-container-apps", Reason: "renders the Container Apps app body " +
		"worker-container-apps renders and names no default image, the Release naming the application's, so " +
		"nothing a configuration writes tells an application built on the OpenAI Agents SDK from the generic " +
		"worker; an app with no ingress maps to worker-container-apps"},
	{Recipe: "openai-agents-sdk-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes " +
		"tells an application built on the OpenAI Agents SDK from the generic worker; a service registered with " +
		"no load balancer maps to worker-ecs"},
	{Recipe: "openai-compatible", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, so no resource of a configuration is an instance of it"},
	{Recipe: "openai-embedding", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "openapi-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the openapi tool from " +
		"the generic server; a service maps to server-cloud-run"},
	{Recipe: "openapi-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the openapi tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "openapi-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the OpenAPI tool from the generic function; a function maps to function-lambda"},
	{Recipe: "openclaw-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on OpenClaw from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "openclaw-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on OpenClaw from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "openclaw-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no default " +
		"image, the Release naming the application's, so nothing a configuration writes tells an application built " +
		"on OpenClaw from the generic worker; a service registered with no load balancer maps to worker-ecs"},
	{Recipe: "openhands-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on OpenHands from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "openhands-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on OpenHands from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "openhands-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no default " +
		"image, the Release naming the application's, so nothing a configuration writes tells an application built " +
		"on OpenHands from the generic worker; a service registered with no load balancer maps to worker-ecs"},
	{Recipe: "otel-collector-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image " +
		"table reads as no image, so nothing a configuration writes tells the OpenTelemetry Collector from the " +
		"generic server; a service maps to server-cloud-run"},
	{Recipe: "otel-collector-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the OpenTelemetry Collector from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "otel-collector-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the OpenTelemetry Collector from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "period-budget-azure-api-management", Reason: "a FeatureRecipe, realizing core/period-budget as a " +
		"token limit in the API Management API's policy" + attachedFeature},
	{Recipe: "period-budget-cloudflare-ai-gateway", Reason: "a FeatureRecipe, realizing core/period-budget as a " +
		"spend-limit rule on the Cloudflare AI Gateway's own resource" + attachedFeature},
	{Recipe: "phidata-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Phidata from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "phidata-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on Phidata from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "phidata-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no default " +
		"image, the Release naming the application's, so nothing a configuration writes tells an application built " +
		"on Phidata from the generic worker; a service registered with no load balancer maps to worker-ecs"},
	{Recipe: "presidio-analyzer-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the Presidio analyzer from the generic " +
		"server; a service maps to server-cloud-run"},
	{Recipe: "presidio-analyzer-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the image " +
		"table reads as no image, so nothing a configuration writes tells the Presidio analyzer from the generic " +
		"server; an app with ingress maps to server-container-apps"},
	{Recipe: "presidio-analyzer-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Presidio analyzer from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "presidio-anonymizer-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Presidio anonymizer from the " +
		"generic server; a service maps to server-cloud-run"},
	{Recipe: "presidio-anonymizer-container-apps", Reason: "renders the Container Apps app body " +
		"server-container-apps renders and names its default image by a template, its tag read from " +
		"infra.engine_version, which the image table reads as no image, so nothing a configuration writes tells the " +
		"Presidio anonymizer from the generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "presidio-anonymizer-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names " +
		"its default image by a template, its tag read from infra.engine_version, which the image table reads as " +
		"no image, so nothing a configuration writes tells the Presidio anonymizer from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "prompt-injection-shield-azure-api-management", Reason: "a FeatureRecipe, realizing " +
		"core/prompt-injection-shield as a content safety check in the API Management API's policy" +
		attachedFeature},
	{Recipe: "prompt-injection-shield-nginx", Reason: "a FeatureRecipe, realizing core/prompt-injection-shield as " +
		"the NGINX server configuration forwarding every request to the guard" + attachedFeature},
	{Recipe: "promptflow-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Prompt flow from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "promptflow-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on Prompt flow from the generic worker; an app with no ingress maps " +
		"to worker-container-apps"},
	{Recipe: "promptflow-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no default " +
		"image, the Release naming the application's, so nothing a configuration writes tells an application built " +
		"on Prompt flow from the generic worker; a service registered with no load balancer maps to worker-ecs"},
	{Recipe: "promptlayer", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "public-ingress-cloud-run", Reason: "a FeatureRecipe, realizing core/public-ingress for a Cloud Run " +
		"server as a load balancer — a serverless network endpoint group, a backend service, a URL map, a managed " +
		"certificate, an HTTPS proxy and a forwarding rule — beside the public invoker binding the server's Recipe " +
		"writes" + attachedFeature},
	{Recipe: "public-ingress-ecs", Reason: "a FeatureRecipe, realizing core/public-ingress for a server on " +
		"Amazon ECS as a target group, a listener rule on the operator's listener and, where the server's Recipe " +
		"names a certificate, that certificate added to the listener" + attachedFeature},
	{Recipe: "public-ingress-native", Reason: "a FeatureRecipe, realizing core/public-ingress as the ingress the " +
		"server's own Recipe configures: it emits nothing, so no resource of a configuration is an instance of it"},
	{Recipe: "pydantic-ai-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Pydantic AI from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "pydantic-ai-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on Pydantic AI from the generic worker; an app with no ingress maps " +
		"to worker-container-apps"},
	{Recipe: "pydantic-ai-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Pydantic AI from the generic worker; a service registered with no load balancer " +
		"maps to worker-ecs"},
	{Recipe: "random-password", Reason: "a FeatureRecipe, realizing core/random-password as a password the " +
		"configuration draws when it is applied" + attachedFeature},
	{Recipe: "replicate", Reason: "a reference realization: it writes no resource and publishes the service's " +
		"fixed address, so no resource of a configuration is an instance of it"},
	{Recipe: "retell", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "retrieval-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names " +
		"no default image, the Release naming the tool's, so nothing a configuration writes tells the retrieval tool " +
		"from the generic server; a service maps to server-cloud-run"},
	{Recipe: "retrieval-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and names no " +
		"default image, the Release naming the tool's, so nothing a configuration writes tells the retrieval tool from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "retrieval-lambda", Reason: "renders the arguments of the terraform-aws-modules Lambda module " +
		"function-lambda renders and names no default image, the Release naming the tool's, so nothing a " +
		"configuration writes tells the retrieval tool from the generic function; a function maps to function-lambda"},
	{Recipe: "retry-policy-azure-api-management", Reason: "a FeatureRecipe, realizing core/retry-policy as a " +
		"retry in the API Management API's policy" + attachedFeature},
	{Recipe: "retry-policy-cloudflare-ai-gateway", Reason: "a FeatureRecipe, realizing core/retry-policy as the " +
		"Cloudflare AI Gateway's own retry count" + attachedFeature},
	{Recipe: "rivet-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on Rivet from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "rivet-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on Rivet from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "rivet-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no default " +
		"image, the Release naming the application's, so nothing a configuration writes tells an application built " +
		"on Rivet from the generic worker; a service registered with no load balancer maps to worker-ecs"},
	{Recipe: "s3-object-store-gcs", Reason: "sources the Cloud Storage module gcs sources, through the same " +
		"mapping, and nothing a configuration writes tells a bucket serving an S3-compatible object store from " +
		"one serving core/storage/gcs, so a call of the module maps to gcs; the importer's mapping_overrides " +
		"setting maps one to this Recipe"},
	{Recipe: "sagemaker", Reason: referenceRealization},
	{Recipe: "search", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "secrets-manager-secret", Reason: "a FeatureRecipe, realizing core/referenced-secret as a reference " +
		"to an AWS Secrets Manager secret that exists, by its ARN: it emits nothing, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "secrets-manager-secret-set", Reason: "a FeatureRecipe, realizing core/referenced-secret-set as a " +
		"reference to the keys of an AWS Secrets Manager secret that exists, by its ARN: it emits nothing, so no " +
		"resource of a configuration is an instance of it"},
	{Recipe: "semantic-caching-azure-api-management", Reason: "a FeatureRecipe, realizing core/semantic-caching " +
		"as a cache lookup and store in the API Management API's policy" + attachedFeature},
	{Recipe: "semantic-kernel-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders " +
		"and names no default image, the Release naming the application's, so nothing a configuration writes tells " +
		"an application built on Semantic Kernel from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "semantic-kernel-container-apps", Reason: "renders the Container Apps app body " +
		"worker-container-apps renders and names no default image, the Release naming the application's, so " +
		"nothing a configuration writes tells an application built on Semantic Kernel from the generic worker; an " +
		"app with no ingress maps to worker-container-apps"},
	{Recipe: "semantic-kernel-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no " +
		"default image, the Release naming the application's, so nothing a configuration writes tells an application " +
		"built on Semantic Kernel from the generic worker; a service registered with no load balancer maps to " +
		"worker-ecs"},
	{Recipe: "shared-config-app-configuration", Reason: "a FeatureRecipe, realizing core/shared-config as one " +
		"App Configuration key-value of the boundary holding the boundary's tier: the key-value it writes is " +
		"none a configuration writes, so no resource of a configuration is an instance of it"},
	{Recipe: "shared-config-parameter-manager", Reason: "a FeatureRecipe, realizing core/shared-config as one " +
		"Parameter Manager parameter and version of the boundary holding the boundary's tier: the parameter it " +
		"writes is none a configuration writes, so no resource of a configuration is an instance of it"},
	{Recipe: "shared-config-ssm-parameter", Reason: "a FeatureRecipe, realizing core/shared-config as one SSM " +
		"parameter of the boundary holding the boundary's tier: the parameter it writes is none a configuration " +
		"writes, so no resource of a configuration is an instance of it"},
	{Recipe: "smolagents-cloud-run", Reason: "renders the Cloud Run worker pool body worker-cloud-run renders and " +
		"names no default image, the Release naming the application's, so nothing a configuration writes tells an " +
		"application built on smolagents from the generic worker; a worker pool maps to worker-cloud-run"},
	{Recipe: "smolagents-container-apps", Reason: "renders the Container Apps app body worker-container-apps " +
		"renders and names no default image, the Release naming the application's, so nothing a configuration " +
		"writes tells an application built on smolagents from the generic worker; an app with no ingress maps to " +
		"worker-container-apps"},
	{Recipe: "smolagents-ecs", Reason: "renders the Amazon ECS service body worker-ecs renders and names no default " +
		"image, the Release naming the application's, so nothing a configuration writes tells an application built " +
		"on smolagents from the generic worker; a service registered with no load balancer maps to worker-ecs"},
	{Recipe: "supertokens-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells the SuperTokens core from the generic " +
		"server; a service maps to server-cloud-run"},
	{Recipe: "supertokens-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the image " +
		"table reads as no image, so nothing a configuration writes tells SuperTokens from the generic server; an " +
		"app with ingress maps to server-container-apps"},
	{Recipe: "supertokens-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the SuperTokens core from the generic server; a service " +
		"registered with a load balancer maps to server-ecs"},
	{Recipe: "tei-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells Text Embeddings Inference from the generic server; a " +
		"service maps to server-cloud-run"},
	{Recipe: "tei-container-apps", Reason: "renders the Container Apps app body server-container-apps renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells Text Embeddings Inference from the generic " +
		"server; an app with ingress maps to server-container-apps"},
	{Recipe: "tei-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells Text Embeddings Inference from the generic server; a " +
		"service registered with a load balancer maps to server-ecs"},
	{Recipe: "telnyx", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "tgi-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells Text Generation Inference from the generic server; a " +
		"service maps to server-cloud-run"},
	{Recipe: "tgi-container-apps", Reason: "renders the Container Apps app body server-container-apps renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells Text Generation Inference from the generic " +
		"server; an app with ingress maps to server-container-apps"},
	{Recipe: "thanos-store-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Thanos Store Gateway from the generic server; a " +
		"service maps to server-cloud-run"},
	{Recipe: "thanos-store-container-apps", Reason: "renders the Container Apps app body server-container-apps " +
		"renders and names its default image by a template, its tag read from infra.engine_version, which the " +
		"image table reads as no image, so nothing a configuration writes tells the Thanos Store Gateway from the " +
		"generic server; an app with ingress maps to server-container-apps"},
	{Recipe: "thanos-store-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells the Thanos Store Gateway from the generic server; a service " +
		"registered with a load balancer maps to server-ecs"},
	{Recipe: "traffic-shadowing-nginx", Reason: "a FeatureRecipe, realizing core/traffic-shadowing as a " +
		"mirror the NGINX server configuration carries" + attachedFeature},
	{Recipe: "trustyai-guardrails-gateway-cloud-run", Reason: "renders the Cloud Run service body " +
		"server-cloud-run renders and names no default image, the Release naming the gateway's, so nothing a " +
		"configuration writes tells TrustyAI's guardrails gateway from the generic server; a service maps to " +
		"server-cloud-run"},
	{Recipe: "trustyai-guardrails-gateway-container-apps", Reason: "renders the Container Apps app body " +
		"server-container-apps renders and names no default image, the Release naming the image, so nothing a " +
		"configuration writes tells TrustyAI's guardrails gateway from the generic server; an app with ingress maps " +
		"to server-container-apps"},
	{Recipe: "twilio", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "tyk-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells Tyk Gateway from the generic server; a service maps to " +
		"server-cloud-run"},
	{Recipe: "tyk-container-apps", Reason: "renders the Container Apps app body server-container-apps renders and " +
		"names its default image by a template, its tag read from infra.engine_version, which the image table reads " +
		"as no image, so nothing a configuration writes tells Tyk Gateway from the generic server; an app with " +
		"ingress maps to server-container-apps"},
	{Recipe: "tyk-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its default " +
		"image by a template, its tag read from infra.engine_version, which the image table reads as no image, so " +
		"nothing a configuration writes tells Tyk Gateway from the generic server; a service registered with a " +
		"load balancer maps to server-ecs"},
	{Recipe: "upstream-key-pinning-tyk", Reason: "a FeatureRecipe, realizing core/upstream-key-pinning as the " +
		"pinned public keys Tyk Gateway reads from its environment" + attachedFeature},
	{Recipe: "vapi", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
	{Recipe: "variable-secret", Reason: "a FeatureRecipe, realizing core/secret-value by delivering a value the " +
		"Aggregate or the Release supplies: it emits nothing, so no resource of a configuration is an instance " +
		"of it"},
	{Recipe: "vertex-ai", Reason: referenceRealization},
	{Recipe: "vertex-ai-agent", Reason: referenceRealization},
	{Recipe: "vertex-ai-embedding", Reason: referenceRealization},
	{Recipe: "vllm-cloud-run", Reason: "renders the Cloud Run service body server-cloud-run renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells vLLM from the generic server; a service maps to " +
		"server-cloud-run"},
	{Recipe: "vllm-container-apps", Reason: "renders the Container Apps app body server-container-apps renders " +
		"and names its default image by a template, its tag read from infra.engine_version, which the image table " +
		"reads as no image, so nothing a configuration writes tells vLLM from the generic server; an app with " +
		"ingress maps to server-container-apps"},
	{Recipe: "vllm-ecs", Reason: "renders the Amazon ECS service body server-ecs renders and names its " +
		"default image by a template, its tag read from infra.engine_version, which the image table reads as no " +
		"image, so nothing a configuration writes tells vLLM from the generic server; a service registered with a " +
		"load balancer maps to server-ecs"},
	{Recipe: "vonage", Reason: "a reference realization: it writes no resource and publishes the address " +
		"infra.endpoint names, which defaults to the service's own, so no resource of a " +
		"configuration is an instance of it"},
}

// SlotFeature is the one feature type a Recipe's assertions admit at a
// credential slot of its Component, any other attachment there halting the
// build.
type SlotFeature struct {
	// Recipe is the Recipe's name, Slot the slot and Feature the feature type.
	Recipe, Slot, Feature string
}

// Table returns the terraform format's mapping table: the rows generated from
// the hub's terraform Recipes at TableRevision followed by the rows derived
// from them for the resource types the modules they source deploy as their
// own, the hand rows, the container product rows, and the Recipes and
// FeatureRecipes no row reaches. Its rows are read and never changed.
func Table() cloudimport.Table {
	return cloudimport.Table{Revision: TableRevision, Generated: append(slices.Clone(generatedRows), derived...),
		Hand: handRows, Images: generatedImages, NotImported: notImported}
}

// RecipeWhens returns the Whens written by hand for the generated rows of the
// Recipes named, each Recipe giving one row for each When listed. The map is
// read and never changed.
func RecipeWhens() map[string][][]cloudimport.Pred {
	return recipeWhens
}

// AdmittedFeature returns the one feature type the assertions of the Recipe
// named recipe admit at slot, as the hub held them at TableRevision, and
// false where they admit any or none. It answers for every terraform Recipe
// of the hub, whether or not a row maps to it.
func AdmittedFeature(recipe, slot string) (string, bool) {
	for _, s := range generatedSlotFeatures {
		if s.Recipe == recipe && s.Slot == slot {
			return s.Feature, true
		}
	}
	return "", false
}

// GeneratedSlots returns the credential slots of the Recipe named recipe whose
// assertions admit core/generated-secret alone, as the hub held them at
// TableRevision: the service the Recipe deploys generates that credential.
func GeneratedSlots(recipe string) []string {
	var out []string
	for _, s := range generatedSlotFeatures {
		if s.Recipe == recipe && s.Feature == generatedSecret {
			out = append(out, s.Slot)
		}
	}
	return out
}

// generatesSecret reports whether the Recipe named recipe admits
// core/generated-secret alone at a credential slot: the service it deploys
// generates that credential, as the hub held the Recipe at TableRevision.
func generatesSecret(recipe string) bool {
	return len(GeneratedSlots(recipe)) > 0
}

// generatedSecret is the feature type of a credential the service a Recipe
// deploys generates.
const generatedSecret = "core/generated-secret"
