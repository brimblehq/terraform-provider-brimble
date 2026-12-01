package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const environmentConfig = `
resource "brimble_environment" "staging" {
  name = "Staging"
}`

func TestProviderNeedsAnAPIKey(t *testing.T) {
	t.Setenv("BRIMBLE_API_KEY", "")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config:      `provider "brimble" {}` + environmentConfig,
			ExpectError: regexp.MustCompile("Missing API key"),
		}},
	})
}

func TestProviderRefusesAKeyWithoutTheIaCScope(t *testing.T) {
	core := newFakeCore(t)
	core.denyAccess = true

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config:      core.config(environmentConfig),
			ExpectError: regexp.MustCompile("needs the iac.manage scope"),
		}},
	})
}

func TestProviderReadsTheEnvironment(t *testing.T) {
	core := newFakeCore(t)
	t.Setenv("BRIMBLE_API_KEY", "key-1")
	t.Setenv("BRIMBLE_API_URL", core.server.URL)
	t.Setenv("BRIMBLE_TEAM_ID", "team-1")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: `provider "brimble" {}` + environmentConfig,
			Check:  resource.TestCheckResourceAttr("brimble_environment.staging", "slug", "staging"),
		}},
	})
}

func TestProviderReportsAnUnreachableAPI(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: `provider "brimble" {
  api_url = "http://127.0.0.1:1"
  api_key = "key-1"
}` + environmentConfig,
			ExpectError: regexp.MustCompile("Unable to reach Brimble"),
		}},
	})
}
