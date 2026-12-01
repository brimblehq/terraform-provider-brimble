package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	defaultCooldownSeconds = 1800
	minAlertDuration       = 60
	maxAlertDuration       = 3600
	minAlertCooldown       = 60
	maxPercentThreshold    = 100
	allChannels            = "all_channels"
	specificChannels       = "specific_channels"
)

var alertMetrics = []string{"cpu_usage_percent", "memory_usage_percent", "disk_usage_percent", "container_restarts", "response_time_p95_ms"}

type alertRuleResource struct {
	client *client.Client
}

type alertRuleModel struct {
	ID              types.String  `tfsdk:"id"`
	ProjectID       types.String  `tfsdk:"project_id"`
	Name            types.String  `tfsdk:"name"`
	Metric          types.String  `tfsdk:"metric"`
	Condition       types.String  `tfsdk:"condition"`
	Threshold       types.Float64 `tfsdk:"threshold"`
	DurationSeconds types.Int64   `tfsdk:"duration_seconds"`
	CooldownSeconds types.Int64   `tfsdk:"cooldown_seconds"`
	ChannelMode     types.String  `tfsdk:"channel_mode"`
	ChannelIDs      types.List    `tfsdk:"channel_ids"`
	Enabled         types.Bool    `tfsdk:"enabled"`
}

func newAlertRuleResource() resource.Resource {
	return &alertRuleResource{}
}

func (r *alertRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert_rule"
}

func (r *alertRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Notify the service owner's channels when a metric crosses a threshold. A service has at most 10 rules. Import ID: service/rule name, such as web/High CPU.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"project_id": schema.StringAttribute{Description: "ID of the service. Changing it replaces the rule.", Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"name":       schema.StringAttribute{Description: "Name shown in notifications.", Required: true},
			"metric": schema.StringAttribute{
				Description: "cpu_usage_percent, memory_usage_percent, disk_usage_percent, container_restarts or response_time_p95_ms.",
				Required:    true,
			},
			"condition":        schema.StringAttribute{Description: "above or below.", Required: true},
			"threshold":        schema.Float64Attribute{Description: "More than 0; at most 100 for percentages.", Required: true},
			"duration_seconds": schema.Int64Attribute{Description: "How long the condition must hold, 60 to 3600.", Required: true},
			"cooldown_seconds": schema.Int64Attribute{
				Description: "Minimum time between alerts, 60 or more.",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(defaultCooldownSeconds),
			},
			"channel_mode": schema.StringAttribute{
				Description: "all_channels or specific_channels.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(allChannels),
			},
			"channel_ids": schema.ListAttribute{
				Description: "Channels to notify, for specific_channels: the owner's user ID for email, the webhook setting ID for webhooks.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     listdefault.StaticValue(types.ListValueMust(types.StringType, nil)),
			},
			"enabled": schema.BoolAttribute{Description: "Whether the rule sends notifications. Default true.", Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
		},
	}
}

func (r *alertRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *alertRuleResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config alertRuleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	metric := config.Metric.ValueString()
	if !config.Metric.IsUnknown() && !slices.Contains(alertMetrics, metric) {
		resp.Diagnostics.AddAttributeError(path.Root("metric"), "Unknown metric", "metric must be one of "+strings.Join(alertMetrics, ", ")+".")
	}
	if condition := config.Condition.ValueString(); !config.Condition.IsUnknown() && condition != "above" && condition != "below" {
		resp.Diagnostics.AddAttributeError(path.Root("condition"), "Unknown condition", "condition must be above or below.")
	}
	threshold := config.Threshold.ValueFloat64()
	percent := strings.HasSuffix(metric, "_percent")
	if !config.Threshold.IsUnknown() && (threshold <= 0 || (percent && threshold > maxPercentThreshold)) {
		resp.Diagnostics.AddAttributeError(path.Root("threshold"), "Invalid threshold", fmt.Sprintf("threshold must be more than 0, and at most %d for percentages.", maxPercentThreshold))
	}
	if duration := config.DurationSeconds.ValueInt64(); !config.DurationSeconds.IsUnknown() && (duration < minAlertDuration || duration > maxAlertDuration) {
		resp.Diagnostics.AddAttributeError(path.Root("duration_seconds"), "Invalid duration", fmt.Sprintf("duration_seconds must be between %d and %d.", minAlertDuration, maxAlertDuration))
	}
	if !config.CooldownSeconds.IsNull() && !config.CooldownSeconds.IsUnknown() && config.CooldownSeconds.ValueInt64() < minAlertCooldown {
		resp.Diagnostics.AddAttributeError(path.Root("cooldown_seconds"), "Invalid cooldown", fmt.Sprintf("cooldown_seconds must be %d or more.", minAlertCooldown))
	}
	if config.ChannelIDs.IsUnknown() || config.ChannelMode.IsUnknown() {
		return
	}
	specific := config.ChannelMode.ValueString() == specificChannels
	if !config.ChannelMode.IsNull() && !specific && config.ChannelMode.ValueString() != allChannels {
		resp.Diagnostics.AddAttributeError(path.Root("channel_mode"), "Unknown channel mode", "channel_mode must be all_channels or specific_channels.")
		return
	}
	hasChannels := len(config.ChannelIDs.Elements()) > 0
	if specific != hasChannels {
		resp.Diagnostics.AddAttributeError(path.Root("channel_ids"), "Channels don't match the mode", "Set channel_ids only, and always, with channel_mode = \"specific_channels\".")
	}
}

