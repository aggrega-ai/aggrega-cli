resource "aws_ssm_parameter" "escapes" {
  interpolation = "$${x}"
  directive     = "%%{x}"
  go_template   = "{{ .Values }}"
}
