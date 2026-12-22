package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	deployTimeout     = 30 * time.Minute
	defaultCPU        = 0.2
	defaultMemory     = 0.5
	defaultStorage    = 0.5
	defaultType       = "web"
	webServiceType    = "web-service"
	staticType        = "static"
	gitDocker         = "DOCKER"
	dockerFramework   = "docker"
	portEnv           = "PORT"
	minDiskSize       = 10
	minPasswordLength = 6
	maxDiskSize       = 150
)

var mountPathPattern = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)

type serviceResource struct {
	client *client.Client
}

type repositoryModel struct {
	Git            types.String `tfsdk:"git"`
	Name           types.String `tfsdk:"name"`
	Branch         types.String `tfsdk:"branch"`
	InstallationID types.String `tfsdk:"installation_id"`
}

type registryCredentialsModel struct {
	Username types.String `tfsdk:"username"`
	Token    types.String `tfsdk:"token"`
}

type serviceVolumeModel struct {
	ID        types.String `tfsdk:"id"`
	MountPath types.String `tfsdk:"mount_path"`
}

type persistentDiskModel struct {
	Size      types.Int64  `tfsdk:"size"`
	MountPath types.String `tfsdk:"mount_path"`
}

const (
	defaultCronRetries           int64 = 0
	defaultCronRetryDelaySeconds int64 = 30
	defaultCronRetryBackoff            = "fixed"
)

type cronModel struct {
	Expression types.String `tfsdk:"expression"`
	Timezone   types.String `tfsdk:"timezone"`
	Command    types.String `tfsdk:"command"`

	TimeoutSeconds    types.Int64  `tfsdk:"timeout_seconds"`
	Retries           types.Int64  `tfsdk:"retries"`
	RetryDelaySeconds types.Int64  `tfsdk:"retry_delay_seconds"`
	RetryBackoff      types.String `tfsdk:"retry_backoff"`
	SkipIfRunning     types.Bool   `tfsdk:"skip_if_running"`
}

type serviceModel struct {
	ID                  types.String              `tfsdk:"id"`
	Name                types.String              `tfsdk:"name"`
	EnvironmentID       types.String              `tfsdk:"environment_id"`
	Region              types.String              `tfsdk:"region"`
	Type                types.String              `tfsdk:"type"`
	Image               types.String              `tfsdk:"image"`
	RegistryCredentials *registryCredentialsModel `tfsdk:"registry_credentials"`
	Repository          *repositoryModel          `tfsdk:"repository"`
	CPU                 types.Float64             `tfsdk:"cpu"`
	Memory              types.Float64             `tfsdk:"memory"`
	Disk                types.Float64             `tfsdk:"disk"`
	Port                types.Int64               `tfsdk:"port"`
	RootDirectory       types.String              `tfsdk:"root_directory"`
	InstallCommand      types.String              `tfsdk:"install_command"`
	BuildCommand        types.String              `tfsdk:"build_command"`
	OutputDirectory     types.String              `tfsdk:"output_directory"`
	StartCommand        types.String              `tfsdk:"start_command"`
	PreStartCommand     types.String              `tfsdk:"pre_start_command"`
	Dockerfile          types.String              `tfsdk:"dockerfile"`
	WatchPaths          types.List                `tfsdk:"watch_paths"`
	HealthCheckPath     types.String              `tfsdk:"health_check_path"`
	Cron                *cronModel                `tfsdk:"cron"`
	Public              types.Bool                `tfsdk:"public"`
	HTTP2               types.Bool                `tfsdk:"http2"`
	BuildCache          types.Bool                `tfsdk:"build_cache"`
	BuildHealthCheck    types.Bool                `tfsdk:"build_health_check"`
	DeployOnChange      types.Bool                `tfsdk:"deploy_on_change"`
	Volume              *serviceVolumeModel       `tfsdk:"volume"`
	PersistentDisk      *persistentDiskModel      `tfsdk:"persistent_disk"`
	AutoscalingGroupID  types.String              `tfsdk:"autoscaling_group_id"`
	AlertingEnabled     types.Bool                `tfsdk:"alerting_enabled"`
	Maintenance         types.Bool                `tfsdk:"maintenance"`
	PreviewDeployments  types.Bool                `tfsdk:"preview_deployments"`
	PreviewBranches     types.String              `tfsdk:"preview_branch_pattern"`
	CrossEnvironment    types.Bool                `tfsdk:"cross_environment_access"`
	Password            types.String              `tfsdk:"password"`
	PasswordProtected   types.Bool                `tfsdk:"password_protected"`
	Domain              types.String              `tfsdk:"domain"`
	InternalURL         types.String              `tfsdk:"internal_url"`
	Status              types.String              `tfsdk:"status"`
}