func (r *alertRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan alertRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule, err := r.client.CreateAlertRule(ctx, plan.ProjectID.ValueString(), alertRuleRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to create alert rule", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), rule.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)
	if !plan.Enabled.ValueBool() {
		rule, err = r.client.UpdateAlertRule(ctx, plan.ProjectID.ValueString(), rule.ID, alertRuleRequest(plan))
		if err != nil {
			resp.Diagnostics.AddError("Unable to disable the alert rule", err.Error())
			return
		}
	}
	applyAlertRule(&plan, rule)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *alertRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state alertRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule, err := r.client.GetAlertRule(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read alert rule", err.Error())
		return
	}
	applyAlertRule(&state, rule)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *alertRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state alertRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule, err := r.client.UpdateAlertRule(ctx, state.ProjectID.ValueString(), state.ID.ValueString(), alertRuleRequest(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to update alert rule", err.Error())
		return
	}
	applyAlertRule(&plan, rule)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *alertRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state alertRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteAlertRule(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete alert rule", err.Error())
	}
}

func (r *alertRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	serviceRef, ruleRef, ok := splitLast(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use service/rule name, such as web/High CPU.")
		return
	}
	project, err := resolveProject(ctx, r.client, serviceRef)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the service", err.Error())
		return
	}
	rules, err := r.client.ListAlertRules(ctx, project.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list alert rules", err.Error())
		return
	}
	rule, err := pickOne("alert rule", ruleRef, rules, func(a client.AlertRule) string { return a.ID }, func(a client.AlertRule) string { return a.Name })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the alert rule", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), rule.ID)...)
}

func alertRuleRequest(plan alertRuleModel) client.AlertRuleRequest {
	return client.AlertRuleRequest{
		Name:            plan.Name.ValueString(),
		Metric:          plan.Metric.ValueString(),
		Condition:       plan.Condition.ValueString(),
		Threshold:       plan.Threshold.ValueFloat64(),
		DurationSeconds: plan.DurationSeconds.ValueInt64(),
		CooldownSeconds: plan.CooldownSeconds.ValueInt64(),
		ChannelMode:     plan.ChannelMode.ValueString(),
		ChannelIDs:      stringList(plan.ChannelIDs),
		Enabled:         plan.Enabled.ValueBool(),
	}
}

func applyAlertRule(model *alertRuleModel, rule client.AlertRule) {
	model.ID = types.StringValue(rule.ID)
	model.Name = types.StringValue(rule.Name)
	model.Metric = types.StringValue(rule.Metric)
	model.Condition = types.StringValue(rule.Condition)
	model.Threshold = types.Float64Value(rule.Threshold)
	model.DurationSeconds = types.Int64Value(rule.DurationSeconds)
	model.CooldownSeconds = types.Int64Value(rule.CooldownSeconds)
	model.ChannelMode = types.StringValue(rule.ChannelMode)
	model.ChannelIDs = stringListValue(rule.ChannelIDs)
	model.Enabled = types.BoolValue(rule.Enabled)
}
