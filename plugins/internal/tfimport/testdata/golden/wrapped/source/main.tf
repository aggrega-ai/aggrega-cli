module "http" {
  source  = "terraform-aws-modules/apigateway-v2/aws"
  version = "~> 5.0"

  name               = "orders-http"
  protocol_type      = "HTTP"
  create_domain_name = false
}

module "jobs" {
  source  = "app.terraform.io/acme/sqs-queue/aws"
  version = "1.4.0"

  name = "orders-jobs"
}

module "vault" {
  source  = "Azure/avm-res-keyvault-vault/azurerm"
  version = "0.9.1"

  name                = "kv-orders"
  location            = "westeurope"
  resource_group_name = "rg-orders"
  tenant_id           = "00000000-0000-0000-0000-000000000000"
  enable_telemetry    = true
}

module "report" {
  source  = "terraform-aws-modules/lambda/aws"
  version = "7.2.0"

  function_name = "orders-report"

  environment_variables = {
    API_ENDPOINT = module.http.api_endpoint
    JOBS_URL     = module.jobs.queue_url
  }
}
