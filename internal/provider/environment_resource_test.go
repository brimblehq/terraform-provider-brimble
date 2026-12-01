package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestEnvironmentLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(`
resource "brimble_environment" "base" {
  name = "Production"
}
resource "brimble_environment" "staging" {
  name = "Staging"
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_environment.staging", "slug", "staging"),
					resource.TestCheckNoResourceAttr("brimble_environment.staging", "inherit_from"),
				),
			},
			{
				Config: core.config(`
resource "brimble_environment" "base" {
  name = "Production"
}
resource "brimble_environment" "staging" {
  name         = "Staging 2"
  inherit_from = brimble_environment.base.id
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_environment.staging", "name", "Staging 2"),
					resource.TestCheckResourceAttr("brimble_environment.staging", "slug", "staging"),
					resource.TestCheckResourceAttrPair("brimble_environment.staging", "inherit_from", "brimble_environment.base", "id"),
				),
			},
			{
				ResourceName:      "brimble_environment.staging",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})

	if len(core.environments) != 0 {
		t.Fatalf("environments left after destroy: %d", len(core.environments))
	}
}

func TestEnvironmentRemovedOutsideTerraformIsRecreated(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(`
resource "brimble_environment" "staging" {
  name = "Staging"
}`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for id := range core.environments {
						delete(core.environments, id)
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestEnvironmentReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(`
resource "brimble_environment" "staging" {
  name = "Staging"
}`)
	renamed := core.config(`
resource "brimble_environment" "staging" {
  name = "Staging 2"
}`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/environments") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create environment"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/environments/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read environment"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/environments/:id") },
				Config:      renamed,
				ExpectError: regexp.MustCompile("Unable to update environment"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/environments/:id") },
				Config:      core.config(""),
				ExpectError: regexp.MustCompile("Unable to delete environment"),
			},
		},
	})
}
