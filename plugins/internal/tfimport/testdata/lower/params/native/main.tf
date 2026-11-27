variable "name" {
  type        = string
  description = "the queue's name"
  default     = "orders"
}

variable "size" {
  type    = number
  default = 2.50
}

variable "enabled" {
  type    = bool
  default = true
}

variable "zones" {
  type    = list(string)
  default = ["a", "b"]
}

variable "ids" {
  type = set(string)
}

variable "pair" {
  type = tuple([string, number])
}

variable "tags" {
  type = map(string)
  default = {
    team = "platform"
    env  = "prod"
  }
}

variable "db" {
  type = object({
    host = string
  })
}

variable "anything" {
  type = any
}

variable "untyped" {}

variable "password" {
  type      = string
  sensitive = true
}

variable "region" {
  type     = string
  nullable = false
  default  = "eu-west-1"

  validation {
    condition     = length(var.region) > 0
    error_message = "The region must not be empty."
  }
}

variable "computed" {
  type    = string
  default = upper("x")
}

variable "optional" {
  type    = string
  default = null
}

variable "escaped" {
  type        = string
  description = "a $${literal}"
  default     = "$${x}"
}

variable "guarded" {
  type      = string
  sensitive = 1*"1e600000000" == 1
}

variable "product" {
  type    = number
  default = 1*"1e600000000"
}
