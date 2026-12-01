resource "brimble_bucket" "uploads" {
  name           = "uploads"
  region         = data.brimble_storage_regions.all.items[0].id
  environment_id = brimble_environment.production.id
  project_id     = brimble_service.web.id

  cors_rule = [{
    allowed_origins = ["https://example.com"]
    allowed_methods = ["GET", "PUT"]
  }]

  lifecycle_rule = [{
    prefix          = "tmp/"
    expiration_days = 7
  }]
}
