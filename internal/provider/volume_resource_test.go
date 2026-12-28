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

func volume(attributes string) string {
	return `
resource "brimble_volume" "data" {
  name   = "data"
  size   = 20
  region = "region-1"
` + attributes + `
}`
}

func serviceWithVolume(mountPath string) string {
	return volume("") + imageService(`
  volume = {
    id         = brimble_volume.data.id
    mount_path = "`+mountPath+`"
  }`)
}

func serviceWithDisk(size int) string {
	return imageService(fmt.Sprintf(`
  persistent_disk = {
    size       = %d
    mount_path = "/data"
  }`, size))
}

func attachedProject(core *fakeCore) string {
	core.mu.Lock()
	defer core.mu.Unlock()
	for _, volume := range core.volumes {
		if volume.Name == "data" {
			return volume.AttachedProjectID
		}
	}
	return ""
}

func TestVolumeLifecycle(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(volume("")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_volume.data", "type", "web"),
					resource.TestCheckResourceAttr("brimble_volume.data", "size", "20"),
					resource.TestCheckResourceAttr("brimble_volume.data", "region", "region-1"),
					resource.TestCheckNoResourceAttr("brimble_volume.data", "attached_project_id"),
				),
			},
			{
				Config: core.config(volume(`  type = "database"`)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("brimble_volume.data", plancheck.ResourceActionReplace)},
				},
			},
			{
				ResourceName:      "brimble_volume.data",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					clear(core.volumes)
				},
				Config:             core.config(volume(`  type = "database"`)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestVolumeValidation(t *testing.T) {
	core := newFakeCore(t)
	cases := []struct {
		message string
		config  string
	}{
		{"Invalid volume name", strings.Replace(volume(""), `= "data"`, `= "Data_1"`, 1)},
		{"Invalid volume size", strings.Replace(volume(""), "size   = 20", "size   = 60", 1)},
		{"Unknown volume type", volume(`  type = "cache"`)},
		{"Choose one volume", volume("") + imageService(`
  volume          = { id = brimble_volume.data.id, mount_path = "/data" }
  persistent_disk = { size = 10, mount_path = "/x" }`)},
		{"Invalid mount path", serviceWithVolume("/")},
		{"Invalid mount path", imageService(`  persistent_disk = { size = 10, mount_path = "data" }`)},
		{"Invalid disk size", serviceWithDisk(200)},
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

func TestServiceAttachesAndDetachesVolume(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(serviceWithVolume("/data")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("brimble_service.api", "volume.id", "brimble_volume.data", "id"),
					resource.TestCheckResourceAttr("brimble_service.api", "volume.mount_path", "/data"),
					func(state *terraform.State) error {
						if attachedProject(core) != state.RootModule().Resources["brimble_service.api"].Primary.ID {
							return fmt.Errorf("volume not attached")
						}
						return nil
					},
				),
			},
			{
				Config: core.config(serviceWithVolume("/var/lib/data")),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "volume.mount_path", "/var/lib/data"),
			},
			{
				Config: core.config(volume("") + imageService("")),
				Check: func(*terraform.State) error {
					if attachedProject(core) != "" {
						return fmt.Errorf("volume still attached")
					}
					return nil
				},
			},
		},
	})
}

func TestServiceVolumeSwapsAreRefused(t *testing.T) {
	core := newFakeCore(t)
	other := `
resource "brimble_volume" "other" {
  name   = "other"
  size   = 10
  region = "region-1"
}`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(other + serviceWithVolume("/data"))},
			{
				Config:      core.config(other + volume("") + imageService(`  volume = { id = brimble_volume.other.id, mount_path = "/data" }`)),
				ExpectError: regexp.MustCompile("Detach the current volume first"),
			},
			{
				Config:      core.config(other + volume("") + imageService(`  persistent_disk = { size = 10, mount_path = "/data" }`)),
				ExpectError: regexp.MustCompile("Detach the current volume first"),
			},
		},
	})
}

func TestServicePersistentDisk(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(serviceWithDisk(10)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "persistent_disk.size", "10"),
			},
			{
				Config: core.config(serviceWithDisk(30)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "persistent_disk.size", "30"),
			},
			{
				Config:      core.config(serviceWithDisk(20)),
				ExpectError: regexp.MustCompile("Disks can't shrink"),
			},
			{
				Config:      core.config(volume("") + imageService(`  volume = { id = brimble_volume.data.id, mount_path = "/data" }`)),
				ExpectError: regexp.MustCompile("Detach the current volume first"),
			},
			{
				ResourceName:            "brimble_service.api",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"deploy_on_change"},
			},
		},
	})
}

func TestServiceAutoscalingGroup(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(imageService(`  autoscaling_group_id = "group-1"`)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "autoscaling_group_id", "group-1"),
			},
			{
				Config: core.config(imageService(`  autoscaling_group_id = "group-2"`)),
				Check:  resource.TestCheckResourceAttr("brimble_service.api", "autoscaling_group_id", "group-2"),
			},
			{
				Config: core.config(imageService("")),
				Check:  resource.TestCheckNoResourceAttr("brimble_service.api", "autoscaling_group_id"),
			},
		},
	})
}

