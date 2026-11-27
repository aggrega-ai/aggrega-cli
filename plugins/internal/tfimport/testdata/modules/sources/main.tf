module "git" {
  source = "git::https://example.com/network.git//vpc?ref=v1.2.0"
  cidr   = "10.0.0.0/16"
}

module "github" {
  source = "github.com/acme/terraform-aws-queue?ref=v2.0.0"
}

module "oci" {
  source = "oci://registry.example.com/modules/net?tag=1.2.0"
}

module "private" {
  source  = "app.terraform.io/acme/vpc/aws"
  version = "3.1.0"
}

module "archive" {
  source = "https://example.com/modules/vpc.zip"
}

module "bucket" {
  source = "s3::https://s3.amazonaws.com/acme-modules/vpc.zip"
}
