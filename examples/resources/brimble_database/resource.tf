data "brimble_database_engines" "all" {}

resource "brimble_database" "db" {
  name           = "app-db"
  environment_id = brimble_environment.production.id
  region         = data.brimble_regions.all.items[0].id
  engine         = "postgresql"
  version        = "17"
  allowed_ips    = ["203.0.113.0/24"]
}
