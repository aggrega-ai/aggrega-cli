terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.40"
    }
  }
}

provider "aws" {
  region = "eu-west-1"
}

variable "environment" {
  type        = string
  description = "the environment the orders service runs in"

  validation {
    condition     = contains(["dev", "prod"], var.environment)
    error_message = "dev or prod"
  }
}

variable "ledger_password" {
  type      = string
  sensitive = true
}

resource "aws_vpc" "main" {
  cidr_block = "10.0.0.0/16"
}

data "aws_subnets" "private" {
  filter {
    name   = "tag:Tier"
    values = ["private"]
  }
}

module "orders_db" {
  source  = "terraform-aws-modules/rds/aws"
  version = "6.1.0"

  identifier        = "orders-${var.environment}"
  engine            = "postgres"
  engine_version    = "16"
  instance_class    = "db.t4g.micro"
  allocated_storage = 20
  db_name           = "orders"
  username          = "orders"
}

module "report" {
  source  = "terraform-aws-modules/lambda/aws"
  version = "7.2.0"

  function_name = "orders-report"
  handler       = "index.handler"
  runtime       = "python3.12"

  environment_variables = {
    DB_HOST = module.orders_db.db_instance_address
  }
}

resource "aws_db_instance" "ledger" {
  identifier        = "ledger"
  engine            = "postgres"
  engine_version    = "16"
  instance_class    = "db.t4g.micro"
  allocated_storage = 20
  db_name           = "ledger"
  username          = "ledger"
  password          = var.ledger_password
}

resource "aws_ecs_cluster" "main" {
  name = "orders"
}

resource "aws_ecs_task_definition" "api" {
  family                   = "orders-api"
  cpu                      = 256
  memory                   = 512
  network_mode             = "awsvpc"
  requires_compatibilities = ["FARGATE"]
  container_definitions = jsonencode([
    {
      name         = "api"
      image        = "123456789012.dkr.ecr.eu-west-1.amazonaws.com/orders-api:1.4.2"
      portMappings = [{ containerPort = 8080 }]
      environment = [
        { name = "DB_HOST", value = aws_db_instance.ledger.address },
        { name = "STAGE", value = var.environment },
      ]
    },
  ])
}

resource "aws_ecs_service" "api" {
  name            = "orders-api"
  cluster         = aws_ecs_cluster.main.arn
  task_definition = aws_ecs_task_definition.api.arn
  desired_count   = 2

  load_balancer {
    target_group_arn = "arn:aws:elasticloadbalancing:eu-west-1:123456789012:targetgroup/orders/abc"
    container_name   = "api"
    container_port   = 8080
  }

  network_configuration {
    subnets = data.aws_subnets.private.ids
  }
}

output "ledger_address" {
  value = aws_db_instance.ledger.address
}
