package client

import (
	"context"
	"net/http"
	"net/url"
)

type ConfigFile struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	MountPath  string `json:"mountPath"`
	Visibility string `json:"visibility"`
	Content    string `json:"content"`
}

type ConfigFileRequest struct {
	Name       string  `json:"name,omitempty"`
	MountPath  string  `json:"mountPath,omitempty"`
	Visibility string  `json:"visibility,omitempty"`
	Content    *string `json:"content,omitempty"`
}

func configFilesPath(projectID string) string {
	return projectPath(projectID) + "/config-files"
}

func configFilePath(projectID, fileID string) string {
	return configFilesPath(projectID) + "/" + url.PathEscape(fileID)
}

func (c *Client) CreateConfigFile(ctx context.Context, projectID string, req ConfigFileRequest) (ConfigFile, error) {
	var file ConfigFile
	err := c.do(ctx, http.MethodPost, configFilesPath(projectID), nil, req, &file)
	return file, err
}

func (c *Client) GetConfigFile(ctx context.Context, projectID, fileID string) (ConfigFile, error) {
	var file ConfigFile
	err := c.do(ctx, http.MethodGet, configFilePath(projectID, fileID), url.Values{"reveal": {"true"}}, nil, &file)
	return file, err
}

func (c *Client) UpdateConfigFile(ctx context.Context, projectID, fileID string, req ConfigFileRequest) (ConfigFile, error) {
	var file ConfigFile
	err := c.do(ctx, http.MethodPatch, configFilePath(projectID, fileID), nil, req, &file)
	return file, err
}

func (c *Client) DeleteConfigFile(ctx context.Context, projectID, fileID string) error {
	return c.do(ctx, http.MethodDelete, configFilePath(projectID, fileID), nil, nil, nil)
}

func (c *Client) ListConfigFiles(ctx context.Context, projectID string) ([]ConfigFile, error) {
	var files []ConfigFile
	err := c.do(ctx, http.MethodGet, configFilesPath(projectID), nil, nil, &files)
	return files, err
}
