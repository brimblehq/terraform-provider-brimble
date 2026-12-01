package client

import (
	"context"
	"net/http"
	"net/url"
)

type RateLimitMatcher struct {
	Methods []string `json:"methods"`
	Paths   []string `json:"paths"`
}

type RateLimitZone struct {
	Name       string           `json:"name"`
	Key        string           `json:"key"`
	Window     string           `json:"window"`
	Events     int64            `json:"events"`
	Matcher    RateLimitMatcher `json:"matcher"`
	IPv4Prefix *int64           `json:"ipv4Prefix,omitempty"`
	IPv6Prefix *int64           `json:"ipv6Prefix,omitempty"`
}

type RateLimits struct {
	Enabled bool            `json:"enabled"`
	Zones   []RateLimitZone `json:"zones"`
}

func rateLimitsPath(projectID string) string {
	return "/v1/ratelimits/" + url.PathEscape(projectID)
}

func (c *Client) GetRateLimits(ctx context.Context, projectID string) (RateLimits, error) {
	var limits RateLimits
	err := c.do(ctx, http.MethodGet, rateLimitsPath(projectID), nil, nil, &limits)
	return limits, err
}

func (c *Client) UpdateRateLimits(ctx context.Context, projectID string, limits RateLimits) (RateLimits, error) {
	var updated RateLimits
	err := c.do(ctx, http.MethodPatch, rateLimitsPath(projectID), nil, limits, &updated)
	return updated, err
}
