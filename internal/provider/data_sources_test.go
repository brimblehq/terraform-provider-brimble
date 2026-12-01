package provider

import (
	"context"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

func TestCatalogDataSources(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: core.config(`
data "brimble_regions" "all" {}
data "brimble_storage_regions" "all" {}
data "brimble_database_engines" "all" {}`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.brimble_regions.all", "items.0.id", "region-1"),
				resource.TestCheckResourceAttr("data.brimble_regions.all", "items.0.available", "true"),
				resource.TestCheckResourceAttr("data.brimble_storage_regions.all", "items.0.id", "abj"),
				resource.TestCheckResourceAttr("data.brimble_database_engines.all", "items.0.engine", "PostgreSQL"),
				resource.TestCheckResourceAttr("data.brimble_database_engines.all", "items.#", "3"),
			),
		}},
	})
}

func TestCatalogDataSourceErrors(t *testing.T) {
	for route, source := range map[string]string{
		"GET /v1/regions":                      "brimble_regions",
		"GET /v1/storage/regions":              "brimble_storage_regions",
		"GET /v1/projects/available-databases": "brimble_database_engines",
	} {
		core := newFakeCore(t)
		core.fail(route)
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: providerFactories(),
			Steps:                    []resource.TestStep{{Config: core.config(`data "` + source + `" "all" {}`), ExpectError: regexp.MustCompile("Unable to read")}},
		})
	}
}

func TestEnvironmentAndServiceDataSources(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(imageService("") + `
data "brimble_environment" "production" {
  name = brimble_environment.production.name
}
data "brimble_service" "api" {
  id = brimble_service.api.id
}`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.brimble_environment.production", "id", "brimble_environment.production", "id"),
					resource.TestCheckResourceAttr("data.brimble_environment.production", "slug", "production"),
					resource.TestCheckResourceAttr("data.brimble_service.api", "image", "ghcr.io/acme/api:1.0"),
					resource.TestCheckNoResourceAttr("data.brimble_service.api", "branch"),
					resource.TestCheckResourceAttr("data.brimble_service.api", "type", "web"),
				),
			},
			{
				Config:      core.config(serviceEnvironment + `data "brimble_environment" "missing" { name = "Nope" }`),
				ExpectError: regexp.MustCompile(`No environment is named "Nope"`),
			},
			{
				PreConfig:   func() { core.fail("GET /v1/environments") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to list environments"),
			},
		},
	})
}

func TestServiceDataSourceErrors(t *testing.T) {
	core := newFakeCore(t)
	core.projects["prj-seeded"] = &fakeProject{settings: client.ProjectSettings{ID: "prj-seeded", Name: "seeded", ServiceType: "worker", Branch: "main"}, status: "ACTIVE"}
	config := core.config(`data "brimble_service" "seeded" { id = "prj-seeded" }`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.brimble_service.seeded", "branch", "main"),
					resource.TestCheckResourceAttr("data.brimble_service.seeded", "type", "worker"),
				),
			},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read service"),
			},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id/settings") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read service settings"),
			},
		},
	})
}

func TestDataSourcesRejectMismatchedConfig(t *testing.T) {
	for _, source := range []datasource.DataSource{newEnvironmentDataSource(), newServiceDataSource()} {
		read := &datasource.ReadResponse{}
		source.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: unexpectedSchema, Raw: unexpectedValue}}, read)
		requireError(t, "data source read", read.Diagnostics)
	}
}
