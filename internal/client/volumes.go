package client

import (
	"context"
	"net/http"
	"net/url"
)

type VolumeRegion struct {
	ID string `json:"id"`
}

type Volume struct {
	ID                string        `json:"id"`
	Name              string        `json:"name"`
	Type              string        `json:"type"`
	Size              int64         `json:"size"`
	Region            *VolumeRegion `json:"region"`
	AttachedProjectID string        `json:"attached_project_id"`
}

type CreateVolumeRequest struct {
	Name   string `json:"name"`
	SizeGB int64  `json:"sizeGB"`
	Region string `json:"region"`
	Type   string `json:"type"`
	TeamID string `json:"teamId,omitempty"`
}

type detachedVolume struct {
	ID string `json:"id"`
}

func volumePath(id string) string {
	return "/v1/volumes/" + url.PathEscape(id)
}

func (c *Client) CreateVolume(ctx context.Context, req CreateVolumeRequest) (Volume, error) {
	req.TeamID = c.teamID
	var volume Volume
	err := c.do(ctx, http.MethodPost, "/v1/volumes", nil, req, &volume)
	return volume, err
}

func (c *Client) GetVolume(ctx context.Context, id string) (Volume, error) {
	var volume Volume
	err := c.do(ctx, http.MethodGet, volumePath(id), nil, nil, &volume)
	return volume, err
}

func (c *Client) DeleteVolume(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, volumePath(id), nil, nil, nil)
}

func (c *Client) DetachVolume(ctx context.Context, projectID string) error {
	var detached detachedVolume
	return c.do(ctx, http.MethodPost, projectPath(projectID)+"/volume/detach", nil, nil, &detached)
}
