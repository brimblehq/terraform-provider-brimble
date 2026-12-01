resource "brimble_autoscaling_group" "web" {
  name           = "web"
  min_containers = 2
  max_containers = 6
  max_cpu        = 70
  max_memory     = 80
}

resource "brimble_service" "web" {
  name                 = "web"
  environment_id       = brimble_environment.production.id
  region               = data.brimble_regions.all.items[0].id
  image                = "nginx:1.27"
  autoscaling_group_id = brimble_autoscaling_group.web.id
}
