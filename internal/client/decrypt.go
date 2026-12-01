package client

import (
	"context"
	"fmt"
	"net/http"
)

func (c *Client) Decrypt(ctx context.Context, value string) (string, error) {
	var decrypted []NamedValue
	req := decryptRequest{Environments: []NamedValue{{Name: "value", Value: value}}}
	if err := c.do(ctx, http.MethodPost, "/v1/decrypt", nil, req, &decrypted); err != nil {
		return "", err
	}
	if len(decrypted) != 1 {
		return "", fmt.Errorf("decrypt returned %d values for 1 input", len(decrypted))
	}
	return decrypted[0].Value, nil
}
