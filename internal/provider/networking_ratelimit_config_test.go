package provider

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

func networking(attributes string) string {
	return imageService("") + `
resource "brimble_networking" "api" {
  project_id = brimble_service.api.id
` + attributes + `
}`
}

func rateLimits(attributes string) string {
	return imageService("") + `
resource "brimble_rate_limits" "api" {
  project_id = brimble_service.api.id
` + attributes + `
}`
}

const loginZone = `
  zones = [{
    name        = "login"
    key         = "ip.src"
    window      = "60s"
    events      = 10
    methods     = ["POST"]
    paths       = ["/login"]
    ipv4_prefix = 32
  }]`

func configFile(attributes string) string {
	return imageService("") + `
resource "brimble_config_file" "nginx" {
  project_id = brimble_service.api.id
  name       = "nginx.conf"
  mount_path = "/etc/nginx/nginx.conf"
` + attributes + `
}`
}

func serviceNetworking(core *fakeCore, state *terraform.State) (client.NetworkSettings, error) {
	core.mu.Lock()
	defer core.mu.Unlock()
	settings, ok := core.networking[state.RootModule().Resources["brimble_service.api"].Primary.ID]
	if !ok {
		return client.NetworkSettings{}, fmt.Errorf("the service has no networking settings")
	}
	return *settings, nil
}

func TestNetworkingLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(networking(`  hsts = true`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_networking.api", "hsts", "true"),
					resource.TestCheckResourceAttr("brimble_networking.api", "x_frame_options", "DENY"),
					resource.TestCheckResourceAttr("brimble_networking.api", "path_blocking", "true"),
				),
			},
			{
				Config: core.config(networking(`
  hsts            = true
  x_frame_options = "SAMEORIGIN"
  x_robots_tag    = "noindex, nofollow"
  bypass_cache    = true`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_networking.api", "x_frame_options", "SAMEORIGIN"),
					resource.TestCheckResourceAttr("brimble_networking.api", "bypass_cache", "true"),
					resource.TestCheckResourceAttr("brimble_networking.api", "hsts", "true"),
				),
			},
			{
				ResourceName:      "brimble_networking.api",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, settings := range core.networking {
						settings.Firewall.UnderAttackMode = true
					}
				},
				Config: core.config(networking(`
  hsts              = true
  x_frame_options   = "SAMEORIGIN"
  x_robots_tag      = "noindex, nofollow"
  bypass_cache      = true
  under_attack_mode = false`)),
				Check: resource.TestCheckResourceAttr("brimble_networking.api", "under_attack_mode", "false"),
			},
			{
				Config: core.config(imageService("")),
				Check: func(state *terraform.State) error {
					settings, err := serviceNetworking(core, state)
					if err != nil {
						return err
					}
					if settings.ResponseRules.HSTSEnabled || settings.ResponseRules.XFrameOptions != "DENY" || settings.Cache.BypassCache || !settings.Cache.PurgeOnDeploy {
						return fmt.Errorf("defaults not restored: %+v", settings)
					}
					return nil
				},
			},
		},
	})
}

func TestNetworkingResetKeepsWordPressProtection(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(imageService(""))},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, project := range core.projects {
						project.framework = "wordpress"
					}
				},
				Config: core.config(networking(`  wordpress_protection = false`)),
				Check:  resource.TestCheckResourceAttr("brimble_networking.api", "wordpress_protection", "false"),
			},
			{
				Config: core.config(imageService("")),
				Check: func(state *terraform.State) error {
					settings, err := serviceNetworking(core, state)
					if err != nil {
						return err
					}
					if !settings.Firewall.WordpressProtection {
						return fmt.Errorf("WordPress protection not restored")
					}
					return nil
				},
			},
		},
	})
}

func TestNetworkingValidationAndErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(networking(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(networking(`  x_frame_options = "ALLOW"`)), ExpectError: regexp.MustCompile("Unknown value")},
			{Config: core.config(networking(`  x_content_type_options = "sniff"`)), ExpectError: regexp.MustCompile("Unknown value")},
			{Config: core.config(networking(`  x_robots_tag = "none"`)), ExpectError: regexp.MustCompile("Unknown value")},
			{
				PreConfig:   func() { core.fail("GET /v1/networking/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read networking settings"),
			},
			{
				PreConfig:   func() { core.failNetworkSync = true },
				Config:      config,
				ExpectError: regexp.MustCompile("could not be applied"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/networking/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read networking settings"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/networking/:id") },
				Config:      core.config(networking(`  hsts = true`)),
				ExpectError: regexp.MustCompile("Unable to save networking settings"),
			},
			{
				PreConfig:   func() { core.projectStatusAfterNetworkRead = http.StatusInternalServerError },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to read the service to reset networking"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/networking/:id") },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to reset networking settings"),
			},
			{Config: core.config(imageService(""))},
			{Config: config},
			{
				PreConfig: func() { core.projectStatusAfterNetworkRead = http.StatusNotFound },
				Config:    core.config(imageService("")),
			},
		},
	})
}

func TestNetworkingOnADeletedService(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(networking(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					clear(core.projects)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestRateLimitsLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(rateLimits(loginZone)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_rate_limits.api", "enabled", "true"),
					resource.TestCheckResourceAttr("brimble_rate_limits.api", "zones.0.methods.0", "POST"),
					resource.TestCheckResourceAttr("brimble_rate_limits.api", "zones.0.ipv4_prefix", "32"),
					resource.TestCheckNoResourceAttr("brimble_rate_limits.api", "zones.0.ipv6_prefix"),
				),
			},
			{
				Config: core.config(rateLimits(`
  enabled = false
  zones = [{
    name   = "api"
    key    = "{http.request.header.X-API-Key}"
    window = "1m"
    events = 100
  }]`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_rate_limits.api", "enabled", "false"),
					resource.TestCheckNoResourceAttr("brimble_rate_limits.api", "zones.0.methods"),
				),
			},
			{
				Config: core.config(rateLimits(`  zones = []`)),
				Check:  resource.TestCheckResourceAttr("brimble_rate_limits.api", "zones.#", "0"),
			},
			{
				ResourceName:            "brimble_rate_limits.api",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"zones"},
			},
			{
				Config: core.config(imageService("")),
				Check: func(*terraform.State) error {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, limits := range core.rateLimits {
						if len(limits.Zones) != 0 || !limits.Enabled {
							return fmt.Errorf("rate limits not cleared: %+v", limits)
						}
					}
					return nil
				},
			},
		},
	})
}

