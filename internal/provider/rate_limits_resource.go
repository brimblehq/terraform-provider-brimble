package provider

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	maxIPv4Prefix = 32
	maxIPv6Prefix = 128
)

var rateLimitWindowPattern = regexp.MustCompile(`^\d+\s*(s|sec|seconds?|m|min|minutes?|h|hours?|d|days?)?$`)

type rateLimitsResource struct {
	client *client.Client
}

type rateLimitZoneModel struct {
	Name       types.String `tfsdk:"name"`
	Key        types.String `tfsdk:"key"`
	Window     types.String `tfsdk:"window"`
	Events     types.Int64  `tfsdk:"events"`
	Methods    types.List   `tfsdk:"methods"`
	Paths      types.List   `tfsdk:"paths"`
	IPv4Prefix types.Int64  `tfsdk:"ipv4_prefix"`
	IPv6Prefix types.Int64  `tfsdk:"ipv6_prefix"`
}

type rateLimitsModel struct {
	ID        types.String         `tfsdk:"id"`
	ProjectID types.String         `tfsdk:"project_id"`
	Enabled   types.Bool           `tfsdk:"enabled"`
	Zones     []rateLimitZoneModel `tfsdk:"zones"`
}

func newRateLimitsResource() resource.Resource {
	return &rateLimitsResource{}
}

func (r *rateLimitsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_rate_limits"
}

func (r *rateLimitsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Rate limit zones of a service. Needs a plan with rate limiting, also to destroy it, which clears the zones.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"project_id": schema.StringAttribute{Description: "ID of the service. Changing it replaces the settings.", Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"enabled":    schema.BoolAttribute{Description: "Whether the zones are enforced. Default true.", Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"zones": schema.ListNestedAttribute{
				Description: "Zones, each counting requests by key.",
				Optional:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":        schema.StringAttribute{Description: "Name of the zone.", Required: true},
						"key":         schema.StringAttribute{Description: "What requests are counted by, such as ip.src or {http.request.header.X-API-Key}.", Required: true},
						"window":      schema.StringAttribute{Description: "Period such as 60s or 1m. Brimble accepts the periods its plan allows.", Required: true},
						"events":      schema.Int64Attribute{Description: "Requests allowed per window, 1 or more.", Required: true},
						"methods":     schema.ListAttribute{Description: "Uppercase HTTP methods to match.", ElementType: types.StringType, Optional: true},
						"paths":       schema.ListAttribute{Description: "Paths to match, each starting with /.", ElementType: types.StringType, Optional: true},
						"ipv4_prefix": schema.Int64Attribute{Description: "Group IPv4 addresses by this prefix, 0 to 32.", Optional: true},
						"ipv6_prefix": schema.Int64Attribute{Description: "Group IPv6 addresses by this prefix, 0 to 128.", Optional: true},
					},
				},
			},
		},
	}
}

func (r *rateLimitsResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *rateLimitsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config rateLimitsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for index, zone := range config.Zones {
		at := path.Root("zones").AtListIndex(index)
		if !zone.Window.IsUnknown() && !rateLimitWindowPattern.MatchString(zone.Window.ValueString()) {
			resp.Diagnostics.AddAttributeError(at.AtName("window"), "Invalid window", "Use a number of seconds, minutes, hours or days, such as 60s or 1m.")
		}
		if !zone.Events.IsUnknown() && zone.Events.ValueInt64() < 1 {
			resp.Diagnostics.AddAttributeError(at.AtName("events"), "Invalid events", "events must be 1 or more.")
		}
		if (!zone.Methods.IsNull() && len(zone.Methods.Elements()) == 0) || (!zone.Paths.IsNull() && len(zone.Paths.Elements()) == 0) {
			resp.Diagnostics.AddAttributeError(at, "Empty matcher list", "Leave out methods or paths instead of setting an empty list.")
		}
		for _, method := range stringList(zone.Methods) {
			if method != strings.ToUpper(method) {
				resp.Diagnostics.AddAttributeError(at.AtName("methods"), "Lowercase method", "Write methods in uppercase, such as POST.")
			}
		}
		for _, route := range stringList(zone.Paths) {
			if !strings.HasPrefix(route, "/") {
				resp.Diagnostics.AddAttributeError(at.AtName("paths"), "Invalid path", "Start each path with /.")
			}
		}
		if prefix := zone.IPv4Prefix.ValueInt64(); prefix < 0 || prefix > maxIPv4Prefix {
			resp.Diagnostics.AddAttributeError(at.AtName("ipv4_prefix"), "Invalid prefix", fmt.Sprintf("ipv4_prefix must be 0 to %d.", maxIPv4Prefix))
		}
		if prefix := zone.IPv6Prefix.ValueInt64(); prefix < 0 || prefix > maxIPv6Prefix {
			resp.Diagnostics.AddAttributeError(at.AtName("ipv6_prefix"), "Invalid prefix", fmt.Sprintf("ipv6_prefix must be 0 to %d.", maxIPv6Prefix))
		}
	}
}

