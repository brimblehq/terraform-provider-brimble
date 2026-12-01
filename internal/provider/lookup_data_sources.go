package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

type environmentDataSource struct {
	client *client.Client
}

type environmentDataModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Slug        types.String `tfsdk:"slug"`
	InheritFrom types.String `tfsdk:"inherit_from"`
	IsDefault   types.Bool   `tfsdk:"is_default"`
}

func newEnvironmentDataSource() datasource.DataSource {
	return &environmentDataSource{}
}

func (d *environmentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment"
}

func (d *environmentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Look up an existing environment by name.",
		Attributes: map[string]schema.Attribute{
			"name":         schema.StringAttribute{Description: "Name of the environment, such as Production.", Required: true},
			"id":           schema.StringAttribute{Description: "ID of the environment.", Computed: true},
			"slug":         schema.StringAttribute{Description: "Slug of the environment, such as production.", Computed: true},
			"inherit_from": schema.StringAttribute{Description: "ID of the environment this one inherits shared variables from.", Computed: true},
			"is_default":   schema.BoolAttribute{Description: "Whether this is the workspace's default environment.", Computed: true},
		},
	}
}

func (d *environmentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		d.client = c
	}
}

func (d *environmentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config environmentDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	environments, err := d.client.ListEnvironments(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list environments", err.Error())
		return
	}
	for _, environment := range environments {
		if environment.Name != config.Name.ValueString() {
			continue
		}
		config.ID = types.StringValue(environment.ID)
		config.Slug = types.StringValue(environment.Slug)
		config.InheritFrom = optionalString(environment.InheritFrom)
		config.IsDefault = types.BoolValue(environment.IsDefault)
		resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
		return
	}
	resp.Diagnostics.AddError("Environment not found", fmt.Sprintf("No environment is named %q.", config.Name.ValueString()))
}

type serviceDataSource struct {
	client *client.Client
}

type serviceDataModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	EnvironmentID types.String `tfsdk:"environment_id"`
	Type          types.String `tfsdk:"type"`
	Image         types.String `tfsdk:"image"`
	Branch        types.String `tfsdk:"branch"`
	Region        types.String `tfsdk:"region"`
	Status        types.String `tfsdk:"status"`
	Domain        types.String `tfsdk:"domain"`
	InternalURL   types.String `tfsdk:"internal_url"`
}

func newServiceDataSource() datasource.DataSource {
	return &serviceDataSource{}
}

func (d *serviceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service"
}

func (d *serviceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Read an existing service by ID or name, without managing it.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Description: "ID or name of the service.", Required: true},
			"name":           schema.StringAttribute{Description: "Name of the service.", Computed: true},
			"environment_id": schema.StringAttribute{Description: "ID of the environment the service belongs to.", Computed: true},
			"type":           schema.StringAttribute{Description: "One of web, worker, static or mcp.", Computed: true},
			"image":          schema.StringAttribute{Description: "Docker image, for image services.", Computed: true},
			"branch":         schema.StringAttribute{Description: "Branch deployed, for repository services.", Computed: true},
			"region":         schema.StringAttribute{Description: "ID of the region the service runs in.", Computed: true},
			"status":         schema.StringAttribute{Description: "Current status, such as ACTIVE.", Computed: true},
			"domain":         schema.StringAttribute{Description: "Public URL of the service.", Computed: true},
			"internal_url":   schema.StringAttribute{Description: "Address on Brimble's private network.", Computed: true},
		},
	}
}

func (d *serviceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		d.client = c
	}
}

func (d *serviceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config serviceDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project, err := d.client.GetProject(ctx, config.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read service", err.Error())
		return
	}
	settings, err := d.client.GetSettings(ctx, project.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read service settings", err.Error())
		return
	}
	config.ID = types.StringValue(project.ID)
	config.Name = types.StringValue(settings.Name)
	config.EnvironmentID = types.StringValue(project.EnvironmentID)
	config.Type = types.StringValue(serviceTypeName(settings.ServiceType))
	config.Image = optionalString(settings.Image)
	config.Branch = optionalString(settings.Branch)
	config.Region = types.StringValue(settings.Configurations.Region)
	config.Status = types.StringValue(project.Status)
	config.Domain = types.StringValue(project.Domain)
	config.InternalURL = types.StringValue(project.InternalURL)
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
