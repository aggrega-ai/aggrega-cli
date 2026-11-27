variable "open" {
  type = string
}

variable "strict" {
  type     = string
  nullable = false
  default  = "kept"
}
