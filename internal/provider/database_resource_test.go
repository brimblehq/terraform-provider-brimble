package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

func postgres(body string) string {
	return serviceEnvironment + `
resource "brimble_database" "db" {
  name           = "app-db"
  environment_id = brimble_environment.production.id
  region         = "region-1"
  engine         = "postgresql"
  version        = "17"
` + body + `
}`
}

func databaseValue(core *fakeCore, name string) string {
	for _, project := range core.projects {
		if project.database == nil {
			continue
		}
		for _, env := range project.database.environments {
			if env.Name == name {
				return env.Value
			}
		}
	}
	return ""
}

func TestDatabaseLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(postgres(`  allowed_ips = ["10.0.0.0/8"]`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_database.db", "status", "ACTIVE"),
					resource.TestCheckResourceAttr("brimble_database.db", "connection_string", "postgres://user:pass@app-db:5432/app"),
					resource.TestCheckResourceAttr("brimble_database.db", "disk", "10"),
					resource.TestCheckResourceAttr("brimble_database.db", "tls", "false"),
					func(*terraform.State) error {
						if !strings.HasPrefix(databaseValue(core, "POSTGRES_USER"), "brimble_") || databaseValue(core, "POSTGRES_DB") != "app_db" || databaseValue(core, "POSTGRES_PASSWORD") == "" {
							return fmt.Errorf("generated values not sent")
						}
						return nil
					},
				),
			},
			{
				Config: core.config(postgres(`
  cpu           = 1
  memory        = 2
  disk          = 20
  start_command = "-c shared_buffers=512MB"
  password      = "a-new-password"
  tls           = true
  pgbouncer     = true`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_database.db", "disk", "20"),
					resource.TestCheckResourceAttr("brimble_database.db", "tls", "true"),
					resource.TestCheckResourceAttr("brimble_database.db", "pgbouncer", "true"),
					resource.TestCheckResourceAttr("brimble_database.db", "start_command", "-c shared_buffers=512MB"),
				),
			},
			{
				Config: core.config(postgres(`
  cpu           = 1
  memory        = 2
  disk          = 20
  start_command = "-c shared_buffers=512MB"
  password      = "a-new-password"
  tls           = false
  pgbouncer     = true`)),
				ExpectError: regexp.MustCompile("TLS can't be turned off"),
			},
			{
				Config: core.config(postgres(`
  cpu           = 1
  memory        = 2
  disk          = 20
  start_command = "-c shared_buffers=512MB"
  password      = "a-new-password"
  tls           = true
  pgbouncer     = false`)),
				ExpectError: regexp.MustCompile("PgBouncer can't be turned off"),
			},
			{
				ResourceName:            "brimble_database.db",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password", "allowed_ips", "engine", "version"},
			},
		},
	})
}

func TestDatabaseUsesGivenValuesAndReplacesOnEngineChange(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				Config: core.config(postgres(`
  password    = "chosen"
  environment = { POSTGRES_USER = "admin" }`)),
				Check: func(*terraform.State) error {
					if databaseValue(core, "POSTGRES_USER") != "admin" || databaseValue(core, "POSTGRES_PASSWORD") != "chosen" {
						return fmt.Errorf("given values not used")
					}
					return nil
				},
			},
			{
				Config: core.config(postgres(`
  password    = "chosen"
  environment = { POSTGRES_USER = "root" }`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("brimble_database.db", plancheck.ResourceActionReplace)},
				},
			},
		},
	})
}

func TestDatabaseUnknownEngineAndFailedProvisioning(t *testing.T) {
	core := newFakeCore(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{{
			Config:      core.config(strings.Replace(postgres(""), `version        = "17"`, `version        = "9"`, 1)),
			ExpectError: regexp.MustCompile("Available: postgresql 17, neo4j 5, kafka 3"),
		}},
	})

	failing := newFakeCore(t)
	failing.databasePhase = "failed"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: failing.providers(),
		Steps:                    []resource.TestStep{{Config: failing.config(postgres("")), ExpectError: regexp.MustCompile("Database provisioning failed")}},
	})
}

