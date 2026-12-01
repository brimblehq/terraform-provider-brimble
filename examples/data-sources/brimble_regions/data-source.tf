data "brimble_regions" "all" {}

output "regions" {
  value = [for region in data.brimble_regions.all.items : region.name if region.available]
}