func TestRateLimitsValidationAndErrors(t *testing.T) {
	core := newFakeCore(t)
	zone := func(field, value string) string {
		return rateLimits(strings.Replace(loginZone, field, value, 1))
	}
	cases := []struct {
		message string
		config  string
	}{
		{"Invalid window", zone(`"60s"`, `"soon"`)},
		{"Invalid events", zone("events      = 10", "events = 0")},
		{"Lowercase method", zone(`["POST"]`, `["post"]`)},
		{"Invalid path", zone(`["/login"]`, `["login"]`)},
		{"Empty matcher list", zone(`["POST"]`, `[]`)},
		{"Invalid prefix", zone("ipv4_prefix = 32", "ipv4_prefix = 40")},
		{"Invalid prefix", zone("ipv4_prefix = 32", "ipv6_prefix = 200")},
	}
	for _, c := range cases {
		t.Run(c.message, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories(),
				Steps:                    []resource.TestStep{{Config: core.config(c.config), ExpectError: regexp.MustCompile(c.message)}},
			})
		})
	}

	config := core.config(rateLimits(loginZone))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.noRateLimitPlan = true },
				Config:      config,
				ExpectError: regexp.MustCompile("not available for your subscription"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.noRateLimitPlan = false
				},
				Config: config,
			},
			{
				PreConfig:   func() { core.fail("GET /v1/ratelimits/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read rate limits"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/ratelimits/:id") },
				Config:      core.config(rateLimits(`  enabled = false`)),
				ExpectError: regexp.MustCompile("Unable to save rate limits"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/ratelimits/:id") },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to clear rate limits"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					clear(core.projects)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestConfigFileLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(configFile(`  content = "worker_processes 1;"`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_config_file.nginx", "visibility", "secret"),
					resource.TestCheckResourceAttr("brimble_config_file.nginx", "content", "worker_processes 1;"),
				),
			},
			{
				Config: core.config(configFile(`
  content    = "worker_processes 2;"
  visibility = "public"`)),
				Check: resource.TestCheckResourceAttr("brimble_config_file.nginx", "visibility", "public"),
			},
			{
				Config: core.config(strings.Replace(configFile(`
  content    = "worker_processes 2;"
  visibility = "public"`), "/etc/nginx/nginx.conf", "/etc/nginx/site.conf", 1)),
				Check: resource.TestCheckResourceAttr("brimble_config_file.nginx", "mount_path", "/etc/nginx/site.conf"),
			},
			{
				ResourceName:      "brimble_config_file.nginx",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(state *terraform.State) (string, error) {
					attributes := state.RootModule().Resources["brimble_config_file.nginx"].Primary.Attributes
					return attributes["project_id"] + "/" + attributes["id"], nil
				},
			},
			{ResourceName: "brimble_config_file.nginx", ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile("Invalid import ID")},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, file := range core.configFiles {
						file.Content = "changed"
					}
				},
				Config: core.config(strings.Replace(configFile(`
  content    = "worker_processes 2;"
  visibility = "public"`), "/etc/nginx/nginx.conf", "/etc/nginx/site.conf", 1)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					clear(core.configFiles)
				},
				Config:             core.config(configFile(`  content = "x"`)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestConfigFileWithPathKnownAtApply(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: core.config(strings.Replace(configFile(`  content = "x"`), `"/etc/nginx/nginx.conf"`, `"/etc/${brimble_service.api.id}.conf"`, 1)),
			Check:  resource.TestMatchResourceAttr("brimble_config_file.nginx", "mount_path", regexp.MustCompile(`^/etc/prj\d+\.conf$`)),
		}},
	})
}

func TestConfigFileValidationAndErrors(t *testing.T) {
	core := newFakeCore(t)
	cases := []struct {
		message string
		config  string
	}{
		{"Invalid name", strings.Replace(configFile(`  content = "x"`), `"nginx.conf"`, `""`, 1)},
		{"Unknown visibility", configFile("  content = \"x\"\n  visibility = \"private\"")},
		{"Content too large", configFile(`  content = "` + strings.Repeat("a", 1<<20+1) + `"`)},
		{"Invalid mount path", strings.Replace(configFile(`  content = "x"`), "/etc/nginx/nginx.conf", "/etc/nginx", 1)},
		{"Invalid mount path", strings.Replace(configFile(`  content = "x"`), "/etc/nginx/nginx.conf", "/etc//nginx.conf", 1)},
		{"Invalid mount path", strings.Replace(configFile(`  content = "x"`), "/etc/nginx/nginx.conf", "etc/nginx.conf", 1)},
	}
	for _, c := range cases {
		t.Run(c.message, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories(),
				Steps:                    []resource.TestStep{{Config: core.config(c.config), ExpectError: regexp.MustCompile(c.message)}},
			})
		})
	}

	config := core.config(configFile(`  content = "x"`))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/projects/:id/config-files") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create config file"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id/config-files/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read config file"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/projects/:id/config-files/:id") },
				Config:      core.config(configFile(`  content = "y"`)),
				ExpectError: regexp.MustCompile("Unable to update config file"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/projects/:id/config-files/:id") },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to delete config file"),
			},
		},
	})
}
