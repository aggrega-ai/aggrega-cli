resource "aws_db_instance" "orders" {
  engine = "postgres"
}

output "address" {
  value = aws_db_instance.orders.address
}

output "endpoint" {
  value = "${aws_db_instance.orders.address}:5432"
}

output "name_tag" {
  value = aws_db_instance.orders.tags["Name"]
}

output "whole" {
  value = aws_db_instance.orders
}
