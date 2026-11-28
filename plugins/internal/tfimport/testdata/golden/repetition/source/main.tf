variable "with_archive" {
  type    = bool
  default = false
}

resource "aws_sqs_queue" "jobs" {
  count = 2
  name  = "jobs-${count.index}"
}

resource "aws_sqs_queue" "events" {
  for_each = toset(["orders", "payments"])
  name     = "events-${each.key}"
}

resource "aws_sqs_queue" "archive" {
  count = var.with_archive ? 1 : 0
  name  = "archive"
}

module "tenant" {
  source   = "./modules/tenant"
  for_each = toset(["acme", "globex"])

  name = each.key
}
