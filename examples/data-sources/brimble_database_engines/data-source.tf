data "brimble_database_engines" "all" {}

output "engines" {
  value = [for engine in data.brimble_database_engines.all.items : "${engine.engine} ${engine.version}"]
}
