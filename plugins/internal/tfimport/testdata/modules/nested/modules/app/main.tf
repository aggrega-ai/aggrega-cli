variable "db_name" {
  type = string
}

module "db" {
  source = "../db"
  name   = var.db_name
}

resource "aws_ecs_service" "this" {
  name = "app"
  tags = {
    db = module.db.address
  }
}

output "db_address" {
  value = module.db.address
}
