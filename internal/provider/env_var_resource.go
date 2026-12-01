package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	productionEnvironment = "production"
	previewEnvironment    = "preview"
)

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type envVarResource struct {
	client *client.Client
}

type envVarModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Environment types.String `tfsdk:"environment"`
	Name        types.String `tfsdk:"name"`
	Value       types.String `tfsdk:"value"`
}

func newEnvVarResource() resource.Resource {
	return &envVarResource{}
}

func (r *envVarResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_env_var"
}

func (r *envVarResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "An environment variable on a service or database. PORT is managed by brimble_service.port.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"project_id": schema.StringAttribute{Description: "ID of the service or database. Changing it replaces the variable.", Required: true, PlanModifiers: replace},
			"environment": schema.StringAttribute{
				Description:   "production or preview. Changing it replaces the variable.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString(productionEnvironment),
				PlanModifiers: replace,
			},
			"name":  schema.StringAttribute{Description: "Name of the variable. Changing it replaces the variable.", Required: true, PlanModifiers: replace},
			"value": schema.StringAttribute{Description: "Value of the variable.", Required: true, Sensitive: true},
		},
	}
}

func (r *envVarResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *envVarResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config envVarModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !config.Name.IsUnknown() && !envNamePattern.MatchString(config.Name.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid variable name", "Names start with a letter or underscore and contain only letters, digits and underscores.")
	}
	if config.Name.ValueString() == portEnv {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "PORT is managed by the service", "Set port on brimble_service instead.")
	}
	if environment := config.Environment.ValueString(); !config.Environment.IsNull() && !config.Environment.IsUnknown() && environment != productionEnvironment && environment != previewEnvironment {
		resp.Diagnostics.AddAttributeError(path.Root("environment"), "Unknown environment", "environment must be production or preview.")
	}
}

func (r *envVarResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan envVarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	environment := strings.ToUpper(plan.Environment.ValueString())
	if err := r.client.CreateEnv(ctx, projectID, environment, client.NamedValue{Name: plan.Name.ValueString(), Value: plan.Value.ValueString()}); err != nil {
		resp.Diagnostics.AddError("Unable to create environment variable", err.Error())
		return
	}
	env, err := r.findEnv(ctx, projectID, environment, plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the new environment variable", err.Error())
		return
	}
	plan.ID = types.StringValue(env.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *envVarResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state envVarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	envs, err := r.client.ListEnvs(ctx, state.ProjectID.ValueString(), strings.ToUpper(state.Environment.ValueString()))
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read environment variables", err.Error())
		return
	}
	for _, env := range envs {
		if env.ID != state.ID.ValueString() {
			continue
		}
		value, err := r.client.Decrypt(ctx, env.Value)
		if err != nil {
			resp.Diagnostics.AddError("Unable to read the variable's value", err.Error())
			return
		}
		state.Name = types.StringValue(env.Name)
		state.Value = types.StringValue(value)
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
		return
	}
	resp.State.RemoveResource(ctx)
}

func (r *envVarResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state envVarModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.UpdateEnv(ctx, state.ProjectID.ValueString(), state.ID.ValueString(), client.NamedValue{Name: plan.Name.ValueString(), Value: plan.Value.ValueString()}); err != nil {
		resp.Diagnostics.AddError("Unable to update environment variable", err.Error())
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *envVarResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state envVarModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteEnv(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete environment variable", err.Error())
	}
}

func (r *envVarResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	rest, name, foundName := splitLast(req.ID)
	serviceRef, environment, foundEnvironment := splitLast(rest)
	if !foundName || !foundEnvironment {
		resp.Diagnostics.AddError("Invalid import ID", "Use service/environment/name, such as web/production/DATABASE_URL.")
		return
	}
	project, err := resolveProject(ctx, r.client, serviceRef)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the service", err.Error())
		return
	}
	env, err := r.findEnv(ctx, project.ID, strings.ToUpper(environment), name)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the environment variable", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), env.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment"), environment)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}

func (r *envVarResource) findEnv(ctx context.Context, projectID, environment, name string) (client.Env, error) {
	envs, err := r.client.ListEnvs(ctx, projectID, environment)
	if err != nil {
		return client.Env{}, err
	}
	for _, env := range envs {
		if env.Name == name && env.Environment == environment {
			return env, nil
		}
	}
	return client.Env{}, fmt.Errorf("%s was not found in %s", name, strings.ToLower(environment))
}
