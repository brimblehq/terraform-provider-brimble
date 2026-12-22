package client

import "encoding/json"

type Compute struct {
	CPU     float64 `json:"cpu"`
	Memory  float64 `json:"memory"`
	Storage float64 `json:"storage"`
	Region  string  `json:"region,omitempty"`
}

type Repository struct {
	Name           string `json:"name"`
	Branch         string `json:"branch"`
	Git            string `json:"git"`
	InstallationID string `json:"installationId,omitempty"`
}

type RegistryCredentials struct {
	Username string `json:"username"`
	Token    string `json:"token"`
}

type CreateProjectRequest struct {
	Name                  string               `json:"name"`
	Type                  string               `json:"type"`
	Git                   string               `json:"git"`
	Framework             string               `json:"framework,omitempty"`
	ServiceType           string               `json:"serviceType"`
	Repo                  Repository           `json:"repo"`
	InstallationID        string               `json:"installationId,omitempty"`
	RegistryCredentials   *RegistryCredentials `json:"registry_credentials,omitempty"`
	Configurations        Compute              `json:"configurations"`
	Environments          []NamedValue         `json:"environments,omitempty"`
	EnvironmentID         string               `json:"environmentId"`
	TeamID                string               `json:"teamId,omitempty"`
	Deploy                bool                 `json:"deploy"`
	RootDirectory         *string              `json:"rootDirectory,omitempty"`
	InstallCommand        *string              `json:"installCommand,omitempty"`
	BuildCommand          *string              `json:"buildCommand,omitempty"`
	OutputDirectory       *string              `json:"outputDirectory,omitempty"`
	StartCommand          *string              `json:"startCommand,omitempty"`
	PreStartCommand       *string              `json:"preStartCommand,omitempty"`
	Dockerfile            *string              `json:"dockerfile,omitempty"`
	WatchPaths            []string             `json:"watchPaths,omitempty"`
	HealthCheckPath       *string              `json:"healthCheckPath,omitempty"`
	VolumeID              string               `json:"volumeId,omitempty"`
	MountPath             string               `json:"mountPath,omitempty"`
	DiskSize              *int64               `json:"diskSize,omitempty"`
	AutoscalingGroup      string               `json:"autoscalingGroup,omitempty"`
	CronEnabled           *bool                `json:"cronEnabled,omitempty"`
	CronExpression        *string              `json:"cronExpression,omitempty"`
	CronTimezone          *string              `json:"cronTimezone,omitempty"`
	CronCommand           *string              `json:"cronCommand,omitempty"`
	CronTimeoutSeconds    *int64               `json:"cronTimeoutSeconds,omitempty"`
	CronRetries           *int64               `json:"cronRetries,omitempty"`
	CronRetryDelaySeconds *int64               `json:"cronRetryDelaySeconds,omitempty"`
	CronRetryBackoff      *string              `json:"cronRetryBackoff,omitempty"`
	CronSkipIfRunning     *bool                `json:"cronSkipIfRunning,omitempty"`
	Public                *bool                `json:"public,omitempty"`
}

type CreatedProject struct {
	ID    string `json:"_id"`
	LogID string `json:"logId"`
}

type ProvisionProgress struct {
	Phase   string `json:"phase"`
	Message string `json:"message"`
}

type Project struct {
	ID                         string             `json:"id"`
	Name                       string             `json:"name"`
	Status                     string             `json:"status"`
	ServiceType                string             `json:"serviceType"`
	EnvironmentID              string             `json:"projectEnvironmentId"`
	Domain                     string             `json:"domain"`
	InternalURL                string             `json:"internalUrl"`
	ConnectionURI              string             `json:"connectionUri"`
	TLSEnabled                 bool               `json:"tlsEnabled"`
	PgBouncerEnabled           bool               `json:"pgbouncerEnabled"`
	ProvisionProgress          *ProvisionProgress `json:"provisionProgress"`
	Volume                     *Volume            `json:"volume"`
	VolumeMount                string             `json:"volumeMount"`
	Framework                  string             `json:"framework"`
	Maintenance                bool               `json:"maintenance"`
	PreviewDeploymentsEnabled  bool               `json:"previewDeploymentsEnabled"`
	PreviewBranchFilterEnabled bool               `json:"previewBranchFilterEnabled"`
	PreviewBranchPattern       string             `json:"previewBranchPattern"`
	CrossEnvironmentAccess     bool               `json:"crossEnvironmentAccess"`
	PasswordEnabled            bool               `json:"passwordEnabled"`
	Repo                       *ProjectRepo       `json:"repo"`
}

type ProjectRepo struct {
	Name           string      `json:"name"`
	Git            string      `json:"git"`
	Branch         string      `json:"branch"`
	InstallationID json.Number `json:"installationId,omitempty"`
}

