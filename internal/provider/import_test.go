package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const workspace = `
resource "brimble_database" "db" {
  name           = "app-db"
  environment_id = brimble_environment.production.id
  region         = "region-1"
  engine         = "postgresql"
  version        = "17"
}

resource "brimble_database_user" "reporting" {
  database_id = brimble_database.db.id
  username    = "reporting"
  permission  = "readonly"
  databases   = ["app"]
}

resource "brimble_env_var" "url" {
  project_id = brimble_service.api.id
  name       = "DATABASE_URL"
  value      = "postgres://db"
}

resource "brimble_bucket" "uploads" {
  name           = "uploads"
  region         = "abj"
  environment_id = brimble_environment.production.id
}

resource "brimble_bucket_link" "api" {
  bucket_id  = brimble_bucket.uploads.id
  project_id = brimble_service.api.id
}

resource "brimble_volume" "data" {
  name   = "data"
  size   = 20
  region = "region-1"
}

resource "brimble_autoscaling_group" "web" {
  name           = "web"
  min_containers = 2
  max_containers = 6
  max_cpu        = 70
  max_memory     = 80
}

resource "brimble_alert_rule" "cpu" {
  project_id       = brimble_service.api.id
  name             = "High CPU"
  metric           = "cpu_usage_percent"
  condition        = "above"
  threshold        = 85
  duration_seconds = 300
}

resource "brimble_log_drain" "logs" {
  name = "logs"
  url  = "https://logs.example.com"
}

resource "brimble_log_drain_subscription" "api" {
  project_id = brimble_service.api.id
  drain_id   = brimble_log_drain.logs.id
}

resource "brimble_networking" "api" {
  project_id = brimble_service.api.id
}

resource "brimble_rate_limits" "api" {
  project_id = brimble_service.api.id
}

resource "brimble_config_file" "nginx" {
  project_id = brimble_service.api.id
  name       = "nginx.conf"
  mount_path = "/etc/nginx/nginx.conf"
  content    = "worker_processes 1;"
}
`

func importStep(name, id string, ignore ...string) resource.TestStep {
	return resource.TestStep{
		ResourceName:            name,
		ImportState:             true,
		ImportStateId:           id,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: ignore,
	}
}

func failedImport(name, id, message string) resource.TestStep {
	return resource.TestStep{ResourceName: name, ImportState: true, ImportStateId: id, ExpectError: regexp.MustCompile(message)}
}

func TestImportByName(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(imageService("") + workspace)},
			importStep("brimble_environment.production", "Production"),
			importStep("brimble_environment.production", "production"),
			importStep("brimble_service.api", "api", "deploy_on_change"),
			importStep("brimble_service.api", "production/api", "deploy_on_change"),
			importStep("brimble_database.db", "app-db", "password", "allowed_ips", "engine", "version"),
			importStep("brimble_database_user.reporting", "app-db/reporting", "password"),
			importStep("brimble_env_var.url", "api/production/DATABASE_URL"),
			importStep("brimble_bucket.uploads", "uploads"),
			importStep("brimble_bucket_link.api", "uploads/api"),
			importStep("brimble_volume.data", "data"),
			importStep("brimble_autoscaling_group.web", "web"),
			importStep("brimble_alert_rule.cpu", "api/High CPU"),
			importStep("brimble_log_drain.logs", "logs"),
			importStep("brimble_log_drain_subscription.api", "api/logs"),
			importStep("brimble_networking.api", "api"),
			importStep("brimble_rate_limits.api", "api"),
			importStep("brimble_config_file.nginx", "api/nginx.conf"),
		},
	})
}

