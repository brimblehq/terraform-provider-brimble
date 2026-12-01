package client

import (
	"context"
	"fmt"
	"time"
)

var pollInterval = 5 * time.Second

type deployOutcome int

const (
	deployRunning deployOutcome = iota
	deploySucceeded
	deployFailed
)

func outcomeOf(status string) deployOutcome {
	switch status {
	case "ACTIVE", "NOMAD_READY", "INACTIVE":
		return deploySucceeded
	case "FAILED", "NOMAD_FAILED", "CANCELLED", "DEGRADED", "PAYMENT DUE", "SUPERSEDED":
		return deployFailed
	default:
		return deployRunning
	}
}

func (c *Client) WaitForDeploy(ctx context.Context, projectID, logID string) error {
	return poll(ctx, func() (bool, error) {
		logs, err := c.ListDeployLogs(ctx, projectID)
		if isTransient(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		for _, log := range logs {
			if log.ID != logID {
				continue
			}
			outcome := outcomeOf(log.Status)
			if outcome == deployFailed {
				return false, fmt.Errorf("deployment %s ended %s: %s", logID, log.Status, log.Message)
			}
			return outcome == deploySucceeded, nil
		}
		return false, nil
	})
}

func (c *Client) WaitForDatabase(ctx context.Context, id string) error {
	return poll(ctx, func() (bool, error) {
		project, err := c.GetProject(ctx, id)
		if isTransient(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if project.ProvisionProgress == nil {
			return outcomeOf(project.Status) == deploySucceeded, nil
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
