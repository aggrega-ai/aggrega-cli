variable "on" {
  type = bool
}

variable "names" {
  type = list(string)
}

variable "settings" {
  type = map(string)
}

variable "n" {
  type = number
}

output "workspace" {
  value = terraform.workspace
}

output "upper" {
  value = upper("a")
}

output "lookup" {
  value = lookup(var.settings, "tier", "basic")
}

output "conditional" {
  value = var.on ? "a" : "b"
}

output "for" {
  value = [for s in var.names : upper(s)]
}

output "module_path" {
  value = path.module
}

output "operation" {
  value = var.n + 1
}

output "terraform_other" {
  value = terraform.applying
}
