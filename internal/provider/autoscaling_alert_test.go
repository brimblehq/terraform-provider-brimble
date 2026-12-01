package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

func autoscalingGroup(attributes string) string {
	return `
resource "brimble_autoscaling_group" "web" {
  name = "web"
` + attributes + `
}`
}

const activeGroup = `
  min_containers = 2
  max_containers = 6
  max_cpu        = 70
  max_memory     = 80`

func alertRule(attributes string) string {
	return imageService("") + `
resource "brimble_alert_rule" "cpu" {
  project_id       = brimble_service.api.id
  name             = "High CPU"
  metric           = "cpu_usage_percent"
  condition        = "above"
  threshold        = 85
  duration_seconds = 300
` + attributes + `
}`
}

func TestAutoscalingGroupLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(autoscalingGroup(activeGroup)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_autoscaling_group.web", "active", "true"),
					resource.TestCheckResourceAttr("brimble_autoscaling_group.web", "max_containers", "6"),
					resource.TestCheckResourceAttr("brimble_autoscaling_group.web", "replicas", "1"),
				),
			},
			{
				Config: core.config(autoscalingGroup(`
  active   = false
  replicas = 3`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_autoscaling_group.web", "active", "false"),
					resource.TestCheckResourceAttr("brimble_autoscaling_group.web", "replicas", "3"),
				),
			},
			{
				ResourceName:      "brimble_autoscaling_group.web",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: core.config(autoscalingGroup(activeGroup) + imageService(`  autoscaling_group_id = brimble_autoscaling_group.web.id`)),
				Check:  resource.TestCheckResourceAttrPair("brimble_service.api", "autoscaling_group_id", "brimble_autoscaling_group.web", "id"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					clear(core.groups)
				},
				Config:             core.config(autoscalingGroup(activeGroup)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAutoscalingGroupValidation(t *testing.T) {
	core := newFakeCore(t)
	cases := []struct {
		message string
		config  string
	}{
		{"Invalid replicas", autoscalingGroup(`  active = false`)},
		{"Invalid replicas", autoscalingGroup("  active = false\n  replicas = 9")},
		{"Missing scaling setting", autoscalingGroup(`  max_cpu = 50`)},
		{"Invalid min_containers", autoscalingGroup("  min_containers = 0\n  max_containers = 2\n  max_cpu = 50\n  max_memory = 50")},
		{"Invalid max_containers", autoscalingGroup("  min_containers = 3\n  max_containers = 3\n  max_cpu = 50\n  max_memory = 50")},
		{"Invalid max_cpu", autoscalingGroup("  min_containers = 1\n  max_containers = 3\n  max_cpu = 20\n  max_memory = 50")},
		{"Invalid max_memory", autoscalingGroup("  min_containers = 1\n  max_containers = 3\n  max_cpu = 50\n  max_memory = 20")},
	}
	for _, c := range cases {
		t.Run(c.message, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories(),
				Steps:                    []resource.TestStep{{Config: core.config(c.config), ExpectError: regexp.MustCompile(c.message)}},
			})
		})
	}
}

func TestAutoscalingGroupReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(autoscalingGroup(activeGroup))
	changed := core.config(autoscalingGroup("  active = false\n  replicas = 2"))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/autoscaling") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create autoscaling group"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/autoscaling/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read autoscaling group"),
			},
			{
				PreConfig:   func() { core.fail("PUT /v1/autoscaling/:id") },
				Config:      changed,
				ExpectError: regexp.MustCompile("Unable to update autoscaling group"),
			},
			{
				PreConfig:   func() { core.failAfter["PUT /v1/autoscaling/:id"] = "GET /v1/autoscaling/:id" },
				Config:      changed,
				ExpectError: regexp.MustCompile("Unable to read autoscaling group"),
			},
			{Config: core.config(autoscalingGroup(activeGroup) + imageService(`  autoscaling_group_id = brimble_autoscaling_group.web.id`))},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, project := range core.projects {
						project.settings.AutoscalingGroup = "elsewhere"
					}
					for id := range core.groups {
						core.projects["other"] = &fakeProject{settings: client.ProjectSettings{ID: "other", AutoscalingGroup: id}}
					}
				},
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to delete autoscaling group"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					delete(core.projects, "other")
				},
				Config: core.config(imageService("")),
			},
		},
	})
}

func TestAlertRuleLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(alertRule("")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "enabled", "true"),
					resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "cooldown_seconds", "1800"),
					resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "channel_mode", "all_channels"),
					resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "channel_ids.#", "0"),
					resource.TestCheckResourceAttr("brimble_service.api", "alerting_enabled", "true"),
				),
			},
			{
				Config: core.config(alertRule(`
  channel_mode     = "specific_channels"
  channel_ids      = ["user-1"]
  cooldown_seconds = 600
  enabled          = false`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "enabled", "false"),
					resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "channel_ids.0", "user-1"),
				),
			},
			{
				Config: core.config(alertRule("")),
				Check:  resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "channel_ids.#", "0"),
			},
			{
				ResourceName:      "brimble_alert_rule.cpu",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(state *terraform.State) (string, error) {
					attributes := state.RootModule().Resources["brimble_alert_rule.cpu"].Primary.Attributes
					return attributes["project_id"] + "/" + attributes["id"], nil
				},
			},
			{ResourceName: "brimble_alert_rule.cpu", ImportState: true, ImportStateId: "no-slash", ExpectError: regexp.MustCompile("Invalid import ID")},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					clear(core.alertRules)
				},
				Config:             core.config(alertRule("")),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAlertRuleCreatedDisabled(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(alertRule(`  enabled = false`)),
				Check:  resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "enabled", "false"),
			},
		},
	})
}

func TestAlertRuleValidation(t *testing.T) {
	core := newFakeCore(t)
	rule := func(metric, condition, threshold, duration, extra string) string {
		return imageService("") + `
resource "brimble_alert_rule" "cpu" {
  project_id       = brimble_service.api.id
  name             = "rule"
  metric           = "` + metric + `"
  condition        = "` + condition + `"
  threshold        = ` + threshold + `
  duration_seconds = ` + duration + `
` + extra + `
}`
	}
	cases := []struct {
		message string
		config  string
	}{
		{"Unknown metric", rule("disk", "above", "50", "60", "")},
		{"Unknown condition", rule("cpu_usage_percent", "over", "50", "60", "")},
		{"Invalid threshold", rule("cpu_usage_percent", "above", "150", "60", "")},
		{"Invalid threshold", rule("container_restarts", "above", "0", "60", "")},
		{"Invalid duration", rule("container_restarts", "above", "3", "30", "")},
		{"Invalid cooldown", rule("container_restarts", "above", "3", "60", "  cooldown_seconds = 10")},
		{"Unknown channel mode", rule("container_restarts", "above", "3", "60", `  channel_mode = "some"`)},
		{"Channels don't match the mode", rule("container_restarts", "above", "3", "60", `  channel_mode = "specific_channels"`)},
		{"Channels don't match the mode", rule("container_restarts", "above", "3", "60", `  channel_ids = ["user-1"]`)},
	}
	for _, c := range cases {
		t.Run(c.message, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories(),
				Steps:                    []resource.TestStep{{Config: core.config(c.config), ExpectError: regexp.MustCompile(c.message)}},
			})
		})
	}
}

func TestAlertRuleChannelModeKnownOnlyAtApply(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: core.config(alertRule(`  channel_mode = brimble_service.api.id == "" ? "specific_channels" : "all_channels"`)),
			Check:  resource.TestCheckResourceAttr("brimble_alert_rule.cpu", "channel_mode", "all_channels"),
		}},
	})
}

func TestAlertRuleReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(alertRule(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/projects/:id/alert-rules") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create alert rule"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/projects/:id/alert-rules/:id") },
				Config:      core.config(alertRule(`  enabled = false`)),
				ExpectError: regexp.MustCompile("Unable to disable the alert rule"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id/alert-rules/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read alert rule"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/projects/:id/alert-rules/:id") },
				Config:      core.config(alertRule(`  cooldown_seconds = 900`)),
				ExpectError: regexp.MustCompile("Unable to update alert rule"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/projects/:id/alert-rules/:id") },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to delete alert rule"),
			},
		},
	})
}

func TestServiceAlerting(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(imageService(`  alerting_enabled = false`)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "alerting_enabled", "false"),
			},
			{
				Config: core.config(imageService(`  alerting_enabled = true`)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "alerting_enabled", "true"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/projects/:id/alerting") },
				Config:      core.config(imageService(`  alerting_enabled = false`)),
				ExpectError: regexp.MustCompile("Unable to change alerting"),
			},
		},
	})

	failing := newFakeCore(t)
	failing.fail("PATCH /v1/projects/:id/alerting")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config:      failing.config(imageService(`  alerting_enabled = false`)),
			ExpectError: regexp.MustCompile("Unable to change alerting"),
		}},
	})
}
