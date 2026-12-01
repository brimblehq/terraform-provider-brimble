package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const allSwitches = `
  maintenance              = true
  preview_deployments      = true
  preview_branch_pattern   = "^feature/"
  cross_environment_access = true
  password                 = "let-me-in"`

func setProjects(core *fakeCore, change func(*fakeProject)) {
	core.mu.Lock()
	defer core.mu.Unlock()
	for _, project := range core.projects {
		change(project)
	}
}

func TestServiceSwitches(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(imageService("")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.api", "maintenance", "false"),
					resource.TestCheckResourceAttr("brimble_service.api", "password_protected", "false"),
					resource.TestCheckNoResourceAttr("brimble_service.api", "preview_branch_pattern"),
				),
			},
			{
				Config: core.config(imageService(allSwitches)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.api", "maintenance", "true"),
					resource.TestCheckResourceAttr("brimble_service.api", "preview_deployments", "true"),
					resource.TestCheckResourceAttr("brimble_service.api", "preview_branch_pattern", "^feature/"),
					resource.TestCheckResourceAttr("brimble_service.api", "cross_environment_access", "true"),
					resource.TestCheckResourceAttr("brimble_service.api", "password_protected", "true"),
				),
			},
			{
				PreConfig:          func() { setProjects(core, func(project *fakeProject) { project.password = "" }) },
				Config:             core.config(imageService(allSwitches)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: core.config(imageService(allSwitches)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "password_protected", "true"),
			},
			{
				Config: core.config(imageService(`
  maintenance              = false
  preview_deployments      = false
  cross_environment_access = false`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_service.api", "maintenance", "false"),
					resource.TestCheckResourceAttr("brimble_service.api", "password_protected", "false"),
					resource.TestCheckNoResourceAttr("brimble_service.api", "preview_branch_pattern"),
				),
			},
		},
	})
}

func TestServiceCreatedWithSwitches(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{{
			Config: core.config(imageService(allSwitches)),
			Check:  resource.TestCheckResourceAttr("brimble_service.api", "password_protected", "true"),
		}},
	})
}

func TestServiceSwitchValidationAndErrors(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{Config: core.config(imageService(`  password = "short"`)), ExpectError: regexp.MustCompile("Password too short")},
			{
				Config:      core.config(imageService("  type = \"static\"\n  cross_environment_access = true")),
				ExpectError: regexp.MustCompile("Static sites have no private address"),
			},
			{Config: core.config(imageService(""))},
			{
				PreConfig:   func() { core.freePlan = true },
				Config:      core.config(imageService(`  maintenance = true`)),
				ExpectError: regexp.MustCompile("Unable to change maintenance mode"),
			},
			{
				PreConfig:   func() { core.fail("PUT /v1/projects/preview-deployments/:id") },
				Config:      core.config(imageService(`  preview_deployments = true`)),
				ExpectError: regexp.MustCompile("Unable to change preview deployments"),
			},
			{
				PreConfig:   func() { core.fail("PUT /v1/projects/preview-branch-filter/:id") },
				Config:      core.config(imageService(`  preview_branch_pattern = "^main$"`)),
				ExpectError: regexp.MustCompile("Unable to change the preview branch filter"),
			},
			{
				PreConfig:   func() { core.fail("PUT /v1/projects/cross-environment-access/:id") },
				Config:      core.config(imageService(`  cross_environment_access = true`)),
				ExpectError: regexp.MustCompile("Unable to change cross-environment access"),
			},
			{
				Config:      core.config(imageService(`  password = "let-me-in"`)),
				ExpectError: regexp.MustCompile("Unable to change password protection"),
			},
		},
	})

	failing := newFakeCore(t)
	failing.freePlan = true
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: failing.providers(),
		Steps: []resource.TestStep{{
			Config:      failing.config(imageService(`  maintenance = true`)),
			ExpectError: regexp.MustCompile("Unable to change maintenance mode"),
		}},
	})
}
