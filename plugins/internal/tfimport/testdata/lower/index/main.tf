resource "aws_sqs_queue" "q" {
  for_each = toset(["a", "b"])
  name     = each.key
}

resource "aws_sqs_queue" "main" {
  count = 2
  name  = "main-${count.index}"
}

resource "aws_sqs_queue" "dlq" {
  count = 2
  name  = "dlq-${count.index}"
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.main[count.index].arn
  })
}

output "a_arn" {
  value = aws_sqs_queue.q["a"].arn
}

output "first_url" {
  value = aws_sqs_queue.main[0].url
}
