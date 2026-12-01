package client

import (
	"context"
	"net/http"
	"net/url"
)

type AutoscalingGroup struct {
	ID            string `json:"_id"`
	Name          string `json:"name"`
	Active        bool   `json:"active"`
	Replicas      int64  `json:"replicas"`
	MinContainers int64  `json:"min_containers"`
	MaxContainers int64  `json:"max_containers"`
	MaxCPU        int64  `json:"max_cpu"`
	MaxMemory     int64  `json:"max_memory"`
}

type AutoscalingGroupRequest struct {
	Name          string `json:"name"`
	Active        bool   `json:"active"`
	Replicas      *int64 `json:"replicas,omitempty"`
	MinContainers *int64 `json:"min_containers,omitempty"`
	MaxContainers *int64 `json:"max_containers,omitempty"`
	MaxCPU        *int64 `json:"max_cpu,omitempty"`
	MaxMemory     *int64 `json:"max_memory,omitempty"`
	TeamID        string `json:"team_id,omitempty"`
}

func autoscalingPath(id string) string {
	return "/v1/autoscaling/" + url.PathEscape(id)
}

func (c *Client) CreateAutoscalingGroup(ctx context.Context, req AutoscalingGroupRequest) (AutoscalingGroup, error) {
	req.TeamID = c.teamID
	var group AutoscalingGroup
	err := c.do(ctx, http.MethodPost, "/v1/autoscaling", nil, req, &group)
	return group, err
}

func (c *Client) GetAutoscalingGroup(ctx context.Context, id string) (AutoscalingGroup, error) {
	var group AutoscalingGroup
	err := c.do(ctx, http.MethodGet, autoscalingPath(id), nil, nil, &group)
	return group, err
}

func (c *Client) UpdateAutoscalingGroup(ctx context.Context, id string, req AutoscalingGroupRequest) error {
	req.TeamID = c.teamID
	return c.do(ctx, http.MethodPut, autoscalingPath(id), nil, req, nil)
}

func (c *Client) DeleteAutoscalingGroup(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, autoscalingPath(id), nil, nil, nil)
}

func (c *Client) ListAutoscalingGroups(ctx context.Context) ([]AutoscalingGroup, error) {
	var groups []AutoscalingGroup
	err := c.do(ctx, http.MethodGet, "/v1/autoscaling", nil, nil, &groups)
	return groups, err
}
