resource "brimble_log_drain_subscription" "web" {
  project_id = brimble_service.web.id
  drain_id   = brimble_log_drain.https.id
}
