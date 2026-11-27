variable "env" {
  type = string
}

module "db" {
  source = "./modules/db"
  name   = "orders-${var.env}"
}

resource "aws_sqs_queue" "events" {
  name = module.db.address
  tags = {
    port = module.db.settings.port
  }
}

output "db_address" {
  value = module.db.address
}
