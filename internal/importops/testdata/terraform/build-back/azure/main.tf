terraform {
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 5.0"
    }
  }
}

variable "settings_name" {
  type        = string
  description = "the name of the configuration store, left to the service's own default when unset"
  default     = null
}

resource "azurerm_container_app" "api" {
  name                         = "orders-api"
  container_app_environment_id = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-orders/providers/Microsoft.App/managedEnvironments/cae-orders"
  resource_group_name          = "rg-orders"
  revision_mode                = "Single"

  template {
    container {
      name   = "api"
      image  = "ghcr.io/acme/orders-api:1.4.2"
      cpu    = 0.5
      memory = "1Gi"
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

resource "azurerm_storage_account" "archive" {
  name                     = "ordersarchive"
  resource_group_name      = "rg-orders"
  location                 = "westeurope"
  account_tier             = "Standard"
  account_replication_type = "LRS"

  tags = {
    note = "keeps $${literal} and {{ braces }}"
  }
}

resource "azurerm_app_configuration" "settings" {
  name                = var.settings_name
  resource_group_name = "rg-orders"
  location            = "westeurope"
  sku                 = "standard"

  tags = {
    note = "keeps $${literal} and {{ braces }}"
  }
}
