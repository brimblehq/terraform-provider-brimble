package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	minReplicas      = 1
	maxReplicas      = 8
	minScalingTarget = 30
)

type autoscalingGroupResource struct {
	client *client.Client
}

type autoscalingGroupModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Active        types.Bool   `tfsdk:"active"`
	Replicas      types.Int64  `tfsdk:"replicas"`
	MinContainers types.Int64  `tfsdk:"min_containers"`
	MaxContainers types.Int64  `tfsdk:"max_containers"`
	MaxCPU        types.Int64  `tfsdk:"max_cpu"`
	MaxMemory     types.Int64  `tfsdk:"max_memory"`
}

func newAutoscalingGroupResource() resource.Resource {
	return &autoscalingGroupResource{}
}

func (r *autoscalingGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_autoscaling_group"
}

func optionalComputedInt(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Description:   description,
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

func (r *autoscalingGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Scaling rules that services share through autoscaling_group_id. Changing a group redeploys every service that uses it.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name": schema.StringAttribute{Description: "Unique in the workspace.", Required: true},
			"active": schema.BoolAttribute{
				Description: "Scale between min_containers and max_containers. When false, run a fixed number of replicas.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"replicas":       optionalComputedInt("Fixed number of containers, 1 to 8. Required when active is false."),
			"min_containers": optionalComputedInt("Fewest containers. Required when active."),
			"max_containers": optionalComputedInt("Most containers, more than min_containers. Required when active."),
			"max_cpu":        optionalComputedInt("CPU percentage that adds a container, 30 or more. Required when active."),
			"max_memory":     optionalComputedInt("Memory percentage that adds a container, 30 or more. Required when active."),
		},
	}
}

func (r *autoscalingGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *autoscalingGroupResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config autoscalingGroupModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Active.IsUnknown() {
		return
	}
	if !config.Active.IsNull() && !config.Active.ValueBool() {
		if config.Replicas.IsNull() || (!config.Replicas.IsUnknown() && (config.Replicas.ValueInt64() < minReplicas || config.Replicas.ValueInt64() > maxReplicas)) {
			resp.Diagnostics.AddAttributeError(path.Root("replicas"), "Invalid replicas", fmt.Sprintf("An inactive group needs replicas between %d and %d.", minReplicas, maxReplicas))
		}
		return
	}
	requireScaling(config.MinContainers, "min_containers", resp)
	requireScaling(config.MaxContainers, "max_containers", resp)
	requireScaling(config.MaxCPU, "max_cpu", resp)
	requireScaling(config.MaxMemory, "max_memory", resp)
	if resp.Diagnostics.HasError() {
		return
	}
	if !config.MinContainers.IsUnknown() && config.MinContainers.ValueInt64() < 1 {
		resp.Diagnostics.AddAttributeError(path.Root("min_containers"), "Invalid min_containers", "min_containers must be at least 1.")
	}
	if !config.MinContainers.IsUnknown() && !config.MaxContainers.IsUnknown() && config.MaxContainers.ValueInt64() <= config.MinContainers.ValueInt64() {
		resp.Diagnostics.AddAttributeError(path.Root("max_containers"), "Invalid max_containers", "max_containers must be more than min_containers.")
	}
	if !config.MaxCPU.IsUnknown() && config.MaxCPU.ValueInt64() < minScalingTarget {
		resp.Diagnostics.AddAttributeError(path.Root("max_cpu"), "Invalid max_cpu", fmt.Sprintf("max_cpu must be %d or more.", minScalingTarget))
	}
	if !config.MaxMemory.IsUnknown() && config.MaxMemory.ValueInt64() < minScalingTarget {
		resp.Diagnostics.AddAttributeError(path.Root("max_memory"), "Invalid max_memory", fmt.Sprintf("max_memory must be %d or more.", minScalingTarget))
	}
}

func requireScaling(value types.Int64, name string, resp *resource.ValidateConfigResponse) {
	if value.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root(name), "Missing scaling setting", name+" is required when the group is active.")
	}
}

func (r *autoscalingGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan autoscalingGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.CreateAutoscalingGroup(ctx, autoscalingRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create autoscaling group", err.Error())
		return
	}
	applyAutoscalingGroup(&plan, group)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *autoscalingGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state autoscalingGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.GetAutoscalingGroup(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read autoscaling group", err.Error())
		return
	}
	applyAutoscalingGroup(&state, group)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *autoscalingGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state autoscalingGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.UpdateAutoscalingGroup(ctx, state.ID.ValueString(), autoscalingRequest(plan)); err != nil {
		resp.Diagnostics.AddError("Unable to update autoscaling group", err.Error())
		return
	}
	group, err := r.client.GetAutoscalingGroup(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read autoscaling group", err.Error())
		return
	}
	applyAutoscalingGroup(&plan, group)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *autoscalingGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state autoscalingGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteAutoscalingGroup(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete autoscaling group", err.Error())
	}
}

func (r *autoscalingGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	items, err := r.client.ListAutoscalingGroups(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list autoscaling groups", err.Error())
		return
	}
	item, err := pickOne("autoscaling group", req.ID, items, func(i client.AutoscalingGroup) string { return i.ID }, func(i client.AutoscalingGroup) string { return i.Name })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the autoscaling group", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), item.ID)...)
}

func autoscalingRequest(plan autoscalingGroupModel) client.AutoscalingGroupRequest {
	req := client.AutoscalingGroupRequest{Name: plan.Name.ValueString(), Active: plan.Active.ValueBool()}
	if req.Active {
		req.MinContainers = plan.MinContainers.ValueInt64Pointer()
		req.MaxContainers = plan.MaxContainers.ValueInt64Pointer()
		req.MaxCPU = plan.MaxCPU.ValueInt64Pointer()
		req.MaxMemory = plan.MaxMemory.ValueInt64Pointer()
		return req
	}
	req.Replicas = plan.Replicas.ValueInt64Pointer()
	return req
}

func applyAutoscalingGroup(model *autoscalingGroupModel, group client.AutoscalingGroup) {
	model.ID = types.StringValue(group.ID)
	model.Name = types.StringValue(group.Name)
	model.Active = types.BoolValue(group.Active)
	model.Replicas = types.Int64Value(group.Replicas)
	model.MinContainers = types.Int64Value(group.MinContainers)
	model.MaxContainers = types.Int64Value(group.MaxContainers)
	model.MaxCPU = types.Int64Value(group.MaxCPU)
	model.MaxMemory = types.Int64Value(group.MaxMemory)
}
