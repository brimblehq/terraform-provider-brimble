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
  web_region      = [for region in data.brimble_regions.all.items : region.id if region.type == "web" && region.available][0]
  database_region = [for region in data.brimble_regions.all.items : region.id if region.type == "database" && region.available][0]
  storage_region  = data.brimble_storage_regions.all.items[0].id
}

resource "brimble_environment" "staging" {
  name = "Staging"
}

resource "brimble_database" "db" {
  name           = "app-db"
  environment_id = brimble_environment.staging.id
  region         = local.database_region
  engine         = "postgresql"
  version        = "17"
}

resource "brimble_service" "web" {
  name           = "web"
  environment_id = brimble_environment.staging.id
  region         = local.web_region
  image          = "nginx:1.27"
  port           = 80

  autoscaling_group_id = brimble_autoscaling_group.web.id
  volume = {
    id         = brimble_volume.data.id
    mount_path = "/data"
  }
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

resource "brimble_autoscaling_group" "web" {
  name           = "web"
  min_containers = 1
  max_containers = 4
  max_cpu        = 70
  max_memory     = 80
}

resource "brimble_volume" "data" {
  name   = "web-data"
  size   = 10
  region = local.web_region
}

resource "brimble_alert_rule" "cpu" {
  project_id       = brimble_service.web.id
  name             = "High CPU"
  metric           = "cpu_usage_percent"
  condition        = "above"
  threshold        = 85
  duration_seconds = 300
}

resource "brimble_log_drain" "logs" {
  name    = "logs"
  url     = "https://logs.example.com/ingest"
  headers = { Authorization = "Bearer ${var.log_token}" }
}

resource "brimble_log_drain_subscription" "web" {
  project_id = brimble_service.web.id
  drain_id   = brimble_log_drain.logs.id
}

resource "brimble_database_user" "reporting" {
  database_id = brimble_database.db.id
  username    = "reporting"
  permission  = "readonly"
  databases   = ["postgres"]
}

resource "brimble_networking" "web" {
  project_id      = brimble_service.web.id
  hsts            = true
  x_frame_options = "SAMEORIGIN"
}

resource "brimble_rate_limits" "web" {
  project_id = brimble_service.web.id
  zones = [{
    name    = "login"
    key     = "ip.src"
    window  = "60s"
    events  = 10
    methods = ["POST"]
    paths   = ["/login"]
  }]
}

resource "brimble_config_file" "nginx" {
  project_id = brimble_service.web.id
  name       = "extra.conf"
  mount_path = "/etc/nginx/conf.d/extra.conf"
  content    = file("${path.module}/extra.conf")
}

variable "log_token" {
  type      = string
  sensitive = true
}

output "web_url" {
  value = brimble_service.web.domain
}
