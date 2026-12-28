package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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

func sent(t *testing.T, recorded *[]recordedRequest, route string) recordedRequest {
	t.Helper()
	for _, request := range *recorded {
		if request.Method+" "+request.Path == route {
			return request
		}
	}
	t.Fatalf("no request to %s", route)
	return recordedRequest{}
}

func fastPolling(t *testing.T, interval time.Duration) {
	t.Helper()
	previous := pollInterval
	pollInterval = interval
	t.Cleanup(func() { pollInterval = previous })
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
	request := sent(t, recorded, "POST /v1/projects")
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

func TestDecrypt(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"POST /v1/decrypt": `{"message":"ok","data":[{"name":"value","value":"postgres://a"}]}`,
	})

	plain, err := c.Decrypt(context.Background(), "U2FsdGVkX1a")
	if err != nil || plain != "postgres://a" {
		t.Fatalf("plain = %v err = %v", plain, err)
	}
	if body := sent(t, recorded, "POST /v1/decrypt").Body; body != `{"environments":[{"name":"value","value":"U2FsdGVkX1a"}]}` {
		t.Fatalf("body = %s", body)
	}
}

func TestDecryptRejectsAShortAnswer(t *testing.T) {
	c, _ := testServer(t, map[string]string{"POST /v1/decrypt": `{"message":"ok","data":[]}`})
	if _, err := c.Decrypt(context.Background(), "U2FsdGVkX1a"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestWaitForDeploy(t *testing.T) {
	fastPolling(t, time.Millisecond)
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
	fastPolling(t, time.Millisecond)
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
		"PUT /v1/projects/p1/iac":                      ok,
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
		"PUT /v1/storage/buckets/b1/iac":               ok,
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
	for _, request := range *recorded {
		if request.Method == http.MethodDelete && request.Path == "/v1/storage/buckets/b1" && request.Query != "force=true" {
			t.Fatalf("bucket delete query = %q", request.Query)
		}
		if request.Method == http.MethodDelete && request.Path == "/v1/environments/env1" && request.Query != "deleteProjects=true" {
			t.Fatalf("environment delete query = %q", request.Query)
		}
	}
}

func TestVolumeEndpoints(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"POST /v1/volumes":                   `{"message":"ok","data":{"id":"v1","name":"data","size":20,"region":{"id":"r1"}}}`,
		"GET /v1/volumes/v1":                 `{"message":"ok","data":{"id":"v1","attached_project_id":"p1"}}`,
		"DELETE /v1/volumes/v1":              "",
		"POST /v1/projects/p1/volume/detach": `{"message":"ok","data":{"id":"p1","redeployQueued":true}}`,
	})
	ctx := context.Background()

	created, err := c.CreateVolume(ctx, CreateVolumeRequest{Name: "data", SizeGB: 20, Region: "r1", Type: "web"})
	if err != nil || created.Region.ID != "r1" || created.Size != 20 {
		t.Fatalf("created = %+v, %v", created, err)
	}
	read, err := c.GetVolume(ctx, "v1")
	if err != nil || read.AttachedProjectID != "p1" {
		t.Fatalf("read = %+v, %v", read, err)
	}
	if err := c.DeleteVolume(ctx, "v1"); err != nil {
		t.Fatal(err)
	}
	if err := c.DetachVolume(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if body := sent(t, recorded, "POST /v1/volumes").Body; !strings.Contains(body, `"teamId":"team-1"`) {
		t.Fatalf("create body = %s", body)
	}
}

func TestVolumeSnapshotScheduleEndpoints(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"GET /v1/volumes/v1/snapshot-schedule":   `{"message":"ok","data":{"enabled":true,"hour_utc":3,"retention_days":14}}`,
		"PATCH /v1/volumes/v1/snapshot-schedule": `{"message":"ok","data":{"enabled":true,"hour_utc":5,"retention_days":7}}`,
	})
	ctx := context.Background()

	schedule, err := c.GetVolumeSnapshotSchedule(ctx, "v1")
	if err != nil || !schedule.Enabled || schedule.HourUTC != 3 || schedule.RetentionDays != 14 {
		t.Fatalf("schedule = %+v, %v", schedule, err)
	}
	if err := c.SetVolumeSnapshotSchedule(ctx, "v1", VolumeSnapshotSchedule{Enabled: true, HourUTC: 5, RetentionDays: 7}); err != nil {
		t.Fatal(err)
	}
	if body := sent(t, recorded, "PATCH /v1/volumes/v1/snapshot-schedule").Body; body != `{"enabled":true,"hour_utc":5,"retention_days":7}` {
		t.Fatalf("schedule body = %s", body)
	}
}