type ProjectSettings struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	ServiceType           string   `json:"serviceType"`
	Image                 string   `json:"image"`
	Branch                string   `json:"branch"`
	RootDirectory         string   `json:"rootDirectory"`
	InstallCommand        string   `json:"installCommand"`
	BuildCommand          string   `json:"buildCommand"`
	OutputDirectory       string   `json:"outputDirectory"`
	StartCommand          string   `json:"startCommand"`
	PreStartCommand       string   `json:"preStartCommand"`
	Dockerfile            string   `json:"dockerfile"`
	WatchPaths            []string `json:"watchPaths"`
	HealthCheckPath       string   `json:"healthCheckPath"`
	Port                  *int64   `json:"port"`
	Configurations        Compute  `json:"configurations"`
	CronEnabled           bool     `json:"cronEnabled"`
	CronExpression        string   `json:"cronExpression"`
	CronTimezone          string   `json:"cronTimezone"`
	CronCommand           string   `json:"cronCommand"`
	CronTimeoutSeconds    *int64   `json:"cronTimeoutSeconds"`
	CronRetries           int64    `json:"cronRetries"`
	CronRetryDelaySeconds int64    `json:"cronRetryDelaySeconds"`
	CronRetryBackoff      string   `json:"cronRetryBackoff"`
	CronSkipIfRunning     *bool    `json:"cronSkipIfRunning"`
	Public                *bool    `json:"public"`
	HTTP2                 bool     `json:"http2"`
	BuildCacheEnabled     bool     `json:"buildCacheEnabled"`
	BuildHealthCheck      *bool    `json:"buildHealthCheck"`
	AutoscalingGroup      string   `json:"autoscalingGroup"`
	AlertingEnabled       *bool    `json:"alertingEnabled"`
}

type UpdateSettingsRequest struct {
	Name                  *string       `json:"name,omitempty"`
	ServiceType           *string       `json:"serviceType,omitempty"`
	Image                 *string       `json:"image,omitempty"`
	Branch                *string       `json:"branch,omitempty"`
	RootDirectory         *string       `json:"rootDirectory,omitempty"`
	InstallCommand        *string       `json:"installCommand,omitempty"`
	BuildCommand          *string       `json:"buildCommand,omitempty"`
	OutputDirectory       *string       `json:"outputDirectory,omitempty"`
	StartCommand          *string       `json:"startCommand,omitempty"`
	PreStartCommand       *string       `json:"preStartCommand,omitempty"`
	Dockerfile            *string       `json:"dockerfile,omitempty"`
	WatchPaths            []string      `json:"watchPaths,omitzero"`
	HealthCheckPath       *string       `json:"healthCheckPath,omitempty"`
	Port                  *int64        `json:"port,omitempty"`
	Configurations        *Compute      `json:"configurations,omitempty"`
	CronEnabled           *bool         `json:"cronEnabled,omitempty"`
	CronExpression        *string       `json:"cronExpression,omitempty"`
	CronTimezone          *string       `json:"cronTimezone,omitempty"`
	CronCommand           *string       `json:"cronCommand,omitempty"`
	CronTimeoutSeconds    NullableInt64 `json:"cronTimeoutSeconds,omitzero"`
	CronRetries           *int64        `json:"cronRetries,omitempty"`
	CronRetryDelaySeconds *int64        `json:"cronRetryDelaySeconds,omitempty"`
	CronRetryBackoff      *string       `json:"cronRetryBackoff,omitempty"`
	CronSkipIfRunning     *bool         `json:"cronSkipIfRunning,omitempty"`
	Public                *bool         `json:"public,omitempty"`
	HTTP2                 *bool         `json:"http2,omitempty"`
	BuildCacheEnabled     *bool         `json:"buildCacheEnabled,omitempty"`
	BuildHealthCheck      *bool         `json:"buildHealthCheck,omitempty"`
	VolumeID              *string       `json:"volumeId,omitempty"`
	MountPath             *string       `json:"mountPath,omitempty"`
	DiskSize              *int64        `json:"diskSize,omitempty"`
	AutoscalingGroup      *string       `json:"autoscalingGroup,omitempty"`
	Deploy                bool          `json:"deploy"`
}

type SettingsUpdate struct {
	Settings ProjectSettings `json:"settings"`
	Deployed bool            `json:"deployed"`
	LogID    string          `json:"logId"`
}

type DeployLog struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type DeployLogList struct {
	Logs []DeployLog `json:"logs"`
}

type DatabaseEnvDefinition struct {
	Value string `json:"value"`
	Type  string `json:"type"`
}

type DatabaseImage struct {
	ID      string                  `json:"_id"`
	Name    string                  `json:"name"`
	Version string                  `json:"version"`
	Envs    []DatabaseEnvDefinition `json:"envs"`
}

type NamedValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type CreateDatabaseRequest struct {
	Name             string       `json:"name"`
	DBImage          string       `json:"dbImage"`
	Environments     []NamedValue `json:"environments"`
	Configurations   Compute      `json:"configurations"`
	EnvironmentID    string       `json:"environmentId"`
	TeamID           string       `json:"teamId,omitempty"`
	TLSEnabled       bool         `json:"tlsEnabled"`
	PgBouncerEnabled bool         `json:"pgbouncerEnabled"`
	WhitelistedIPs   []string     `json:"whitelistedIps,omitempty"`
	StartCommand     *string      `json:"startCommand,omitempty"`
}

