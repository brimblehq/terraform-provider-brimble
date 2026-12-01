package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

type networkingResource struct {
	client *client.Client
}

type networkingModel struct {
	ID                    types.String `tfsdk:"id"`
	ProjectID             types.String `tfsdk:"project_id"`
	PurgeOnDeploy         types.Bool   `tfsdk:"purge_on_deploy"`
	BypassCache           types.Bool   `tfsdk:"bypass_cache"`
	XFrameOptions         types.String `tfsdk:"x_frame_options"`
	XContentTypeOptions   types.String `tfsdk:"x_content_type_options"`
	XRobotsTag            types.String `tfsdk:"x_robots_tag"`
	HSTS                  types.Bool   `tfsdk:"hsts"`
	MarkdownForAgents     types.Bool   `tfsdk:"markdown_for_agents"`
	PathBlocking          types.Bool   `tfsdk:"path_blocking"`
	BrowserIntegrityCheck types.Bool   `tfsdk:"browser_integrity_check"`
	UnderAttackMode       types.Bool   `tfsdk:"under_attack_mode"`
	WordpressProtection   types.Bool   `tfsdk:"wordpress_protection"`
}

func newNetworkingResource() resource.Resource {
	return &networkingResource{}
}

func (r *networkingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_networking"
}

func (r *networkingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Cache, response header and firewall settings of a service. Settings left out keep their current values. Destroying it puts back Brimble's defaults.",
		Attributes: map[string]schema.Attribute{
			"id":                      schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"project_id":              schema.StringAttribute{Description: "ID of the service. Changing it replaces the settings.", Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"purge_on_deploy":         optionalComputedBool("Purge the CDN cache on each deploy. Default true."),
			"bypass_cache":            optionalComputedBool("Don't cache responses. Default false."),
			"x_frame_options":         optionalComputedString("DENY (default), SAMEORIGIN or disabled."),
			"x_content_type_options":  optionalComputedString("nosniff (default) or disabled."),
			"x_robots_tag":            optionalComputedString("\"index, follow\" (default), \"noindex, nofollow\", \"noindex, follow\", \"index, nofollow\" or disabled."),
			"hsts":                    optionalComputedBool("Send Strict-Transport-Security. Default false."),
			"markdown_for_agents":     optionalComputedBool("Serve Markdown to AI agents. Default false."),
			"path_blocking":           optionalComputedBool("Block common attack paths. Default true."),
			"browser_integrity_check": optionalComputedBool("Challenge suspicious browsers. Default true."),
			"under_attack_mode":       optionalComputedBool("Challenge every visitor. Default false."),
			"wordpress_protection":    optionalComputedBool("Block WordPress attack paths. Default true for WordPress services."),
		},
	}
}

func (r *networkingResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *networkingResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config networkingModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	checkOneOf(config.XFrameOptions, path.Root("x_frame_options"), []string{"DENY", "SAMEORIGIN", "disabled"}, resp)
	checkOneOf(config.XContentTypeOptions, path.Root("x_content_type_options"), []string{"nosniff", "disabled"}, resp)
	checkOneOf(config.XRobotsTag, path.Root("x_robots_tag"), []string{"index, follow", "noindex, nofollow", "noindex, follow", "index, nofollow", "disabled"}, resp)
}

func checkOneOf(value types.String, at path.Path, allowed []string, resp *resource.ValidateConfigResponse) {
	if value.IsNull() || value.IsUnknown() || slices.Contains(allowed, value.ValueString()) {
		return
	}
	resp.Diagnostics.AddAttributeError(at, "Unknown value", "Use one of: "+strings.Join(allowed, "; ")+".")
}

