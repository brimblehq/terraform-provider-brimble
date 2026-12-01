resource "brimble_config_file" "nginx" {
  project_id = brimble_service.web.id
  name       = "extra.conf"
  mount_path = "/etc/nginx/conf.d/extra.conf"
  visibility = "public"
  content    = file("${path.module}/extra.conf")
}
