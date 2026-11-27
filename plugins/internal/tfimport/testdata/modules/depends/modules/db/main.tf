resource "aws_db_parameter_group" "this" {
  family = "postgres15"
}

resource "aws_db_instance" "this" {
  engine     = "postgres"
  depends_on = [aws_db_parameter_group.this]
}
