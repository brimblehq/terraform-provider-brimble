terraform {
  required_providers {
    brimble = {
      source = "brimblehq/brimble"
    }
  }
}

provider "brimble" {}

data "brimble_regions" "all" {}

data "brimble_storage_regions" "all" {}

locals {
  region         = data.brimble_regions.all.items[0].id
  storage_region = data.brimble_storage_regions.all.items[0].id
}

resource "brimble_environment" "staging" {
  name = "Staging"
}

resource "brimble_database" "db" {
  name           = "app-db"
  environment_id = brimble_environment.staging.id
  region         = local.region
  engine         = "postgresql"
  version        = "17"
}

resource "brimble_service" "web" {
  name           = "web"
  environment_id = brimble_environment.staging.id
  region         = local.region
  image          = "nginx:1.27"
  port           = 80
}

resource "brimble_env_var" "database_url" {
  project_id = brimble_service.web.id
  name       = "DATABASE_URL"
  value      = brimble_database.db.connection_string
}

resource "brimble_bucket" "uploads" {
  name           = "uploads"
  region         = local.storage_region
  environment_id = brimble_environment.staging.id
  project_id     = brimble_service.web.id
}

resource "brimble_bucket_credential" "web" {
  bucket_id = brimble_bucket.uploads.id
  role      = "Editor"
}

output "web_url" {
  value = brimble_service.web.domain
}
