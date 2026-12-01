resource "brimble_volume" "data" {
  name   = "web-data"
  size   = 20
  region = data.brimble_regions.all.items[0].id
}

resource "brimble_service" "web" {
  name           = "web"
  environment_id = brimble_environment.production.id
  region         = data.brimble_regions.all.items[0].id
  image          = "nginx:1.27"

  volume = {
    id         = brimble_volume.data.id
    mount_path = "/data"
  }
}
