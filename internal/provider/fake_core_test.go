package provider

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

type fakeEnvironment struct {
	ID          string  `json:"_id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	InheritFrom *string `json:"inherit_from"`
}

type fakeProject struct {
	environmentID string
	database      *fakeDatabase
	settings      client.ProjectSettings
	status        string
	claimed       bool
	logs          []client.DeployLog
	volumeID      string
	volumeMount   string
	framework     string
	maintenance   bool
	previews      bool
	branchFilter  string
	crossEnv      bool
	password      string
}

type fakeConfigFile struct {
	projectID string
	file      client.ConfigFile
}

type fakeDatabase struct {
	tls          bool
	pgbouncer    bool
	phase        string
	environments []client.NamedValue
	password     string
}

type fakeBucket struct {
	bucket      client.Bucket
	hasObjects  bool
	credentials []client.Credential
}

type fakeDomain struct {
	id        string
	projectID string
}

type fakeCore struct {
	t                               *testing.T
	server                          *httptest.Server
	mu                              sync.Mutex
	nextID                          int
	denyAccess                      bool
	downgradeToStatic               bool
	deployStatus                    string
	skipDeployLog                   bool
	failReadAfterPatch              bool
	databasePhase                   string
	failReadAfterDatabaseUpdate     bool
	failSettingsAfterDatabaseCreate bool
	ciphertexts                     map[string]string
	buckets                         map[string]*fakeBucket
	envs                            map[string][]client.Env
	domains                         map[string]fakeDomain
	skipDomainInResponse            bool
	bucketsHaveObjects              bool
	deploys                         int
	failNext                        map[string]int
	environments                    map[string]*fakeEnvironment
	projects                        map[string]*fakeProject
	volumes                         map[string]*client.Volume
	groups                          map[string]*client.AutoscalingGroup
	failGroupReadAfterUpdate        bool
	alertRules                      map[string]*client.AlertRule
	drains                          map[string]*client.LogDrain
	drainOrder                      []string
	subscriptions                   map[string]bool
	databaseUsers                   map[string]*client.DatabaseUser
	links                           map[string][]client.LinkedProject
	skipLinkEnv                     bool
	hideNewLinks                    bool
	failDecryptAfterUserCreate      bool
	networking                      map[string]*client.NetworkSettings
	failNetworkSync                 bool
	rateLimits                      map[string]*client.RateLimits
	noRateLimitPlan                 bool
	configFiles                     map[string]*fakeConfigFile
	projectStatusAfterNetworkRead   int
	sawNetworkingRead               bool
	sawSettingsRead                 bool
	freePlan                        bool
}

func newFakeCore(t *testing.T) *fakeCore {
	t.Helper()
	core := &fakeCore{t: t, deployStatus: "ACTIVE", databasePhase: "ready", ciphertexts: map[string]string{}, buckets: map[string]*fakeBucket{}, envs: map[string][]client.Env{}, domains: map[string]fakeDomain{}, failNext: map[string]int{}, environments: map[string]*fakeEnvironment{}, projects: map[string]*fakeProject{}, volumes: map[string]*client.Volume{}, groups: map[string]*client.AutoscalingGroup{}, alertRules: map[string]*client.AlertRule{}, drains: map[string]*client.LogDrain{}, subscriptions: map[string]bool{}, databaseUsers: map[string]*client.DatabaseUser{}, links: map[string][]client.LinkedProject{}, networking: map[string]*client.NetworkSettings{}, rateLimits: map[string]*client.RateLimits{}, configFiles: map[string]*fakeConfigFile{}}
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
	case "POST /v1/projects":
		f.createProject(w, r)
	case "GET /v1/projects/:id":
		if f.projectStatusAfterNetworkRead != 0 && f.sawNetworkingRead && f.sawSettingsRead {
			status := f.projectStatusAfterNetworkRead
			f.projectStatusAfterNetworkRead = 0
			f.sawNetworkingRead = false
			f.sawSettingsRead = false
			reply(w, status, "Project unavailable", nil)
			return
		}
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		reply(w, http.StatusOK, "ok", f.projectView(project))
	case "GET /v1/projects/:id/settings":
		f.sawSettingsRead = f.projectStatusAfterNetworkRead != 0
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		reply(w, http.StatusOK, "ok", project.settings)
	case "PATCH /v1/projects/:id/settings":
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		var update client.UpdateSettingsRequest
		f.decode(r, &update)
		volumeChange := update.VolumeID != nil || update.DiskSize != nil || update.MountPath != nil
		if volumeChange && !update.Deploy {
			reply(w, http.StatusUnprocessableEntity, "This change needs a deploy; send deploy: true", nil)
			return
		}
		if message := f.attachVolume(project, valueOf(update.VolumeID), update.DiskSize, valueOf(update.MountPath)); message != "" {
			reply(w, http.StatusBadRequest, message, nil)
			return
		}
		if f.failReadAfterPatch {
			f.failReadAfterPatch = false
			f.failNext["GET /v1/projects/:id"]++
		}
		result := client.SettingsUpdate{Deployed: (f.applySettings(project, update) || volumeChange) && update.Deploy}
		if result.Deployed {
			result.LogID = f.deploy(project)
		}
		result.Settings = project.settings
		reply(w, http.StatusOK, "ok", result)
	case "PUT /v1/projects/:id/iac":
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		project.claimed = true
		reply(w, http.StatusOK, "ok", client.IacOwnership{KeyID: "key-1"})
	case "DELETE /v1/projects/:id":
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		f.detach(project)
		delete(f.projects, parts[2])
		reply(w, http.StatusOK, "ok", nil)
	case "GET /v1/projects/available-databases":
		reply(w, http.StatusOK, "ok", []client.DatabaseImage{
			{ID: "img-pg", Name: "postgresql", Version: "17", Envs: []client.DatabaseEnvDefinition{{Value: "POSTGRES_USER", Type: "username"}, {Value: "POSTGRES_PASSWORD", Type: "password"}, {Value: "POSTGRES_DB", Type: "database"}}},
			{ID: "img-neo", Name: "neo4j", Version: "5", Protocol: "neo4j", Envs: []client.DatabaseEnvDefinition{{Value: "NEO4J_AUTH", Type: "auth"}, {Value: "NEO4J_ACCEPT_LICENSE_AGREEMENT", Type: "license"}}},
			{ID: "img-kafka", Name: "kafka", Version: "3", Envs: []client.DatabaseEnvDefinition{{Value: "KAFKA_NODE_ID"}, {Value: "CLUSTER_ID"}, {Value: "KAFKA_SASL_AUTH", Type: "auth"}, {Value: "EXTRA"}}},
		})
	case "POST /v1/projects/database":
		f.createDatabase(w, r)
	case "PUT /v1/projects/database/:id":
		project, ok := f.project(w, parts[3])
		if !ok {
			return
		}
		var update client.UpdateDatabaseRequest
		f.decode(r, &update)
		if f.failReadAfterDatabaseUpdate {
			f.failReadAfterDatabaseUpdate = false
			f.failNext["GET /v1/projects/:id"]++
		}
		project.settings.Name = update.Name
		project.settings.Configurations.CPU = update.Configurations.CPU
		project.settings.Configurations.Memory = update.Configurations.Memory
		project.settings.Configurations.Storage = update.Configurations.DiskSize
		project.settings.StartCommand = valueOf(update.StartCommand)
		project.database.password = valueOf(update.Password)
		reply(w, http.StatusOK, "ok", nil)
	case "POST /v1/projects/database/tls", "POST /v1/projects/database/pgbouncer":
		var ref struct {
			ProjectID string `json:"projectId"`
		}
		f.decode(r, &ref)
		project, ok := f.project(w, ref.ProjectID)
		if !ok {
			return
		}
		project.database.tls = project.database.tls || strings.HasSuffix(r.URL.Path, "/tls")
		project.database.pgbouncer = project.database.pgbouncer || strings.HasSuffix(r.URL.Path, "/pgbouncer")
		reply(w, http.StatusOK, "ok", nil)
	case "POST /v1/decrypt":
		var body struct {
			Environments []client.NamedValue `json:"environments"`
		}
		f.decode(r, &body)
		for index, value := range body.Environments {
			body.Environments[index].Value = f.ciphertexts[value.Value]
		}
		reply(w, http.StatusOK, "ok", body.Environments)
	case "POST /v1/storage/buckets":
		var body client.CreateBucketRequest
		f.decode(r, &body)
		bucket := client.Bucket{ID: f.id("bkt"), Name: body.Name, BucketName: body.Name + "-x1", Region: body.Region, IsPublic: body.IsPublic, URL: "https://" + body.Name + ".s3.brimble.io", ProjectID: body.ProjectID, EnvironmentID: body.EnvironmentID, CorsRules: body.CorsRules, LifecycleRules: body.LifecycleRules}
		f.buckets[bucket.ID] = &fakeBucket{bucket: bucket, hasObjects: f.bucketsHaveObjects}
		reply(w, http.StatusCreated, "ok", bucket)
	case "GET /v1/storage/buckets/:id":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		reply(w, http.StatusOK, "ok", bucket.bucket)
	case "PATCH /v1/storage/buckets/:id":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		var body client.UpdateBucketRequest
		f.decode(r, &body)
		bucket.bucket.IsPublic = body.IsPublic
		bucket.bucket.CorsRules = body.CorsRules
		bucket.bucket.LifecycleRules = body.LifecycleRules
		reply(w, http.StatusOK, "ok", bucket.bucket)
	case "DELETE /v1/storage/buckets/:id":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		if bucket.hasObjects && r.URL.Query().Get("force") != "true" {
			reply(w, http.StatusBadRequest, "Bucket is not empty", nil)
			return
		}
		delete(f.buckets, parts[3])
		reply(w, http.StatusOK, "ok", nil)
	case "PUT /v1/storage/buckets/:id/iac":
		if _, ok := f.bucket(w, parts[3]); !ok {
			return
		}
		reply(w, http.StatusOK, "ok", client.IacOwnership{KeyID: "key-1"})
	case "POST /v1/storage/buckets/:id/credentials":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		var body struct {
			Role string `json:"role"`
		}
		f.decode(r, &body)
		credential := client.Credential{ID: f.id("cred"), AccessKeyID: "AK" + strconv.Itoa(f.nextID), Role: body.Role}
		bucket.credentials = append(bucket.credentials, credential)
		ciphertext := "U2FsdGVkX1" + credential.ID
		f.ciphertexts[ciphertext] = "secret-" + credential.ID
		reply(w, http.StatusCreated, "ok", client.CreatedCredential{ID: credential.ID, AccessKeyID: credential.AccessKeyID, SecretAccessKey: ciphertext, Role: body.Role, Region: "abj", Endpoint: "https://s3.example.com"})
	case "GET /v1/storage/buckets/:id/credentials":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		reply(w, http.StatusOK, "ok", bucket.credentials)
	case "DELETE /v1/storage/buckets/:id/credentials/:id":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		kept := []client.Credential{}
		for _, credential := range bucket.credentials {
			if credential.ID != parts[5] {
				kept = append(kept, credential)
			}
		}
		if len(kept) == len(bucket.credentials) {
			reply(w, http.StatusNotFound, "Credential not found", nil)
			return
		}
		bucket.credentials = kept
		reply(w, http.StatusOK, "ok", nil)
	case "GET /v1/envs/:id/:id":
		if _, ok := f.project(w, parts[2]); !ok {
			return
		}
		listed := []client.Env{}
		for _, env := range f.envs[parts[2]] {
			if env.Environment == parts[3] || parts[3] == "PREVIEW" {
				ciphertext := "U2FsdGVkX1" + env.ID
				f.ciphertexts[ciphertext] = env.Value
				listed = append(listed, client.Env{ID: env.ID, Name: env.Name, Value: ciphertext, Environment: env.Environment})
			}
		}
		reply(w, http.StatusOK, "ok", client.EnvList{Envs: listed})
	case "POST /v1/envs/:id/:id":
		var body struct {
			Environments []client.NamedValue `json:"environments"`
		}
		f.decode(r, &body)
		for _, value := range body.Environments {
			f.envs[parts[2]] = append(f.envs[parts[2]], client.Env{ID: f.id("env-var"), Name: value.Name, Value: value.Value, Environment: parts[3]})
		}
		reply(w, http.StatusCreated, "ok", body.Environments)
	case "PATCH /v1/envs/:id/:id", "DELETE /v1/envs/:id/:id":
		var body struct {
			Environment client.NamedValue `json:"environment"`
		}
		if r.Method == http.MethodPatch {
			f.decode(r, &body)
		}
		envs := f.envs[parts[2]]
		for index, env := range envs {
			if env.ID != parts[3] {
				continue
			}
			if r.Method == http.MethodPatch {
				envs[index].Value = body.Environment.Value
			} else {
				f.envs[parts[2]] = append(envs[:index], envs[index+1:]...)
			}
			reply(w, http.StatusOK, "ok", nil)
			return
		}
		reply(w, http.StatusNotFound, "Environment variable not found", nil)
	case "POST /v1/domains/:id":
		var body client.CreateDomainRequest
		f.decode(r, &body)
		created := []client.CreatedDomain{}
		for _, name := range []string{body.Name, "www." + body.Name} {
			domain := fakeDomain{id: f.id("dom"), projectID: parts[2]}
			f.domains[name] = domain
			if name != body.Name || !f.skipDomainInResponse {
				created = append(created, client.CreatedDomain{ID: domain.id, Name: strings.ToUpper(name)})
			}
		}
		reply(w, http.StatusCreated, "ok", created)
	case "GET /v1/domains/:id":
		domain, ok := f.domains[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Domain not found", nil)
			return
		}
		reply(w, http.StatusOK, "ok", client.Domain{ID: domain.id, Project: &client.DomainProject{ID: domain.projectID}, Settings: client.DomainSettings{Records: []client.DNSRecord{{Type: "CNAME", Name: parts[2], Value: "gateway.brimble.app"}}}})
	case "DELETE /v1/domains/:id/:id":
		for name, domain := range f.domains {
			if domain.id == parts[2] {
				delete(f.domains, name)
				reply(w, http.StatusOK, "ok", nil)
				return
			}
		}
		reply(w, http.StatusNotFound, "Domain not found", nil)
	case "GET /v1/regions":
		reply(w, http.StatusOK, "ok", client.RegionCatalog{Providers: []client.RegionProvider{{Regions: []client.Region{{ID: "region-1", Name: "Frankfurt", Type: "compute", Country: "DE", Available: true}}}}})
	case "GET /v1/storage/regions":
		reply(w, http.StatusOK, "ok", client.StorageRegionList{Regions: []client.StorageRegion{{ID: "abj", Name: "Abuja"}}})
	case "GET /v1/environments":
		environments := []fakeEnvironment{}
		for _, environment := range f.environments {
			environments = append(environments, *environment)
		}
		reply(w, http.StatusOK, "ok", environments)
	case "POST /v1/volumes":
		var body client.CreateVolumeRequest
		f.decode(r, &body)
		volume := &client.Volume{ID: f.id("vol"), Name: body.Name, Type: body.Type, Size: body.SizeGB, Region: &client.VolumeRegion{ID: body.Region}}
		f.volumes[volume.ID] = volume
		reply(w, http.StatusCreated, "ok", volume)
	case "GET /v1/volumes/:id":
		volume, ok := f.volumes[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Volume not found", nil)
			return
		}
		reply(w, http.StatusOK, "ok", volume)
	case "DELETE /v1/volumes/:id":
		volume, ok := f.volumes[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Volume not found", nil)
			return
		}
		if volume.AttachedProjectID != "" {
			reply(w, http.StatusBadRequest, "Volume is attached; detach it before deleting", nil)
			return
		}
		delete(f.volumes, parts[2])
		reply(w, http.StatusNoContent, "ok", nil)
	case "POST /v1/projects/:id/volume/detach":
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		if project.volumeID == "" {
			reply(w, http.StatusBadRequest, "No volume attached", nil)
			return
		}
		f.detach(project)
		reply(w, http.StatusOK, "ok", map[string]any{"id": parts[2], "redeployQueued": true})
	case "POST /v1/autoscaling":
		var body client.AutoscalingGroupRequest
		f.decode(r, &body)
		group := &client.AutoscalingGroup{ID: f.id("asg"), Replicas: 1, MinContainers: 1, MaxContainers: 10}
		applyGroup(group, body)
		f.groups[group.ID] = group
		reply(w, http.StatusCreated, "ok", group)
	case "GET /v1/autoscaling/:id":
		group, ok := f.groups[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Autoscaling group not found", nil)
			return
		}
		reply(w, http.StatusOK, "ok", group)
	case "PUT /v1/autoscaling/:id":
		group, ok := f.groups[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Autoscaling group not found", nil)
			return
		}
		var body client.AutoscalingGroupRequest
		f.decode(r, &body)
		applyGroup(group, body)
		if f.failGroupReadAfterUpdate {
			f.failGroupReadAfterUpdate = false
			f.failNext["GET /v1/autoscaling/:id"]++
		}
		reply(w, http.StatusOK, "Group updated", struct{}{})
	case "DELETE /v1/autoscaling/:id":
		for _, project := range f.projects {
			if project.settings.AutoscalingGroup == parts[2] {
				reply(w, http.StatusConflict, "You currently have projects associated with this autoscaling group", nil)
				return
			}
		}
		group := f.groups[parts[2]]
		delete(f.groups, parts[2])
		reply(w, http.StatusOK, "ok", group)
	case "POST /v1/projects/:id/alert-rules":
		if _, ok := f.project(w, parts[2]); !ok {
			return
		}
		var body client.AlertRuleRequest
		f.decode(r, &body)
		rule := &client.AlertRule{ID: f.id("rule"), ProjectID: parts[2], Enabled: true, CooldownSeconds: 1800}
		if message := applyRule(rule, body); message != "" {
			reply(w, http.StatusBadRequest, message, nil)
			return
		}
		f.alertRules[rule.ID] = rule
		reply(w, http.StatusCreated, "ok", rule)
	case "GET /v1/projects/:id/alert-rules/:id":
		rule, ok := f.alertRules[parts[4]]
		if !ok || rule.ProjectID != parts[2] {
			reply(w, http.StatusNotFound, "Alert rule not found", nil)
			return
		}
		reply(w, http.StatusOK, "ok", rule)
	case "PATCH /v1/projects/:id/alert-rules/:id":
		rule, ok := f.alertRules[parts[4]]
		if !ok {
			reply(w, http.StatusNotFound, "Alert rule not found", nil)
			return
		}
		var body client.AlertRuleRequest
		f.decode(r, &body)
		if message := applyRule(rule, body); message != "" {
			reply(w, http.StatusBadRequest, message, nil)
			return
		}
		reply(w, http.StatusOK, "ok", rule)
	case "DELETE /v1/projects/:id/alert-rules/:id":
		rule, ok := f.alertRules[parts[4]]
		if !ok {
			reply(w, http.StatusNotFound, "Alert rule not found", nil)
			return
		}
		delete(f.alertRules, parts[4])
		reply(w, http.StatusOK, "ok", rule)
	case "PATCH /v1/projects/:id/alerting":
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		var body struct {
			Enabled bool `json:"enabled"`
		}
		f.decode(r, &body)
		project.settings.AlertingEnabled = &body.Enabled
		reply(w, http.StatusOK, "ok", map[string]bool{"alerting_enabled": body.Enabled})
	case "POST /v1/drains":
		if len(f.drains) >= 2 {
			reply(w, http.StatusBadRequest, "drain_limit_reached", nil)
			return
		}
		var body client.LogDrainRequest
		f.decode(r, &body)
		drain := &client.LogDrain{ID: f.id("drain"), Type: "https", Sources: []string{"app", "system"}, HeaderKeys: []string{}}
		applyDrainBody(drain, body)
		f.drains[drain.ID] = drain
		f.drainOrder = append(f.drainOrder, drain.ID)
		reply(w, http.StatusOK, "ok", drain)
	case "GET /v1/drains/:id":
		drain, ok := f.drains[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Log drain not found", nil)
			return
		}
		reply(w, http.StatusOK, "ok", drain)
	case "PATCH /v1/drains/:id":
		drain, ok := f.drains[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Log drain not found", nil)
			return
		}
		var body client.LogDrainRequest
		f.decode(r, &body)
		applyDrainBody(drain, body)
		reply(w, http.StatusOK, "ok", drain)
	case "DELETE /v1/drains/:id":
		drain, ok := f.drains[parts[2]]
		if !ok {
			reply(w, http.StatusNotFound, "Log drain not found", nil)
			return
		}
		delete(f.drains, parts[2])
		reply(w, http.StatusOK, "ok", drain)
	case "GET /v1/projects/:id/drains":
		if _, ok := f.project(w, parts[2]); !ok {
			return
		}
		drains := []client.ProjectDrain{}
		for _, id := range f.drainOrder {
			if _, ok := f.drains[id]; ok {
				drains = append(drains, client.ProjectDrain{ID: id, Subscription: client.DrainSubscription{Enabled: f.subscriptions[parts[2]+"/"+id]}})
			}
		}
		reply(w, http.StatusOK, "ok", drains)
	case "PATCH /v1/projects/:id/drains/:id/subscription":
		if _, ok := f.project(w, parts[2]); !ok {
			return
		}
		if _, ok := f.drains[parts[4]]; !ok {
			reply(w, http.StatusNotFound, "Log drain not found", nil)
			return
		}
		var body client.DrainSubscription
		f.decode(r, &body)
		f.subscriptions[parts[2]+"/"+parts[4]] = body.Enabled
		reply(w, http.StatusOK, "ok", client.ProjectDrain{ID: parts[4], Subscription: body})
	case "POST /v1/projects/database/:id/users":
		if _, ok := f.project(w, parts[3]); !ok {
			return
		}
		var body client.CreateDatabaseUserRequest
		f.decode(r, &body)
		for _, user := range f.databaseUsers {
			if user.Username == body.Username {
				reply(w, http.StatusBadRequest, "A user named "+body.Username+" already exists on this database", nil)
				return
			}
		}
		user := &client.DatabaseUser{ID: f.id("dbu"), Username: body.Username, Permission: body.Permission, Databases: body.Databases, Status: "active"}
		password := body.Password
		if password == "" {
			password = "generated-" + user.ID
		}
		f.databaseUsers[user.ID] = user
		if f.failDecryptAfterUserCreate {
			f.failDecryptAfterUserCreate = false
			f.failNext["POST /v1/decrypt"]++
		}
		created := *user
		created.Password = "U2FsdGVkX1" + user.ID
		f.ciphertexts[created.Password] = password
		reply(w, http.StatusOK, "ok", created)
	case "GET /v1/projects/database/:id/users/:id":
		user, ok := f.databaseUsers[parts[5]]
		if !ok {
			reply(w, http.StatusNotFound, "Database user not found", nil)
			return
		}
		reply(w, http.StatusOK, "ok", user)
	case "PATCH /v1/projects/database/:id/users/:id":
		user, ok := f.databaseUsers[parts[5]]
		if !ok {
			reply(w, http.StatusNotFound, "Database user not found", nil)
			return
		}
		var body client.UpdateDatabaseUserRequest
		f.decode(r, &body)
		user.Permission = body.Permission
		user.Databases = body.Databases
		reply(w, http.StatusOK, "ok", user)
	case "DELETE /v1/projects/database/:id/users/:id":
		if _, ok := f.databaseUsers[parts[5]]; !ok {
			reply(w, http.StatusNotFound, "Database user not found", nil)
			return
		}
		delete(f.databaseUsers, parts[5])
		reply(w, http.StatusOK, "ok", struct{}{})
	case "POST /v1/storage/buckets/:id/link-projects":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		var body struct {
			Links []client.BucketLink `json:"links"`
		}
		f.decode(r, &body)
		result := client.BucketLinkResult{Skipped: []client.SkippedBucketEnv{}}
		for _, link := range body.Links {
			credentialID := link.CredentialID
			if credentialID == "" {
				credentialID = f.id("cred")
			}
			if !f.hideNewLinks {
				f.links[bucket.bucket.ID] = append(f.links[bucket.bucket.ID], client.LinkedProject{ProjectID: link.ProjectID, Name: "api", CredentialID: credentialID})
			}
			result.Linked = append(result.Linked, link.ProjectID)
			if f.skipLinkEnv {
				result.Skipped = append(result.Skipped, client.SkippedBucketEnv{ProjectID: link.ProjectID, Key: "AWS_REGION", Reason: "existing value is not a reference to this bucket"})
			}
		}
		reply(w, http.StatusOK, "ok", result)
	case "POST /v1/storage/buckets/:id/unlink-projects":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		var body struct {
			ProjectIDs []string `json:"projectIds"`
		}
		f.decode(r, &body)
		kept := []client.LinkedProject{}
		for _, link := range f.links[bucket.bucket.ID] {
			if !slices.Contains(body.ProjectIDs, link.ProjectID) {
				kept = append(kept, link)
			}
		}
		f.links[bucket.bucket.ID] = kept
		reply(w, http.StatusOK, "ok", map[string][]string{"unlinked": body.ProjectIDs})
	case "GET /v1/storage/buckets/:id/linked-projects":
		bucket, ok := f.bucket(w, parts[3])
		if !ok {
			return
		}
		reply(w, http.StatusOK, "ok", f.links[bucket.bucket.ID])
	case "GET /v1/networking/:id":
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		f.sawNetworkingRead = f.projectStatusAfterNetworkRead != 0
		reply(w, http.StatusOK, "ok", map[string]client.NetworkSettings{"settings": *f.networkSettings(project, parts[2])})
	case "PATCH /v1/networking/:id":
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		settings := f.networkSettings(project, parts[2])
		f.decode(r, settings)
		if f.failNetworkSync {
			f.failNetworkSync = false
			reply(w, http.StatusServiceUnavailable, "Network settings could not be applied. Please try again.", nil)
			return
		}
		reply(w, http.StatusOK, "ok", map[string]client.NetworkSettings{"settings": *settings})
	case "GET /v1/ratelimits/:id":
		if _, ok := f.project(w, parts[2]); !ok {
			return
		}
		reply(w, http.StatusOK, "ok", f.rateLimitSettings(parts[2]))
	case "PATCH /v1/ratelimits/:id":
		if _, ok := f.project(w, parts[2]); !ok {
			return
		}
		if f.noRateLimitPlan {
			reply(w, http.StatusPaymentRequired, "This feature is not available for your subscription. Please upgrade your plan.", nil)
			return
		}
		var body client.RateLimits
		f.decode(r, &body)
		limits := f.rateLimitSettings(parts[2])
		limits.Enabled = body.Enabled
		limits.Zones = body.Zones
		for index := range limits.Zones {
			matcher := &limits.Zones[index].Matcher
			for position, method := range matcher.Methods {
				matcher.Methods[position] = strings.ToUpper(method)
			}
			for position, route := range matcher.Paths {
				if !strings.HasPrefix(route, "/") {
					matcher.Paths[position] = "/" + route
				}
			}
		}
		reply(w, http.StatusOK, "ok", limits)
	case "POST /v1/projects/:id/config-files":
		if _, ok := f.project(w, parts[2]); !ok {
			return
		}
		var body client.ConfigFileRequest
		f.decode(r, &body)
		file := &fakeConfigFile{projectID: parts[2], file: client.ConfigFile{ID: f.id("file"), Name: body.Name, MountPath: resolveMountPath(body.MountPath, body.Name), Visibility: "secret", Content: valueOf(body.Content)}}
		if body.Visibility == "public" {
			file.file.Visibility = "public"
		}
		f.configFiles[file.file.ID] = file
		reply(w, http.StatusCreated, "ok", maskedFile(file.file))
	case "GET /v1/projects/:id/config-files/:id":
		file, ok := f.configFiles[parts[4]]
		if !ok {
			reply(w, http.StatusNotFound, "Config file not found", nil)
			return
		}
		if r.URL.Query().Get("reveal") == "true" {
			reply(w, http.StatusOK, "ok", file.file)
			return
		}
		reply(w, http.StatusOK, "ok", maskedFile(file.file))
	case "PATCH /v1/projects/:id/config-files/:id":
		file, ok := f.configFiles[parts[4]]
		if !ok {
			reply(w, http.StatusNotFound, "Config file not found", nil)
			return
		}
		var body client.ConfigFileRequest
		f.decode(r, &body)
		file.file.Name = body.Name
		file.file.MountPath = resolveMountPath(body.MountPath, body.Name)
		file.file.Visibility = body.Visibility
		if body.Content != nil {
			file.file.Content = *body.Content
			reply(w, http.StatusOK, "ok", file.file)
			return
		}
		reply(w, http.StatusOK, "ok", maskedFile(file.file))
	case "DELETE /v1/projects/:id/config-files/:id":
		if _, ok := f.configFiles[parts[4]]; !ok {
			reply(w, http.StatusNotFound, "Config file not found", nil)
			return
		}
		delete(f.configFiles, parts[4])
		reply(w, http.StatusOK, "ok", map[string]bool{"success": true})
	case "PUT /v1/projects/maintenance/:id", "PUT /v1/projects/password-protect/:id":
		project, ok := f.project(w, parts[3])
		if !ok {
			return
		}
		if f.freePlan {
			reply(w, http.StatusPaymentRequired, "This feature is not available for your subscription. Please upgrade your plan.", nil)
			return
		}
		var body struct {
			Maintenance     bool   `json:"maintenance"`
			PasswordEnabled bool   `json:"passwordEnabled"`
			Password        string `json:"password"`
		}
		f.decode(r, &body)
		if parts[2] == "maintenance" {
			project.maintenance = body.Maintenance
		} else {
			project.password = body.Password
		}
		reply(w, http.StatusOK, "ok", map[string]string{"id": parts[3]})
	case "PUT /v1/projects/preview-deployments/:id", "PUT /v1/projects/cross-environment-access/:id", "PUT /v1/projects/preview-branch-filter/:id":
		project, ok := f.project(w, parts[3])
		if !ok {
			return
		}
		var body struct {
			Enabled bool   `json:"enabled"`
			Pattern string `json:"pattern"`
		}
		f.decode(r, &body)
		switch parts[2] {
		case "preview-deployments":
			project.previews = body.Enabled
		case "cross-environment-access":
			if project.settings.ServiceType == "static" {
				reply(w, http.StatusBadRequest, "Static sites have no internal URL to open up", nil)
				return
			}
			project.crossEnv = body.Enabled
		default:
			project.branchFilter = body.Pattern
		}
		reply(w, http.StatusOK, "ok", map[string]string{"id": parts[3]})
	case "GET /v1/logs/:id":
		project, ok := f.project(w, parts[2])
		if !ok {
			return
		}
		reply(w, http.StatusOK, "ok", client.DeployLogList{Logs: project.logs})
	default:
		f.t.Errorf("fake core has no route for %s %s", r.Method, r.URL.Path)
		reply(w, http.StatusNotFound, "no route", nil)
	}
}

var routeWords = map[string]bool{
	"projects": true, "iac": true, "settings": true, "logs": true, "database": true, "available-databases": true,
	"tls": true, "pgbouncer": true, "storage": true, "buckets": true, "credentials": true, "regions": true,
	"environments": true, "envs": true, "domains": true, "decrypt": true, "access": true,
	"volumes": true, "volume": true, "detach": true, "autoscaling": true, "alert-rules": true, "alerting": true,
	"drains": true, "subscription": true, "users": true, "link-projects": true, "unlink-projects": true, "linked-projects": true,
	"networking": true, "ratelimits": true, "config-files": true,
	"maintenance": true, "preview-deployments": true, "preview-branch-filter": true, "cross-environment-access": true, "password-protect": true,
}

func routePattern(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for index := 1; index < len(parts); index++ {
		if !routeWords[parts[index]] {
			parts[index] = ":id"
		}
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

func (f *fakeCore) project(w http.ResponseWriter, id string) (*fakeProject, bool) {
	project, ok := f.projects[id]
	if !ok {
		reply(w, http.StatusNotFound, "Project not found", nil)
	}
	return project, ok
}

func (f *fakeCore) deploy(project *fakeProject) string {
	f.deploys++
	log := client.DeployLog{ID: f.id("log"), Status: f.deployStatus, Message: "build finished"}
	project.logs = append(project.logs, log)
	project.status = f.deployStatus
	return log.ID
}

func (f *fakeCore) createProject(w http.ResponseWriter, r *http.Request) {
	var body client.CreateProjectRequest
	f.decode(r, &body)
	settings := client.ProjectSettings{
		ID:              f.id("prj"),
		Name:            body.Name,
		ServiceType:     body.ServiceType,
		Configurations:  body.Configurations,
		WatchPaths:      body.WatchPaths,
		RootDirectory:   valueOf(body.RootDirectory),
		InstallCommand:  valueOf(body.InstallCommand),
		BuildCommand:    valueOf(body.BuildCommand),
		OutputDirectory: valueOf(body.OutputDirectory),
		StartCommand:    valueOf(body.StartCommand),
		PreStartCommand: valueOf(body.PreStartCommand),
		Dockerfile:      valueOf(body.Dockerfile),
		HealthCheckPath: valueOf(body.HealthCheckPath),
		Public:          body.Public,
	}
	if f.downgradeToStatic {
		settings.ServiceType = "static"
	}
	if body.Git == "DOCKER" {
		settings.Image = body.Repo.Name
	} else {
		settings.Branch = body.Repo.Branch
	}
	for _, env := range body.Environments {
		port, err := strconv.ParseInt(env.Value, 10, 64)
		if env.Name == "PORT" && err == nil {
			settings.Port = &port
		}
	}
	if body.CronEnabled != nil {
		settings.CronEnabled = *body.CronEnabled
		settings.CronExpression = valueOf(body.CronExpression)
		settings.CronTimezone = valueOf(body.CronTimezone)
		settings.CronCommand = valueOf(body.CronCommand)
	}
	settings.AutoscalingGroup = body.AutoscalingGroup
	project := &fakeProject{environmentID: body.EnvironmentID, settings: settings}
	if message := f.attachVolume(project, body.VolumeID, body.DiskSize, body.MountPath); message != "" {
		reply(w, http.StatusBadRequest, message, nil)
		return
	}
	f.projects[settings.ID] = project
	logID := ""
	if !f.skipDeployLog {
		logID = f.deploy(project)
	}
	reply(w, http.StatusCreated, "ok", client.CreatedProject{ID: settings.ID, Name: settings.Name, LogID: logID})
}

func (f *fakeCore) applySettings(project *fakeProject, update client.UpdateSettingsRequest) bool {
	changed := false
	setString := func(target *string, value *string) {
		if value != nil && *value != *target {
			*target = *value
			changed = true
		}
	}
	setBool := func(target *bool, value *bool) {
		if value != nil && *value != *target {
			*target = *value
			changed = true
		}
	}
	settings := &project.settings
	setString(&settings.Name, update.Name)
	setString(&settings.ServiceType, update.ServiceType)
	setString(&settings.Image, update.Image)
	setString(&settings.Branch, update.Branch)
	setString(&settings.RootDirectory, update.RootDirectory)
	setString(&settings.InstallCommand, update.InstallCommand)
	setString(&settings.BuildCommand, update.BuildCommand)
	setString(&settings.OutputDirectory, update.OutputDirectory)
	setString(&settings.StartCommand, update.StartCommand)
	setString(&settings.PreStartCommand, update.PreStartCommand)
	setString(&settings.Dockerfile, update.Dockerfile)
	setString(&settings.HealthCheckPath, update.HealthCheckPath)
	setString(&settings.CronExpression, update.CronExpression)
	setString(&settings.CronTimezone, update.CronTimezone)
	setString(&settings.CronCommand, update.CronCommand)
	setBool(&settings.CronEnabled, update.CronEnabled)
	setBool(&settings.HTTP2, update.HTTP2)
	setBool(&settings.BuildCacheEnabled, update.BuildCacheEnabled)
	if update.Public != nil {
		settings.Public = update.Public
		changed = true
	}
	if update.BuildHealthCheck != nil {
		settings.BuildHealthCheck = update.BuildHealthCheck
		changed = true
	}
	if update.Port != nil {
		settings.Port = update.Port
		changed = true
	}
	if update.Configurations != nil {
		settings.Configurations = *update.Configurations
		changed = true
	}
	if update.WatchPaths != nil {
		settings.WatchPaths = update.WatchPaths
		changed = true
	}
	setString(&settings.AutoscalingGroup, update.AutoscalingGroup)
	if !settings.CronEnabled {
		settings.CronExpression = ""
		settings.CronTimezone = ""
		settings.CronCommand = ""
	}
	return changed
}

func (f *fakeCore) attachVolume(project *fakeProject, volumeID string, diskSize *int64, mountPath string) string {
	if volumeID != "" && project.volumeID != "" && volumeID != project.volumeID {
		return "Project already has a different attached volume"
	}
	if volumeID != "" && project.volumeID == "" {
		volume, ok := f.volumes[volumeID]
		if !ok {
			return "Volume not found"
		}
		if volume.AttachedProjectID != "" {
			return "This volume is already in use. Detach it first."
		}
		volume.AttachedProjectID = project.settings.ID
		project.volumeID = volumeID
	}
	if diskSize != nil && project.volumeID == "" {
		volume := &client.Volume{ID: f.id("vol"), Name: project.settings.Name, Type: "web", Size: *diskSize, AttachedProjectID: project.settings.ID}
		f.volumes[volume.ID] = volume
		project.volumeID = volume.ID
	}
	if diskSize != nil {
		volume := f.volumes[project.volumeID]
		if *diskSize < volume.Size {
			return "You can't shrink this volume."
		}
		volume.Size = *diskSize
	}
	if mountPath != "" {
		project.volumeMount = mountPath
	}
	return ""
}

func applyGroup(group *client.AutoscalingGroup, body client.AutoscalingGroupRequest) {
	group.Name = body.Name
	group.Active = body.Active
	set := func(target *int64, value *int64) {
		if value != nil {
			*target = *value
		}
	}
	set(&group.Replicas, body.Replicas)
	set(&group.MinContainers, body.MinContainers)
	set(&group.MaxContainers, body.MaxContainers)
	set(&group.MaxCPU, body.MaxCPU)
	set(&group.MaxMemory, body.MaxMemory)
}

func applyRule(rule *client.AlertRule, body client.AlertRuleRequest) string {
	if (body.ChannelMode == "specific_channels") != (len(body.ChannelIDs) > 0) {
		return "channel_ids must match channel_mode"
	}
	rule.Name = body.Name
	rule.Metric = body.Metric
	rule.Condition = body.Condition
	rule.Threshold = body.Threshold
	rule.DurationSeconds = body.DurationSeconds
	rule.ChannelMode = body.ChannelMode
	rule.ChannelIDs = body.ChannelIDs
	if body.CooldownSeconds > 0 {
		rule.CooldownSeconds = body.CooldownSeconds
	}
	if body.Enabled != nil {
		rule.Enabled = *body.Enabled
	}
	return ""
}

func applyDrainBody(drain *client.LogDrain, body client.LogDrainRequest) {
	drain.Name = body.Name
	if body.Type != "" {
		drain.Type = body.Type
	}
	if body.URL != "" {
		drain.URL = body.URL
		if !strings.Contains(strings.TrimPrefix(body.URL, "https://"), "/") {
			drain.URL += "/"
		}
	}
	if len(body.Sources) > 0 {
		drain.Sources = body.Sources
	}
	if body.Headers != nil {
		drain.HeaderKeys = slices.Sorted(maps.Keys(body.Headers))
	}
	if body.S3 != nil {
		drain.S3 = &client.DrainS3{StorageBucketID: body.S3.StorageBucketID, Bucket: body.S3.Bucket, Region: body.S3.Region, Endpoint: body.S3.Endpoint, KeyPrefix: body.S3.KeyPrefix}
		if body.S3.StorageBucketID != "" && body.S3.Bucket == "" {
			drain.S3.Bucket = "managed-logs"
			drain.S3.Region = "auto"
			drain.S3.Endpoint = "https://storage.brimble.io"
		}
	}
	drain.Status = "ok"
	drain.StatusReason = ""
	if !body.Enabled {
		drain.Status = "disabled_user"
	}
}

func (f *fakeCore) networkSettings(project *fakeProject, projectID string) *client.NetworkSettings {
	settings, ok := f.networking[projectID]
	if !ok {
		settings = &client.NetworkSettings{
			Cache:         client.NetworkCache{PurgeOnDeploy: true},
			ResponseRules: client.NetworkResponseRules{XFrameOptions: "DENY", XContentTypeOptions: "nosniff", XRobotsTag: "index, follow"},
			Firewall:      client.NetworkFirewall{PathBlocking: true, BrowserIntegrityCheck: true, WordpressProtection: strings.Contains(project.framework, "wordpress")},
		}
		f.networking[projectID] = settings
	}
	return settings
}

func (f *fakeCore) rateLimitSettings(projectID string) *client.RateLimits {
	limits, ok := f.rateLimits[projectID]
	if !ok {
		limits = &client.RateLimits{Enabled: true, Zones: []client.RateLimitZone{}}
		f.rateLimits[projectID] = limits
	}
	return limits
}

func resolveMountPath(mountPath, name string) string {
	resolved := strings.ReplaceAll(mountPath, "//", "/")
	if strings.HasSuffix(resolved, "/") || (filepath.Ext(resolved) == "" && filepath.Ext(name) != "") {
		return strings.TrimSuffix(resolved, "/") + "/" + filepath.Base(name)
	}
	return resolved
}

func maskedFile(file client.ConfigFile) client.ConfigFile {
	if file.Visibility == "secret" {
		file.Content = ""
	}
	return file
}

func (f *fakeCore) detach(project *fakeProject) {
	if volume, ok := f.volumes[project.volumeID]; ok {
		volume.AttachedProjectID = ""
	}
	project.volumeID = ""
	project.volumeMount = ""
}

func valueOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (f *fakeCore) projectView(project *fakeProject) client.Project {
	view := client.Project{
		ID:                         project.settings.ID,
		Name:                       project.settings.Name,
		Status:                     project.status,
		ServiceType:                project.settings.ServiceType,
		EnvironmentID:              project.environmentID,
		Domain:                     "https://" + project.settings.Name + ".brimble.app",
		InternalURL:                project.settings.Name + ".internal:8000",
		VolumeMount:                project.volumeMount,
		Framework:                  project.framework,
		Maintenance:                project.maintenance,
		PreviewDeploymentsEnabled:  project.previews,
		PreviewBranchFilterEnabled: project.branchFilter != "",
		PreviewBranchPattern:       project.branchFilter,
		CrossEnvironmentAccess:     project.crossEnv,
		PasswordEnabled:            project.password != "",
	}
	if volume, ok := f.volumes[project.volumeID]; ok {
		view.Volume = volume
	}
	if project.database == nil {
		return view
	}
	view.TLSEnabled = project.database.tls
	view.PgBouncerEnabled = project.database.pgbouncer
	view.ProvisionProgress = &client.ProvisionProgress{Phase: project.database.phase, Message: "no capacity"}
	if project.database.phase == "ready" {
		ciphertext := "U2FsdGVkX1" + project.settings.ID
		f.ciphertexts[ciphertext] = "postgres://user:pass@" + project.settings.Name + ":5432/app"
		view.ConnectionURI = ciphertext
	}
	return view
}

func (f *fakeCore) createDatabase(w http.ResponseWriter, r *http.Request) {
	var body client.CreateDatabaseRequest
	f.decode(r, &body)
	if f.failSettingsAfterDatabaseCreate {
		f.failSettingsAfterDatabaseCreate = false
		f.failNext["GET /v1/projects/:id/settings"]++
	}
	settings := client.ProjectSettings{ID: f.id("db"), Name: body.Name, ServiceType: "database", Configurations: body.Configurations, StartCommand: valueOf(body.StartCommand)}
	status := "ACTIVE"
	if f.databasePhase != "ready" {
		status = "FAILED"
	}
	f.projects[settings.ID] = &fakeProject{
		environmentID: body.EnvironmentID,
		settings:      settings,
		status:        status,
		database:      &fakeDatabase{tls: body.TLSEnabled, pgbouncer: body.PgBouncerEnabled, phase: f.databasePhase, environments: body.Environments},
	}
	reply(w, http.StatusCreated, "ok", client.CreatedDatabase{ID: settings.ID, Name: body.Name})
}

func (f *fakeCore) bucket(w http.ResponseWriter, id string) (*fakeBucket, bool) {
	bucket, ok := f.buckets[id]
	if !ok {
		reply(w, http.StatusNotFound, "Storage bucket not found", nil)
	}
	return bucket, ok
}
