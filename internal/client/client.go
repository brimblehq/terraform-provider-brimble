package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	requestTimeout   = 30 * time.Second
	maxResponseBytes = 16 << 20
)

type Client struct {
	baseURL   string
	apiKey    string
	teamID    string
	userAgent string
	http      *http.Client
}

func New(baseURL, apiKey, teamID, version string) *Client {
	return &Client{
		baseURL:   strings.TrimRight(baseURL, "/"),
		apiKey:    apiKey,
		teamID:    teamID,
		userAgent: "terraform-provider-brimble/" + version,
		http:      &http.Client{Timeout: requestTimeout},
	}
}

type APIError struct {
	Status  int
	Message string
	Body    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s (HTTP %d)", e.Message, e.Status)
	}
	return fmt.Sprintf("request failed (HTTP %d): %s", e.Status, e.Body)
}

func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

func IsUnauthorized(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.Status == http.StatusUnauthorized || apiErr.Status == http.StatusForbidden)
}

func isTransient(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= http.StatusInternalServerError || apiErr.Status == http.StatusTooManyRequests
	}
	var transportErr *url.Error
	return errors.As(err, &transportErr)
}

type envelope struct {
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	Error   bool            `json:"error"`
}

type validationIssue struct {
	Msg   string `json:"msg"`
	Param string `json:"param"`
	Path  string `json:"path"`
}

type errorBody struct {
	Message string            `json:"message"`
	Errors  []validationIssue `json:"errors"`
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode %s %s: %w", method, path, err)
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return fmt.Errorf("build %s %s: %w", method, path, err)
	}
	req.Header.Set("x-brimble-key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if c.teamID != "" {
		req.Header.Set("x-brimble-team", c.teamID)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("read %s %s: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return apiError(resp.StatusCode, raw)
	}
	if len(raw) == 0 {
		return nil
	}

	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("decode %s %s: %w", method, path, err)
	}
	if env.Error {
		return &APIError{Status: resp.StatusCode, Message: env.Message, Body: string(raw)}
	}
	if out == nil || len(env.Data) == 0 || string(env.Data) == "null" {
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return fmt.Errorf("decode %s %s data: %w", method, path, err)
	}
	return nil
}

func apiError(status int, raw []byte) error {
	var body errorBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return &APIError{Status: status, Body: string(raw)}
	}
	message := body.Message
	if len(body.Errors) > 0 {
		issues := make([]string, 0, len(body.Errors))
		for _, issue := range body.Errors {
			field := issue.Path
			if field == "" {
				field = issue.Param
			}
			issues = append(issues, field+": "+issue.Msg)
		}
		message = strings.Join(issues, "; ")
	}
	return &APIError{Status: status, Message: message, Body: string(raw)}
}

const listPageSize = "100"

func (c *Client) listQuery() url.Values {
	query := url.Values{"limit": {listPageSize}}
	if c.teamID != "" {
		query.Set("teamId", c.teamID)
	}
	return query
}
