resource "aws_instance" "web" {
  count = 2
  ami   = "ami-0123456789abcdef0"
}

output "ids" {
  value = aws_instance.web[*].id
}

output "ids_attribute_splat" {
  value = aws_instance.web.*.id
}
