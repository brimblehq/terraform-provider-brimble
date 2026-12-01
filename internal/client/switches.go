package client

import (
	"context"
	"net/http"
	"net/url"
)

type maintenanceRequest struct {
	Maintenance bool `json:"maintenance"`
}

type switchRequest struct {
	Enabled bool `json:"enabled"`
}

type passwordRequest struct {
	PasswordEnabled bool   `json:"passwordEnabled"`
	Password        string `json:"password,omitempty"`
}

type branchFilterRequest struct {
	Enabled bool   `json:"enabled"`
	Pattern string `json:"pattern,omitempty"`
}

type switchResult struct {
	ID string `json:"id"`
}

func switchPath(name, projectID string) string {
	return "/v1/projects/" + name + "/" + url.PathEscape(projectID)
}

func (c *Client) SetMaintenance(ctx context.Context, projectID string, on bool) error {
	var result switchResult
	return c.do(ctx, http.MethodPut, switchPath("maintenance", projectID), nil, maintenanceRequest{Maintenance: on}, &result)
}

func (c *Client) SetPreviewDeployments(ctx context.Context, projectID string, on bool) error {
	var result switchResult
	return c.do(ctx, http.MethodPut, switchPath("preview-deployments", projectID), nil, switchRequest{Enabled: on}, &result)
}

func (c *Client) SetCrossEnvironmentAccess(ctx context.Context, projectID string, on bool) error {
	var result switchResult
	return c.do(ctx, http.MethodPut, switchPath("cross-environment-access", projectID), nil, switchRequest{Enabled: on}, &result)
}

func (c *Client) SetPreviewBranchFilter(ctx context.Context, projectID, pattern string) error {
	var result switchResult
	return c.do(ctx, http.MethodPut, switchPath("preview-branch-filter", projectID), nil, branchFilterRequest{Enabled: pattern != "", Pattern: pattern}, &result)
}

func (c *Client) SetPasswordProtection(ctx context.Context, projectID, password string) error {
	var result switchResult
	return c.do(ctx, http.MethodPut, switchPath("password-protect", projectID), nil, passwordRequest{PasswordEnabled: password != "", Password: password}, &result)
}
