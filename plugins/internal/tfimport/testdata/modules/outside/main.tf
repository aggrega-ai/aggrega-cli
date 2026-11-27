module "shared" {
  source = "../shared"
}

resource "aws_sqs_queue" "jobs" {
  name = module.shared.queue_name
}
