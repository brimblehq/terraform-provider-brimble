package provider

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

func httpsDrain(attributes string) string {
	return `
resource "brimble_log_drain" "logs" {
  name = "logs"
  url  = "https://logs.example.com"
` + attributes + `
}`
}

func s3Drain(s3 string) string {
	return `
resource "brimble_log_drain" "archive" {
  name = "archive"
  type = "s3"
  s3   = {
` + s3 + `
  }
}`
}

const externalBucket = `
    bucket            = "logs"
    region            = "us-east-1"
    key_prefix        = "brimble"
    access_key_id     = "AK"
    secret_access_key = "SK"`

func subscription() string {
	return imageService("") + httpsDrain("") + `
resource "brimble_log_drain_subscription" "api" {
  project_id = brimble_service.api.id
  drain_id   = brimble_log_drain.logs.id
}`
}

func TestHTTPSDrainLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(httpsDrain(`  headers = { Authorization = "Bearer one" }`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "type", "https"),
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "url", "https://logs.example.com"),
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "sources.#", "2"),
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "enabled", "true"),
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "status", "ok"),
				),
			},
			{
				Config: core.config(httpsDrain(`
  headers = { Authorization = "Bearer two", X-Team = "web" }
  sources = ["http"]
  enabled = false`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "enabled", "false"),
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "status", "disabled_user"),
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "sources.0", "http"),
				),
			},
			{
				Config: core.config(httpsDrain(`  sources = ["http"]`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_log_drain.logs", "enabled", "true"),
					resource.TestCheckNoResourceAttr("brimble_log_drain.logs", "headers"),
				),
			},
			{
				ResourceName:      "brimble_log_drain.logs",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestHTTPSDrainDrift(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(httpsDrain(`  headers = { Authorization = "Bearer one" }`))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, drain := range core.drains {
						drain.HeaderKeys = []string{"Authorization", "X-Extra"}
						drain.Status = "disabled_user"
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
					for _, drain := range core.drains {
						drain.URL = "https://logs.example.com/ingest"
						drain.HeaderKeys = []string{}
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
					core.drains = map[string]*client.LogDrain{}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestS3DrainLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(s3Drain(externalBucket)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_log_drain.archive", "s3.bucket", "logs"),
					resource.TestCheckResourceAttr("brimble_log_drain.archive", "s3.key_prefix", "brimble"),
					resource.TestCheckNoResourceAttr("brimble_log_drain.archive", "url"),
				),
			},
			{
				Config: core.config(s3Drain(`
    bucket            = "logs"
    region            = "us-east-1"
    key_prefix        = "brimble/web"
    access_key_id     = "AK2"
    secret_access_key = "SK2"`)),
				Check: resource.TestCheckResourceAttr("brimble_log_drain.archive", "s3.key_prefix", "brimble/web"),
			},
			{
				Config: core.config(s3Drain(`
    bucket            = "logs"
    region            = "us-east-1"
    key_prefix        = "brimble"
    access_key_id     = "AK2"
    secret_access_key = "SK2"`)),
				Check: resource.TestCheckResourceAttr("brimble_log_drain.archive", "s3.key_prefix", "brimble"),
			},
			{
				ResourceName:            "brimble_log_drain.archive",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"s3.access_key_id", "s3.secret_access_key"},
			},
		},
	})
}

func TestManagedBucketDrain(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(s3Drain(`    storage_bucket_id = "bucket-1"`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_log_drain.archive", "s3.bucket", "managed-logs"),
					resource.TestCheckResourceAttr("brimble_log_drain.archive", "s3.endpoint", "https://storage.brimble.io"),
				),
			},
			{
				Config: core.config(s3Drain("    storage_bucket_id = \"bucket-1\"\n    key_prefix = \"web\"")),
				Check:  resource.TestCheckResourceAttr("brimble_log_drain.archive", "s3.bucket", "managed-logs"),
			},
		},
	})
}

func TestLogDrainValidation(t *testing.T) {
	core := newFakeCore(t)
	cases := []struct {
		message string
		config  string
	}{
		{"Name too long", `
resource "brimble_log_drain" "logs" {
  name = "` + strings.Repeat("a", 65) + `"
  url  = "https://logs.example.com"
}`},
		{"Too many headers", httpsDrain(`  headers = { A = "1", B = "2", C = "3", D = "4", E = "5", F = "6", G = "7", H = "8", I = "9" }`)},
		{"Unknown source", httpsDrain(`  sources = ["build"]`)},
		{"https drains need a url", `
resource "brimble_log_drain" "logs" {
  name = "logs"
}`},
		{"Invalid url", `
resource "brimble_log_drain" "logs" {
  name = "logs"
  url  = "http://logs.example.com"
}`},
		{"Unknown drain type", httpsDrain(`  type = "kafka"`)},
		{"s3 drains need an s3 block", httpsDrain(`  type = "s3"`)},
		{"Incomplete bucket", s3Drain(`    bucket = "logs"`)},
		{"Incomplete keys", s3Drain("    storage_bucket_id = \"bucket-1\"\n    access_key_id = \"AK\"")},
		{"Invalid key prefix", s3Drain("    storage_bucket_id = \"bucket-1\"\n    key_prefix = \"/logs/\"")},
	}
	for index, c := range cases {
		t.Run(strconv.Itoa(index), func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: core.providers(),
				Steps:                    []resource.TestStep{{Config: core.config(c.config), ExpectError: regexp.MustCompile(c.message)}},
			})
		})
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{{
			Config: core.config(imageService("") + httpsDrain(`  type = brimble_service.api.id == "" ? "s3" : "https"`)),
			Check:  resource.TestCheckResourceAttr("brimble_log_drain.logs", "type", "https"),
		}},
	})
}

func TestLogDrainReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(httpsDrain(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/drains") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create log drain"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/drains/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read log drain"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/drains/:id") },
				Config:      core.config(httpsDrain(`  enabled = false`)),
				ExpectError: regexp.MustCompile("Unable to update log drain"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/drains/:id") },
				Config:      core.config(""),
				ExpectError: regexp.MustCompile("Unable to delete log drain"),
			},
		},
	})
}

func TestLogDrainSubscription(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(subscription()),
				Check:  resource.TestCheckResourceAttrSet("brimble_log_drain_subscription.api", "id"),
			},
			{
				ResourceName:      "brimble_log_drain_subscription.api",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ResourceName: "brimble_log_drain_subscription.api", ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile("Invalid import ID")},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.subscriptions = map[string]bool{}
				},
				Config:             core.config(subscription()),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: core.config(subscription())},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.projects = map[string]*fakeProject{}
				},
				Config:             core.config(subscription()),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestLogDrainSubscriptionReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(subscription())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("PATCH /v1/projects/:id/drains/:id/subscription") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to subscribe the service to the drain"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id/drains") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read the service's drains"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/projects/:id/drains/:id/subscription") },
				Config:      core.config(imageService("") + httpsDrain("")),
				ExpectError: regexp.MustCompile("Unable to unsubscribe the service from the drain"),
			},
		},
	})
}
