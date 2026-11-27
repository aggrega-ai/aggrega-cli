resource "google_project_service" "sql" {
  service = "sqladmin.googleapis.com"
}

module "db" {
  source           = "registry.terraform.io/GoogleCloudPlatform/sql-db/google//modules/postgresql"
  version          = "20.0.0"
  name             = "orders"
  database_version = "POSTGRES_15"
  providers = {
    google = google.eu
  }
  depends_on = [google_project_service.sql]
}
