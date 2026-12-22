package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func expectDeploys(core *fakeCore, want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if core.deploys != want {
			return fmt.Errorf("deploys = %d, want %d", core.deploys, want)
		}
		return nil
	}
}

const serviceEnvironment = `
resource "brimble_environment" "production" {
  name = "Production"
}
`

func imageService(body string) string {
	return serviceEnvironment + apiService(body)
}

func apiService(body string) string {
	return `
resource "brimble_service" "api" {
  name           = "api"
  environment_id = brimble_environment.production.id
  region         = "region-1"
  image          = "ghcr.io/acme/api:1.0"
` + body + `
}`
}

func TestImageServiceLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(imageService(`
  port          = 8080
  start_command = "node server.js"
  registry_credentials = {
    username = "acme"
    token    = "secret"
  }`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.api", "type", "web"),
					resource.TestCheckResourceAttr("brimble_service.api", "status", "ACTIVE"),
					resource.TestCheckResourceAttr("brimble_service.api", "port", "8080"),
					resource.TestCheckResourceAttr("brimble_service.api", "cpu", "0.2"),
					resource.TestCheckResourceAttr("brimble_service.api", "domain", "https://api.brimble.app"),
					resource.TestCheckResourceAttr("brimble_service.api", "public", "true"),
				),
			},
			{
				PreConfig: func() { core.deploys = 0 },
				Config: core.config(imageService(`
  port             = 8080
  start_command    = "node dist/server.js"
  deploy_on_change = false
  registry_credentials = {
    username = "acme"
    token    = "secret"
  }`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.api", "start_command", "node dist/server.js"),
					expectDeploys(core, 0),
				),
			},
			{
				Config: core.config(imageService(`
  port          = 9090
  cpu           = 1
  start_command = "node dist/server.js"
  http2         = true
  watch_paths   = ["src/**"]
  registry_credentials = {
    username = "acme"
    token    = "secret"
  }`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.api", "cpu", "1"),
					resource.TestCheckResourceAttr("brimble_service.api", "port", "9090"),
					resource.TestCheckResourceAttr("brimble_service.api", "watch_paths.0", "src/**"),
					expectDeploys(core, 1),
				),
			},
			{
				ResourceName:            "brimble_service.api",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"registry_credentials"},
			},
		},
	})

	if len(core.projects) != 0 {
		t.Fatalf("services left after destroy: %d", len(core.projects))
	}
}

func TestServiceCronRunSettings(t *testing.T) {
	core := newFakeCore(t)
	worker := func(cron string) string {
		return core.config(serviceEnvironment + `
resource "brimble_service" "worker" {
  name           = "jobs"
  environment_id = brimble_environment.production.id
  region         = "region-1"
  type           = "worker"
  repository = {
    git             = "GITHUB"
    name            = "acme/jobs"
    branch          = "main"
    installation_id = "42"
  }
` + cron + `
}`)
	}
	defaults := `
  cron = {
    expression = "0 * * * *"
    timezone   = "UTC"
  }`
	tuned := `
  cron = {
    expression          = "0 * * * *"
    timezone            = "UTC"
    timeout_seconds     = 600
    retries             = 3
    retry_delay_seconds = 45
    retry_backoff       = "exponential"
    skip_if_running     = false
  }`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: worker(defaults),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("brimble_service.worker", "cron.timeout_seconds"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.retries", "0"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.retry_delay_seconds", "30"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.retry_backoff", "fixed"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.skip_if_running", "true"),
				),
			},
			{
				Config: worker(tuned),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.timeout_seconds", "600"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.retries", "3"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.retry_delay_seconds", "45"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.retry_backoff", "exponential"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.skip_if_running", "false"),
				),
			},
			{
				Config: worker(defaults),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("brimble_service.worker", "cron.timeout_seconds"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.retries", "0"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.skip_if_running", "true"),
				),
			},
		},
	})
}

func TestRepositoryServiceWithCron(t *testing.T) {
	core := newFakeCore(t)
	repositoryService := func(branch, cron string) string {
		return core.config(serviceEnvironment + `
resource "brimble_service" "worker" {
  name           = "jobs"
  environment_id = brimble_environment.production.id
  region         = "region-1"
  type           = "worker"
  repository = {
    git             = "GITHUB"
    name            = "acme/jobs"
    branch          = "` + branch + `"
    installation_id = "42"
  }
` + cron + `
}`)
	}
	withCron := `
  cron = {
    expression = "*/5 * * * *"
    timezone   = "UTC"
    command    = "node job.js"
  }`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: repositoryService("main", ""),
				Check:  resource.TestCheckResourceAttr("brimble_service.worker", "type", "worker"),
			},
			{
				Config: repositoryService("release", withCron),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.worker", "repository.branch", "release"),
					resource.TestCheckResourceAttr("brimble_service.worker", "cron.expression", "*/5 * * * *"),
				),
			},
			{
				Config: repositoryService("release", ""),
				Check:  resource.TestCheckNoResourceAttr("brimble_service.worker", "cron.expression"),
			},
		},
	})
}

