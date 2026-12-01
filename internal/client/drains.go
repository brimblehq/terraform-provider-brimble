package client

import (
	"context"
	"net/http"
	"net/url"
)

type DrainS3 struct {
	Bucket          string `json:"bucket"`
	Region          string `json:"region"`
	Endpoint        string `json:"endpoint"`
	KeyPrefix       string `json:"keyPrefix"`
	StorageBucketID string `json:"storageBucketId"`
}

type LogDrain struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	URL          string   `json:"url"`
	HeaderKeys   []string `json:"headerKeys"`
	S3           *DrainS3 `json:"s3"`
	Sources      []string `json:"sources"`
	Status       string   `json:"status"`
	StatusReason string   `json:"statusReason"`
}

type DrainS3Request struct {
	StorageBucketID string `json:"storageBucketId,omitempty"`
	Bucket          string `json:"bucket,omitempty"`
	Region          string `json:"region,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	KeyPrefix       string `json:"keyPrefix"`
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
}

type LogDrainRequest struct {
	Name    string            `json:"name"`
	Type    string            `json:"type,omitempty"`
	URL     string            `json:"url,omitempty"`
	Enabled bool              `json:"enabled"`
	Headers map[string]string `json:"headers,omitzero"`
	Sources []string          `json:"sources,omitempty"`
	S3      *DrainS3Request   `json:"s3,omitempty"`
}

type DrainSubscription struct {
	Enabled bool `json:"enabled"`
}

type ProjectDrain struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Subscription DrainSubscription `json:"subscription"`
}

func drainPath(id string) string {
	return "/v1/drains/" + url.PathEscape(id)
}

func (c *Client) CreateDrain(ctx context.Context, req LogDrainRequest) (LogDrain, error) {
	var drain LogDrain
	err := c.do(ctx, http.MethodPost, "/v1/drains", nil, req, &drain)
	return drain, err
}

func (c *Client) GetDrain(ctx context.Context, id string) (LogDrain, error) {
	var drain LogDrain
	err := c.do(ctx, http.MethodGet, drainPath(id), nil, nil, &drain)
	return drain, err
}

func (c *Client) UpdateDrain(ctx context.Context, id string, req LogDrainRequest) (LogDrain, error) {
	var drain LogDrain
	err := c.do(ctx, http.MethodPatch, drainPath(id), nil, req, &drain)
	return drain, err
}

func (c *Client) DeleteDrain(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, drainPath(id), nil, nil, nil)
}

func (c *Client) ProjectDrains(ctx context.Context, projectID string) ([]ProjectDrain, error) {
	var drains []ProjectDrain
	err := c.do(ctx, http.MethodGet, projectPath(projectID)+"/drains", nil, nil, &drains)
	return drains, err
}

func (c *Client) SetDrainSubscription(ctx context.Context, projectID, drainID string, enabled bool) error {
	return c.do(ctx, http.MethodPatch, projectPath(projectID)+"/drains/"+url.PathEscape(drainID)+"/subscription", nil, DrainSubscription{Enabled: enabled}, nil)
}

func (c *Client) ListDrains(ctx context.Context) ([]LogDrain, error) {
	var drains []LogDrain
	err := c.do(ctx, http.MethodGet, "/v1/drains", nil, nil, &drains)
	return drains, err
}