type CreatedDatabase struct {
	ID string `json:"id"`
}

type DatabaseCompute struct {
	CPU      float64 `json:"cpu"`
	Memory   float64 `json:"memory"`
	DiskSize float64 `json:"diskSize"`
}

type UpdateDatabaseRequest struct {
	Name           string          `json:"name"`
	Configurations DatabaseCompute `json:"configurations"`
	Password       *string         `json:"password,omitempty"`
	StartCommand   *string         `json:"startCommand,omitempty"`
	WhitelistedIPs []string        `json:"whitelistedIps"`
}

type projectRef struct {
	ProjectID string `json:"projectId"`
}

type StorageCorsRule struct {
	AllowedOrigins []string `json:"allowedOrigins"`
	AllowedMethods []string `json:"allowedMethods"`
	AllowedHeaders []string `json:"allowedHeaders,omitempty"`
	ExposeHeaders  []string `json:"exposeHeaders,omitempty"`
	MaxAgeSeconds  *int64   `json:"maxAgeSeconds,omitempty"`
}

type StorageLifecycleRule struct {
	ID             string `json:"id,omitempty"`
	Prefix         string `json:"prefix,omitempty"`
	ExpirationDays int64  `json:"expirationDays"`
}

type CreateBucketRequest struct {
	Name           string                 `json:"name"`
	Region         string                 `json:"region"`
	EnvironmentID  string                 `json:"environmentId"`
	ProjectID      string                 `json:"projectId,omitempty"`
	TeamID         string                 `json:"teamId,omitempty"`
	IsPublic       bool                   `json:"isPublic"`
	CorsRules      []StorageCorsRule      `json:"corsRules,omitempty"`
	LifecycleRules []StorageLifecycleRule `json:"lifecycleRules,omitempty"`
}

type UpdateBucketRequest struct {
	IsPublic       bool                   `json:"isPublic"`
	CorsRules      []StorageCorsRule      `json:"corsRules"`
	LifecycleRules []StorageLifecycleRule `json:"lifecycleRules"`
}

type Bucket struct {
	ID             string                 `json:"_id"`
	Name           string                 `json:"name"`
	BucketName     string                 `json:"bucket_name"`
	ProjectID      string                 `json:"project"`
	EnvironmentID  string                 `json:"project_environment"`
	Region         string                 `json:"region"`
	IsPublic       bool                   `json:"is_public"`
	URL            string                 `json:"url"`
	CorsRules      []StorageCorsRule      `json:"cors_rules"`
	LifecycleRules []StorageLifecycleRule `json:"lifecycle_rules"`
}

type CreatedCredential struct {
	ID              string `json:"id"`
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
	Region          string `json:"region"`
	Endpoint        string `json:"endpoint"`
}

type Credential struct {
	ID          string `json:"_id"`
	AccessKeyID string `json:"access_key_id"`
	Role        string `json:"role"`
}

type Env struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Value       string `json:"value"`
	Environment string `json:"environment"`
}

type EnvList struct {
	Envs []Env `json:"envs"`
}

type createEnvsRequest struct {
	Environments []NamedValue `json:"environments"`
}

type updateEnvRequest struct {
	Environment NamedValue `json:"environment"`
}

type CreateDomainRequest struct {
	Name   string `json:"name"`
	TeamID string `json:"teamId,omitempty"`
}

type CreatedDomain struct {
	ID   string `json:"_id"`
	Name string `json:"name"`
}

type DNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type DomainSettings struct {
	Records []DNSRecord `json:"records"`
}

type DomainProject struct {
	ID string `json:"id"`
}

type Domain struct {
	ID       string         `json:"id"`
	Project  *DomainProject `json:"project"`
	Settings DomainSettings `json:"settings"`
}

type Environment struct {
	ID          string `json:"_id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	InheritFrom string `json:"inherit_from"`
	IsDefault   bool   `json:"isDefault"`
}

type EnvironmentRequest struct {
	Name        string  `json:"name"`
	InheritFrom *string `json:"inheritFrom"`
	TeamID      string  `json:"teamId,omitempty"`
}

type Region struct {
	ID        string `json:"_id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Country   string `json:"country"`
	Available bool   `json:"available"`
}

type RegionProvider struct {
	Regions []Region `json:"regions"`
}

type RegionCatalog struct {
	Providers []RegionProvider `json:"providers"`
}

type StorageRegion struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	PublicAccess bool   `json:"publicAccess"`
}

type StorageRegionList struct {
	Regions []StorageRegion `json:"regions"`
}

type decryptRequest struct {
	Environments []NamedValue `json:"environments"`
}

// NullableInt64 is sent as null when Value is nil, and left out of the request when Set is false.
type NullableInt64 struct {
	Set   bool
	Value *int64
}

func (n NullableInt64) IsZero() bool { return !n.Set }

func (n NullableInt64) MarshalJSON() ([]byte, error) {
	if n.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*n.Value)
}

func (n *NullableInt64) UnmarshalJSON(data []byte) error {
	n.Set = true
	return json.Unmarshal(data, &n.Value)
}
