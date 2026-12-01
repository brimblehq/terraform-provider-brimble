package client

import (
	"context"
	"net/http"
	"net/url"
)

func (c *Client) AvailableDatabases(ctx context.Context) ([]DatabaseImage, error) {
	var images []DatabaseImage
	err := c.do(ctx, http.MethodGet, "/v1/projects/available-databases", nil, nil, &images)
	return images, err
}

func (c *Client) CreateDatabase(ctx context.Context, req CreateDatabaseRequest) (CreatedDatabase, error) {
	req.TeamID = c.teamID
	var created CreatedDatabase
	err := c.do(ctx, http.MethodPost, "/v1/projects/database", nil, req, &created)
	return created, err
}

func (c *Client) UpdateDatabase(ctx context.Context, id string, req UpdateDatabaseRequest) error {
	return c.do(ctx, http.MethodPut, "/v1/projects/database/"+url.PathEscape(id), nil, req, nil)
}

func (c *Client) EnableDatabaseTLS(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/v1/projects/database/tls", nil, projectRef{ProjectID: id}, nil)
}

func (c *Client) EnableDatabasePgBouncer(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/v1/projects/database/pgbouncer", nil, projectRef{ProjectID: id}, nil)
}
