resource "brimble_env_var" "database_url" {
  project_id = brimble_service.web.id
  name       = "DATABASE_URL"
  value      = brimble_database.db.connection_string
}
