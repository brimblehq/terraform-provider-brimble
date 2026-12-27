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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	minVolumeSize            = 10
	maxVolumeSize            = 50
	defaultVolumeType        = "web"
	lastHourOfDay            = 23
	minSnapshotRetentionDays = 1
	maxSnapshotRetentionDays = 30
	defaultSnapshotHour      = 0
	defaultSnapshotRetention = 7
)

var volumeTypes = []string{defaultVolumeType, "database", "sandbox"}

var volumeNamePattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

type volumeResource struct {
	client *client.Client
}

type volumeModel struct {
	ID                types.String                 `tfsdk:"id"`
	Name              types.String                 `tfsdk:"name"`
	Size              types.Int64                  `tfsdk:"size"`
	Region            types.String                 `tfsdk:"region"`
	Type              types.String                 `tfsdk:"type"`
	AttachedProjectID types.String                 `tfsdk:"attached_project_id"`
	SnapshotSchedule  *volumeSnapshotScheduleModel `tfsdk:"snapshot_schedule"`
}

type volumeSnapshotScheduleModel struct {
	HourUTC       types.Int64 `tfsdk:"hour_utc"`
	RetentionDays types.Int64 `tfsdk:"retention_days"`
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
		Description: "A persistent disk. Attach it to a service with the service's volume block. A volume can't be resized or deleted while attached. Only its snapshot schedule can be changed in place.",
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
			"snapshot_schedule": schema.SingleNestedAttribute{
				Description: "Takes a snapshot of the volume every day and deletes each one when its retention is up. Remove the block to turn the schedule off; snapshots it already took are kept until they expire. Needs a plan with volume snapshots. A volume that still has snapshots can't be deleted.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"hour_utc": schema.Int64Attribute{
						Description: "Hour of the day, in UTC, the snapshot is taken. 0 to 23.",
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(defaultSnapshotHour),
					},
					"retention_days": schema.Int64Attribute{
						Description: "Days each scheduled snapshot is kept. 1 to 30. Lowering it can delete existing scheduled snapshots within the hour.",
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(defaultSnapshotRetention),
					},
				},
			},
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
	if config.SnapshotSchedule == nil {
		return
	}
	schedule := path.Root("snapshot_schedule")
	if hour := config.SnapshotSchedule.HourUTC; !hour.IsNull() && !hour.IsUnknown() && (hour.ValueInt64() < 0 || hour.ValueInt64() > lastHourOfDay) {
		resp.Diagnostics.AddAttributeError(schedule.AtName("hour_utc"), "Invalid snapshot hour", fmt.Sprintf("hour_utc must be between 0 and %d.", lastHourOfDay))
	}
	if days := config.SnapshotSchedule.RetentionDays; !days.IsNull() && !days.IsUnknown() && (days.ValueInt64() < minSnapshotRetentionDays || days.ValueInt64() > maxSnapshotRetentionDays) {
		resp.Diagnostics.AddAttributeError(schedule.AtName("retention_days"), "Invalid snapshot retention", fmt.Sprintf("retention_days must be between %d and %d.", minSnapshotRetentionDays, maxSnapshotRetentionDays))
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
	if plan.SnapshotSchedule == nil {
		return
	}
	if err := r.saveSnapshotSchedule(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Unable to set the volume's snapshot schedule", err.Error())
	}
}

func (r *volumeResource) saveSnapshotSchedule(ctx context.Context, model volumeModel) error {
	schedule := client.VolumeSnapshotSchedule{}
	if model.SnapshotSchedule != nil {
		schedule = client.VolumeSnapshotSchedule{
			Enabled:       true,
			HourUTC:       model.SnapshotSchedule.HourUTC.ValueInt64(),
			RetentionDays: model.SnapshotSchedule.RetentionDays.ValueInt64(),
		}
	}
	return r.client.SetVolumeSnapshotSchedule(ctx, model.ID.ValueString(), schedule)
}

func (r *volumeResource) readSnapshotSchedule(ctx context.Context, model *volumeModel) error {
	if model.SnapshotSchedule == nil {
		return nil
	}
	schedule, err := r.client.GetVolumeSnapshotSchedule(ctx, model.ID.ValueString())
	if err != nil {
		return err
	}
	if !schedule.Enabled {
		model.SnapshotSchedule = nil
		return nil
	}
	model.SnapshotSchedule = &volumeSnapshotScheduleModel{
		HourUTC:       types.Int64Value(schedule.HourUTC),
		RetentionDays: types.Int64Value(schedule.RetentionDays),
	}
	return nil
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
	if err := r.readSnapshotSchedule(ctx, &state); err != nil {
		resp.Diagnostics.AddError("Unable to read the volume's snapshot schedule", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *volumeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.saveSnapshotSchedule(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Unable to update the volume's snapshot schedule", err.Error())
		return
	}
	volume, err := r.client.GetVolume(ctx, plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read volume", err.Error())
		return
	}
	applyVolume(&plan, volume)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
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
