terraform {
  required_providers {
    aws = {
      source = "hashicorp/aws"
    }
  }
}

resource "aws_cognito_user_pool" "users" {
  name                     = "orders-users"
  auto_verified_attributes = ["email"]
  alias_attributes         = ["email", "preferred_username"]
}

resource "aws_ssm_parameter" "schema" {
  name  = "/orders/graphql-schema"
  type  = "String"
  value = "type Query { order(id: ID!): String }"
}

resource "aws_appsync_graphql_api" "api" {
  name                = "orders"
  authentication_type = "AMAZON_COGNITO_USER_POOLS"
  schema              = aws_ssm_parameter.schema.value

  user_pool_config {
    user_pool_id   = aws_cognito_user_pool.users.id
    default_action = "ALLOW"
    aws_region     = "eu-west-1"
  }

  additional_authentication_provider {
    authentication_type = "API_KEY"
  }

  additional_authentication_provider {
    authentication_type = "AMAZON_COGNITO_USER_POOLS"

    user_pool_config {
      user_pool_id = aws_cognito_user_pool.users.id
    }
  }

  tags = {
    team = "orders"
  }
}

resource "aws_wafv2_ip_set" "office" {
  name               = "orders-office"
  scope              = "REGIONAL"
  ip_address_version = "IPV4"
  addresses          = ["203.0.113.0/24", "198.51.100.0/24"]
}