func TestCronOnCreateAndTypeChange(t *testing.T) {
	core := newFakeCore(t)
	service := func(serviceType string) string {
		return core.config(imageService(`
  type = "` + serviceType + `"
  cron = {
    expression = "0 * * * *"
    timezone   = "UTC"
  }`))
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: service("worker"),
				Check:  resource.TestCheckNoResourceAttr("brimble_service.api", "cron.command"),
			},
			{
				Config: service("web"),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "type", "web"),
			},
		},
	})
}

func TestSwitchingSourceReplacesTheService(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(imageService(""))},
			{
				Config: core.config(serviceEnvironment + `
resource "brimble_service" "api" {
  name           = "api"
  environment_id = brimble_environment.production.id
  region         = "region-1"
  repository = {
    git    = "GITLAB"
    name   = "acme/api"
    branch = "main"
  }
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("brimble_service.api", plancheck.ResourceActionReplace)},
				},
			},
		},
	})
}

func TestServiceConfigValidation(t *testing.T) {
	core := newFakeCore(t)
	cases := map[string]string{
		"Choose one source": serviceEnvironment + `
resource "brimble_service" "api" {
  name           = "api"
  environment_id = brimble_environment.production.id
  region         = "region-1"
}`,
		"Registry credentials need an image": serviceEnvironment + `
resource "brimble_service" "api" {
  name           = "api"
  environment_id = brimble_environment.production.id
  region         = "region-1"
  repository = {
    git    = "GITHUB"
    name   = "acme/api"
    branch = "main"
  }
  registry_credentials = {
    username = "acme"
    token    = "secret"
  }
}`,
		"Unknown service type": imageService(`  type = "lambda"`),
	}

	for message, config := range cases {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: providerFactories(),
			Steps:                    []resource.TestStep{{Config: core.config(config), ExpectError: regexp.MustCompile(message)}},
		})
	}
}

func TestServiceDeployFailureAndPlanDowngrade(t *testing.T) {
	failing := newFakeCore(t)
	failing.deployStatus = "FAILED"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps:                    []resource.TestStep{{Config: failing.config(imageService("")), ExpectError: regexp.MustCompile("Service deploy failed")}},
	})

	downgraded := newFakeCore(t)
	downgraded.downgradeToStatic = true
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps:                    []resource.TestStep{{Config: downgraded.config(imageService("")), ExpectError: regexp.MustCompile("created the service as static, not web")}},
	})
}

func TestServiceUpdateDeployFailure(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(imageService(""))},
			{
				PreConfig:   func() { core.deployStatus = "FAILED" },
				Config:      core.config(imageService(`  cpu = 2`)),
				ExpectError: regexp.MustCompile("Service deploy failed"),
			},
			{
				PreConfig: func() { core.deployStatus = "ACTIVE" },
				Config:    core.config(imageService(`  cpu = 2`)),
			},
		},
	})
}

func TestServiceRemovedOutsideTerraformIsRecreated(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(imageService(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for id := range core.projects {
						delete(core.projects, id)
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestServiceReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(imageService(""))
	changed := core.config(imageService(`  start_command = "node server.js"`))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/projects") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create service"),
			},
			{
				PreConfig:   func() { core.fail("PUT /v1/projects/:id/iac") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to hand the service to IaC"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read service"),
			},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id/settings") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read service(?s).*read settings"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/projects/:id/settings") },
				Config:      changed,
				ExpectError: regexp.MustCompile("Unable to update service"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/projects/:id") },
				Config:      core.config(serviceEnvironment),
				ExpectError: regexp.MustCompile("Unable to delete service"),
			},
		},
	})
}

func TestServiceImportOfAServiceThatCanNotBeClaimed(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(imageService(""))},
			{
				PreConfig:         func() { core.fail("PUT /v1/projects/:id/iac") },
				ResourceName:      "brimble_service.api",
				ImportState:       true,
				ImportStateIdFunc: resourceID("brimble_service.api"),
				ExpectError:       regexp.MustCompile("Unable to hand the service to IaC"),
			},
		},
	})
}

func TestServiceReadBackFailures(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id") },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to read service"),
			},
			{Config: core.config(imageService(""))},
			{
				PreConfig:   func() { core.failAfter["PATCH /v1/projects/:id/settings"] = "GET /v1/projects/:id" },
				Config:      core.config(imageService(`  start_command = "node server.js"`)),
				ExpectError: regexp.MustCompile("Unable to read service"),
			},
		},
	})
}

func TestServiceCreatedWithoutADeployLog(t *testing.T) {
	core := newFakeCore(t)
	core.skipDeployLog = true

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: core.config(imageService(`  public = false`)),
			Check:  resource.TestCheckResourceAttr("brimble_service.api", "public", "false"),
		}},
	})
}

func TestImageTags(t *testing.T) {
	cases := map[string]string{
		"nginx":                            "latest",
		"nginx:1.27":                       "1.27",
		"localhost:5000/api":               "latest",
		"ghcr.io/acme/api@sha256:abc":      "sha256:abc",
		"registry.example.com:443/app:2.1": "2.1",
	}
	for image, tag := range cases {
		if got := imageTag(image); got != tag {
			t.Fatalf("imageTag(%q) = %q, want %q", image, got, tag)
		}
	}
}
