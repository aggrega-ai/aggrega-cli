resource "random_password" "db" {
  length  = 24
  special = false
}

resource "azurerm_postgresql_flexible_server" "db" {
  name                   = "psql-orders"
  resource_group_name    = "rg-orders"
  location               = "westeurope"
  version                = "16"
  administrator_login    = "orders"
  administrator_password = random_password.db.result
  sku_name               = "B_Standard_B1ms"
}