func TestAutoscalingAndAlertEndpoints(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"POST /v1/autoscaling":                  `{"message":"ok","data":{"_id":"g1","name":"web","active":true,"max_cpu":70}}`,
		"GET /v1/autoscaling/g1":                `{"message":"ok","data":{"_id":"g1","replicas":2}}`,
		"PUT /v1/autoscaling/g1":                `{"message":"ok","data":{}}`,
		"DELETE /v1/autoscaling/g1":             `{"message":"ok","data":null}`,
		"POST /v1/projects/p1/alert-rules":      `{"message":"ok","data":{"_id":"r1","threshold":85.5,"channel_ids":[]}}`,
		"GET /v1/projects/p1/alert-rules/r1":    `{"message":"ok","data":{"_id":"r1","enabled":false}}`,
		"PATCH /v1/projects/p1/alert-rules/r1":  `{"message":"ok","data":{"_id":"r1","cooldown_seconds":600}}`,
		"DELETE /v1/projects/p1/alert-rules/r1": `{"message":"ok","data":{"_id":"r1"}}`,
		"PATCH /v1/projects/p1/alerting":        `{"message":"ok","data":{"alerting_enabled":false}}`,
	})
	ctx := context.Background()

	group, err := c.CreateAutoscalingGroup(ctx, AutoscalingGroupRequest{Name: "web", Active: true})
	if err != nil || group.ID != "g1" || group.MaxCPU != 70 {
		t.Fatalf("group = %+v, %v", group, err)
	}
	read, err := c.GetAutoscalingGroup(ctx, "g1")
	if err != nil || read.Replicas != 2 {
		t.Fatalf("read = %+v, %v", read, err)
	}
	if err := c.UpdateAutoscalingGroup(ctx, "g1", AutoscalingGroupRequest{Name: "web"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteAutoscalingGroup(ctx, "g1"); err != nil {
		t.Fatal(err)
	}
	rule, err := c.CreateAlertRule(ctx, "p1", AlertRuleRequest{Name: "cpu", ChannelIDs: []string{}})
	if err != nil || rule.Threshold != 85.5 {
		t.Fatalf("rule = %+v, %v", rule, err)
	}
	got, err := c.GetAlertRule(ctx, "p1", "r1")
	if err != nil || got.Enabled {
		t.Fatalf("got = %+v, %v", got, err)
	}
	updated, err := c.UpdateAlertRule(ctx, "p1", "r1", AlertRuleRequest{Name: "cpu"})
	if err != nil || updated.CooldownSeconds != 600 {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	if err := c.DeleteAlertRule(ctx, "p1", "r1"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetAlerting(ctx, "p1", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent(t, recorded, "POST /v1/autoscaling").Body, `"team_id":"team-1"`) ||
		!strings.Contains(sent(t, recorded, "POST /v1/projects/p1/alert-rules").Body, `"channel_ids":[]`) ||
		sent(t, recorded, "PATCH /v1/projects/p1/alerting").Body != `{"enabled":false}` {
		t.Fatalf("bodies = %+v", *recorded)
	}
}

func TestDrainEndpoints(t *testing.T) {
	drain := `{"message":"ok","data":{"id":"d1","type":"s3","url":null,"headerKeys":[],"s3":{"bucket":"logs","region":"auto","endpoint":null,"keyPrefix":"","storageBucketId":"b1"},"sources":["app"],"status":"ok","statusReason":null}}`
	c, recorded := testServer(t, map[string]string{
		"POST /v1/drains":                              drain,
		"GET /v1/drains/d1":                            drain,
		"PATCH /v1/drains/d1":                          drain,
		"DELETE /v1/drains/d1":                         drain,
		"GET /v1/projects/p1/drains":                   `{"message":"ok","data":[{"id":"d1","subscription":{"id":null,"enabled":false,"disabledAt":null}}]}`,
		"PATCH /v1/projects/p1/drains/d1/subscription": `{"message":"ok","data":{"id":"d1","subscription":{"enabled":true}}}`,
	})
	ctx := context.Background()

	created, err := c.CreateDrain(ctx, LogDrainRequest{Name: "logs", Enabled: true, Headers: map[string]string{}})
	if err != nil || created.S3.StorageBucketID != "b1" || created.URL != "" {
		t.Fatalf("created = %+v, %v", created, err)
	}
	if _, err := c.GetDrain(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateDrain(ctx, "d1", LogDrainRequest{Name: "logs"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDrain(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	drains, err := c.ProjectDrains(ctx, "p1")
	if err != nil || drains[0].Subscription.Enabled {
		t.Fatalf("drains = %+v, %v", drains, err)
	}
	if err := c.SetDrainSubscription(ctx, "p1", "d1", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent(t, recorded, "POST /v1/drains").Body, `"headers":{}`) ||
		strings.Contains(sent(t, recorded, "PATCH /v1/drains/d1").Body, "headers") ||
		sent(t, recorded, "PATCH /v1/projects/p1/drains/d1/subscription").Body != `{"enabled":true}` {
		t.Fatalf("bodies = %+v", *recorded)
	}
}

func TestDatabaseUserAndBucketLinkEndpoints(t *testing.T) {
	user := `{"message":"ok","data":{"id":"u1","projectId":"db1","username":"reporting","permission":"readonly","databases":["app"],"status":"active","password":"U2FsdGVkX1p"}}`
	c, recorded := testServer(t, map[string]string{
		"POST /v1/projects/database/db1/users":        user,
		"GET /v1/projects/database/db1/users/u1":      user,
		"PATCH /v1/projects/database/db1/users/u1":    user,
		"DELETE /v1/projects/database/db1/users/u1":   `{"message":"ok","data":{}}`,
		"POST /v1/storage/buckets/b1/link-projects":   `{"message":"ok","data":{"linked":["p1"],"skipped":[{"projectId":"p1","key":"AWS_REGION","reason":"existing"}]}}`,
		"POST /v1/storage/buckets/b1/unlink-projects": `{"message":"ok","data":{"unlinked":["p1"]}}`,
		"GET /v1/storage/buckets/b1/linked-projects":  `{"message":"ok","data":[{"projectId":"p1","name":"api","credentialId":"c1"}]}`,
	})
	ctx := context.Background()

	created, err := c.CreateDatabaseUser(ctx, "db1", CreateDatabaseUserRequest{Username: "reporting", Permission: "readonly", Databases: []string{"app"}})
	if err != nil || created.Password != "U2FsdGVkX1p" || created.Databases[0] != "app" {
		t.Fatalf("created = %+v, %v", created, err)
	}
	if _, err := c.GetDatabaseUser(ctx, "db1", "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateDatabaseUser(ctx, "db1", "u1", UpdateDatabaseUserRequest{Permission: "readwrite", Databases: []string{"app"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDatabaseUser(ctx, "db1", "u1"); err != nil {
		t.Fatal(err)
	}
	result, err := c.LinkBucket(ctx, "b1", BucketLink{ProjectID: "p1"})
	if err != nil || result.Skipped[0].Key != "AWS_REGION" {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if err := c.UnlinkBucket(ctx, "b1", "p1"); err != nil {
		t.Fatal(err)
	}
	linked, err := c.LinkedProjects(ctx, "b1")
	if err != nil || linked[0].CredentialID != "c1" {
		t.Fatalf("linked = %+v, %v", linked, err)
	}
	if strings.Contains(sent(t, recorded, "POST /v1/projects/database/db1/users").Body, "password") ||
		sent(t, recorded, "POST /v1/storage/buckets/b1/link-projects").Body != `{"links":[{"projectId":"p1"}]}` ||
		sent(t, recorded, "POST /v1/storage/buckets/b1/unlink-projects").Body != `{"projectIds":["p1"]}` {
		t.Fatalf("bodies = %+v", *recorded)
	}
}

func TestNetworkingRateLimitAndConfigFileEndpoints(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"GET /v1/networking/p1":                  `{"message":"ok","data":{"settings":{"id":"n1","cache":{"purgeOnDeploy":true},"responseRules":{"xFrameOptions":"DENY"},"firewall":{"pathBlocking":true}},"hosts":[]}}`,
		"PATCH /v1/networking/p1":                `{"message":"ok","data":{"settings":{"responseRules":{"hstsEnabled":true}},"hosts":[],"sync":{"synced":false}}}`,
		"GET /v1/ratelimits/p1":                  `{"message":"ok","data":{"project":"p1","enabled":true,"zones":[{"_id":"z1","name":"login","key":"ip.src","window":"60s","events":10,"matcher":{"methods":["POST"],"paths":[]},"ipv4Prefix":32}]}}`,
		"PATCH /v1/ratelimits/p1":                `{"message":"ok","data":{"project":"p1","enabled":false,"zones":[]}}`,
		"POST /v1/projects/p1/config-files":      `{"message":"ok","data":{"id":"f1","name":"a.conf","mountPath":"/etc/a.conf","visibility":"secret","size":1,"contentMasked":true}}`,
		"GET /v1/projects/p1/config-files/f1":    `{"message":"ok","data":{"id":"f1","content":"x","contentMasked":false}}`,
		"PATCH /v1/projects/p1/config-files/f1":  `{"message":"ok","data":{"id":"f1","visibility":"public"}}`,
		"DELETE /v1/projects/p1/config-files/f1": `{"message":"ok","data":{"success":true}}`,
	})
	ctx := context.Background()

	settings, err := c.GetNetworking(ctx, "p1")
	if err != nil || !settings.Cache.PurgeOnDeploy || settings.ResponseRules.XFrameOptions != "DENY" || !settings.Firewall.PathBlocking {
		t.Fatalf("settings = %+v, %v", settings, err)
	}
	saved, err := c.UpdateNetworking(ctx, "p1", NetworkSettings{})
	if err != nil || !saved.ResponseRules.HSTSEnabled {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	limits, err := c.GetRateLimits(ctx, "p1")
	if err != nil || *limits.Zones[0].IPv4Prefix != 32 || limits.Zones[0].IPv6Prefix != nil || limits.Zones[0].Matcher.Methods[0] != "POST" {
		t.Fatalf("limits = %+v, %v", limits, err)
	}
	updated, err := c.UpdateRateLimits(ctx, "p1", RateLimits{Zones: []RateLimitZone{}})
	if err != nil || updated.Enabled {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	content := "x"
	file, err := c.CreateConfigFile(ctx, "p1", ConfigFileRequest{Name: "a.conf", MountPath: "/etc/a.conf", Content: &content})
	if err != nil || file.MountPath != "/etc/a.conf" || file.Content != "" {
		t.Fatalf("file = %+v, %v", file, err)
	}
	revealed, err := c.GetConfigFile(ctx, "p1", "f1")
	if err != nil || revealed.Content != "x" {
		t.Fatalf("revealed = %+v, %v", revealed, err)
	}
	if _, err := c.UpdateConfigFile(ctx, "p1", "f1", ConfigFileRequest{Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteConfigFile(ctx, "p1", "f1"); err != nil {
		t.Fatal(err)
	}
	if sent(t, recorded, "PATCH /v1/ratelimits/p1").Body != `{"enabled":false,"zones":[]}` ||
		sent(t, recorded, "GET /v1/projects/p1/config-files/f1").Query != "reveal=true" ||
		sent(t, recorded, "PATCH /v1/projects/p1/config-files/f1").Body != `{"visibility":"public"}` {
		t.Fatalf("requests = %+v", *recorded)
	}
}

func TestSwitchEndpoints(t *testing.T) {
	ok := `{"message":"ok","data":{"id":"p1"}}`
	c, recorded := testServer(t, map[string]string{
		"PUT /v1/projects/maintenance/p1":              ok,
		"PUT /v1/projects/preview-deployments/p1":      ok,
		"PUT /v1/projects/cross-environment-access/p1": ok,
		"PUT /v1/projects/preview-branch-filter/p1":    ok,
		"PUT /v1/projects/password-protect/p1":         ok,
	})
	ctx := context.Background()

	for _, err := range []error{
		c.SetMaintenance(ctx, "p1", true),
		c.SetPreviewDeployments(ctx, "p1", false),
		c.SetCrossEnvironmentAccess(ctx, "p1", true),
		c.SetPreviewBranchFilter(ctx, "p1", ""),
		c.SetPasswordProtection(ctx, "p1", "secret1"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	bodies := map[string]string{
		"PUT /v1/projects/maintenance/p1":              `{"maintenance":true}`,
		"PUT /v1/projects/preview-deployments/p1":      `{"enabled":false}`,
		"PUT /v1/projects/cross-environment-access/p1": `{"enabled":true}`,
		"PUT /v1/projects/preview-branch-filter/p1":    `{"enabled":false}`,
		"PUT /v1/projects/password-protect/p1":         `{"passwordEnabled":true,"password":"secret1"}`,
	}
	for route, body := range bodies {
		if got := sent(t, recorded, route).Body; got != body {
			t.Fatalf("%s body = %s", route, got)
		}
	}
}

func TestListEndpoints(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"GET /v1/volumes":         `{"message":"ok","data":{"data":[{"id":"v1","name":"acc-data"}],"totalCount":1}}`,
		"GET /v1/storage/buckets": `{"message":"ok","data":{"data":[{"_id":"b1","name":"acc-uploads"}],"totalCount":1}}`,
		"GET /v1/drains":          `{"message":"ok","data":[{"id":"d1","name":"acc-logs"}]}`,
		"GET /v1/autoscaling":     `{"message":"ok","data":[{"_id":"g1","name":"acc-web"}]}`,
	})
	ctx := context.Background()

	volumes, err := c.ListVolumes(ctx)
	if err != nil || volumes[0].Name != "acc-data" {
		t.Fatalf("volumes = %+v, %v", volumes, err)
	}
	buckets, err := c.ListBuckets(ctx, "env1")
	if err != nil || buckets[0].ID != "b1" {
		t.Fatalf("buckets = %+v, %v", buckets, err)
	}
	drains, err := c.ListDrains(ctx)
	if err != nil || drains[0].Name != "acc-logs" {
		t.Fatalf("drains = %+v, %v", drains, err)
	}
	groups, err := c.ListAutoscalingGroups(ctx)
	if err != nil || groups[0].ID != "g1" {
		t.Fatalf("groups = %+v, %v", groups, err)
	}
	if query := sent(t, recorded, "GET /v1/storage/buckets").Query; query != "environmentId=env1&limit=100&teamId=team-1" {
		t.Fatalf("bucket query = %s", query)
	}
	if query := sent(t, recorded, "GET /v1/volumes").Query; query != "limit=100&teamId=team-1" {
		t.Fatalf("volume query = %s", query)
	}
}

func TestImportLookups(t *testing.T) {
	c, recorded := testServer(t, map[string]string{
		"GET /v1/projects/api":                `{"message":"ok","data":{"id":"p1","name":"api"}}`,
		"GET /v1/projects/p1/alert-rules":     `{"message":"ok","data":[{"_id":"r1","name":"High CPU"}]}`,
		"GET /v1/projects/p1/config-files":    `{"message":"ok","data":[{"id":"f1","name":"nginx.conf","mountPath":"/etc/nginx/nginx.conf"}]}`,
		"GET /v1/projects/database/db1/users": `{"message":"ok","data":{"data":[{"id":"u1","username":"reporting"}],"totalPages":1}}`,
	})
	ctx := context.Background()

	project, err := c.FindProject(ctx, "api", "env1")
	if err != nil || project.ID != "p1" {
		t.Fatalf("project = %+v, %v", project, err)
	}
	rules, err := c.ListAlertRules(ctx, "p1")
	if err != nil || rules[0].Name != "High CPU" {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	files, err := c.ListConfigFiles(ctx, "p1")
	if err != nil || files[0].Name != "nginx.conf" {
		t.Fatalf("files = %+v, %v", files, err)
	}
	users, err := c.ListDatabaseUsers(ctx, "db1")
	if err != nil || users[0].Username != "reporting" {
		t.Fatalf("users = %+v, %v", users, err)
	}
	if query := sent(t, recorded, "GET /v1/projects/api").Query; query != "environmentId=env1" {
		t.Fatalf("project query = %s", query)
	}
	if query := sent(t, recorded, "GET /v1/projects/database/db1/users").Query; query != "limit=100&page=1" {
		t.Fatalf("users query = %s", query)
	}
}

func TestListDatabaseUsersReadsEveryPage(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"message":"ok","data":{"data":[{"id":"u` + r.URL.Query().Get("page") + `"}],"totalPages":2}}`))
	}))
	t.Cleanup(server.Close)

	users, err := New(server.URL, "key", "", "test").ListDatabaseUsers(context.Background(), "db1")
	if err != nil || len(users) != 2 || calls != 2 {
		t.Fatalf("users = %+v, calls = %d, err = %v", users, calls, err)
	}
}

func TestListDatabaseUsersReportsErrors(t *testing.T) {
	c, _ := testServer(t, map[string]string{})
	if _, err := c.ListDatabaseUsers(context.Background(), "db1"); !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestListQueryWithoutATeam(t *testing.T) {
	c, recorded := testServer(t, map[string]string{"GET /v1/volumes": `{"message":"ok","data":{"data":[]}}`})
	personal := New(c.baseURL, "key-1", "", "test")
	if _, err := personal.ListVolumes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if query := sent(t, recorded, "GET /v1/volumes").Query; query != "limit=100" {
		t.Fatalf("query = %s", query)
	}
}

func TestRegionsReportsErrors(t *testing.T) {
	c, _ := testServer(t, map[string]string{})
	if _, err := c.Regions(context.Background()); !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestAccessReportsTheKey(t *testing.T) {
	c, _ := testServer(t, map[string]string{"GET /v1/iac/access": `{"message":"ok","data":{"key_id":"key-1","team_id":"team-1"}}`})
	access, err := c.Access(context.Background())
	if err != nil || access.KeyID != "key-1" || access.TeamID != "team-1" {
		t.Fatalf("access = %+v err = %v", access, err)
	}
}

func TestTransportAndDecodeFailures(t *testing.T) {
	ctx := context.Background()

	if err := New("http://example.com", "key", "", "test").do(ctx, http.MethodPost, "/x", nil, make(chan int), nil); err == nil {
		t.Fatal("expected an encode error")
	}
	if err := New("http://bad host", "key", "", "test").do(ctx, http.MethodGet, "/x", nil, nil, nil); err == nil {
		t.Fatal("expected a build error")
	}

	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	if _, err := New(closedURL, "key", "", "test").GetProject(ctx, "p1"); err == nil {
		t.Fatal("expected a transport error")
	}

	truncated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte(`{"message"`))
	}))
	defer truncated.Close()
	if _, err := New(truncated.URL, "key", "", "test").GetProject(ctx, "p1"); err == nil {
		t.Fatal("expected a read error")
	}

	c, _ := testServer(t, map[string]string{
		"GET /v1/projects/notjson":  `not json`,
		"GET /v1/projects/baddata":  `{"message":"ok","data":"a string"}`,
		"GET /v1/projects/empty":    ``,
		"GET /v1/projects/nulldata": `{"message":"ok","data":null}`,
	})
	if _, err := c.GetProject(ctx, "notjson"); err == nil {
		t.Fatal("expected an envelope error")
	}
	if _, err := c.GetProject(ctx, "baddata"); err == nil {
		t.Fatal("expected a data error")
	}
	if project, err := c.GetProject(ctx, "empty"); err != nil || project.ID != "" {
		t.Fatalf("project = %+v err = %v", project, err)
	}
	if project, err := c.GetProject(ctx, "nulldata"); err != nil || project.ID != "" {
		t.Fatalf("project = %+v err = %v", project, err)
	}
}

func TestValidationErrorsFallBackToParam(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":[{"msg":"Invalid value","param":"name"}]}`))
	}))
	defer server.Close()

	_, err := New(server.URL, "key", "", "test").GetProject(context.Background(), "p1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "name: Invalid value" {
		t.Fatalf("err = %v", err)
	}
}

func TestDecryptReportsRequestErrors(t *testing.T) {
	c, _ := testServer(t, map[string]string{})
	if _, err := c.Decrypt(context.Background(), "U2FsdGVkX1a"); !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitForDatabaseKeepsPollingWhileProvisioning(t *testing.T) {
	fastPolling(t, time.Millisecond)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		phase := "provisioning"
		if calls > 1 {
			phase = "ready"
		}
		_, _ = w.Write([]byte(`{"message":"ok","data":{"id":"db1","provisionProgress":{"phase":"` + phase + `"}}}`))
	}))
	defer server.Close()

	if err := New(server.URL, "key", "", "test").WaitForDatabase(context.Background(), "db1"); err != nil || calls != 2 {
		t.Fatalf("calls = %d err = %v", calls, err)
	}
}

func TestWaitForDeployKeepsPollingWhileRunning(t *testing.T) {
	fastPolling(t, time.Millisecond)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		status := "INPROGRESS"
		if calls > 1 {
			status = "ACTIVE"
		}
		_, _ = w.Write([]byte(`{"message":"ok","data":{"logs":[{"id":"l1","status":"` + status + `"}]}}`))
	}))
	defer server.Close()

	if err := New(server.URL, "key", "", "test").WaitForDeploy(context.Background(), "p1", "l1"); err != nil || calls != 2 {
		t.Fatalf("calls = %d err = %v", calls, err)
	}
}

func TestWaitingSurvivesTransientErrors(t *testing.T) {
	fastPolling(t, time.Millisecond)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls%2 == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1/logs/") {
			_, _ = w.Write([]byte(`{"message":"ok","data":{"logs":[{"id":"l1","status":"ACTIVE"}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"message":"ok","data":{"id":"db1","provisionProgress":{"phase":"ready"}}}`))
	}))
	t.Cleanup(server.Close)
	c := New(server.URL, "key", "", "test")

	if err := c.WaitForDeploy(context.Background(), "p1", "l1"); err != nil || calls != 2 {
		t.Fatalf("deploy: calls = %d, err = %v", calls, err)
	}
	if err := c.WaitForDatabase(context.Background(), "db1"); err != nil || calls != 4 {
		t.Fatalf("database: calls = %d, err = %v", calls, err)
	}
}

func TestTransientAndUnauthorizedErrors(t *testing.T) {
	cases := []struct {
		name         string
		err          error
		transient    bool
		unauthorized bool
	}{
		{"server error", &APIError{Status: http.StatusBadGateway}, true, false},
		{"rate limited", &APIError{Status: http.StatusTooManyRequests}, true, false},
		{"transport", &url.Error{Op: "Get", URL: "https://core", Err: errors.New("connection reset by peer")}, true, false},
		{"forbidden", &APIError{Status: http.StatusForbidden}, false, true},
		{"unauthorized", &APIError{Status: http.StatusUnauthorized}, false, true},
		{"not found", &APIError{Status: http.StatusNotFound}, false, false},
		{"other", errors.New("decode failed"), false, false},
	}
	for _, c := range cases {
		if isTransient(c.err) != c.transient || IsUnauthorized(c.err) != c.unauthorized {
			t.Errorf("%s: transient = %v, unauthorized = %v", c.name, isTransient(c.err), IsUnauthorized(c.err))
		}
	}
}

func TestPollStopsWhenTheContextEnds(t *testing.T) {
	fastPolling(t, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	err := poll(ctx, func() (bool, error) {
		cancel()
		return false, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}