func newServiceResource() resource.Resource {
	return &serviceResource{}
}

var (
	serviceTypes = []string{defaultType, "worker", staticType, "mcp"}
	gitProviders = []string{"GITHUB", "GITLAB", "BITBUCKET", "ORIGIN"}
)

func coreServiceType(name string) string {
	if name == defaultType {
		return webServiceType
	}
	return name
}

func serviceTypeName(coreType string) string {
	if coreType == webServiceType {
		return defaultType
	}
	return coreType
}

func (r *serviceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service"
}

func optionalComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   description,
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func optionalComputedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Description:   description,
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

func optionalComputedFloat(description string) schema.Float64Attribute {
	return schema.Float64Attribute{
		Description:   description,
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.Float64{float64planmodifier.UseStateForUnknown()},
	}
}

func (r *serviceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "A web service, worker, static site or MCP server, deployed from a Docker image or a git repository.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name":           schema.StringAttribute{Description: "Name of the service.", Required: true},
			"environment_id": schema.StringAttribute{Description: "ID of the environment the service belongs to. Changing it replaces the service.", Required: true, PlanModifiers: replace},
			"region":         schema.StringAttribute{Description: "ID of the region the service runs in.", Required: true},
			"type": schema.StringAttribute{
				Description: "One of web, worker, static or mcp.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(defaultType),
			},
			"image": schema.StringAttribute{
				Description:   "Docker image to run, such as nginx:1.27. Set this or repository, not both. Switching between them replaces the service.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(sourceSwitched, "Switching between an image and a repository replaces the service.", "Switching between an image and a repository replaces the service.")},
			},
			"registry_credentials": schema.SingleNestedAttribute{
				Description: "Credentials for a private registry. Changing them replaces the service.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"username": schema.StringAttribute{Description: "Registry username.", Required: true},
					"token":    schema.StringAttribute{Description: "Registry token or password.", Required: true, Sensitive: true},
				},
				PlanModifiers: []planmodifier.Object{objectplanmodifier.RequiresReplace()},
			},
			"repository": schema.SingleNestedAttribute{
				Description: "Git repository to build. Set this or image, not both.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"git":             schema.StringAttribute{Description: "GITHUB, GITLAB, BITBUCKET or ORIGIN. Changing it replaces the service.", Required: true, PlanModifiers: replace},
					"name":            schema.StringAttribute{Description: "Repository, such as acme/api. Changing it replaces the service.", Required: true, PlanModifiers: replace},
					"branch":          schema.StringAttribute{Description: "Branch to deploy.", Required: true},
					"installation_id": schema.StringAttribute{Description: "Git app installation ID, needed for GitHub and Origin.", Optional: true, PlanModifiers: replace},
				},
			},
			"cpu":    optionalComputedFloat("vCPUs."),
			"memory": optionalComputedFloat("Memory in GB."),
			"disk":   optionalComputedFloat("Ephemeral disk in GB."),
			"port": schema.Int64Attribute{
				Description:   "Port the app listens on, stored as the PORT environment variable. Leaving it out keeps the current port.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"root_directory":    optionalComputedString("Folder of the repository to build."),
			"install_command":   optionalComputedString("Install command."),
			"build_command":     optionalComputedString("Build command."),
			"output_directory":  optionalComputedString("Build output folder, for static sites."),
			"start_command":     optionalComputedString("Command that starts the service."),
			"pre_start_command": optionalComputedString("Command run before each start, such as migrations."),
			"dockerfile":        optionalComputedString("Dockerfile name, when building with Docker."),
			"health_check_path": optionalComputedString("Path Brimble requests to check the service is healthy."),
			"watch_paths": schema.ListAttribute{
				Description:   "Paths that trigger a deploy when they change on push.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"cron": schema.SingleNestedAttribute{
				Description: "Run the service on a schedule instead of continuously.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"expression": schema.StringAttribute{Description: "Cron expression, 5 or 6 fields.", Required: true},
					"timezone":   schema.StringAttribute{Description: "IANA timezone the expression runs in, such as UTC.", Required: true},
					"command":    schema.StringAttribute{Description: "Command to run on each tick. Required for web services; workers run their start command when left out.", Optional: true},
					"timeout_seconds": schema.Int64Attribute{
						Description: "Stop a run after this many seconds, from 1 to 86400. When left out, a worker run is stopped just before the next one is due and a web service run has no limit.",
						Optional:    true,
					},
					"retries": schema.Int64Attribute{
						Description: "Times to retry a run that fails, from 0 to 10. A web service cron also retries a run that times out. Default 0.",
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(defaultCronRetries),
					},
					"retry_delay_seconds": schema.Int64Attribute{
						Description: "Seconds to wait before the first retry, from 1 to 3600. Default 30.",
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(defaultCronRetryDelaySeconds),
					},
					"retry_backoff": schema.StringAttribute{
						Description: "`fixed` waits the same delay before every retry. `exponential` doubles it each time, up to one hour. Default `fixed`.",
						Optional:    true,
						Computed:    true,
						Default:     stringdefault.StaticString(defaultCronRetryBackoff),
					},
					"skip_if_running": schema.BoolAttribute{
						Description: "Skip a scheduled run while the previous one is still running. A run includes its retries. Default true.",
						Optional:    true,
						Computed:    true,
						Default:     booldefault.StaticBool(true),
					},
				},
			},
			"public":             optionalComputedBool("Accept traffic from the internet."),
			"http2":              optionalComputedBool("Talk to the app over HTTP/2 (h2c)."),
			"build_cache":        optionalComputedBool("Cache builds between deploys."),
			"build_health_check": optionalComputedBool("Require a new deploy to pass health checks before it goes live."),
			"deploy_on_change": schema.BoolAttribute{
				Description: "Deploy when a change needs a new deployment. When false, changes are saved and apply on the next deploy.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"volume": schema.SingleNestedAttribute{
				Description: "Attach a brimble_volume. Changes deploy the service. To swap volumes, remove the block and apply first.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"id":         schema.StringAttribute{Description: "ID of the volume, in the service's region.", Required: true},
					"mount_path": schema.StringAttribute{Description: "Absolute path to mount it at.", Required: true},
				},
			},
			"persistent_disk": schema.SingleNestedAttribute{
				Description: "A volume Brimble creates for this service. It can grow, not shrink. Changes deploy the service.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"size":       schema.Int64Attribute{Description: "Size in GB, 10 to 150.", Required: true},
					"mount_path": schema.StringAttribute{Description: "Absolute path to mount it at.", Required: true},
				},
			},
			"alerting_enabled":    optionalComputedBool("Send this service's alert rule notifications."),
			"maintenance":         optionalComputedBool("Show a maintenance page instead of the service. Needs a paid plan, also to turn off."),
			"preview_deployments": optionalComputedBool("Deploy a preview for each pull request."),
			"preview_branch_pattern": schema.StringAttribute{
				Description: "Regular expression of the branches that get previews. Leave out to preview every branch.",
				Optional:    true,
			},
			"cross_environment_access": optionalComputedBool("Let services in other environments reach this one on the private network. Not for static sites."),
			"password": schema.StringAttribute{
				Description: "Password visitors must enter, at least 6 characters. Brimble doesn't return it, so only turning protection off outside Terraform is detected. Remove it to turn protection off. Needs a plan with password protection.",
				Optional:    true,
				Sensitive:   true,
			},
			"password_protected":   schema.BoolAttribute{Description: "Whether visitors need a password.", Computed: true},
			"autoscaling_group_id": schema.StringAttribute{Description: "ID of a brimble_autoscaling_group to scale the service with.", Optional: true},
			"domain":               schema.StringAttribute{Description: "Public URL of the service.", Computed: true},
			"internal_url":         schema.StringAttribute{Description: "Address on Brimble's private network.", Computed: true},
			"status":               schema.StringAttribute{Description: "Current status, such as ACTIVE.", Computed: true},
		},
	}
}

