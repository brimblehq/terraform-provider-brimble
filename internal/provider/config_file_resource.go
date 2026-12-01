package provider

import (
	"context"
	"fmt"
	stdpath "path"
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
	maxConfigFileName    = 64
	maxConfigMountPath   = 512
	maxConfigFileContent = 1 << 20
	secretVisibility     = "secret"
	publicVisibility     = "public"
)

type configFileResource struct {
	client *client.Client
}

type configFileModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Name       types.String `tfsdk:"name"`
	MountPath  types.String `tfsdk:"mount_path"`
	Visibility types.String `tfsdk:"visibility"`
	Content    types.String `tfsdk:"content"`
}

func newConfigFileResource() resource.Resource {
	return &configFileResource{}
}

func (r *configFileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_config_file"
}

func (r *configFileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A file mounted into a service's containers. At most 20 per service; changes apply on the next deploy. Import ID: service/file name, such as web/nginx.conf.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"project_id": schema.StringAttribute{Description: "ID of the service. Changing it replaces the file.", Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"name":       schema.StringAttribute{Description: "Up to 64 characters.", Required: true},
			"mount_path": schema.StringAttribute{Description: "Full path of the file, such as /etc/nginx/nginx.conf.", Required: true},
			"visibility": schema.StringAttribute{
				Description: "secret (default) hides the content in the dashboard; public shows it.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(secretVisibility),
			},
			"content": schema.StringAttribute{Description: "File content, up to 1 MiB.", Required: true, Sensitive: true},
		},
	}
}

func (r *configFileResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *configFileResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config configFileModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := config.Name.ValueString()
	if !config.Name.IsUnknown() && (name == "" || len(name) > maxConfigFileName) {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid name", fmt.Sprintf("name must be 1 to %d characters.", maxConfigFileName))
	}
	if visibility := config.Visibility.ValueString(); !config.Visibility.IsNull() && !config.Visibility.IsUnknown() && visibility != secretVisibility && visibility != publicVisibility {
		resp.Diagnostics.AddAttributeError(path.Root("visibility"), "Unknown visibility", "visibility must be secret or public.")
	}
	if len(config.Content.ValueString()) > maxConfigFileContent {
		resp.Diagnostics.AddAttributeError(path.Root("content"), "Content too large", "content must be at most 1 MiB.")
	}
	if config.MountPath.IsUnknown() || config.Name.IsUnknown() {
		return
	}
	mountPath := config.MountPath.ValueString()
	invalid := !strings.HasPrefix(mountPath, "/") || strings.HasSuffix(mountPath, "/") || strings.Contains(mountPath, "//") ||
		strings.Contains(mountPath, "..") || len(mountPath) > maxConfigMountPath || strings.TrimSpace(mountPath) != mountPath
	if invalid || (stdpath.Ext(mountPath) == "" && stdpath.Ext(name) != "") {
		resp.Diagnostics.AddAttributeError(path.Root("mount_path"), "Invalid mount path", "Use the file's full absolute path, ending in the file name with its extension, without '..', '//' or a trailing /.")
	}
}

func (r *configFileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan configFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	file, err := r.client.CreateConfigFile(ctx, plan.ProjectID.ValueString(), client.ConfigFileRequest{
		Name:       plan.Name.ValueString(),
		MountPath:  plan.MountPath.ValueString(),
		Visibility: plan.Visibility.ValueString(),
		Content:    plan.Content.ValueStringPointer(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create config file", err.Error())
		return
	}
	plan.ID = types.StringValue(file.ID)
	applyConfigFile(&plan, file)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *configFileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state configFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	file, err := r.client.GetConfigFile(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read config file", err.Error())
		return
	}
	applyConfigFile(&state, file)
	state.Content = types.StringValue(file.Content)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *configFileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state configFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	update := client.ConfigFileRequest{
		Name:       plan.Name.ValueString(),
		MountPath:  plan.MountPath.ValueString(),
		Visibility: plan.Visibility.ValueString(),
	}
	if !plan.Content.Equal(state.Content) {
		update.Content = plan.Content.ValueStringPointer()
	}
	file, err := r.client.UpdateConfigFile(ctx, state.ProjectID.ValueString(), state.ID.ValueString(), update)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update config file", err.Error())
		return
	}
	applyConfigFile(&plan, file)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *configFileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state configFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteConfigFile(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete config file", err.Error())
	}
}

func (r *configFileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	serviceRef, fileRef, ok := splitLast(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use service/file name, such as web/nginx.conf.")
		return
	}
	project, err := resolveProject(ctx, r.client, serviceRef)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the service", err.Error())
		return
	}
	files, err := r.client.ListConfigFiles(ctx, project.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list config files", err.Error())
		return
	}
	file, err := pickOne("config file", fileRef, files, func(f client.ConfigFile) string { return f.ID }, func(f client.ConfigFile) string { return f.Name })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the config file", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), file.ID)...)
}

func applyConfigFile(model *configFileModel, file client.ConfigFile) {
	model.Name = types.StringValue(file.Name)
	model.MountPath = types.StringValue(file.MountPath)
	model.Visibility = types.StringValue(file.Visibility)
}
