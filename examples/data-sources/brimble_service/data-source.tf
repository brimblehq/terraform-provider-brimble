data "brimble_service" "web" {
  id = "web"
}

output "web_url" {
  value = data.brimble_service.web.domain
}
