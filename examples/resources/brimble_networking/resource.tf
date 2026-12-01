resource "brimble_networking" "web" {
  project_id      = brimble_service.web.id
  hsts            = true
  x_frame_options = "SAMEORIGIN"
  bypass_cache    = false
}
