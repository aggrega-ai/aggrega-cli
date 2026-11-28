variable "name" {
  type = string
}

resource "aws_sqs_queue" "this" {
  name = "tenant-${var.name}"
}