func sourceSwitched(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = req.StateValue.IsNull() != req.PlanValue.IsNull()
}

func (r *serviceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config serviceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	hasImage := !config.Image.IsNull()
	hasRepository := config.Repository != nil
	if hasImage == hasRepository {
		resp.Diagnostics.AddAttributeError(path.Root("image"), "Choose one source", "Set either image or repository.")
	}
	if config.Repository != nil && !config.Repository.Git.IsUnknown() && !slices.Contains(gitProviders, config.Repository.Git.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("repository").AtName("git"), "Unknown git provider", "git must be one of "+strings.Join(gitProviders, ", ")+".")
	}
	if config.RegistryCredentials != nil && !hasImage {
		resp.Diagnostics.AddAttributeError(path.Root("registry_credentials"), "Registry credentials need an image", "registry_credentials only applies to image services.")
	}
	if config.Volume != nil && config.PersistentDisk != nil {
		resp.Diagnostics.AddAttributeError(path.Root("persistent_disk"), "Choose one volume", "Set either volume or persistent_disk.")
	}
	if config.Volume != nil {
		validateMountPath(config.Volume.MountPath, path.Root("volume").AtName("mount_path"), resp)
	}
	if config.PersistentDisk != nil {
		validateMountPath(config.PersistentDisk.MountPath, path.Root("persistent_disk").AtName("mount_path"), resp)
		if size := config.PersistentDisk.Size.ValueInt64(); !config.PersistentDisk.Size.IsUnknown() && (size < minDiskSize || size > maxDiskSize) {
			resp.Diagnostics.AddAttributeError(path.Root("persistent_disk").AtName("size"), "Invalid disk size", fmt.Sprintf("size must be between %d and %d GB.", minDiskSize, maxDiskSize))
		}
	}
	if !config.Password.IsNull() && !config.Password.IsUnknown() && len(config.Password.ValueString()) < minPasswordLength {
		resp.Diagnostics.AddAttributeError(path.Root("password"), "Password too short", fmt.Sprintf("password must be at least %d characters.", minPasswordLength))
	}
	if config.Type.IsNull() || config.Type.IsUnknown() {
		return
	}
	if config.Type.ValueString() == staticType && config.CrossEnvironment.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("cross_environment_access"), "Static sites have no private address", "cross_environment_access only applies to services that run.")
	}
	if !slices.Contains(serviceTypes, config.Type.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Unknown service type", "type must be one of "+strings.Join(serviceTypes, ", ")+".")
	}
}

