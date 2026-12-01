package client

import (
	"context"
	"net/http"
	"net/url"
)

type NetworkCache struct {
	PurgeOnDeploy bool `json:"purgeOnDeploy"`
	BypassCache   bool `json:"bypassCache"`
}

type NetworkResponseRules struct {
	XFrameOptions       string `json:"xFrameOptions"`
	XContentTypeOptions string `json:"xContentTypeOptions"`
	XRobotsTag          string `json:"xRobotsTag"`
	HSTSEnabled         bool   `json:"hstsEnabled"`
	MarkdownForAgents   bool   `json:"markdownForAgents"`
}

type NetworkFirewall struct {
	PathBlocking          bool `json:"pathBlocking"`
	BrowserIntegrityCheck bool `json:"browserIntegrityCheck"`
	UnderAttackMode       bool `json:"underAttackMode"`
	WordpressProtection   bool `json:"wordpressProtection"`
}

type NetworkSettings struct {
	Cache         NetworkCache         `json:"cache"`
	ResponseRules NetworkResponseRules `json:"responseRules"`
	Firewall      NetworkFirewall      `json:"firewall"`
}

type networkingResponse struct {
	Settings NetworkSettings `json:"settings"`
}

func networkingPath(projectID string) string {
	return "/v1/networking/" + url.PathEscape(projectID)
}

func (c *Client) GetNetworking(ctx context.Context, projectID string) (NetworkSettings, error) {
	var response networkingResponse
	err := c.do(ctx, http.MethodGet, networkingPath(projectID), nil, nil, &response)
	return response.Settings, err
}

func (c *Client) UpdateNetworking(ctx context.Context, projectID string, settings NetworkSettings) (NetworkSettings, error) {
	var response networkingResponse
	err := c.do(ctx, http.MethodPatch, networkingPath(projectID), nil, settings, &response)
	return response.Settings, err
}
