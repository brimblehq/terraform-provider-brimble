package client

import (
	"context"
	"fmt"
	"time"
)

var pollInterval = 5 * time.Second

var deploySucceeded = map[string]bool{"ACTIVE": true, "NOMAD_READY": true, "INACTIVE": true}

var deployFailed = map[string]bool{"FAILED": true, "NOMAD_FAILED": true, "CANCELLED": true, "DEGRADED": true, "PAYMENT DUE": true, "SUPERSEDED": true}

func (c *Client) WaitForDeploy(ctx context.Context, projectID, logID string) error {
	return poll(ctx, func() (bool, error) {
		logs, err := c.ListDeployLogs(ctx, projectID)
		if err != nil {
			return false, err
		}
		for _, log := range logs.Logs {
			if log.ID != logID {
				continue
			}
			if deployFailed[log.Status] {
				return false, fmt.Errorf("deployment %s ended %s: %s", logID, log.Status, log.Message)
			}
			return deploySucceeded[log.Status], nil
		}
		return false, nil
	})
}

func (c *Client) WaitForDatabase(ctx context.Context, id string) error {
	return poll(ctx, func() (bool, error) {
		project, err := c.GetProject(ctx, id)
		if err != nil {
			return false, err
		}
		if project.ProvisionProgress == nil {
			return deploySucceeded[project.Status], nil
		}
		switch project.ProvisionProgress.Phase {
		case "ready":
			return true, nil
		case "failed":
			return false, fmt.Errorf("database %s failed to provision: %s", id, project.ProvisionProgress.Message)
		default:
			return false, nil
		}
	})
}

func poll(ctx context.Context, done func() (bool, error)) error {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		finished, err := done()
		if err != nil {
			return err
		}
		if finished {
			return nil
		}
		timer.Reset(pollInterval)
	}
}