func TestVolumeReportsCoreErrors(t *testing.T) {
	core := newFakeCore(t)
	config := core.config(volume(""))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("POST /v1/volumes") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to create volume"),
			},
			{Config: config},
			{
				PreConfig:   func() { core.fail("GET /v1/volumes/:id") },
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to read volume"),
			},
			{
				Config:      core.config(serviceWithVolume("/data")),
				PreConfig:   func() { core.fail("POST /v1/projects") },
				ExpectError: regexp.MustCompile("Unable to create service"),
			},
			{Config: core.config(serviceWithVolume("/data"))},
			{
				PreConfig:   func() { core.fail("POST /v1/projects/:id/volume/detach") },
				Config:      core.config(volume("") + imageService("")),
				ExpectError: regexp.MustCompile("Unable to detach the volume"),
			},
			{
				PreConfig:   func() { core.fail("DELETE /v1/volumes/:id") },
				Config:      core.config(imageService("")),
				ExpectError: regexp.MustCompile("Unable to delete volume"),
			},
		},
	})
}

func TestVolumeAttachedElsewhereCanNotBeDeleted(t *testing.T) {
	core := newFakeCore(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{Config: core.config(volume(""))},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, volume := range core.volumes {
						volume.AttachedProjectID = "prj-elsewhere"
					}
				},
				Config:      core.config(serviceEnvironment),
				ExpectError: regexp.MustCompile("detach it before deleting"),
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for _, volume := range core.volumes {
						volume.AttachedProjectID = ""
					}
				},
				Config: core.config(serviceEnvironment),
			},
		},
	})
}

func volumeSchedule(core *fakeCore) client.VolumeSnapshotSchedule {
	core.mu.Lock()
	defer core.mu.Unlock()
	for id, volume := range core.volumes {
		if volume.Name == "data" {
			return core.snapshotSchedules[id]
		}
	}
	return client.VolumeSnapshotSchedule{}
}

func expectVolumeSchedule(core *fakeCore, want client.VolumeSnapshotSchedule) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := volumeSchedule(core); got != want {
			return fmt.Errorf("snapshot schedule = %+v, want %+v", got, want)
		}
		return nil
	}
}

func TestVolumeSnapshotSchedule(t *testing.T) {
	core := newFakeCore(t)
	daily := volume("  snapshot_schedule = {}")
	nightly := volume("  snapshot_schedule = { hour_utc = 3, retention_days = 14 }")
	update := plancheck.ExpectResourceAction("brimble_volume.data", plancheck.ResourceActionUpdate)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: core.config(daily),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("brimble_volume.data", "snapshot_schedule.hour_utc", "0"),
					resource.TestCheckResourceAttr("brimble_volume.data", "snapshot_schedule.retention_days", "7"),
					expectVolumeSchedule(core, client.VolumeSnapshotSchedule{Enabled: true, HourUTC: 0, RetentionDays: 7}),
				),
			},
			{
				Config:           core.config(nightly),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{update}},
				Check:            expectVolumeSchedule(core, client.VolumeSnapshotSchedule{Enabled: true, HourUTC: 3, RetentionDays: 14}),
			},
			{
				ResourceName:            "brimble_volume.data",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"snapshot_schedule"},
			},
			{
				PreConfig: func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					for id := range core.snapshotSchedules {
						core.snapshotSchedules[id] = client.VolumeSnapshotSchedule{}
					}
				},
				Config:           core.config(nightly),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{update}},
				Check:            expectVolumeSchedule(core, client.VolumeSnapshotSchedule{Enabled: true, HourUTC: 3, RetentionDays: 14}),
			},
			{
				Config:           core.config(volume("")),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{update}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("brimble_volume.data", "snapshot_schedule.hour_utc"),
					expectVolumeSchedule(core, client.VolumeSnapshotSchedule{}),
				),
			},
		},
	})
}

func TestVolumeSnapshotScheduleFailures(t *testing.T) {
	core := newFakeCore(t)
	daily := core.config(volume("  snapshot_schedule = {}"))
	nightly := core.config(volume("  snapshot_schedule = { hour_utc = 3 }"))
	scheduleRoute := "/v1/volumes/:id/snapshot-schedule"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { core.fail("PATCH " + scheduleRoute) },
				Config:      daily,
				ExpectError: regexp.MustCompile("Unable to set the volume's snapshot schedule"),
			},
			{Config: daily},
			{
				PreConfig:   func() { core.fail("GET " + scheduleRoute) },
				Config:      daily,
				ExpectError: regexp.MustCompile("Unable to read the volume's snapshot schedule"),
			},
			{
				PreConfig:   func() { core.fail("PATCH " + scheduleRoute) },
				Config:      nightly,
				ExpectError: regexp.MustCompile("Unable to update the volume's snapshot schedule"),
			},
			{
				PreConfig:   func() { core.failAfter["PATCH "+scheduleRoute] = "GET /v1/volumes/:id" },
				Config:      nightly,
				ExpectError: regexp.MustCompile("Unable to read volume"),
			},
		},
	})
}

func TestVolumeSnapshotScheduleValidation(t *testing.T) {
	core := newFakeCore(t)
	cases := []struct {
		message string
		config  string
	}{
		{"Invalid snapshot hour", volume("  snapshot_schedule = { hour_utc = 24 }")},
		{"Invalid snapshot hour", volume("  snapshot_schedule = { hour_utc = -1 }")},
		{"Invalid snapshot retention", volume("  snapshot_schedule = { retention_days = 0 }")},
		{"Invalid snapshot retention", volume("  snapshot_schedule = { retention_days = 31 }")},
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
