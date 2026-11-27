resource "aws_sqs_queue" "jobs" {
  name = "jobs"
}

moved {
  from = aws_sqs_queue.queue
  to   = aws_sqs_queue.jobs
}
