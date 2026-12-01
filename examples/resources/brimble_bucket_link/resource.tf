resource "brimble_bucket_link" "worker" {
  bucket_id  = brimble_bucket.uploads.id
  project_id = brimble_service.worker.id
}
