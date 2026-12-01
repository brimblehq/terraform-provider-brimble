data "brimble_database_engines" "all" {}

data "brimble_regions" "all" {}

locals {
  database_region = [for region in data.brimble_regions.all.items : region.id if region.type == "database" && region.available][0]
}

resource "brimble_database" "db" {
  name           = "app-db"
  environment_id = brimble_environment.production.id
  region         = local.database_region
  engine         = "postgresql"
  version        = "17"
  allowed_ips    = ["203.0.113.0/24"]
}
