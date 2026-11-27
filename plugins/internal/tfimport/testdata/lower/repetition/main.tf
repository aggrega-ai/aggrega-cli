resource "aws_sqs_queue" "numbered" {
  count = 2
  name  = "numbered-${count.index}"
}

resource "aws_sqs_queue" "keyed" {
  for_each = {
    fast = { delay = 0 }
    slow = { delay = 90 }
  }
  name          = each.key
  delay_seconds = each.value.delay
}