func validateMountPath(value types.String, at path.Path, resp *resource.ValidateConfigResponse) {
	if value.IsUnknown() || mountPathPattern.MatchString(value.ValueString()) {
		return
	}
	resp.Diagnostics.AddAttributeError(at, "Invalid mount path", "Use an absolute path other than /, made of letters, digits, '.', '_', '-' and '/'.")
}

func (r *serviceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	switch {
	case state.Volume != nil && plan.PersistentDisk != nil, state.PersistentDisk != nil && plan.Volume != nil:
		resp.Diagnostics.AddAttributeError(path.Root("volume"), "Detach the current volume first", "Remove the volume or persistent_disk block and apply, then add the new one.")
	case state.Volume != nil && plan.Volume != nil && !plan.Volume.ID.IsUnknown() && !plan.Volume.ID.Equal(state.Volume.ID):
		resp.Diagnostics.AddAttributeError(path.Root("volume").AtName("id"), "Detach the current volume first", "Remove the volume block and apply, then add the new one.")
	case state.PersistentDisk != nil && plan.PersistentDisk != nil && !plan.PersistentDisk.Size.IsUnknown() && plan.PersistentDisk.Size.ValueInt64() < state.PersistentDisk.Size.ValueInt64():
		resp.Diagnostics.AddAttributeError(path.Root("persistent_disk").AtName("size"), "Disks can't shrink", fmt.Sprintf("The disk is %d GB. Choose that size or more.", state.PersistentDisk.Size.ValueInt64()))
	}
}

func (r *serviceResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *serviceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateProject(ctx, createProjectRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create service", err.Error())
		return
	}
	plan.ID = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	if err := r.client.ClaimProject(ctx, created.ID); err != nil {
		resp.Diagnostics.AddError("Unable to hand the service to IaC", err.Error())
		return
	}
	if err := r.waitForDeploy(ctx, created.ID, created.LogID); err != nil {
		resp.Diagnostics.AddError("Service deploy failed", err.Error())
		return
	}
	resp.Diagnostics.Append(r.applySwitches(ctx, created.ID, plan, switchDefaults())...)
	if resp.Diagnostics.HasError() {
		return
	}

	requested := plan.Type.ValueString()
	if err := r.refresh(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Unable to read service", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if plan.Type.ValueString() != requested {
		resp.Diagnostics.AddError("Service type changed by your plan", fmt.Sprintf("Brimble created the service as %s, not %s. Your current plan doesn't include %s services.", plan.Type.ValueString(), requested, requested))
	}
}

