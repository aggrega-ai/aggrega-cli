terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.69"
    }
  }
}

module "jobs" {
  source = "REPOSITORY"

  name = "orders-jobs"
}

resource "aws_ssm_parameter" "jobs_url" {
  name  = "/orders/jobs-url"
  type  = "String"
  value = module.jobs.queue_url
}
