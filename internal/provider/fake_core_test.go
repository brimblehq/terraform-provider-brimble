package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

type fakeEnvironment struct {
	ID          string  `json:"_id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	InheritFrom *string `json:"inherit_from"`
}

type fakeCore struct {
	t            *testing.T
	server       *httptest.Server
	mu           sync.Mutex
	nextID       int
	denyAccess   bool
	failNext     map[string]int
	environments map[string]*fakeEnvironment
}

func newFakeCore(t *testing.T) *fakeCore {
	t.Helper()
	core := &fakeCore{t: t, failNext: map[string]int{}, environments: map[string]*fakeEnvironment{}}
	core.server = httptest.NewServer(http.HandlerFunc(core.handle))
	t.Cleanup(core.server.Close)
	return core
}

func (f *fakeCore) providers() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"brimble": providerserver.NewProtocol6WithError(New("test")()),
	}
}

func (f *fakeCore) config(body string) string {
	return `provider "brimble" {
  api_url = "` + f.server.URL + `"
  api_key = "key-1"
}
` + body
}

func (f *fakeCore) fail(route string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failNext[route]++
}

func (f *fakeCore) id(prefix string) string {
	f.nextID++
	return prefix + strconv.Itoa(f.nextID)
}

func (f *fakeCore) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if r.Header.Get("x-brimble-key") != "key-1" {
		reply(w, http.StatusUnauthorized, "Oops not authenticated", nil)
		return
	}
	route := r.Method + " " + routePattern(r.URL.Path)
	if f.failNext[route] > 0 {
		f.failNext[route]--
		reply(w, http.StatusInternalServerError, "Core failed", nil)
		return
	}

	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch route {
	case "GET /v1/iac/access":
		if f.denyAccess {
			reply(w, http.StatusForbidden, "API key lacks required permission(s): iac.manage", nil)
			return
		}
		reply(w, http.StatusOK, "ok", map[string]string{"key_id": "key-1"})
	case "POST /v1/environments":
		var body struct {
			Name        string  `json:"name"`
			InheritFrom *string `json:"inheritFrom"`
		}
		f.decode(r, &body)
		environment := &fakeEnvironment{ID: f.id("env"), Name: body.Name, Slug: strings.ToLower(body.Name), InheritFrom: body.InheritFrom}
		f.environments[environment.ID] = environment
		reply(w, http.StatusCreated, "ok", environment)
	case "GET /v1/environments/:id":
		environment, ok := f.environments[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Environment not found", nil)
			return
		}
		reply(w, http.StatusOK, "ok", environment)
	case "PATCH /v1/environments/:id":
		environment, ok := f.environments[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Environment not found", nil)
			return
		}
		var body struct {
			Name        string  `json:"name"`
			InheritFrom *string `json:"inheritFrom"`
		}
		f.decode(r, &body)
		environment.Name = body.Name
		environment.InheritFrom = body.InheritFrom
		reply(w, http.StatusOK, "ok", environment)
	case "DELETE /v1/environments/:id":
		if _, ok := f.environments[parts[2]]; !ok {
			reply(w, http.StatusNotFound, "Environment not found", nil)
			return
		}
		delete(f.environments, parts[2])
		reply(w, http.StatusOK, "ok", nil)
	default:
		f.t.Errorf("fake core has no route for %s %s", r.Method, r.URL.Path)
		reply(w, http.StatusNotFound, "no route", nil)
	}
}

func routePattern(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 3 && parts[1] != "iac" {
		parts[2] = ":id"
	}
	return "/" + strings.Join(parts, "/")
}

func (f *fakeCore) decode(r *http.Request, out any) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Errorf("read body: %v", err)
		return
	}
	if err := json.Unmarshal(raw, out); err != nil {
		f.t.Errorf("decode body %s: %v", raw, err)
	}
}

func reply(w http.ResponseWriter, status int, message string, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"message": message, "data": data})
}
