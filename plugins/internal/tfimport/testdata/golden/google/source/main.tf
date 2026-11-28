variable "ledger_password" {
  type      = string
  sensitive = true
}

provider "google" {
  project = "acme-orders"
  region  = "europe-west1"
}

resource "google_cloud_run_v2_service" "api" {
  name     = "orders-api"
  location = "europe-west1"

  template {
    containers {
      image = "europe-docker.pkg.dev/acme-orders/apps/orders-api:1.4.2"

      ports {
        container_port = 8080
      }

      env {
        name  = "DB_HOST"
        value = module.orders_db.private_ip_address
      }
    }
  }
}

module "orders_db" {
  source  = "GoogleCloudPlatform/sql-db/google//modules/postgresql"
  version = "20.0.0"

  name             = "orders"
  project_id       = "acme-orders"
  database_version = "POSTGRES_16"
  tier             = "db-custom-1-3840"
  region           = "europe-west1"
}

resource "google_sql_database_instance" "ledger" {
  name             = "ledger"
  database_version = "POSTGRES_16"

  settings {
    tier = "db-custom-1-3840"
  }
}

resource "google_sql_database" "ledger" {
  name     = "ledger"
  instance = google_sql_database_instance.ledger.name
}

resource "google_sql_user" "ledger" {
  name     = "ledger"
  instance = google_sql_database_instance.ledger.name
  password = var.ledger_password
}
