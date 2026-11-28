terraform {
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 4.0"
    }
  }
}

provider "azurerm" {
  features {}
}

variable "db_password" {
  type      = string
  sensitive = true
}

resource "azurerm_resource_group" "main" {
  name     = "rg-orders"
  location = "westeurope"
}

resource "azurerm_postgresql_flexible_server" "db" {
  name                   = "psql-orders"
  resource_group_name    = azurerm_resource_group.main.name
  location               = "westeurope"
  version                = "16"
  administrator_login    = "orders"
  administrator_password = var.db_password
  sku_name               = "B_Standard_B1ms"
  storage_mb             = 32768
}

resource "azurerm_postgresql_flexible_server_database" "orders" {
  name      = "orders"
  server_id = azurerm_postgresql_flexible_server.db.id
  charset   = "UTF8"
  collation = "en_US.utf8"
}

resource "azurerm_container_app_environment" "main" {
  name                = "cae-orders"
  location            = "westeurope"
  resource_group_name = azurerm_resource_group.main.name
}

resource "azurerm_container_app" "api" {
  name                         = "orders-api"
  container_app_environment_id = azurerm_container_app_environment.main.id
  resource_group_name          = azurerm_resource_group.main.name
  revision_mode                = "Single"

  template {
    container {
      name   = "api"
      image  = "ghcr.io/acme/orders-api:1.4.2"
      cpu    = 0.5
      memory = "1Gi"

      env {
        name  = "DB_HOST"
        value = azurerm_postgresql_flexible_server.db.fqdn
      }
    }
  }

  ingress {
    external_enabled = true
    target_port      = 8080

    traffic_weight {
      percentage      = 100
      latest_revision = true
    }
  }
}

module "bus" {
  source  = "Azure/avm-res-servicebus-namespace/azurerm"
  version = "0.5.0"

  name                = "sb-orders"
  location            = "westeurope"
  resource_group_name = azurerm_resource_group.main.name
  sku                 = "Standard"
  enable_telemetry    = true
}
