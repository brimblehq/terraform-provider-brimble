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
	return c.do(ctx, http.MethodPost, projectPath(projectID)+"/volume/detach", nil, nil, nil)
}

type volumeList struct {
	Data []Volume `json:"data"`
}

func (c *Client) ListVolumes(ctx context.Context) ([]Volume, error) {
	var list volumeList
	err := c.do(ctx, http.MethodGet, "/v1/volumes", c.listQuery(), nil, &list)
	return list.Data, err
}

type VolumeSnapshotSchedule struct {
	Enabled       bool  `json:"enabled"`
	HourUTC       int64 `json:"hour_utc"`
	RetentionDays int64 `json:"retention_days"`
}

func volumeSnapshotSchedulePath(id string) string {
	return volumePath(id) + "/snapshot-schedule"
}

func (c *Client) GetVolumeSnapshotSchedule(ctx context.Context, id string) (VolumeSnapshotSchedule, error) {
	var schedule VolumeSnapshotSchedule
	err := c.do(ctx, http.MethodGet, volumeSnapshotSchedulePath(id), nil, nil, &schedule)
	return schedule, err
}

func (c *Client) SetVolumeSnapshotSchedule(ctx context.Context, id string, schedule VolumeSnapshotSchedule) error {
	return c.do(ctx, http.MethodPatch, volumeSnapshotSchedulePath(id), nil, schedule, nil)
}
