variable "environment" {
  type    = string
  default = "prod"
}

resource "aws_db_instance" "orders" {
  identifier        = "orders"
  engine            = "postgres"
  engine_version    = "16"
  instance_class    = "db.t4g.micro"
  allocated_storage = 20
  db_name           = "orders"
  username          = "orders"
}

resource "aws_ssm_parameter" "greeting" {
  name  = "/orders/greeting"
  type  = "String"
  value = "hello"
}
