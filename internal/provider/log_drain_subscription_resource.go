package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

type logDrainSubscriptionResource struct {
	client *client.Client
}

type logDrainSubscriptionModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	DrainID   types.String `tfsdk:"drain_id"`
}

func newLogDrainSubscriptionResource() resource.Resource {
	return &logDrainSubscriptionResource{}
}

func (r *logDrainSubscriptionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_log_drain_subscription"
}

func (r *logDrainSubscriptionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Send a service's logs to a drain owned by the same workspace. Import ID: service/drain name, such as web/logs.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"project_id": schema.StringAttribute{Description: "ID of the service.", Required: true, PlanModifiers: replace},
			"drain_id":   schema.StringAttribute{Description: "ID of the log drain.", Required: true, PlanModifiers: replace},
		},
	}
}

func (r *logDrainSubscriptionResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *logDrainSubscriptionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan logDrainSubscriptionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.SetDrainSubscription(ctx, plan.ProjectID.ValueString(), plan.DrainID.ValueString(), true); err != nil {
		resp.Diagnostics.AddError("Unable to subscribe the service to the drain", err.Error())
		return
	}
	plan.ID = types.StringValue(plan.ProjectID.ValueString() + "/" + plan.DrainID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *logDrainSubscriptionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state logDrainSubscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	drains, err := r.client.ProjectDrains(ctx, state.ProjectID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the service's drains", err.Error())
		return
	}
	for _, drain := range drains {
		if drain.ID == state.DrainID.ValueString() && drain.Subscription.Enabled {
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *logDrainSubscriptionResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Drain subscriptions can't be changed", "Every attribute of a drain subscription replaces it.")
}

func (r *logDrainSubscriptionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state logDrainSubscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.SetDrainSubscription(ctx, state.ProjectID.ValueString(), state.DrainID.ValueString(), false)
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to unsubscribe the service from the drain", err.Error())
	}
}

func (r *logDrainSubscriptionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	serviceRef, drainRef, ok := splitLast(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use service/drain name, such as web/logs.")
		return
	}
	project, err := resolveProject(ctx, r.client, serviceRef)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the service", err.Error())
		return
	}
	drains, err := r.client.ProjectDrains(ctx, project.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the service's drains", err.Error())
		return
	}
	drain, err := pickOne("log drain", drainRef, drains, func(d client.ProjectDrain) string { return d.ID }, func(d client.ProjectDrain) string { return d.Name })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the log drain", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), project.ID+"/"+drain.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("drain_id"), drain.ID)...)
}