func (r *serviceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.refresh(ctx, &state)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read service", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *serviceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.UpdateSettings(ctx, state.ID.ValueString(), settingsUpdate(plan, state))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update service", err.Error())
		return
	}
	if result.Deployed {
		if err := r.waitForDeploy(ctx, state.ID.ValueString(), result.LogID); err != nil {
			resp.Diagnostics.AddError("Service deploy failed", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(r.applySwitches(ctx, state.ID.ValueString(), plan, state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if volumeRemoved(plan, state) {
		if err := r.client.DetachVolume(ctx, state.ID.ValueString()); err != nil {
			resp.Diagnostics.AddError("Unable to detach the volume", err.Error())
			return
		}
	}
	if err := r.refresh(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Unable to read service", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *serviceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteProject(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete service", err.Error())
	}
}

func (r *serviceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, err := resolveProject(ctx, r.client, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the service", err.Error())
		return
	}
	if err := r.client.ClaimProject(ctx, project.ID); err != nil {
		resp.Diagnostics.AddError("Unable to hand the service to IaC", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), project.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("deploy_on_change"), true)...)
}

func (r *serviceResource) waitForDeploy(ctx context.Context, projectID, logID string) error {
	if logID == "" {
		return nil
	}
	waitCtx, cancel := context.WithTimeout(ctx, deployTimeout)
	defer cancel()
	return r.client.WaitForDeploy(waitCtx, projectID, logID)
}

func (r *serviceResource) refresh(ctx context.Context, model *serviceModel) error {
	project, err := r.client.GetProject(ctx, model.ID.ValueString())
	if err != nil {
		return err
	}
	settings, err := r.client.GetSettings(ctx, model.ID.ValueString())
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}

	model.Name = types.StringValue(settings.Name)
	model.EnvironmentID = types.StringValue(project.EnvironmentID)
	model.Region = types.StringValue(settings.Configurations.Region)
	model.Type = types.StringValue(serviceTypeName(settings.ServiceType))
	model.CPU = types.Float64Value(settings.Configurations.CPU)
	model.Memory = types.Float64Value(settings.Configurations.Memory)
	model.Disk = types.Float64Value(settings.Configurations.Storage)
	model.Port = types.Int64PointerValue(settings.Port)
	model.RootDirectory = types.StringValue(settings.RootDirectory)
	model.InstallCommand = types.StringValue(settings.InstallCommand)
	model.BuildCommand = types.StringValue(settings.BuildCommand)
	model.OutputDirectory = types.StringValue(settings.OutputDirectory)
	model.StartCommand = types.StringValue(settings.StartCommand)
	model.PreStartCommand = types.StringValue(settings.PreStartCommand)
	model.Dockerfile = types.StringValue(settings.Dockerfile)
	model.HealthCheckPath = types.StringValue(settings.HealthCheckPath)
	model.HTTP2 = types.BoolValue(settings.HTTP2)
	model.BuildCache = types.BoolValue(settings.BuildCacheEnabled)
	model.Public = types.BoolValue(settings.Public == nil || *settings.Public)
	model.BuildHealthCheck = types.BoolValue(settings.BuildHealthCheck == nil || *settings.BuildHealthCheck)
	model.Domain = types.StringValue(project.Domain)
	model.InternalURL = types.StringValue(project.InternalURL)
	model.Status = types.StringValue(project.Status)

	model.WatchPaths = stringListValue(settings.WatchPaths)
	model.AutoscalingGroupID = optionalString(settings.AutoscalingGroup)
	model.AlertingEnabled = types.BoolValue(settings.AlertingEnabled == nil || *settings.AlertingEnabled)
	applyAttachedVolume(model, project)
	model.Maintenance = types.BoolValue(project.Maintenance)
	model.PreviewDeployments = types.BoolValue(project.PreviewDeploymentsEnabled)
	model.CrossEnvironment = types.BoolValue(project.CrossEnvironmentAccess)
	model.PreviewBranches = types.StringNull()
	if project.PreviewBranchFilterEnabled {
		model.PreviewBranches = optionalString(project.PreviewBranchPattern)
	}
	model.PasswordProtected = types.BoolValue(project.PasswordEnabled)
	if !project.PasswordEnabled {
		model.Password = types.StringNull()
	}

	if settings.Image != "" {
		model.Image = types.StringValue(settings.Image)
	}
	if model.Repository == nil && project.Repo != nil && project.Repo.Git != gitDocker {
		model.Repository = &repositoryModel{
			Git:            types.StringValue(project.Repo.Git),
			Name:           types.StringValue(project.Repo.Name),
			InstallationID: optionalString(project.Repo.InstallationID.String()),
		}
	}
	if model.Repository != nil {
		model.Repository.Branch = types.StringValue(settings.Branch)
	}
	model.Cron = nil
	if settings.CronEnabled {
		model.Cron = &cronModel{
			Expression: types.StringValue(settings.CronExpression),
			Timezone:   types.StringValue(settings.CronTimezone),
			Command:    optionalString(settings.CronCommand),

			TimeoutSeconds:    types.Int64PointerValue(settings.CronTimeoutSeconds),
			Retries:           types.Int64Value(settings.CronRetries),
			RetryDelaySeconds: types.Int64Value(cronRetryDelaySeconds(settings)),
			RetryBackoff:      types.StringValue(cronRetryBackoff(settings)),
			SkipIfRunning:     types.BoolValue(cronSkipIfRunning(settings)),
		}
	}
	return nil
}

func switchDefaults() serviceModel {
	return serviceModel{
		AlertingEnabled:    types.BoolValue(true),
		Maintenance:        types.BoolValue(false),
		PreviewDeployments: types.BoolValue(false),
		CrossEnvironment:   types.BoolValue(false),
		PreviewBranches:    types.StringNull(),
		Password:           types.StringNull(),
	}
}

func (r *serviceResource) applySwitches(ctx context.Context, projectID string, plan, state serviceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if on := changedBool(plan.AlertingEnabled, state.AlertingEnabled); on != nil {
		if err := r.client.SetAlerting(ctx, projectID, *on); err != nil {
			diags.AddError("Unable to change alerting", err.Error())
			return diags
		}
	}
	if on := changedBool(plan.Maintenance, state.Maintenance); on != nil {
		if err := r.client.SetMaintenance(ctx, projectID, *on); err != nil {
			diags.AddError("Unable to change maintenance mode", err.Error())
			return diags
		}
	}
	if on := changedBool(plan.PreviewDeployments, state.PreviewDeployments); on != nil {
		if err := r.client.SetPreviewDeployments(ctx, projectID, *on); err != nil {
			diags.AddError("Unable to change preview deployments", err.Error())
			return diags
		}
	}
	if !plan.PreviewBranches.Equal(state.PreviewBranches) {
		if err := r.client.SetPreviewBranchFilter(ctx, projectID, plan.PreviewBranches.ValueString()); err != nil {
			diags.AddError("Unable to change the preview branch filter", err.Error())
			return diags
		}
	}
	if on := changedBool(plan.CrossEnvironment, state.CrossEnvironment); on != nil {
		if err := r.client.SetCrossEnvironmentAccess(ctx, projectID, *on); err != nil {
			diags.AddError("Unable to change cross-environment access", err.Error())
			return diags
		}
	}
	if !plan.Password.Equal(state.Password) {
		if err := r.client.SetPasswordProtection(ctx, projectID, plan.Password.ValueString()); err != nil {
			diags.AddError("Unable to change password protection", err.Error())
		}
	}
	return diags
}

func applyAttachedVolume(model *serviceModel, project client.Project) {
	if project.Volume == nil {
		model.Volume = nil
		model.PersistentDisk = nil
		return
	}
	mountPath := types.StringValue(project.VolumeMount)
	if model.Volume != nil {
		model.Volume = &serviceVolumeModel{ID: types.StringValue(project.Volume.ID), MountPath: mountPath}
		return
	}
	model.PersistentDisk = &persistentDiskModel{Size: types.Int64Value(project.Volume.Size), MountPath: mountPath}
}

func volumeRemoved(plan, state serviceModel) bool {
	return plan.Volume == nil && plan.PersistentDisk == nil && (state.Volume != nil || state.PersistentDisk != nil)
}

func imageTag(image string) string {
	name := image[strings.LastIndex(image, "/")+1:]
	if at := strings.Index(name, "@"); at >= 0 {
		return name[at+1:]
	}
	if colon := strings.LastIndex(name, ":"); colon >= 0 {
		return name[colon+1:]
	}
	return "latest"
}

func floatOr(value types.Float64, fallback float64) float64 {
	if value.IsUnknown() {
		return fallback
	}
	return value.ValueFloat64()
}

func cronRetryDelaySeconds(settings client.ProjectSettings) int64 {
	if settings.CronRetryDelaySeconds > 0 {
		return settings.CronRetryDelaySeconds
	}
	return defaultCronRetryDelaySeconds
}

func cronRetryBackoff(settings client.ProjectSettings) string {
	if settings.CronRetryBackoff != "" {
		return settings.CronRetryBackoff
	}
	return defaultCronRetryBackoff
}

func cronSkipIfRunning(settings client.ProjectSettings) bool {
	if settings.CronSkipIfRunning == nil {
		return true
	}
	return *settings.CronSkipIfRunning
}

func knownString(value types.String) *string {
	if value.IsUnknown() {
		return nil
	}
	return value.ValueStringPointer()
}

func stringList(value types.List) []string {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	items := make([]string, 0, len(value.Elements()))
	for _, element := range value.Elements() {
		items = append(items, element.(types.String).ValueString())
	}
	return items
}

func createProjectRequest(plan serviceModel) client.CreateProjectRequest {
	req := client.CreateProjectRequest{
		Name:          plan.Name.ValueString(),
		Type:          "import",
		ServiceType:   coreServiceType(plan.Type.ValueString()),
		EnvironmentID: plan.EnvironmentID.ValueString(),
		Deploy:        true,
		Configurations: client.Compute{
			CPU:     floatOr(plan.CPU, defaultCPU),
			Memory:  floatOr(plan.Memory, defaultMemory),
			Storage: floatOr(plan.Disk, defaultStorage),
			Region:  plan.Region.ValueString(),
		},
		RootDirectory:   knownString(plan.RootDirectory),
		InstallCommand:  knownString(plan.InstallCommand),
		BuildCommand:    knownString(plan.BuildCommand),
		OutputDirectory: knownString(plan.OutputDirectory),
		StartCommand:    knownString(plan.StartCommand),
		PreStartCommand: knownString(plan.PreStartCommand),
		Dockerfile:      knownString(plan.Dockerfile),
		HealthCheckPath: knownString(plan.HealthCheckPath),
		WatchPaths:      stringList(plan.WatchPaths),
	}
	if !plan.Public.IsUnknown() {
		req.Public = plan.Public.ValueBoolPointer()
	}
	if plan.Volume != nil {
		req.VolumeID = plan.Volume.ID.ValueString()
		req.MountPath = plan.Volume.MountPath.ValueString()
	}
	if plan.PersistentDisk != nil {
		req.DiskSize = plan.PersistentDisk.Size.ValueInt64Pointer()
		req.MountPath = plan.PersistentDisk.MountPath.ValueString()
	}
	req.AutoscalingGroup = plan.AutoscalingGroupID.ValueString()
	if !plan.Port.IsUnknown() && !plan.Port.IsNull() {
		req.Environments = []client.NamedValue{{Name: portEnv, Value: strconv.FormatInt(plan.Port.ValueInt64(), 10)}}
	}
	if plan.Cron != nil {
		enabled := true
		req.CronEnabled = &enabled
		req.CronExpression = plan.Cron.Expression.ValueStringPointer()
		req.CronTimezone = plan.Cron.Timezone.ValueStringPointer()
		req.CronCommand = knownString(plan.Cron.Command)
		req.CronTimeoutSeconds = plan.Cron.TimeoutSeconds.ValueInt64Pointer()
		req.CronRetries = plan.Cron.Retries.ValueInt64Pointer()
		req.CronRetryDelaySeconds = plan.Cron.RetryDelaySeconds.ValueInt64Pointer()
		req.CronRetryBackoff = plan.Cron.RetryBackoff.ValueStringPointer()
		req.CronSkipIfRunning = plan.Cron.SkipIfRunning.ValueBoolPointer()
	}
	if plan.Repository != nil {
		git := plan.Repository.Git.ValueString()
		req.Git = git
		req.InstallationID = plan.Repository.InstallationID.ValueString()
		req.Repo = client.Repository{Name: plan.Repository.Name.ValueString(), Branch: plan.Repository.Branch.ValueString(), Git: git, InstallationID: req.InstallationID}
		return req
	}
	image := plan.Image.ValueString()
	req.Git = gitDocker
	req.Framework = dockerFramework
	req.Repo = client.Repository{Name: image, Branch: imageTag(image), Git: gitDocker}
	if plan.RegistryCredentials != nil {
		req.RegistryCredentials = &client.RegistryCredentials{Username: plan.RegistryCredentials.Username.ValueString(), Token: plan.RegistryCredentials.Token.ValueString()}
	}
	return req
}

func changedString(plan, state types.String) *string {
	if plan.Equal(state) {
		return nil
	}
	return plan.ValueStringPointer()
}

func changedBool(plan, state types.Bool) *bool {
	if plan.IsUnknown() || plan.Equal(state) {
		return nil
	}
	return plan.ValueBoolPointer()
}

func settingsUpdate(plan, state serviceModel) client.UpdateSettingsRequest {
	update := client.UpdateSettingsRequest{
		Name:              changedString(plan.Name, state.Name),
		Image:             changedString(plan.Image, state.Image),
		RootDirectory:     changedString(plan.RootDirectory, state.RootDirectory),
		InstallCommand:    changedString(plan.InstallCommand, state.InstallCommand),
		BuildCommand:      changedString(plan.BuildCommand, state.BuildCommand),
		OutputDirectory:   changedString(plan.OutputDirectory, state.OutputDirectory),
		StartCommand:      changedString(plan.StartCommand, state.StartCommand),
		PreStartCommand:   changedString(plan.PreStartCommand, state.PreStartCommand),
		Dockerfile:        changedString(plan.Dockerfile, state.Dockerfile),
		HealthCheckPath:   changedString(plan.HealthCheckPath, state.HealthCheckPath),
		Public:            changedBool(plan.Public, state.Public),
		HTTP2:             changedBool(plan.HTTP2, state.HTTP2),
		BuildCacheEnabled: changedBool(plan.BuildCache, state.BuildCache),
		BuildHealthCheck:  changedBool(plan.BuildHealthCheck, state.BuildHealthCheck),
		Deploy:            plan.DeployOnChange.ValueBool(),
	}
	if !plan.Type.Equal(state.Type) {
		serviceType := coreServiceType(plan.Type.ValueString())
		update.ServiceType = &serviceType
	}
	if !plan.Port.Equal(state.Port) {
		update.Port = plan.Port.ValueInt64Pointer()
	}
	if !plan.WatchPaths.IsUnknown() && !plan.WatchPaths.Equal(state.WatchPaths) {
		update.WatchPaths = stringList(plan.WatchPaths)
	}
	if !plan.Region.Equal(state.Region) || !plan.CPU.Equal(state.CPU) || !plan.Memory.Equal(state.Memory) || !plan.Disk.Equal(state.Disk) {
		update.Configurations = &client.Compute{
			CPU:     plan.CPU.ValueFloat64(),
			Memory:  plan.Memory.ValueFloat64(),
			Storage: plan.Disk.ValueFloat64(),
			Region:  plan.Region.ValueString(),
		}
	}
	if plan.Repository != nil && state.Repository != nil && !plan.Repository.Branch.Equal(state.Repository.Branch) {
		update.Branch = plan.Repository.Branch.ValueStringPointer()
	}
	if plan.Cron != nil {
		enabled := true
		update.CronEnabled = &enabled
		update.CronExpression = plan.Cron.Expression.ValueStringPointer()
		update.CronTimezone = plan.Cron.Timezone.ValueStringPointer()
		command := plan.Cron.Command.ValueString()
		update.CronCommand = &command
		update.CronTimeoutSeconds = client.NullableInt64{Set: true, Value: plan.Cron.TimeoutSeconds.ValueInt64Pointer()}
		update.CronRetries = plan.Cron.Retries.ValueInt64Pointer()
		update.CronRetryDelaySeconds = plan.Cron.RetryDelaySeconds.ValueInt64Pointer()
		update.CronRetryBackoff = plan.Cron.RetryBackoff.ValueStringPointer()
		update.CronSkipIfRunning = plan.Cron.SkipIfRunning.ValueBoolPointer()
	}
	if plan.Cron == nil && state.Cron != nil {
		disabled := false
		update.CronEnabled = &disabled
	}
	if !plan.AutoscalingGroupID.Equal(state.AutoscalingGroupID) {
		group := plan.AutoscalingGroupID.ValueString()
		update.AutoscalingGroup = &group
	}
	if plan.Volume != nil && (state.Volume == nil || !plan.Volume.MountPath.Equal(state.Volume.MountPath) || !plan.Volume.ID.Equal(state.Volume.ID)) {
		update.VolumeID = plan.Volume.ID.ValueStringPointer()
		update.MountPath = plan.Volume.MountPath.ValueStringPointer()
		update.Deploy = true
	}
	if plan.PersistentDisk != nil && (state.PersistentDisk == nil || !plan.PersistentDisk.MountPath.Equal(state.PersistentDisk.MountPath) || !plan.PersistentDisk.Size.Equal(state.PersistentDisk.Size)) {
		update.DiskSize = plan.PersistentDisk.Size.ValueInt64Pointer()
		update.MountPath = plan.PersistentDisk.MountPath.ValueStringPointer()
		update.Deploy = true
	}
	return update
}
