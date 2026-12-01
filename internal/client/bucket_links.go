package client

import (
	"context"
	"net/http"
)

type BucketLink struct {
	ProjectID    string `json:"projectId,omitempty"`
	CredentialID string `json:"credentialId,omitempty"`
}

type SkippedBucketEnv struct {
	ProjectID string `json:"projectId"`
	Key       string `json:"key"`
	Reason    string `json:"reason"`
}

type BucketLinkResult struct {
	Linked  []string           `json:"linked"`
	Skipped []SkippedBucketEnv `json:"skipped"`
}

type LinkedProject struct {
	ProjectID    string `json:"projectId"`
	Name         string `json:"name"`
	CredentialID string `json:"credentialId"`
}

type linkBucketRequest struct {
	Links []BucketLink `json:"links"`
}

type unlinkBucketRequest struct {
	ProjectIDs []string `json:"projectIds"`
}

type unlinkedProjects struct {
	Unlinked []string `json:"unlinked"`
}

func (c *Client) LinkBucket(ctx context.Context, bucketID string, link BucketLink) (BucketLinkResult, error) {
	var result BucketLinkResult
	err := c.do(ctx, http.MethodPost, bucketPath(bucketID)+"/link-projects", nil, linkBucketRequest{Links: []BucketLink{link}}, &result)
	return result, err
}

func (c *Client) UnlinkBucket(ctx context.Context, bucketID, projectID string) error {
	var result unlinkedProjects
	return c.do(ctx, http.MethodPost, bucketPath(bucketID)+"/unlink-projects", nil, unlinkBucketRequest{ProjectIDs: []string{projectID}}, &result)
}

func (c *Client) LinkedProjects(ctx context.Context, bucketID string) ([]LinkedProject, error) {
	var projects []LinkedProject
	err := c.do(ctx, http.MethodGet, bucketPath(bucketID)+"/linked-projects", nil, nil, &projects)
	return projects, err
}
