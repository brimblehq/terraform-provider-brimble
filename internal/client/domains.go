package client

import (
	"context"
	"net/http"
	"net/url"
)

func (c *Client) CreateDomain(ctx context.Context, projectID, name string) ([]CreatedDomain, error) {
	var created []CreatedDomain
	req := CreateDomainRequest{Name: name, TeamID: c.teamID}
	err := c.do(ctx, http.MethodPost, "/v1/domains/"+url.PathEscape(projectID), nil, req, &created)
	return created, err
}

func (c *Client) GetDomain(ctx context.Context, name string) (Domain, error) {
	var domain Domain
	err := c.do(ctx, http.MethodGet, "/v1/domains/"+url.PathEscape(name), nil, nil, &domain)
	return domain, err
}

func (c *Client) DeleteDomain(ctx context.Context, domainID, projectID string) error {
	return c.do(ctx, http.MethodDelete, "/v1/domains/"+url.PathEscape(domainID)+"/"+url.PathEscape(projectID), nil, nil, nil)
}
