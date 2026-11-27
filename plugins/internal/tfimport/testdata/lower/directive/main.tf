variable "formal" {
  type = bool
}

variable "names" {
  type = list(string)
}

output "greeting" {
  value = "hello %{ if var.formal }sir%{ else }you%{ endif }"
}

output "roster" {
  value = "%{ for n in var.names }${n} %{ endfor }"
}
