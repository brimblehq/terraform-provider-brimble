resource "brimble_service" "web" {
  name           = "web"
  environment_id = brimble_environment.production.id
  region         = data.brimble_regions.all.items[0].id
  image          = "nginx:1.27"
  port           = 80
  cpu            = 0.5
  memory         = 1

  health_check_path = "/health"
}

resource "brimble_service" "api" {
  name           = "api"
  environment_id = brimble_environment.production.id
  region         = data.brimble_regions.all.items[0].id

  repository = {
    git             = "GITHUB"
    name            = "acme/api"
    branch          = "main"
    installation_id = "12345678"
  }

  build_command = "npm run build"
  start_command = "npm start"
  port          = 3000

  persistent_disk = {
    size       = 10
    mount_path = "/data"
  }
}
