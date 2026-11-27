variable "name" {
  type = string
}

variable "size" {
  type    = number
  default = 20
}

variable "engine" {
  type = string
}

resource "aws_db_instance" "this" {
  identifier        = var.name
  allocated_storage = var.size
  engine            = var.engine
}

output "address" {
  value = aws_db_instance.this.address
}

output "settings" {
  value = {
    port = 5432
  }
}
