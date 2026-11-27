module "app" {
  source  = "./modules/app"
  db_name = "orders"
}

output "db" {
  value = module.app.db_address
}

data "aws_region" "current" {}
