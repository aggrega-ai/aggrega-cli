variable "env" {
  type = string
}

locals {
  name  = "orders-${var.env}"
  alias = local.name
  team  = "platform"
  tags = {
    team = local.team
    env  = var.env
  }
}

locals {
  first    = local.second
  second   = local.first
  computed = upper("a")
}

output "alias" {
  value = local.alias
}

output "team_tag" {
  value = local.tags.team
}

output "tags" {
  value = local.tags
}

output "cycle" {
  value = local.first
}

output "missing" {
  value = local.absent
}

output "computed_part" {
  value = local.computed.part
}
