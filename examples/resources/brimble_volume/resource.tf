resource "brimble_volume" "data" {
  name   = "web-data"
  size   = 20
  region = local.web_region
}

resource "brimble_service" "web" {
  name           = "web"
  environment_id = brimble_environment.production.id
  region         = local.web_region
  image          = "nginx:1.27"

  volume = {
    id         = brimble_volume.data.id
    mount_path = "/data"
  }
}
