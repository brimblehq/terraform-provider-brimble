data "brimble_storage_regions" "all" {}

output "storage_regions" {
  value = data.brimble_storage_regions.all.items[*].name
}
