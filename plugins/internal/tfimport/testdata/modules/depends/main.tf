resource "aws_iam_role" "db" {
  name = "db"
}

module "db" {
  source     = "./modules/db"
  depends_on = [aws_iam_role.db]
}

resource "aws_sqs_queue" "jobs" {
  name       = "jobs"
  depends_on = [module.db]
}
