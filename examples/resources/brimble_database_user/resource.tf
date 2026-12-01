resource "brimble_database_user" "reporting" {
  database_id = brimble_database.db.id
  username    = "reporting"
  permission  = "readonly"
  databases   = ["postgres"]
}

output "reporting_password" {
  value     = brimble_database_user.reporting.password
  sensitive = true
}
