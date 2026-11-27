variable "env" {
  type = string
}

output "name" {
  value = "${var.env}-orders"
}

output "script" {
  value = <<-EOT
    #!/bin/sh
    echo ${var.env}
  EOT
}

output "port" {
  value = "port-${8080}"
}
