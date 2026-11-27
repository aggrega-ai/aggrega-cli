variable "env" {
  type = string
}

variable "db" {
  type = object({
    host = string
    port = number
  })
}

output "env" {
  value = var.env
}

output "host" {
  value = var.db.host
}
