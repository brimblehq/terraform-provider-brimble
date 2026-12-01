package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

func envVar(name, value, environment string) string {
	return imageService("") + `
resource "brimble_env_var" "var" {
  project_id  = brimble_service.api.id
  name        = "` + name + `"
  value       = "` + value + `"
` + environment + `
}`
}

func TestEnvVarLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(envVar("DATABASE_URL", "postgres://one", "")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_env_var.var", "environment", "production"),
					resource.TestCheckResourceAttr("brimble_env_var.var", "value", "postgres://one"),
				),
			},
			{
				Config: core.config(envVar("DATABASE_URL", "postgres://two", "")),
				Check:  resource.TestCheckResourceAttr("brimble_env_var.var", "value", "postgres://two"),
			},
			{
				ResourceName:      "brimble_env_var.var",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(state *terraform.State) (string, error) {
					return state.RootModule().Resources["brimble_env_var.var"].Primary.Attributes["project_id"] + "/production/DATABASE_URL", nil
				},
			},
		},
	})
}

func TestEnvVarInPreviewAndDrift(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(envVar("FEATURE", "on", `  environment = "preview"`))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for project, envs := range core.envs {
						for index := range envs {
							core.envs[project][index].Value = "off"
						}
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.envs = map[string][]client.Env{}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.projects = map[string]*fakeProject{}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestEnvVarValidation(t *testing.T) {
	core := newFakeCore(t)
	cases := map[string]string{
		"PORT is managed by the service": envVar("PORT", "80", ""),
		"Invalid variable name":          envVar("1BAD", "x", ""),
		"Unknown environment":            envVar("OK", "x", `  environment = "staging"`),
	}
	for message, config := range cases {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: core.providers(),
			Steps:                    []resource.TestStep{{Config: core.config(config), ExpectError: regexp.MustCompile(message)}},
		})
	}
}

func TestEnvVarImportErrors(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{Config: core.config(envVar("A", "1", ""))},
			{ResourceName: "brimble_env_var.var", ImportState: true, ImportStateId: "not-enough-parts", ExpectError: regexp.MustCompile("Invalid import ID")},
			{ResourceName: "brimble_env_var.var", ImportState: true, ImportStateId: "prj2/production/MISSING", ExpectError: regexp.MustCompile("MISSING was not found in production")},
			{
				PreConfig:     func() { core.fail("GET /v1/envs/:id/:id") },
				ResourceName:  "brimble_env_var.var",
				ImportState:   true,
				ImportStateId: "prj2/production/A",
				ExpectError:   regexp.MustCompile("Unable to find the environment variable"),
			},
		},
	})
}

func TestEnvVarReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(envVar("A", "1", ""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/envs/:id/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create environment variable"),
			},
			{
				PreConfig:   func() { core.failNext["GET /v1/envs/:id/:id"] = 1 },
				Config:      core.config(envVar("B", "1", "")),
				ExpectError: regexp.MustCompile("Unable to find the new environment variable"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/envs/:id/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read environment variables"),
			},
			{
				PreConfig:   func() { core.fail("POST /v1/decrypt") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read the variable's value"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/envs/:id/:id") },
				Config:      core.config(envVar("A", "2", "")),
				ExpectError: regexp.MustCompile("Unable to update environment variable"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/envs/:id/:id") },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to delete environment variable"),
			},
		},
	})
}

func domain(name string) string {
	return imageService("") + `
resource "brimble_domain" "app" {
  project_id = brimble_service.api.id
  name       = "` + name + `"
}`
}

func TestDomainLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(domain("example.com")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_domain.app", "dns_records.0.type", "CNAME"),
					resource.TestCheckResourceAttr("brimble_domain.app", "dns_records.0.value", "gateway.brimble.app"),
				),
			},
			{
				ResourceName:                         "brimble_domain.app",
				ImportState:                          true,
				ImportStateId:                        "example.com",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					delete(core.domains, "example.com")
				},
				Config:             core.config(domain("example.com")),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestDomainReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(domain("example.com"))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/domains/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to add domain"),
			},
			{
				PreConfig:   func() { core.skipDomainInResponse = true },
				Config:      config,
				ExpectError: regexp.MustCompile("didn't return example.com"),
			},
			{
				PreConfig: func() {
					core.skipDomainInResponse = false
					core.domains = map[string]fakeDomain{}
					core.fail("GET /v1/domains/:id")
				},
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read domain"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/domains/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read domain"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/domains/:id/:id") },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to delete domain"),
			},
		},
	})
}
