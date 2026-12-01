package client

import (
	"context"
	"net/http"
	"net/url"
)

func projectPath(id string) string {
	return "/v1/projects/" + url.PathEscape(id)
}

func (c *Client) CreateProject(ctx context.Context, req CreateProjectRequest) (CreatedProject, error) {
	req.TeamID = c.teamID
	var created CreatedProject
	err := c.do(ctx, http.MethodPost, "/v1/projects", nil, req, &created)
	return created, err
}

func (c *Client) GetProject(ctx context.Context, id string) (Project, error) {
	var project Project
	err := c.do(ctx, http.MethodGet, projectPath(id), nil, nil, &project)
	return project, err
}

func (c *Client) DeleteProject(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, projectPath(id), nil, nil, nil)
}

func (c *Client) GetSettings(ctx context.Context, id string) (ProjectSettings, error) {
	var settings ProjectSettings
	err := c.do(ctx, http.MethodGet, projectPath(id)+"/settings", nil, nil, &settings)
	return settings, err
}

func (c *Client) UpdateSettings(ctx context.Context, id string, req UpdateSettingsRequest) (SettingsUpdate, error) {
	var update SettingsUpdate
	err := c.do(ctx, http.MethodPatch, projectPath(id)+"/settings", nil, req, &update)
	return update, err
}

func (c *Client) ClaimProject(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPut, projectPath(id)+"/iac", nil, nil, nil)
}

func (c *Client) ListDeployLogs(ctx context.Context, projectID string) ([]DeployLog, error) {
	var list DeployLogList
	err := c.do(ctx, http.MethodGet, "/v1/logs/"+url.PathEscape(projectID), nil, nil, &list)
	return list.Logs, err
}

func (c *Client) FindProject(ctx context.Context, name, environmentID string) (Project, error) {
	var project Project
	err := c.do(ctx, http.MethodGet, projectPath(name), url.Values{"environmentId": {environmentID}}, nil, &project)
	return project, err
}
