package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func bucket(body string) string {
	return serviceEnvironment + `
resource "brimble_bucket" "uploads" {
  name           = "uploads"
  region         = "abj"
  environment_id = brimble_environment.production.id
` + body + `
}`
}

const credential = `
resource "brimble_bucket_credential" "app" {
  bucket_id = brimble_bucket.uploads.id
  role      = "Editor"
}`

func TestBucketLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(bucket("") + credential),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_bucket.uploads", "bucket_name", "uploads-x1"),
					resource.TestCheckResourceAttr("brimble_bucket.uploads", "public", "false"),
					resource.TestCheckNoResourceAttr("brimble_bucket.uploads", "cors_rule.#"),
					resource.TestMatchResourceAttr("brimble_bucket_credential.app", "secret_access_key", regexp.MustCompile("^secret-cred")),
					resource.TestCheckResourceAttr("brimble_bucket_credential.app", "region", "abj"),
				),
			},
			{
				Config: core.config(bucket(`
  public = true
  cors_rule = [{
    allowed_origins = ["https://app.example.com"]
    allowed_methods = ["GET", "PUT"]
    allowed_headers = ["*"]
    max_age_seconds = 600
  }]
  lifecycle_rule = [{
    prefix          = "tmp/"
    expiration_days = 7
  }, {
    expiration_days = 30
  }]`) + credential),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_bucket.uploads", "public", "true"),
					resource.TestCheckResourceAttr("brimble_bucket.uploads", "cors_rule.0.max_age_seconds", "600"),
					resource.TestCheckNoResourceAttr("brimble_bucket.uploads", "cors_rule.0.expose_headers"),
					resource.TestCheckResourceAttr("brimble_bucket.uploads", "lifecycle_rule.0.prefix", "tmp/"),
					resource.TestCheckNoResourceAttr("brimble_bucket.uploads", "lifecycle_rule.1.prefix"),
				),
			},
			{
				ResourceName:            "brimble_bucket.uploads",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_destroy"},
			},
		},
	})

	if len(core.buckets) != 0 {
		t.Fatalf("buckets left after destroy: %d", len(core.buckets))
	}
}

func TestBucketLinkedToAServiceAndForceDestroy(t *testing.T) {
	core := newFakeCore(t)
	core.bucketsHaveObjects = true
	linked := core.config(imageService("") + `
resource "brimble_bucket" "uploads" {
  name           = "uploads"
  region         = "abj"
  environment_id = brimble_environment.production.id
  project_id     = brimble_service.api.id
  force_destroy  = true
}`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: linked,
			Check:  resource.TestCheckResourceAttrPair("brimble_bucket.uploads", "project_id", "brimble_service.api", "id"),
		}},
	})
}

func TestBucketWithObjectsRefusesDestroyWithoutForce(t *testing.T) {
	core := newFakeCore(t)
	core.bucketsHaveObjects = true

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(bucket(""))},
			{
				Config:      core.config(serviceEnvironment),
				ExpectError: regexp.MustCompile("Bucket is not empty"),
			},
			{Config: core.config(bucket(`  force_destroy = true`))},
		},
	})
}

func TestBucketAndCredentialRemovedOutsideTerraform(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(bucket("") + credential)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, bucket := range core.buckets {
						bucket.credentials = nil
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
					clear(core.buckets)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestBucketCredentialRole(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{{
			Config: core.config(bucket("") + `
resource "brimble_bucket_credential" "app" {
  bucket_id = brimble_bucket.uploads.id
  role      = "Owner"
}`),
			ExpectError: regexp.MustCompile("role must be ReadOnly or Editor"),
		}},
	})
}

func TestBucketReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(bucket(""))
	withCredential := core.config(bucket("") + credential)
	public := core.config(bucket(`  public = true`) + credential)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/storage/buckets") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create bucket"),
			},
			{
				PreConfig:   func() { core.fail("PUT /v1/storage/buckets/:id/iac") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to hand the bucket to IaC"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/storage/buckets/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read bucket"),
			},
			{
				PreConfig:   func() { core.fail("POST /v1/storage/buckets/:id/credentials") },
				Config:      withCredential,
				ExpectError: regexp.MustCompile("Unable to create bucket credential"),
			},
			{
				PreConfig:   func() { core.fail("POST /v1/decrypt") },
				Config:      withCredential,
				ExpectError: regexp.MustCompile("Unable to read the credential secret"),
			},
			{Config: withCredential},
			{
				PreConfig:   func() { core.fail("GET /v1/storage/buckets/:id/credentials") },
				Config:      withCredential,
				ExpectError: regexp.MustCompile("Unable to read bucket credentials"),
			},
			{
				PreConfig:   func() { core.fail("PATCH /v1/storage/buckets/:id") },
				Config:      public,
				ExpectError: regexp.MustCompile("Unable to update bucket"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/storage/buckets/:id/credentials/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to delete bucket credential"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/storage/buckets/:id") },
				Config:      core.config(serviceEnvironment),
				ExpectError: regexp.MustCompile("Unable to delete bucket"),
			},
		},
	})
}

func TestBucketImportThatCanNotBeClaimed(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(bucket(""))},
			{
				PreConfig:         func() { core.fail("PUT /v1/storage/buckets/:id/iac") },
				ResourceName:      "brimble_bucket.uploads",
				ImportState:       true,
				ImportStateIdFunc: resourceID("brimble_bucket.uploads"),
				ExpectError:       regexp.MustCompile("Unable to hand the bucket to IaC"),
			},
		},
	})
}
