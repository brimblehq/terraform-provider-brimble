resource "brimble_log_drain" "https" {
  name    = "logs"
  url     = "https://logs.example.com/ingest"
  headers = { Authorization = "Bearer ${var.log_token}" }
  sources = ["app", "http"]
}

resource "brimble_log_drain" "archive" {
  name = "archive"
  type = "s3"

  s3 = {
    storage_bucket_id = brimble_bucket.logs.id
    key_prefix        = "brimble"
  }
}

variable "log_token" {
  type      = string
  sensitive = true
}
