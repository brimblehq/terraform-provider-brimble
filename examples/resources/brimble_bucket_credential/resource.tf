resource "brimble_bucket_credential" "ci" {
  bucket_id = brimble_bucket.uploads.id
  role      = "ReadOnly"
}
