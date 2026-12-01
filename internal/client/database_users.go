package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

type DatabaseUser struct {
	ID         string   `json:"id"`
	Username   string   `json:"username"`
	Permission string   `json:"permission"`
	Databases  []string `json:"databases"`
	Status     string   `json:"status"`
	Password   string   `json:"password"`
}

type CreateDatabaseUserRequest struct {
	Username   string   `json:"username"`
	Permission string   `json:"permission"`
	Databases  []string `json:"databases"`
	Password   string   `json:"password,omitempty"`
}

type UpdateDatabaseUserRequest struct {
	Permission string   `json:"permission"`
	Databases  []string `json:"databases"`
}

func databaseUsersPath(databaseID string) string {
	return "/v1/projects/database/" + url.PathEscape(databaseID) + "/users"
}

func databaseUserPath(databaseID, userID string) string {
	return databaseUsersPath(databaseID) + "/" + url.PathEscape(userID)
}

func (c *Client) CreateDatabaseUser(ctx context.Context, databaseID string, req CreateDatabaseUserRequest) (DatabaseUser, error) {
	var user DatabaseUser
	err := c.do(ctx, http.MethodPost, databaseUsersPath(databaseID), nil, req, &user)
	return user, err
}

func (c *Client) GetDatabaseUser(ctx context.Context, databaseID, userID string) (DatabaseUser, error) {
	var user DatabaseUser
	err := c.do(ctx, http.MethodGet, databaseUserPath(databaseID, userID), nil, nil, &user)
	return user, err
}

func (c *Client) UpdateDatabaseUser(ctx context.Context, databaseID, userID string, req UpdateDatabaseUserRequest) (DatabaseUser, error) {
	var user DatabaseUser
	err := c.do(ctx, http.MethodPatch, databaseUserPath(databaseID, userID), nil, req, &user)
	return user, err
}

func (c *Client) DeleteDatabaseUser(ctx context.Context, databaseID, userID string) error {
	return c.do(ctx, http.MethodDelete, databaseUserPath(databaseID, userID), nil, nil, nil)
}

type databaseUserPage struct {
	Data       []DatabaseUser `json:"data"`
	TotalPages int            `json:"totalPages"`
}

func (c *Client) ListDatabaseUsers(ctx context.Context, databaseID string) ([]DatabaseUser, error) {
	var users []DatabaseUser
	for page := 1; ; page++ {
		var result databaseUserPage
		query := url.Values{"page": {strconv.Itoa(page)}, "limit": {listPageSize}}
		if err := c.do(ctx, http.MethodGet, databaseUsersPath(databaseID), query, nil, &result); err != nil {
			return nil, err
		}
		users = append(users, result.Data...)
		if page >= result.TotalPages {
			return users, nil
		}
	}
}
