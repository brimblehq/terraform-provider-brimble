package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func acceptanceConfig(suffix, startCommand, cpu, deployOnChange string) string {
	return `
data "brimble_regions" "all" {}

data "brimble_storage_regions" "all" {}

resource "brimble_environment" "acc" {
  name = "acc-` + suffix + `"
}

resource "brimble_database" "db" {
  name           = "acc-db-` + suffix + `"
  environment_id = brimble_environment.acc.id
  region         = data.brimble_regions.all.items[0].id
  engine         = "postgresql"
  version        = "17"
}

resource "brimble_service" "web" {
  name             = "acc-web-` + suffix + `"
  environment_id   = brimble_environment.acc.id
  region           = data.brimble_regions.all.items[0].id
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

func TestAcceptanceStack(t *testing.T) {
	for _, name := range []string{"BRIMBLE_API_KEY", "BRIMBLE_API_URL", "BRIMBLE_TEAM_ID"} {
		if os.Getenv("TF_ACC") != "" && os.Getenv(name) == "" {
			t.Fatalf("%s must be set for acceptance tests", name)
		}
	}
	suffix := acctest.RandStringFromCharSet(6, acctest.CharSetAlphaNum)
	nginx := `nginx -g 'daemon off;'`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"brimble": providerserver.NewProtocol6WithError(New("acceptance")()),
		},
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
