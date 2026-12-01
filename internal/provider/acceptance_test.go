package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func acceptanceConfig(suffix, startCommand, cpu, deployOnChange string) string {
	return `
data "brimble_regions" "all" {}

locals {
  web_region      = [for region in data.brimble_regions.all.items : region.id if region.type == "web" && region.available][0]
  database_region = [for region in data.brimble_regions.all.items : region.id if region.type == "database" && region.available][0]
}

data "brimble_storage_regions" "all" {}

resource "brimble_environment" "acc" {
  name = "acc-` + suffix + `"
}

resource "brimble_database" "db" {
  name           = "acc-db-` + suffix + `"
  environment_id = brimble_environment.acc.id
  region         = local.database_region
  engine         = "postgresql"
  version        = "17"
}

resource "brimble_service" "web" {
  name             = "acc-web-` + suffix + `"
  environment_id   = brimble_environment.acc.id
  region           = local.web_region
  image            = "nginx:1.27"
  port             = 80
  start_command    = "` + startCommand + `"
  cpu              = ` + cpu + `
  deploy_on_change = ` + deployOnChange + `
}

resource "brimble_env_var" "database_url" {
  project_id = brimble_service.web.id
  name       = "DATABASE_URL"
  value      = brimble_database.db.connection_string
}

resource "brimble_bucket" "uploads" {
  name           = "acc-` + suffix + `"
  region         = data.brimble_storage_regions.all.items[0].id
  environment_id = brimble_environment.acc.id
  force_destroy  = true
}

resource "brimble_bucket_credential" "web" {
  bucket_id = brimble_bucket.uploads.id
  role      = "Editor"
}
`
}

func requireAcceptanceEnv(t *testing.T) {
	for _, name := range []string{"BRIMBLE_API_KEY", "BRIMBLE_API_URL", "BRIMBLE_TEAM_ID"} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s must be set for acceptance tests", name)
		}
	}
}

func TestAcceptanceStack(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(6, acctest.CharSetAlphaNum)
	nginx := `nginx -g 'daemon off;'`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		PreCheck:                 func() { requireAcceptanceEnv(t) },
		Steps: []resource.TestStep{
			{
				Config: acceptanceConfig(suffix, nginx, "0.2", "true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.web", "status", "ACTIVE"),
					resource.TestCheckResourceAttrSet("brimble_database.db", "connection_string"),
					resource.TestCheckResourceAttrSet("brimble_bucket_credential.web", "secret_access_key"),
				),
			},
			{
				Config:   acceptanceConfig(suffix, nginx, "0.2", "true"),
				PlanOnly: true,
			},
			{
				Config: acceptanceConfig(suffix, "nginx -g 'daemon off; worker_processes 2;'", "0.2", "false"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("brimble_service.web", plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config: acceptanceConfig(suffix, "nginx -g 'daemon off; worker_processes 2;'", "0.5", "true"),
				Check:  resource.TestCheckResourceAttr("brimble_service.web", "cpu", "0.5"),
			},
			{
				ResourceName:            "brimble_service.web",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"deploy_on_change", "status"},
			},
		},
	})
}

type projectSettingsValues struct {
	diskSize   string
	maxCPU     string
	threshold  string
	hsts       string
	events     string
	content    string
	permission string
	sources    string
}