func (r *rateLimitsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan rateLimitsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.save(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *rateLimitsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state rateLimitsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	limits, err := r.client.GetRateLimits(ctx, state.ProjectID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read rate limits", err.Error())
		return
	}
	applyRateLimits(&state, limits)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *rateLimitsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan rateLimitsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.save(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *rateLimitsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state rateLimitsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.UpdateRateLimits(ctx, state.ProjectID.ValueString(), client.RateLimits{Enabled: true, Zones: []client.RateLimitZone{}})
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to clear rate limits", err.Error())
	}
}

func (r *rateLimitsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, err := resolveProject(ctx, r.client, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the service", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), project.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project.ID)...)
}

func (r *rateLimitsResource) save(ctx context.Context, plan *rateLimitsModel) diag.Diagnostics {
	var diags diag.Diagnostics
	limits, err := r.client.UpdateRateLimits(ctx, plan.ProjectID.ValueString(), rateLimitsRequest(*plan))
	if err != nil {
		diags.AddError("Unable to save rate limits", err.Error())
		return diags
	}
	applyRateLimits(plan, limits)
	return diags
}

func rateLimitsRequest(plan rateLimitsModel) client.RateLimits {
	zones := make([]client.RateLimitZone, 0, len(plan.Zones))
	for _, zone := range plan.Zones {
		zones = append(zones, client.RateLimitZone{
			Name:       zone.Name.ValueString(),
			Key:        zone.Key.ValueString(),
			Window:     zone.Window.ValueString(),
			Events:     zone.Events.ValueInt64(),
			Matcher:    client.RateLimitMatcher{Methods: nonNil(stringList(zone.Methods)), Paths: nonNil(stringList(zone.Paths))},
			IPv4Prefix: zone.IPv4Prefix.ValueInt64Pointer(),
			IPv6Prefix: zone.IPv6Prefix.ValueInt64Pointer(),
		})
	}
	return client.RateLimits{Enabled: plan.Enabled.ValueBool(), Zones: zones}
}

func nonNil(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func applyRateLimits(model *rateLimitsModel, limits client.RateLimits) {
	model.ID = model.ProjectID
	model.Enabled = types.BoolValue(limits.Enabled)
	var zones []rateLimitZoneModel
	if model.Zones != nil {
		zones = []rateLimitZoneModel{}
	}
	for _, zone := range limits.Zones {
		zones = append(zones, rateLimitZoneModel{
			Name:       types.StringValue(zone.Name),
			Key:        types.StringValue(zone.Key),
			Window:     types.StringValue(zone.Window),
			Events:     types.Int64Value(zone.Events),
			Methods:    optionalStringListValue(zone.Matcher.Methods),
			Paths:      optionalStringListValue(zone.Matcher.Paths),
			IPv4Prefix: types.Int64PointerValue(zone.IPv4Prefix),
			IPv6Prefix: types.Int64PointerValue(zone.IPv6Prefix),
		})
	}
	model.Zones = zones
}
