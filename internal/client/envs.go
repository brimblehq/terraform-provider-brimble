package client

import (
	"context"
	"net/http"
	"net/url"
)

func envPath(projectID, environment string) string {
	return "/v1/envs/" + url.PathEscape(projectID) + "/" + url.PathEscape(environment)
}

func (c *Client) ListEnvs(ctx context.Context, projectID, environment string) ([]Env, error) {
	var list EnvList
	err := c.do(ctx, http.MethodGet, envPath(projectID, environment), nil, nil, &list)
	return list.Envs, err
}

func (c *Client) CreateEnv(ctx context.Context, projectID, environment string, env NamedValue) error {
	return c.do(ctx, http.MethodPost, envPath(projectID, environment), nil, createEnvsRequest{Environments: []NamedValue{env}}, nil)
}

func (c *Client) UpdateEnv(ctx context.Context, projectID, envID string, env NamedValue) error {
	return c.do(ctx, http.MethodPatch, "/v1/envs/"+url.PathEscape(projectID)+"/"+url.PathEscape(envID), nil, updateEnvRequest{Environment: env}, nil)
}

func (c *Client) DeleteEnv(ctx context.Context, projectID, envID string) error {
	return c.do(ctx, http.MethodDelete, "/v1/envs/"+url.PathEscape(projectID)+"/"+url.PathEscape(envID), nil, nil, nil)
}