func (r *networkingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan networkingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := r.client.GetNetworking(ctx, plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read networking settings", err.Error())
		return
	}
	resp.Diagnostics.Append(r.save(ctx, &plan, mergeNetworking(plan, current))...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *networkingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state networkingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	settings, err := r.client.GetNetworking(ctx, state.ProjectID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read networking settings", err.Error())
		return
	}
	applyNetworking(&state, settings)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *networkingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state networkingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.save(ctx, &plan, mergeNetworking(plan, client.NetworkSettings{}))...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *networkingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state networkingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project, err := r.client.GetProject(ctx, state.ProjectID.ValueString())
	if client.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the service to reset networking", err.Error())
		return
	}
	defaults := client.NetworkSettings{
		Cache:         client.NetworkCache{PurgeOnDeploy: true},
		ResponseRules: client.NetworkResponseRules{XFrameOptions: "DENY", XContentTypeOptions: "nosniff", XRobotsTag: "index, follow"},
		Firewall: client.NetworkFirewall{
			PathBlocking:          true,
			BrowserIntegrityCheck: true,
			WordpressProtection:   strings.Contains(strings.ToLower(project.Framework), "wordpress"),
		},
	}
	if _, err := r.client.UpdateNetworking(ctx, state.ProjectID.ValueString(), defaults); err != nil {
		resp.Diagnostics.AddError("Unable to reset networking settings", err.Error())
	}
}

func (r *networkingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, err := resolveProject(ctx, r.client, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the service", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), project.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project.ID)...)
}

func (r *networkingResource) save(ctx context.Context, plan *networkingModel, settings client.NetworkSettings) diag.Diagnostics {
	var diags diag.Diagnostics
	saved, err := r.client.UpdateNetworking(ctx, plan.ProjectID.ValueString(), settings)
	if err != nil {
		diags.AddError("Unable to save networking settings", err.Error())
		return diags
	}
	applyNetworking(plan, saved)
	return diags
}

func boolOr(value types.Bool, fallback bool) bool {
	if value.IsUnknown() {
		return fallback
	}
	return value.ValueBool()
}

func stringOr(value types.String, fallback string) string {
	if value.IsUnknown() {
		return fallback
	}
	return value.ValueString()
}

func mergeNetworking(plan networkingModel, current client.NetworkSettings) client.NetworkSettings {
	return client.NetworkSettings{
		Cache: client.NetworkCache{
			PurgeOnDeploy: boolOr(plan.PurgeOnDeploy, current.Cache.PurgeOnDeploy),
			BypassCache:   boolOr(plan.BypassCache, current.Cache.BypassCache),
		},
		ResponseRules: client.NetworkResponseRules{
			XFrameOptions:       stringOr(plan.XFrameOptions, current.ResponseRules.XFrameOptions),
			XContentTypeOptions: stringOr(plan.XContentTypeOptions, current.ResponseRules.XContentTypeOptions),
			XRobotsTag:          stringOr(plan.XRobotsTag, current.ResponseRules.XRobotsTag),
			HSTSEnabled:         boolOr(plan.HSTS, current.ResponseRules.HSTSEnabled),
			MarkdownForAgents:   boolOr(plan.MarkdownForAgents, current.ResponseRules.MarkdownForAgents),
		},
		Firewall: client.NetworkFirewall{
			PathBlocking:          boolOr(plan.PathBlocking, current.Firewall.PathBlocking),
			BrowserIntegrityCheck: boolOr(plan.BrowserIntegrityCheck, current.Firewall.BrowserIntegrityCheck),
			UnderAttackMode:       boolOr(plan.UnderAttackMode, current.Firewall.UnderAttackMode),
			WordpressProtection:   boolOr(plan.WordpressProtection, current.Firewall.WordpressProtection),
		},
	}
}

func applyNetworking(model *networkingModel, settings client.NetworkSettings) {
	model.ID = model.ProjectID
	model.PurgeOnDeploy = types.BoolValue(settings.Cache.PurgeOnDeploy)
	model.BypassCache = types.BoolValue(settings.Cache.BypassCache)
	model.XFrameOptions = types.StringValue(settings.ResponseRules.XFrameOptions)
	model.XContentTypeOptions = types.StringValue(settings.ResponseRules.XContentTypeOptions)
	model.XRobotsTag = types.StringValue(settings.ResponseRules.XRobotsTag)
	model.HSTS = types.BoolValue(settings.ResponseRules.HSTSEnabled)
	model.MarkdownForAgents = types.BoolValue(settings.ResponseRules.MarkdownForAgents)
	model.PathBlocking = types.BoolValue(settings.Firewall.PathBlocking)
	model.BrowserIntegrityCheck = types.BoolValue(settings.Firewall.BrowserIntegrityCheck)
	model.UnderAttackMode = types.BoolValue(settings.Firewall.UnderAttackMode)
	model.WordpressProtection = types.BoolValue(settings.Firewall.WordpressProtection)
}
