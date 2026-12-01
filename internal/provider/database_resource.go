package provider

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	defaultDatabaseCPU    = 0.5
	defaultDatabaseMemory = 1
	defaultDatabaseDisk   = 10
	databaseUserPrefix    = "brimble_"
	databaseUserLength    = 6
	neo4jAuthPrefix       = "neo4j/"
	kafkaClusterIDLength  = 22
)

var databaseStaticEnv = map[string]string{
	"KAFKA_NODE_ID":                   "0",
	"KAFKA_PROCESS_ROLES":             "broker,controller",
	"KAFKA_LISTENERS":                 "PLAINTEXT://:9092,CONTROLLER://:9093",
	"KAFKA_ADVERTISED_LISTENERS":      "PLAINTEXT://:9092",
	"KAFKA_CONTROLLER_QUORUM_VOTERS":  "0@127.0.0.1:9093",
	"KAFKA_CONTROLLER_LISTENER_NAMES": "CONTROLLER",
	"SQLD_NODE":                       "primary",
	"SQLD_AUTH_JWT_KEY_FILE":          "/etc/sqld/jwt.pub",
}

type databaseResource struct {
	client *client.Client
}

type databaseModel struct {
	ID               types.String  `tfsdk:"id"`
	Name             types.String  `tfsdk:"name"`
	EnvironmentID    types.String  `tfsdk:"environment_id"`
	Region           types.String  `tfsdk:"region"`
	Engine           types.String  `tfsdk:"engine"`
	Version          types.String  `tfsdk:"version"`
	CPU              types.Float64 `tfsdk:"cpu"`
	Memory           types.Float64 `tfsdk:"memory"`
	Disk             types.Float64 `tfsdk:"disk"`
	StartCommand     types.String  `tfsdk:"start_command"`
	AllowedIPs       types.List    `tfsdk:"allowed_ips"`
	TLS              types.Bool    `tfsdk:"tls"`
	PgBouncer        types.Bool    `tfsdk:"pgbouncer"`
	Password         types.String  `tfsdk:"password"`
	Environment      types.Map     `tfsdk:"environment"`
	ConnectionString types.String  `tfsdk:"connection_string"`
	InternalURL      types.String  `tfsdk:"internal_url"`
	Host             types.String  `tfsdk:"host"`
	Status           types.String  `tfsdk:"status"`
}

func newDatabaseResource() resource.Resource {
	return &databaseResource{}
}

func (r *databaseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database"
}

func (r *databaseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A managed database, such as PostgreSQL, MySQL, MongoDB or Redis.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":           schema.StringAttribute{Description: "Name of the database, 3 to 63 letters, digits or dashes.", Required: true},
			"environment_id": schema.StringAttribute{Description: "ID of the environment. Changing it replaces the database.", Required: true, PlanModifiers: replace},
			"region":         schema.StringAttribute{Description: "ID of the region. Changing it replaces the database.", Required: true, PlanModifiers: replace},
			"engine": schema.StringAttribute{
				Description:   "Engine, such as postgresql; case doesn't matter. See the brimble_database_engines data source. Changing it to another engine replaces the database.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(otherEngine, "Changing the engine replaces the database.", "Changing the engine replaces the database.")},
			},
			"version":       schema.StringAttribute{Description: "Engine version, such as 17. Changing it replaces the database.", Required: true, PlanModifiers: replace},
			"cpu":           optionalComputedFloat("vCPUs."),
			"memory":        optionalComputedFloat("Memory in GB."),
			"disk":          optionalComputedFloat("Disk in GB, at most 50."),
			"start_command": optionalComputedString("Extra engine settings, such as -c shared_buffers=512MB."),
			"allowed_ips": schema.ListAttribute{
				Description: "IP addresses or CIDR ranges allowed to connect over the public endpoint. Brimble doesn't return this list, so changes made outside Terraform aren't detected.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"tls":       schema.BoolAttribute{Description: "Serve connections over TLS. Can be turned on, not off.", Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"pgbouncer": schema.BoolAttribute{Description: "Pool connections with PgBouncer (PostgreSQL). Can be turned on, not off.", Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"password":  schema.StringAttribute{Description: "Password for the database user. Generated when not set.", Optional: true, Sensitive: true},
			"environment": schema.MapAttribute{
				Description:   "Values for the engine's settings, keyed by name. Anything not set is generated.",
				ElementType:   types.StringType,
				Optional:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
			"connection_string": schema.StringAttribute{Description: "Connection string.", Computed: true, Sensitive: true},
			"internal_url":      schema.StringAttribute{Description: "Address on Brimble's private network.", Computed: true},
			"host":              schema.StringAttribute{Description: "Public host name.", Computed: true},
			"status":            schema.StringAttribute{Description: "Current status, such as ACTIVE.", Computed: true},
		},
	}
}

