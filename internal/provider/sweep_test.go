package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

var acceptancePrefixes = []string{"acc-", "accps-"}

func TestMain(m *testing.M) {
	resource.TestMain(m)
}

func init() {
	resource.AddTestSweepers("brimble_environment", &resource.Sweeper{Name: "brimble_environment", F: sweepEnvironments})
	resource.AddTestSweepers("brimble_volume", &resource.Sweeper{Name: "brimble_volume", Dependencies: []string{"brimble_environment"}, F: sweepVolumes})
	resource.AddTestSweepers("brimble_log_drain", &resource.Sweeper{Name: "brimble_log_drain", F: sweepDrains})
	resource.AddTestSweepers("brimble_autoscaling_group", &resource.Sweeper{Name: "brimble_autoscaling_group", Dependencies: []string{"brimble_environment"}, F: sweepAutoscalingGroups})
}

func fromAcceptanceTest(name string) bool {
	return slices.ContainsFunc(acceptancePrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

func sweepClient() *client.Client {
	apiURL := os.Getenv("BRIMBLE_API_URL")
	if apiURL == "" {
		apiURL = defaultAPIURL
	}
	return client.New(apiURL, os.Getenv("BRIMBLE_API_KEY"), os.Getenv("BRIMBLE_TEAM_ID"), "sweeper")
}

func sweepEnvironments(string) error {
	ctx := context.Background()
	c := sweepClient()
	environments, err := c.ListEnvironments(ctx)
	if err != nil {
		return fmt.Errorf("list environments: %w", err)
	}
	var failures []error
	for _, environment := range environments {
		if !fromAcceptanceTest(environment.Name) {
			continue
		}
		buckets, err := c.ListBuckets(ctx, environment.ID)
		if err != nil {
			failures = append(failures, fmt.Errorf("list buckets in %s: %w", environment.Name, err))
			continue
		}
		for _, bucket := range buckets {
			if err := c.DeleteBucket(ctx, bucket.ID, true); err != nil {
				failures = append(failures, fmt.Errorf("delete bucket %s: %w", bucket.Name, err))
			}
		}
		if err := c.DeleteEnvironment(ctx, environment.ID); err != nil {
			failures = append(failures, fmt.Errorf("delete environment %s: %w", environment.Name, err))
		}
	}
	return errors.Join(failures...)
}

func sweepVolumes(string) error {
	ctx := context.Background()
	c := sweepClient()
	volumes, err := c.ListVolumes(ctx)
	if err != nil {
		return fmt.Errorf("list volumes: %w", err)
	}
	var failures []error
	for _, volume := range volumes {
		if !fromAcceptanceTest(volume.Name) {
			continue
		}
		if err := c.DeleteVolume(ctx, volume.ID); err != nil && !client.IsNotFound(err) {
			failures = append(failures, fmt.Errorf("delete volume %s: %w", volume.Name, err))
		}
	}
	return errors.Join(failures...)
}

func sweepDrains(string) error {
	ctx := context.Background()
	c := sweepClient()
	drains, err := c.ListDrains(ctx)
	if err != nil {
		return fmt.Errorf("list log drains: %w", err)
	}
	var failures []error
	for _, drain := range drains {
		if !fromAcceptanceTest(drain.Name) {
			continue
		}
		if err := c.DeleteDrain(ctx, drain.ID); err != nil && !client.IsNotFound(err) {
			failures = append(failures, fmt.Errorf("delete log drain %s: %w", drain.Name, err))
		}
	}
	return errors.Join(failures...)
}

func sweepAutoscalingGroups(string) error {
	ctx := context.Background()
	c := sweepClient()
	groups, err := c.ListAutoscalingGroups(ctx)
	if err != nil {
		return fmt.Errorf("list autoscaling groups: %w", err)
	}
	var failures []error
	for _, group := range groups {
		if !fromAcceptanceTest(group.Name) {
			continue
		}
		if err := c.DeleteAutoscalingGroup(ctx, group.ID); err != nil && !client.IsNotFound(err) {
			failures = append(failures, fmt.Errorf("delete autoscaling group %s: %w", group.Name, err))
		}
	}
	return errors.Join(failures...)
}
