resource "brimble_domain" "www" {
  project_id = brimble_service.web.id
  name       = "www.example.com"
}

output "dns_records" {
  value = brimble_domain.www.dns_records
}
