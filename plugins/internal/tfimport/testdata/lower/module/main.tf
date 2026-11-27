module "db" {
  source  = "terraform-aws-modules/rds/aws"
  version = "6.1.0"
}

module "queue" {
  source = "./modules/queue"
}

output "db_endpoint" {
  value = module.db.db_instance_endpoint
}

output "queue_url" {
  value = module.queue.url
}

output "queue_host" {
  value = module.queue.settings.host
}

output "db_whole" {
  value = module.db
}
