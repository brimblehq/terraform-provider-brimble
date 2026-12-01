package client

import (
	"context"
	"net/http"
	"net/url"
)

type AlertRule struct {
	ID              string   `json:"_id"`
	Name            string   `json:"name"`
	Metric          string   `json:"metric"`
	Condition       string   `json:"condition"`
	Threshold       float64  `json:"threshold"`
	DurationSeconds int64    `json:"duration_seconds"`
	CooldownSeconds int64    `json:"cooldown_seconds"`
	ChannelMode     string   `json:"channel_mode"`
	ChannelIDs      []string `json:"channel_ids"`
	Enabled         bool     `json:"enabled"`
}

type AlertRuleRequest struct {
	Name            string   `json:"name"`
	Metric          string   `json:"metric"`
	Condition       string   `json:"condition"`
	Threshold       float64  `json:"threshold"`
	DurationSeconds int64    `json:"duration_seconds"`
	CooldownSeconds int64    `json:"cooldown_seconds"`
	ChannelMode     string   `json:"channel_mode"`
	ChannelIDs      []string `json:"channel_ids"`
	Enabled         bool     `json:"enabled"`
}

func alertRulesPath(projectID string) string {
	return projectPath(projectID) + "/alert-rules"
}

func alertRulePath(projectID, ruleID string) string {
	return alertRulesPath(projectID) + "/" + url.PathEscape(ruleID)
}

func (c *Client) CreateAlertRule(ctx context.Context, projectID string, req AlertRuleRequest) (AlertRule, error) {
	var rule AlertRule
	err := c.do(ctx, http.MethodPost, alertRulesPath(projectID), nil, req, &rule)
	return rule, err
}

func (c *Client) GetAlertRule(ctx context.Context, projectID, ruleID string) (AlertRule, error) {
	var rule AlertRule
	err := c.do(ctx, http.MethodGet, alertRulePath(projectID, ruleID), nil, nil, &rule)
	return rule, err
}

func (c *Client) UpdateAlertRule(ctx context.Context, projectID, ruleID string, req AlertRuleRequest) (AlertRule, error) {
	var rule AlertRule
	err := c.do(ctx, http.MethodPatch, alertRulePath(projectID, ruleID), nil, req, &rule)
	return rule, err
}

func (c *Client) DeleteAlertRule(ctx context.Context, projectID, ruleID string) error {
	return c.do(ctx, http.MethodDelete, alertRulePath(projectID, ruleID), nil, nil, nil)
}

func (c *Client) SetAlerting(ctx context.Context, projectID string, enabled bool) error {
	return c.do(ctx, http.MethodPatch, projectPath(projectID)+"/alerting", nil, switchRequest{Enabled: enabled}, nil)
}

func (c *Client) ListAlertRules(ctx context.Context, projectID string) ([]AlertRule, error) {
	var rules []AlertRule
	err := c.do(ctx, http.MethodGet, alertRulesPath(projectID), nil, nil, &rules)
	return rules, err
}
