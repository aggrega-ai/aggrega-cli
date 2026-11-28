terraform {
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 8.8"
    }
  }
}

variable "queue_name" {
  type        = string
  description = "the name of the queue, left to the service's own default when unset"
  default     = null
}

resource "google_cloud_run_v2_service" "api" {
  name     = "orders-api"
  location = "europe-west1"
  project  = "acme-orders"

  template {
    service_account = "orders-api@acme-orders.iam.gserviceaccount.com"

    vpc_access {
      network_interfaces {
        network    = "projects/acme-orders/global/networks/orders"
        subnetwork = "projects/acme-orders/regions/europe-west1/subnetworks/orders"
      }
    }

    containers {
      image = "europe-docker.pkg.dev/acme-orders/apps/orders-api:1.4.2"

      ports {
        container_port = 8080
      }
    }
  }
}

resource "google_bigquery_dataset" "orders" {
  dataset_id  = "orders"
  project     = "acme-orders"
  location    = "EU"
  description = "orders keeps $${literal} and {{ braces }}"
}

resource "google_cloud_tasks_queue" "jobs" {
  name     = var.queue_name
  location = "europe-west1"
  project  = "acme-orders"
}

resource "google_secret_manager_secret" "token" {
  secret_id = "orders-token"
  project   = "acme-orders"
  labels    = {}

  replication {
    auto {}
  }
}
