package client

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
)

func (c *Client) Decrypt(ctx context.Context, values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	req := decryptRequest{Environments: make([]NamedValue, 0, len(values))}
	for index, value := range values {
		req.Environments = append(req.Environments, NamedValue{Name: "value" + strconv.Itoa(index), Value: value})
	}

	var decrypted []NamedValue
	if err := c.do(ctx, http.MethodPost, "/v1/decrypt", nil, req, &decrypted); err != nil {
		return nil, err
	}
	if len(decrypted) != len(values) {
		return nil, fmt.Errorf("decrypt returned %d values for %d inputs", len(decrypted), len(values))
	}

	plain := make([]string, 0, len(decrypted))
	for _, value := range decrypted {
		plain = append(plain, value.Value)
	}
	return plain, nil
}
