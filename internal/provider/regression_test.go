package provider

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func repositoryWorker(git, cron string) string {
	return serviceEnvironment + `
resource "brimble_service" "worker" {
  name           = "jobs"
  environment_id = brimble_environment.production.id
  region         = "region-1"
  type           = "worker"
  repository = {
    git             = "` + git + `"
    name            = "acme/jobs"
    branch          = "main"
    installation_id = "42"
  }
` + cron + `
}`
}

func TestRemovingACronCommandClearsIt(t *testing.T) {
	core := newFakeCore(t)
	schedule := `
  cron = {
    expression = "*/5 * * * *"
    timezone   = "UTC"
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(repositoryWorker("GITHUB", schedule+`    command = "node job.js"
  }`)),
				Check: resource.TestCheckResourceAttr("brimble_service.worker", "cron.command", "node job.js"),
			},
			{
				Config: core.config(repositoryWorker("GITHUB", schedule+`  }`)),
				Check:  resource.TestCheckNoResourceAttr("brimble_service.worker", "cron.command"),
			},
		},
	})
}

func TestImportedRepositoryServiceIsNotReplaced(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(repositoryWorker("GITHUB", ""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				ResourceName:            "brimble_service.worker",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"deploy_on_change"},
			},
		},
	})
}

func TestRemovingThePortKeepsIt(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(imageService("  port = 8080")),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "port", "8080"),
			},
			{
				Config: core.config(imageService("")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr("brimble_service.api", "port", "8080"),
			},
		},
	})
}

func TestEmptyWatchPathsClearThem(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(imageService(`  watch_paths = ["src/**"]`)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "watch_paths.#", "1"),
			},
			{
				Config: core.config(imageService(`  watch_paths = []`)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "watch_paths.#", "0"),
			},
		},
	})
}

func TestServiceCreatedWithExplicitCompute(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: core.config(imageService("  cpu = 1\n  memory = 2\n  disk = 4")),
			Check:  resource.TestCheckResourceAttr("brimble_service.api", "cpu", "1"),
		}},
	})
}

func TestUnknownGitProviderIsRejected(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config:      core.config(repositoryWorker("github", "")),
			ExpectError: regexp.MustCompile("Unknown git provider"),
		}},
	})
}

func TestUnknownDatabaseSettingIsRejected(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config:      core.config(postgres(`  environment = { POSTGRES_PASWORD = "typo" }`)),
			ExpectError: regexp.MustCompile("POSTGRES_PASWORD isn't a setting of PostgreSQL 17"),
		}},
	})
}

func TestValuesKnownOnlyAtApply(t *testing.T) {
	core := newFakeCore(t)
	later := `brimble_environment.production.id == "" ? `

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(envVar("MODE", "on", `  environment = `+later+`"preview" : "production"`) + `
resource "brimble_volume" "late" {
  name   = "late"
  size   = 10
  region = "region-1"
  type   = ` + later + `"database" : "web"
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_env_var.var", "environment", "production"),
					resource.TestCheckResourceAttr("brimble_volume.late", "type", "web"),
				),
			},
		},
	})
}

func TestDiskSizeKnownOnlyAtApply(t *testing.T) {
	core := newFakeCore(t)
	disk := func(size string) string {
		return `
resource "brimble_environment" "extra" {
  name = "Extra"
}
` + imageService(`
  persistent_disk = {
    size       = `+size+`
    mount_path = "/data"
  }`)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(imageService(`
  persistent_disk = {
    size       = 30
    mount_path = "/data"
  }`))},
			{
				Config: core.config(disk(`brimble_environment.extra.id == "" ? 20 : 40`)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "persistent_disk.size", "40"),
			},
		},
	})
}

func TestEngineCaseDoesNotReplaceTheDatabase(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(postgres(""))},
			{
				Config: core.config(strings.Replace(postgres(""), `"postgresql"`, `"PostgreSQL"`, 1)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("brimble_database.db", plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config: core.config(strings.Replace(postgres(""), `engine         = "postgresql"`, `engine         = "neo4j"`, 1)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("brimble_database.db", plancheck.ResourceActionReplace)},
				},
				ExpectError: regexp.MustCompile("Unknown engine or version"),
			},
		},
	})
}
