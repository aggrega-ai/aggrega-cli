module "exact" {
  source  = "terraform-aws-modules/rds/aws"
  version = "6.1.0"
}

module "pinned" {
  source  = "terraform-aws-modules/rds/aws"
  version = "= 6.1.0"
}

module "ranged" {
  source  = "terraform-aws-modules/rds/aws"
  version = "~> 6.0"
}

module "tofu" {
  source  = "terraform-aws-modules/rds/aws"
  version = "~> 6.0"
}

module "unrecorded" {
  source  = "terraform-aws-modules/rds/aws"
  version = "~> 6.0"
}