func (r *databaseResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *databaseResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state databaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.TLS.ValueBool() && !plan.TLS.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("tls"), "TLS can't be turned off", "Brimble can turn TLS on for a database, not off.")
	}
	if state.PgBouncer.ValueBool() && !plan.PgBouncer.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("pgbouncer"), "PgBouncer can't be turned off", "Brimble can turn PgBouncer on for a database, not off.")
	}
}

func (r *databaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan databaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	images, err := r.client.AvailableDatabases(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list database engines", err.Error())
		return
	}
	image, found := findDatabaseImage(images, plan.Engine.ValueString(), plan.Version.ValueString())
	if !found {
		resp.Diagnostics.AddAttributeError(path.Root("engine"), "Unknown engine or version", "Available: "+availableEngines(images)+".")
		return
	}

	overrides := stringMap(plan.Environment)
	for name := range overrides {
		if !slices.ContainsFunc(image.Envs, func(env client.DatabaseEnvDefinition) bool { return env.Value == name }) {
			resp.Diagnostics.AddAttributeError(path.Root("environment"), "Unknown setting", fmt.Sprintf("%s isn't a setting of %s %s.", name, image.Name, image.Version))
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.CreateDatabase(ctx, client.CreateDatabaseRequest{
		Name:          plan.Name.ValueString(),
		DBImage:       image.ID,
		Environments:  databaseEnvironment(image, plan.Name.ValueString(), plan.Password.ValueString(), overrides),
		EnvironmentID: plan.EnvironmentID.ValueString(),
		Configurations: client.Compute{
			CPU:     floatOr(plan.CPU, defaultDatabaseCPU),
			Memory:  floatOr(plan.Memory, defaultDatabaseMemory),
			Storage: floatOr(plan.Disk, defaultDatabaseDisk),
			Region:  plan.Region.ValueString(),
		},
		TLSEnabled:       plan.TLS.ValueBool(),
		PgBouncerEnabled: plan.PgBouncer.ValueBool(),
		WhitelistedIPs:   stringList(plan.AllowedIPs),
		StartCommand:     knownString(plan.StartCommand),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create database", err.Error())
		return
	}
	plan.ID = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	if err := r.client.ClaimProject(ctx, created.ID); err != nil {
		resp.Diagnostics.AddError("Unable to hand the database to IaC", err.Error())
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, deployTimeout)
	defer cancel()
	if err := r.client.WaitForDatabase(waitCtx, created.ID); err != nil {
		resp.Diagnostics.AddError("Database provisioning failed", err.Error())
		return
	}
	if err := r.refresh(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Unable to read database", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *databaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseModel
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
		resp.Diagnostics.AddError("Unable to read database", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *databaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state databaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	update := client.UpdateDatabaseRequest{
		Name: plan.Name.ValueString(),
		Configurations: client.DatabaseCompute{
			CPU:      plan.CPU.ValueFloat64(),
			Memory:   plan.Memory.ValueFloat64(),
			DiskSize: plan.Disk.ValueFloat64(),
		},
		Password:       changedString(plan.Password, state.Password),
		StartCommand:   changedString(plan.StartCommand, state.StartCommand),
		WhitelistedIPs: nonNil(stringList(plan.AllowedIPs)),
	}
	if err := r.client.UpdateDatabase(ctx, id, update); err != nil {
		resp.Diagnostics.AddError("Unable to update database", err.Error())
		return
	}
	if plan.TLS.ValueBool() && !state.TLS.ValueBool() {
		if err := r.client.EnableDatabaseTLS(ctx, id); err != nil {
			resp.Diagnostics.AddError("Unable to turn on TLS", err.Error())
			return
		}
	}
	if plan.PgBouncer.ValueBool() && !state.PgBouncer.ValueBool() {
		if err := r.client.EnableDatabasePgBouncer(ctx, id); err != nil {
			resp.Diagnostics.AddError("Unable to turn on PgBouncer", err.Error())
			return
		}
	}
	if err := r.refresh(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Unable to read database", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *databaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteProject(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete database", err.Error())
	}
}

func (r *databaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, err := resolveProject(ctx, r.client, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the database", err.Error())
		return
	}
	if err := r.client.ClaimProject(ctx, project.ID); err != nil {
		resp.Diagnostics.AddError("Unable to hand the database to IaC", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), project.ID)...)
}

func (r *databaseResource) refresh(ctx context.Context, model *databaseModel) error {
	project, err := r.client.GetProject(ctx, model.ID.ValueString())
	if err != nil {
		return err
	}
	settings, err := r.client.GetSettings(ctx, model.ID.ValueString())
	if err != nil {
		return fmt.Errorf("read settings: %w", err)
	}

	connectionString := ""
	if project.ConnectionURI != "" {
		connectionString, err = r.client.Decrypt(ctx, project.ConnectionURI)
		if err != nil {
			return fmt.Errorf("read the connection string: %w", err)
		}
	}

	model.Name = types.StringValue(settings.Name)
	model.EnvironmentID = types.StringValue(project.EnvironmentID)
	model.Region = types.StringValue(settings.Configurations.Region)
	model.CPU = types.Float64Value(settings.Configurations.CPU)
	model.Memory = types.Float64Value(settings.Configurations.Memory)
	model.Disk = types.Float64Value(settings.Configurations.Storage)
	model.StartCommand = types.StringValue(settings.StartCommand)
	model.TLS = types.BoolValue(project.TLSEnabled)
	model.PgBouncer = types.BoolValue(project.PgBouncerEnabled)
	model.ConnectionString = types.StringValue(connectionString)
	model.InternalURL = types.StringValue(project.InternalURL)
	model.Host = types.StringValue(project.Domain)
	model.Status = types.StringValue(project.Status)
	return nil
}

func otherEngine(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
}

func findDatabaseImage(images []client.DatabaseImage, engine, version string) (client.DatabaseImage, bool) {
	for _, image := range images {
		if strings.EqualFold(image.Name, engine) && image.Version == version {
			return image, true
		}
	}
	return client.DatabaseImage{}, false
}

func availableEngines(images []client.DatabaseImage) string {
	names := make([]string, 0, len(images))
	for _, image := range images {
		names = append(names, image.Name+" "+image.Version)
	}
	return strings.Join(names, ", ")
}

func databaseEnvironment(image client.DatabaseImage, name, password string, overrides map[string]string) []client.NamedValue {
	neo4j := strings.Contains(strings.ToLower(image.Name), "neo4j")
	values := make([]client.NamedValue, 0, len(image.Envs))
	for _, env := range image.Envs {
		value, ok := overrides[env.Value]
		if !ok {
			value = generatedDatabaseValue(env, name, password, neo4j)
		}
		values = append(values, client.NamedValue{Name: env.Value, Value: value})
	}
	return values
}

func generatedDatabaseValue(env client.DatabaseEnvDefinition, name, password string, neo4j bool) string {
	kind := strings.ToLower(env.Type)
	key := strings.ToLower(env.Value)
	switch {
	case strings.Contains(kind, "user") || strings.Contains(key, "user"):
		return databaseUserPrefix + strings.ToLower(rand.Text()[:databaseUserLength])
	case strings.Contains(kind, "password") || strings.Contains(key, "pass"):
		if password != "" {
			return password
		}
		return rand.Text()
	case strings.Contains(kind, "database") || strings.Contains(key, "database") || strings.HasSuffix(key, "_db"):
		return strings.ReplaceAll(name, "-", "_")
	case strings.Contains(kind, "license") || strings.Contains(key, "license"):
		return "yes"
	case databaseStaticEnv[env.Value] != "":
		return databaseStaticEnv[env.Value]
	case (strings.Contains(kind, "auth") || strings.Contains(key, "auth")) && neo4j:
		return neo4jAuthPrefix + rand.Text()
	case strings.Contains(kind, "auth") || strings.Contains(key, "auth"):
		return rand.Text()
	case env.Value == "CLUSTER_ID" || env.Value == "KAFKA_KRAFT_CLUSTER_ID":
		return rand.Text()[:kafkaClusterIDLength]
	default:
		return ""
	}
}
