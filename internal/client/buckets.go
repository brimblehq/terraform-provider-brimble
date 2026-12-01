package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

func bucketPath(id string) string {
	return "/v1/storage/buckets/" + url.PathEscape(id)
}

func (c *Client) CreateBucket(ctx context.Context, req CreateBucketRequest) (Bucket, error) {
	req.TeamID = c.teamID
	var bucket Bucket
	err := c.do(ctx, http.MethodPost, "/v1/storage/buckets", nil, req, &bucket)
	return bucket, err
}

func (c *Client) GetBucket(ctx context.Context, id string) (Bucket, error) {
	var bucket Bucket
	err := c.do(ctx, http.MethodGet, bucketPath(id), nil, nil, &bucket)
	return bucket, err
}

func (c *Client) UpdateBucket(ctx context.Context, id string, req UpdateBucketRequest) (Bucket, error) {
	var bucket Bucket
	err := c.do(ctx, http.MethodPatch, bucketPath(id), nil, req, &bucket)
	return bucket, err
}

func (c *Client) DeleteBucket(ctx context.Context, id string, force bool) error {
	query := url.Values{"force": {strconv.FormatBool(force)}}
	return c.do(ctx, http.MethodDelete, bucketPath(id), query, nil, nil)
}

func (c *Client) ClaimBucket(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPut, bucketPath(id)+"/iac", nil, nil, nil)
}

type createCredentialRequest struct {
	Role string `json:"role"`
}

func (c *Client) CreateCredential(ctx context.Context, bucketID, role string) (CreatedCredential, error) {
	var credential CreatedCredential
	err := c.do(ctx, http.MethodPost, bucketPath(bucketID)+"/credentials", nil, createCredentialRequest{Role: role}, &credential)
	return credential, err
}

func (c *Client) ListCredentials(ctx context.Context, bucketID string) ([]Credential, error) {
	var credentials []Credential
	err := c.do(ctx, http.MethodGet, bucketPath(bucketID)+"/credentials", nil, nil, &credentials)
	return credentials, err
}

func (c *Client) DeleteCredential(ctx context.Context, bucketID, credentialID string) error {
	return c.do(ctx, http.MethodDelete, bucketPath(bucketID)+"/credentials/"+url.PathEscape(credentialID), nil, nil, nil)
}

func (c *Client) StorageRegions(ctx context.Context) ([]StorageRegion, error) {
	var list StorageRegionList
	err := c.do(ctx, http.MethodGet, "/v1/storage/regions", nil, nil, &list)
	return list.Regions, err
}

type bucketList struct {
	Data []Bucket `json:"data"`
}

func (c *Client) ListBuckets(ctx context.Context, environmentID string) ([]Bucket, error) {
	query := c.listQuery()
	if environmentID != "" {
		query.Set("environmentId", environmentID)
	}
	var list bucketList
	err := c.do(ctx, http.MethodGet, "/v1/storage/buckets", query, nil, &list)
	return list.Data, err
}