func TestDatabaseRemovedOutsideTerraformIsRecreated(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(postgres(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{Config: config},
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

func TestDatabaseReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(postgres(""))
	tls := core.config(postgres(`  tls = true`))
	pooled := core.config(postgres(`
  tls       = true
  pgbouncer = true`))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("GET /v1/projects/available-databases") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to list database engines"),
			},
			{
				PreConfig:   func() { core.fail("POST /v1/projects/database") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create database"),
			},
			{
				PreConfig:   func() { core.fail("PUT /v1/projects/:id/iac") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to hand the database to IaC"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read database"),
			},
			{
				PreConfig:   func() { core.fail("GET /v1/projects/:id/settings") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read database settings"),
			},
			{
				PreConfig:   func() { core.fail("POST /v1/decrypt") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read the connection string"),
			},
			{
				PreConfig:   func() { core.fail("PUT /v1/projects/database/:id") },
				Config:      tls,
				ExpectError: regexp.MustCompile("Unable to update database"),
			},
			{
				PreConfig:   func() { core.fail("POST /v1/projects/database/tls") },
				Config:      tls,
				ExpectError: regexp.MustCompile("Unable to turn on TLS"),
			},
			{Config: tls},
			{
				PreConfig:   func() { core.fail("POST /v1/projects/database/pgbouncer") },
				Config:      pooled,
				ExpectError: regexp.MustCompile("Unable to turn on PgBouncer"),
			},
			{
				PreConfig:   func() { core.failReadAfterDatabaseUpdate = true },
				Config:      pooled,
				ExpectError: regexp.MustCompile("Unable to read database"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/projects/:id") },
				Config:      core.config(serviceEnvironment),
				ExpectError: regexp.MustCompile("Unable to delete database"),
			},
		},
	})
}

func TestDatabaseReadBackFailsAfterCreate(t *testing.T) {
	core := newFakeCore(t)
	core.failSettingsAfterDatabaseCreate = true

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps:                    []resource.TestStep{{Config: core.config(postgres("")), ExpectError: regexp.MustCompile("Unable to read database settings")}},
	})
}

func TestDatabaseImportThatCanNotBeClaimed(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: core.providers(),
		Steps: []resource.TestStep{
			{Config: core.config(postgres(""))},
			{
				PreConfig:     func() { core.fail("PUT /v1/projects/:id/iac") },
				ResourceName:  "brimble_database.db",
				ImportState:   true,
				ImportStateId: "db2",
				ExpectError:   regexp.MustCompile("Unable to hand the database to IaC"),
			},
		},
	})
}

func TestGeneratedDatabaseValues(t *testing.T) {
	neo4j := client.DatabaseImage{Name: "neo4j", Envs: []client.DatabaseEnvDefinition{{Value: "NEO4J_AUTH", Type: "auth"}, {Value: "NEO4J_ACCEPT_LICENSE_AGREEMENT", Type: "license"}}}
	values := databaseEnvironment(neo4j, "graph", "", map[string]string{})
	if !strings.HasPrefix(values[0].Value, "neo4j/") || values[1].Value != "yes" {
		t.Fatalf("neo4j values = %+v", values)
	}

	kafka := client.DatabaseImage{Name: "kafka", Envs: []client.DatabaseEnvDefinition{{Value: "KAFKA_NODE_ID"}, {Value: "CLUSTER_ID"}, {Value: "KAFKA_SASL_AUTH", Type: "auth"}, {Value: "EXTRA"}}}
	values = databaseEnvironment(kafka, "events", "", map[string]string{})
	if values[0].Value != "0" || len(values[1].Value) != kafkaClusterIDLength || values[2].Value == "" || strings.HasPrefix(values[2].Value, "neo4j/") || values[3].Value != "" {
		t.Fatalf("kafka values = %+v", values)
	}
}
