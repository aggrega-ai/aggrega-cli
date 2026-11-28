variable "audit_enabled" {
  type        = bool
  description = "whether the audit queue is created, left unset to follow the environment"
  default     = null
}

resource "aws_sqs_queue" "audit" {
  count = var.audit_enabled ? 1 : 0
  name  = "orders-audit"
}
