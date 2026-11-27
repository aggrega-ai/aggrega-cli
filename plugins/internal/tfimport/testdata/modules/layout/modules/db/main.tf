variable "name" {
  type = string
}

module "label" {
  source  = "cloudposse/label/null"
  version = "~> 0.25"
  name    = var.name
}

resource "aws_db_instance" "this" {
  identifier = var.name
  engine     = "postgres"
}
