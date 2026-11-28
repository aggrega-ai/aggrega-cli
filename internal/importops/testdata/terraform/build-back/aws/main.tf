terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.69"
    }
  }
}

variable "ledger_database" {
  type        = string
  description = "the database the ledger holds, left to the service's own default when unset"
  default     = null
}

resource "aws_cognito_user_pool" "users" {
  name                     = "orders-users"
  auto_verified_attributes = ["email"]

  tags = {
    team = "orders"
    note = "keeps $${literal} and {{ braces }}"
  }
}

resource "aws_ssm_parameter" "greeting" {
  name  = "/orders/greeting"
  type  = "String"
  value = "hello {{ name }}, the text $${keep} stays"
}

resource "aws_db_instance" "ledger" {
  identifier        = "ledger"
  engine            = "postgres"
  engine_version    = "16"
  instance_class    = "db.t4g.micro"
  allocated_storage = 20
  db_name           = var.ledger_database
  username          = "ledger"
}

resource "aws_vpc" "main" {
  cidr_block = "10.0.0.0/16"
}

resource "aws_glue_catalog_database" "orders" {
  name        = "orders_catalog"
  description = "the tables of the orders data lake"
}

resource "aws_bedrock_guardrail" "safe" {
  name                      = "orders-guardrail"
  blocked_input_messaging   = "The request is blocked."
  blocked_outputs_messaging = "The answer is blocked."
}
