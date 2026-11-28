terraform {
  required_providers {
    google = {
      source = "hashicorp/google"
    }
    google-beta = {
      source = "hashicorp/google-beta"
    }
  }
}

provider "google" {
  alias   = "us"
  project = "acme-orders"
  region  = "us-central1"
}

provider "google" {
  alias       = "eu"
  region      = "europe-west1"
  credentials = "deploy.json"
}

provider "google-beta" {
  project = "acme-beta"
}

provider "aws" {
  alias  = "west"
  region = "eu-west-1"
}

resource "google_cloud_run_v2_service" "api" {
  provider = google.us
  name     = "orders-api"

  template {
    containers {
      image = "us-docker.pkg.dev/acme-orders/apps/orders-api:1.4.2"
    }
  }
}

resource "google_cloud_run_v2_service" "web" {
  provider = google.eu
  name     = "orders-web"

  template {
    containers {
      image = "europe-docker.pkg.dev/acme-orders/apps/orders-web:2.0.0"
    }
  }
}

resource "google_bigtable_instance" "assets" {
  provider = google-beta
  name     = "assets"
}

resource "aws_sqs_queue" "jobs" {
  provider = aws.west
  name     = "orders-jobs"
}
