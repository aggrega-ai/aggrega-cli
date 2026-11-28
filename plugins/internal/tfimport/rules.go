// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import "slices"

// ReadIn is a resource's attribute referencing, as its whole value, a
// resource of another type the referencing one owns: the owned resource's
// attributes are read in place of the reference, beneath that attribute.
type ReadIn struct {
	// Parent is the referencing resource's type, such as aws_ecs_service.
	Parent string
	// Path is the parent's attribute holding the reference, its segments
	// joined by dots, such as task_definition: a nested block the parent
	// writes once is a segment of its type, as an object's member is, and
	// one of several blocks of a type is followed by a segment of its index;
	// a segment * stands for any item.
	Path string
	// Child is the type of the resource the attribute references, such as
	// aws_ecs_task_definition.
	Child string
}

// ParentLink is a child resource's attribute naming the resource it belongs
// to, by a reference to it, by which the child is read as part of that
// resource and written through its row.
type ParentLink struct {
	// Child is the child's resource type, such as aws_s3_bucket_policy.
	Child string
	// Path is the child's attribute holding the reference, its segments
	// joined by dots as a read-in rule's are, such as bucket.
	Path string
}

var readIns = []ReadIn{
	{Parent: "aws_ecs_service", Path: "task_definition", Child: "aws_ecs_task_definition"},
	{Parent: "aws_scheduler_schedule", Path: "target.ecs_parameters.task_definition_arn",
		Child: "aws_ecs_task_definition"},
	{Parent: "azurerm_cognitive_deployment", Path: "cognitive_account_id", Child: "azurerm_cognitive_account"},
	{Parent: "aws_redshiftserverless_workgroup", Path: "namespace_name", Child: "aws_redshiftserverless_namespace"},
	{Parent: "google_vertex_ai_index_endpoint_deployed_index", Path: "index_endpoint",
		Child: "google_vertex_ai_index_endpoint"},
	{Parent: "google_vertex_ai_index_endpoint_deployed_index", Path: "index", Child: "google_vertex_ai_index"},
}

var parentLinks = []ParentLink{
	{Child: "aws_scheduler_schedule", Path: "target.ecs_parameters.task_definition_arn"},
	{Child: "aws_rds_cluster_instance", Path: "cluster_identifier"},
	{Child: "aws_s3_bucket_policy", Path: "bucket"},
	{Child: "aws_s3_bucket_versioning", Path: "bucket"},
	{Child: "aws_s3_bucket_public_access_block", Path: "bucket"},
	{Child: "aws_s3_bucket_server_side_encryption_configuration", Path: "bucket"},
	{Child: "aws_s3_bucket_ownership_controls", Path: "bucket"},
	{Child: "aws_s3_bucket_lifecycle_configuration", Path: "bucket"},
	{Child: "aws_lambda_provisioned_concurrency_config", Path: "function_name"},
	{Child: "aws_apigatewayv2_integration", Path: "api_id"},
	{Child: "aws_apigatewayv2_route", Path: "api_id"},
	{Child: "aws_apigatewayv2_stage", Path: "api_id"},
	{Child: "aws_apigatewayv2_api_mapping", Path: "api_id"},
	{Child: "aws_bedrock_guardrail_version", Path: "guardrail_arn"},
	{Child: "aws_bedrockagent_data_source", Path: "knowledge_base_id"},
	{Child: "aws_cognito_user_pool_client", Path: "user_pool_id"},
	{Child: "awscc_lex_bot_version", Path: "bot_id"},
	{Child: "awscc_lex_bot_alias", Path: "bot_id"},
	{Child: "azurerm_postgresql_flexible_server_database", Path: "server_id"},
	{Child: "azurerm_postgresql_flexible_server_configuration", Path: "server_id"},
	{Child: "azurerm_postgresql_flexible_server_firewall_rule", Path: "server_id"},
	{Child: "azurerm_mysql_flexible_database", Path: "server_name"},
	{Child: "azurerm_mysql_flexible_server_configuration", Path: "server_name"},
	{Child: "azurerm_mysql_flexible_server_firewall_rule", Path: "server_name"},
	{Child: "azurerm_mssql_managed_database", Path: "managed_instance_id"},
	{Child: "azurerm_mssql_database", Path: "server_id"},
	{Child: "azurerm_cdn_frontdoor_endpoint", Path: "cdn_frontdoor_profile_id"},
	{Child: "azurerm_cdn_frontdoor_route", Path: "cdn_frontdoor_endpoint_id"},
	{Child: "azurerm_api_management_api_operation", Path: "api_name"},
	{Child: "azurerm_api_management_api_policy", Path: "api_name"},
	{Child: "google_sql_database", Path: "instance"},
	{Child: "google_sql_user", Path: "instance"},
	{Child: "google_cloud_scheduler_job", Path: "http_target.uri"},
	{Child: "google_kms_crypto_key", Path: "key_ring"},
	{Child: "google_firestore_backup_schedule", Path: "database"},
	{Child: "google_alloydb_instance", Path: "cluster"},
	{Child: "google_cloud_run_v2_service_iam_member", Path: "name"},
	{Child: "azurerm_container_app_custom_domain", Path: "container_app_id"},
}

// ReadIns returns the read-in rules: each attribute whose referenced resource
// is read in place of the reference — the task definition an Amazon ECS service
// runs, and the one an EventBridge Scheduler schedule starts; the Azure OpenAI
// account an azurerm_cognitive_deployment serves its model from; the Redshift
// Serverless namespace a workgroup serves; and the Vertex AI index endpoint a
// deployed index is deployed to and the index it deploys. The list is the
// caller's own.
func ReadIns() []ReadIn {
	return slices.Clone(readIns)
}

// ParentLinks returns the parent links: each child attribute naming the
// resource the child is read as part of — a database, a configuration or a
// firewall rule of its server, a companion of an S3 bucket, a member of an
// Aurora cluster, the schedule starting a task definition or a job, the
// endpoint of a Front Door profile, a role bound on a Cloud Run service, a
// custom domain bound to a container app, and the like. A child whose attribute
// names several resources, or none the configuration declares, is read as part
// of none; the table's generator reads no such child as a Recipe's instance.
// The list is the caller's own.
func ParentLinks() []ParentLink {
	return slices.Clone(parentLinks)
}
