package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type recordedRequest struct {
	Method string
	Path   string
	Query  string
	Key    string
	Team   string
	Body   string
}

func testServer(t *testing.T, routes map[string]string) (*Client, *[]recordedRequest) {
	t.Helper()
	recorded := []recordedRequest{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		recorded = append(recorded, recordedRequest{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.RawQuery,
			Key:    r.Header.Get("x-brimble-key"),
			Team:   r.Header.Get("x-brimble-team"),
			Body:   string(body),
		})
		response, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Project not found"}`))
			return
		}
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	return New(server.URL, "key-1", "team-1", "test"), &recorded
}

func TestCreateProjectSendsKeyTeamAndBody(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"POST /v1/projects": `{"message":"ok","data":{"_id":"p1","name":"api","logId":"l1"}}`,
	})

	created, err := c.CreateProject(context.Background(), CreateProjectRequest{Name: "api", Git: "DOCKER", Repo: Repository{Name: "nginx:1.27", Branch: "1.27", Git: "DOCKER"}, Deploy: true})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID != "p1" || created.LogID != "l1" {
		t.Fatalf("created = %+v", created)
	}
	request := (*recorded)[0]
	if request.Key != "key-1" || request.Team != "team-1" {
		t.Fatalf("headers = %+v", request)
	}
	var body CreateProjectRequest
	if err := json.Unmarshal([]byte(request.Body), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.TeamID != "team-1" || body.Repo.Name != "nginx:1.27" {
		t.Fatalf("body = %+v", body)
	}
}

func TestErrorsCarryStatusAndValidationMessages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Validation failed","errors":[{"msg":"Port must be between 1 and 65535","path":"port"}]}`))
	}))
	defer server.Close()

	_, err := New(server.URL, "key-1", "", "test").UpdateSettings(context.Background(), "p1", UpdateSettingsRequest{})

	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusUnprocessableEntity || apiErr.Message != "port: Port must be between 1 and 65535" {
		t.Fatalf("err = %v", err)
	}
}

func TestNotFoundAndUnreadableErrors(t *testing.T) {
	c, _ := testServer(t, map[string]string{})
	_, err := c.GetProject(context.Background(), "missing")
	if !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	}))
	defer server.Close()
	_, err = New(server.URL, "key-1", "", "test").GetProject(context.Background(), "p1")
	if err == nil || err.Error() != "request failed (HTTP 502): bad gateway" {
		t.Fatalf("err = %v", err)
	}
}

func TestErrorFlagInSuccessfulResponse(t *testing.T) {
	c, _ := testServer(t, map[string]string{"GET /v1/projects/p1": `{"message":"Something broke","error":true}`})
	_, err := c.GetProject(context.Background(), "p1")
	if err == nil || err.Error() != "Something broke (HTTP 200)" {
		t.Fatalf("err = %v", err)
	}
}

func TestDecryptKeepsOrder(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"POST /v1/decrypt": `{"message":"ok","data":[{"name":"value0","value":"postgres://a"},{"name":"value1","value":"secret"}]}`,
	})

	plain, err := c.Decrypt(context.Background(), []string{"U2FsdGVkX1a", "U2FsdGVkX1b"})
	if err != nil || len(plain) != 2 || plain[0] != "postgres://a" || plain[1] != "secret" {
		t.Fatalf("plain = %v err = %v", plain, err)
	}
	if (*recorded)[0].Body != `{"environments":[{"name":"value0","value":"U2FsdGVkX1a"},{"name":"value1","value":"U2FsdGVkX1b"}]}` {
		t.Fatalf("body = %s", (*recorded)[0].Body)
	}

	empty, err := c.Decrypt(context.Background(), nil)
	if err != nil || empty != nil {
		t.Fatalf("empty = %v err = %v", empty, err)
	}
}

