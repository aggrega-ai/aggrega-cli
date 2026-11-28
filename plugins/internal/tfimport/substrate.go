// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import "github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"

// What the decision on a resource of each group of types says beside its
// class. A resource the draft leaves to the operator is no resource of the
// configuration the build writes, so no reference can name it there: the key
// of an instance reading it is left for the Release's answers file, the
// comment above it naming the resource.
const (
	leftForAnswers = ", which the Release leaves for its answers file, the comment above the key naming the " +
		"resource"
	networkSays = "the network a component runs in is the operator's: a Recipe of the catalog takes a network, " +
		"its subnets and its firewall rules by their IDs or names under infra.overrides" + leftForAnswers
	hostSays = "a cluster, a virtual machine or a group of them is a host the components run on, not a " +
		"component of an Aggregate"
	identitySays = "identity and access are the operator's: a Recipe of the catalog takes a role, an identity " +
		"or a service account by its ID under infra.overrides" + leftForAnswers + ", and the operator grants it " +
		"its permissions"
	clusterSays = "the Amazon ECS cluster a service runs in is the operator's: the Amazon ECS Recipes take it " +
		"by its name or ARN under infra.overrides.cluster" + leftForAnswers
	logSays = "a log group or a workspace collecting logs is the operator's: the compute Recipes send to one " +
		"named under infra.overrides, as awslogs_group" + leftForAnswers
	subnetGroupSays = "the subnet group a database or a cache is placed in is the operator's: the RDS, Aurora " +
		"and ElastiCache Recipes take it by name under infra.overrides.subnet_group" + leftForAnswers
	loadBalancerSays = "a load balancer and its listeners are the operator's: the server Recipe on Amazon ECS " +
		"registers its tasks with a target group of it, which the operator names under " +
		"infra.overrides.target_group_arn"
	scalingSays = "scaling a service is the operator's: the Recipes of the catalog keep the count of tasks " +
		"their infra names, and a scaling target and its policies are applied to the deployed service outside " +
		"the draft"
	permissionSays = "a permission to invoke a function is the operator's: the function Recipe grants none, " +
		"and each caller the function serves is granted it outside the draft"
	zoneSays = "the DNS zone a record is written in is the operator's: the DNS record Recipes take it by its " +
		"name or ID under infra.overrides" + leftForAnswers
	environmentSays = "the environment or plan a compute resource runs in is the operator's: the Container " +
		"Apps and App Service Recipes take it by its ID under infra.overrides" + leftForAnswers
	resourceGroupSays = "the resource group, the project and the APIs it enables are the operator's: a Recipe " +
		"of the catalog takes the resource group or the project by name under infra.overrides" + leftForAnswers
	apiManagementSays = "the API Management service is the operator's: the Recipe of " +
		"core/gateway/azure-api-management adds its API to the service infra.api_management_name names, which " +
		"it reads and does not create" + leftForAnswers
	targetGroupSays = "a target group is the operator's load balancer's: the server Recipe on Amazon ECS takes " +
		"one by its ARN under infra.overrides.target_group_arn, or registers its tasks with the one the " +
		"core/public-ingress attachment of the instance renders beside a listener rule of its own, so set " +
		"infra.overrides.target_group_arn in the Release to the ARN of a target group of the operator's load " +
		"balancer, or attach core/public-ingress to the instance in the Aggregate"
	listenerRuleSays = "a listener rule forwarding to a target group is the operator's load balancer's, as the " +
		"target group is, or the one the core/public-ingress attachment of a server on Amazon ECS renders, " +
		"routing the attachment's host, so attach core/public-ingress to the server's instance in the Aggregate " +
		"where the rule publishes it"
	parameterGroupSays = "the RDS, Aurora and ElastiCache Recipes take a parameter group by name under " +
		"infra.overrides and create none, so the group's parameters are not carried: the name an instance " +
		"reads of it is left for the operator, who creates the group outside the draft"
	frontDoorSays = "the Front Door Recipe writes its profile's one origin group and origin from the host the " +
		"Aggregate's upstream connection publishes, and its security policy from infra.waf_policy_id, so none " +
		"the configuration writes is carried"
	lockSays = "a management lock is the operator's: no Recipe of the catalog writes one, so apply it to the " +
		"deployed resource outside the draft"
	diagnosticsSays = "a diagnostic setting is the operator's: no Recipe of the catalog writes one, so send the " +
		"deployed resource's logs and metrics outside the draft"
)

