output "huge" {
  value = 1e600000000
}

output "tiny" {
  value = 1e-600000000
}

output "huge_computed" {
  value = 1e600000000 + 0
}

output "tiny_computed" {
  value = 1e-600000000 * 1
}

output "huge_text" {
  value = "n-${1e600000000}"
}

output "tiny_text" {
  value = "n-${1e-600000000}"
}

output "as_written" {
  value = 1.50
}

output "decimal_text" {
  value = "n-${1.50}"
}

output "compared_text" {
  value = "n-${1e600000000}" == "n"
}