func TestImportReportsWhatItCanNotFind(t *testing.T) {
	core := newFakeCore(t)
	staging := `
resource "brimble_environment" "staging" {
  name = "Staging"
}

resource "brimble_service" "staging_api" {
  name           = "api"
  environment_id = brimble_environment.staging.id
  region         = "region-1"
  image          = "ghcr.io/acme/api:1.0"
}

resource "brimble_log_drain" "copy" {
  name = "logs"
  url  = "https://copy.example.com"
}
`
	failing := func(route string, step resource.TestStep) resource.TestStep {
		step.PreConfig = func() { core.fail(route) }
		return step
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(imageService("") + workspace + staging)},
			failedImport("brimble_service.api", "api", `"api" exists in production, staging; import it as <environment>/api`),
			importStep("brimble_service.staging_api", "staging/api", "deploy_on_change"),
			failedImport("brimble_service.api", "missing", `no service or database named "missing" in this workspace`),
			failedImport("brimble_service.api", "staging/missing", `no service or database named "missing" in environment "staging"`),
			failedImport("brimble_service.api", "aaaaaaaaaaaaaaaaaaaaaaaa", "Unable to find the service"),
			failedImport("brimble_log_drain.logs", "logs", `2 log drains are named "logs"; import it by ID instead`),
			failedImport("brimble_alert_rule.cpu", "production/api/Missing", `no alert rule named "Missing"`),
			failedImport("brimble_alert_rule.cpu", "nope", "Invalid import ID"),
			failedImport("brimble_config_file.nginx", "nope", "Invalid import ID"),
			failedImport("brimble_database_user.reporting", "nope", "Invalid import ID"),
			failedImport("brimble_log_drain_subscription.api", "nope", "Invalid import ID"),
			failedImport("brimble_env_var.url", "api/DATABASE_URL", "Invalid import ID"),
			failedImport("brimble_bucket_link.api", "nope", "Invalid import ID"),
			failing("GET /v1/environments", failedImport("brimble_service.api", "production/api", "Unable to find the service")),
			failing("GET /v1/projects/:id", failedImport("brimble_service.api", "production/api", "Unable to find the service")),
			failing("GET /v1/environments", failedImport("brimble_database.db", "app-db", "Unable to find the database")),
			failing("GET /v1/environments", failedImport("brimble_environment.production", "production", "Unable to list environments")),
			failedImport("brimble_environment.production", "Nowhere", "Unable to find the environment"),
			failing("GET /v1/environments", failedImport("brimble_networking.api", "api", "Unable to find the service")),
			failing("GET /v1/environments", failedImport("brimble_rate_limits.api", "api", "Unable to find the service")),
			failing("GET /v1/storage/buckets", failedImport("brimble_bucket.uploads", "uploads", "Unable to list buckets")),
			failedImport("brimble_bucket.uploads", "missing", "Unable to find the bucket"),
			failing("GET /v1/volumes", failedImport("brimble_volume.data", "data", "Unable to list volumes")),
			failedImport("brimble_volume.data", "missing", "Unable to find the volume"),
			failing("GET /v1/autoscaling", failedImport("brimble_autoscaling_group.web", "web", "Unable to list autoscaling groups")),
			failedImport("brimble_autoscaling_group.web", "missing", "Unable to find the autoscaling group"),
			failing("GET /v1/drains", failedImport("brimble_log_drain.logs", "logs", "Unable to list log drains")),
			failing("GET /v1/environments", failedImport("brimble_alert_rule.cpu", "api/High CPU", "Unable to find the service")),
			failing("GET /v1/projects/:id/alert-rules", failedImport("brimble_alert_rule.cpu", "production/api/High CPU", "Unable to list alert rules")),
			failing("GET /v1/environments", failedImport("brimble_config_file.nginx", "api/nginx.conf", "Unable to find the service")),
			failing("GET /v1/projects/:id/config-files", failedImport("brimble_config_file.nginx", "production/api/nginx.conf", "Unable to list config files")),
			failedImport("brimble_config_file.nginx", "production/api/missing.conf", "Unable to find the config file"),
			failing("GET /v1/environments", failedImport("brimble_database_user.reporting", "app-db/reporting", "Unable to find the database")),
			failing("GET /v1/projects/database/:id/users", failedImport("brimble_database_user.reporting", "app-db/reporting", "Unable to list database users")),
			failedImport("brimble_database_user.reporting", "app-db/missing", "Unable to find the database user"),
			failing("GET /v1/environments", failedImport("brimble_log_drain_subscription.api", "api/logs", "Unable to find the service")),
			failing("GET /v1/projects/:id/drains", failedImport("brimble_log_drain_subscription.api", "production/api/logs", "Unable to read the service's drains")),
			failedImport("brimble_log_drain_subscription.api", "production/api/missing", "Unable to find the log drain"),
			failing("GET /v1/storage/buckets", failedImport("brimble_bucket_link.api", "uploads/api", "Unable to list buckets")),
			failedImport("brimble_bucket_link.api", "missing/api", "Unable to find the bucket"),
			failing("GET /v1/environments", failedImport("brimble_bucket_link.api", "uploads/production/api", "Unable to find the service")),
			failing("GET /v1/environments", failedImport("brimble_env_var.url", "api/production/DATABASE_URL", "Unable to find the service")),
		},
	})
}