func TestDecryptRejectsAShortAnswer(t *testing.T) {
	c, _ := testServer(t, map[string]string{"POST /v1/decrypt": `{"message":"ok","data":[]}`})
	if _, err := c.Decrypt(context.Background(), []string{"U2FsdGVkX1a"}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestWaitForDeploy(t *testing.T) {
	pollInterval = time.Millisecond
	c, _ := testServer(t, map[string]string{
		"GET /v1/logs/p1": `{"message":"ok","data":{"logs":[{"id":"old","status":"FAILED"},{"id":"l1","status":"ACTIVE"}]}}`,
		"GET /v1/logs/p2": `{"message":"ok","data":{"logs":[{"id":"l2","status":"FAILED","message":"build failed"}]}}`,
	})

	if err := c.WaitForDeploy(context.Background(), "p1", "l1"); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if err := c.WaitForDeploy(context.Background(), "p2", "l2"); err == nil || err.Error() != "deployment l2 ended FAILED: build failed" {
		t.Fatalf("err = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := c.WaitForDeploy(ctx, "p1", "missing"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if err := c.WaitForDeploy(context.Background(), "p3", "l3"); !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitForDatabase(t *testing.T) {
	pollInterval = time.Millisecond
	c, _ := testServer(t, map[string]string{
		"GET /v1/projects/ready":  `{"message":"ok","data":{"id":"ready","status":"ACTIVE","provisionProgress":{"phase":"ready"}}}`,
		"GET /v1/projects/failed": `{"message":"ok","data":{"id":"failed","provisionProgress":{"phase":"failed","message":"no capacity"}}}`,
		"GET /v1/projects/legacy": `{"message":"ok","data":{"id":"legacy","status":"ACTIVE"}}`,
	})

	if err := c.WaitForDatabase(context.Background(), "ready"); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if err := c.WaitForDatabase(context.Background(), "legacy"); err != nil {
		t.Fatalf("legacy: %v", err)
	}
	if err := c.WaitForDatabase(context.Background(), "failed"); err == nil || err.Error() != "database failed failed to provision: no capacity" {
		t.Fatalf("err = %v", err)
	}
	if err := c.WaitForDatabase(context.Background(), "gone"); !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestEndpointsUseTheRightMethodsAndPaths(t *testing.T) {
	ok := `{"message":"ok","data":{}}`
	c, recorded := testServer(t, map[string]string{
		"GET /v1/projects/p1/settings":                 `{"message":"ok","data":{"id":"p1","port":8080}}`,
		"PATCH /v1/projects/p1/settings":               `{"message":"ok","data":{"deployed":true,"logId":"l1"}}`,
		"PUT /v1/projects/p1/terraform":                ok,
		"DELETE /v1/projects/p1":                       ok,
		"GET /v1/projects/available-databases":         `{"message":"ok","data":[{"_id":"img","name":"postgresql","version":"17","envs":[{"value":"POSTGRES_PASSWORD","type":"password"}]}]}`,
		"POST /v1/projects/database":                   `{"message":"ok","data":{"id":"db1"}}`,
		"PUT /v1/projects/database/db1":                ok,
		"POST /v1/projects/database/tls":               ok,
		"POST /v1/projects/database/pgbouncer":         ok,
		"POST /v1/storage/buckets":                     `{"message":"ok","data":{"_id":"b1","bucket_name":"uploads-x"}}`,
		"GET /v1/storage/buckets/b1":                   `{"message":"ok","data":{"_id":"b1"}}`,
		"PATCH /v1/storage/buckets/b1":                 `{"message":"ok","data":{"_id":"b1","is_public":true}}`,
		"DELETE /v1/storage/buckets/b1":                ok,
		"PUT /v1/storage/buckets/b1/terraform":         ok,
		"POST /v1/storage/buckets/b1/credentials":      `{"message":"ok","data":{"id":"c1","secretAccessKey":"U2FsdGVkX1c"}}`,
		"GET /v1/storage/buckets/b1/credentials":       `{"message":"ok","data":[{"_id":"c1","access_key_id":"AK"}]}`,
		"DELETE /v1/storage/buckets/b1/credentials/c1": ok,
		"GET /v1/storage/regions":                      `{"message":"ok","data":{"regions":[{"id":"abj","name":"Abuja"}]}}`,
		"GET /v1/envs/p1/PRODUCTION":                   `{"message":"ok","data":{"envs":[{"id":"e1","name":"KEY","value":"U2FsdGVkX1e"}]}}`,
		"POST /v1/envs/p1/PRODUCTION":                  `{"message":"ok","data":[]}`,
		"PATCH /v1/envs/p1/e1":                         ok,
		"DELETE /v1/envs/p1/e1":                        ok,
		"POST /v1/domains/p1":                          `{"message":"ok","data":[{"_id":"d1","name":"example.com"},{"_id":"d2","name":"www.example.com"}]}`,
		"GET /v1/domains/example.com":                  `{"message":"ok","data":{"id":"d1","project":{"id":"p1"},"settings":{"records":[{"type":"A","name":"example.com","value":"1.2.3.4"}]}}}`,
		"DELETE /v1/domains/d1/p1":                     ok,
		"POST /v1/environments":                        `{"message":"ok","data":{"_id":"env1","slug":"staging"}}`,
		"GET /v1/environments":                         `{"message":"ok","data":[{"_id":"env1","name":"staging"}]}`,
		"GET /v1/environments/env1":                    `{"message":"ok","data":{"_id":"env1"}}`,
		"PATCH /v1/environments/env1":                  `{"message":"ok","data":{"_id":"env1","name":"stage"}}`,
		"DELETE /v1/environments/env1":                 ok,
		"GET /v1/regions":                              `{"message":"ok","data":{"providers":[{"regions":[{"_id":"r1"}]},{"regions":[{"_id":"r2"}]}]}}`,
	})
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	settings, err := c.GetSettings(ctx, "p1")
	check(err)
	if settings.Port == nil || *settings.Port != 8080 {
		t.Fatalf("settings = %+v", settings)
	}
	update, err := c.UpdateSettings(ctx, "p1", UpdateSettingsRequest{Deploy: true})
	check(err)
	if !update.Deployed || update.LogID != "l1" {
		t.Fatalf("update = %+v", update)
	}
	check(c.ClaimProject(ctx, "p1"))
	check(c.DeleteProject(ctx, "p1"))
	images, err := c.AvailableDatabases(ctx)
	check(err)
	if len(images) != 1 || images[0].Envs[0].Type != "password" {
		t.Fatalf("images = %+v", images)
	}
	database, err := c.CreateDatabase(ctx, CreateDatabaseRequest{Name: "db"})
	check(err)
	if database.ID != "db1" {
		t.Fatalf("database = %+v", database)
	}
	check(c.UpdateDatabase(ctx, "db1", UpdateDatabaseRequest{Name: "db"}))
	check(c.EnableDatabaseTLS(ctx, "db1"))
	check(c.EnableDatabasePgBouncer(ctx, "db1"))
	bucket, err := c.CreateBucket(ctx, CreateBucketRequest{Name: "uploads"})
	check(err)
	if bucket.BucketName != "uploads-x" {
		t.Fatalf("bucket = %+v", bucket)
	}
	_, err = c.GetBucket(ctx, "b1")
	check(err)
	updated, err := c.UpdateBucket(ctx, "b1", UpdateBucketRequest{IsPublic: true})
	check(err)
	if !updated.IsPublic {
		t.Fatalf("updated = %+v", updated)
	}
	check(c.DeleteBucket(ctx, "b1", true))
	check(c.ClaimBucket(ctx, "b1"))
	credential, err := c.CreateCredential(ctx, "b1", "Editor")
	check(err)
	if credential.SecretAccessKey != "U2FsdGVkX1c" {
		t.Fatalf("credential = %+v", credential)
	}
	credentials, err := c.ListCredentials(ctx, "b1")
	check(err)
	if credentials[0].AccessKeyID != "AK" {
		t.Fatalf("credentials = %+v", credentials)
	}
	check(c.DeleteCredential(ctx, "b1", "c1"))
	regions, err := c.StorageRegions(ctx)
	check(err)
	if regions[0].ID != "abj" {
		t.Fatalf("regions = %+v", regions)
	}
	envs, err := c.ListEnvs(ctx, "p1", "PRODUCTION")
	check(err)
	if envs[0].ID != "e1" {
		t.Fatalf("envs = %+v", envs)
	}
	check(c.CreateEnv(ctx, "p1", "PRODUCTION", NamedValue{Name: "KEY", Value: "v"}))
	check(c.UpdateEnv(ctx, "p1", "e1", NamedValue{Name: "KEY", Value: "w"}))
	check(c.DeleteEnv(ctx, "p1", "e1"))
	domains, err := c.CreateDomain(ctx, "p1", "example.com")
	check(err)
	if len(domains) != 2 {
		t.Fatalf("domains = %+v", domains)
	}
	domain, err := c.GetDomain(ctx, "example.com")
	check(err)
	if domain.Project.ID != "p1" || domain.Settings.Records[0].Value != "1.2.3.4" {
		t.Fatalf("domain = %+v", domain)
	}
	check(c.DeleteDomain(ctx, "d1", "p1"))
	environment, err := c.CreateEnvironment(ctx, EnvironmentRequest{Name: "staging"})
	check(err)
	if environment.Slug != "staging" {
		t.Fatalf("environment = %+v", environment)
	}
	environments, err := c.ListEnvironments(ctx)
	check(err)
	if len(environments) != 1 {
		t.Fatalf("environments = %+v", environments)
	}
	_, err = c.GetEnvironment(ctx, "env1")
	check(err)
	renamed, err := c.UpdateEnvironment(ctx, "env1", EnvironmentRequest{Name: "stage"})
	check(err)
	if renamed.Name != "stage" {
		t.Fatalf("renamed = %+v", renamed)
	}
	check(c.DeleteEnvironment(ctx, "env1"))
	allRegions, err := c.Regions(ctx)
	check(err)
	if len(allRegions) != 2 {
		t.Fatalf("regions = %+v", allRegions)
	}
	if _, err := c.Regions(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, request := range *recorded {
		if request.Method == http.MethodDelete && request.Path == "/v1/storage/buckets/b1" && request.Query != "force=true" {
			t.Fatalf("bucket delete query = %q", request.Query)
		}
		if request.Method == http.MethodDelete && request.Path == "/v1/environments/env1" && request.Query != "deleteProjects=true" {
			t.Fatalf("environment delete query = %q", request.Query)
		}
	}
}

func TestRegionsReportsErrors(t *testing.T) {
	c, _ := testServer(t, map[string]string{})
	if _, err := c.Regions(context.Background()); !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
	if c.TeamID() != "team-1" {
		t.Fatalf("team = %s", c.TeamID())
	}
}

func TestAccessReportsTheKey(t *testing.T) {
	c, _ := testServer(t, map[string]string{"GET /v1/terraform/access": `{"message":"ok","data":{"key_id":"key-1","team_id":"team-1"}}`})
	access, err := c.Access(context.Background())
	if err != nil || access.KeyID != "key-1" || access.TeamID != "team-1" {
		t.Fatalf("access = %+v err = %v", access, err)
	}
}
