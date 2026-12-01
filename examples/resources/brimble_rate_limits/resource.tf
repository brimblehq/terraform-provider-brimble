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
