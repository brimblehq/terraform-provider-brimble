resource "brimble_environment" "staging" {
  name         = "Staging"
  inherit_from = data.brimble_environment.production.id
}

data "brimble_environment" "production" {
  name = "Production"
}
