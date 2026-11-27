data "aws_vpc" "main" {
  default = true
}

output "vpc_id" {
  value = data.aws_vpc.main.id
}

output "cidr" {
  value = data.aws_vpc.main.cidr_block_associations[0].cidr_block
}