// typeRules are the terraform format's type rules, which a node takes the
// first of matching its type: an exact rule, and a longer prefix, precede a
// shorter prefix covering them. They leave to the operator the substrate a
// configuration may create on Amazon Web Services, Azure and Google Cloud —
// the network, the clusters and virtual machines the components run on,
// identity and access, the Amazon ECS cluster, log groups and workspaces,
// subnet groups, load balancers and their listeners, scaling, a function's
// invoke permissions, the DNS zone a record is written in, the environment a
// container app or web app runs in, resource groups, projects and the APIs
// they enable, and the API Management service — and carry none of a target
// group and a listener rule, which the operator's load balancer holds or the
// core/public-ingress attachment of a server on Amazon ECS renders, a
// parameter group, the origins and security policy of a Front Door profile, a
// management lock and a diagnostic setting. A resource of every other type is
// classed as any other is.
var typeRules = []cloudimport.TypeRule{
	{Type: "aws_vpc", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_vpc_*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_subnet", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_security_group*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_internet_gateway", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_egress_only_internet_gateway", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_nat_gateway", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_eip", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_route", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_route_table*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_network_acl*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_network_interface*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_default_*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "aws_instance", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "aws_launch_template", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "aws_autoscaling_*", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "aws_eks_*", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "aws_ecs_cluster", Class: cloudimport.ClassSubstrate, Says: clusterSays},
	{Type: "aws_ecs_cluster_capacity_providers", Class: cloudimport.ClassSubstrate, Says: clusterSays},
	{Type: "aws_iam_*", Class: cloudimport.ClassSubstrate, Says: identitySays},
	{Type: "aws_cloudwatch_log_group", Class: cloudimport.ClassSubstrate, Says: logSays},
	{Type: "aws_db_subnet_group", Class: cloudimport.ClassSubstrate, Says: subnetGroupSays},
	{Type: "aws_elasticache_subnet_group", Class: cloudimport.ClassSubstrate, Says: subnetGroupSays},
	{Type: "aws_lb", Class: cloudimport.ClassSubstrate, Says: loadBalancerSays},
	{Type: "aws_alb", Class: cloudimport.ClassSubstrate, Says: loadBalancerSays},
	{Type: "aws_lb_listener", Class: cloudimport.ClassSubstrate, Says: loadBalancerSays},
	{Type: "aws_alb_listener", Class: cloudimport.ClassSubstrate, Says: loadBalancerSays},
	{Type: "aws_lb_target_group", Class: cloudimport.ClassNotCarried, Says: targetGroupSays},
	{Type: "aws_lb_listener_rule", Class: cloudimport.ClassNotCarried, Says: listenerRuleSays},
	{Type: "aws_appautoscaling_*", Class: cloudimport.ClassSubstrate, Says: scalingSays},
	{Type: "aws_lambda_permission", Class: cloudimport.ClassSubstrate, Says: permissionSays},
	{Type: "aws_route53_zone", Class: cloudimport.ClassSubstrate, Says: zoneSays},
	{Type: "aws_db_parameter_group", Class: cloudimport.ClassNotCarried, Says: parameterGroupSays},
	{Type: "aws_rds_cluster_parameter_group", Class: cloudimport.ClassNotCarried, Says: parameterGroupSays},
	{Type: "aws_elasticache_parameter_group", Class: cloudimport.ClassNotCarried, Says: parameterGroupSays},

	{Type: "azurerm_resource_group", Class: cloudimport.ClassSubstrate, Says: resourceGroupSays},
	{Type: "azurerm_virtual_network*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_subnet*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_network_security_group", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_network_security_rule", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_network_interface*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_public_ip", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_nat_gateway*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_route_table", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_private_endpoint", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_private_dns_zone*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "azurerm_dns_zone", Class: cloudimport.ClassSubstrate, Says: zoneSays},
	{Type: "azurerm_user_assigned_identity", Class: cloudimport.ClassSubstrate, Says: identitySays},
	{Type: "azurerm_role_assignment", Class: cloudimport.ClassSubstrate, Says: identitySays},
	{Type: "azurerm_role_definition", Class: cloudimport.ClassSubstrate, Says: identitySays},
	{Type: "azurerm_log_analytics_workspace", Class: cloudimport.ClassSubstrate, Says: logSays},
	{Type: "azurerm_container_app_environment*", Class: cloudimport.ClassSubstrate, Says: environmentSays},
	{Type: "azurerm_service_plan", Class: cloudimport.ClassSubstrate, Says: environmentSays},
	{Type: "azurerm_kubernetes_cluster*", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "azurerm_linux_virtual_machine*", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "azurerm_windows_virtual_machine*", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "azurerm_virtual_machine*", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "azurerm_orchestrated_virtual_machine_scale_set", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "azurerm_api_management", Class: cloudimport.ClassSubstrate, Says: apiManagementSays},
	{Type: "azurerm_cdn_frontdoor_origin_group", Class: cloudimport.ClassNotCarried, Says: frontDoorSays},
	{Type: "azurerm_cdn_frontdoor_origin", Class: cloudimport.ClassNotCarried, Says: frontDoorSays},
	{Type: "azurerm_cdn_frontdoor_security_policy", Class: cloudimport.ClassNotCarried, Says: frontDoorSays},
	{Type: "azurerm_management_lock", Class: cloudimport.ClassNotCarried, Says: lockSays},
	{Type: "azurerm_monitor_diagnostic_setting", Class: cloudimport.ClassNotCarried, Says: diagnosticsSays},

	{Type: "google_project", Class: cloudimport.ClassSubstrate, Says: resourceGroupSays},
	{Type: "google_project_service", Class: cloudimport.ClassSubstrate, Says: resourceGroupSays},
	{Type: "google_project_iam_*", Class: cloudimport.ClassSubstrate, Says: identitySays},
	{Type: "google_service_account*", Class: cloudimport.ClassSubstrate, Says: identitySays},
	{Type: "google_compute_network", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "google_compute_subnetwork", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "google_compute_firewall", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "google_compute_router*", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "google_compute_address", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "google_compute_global_address", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "google_service_networking_connection", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "google_vpc_access_connector", Class: cloudimport.ClassSubstrate, Says: networkSays},
	{Type: "google_dns_managed_zone", Class: cloudimport.ClassSubstrate, Says: zoneSays},
	{Type: "google_container_cluster", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "google_container_node_pool", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "google_compute_instance*", Class: cloudimport.ClassSubstrate, Says: hostSays},
	{Type: "google_compute_region_instance*", Class: cloudimport.ClassSubstrate, Says: hostSays},
}
