package provider

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

func databaseUser(attributes string) string {
	return postgres("") + `
resource "brimble_database_user" "reporting" {
  database_id = brimble_database.db.id
  username    = "reporting"
  permission  = "readonly"
  databases   = ["app"]
` + attributes + `
}`
}

func bucketLink(attributes string) string {
	return bucket("") + strings.TrimPrefix(imageService(""), serviceEnvironment) + `
resource "brimble_bucket_link" "api" {
  bucket_id  = brimble_bucket.uploads.id
  project_id = brimble_service.api.id
` + attributes + `
}`
}

func TestDatabaseUserLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(databaseUser("")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_database_user.reporting", "status", "active"),
					resource.TestCheckResourceAttrWith("brimble_database_user.reporting", "password", func(value string) error {
						if !strings.HasPrefix(value, "generated-") {
							return fmt.Errorf("password = %q", value)
						}
						return nil
					}),
				),
			},
			{
				Config: core.config(strings.Replace(databaseUser(""), `"readonly"`, `"readwrite"`, 1)),
				Check:  resource.TestCheckResourceAttr("brimble_database_user.reporting", "permission", "readwrite"),
			},
			{
				Config: core.config(databaseUser(`  password = "chosen-password"`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("brimble_database_user.reporting", plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckResourceAttr("brimble_database_user.reporting", "password", "chosen-password"),
			},
			{
				ResourceName:            "brimble_database_user.reporting",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password"},
				ImportStateIdFunc: func(state *terraform.State) (string, error) {
					attributes := state.RootModule().Resources["brimble_database_user.reporting"].Primary.Attributes
					return attributes["database_id"] + "/" + attributes["id"], nil
				},
			},
			{ResourceName: "brimble_database_user.reporting", ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile("Invalid import ID")},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.databaseUsers = map[string]*client.DatabaseUser{}
				},
				Config:             core.config(databaseUser(`  password = "chosen-password"`)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestDatabaseUserValidation(t *testing.T) {
	core := newFakeCore(t)
	cases := []struct {
		message string
		config  string
	}{
		{"Invalid username", strings.Replace(databaseUser(""), `= "reporting"`, `= "1reporting"`, 1)},
		{"Unknown permission", strings.Replace(databaseUser(""), `"readonly"`, `"admin"`, 1)},
		{"Invalid databases", strings.Replace(databaseUser(""), `["app"]`, `[]`, 1)},
		{"Invalid password", databaseUser(`  password = "short"`)},
	}
	for index, c := range cases {
		t.Run(strconv.Itoa(index), func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: core.providers(),
				Steps:                    []resource.TestStep{{Config: core.config(c.config), ExpectError: regexp.MustCompile(c.message)}},
			})
		})
	}
}

func TestDatabaseUserReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(databaseUser(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/projects/database/:id/users") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create database user"),
			},
			{
				PreConfig:   func() { core.failDecryptAfterUserCreate = true },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read the user's password"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.databaseUsers = map[string]*client.DatabaseUser{}
				},
				Config: config,
			},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/database/:id/users/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read database user"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/projects/database/:id/users/:id") },
				Config:      core.config(strings.Replace(databaseUser(""), `["app"]`, `["app", "reports"]`, 1)),
				ExpectError: regexp.MustCompile("Unable to update database user"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/projects/database/:id/users/:id") },
				Config:      core.config(postgres("")),
				ExpectError: regexp.MustCompile("Unable to delete database user"),
			},
		},
	})
}

func TestBucketLinkLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(bucketLink("")),
				Check:  resource.TestCheckResourceAttrSet("brimble_bucket_link.api", "credential_id"),
			},
			{
				ResourceName:      "brimble_bucket_link.api",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ResourceName: "brimble_bucket_link.api", ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile("Invalid import ID")},
			{
				Config: core.config(bucketLink(`  credential_id = "cred-chosen"`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("brimble_bucket_link.api", plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckResourceAttr("brimble_bucket_link.api", "credential_id", "cred-chosen"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.links = map[string][]client.LinkedProject{}
				},
				Config:             core.config(bucketLink(`  credential_id = "cred-chosen"`)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.buckets = map[string]*fakeBucket{}
				},
				Config:             core.config(bucketLink(`  credential_id = "cred-chosen"`)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestBucketLinkWarnsAboutSkippedVariables(t *testing.T) {
	core := newFakeCore(t)
	core.skipLinkEnv = true

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps:                    []resource.TestStep{{Config: core.config(bucketLink(""))}},
	})
}

func TestBucketLinkReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(bucketLink(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/storage/buckets/:id/link-projects") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to link the bucket"),
			},
			{
				PreConfig:   func() { core.fail("GET /v1/storage/buckets/:id/linked-projects") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read the bucket link"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.links = map[string][]client.LinkedProject{}
					core.hideNewLinks = true
				},
				Config:      config,
				ExpectError: regexp.MustCompile("didn't list the link after creating it"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					core.hideNewLinks = false
				},
				Config: config,
			},
			{
				PreConfig:   func() { core.fail("GET /v1/storage/buckets/:id/linked-projects") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read the bucket link"),
			},
			{
				PreConfig:   func() { core.fail("POST /v1/storage/buckets/:id/unlink-projects") },
				Config:      core.config(bucket("") + strings.TrimPrefix(imageService(""), serviceEnvironment)),
				ExpectError: regexp.MustCompile("Unable to unlink the bucket"),
			},
		},
	})
}
