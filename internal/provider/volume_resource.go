package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	minVolumeSize     = 10
	maxVolumeSize     = 50
	defaultVolumeType = "web"
)

var volumeTypes = []string{defaultVolumeType, "database", "sandbox"}

var volumeNamePattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

type volumeResource struct {
	client *client.Client
}

type volumeModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Size              types.Int64  `tfsdk:"size"`
	Region            types.String `tfsdk:"region"`
	Type              types.String `tfsdk:"type"`
	AttachedProjectID types.String `tfsdk:"attached_project_id"`
}

func newVolumeResource() resource.Resource {
	return &volumeResource{}
}

func (r *volumeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volume"
}

func (r *volumeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A persistent disk. Attach it to a service with the service's volume block. A volume can't be resized or deleted while attached.",
		Attributes: map[string]schema.Attribute{
			"id":     schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":   schema.StringAttribute{Description: "Lowercase letters, digits and dashes, up to 40. Changing it replaces the volume.", Required: true, PlanModifiers: replace},
			"size":   schema.Int64Attribute{Description: "Size in GB, 10 to 50. Changing it replaces the volume.", Required: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}},
			"region": schema.StringAttribute{Description: "ID of the region. Changing it replaces the volume.", Required: true, PlanModifiers: replace},
			"type": schema.StringAttribute{
				Description:   "web, database or sandbox. Changing it replaces the volume.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString(defaultVolumeType),
				PlanModifiers: replace,
			},
			"attached_project_id": schema.StringAttribute{Description: "ID of the service the volume is attached to.", Computed: true},
		},
	}
}

func (r *volumeResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *volumeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config volumeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !config.Name.IsUnknown() && !volumeNamePattern.MatchString(config.Name.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid volume name", "Use up to 40 lowercase letters, digits and dashes.")
	}
	if size := config.Size.ValueInt64(); !config.Size.IsUnknown() && (size < minVolumeSize || size > maxVolumeSize) {
		resp.Diagnostics.AddAttributeError(path.Root("size"), "Invalid volume size", fmt.Sprintf("size must be between %d and %d GB.", minVolumeSize, maxVolumeSize))
	}
	if !config.Type.IsNull() && !config.Type.IsUnknown() && !slices.Contains(volumeTypes, config.Type.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Unknown volume type", "type must be one of "+strings.Join(volumeTypes, ", ")+".")
	}
}

func (r *volumeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	volume, err := r.client.CreateVolume(ctx, client.CreateVolumeRequest{
		Name:   plan.Name.ValueString(),
		SizeGB: plan.Size.ValueInt64(),
		Region: plan.Region.ValueString(),
		Type:   plan.Type.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create volume", err.Error())
		return
	}
	applyVolume(&plan, volume)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *volumeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state volumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	volume, err := r.client.GetVolume(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read volume", err.Error())
		return
	}
	applyVolume(&state, volume)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *volumeResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Volumes can't be changed", "Every attribute of a volume replaces it.")
}

func (r *volumeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state volumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteVolume(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete volume", err.Error())
	}
}

func (r *volumeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	items, err := r.client.ListVolumes(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list volumes", err.Error())
		return
	}
	item, err := pickOne("volume", req.ID, items, func(i client.Volume) string { return i.ID }, func(i client.Volume) string { return i.Name })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the volume", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), item.ID)...)
}

func applyVolume(model *volumeModel, volume client.Volume) {
	model.ID = types.StringValue(volume.ID)
	model.Name = types.StringValue(volume.Name)
	model.Size = types.Int64Value(volume.Size)
	model.Type = types.StringValue(volume.Type)
	model.AttachedProjectID = optionalString(volume.AttachedProjectID)
	if volume.Region != nil {
		model.Region = types.StringValue(volume.Region.ID)
	}
}
