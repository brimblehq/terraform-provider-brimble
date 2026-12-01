resource "brimble_alert_rule" "cpu" {
  project_id       = brimble_service.web.id
  name             = "High CPU"
  metric           = "cpu_usage_percent"
  condition        = "above"
  threshold        = 85
  duration_seconds = 300
}
