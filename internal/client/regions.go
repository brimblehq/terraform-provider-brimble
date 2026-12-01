package client

import (
	"context"
	"net/http"
)

func (c *Client) Regions(ctx context.Context) ([]Region, error) {
	var catalog RegionCatalog
	if err := c.do(ctx, http.MethodGet, "/v1/regions", nil, nil, &catalog); err != nil {
		return nil, err
	}
	var regions []Region
	for _, provider := range catalog.Providers {
		regions = append(regions, provider.Regions...)
	}
	return regions, nil
}