func projectSettingsConfig(suffix string, values projectSettingsValues) string {
	return `
data "brimble_regions" "all" {}

locals {
  web_region      = [for region in data.brimble_regions.all.items : region.id if region.type == "web" && region.available][0]
  database_region = [for region in data.brimble_regions.all.items : region.id if region.type == "database" && region.available][0]
}

resource "brimble_environment" "acc" {
  name = "accps-` + suffix + `"
}

resource "brimble_autoscaling_group" "web" {
  name           = "acc-` + suffix + `"
  min_containers = 1
  max_containers = 3
  max_cpu        = ` + values.maxCPU + `
  max_memory     = 80
}

resource "brimble_service" "web" {
  name                 = "accps-web-` + suffix + `"
  environment_id       = brimble_environment.acc.id
  region               = local.web_region
  image                = "nginx:1.27"
  port                 = 80
  autoscaling_group_id = brimble_autoscaling_group.web.id
  persistent_disk = {
    size       = ` + values.diskSize + `
    mount_path = "/data"
  }
}

resource "brimble_alert_rule" "cpu" {
  project_id       = brimble_service.web.id
  name             = "High CPU"
  metric           = "cpu_usage_percent"
  condition        = "above"
  threshold        = ` + values.threshold + `
  duration_seconds = 300
}

resource "brimble_log_drain" "logs" {
  name    = "acc-` + suffix + `"
  url     = "https://example.com/logs"
  headers = { Authorization = "Bearer acceptance" }
  sources = ` + values.sources + `
}

resource "brimble_log_drain_subscription" "web" {
  project_id = brimble_service.web.id
  drain_id   = brimble_log_drain.logs.id
}

resource "brimble_database" "db" {
  name           = "accps-db-` + suffix + `"
  environment_id = brimble_environment.acc.id
  region         = local.database_region
  engine         = "postgresql"
  version        = "17"
}

resource "brimble_database_user" "reporting" {
  database_id = brimble_database.db.id
  username    = "reporting"
  permission  = "` + values.permission + `"
  databases   = ["postgres"]
}

resource "brimble_networking" "web" {
  project_id = brimble_service.web.id
  hsts       = ` + values.hsts + `
}

resource "brimble_rate_limits" "web" {
  project_id = brimble_service.web.id
  zones = [{
    name    = "login"
    key     = "ip.src"
    window  = "60s"
    events  = ` + values.events + `
    methods = ["POST"]
    paths   = ["/login"]
  }]
}

resource "brimble_config_file" "nginx" {
  project_id = brimble_service.web.id
  name       = "extra.conf"
  mount_path = "/etc/nginx/conf.d/extra.conf"
  content    = "` + values.content + `"
}
`
}

func TestAcceptanceProjectSettings(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(6, acctest.CharSetAlphaNum)
	initial := projectSettingsValues{diskSize: "10", maxCPU: "70", threshold: "85", hsts: "false", events: "10", content: "# empty", permission: "readonly", sources: `["app"]`}
	changed := projectSettingsValues{diskSize: "20", maxCPU: "60", threshold: "90", hsts: "true", events: "20", content: "server_tokens off;", permission: "readwrite", sources: `["app", "http"]`}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		PreCheck:                 func() { requireAcceptanceEnv(t) },
		Steps: []resource.TestStep{
			{
				Config: projectSettingsConfig(suffix, initial),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.web", "persistent_disk.size", "10"),
					resource.TestCheckResourceAttrPair("brimble_service.web", "autoscaling_group_id", "brimble_autoscaling_group.web", "id"),
					resource.TestCheckResourceAttrSet("brimble_database_user.reporting", "password"),
					resource.TestCheckResourceAttr("brimble_networking.web", "path_blocking", "true"),
				),
			},
			{
				Config:   projectSettingsConfig(suffix, initial),
				PlanOnly: true,
			},
			{
				Config: projectSettingsConfig(suffix, changed),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.web", "persistent_disk.size", "20"),
					resource.TestCheckResourceAttr("brimble_autoscaling_group.web", "max_cpu", "60"),
					resource.TestCheckResourceAttr("brimble_networking.web", "hsts", "true"),
					resource.TestCheckResourceAttr("brimble_rate_limits.web", "zones.0.events", "20"),
					resource.TestCheckResourceAttr("brimble_database_user.reporting", "permission", "readwrite"),
				),
			},
			{
				Config:   projectSettingsConfig(suffix, changed),
				PlanOnly: true,
			},
		},
	})
}
