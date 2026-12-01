package client

import (
	"context"
	"net/http"
)

type Access struct {
	KeyID  string `json:"key_id"`
	TeamID string `json:"team_id"`
}

func (c *Client) Access(ctx context.Context) (Access, error) {
	var access Access
	err := c.do(ctx, http.MethodGet, "/v1/terraform/access", nil, nil, &access)
	return access, err
}
