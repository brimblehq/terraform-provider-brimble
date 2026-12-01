package client

import (
	"context"
	"net/http"
	"net/url"
)

func environmentPath(id string) string {
	return "/v1/environments/" + url.PathEscape(id)
}

func (c *Client) CreateEnvironment(ctx context.Context, req EnvironmentRequest) (Environment, error) {
	req.TeamID = c.teamID
	var environment Environment
	err := c.do(ctx, http.MethodPost, "/v1/environments", nil, req, &environment)
	return environment, err
}

func (c *Client) GetEnvironment(ctx context.Context, id string) (Environment, error) {
	var environment Environment
	err := c.do(ctx, http.MethodGet, environmentPath(id), nil, nil, &environment)
	return environment, err
}

func (c *Client) ListEnvironments(ctx context.Context) ([]Environment, error) {
	var environments []Environment
	err := c.do(ctx, http.MethodGet, "/v1/environments", nil, nil, &environments)
	return environments, err
}

func (c *Client) UpdateEnvironment(ctx context.Context, id string, req EnvironmentRequest) (Environment, error) {
	var environment Environment
	err := c.do(ctx, http.MethodPatch, environmentPath(id), nil, req, &environment)
	return environment, err
}

func (c *Client) DeleteEnvironment(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, environmentPath(id), url.Values{"deleteProjects": {"true"}}, nil, nil)
}
