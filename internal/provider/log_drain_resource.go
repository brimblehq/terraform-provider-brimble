package provider

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	drainHTTPS       = "https"
	drainS3          = "s3"
	drainUserOff     = "disabled_user"
	maxDrainHeaders  = 8
	maxDrainNameSize = 64
)

var drainSources = []string{"app", "system", "http"}

type logDrainResource struct {
	client *client.Client
}

type drainS3Model struct {
	StorageBucketID types.String `tfsdk:"storage_bucket_id"`
	Bucket          types.String `tfsdk:"bucket"`
	Region          types.String `tfsdk:"region"`
	Endpoint        types.String `tfsdk:"endpoint"`
	KeyPrefix       types.String `tfsdk:"key_prefix"`
	AccessKeyID     types.String `tfsdk:"access_key_id"`
	SecretAccessKey types.String `tfsdk:"secret_access_key"`
}

type logDrainModel struct {
	ID           types.String  `tfsdk:"id"`
	Name         types.String  `tfsdk:"name"`
	Type         types.String  `tfsdk:"type"`
	URL          types.String  `tfsdk:"url"`
	Headers      types.Map     `tfsdk:"headers"`
	S3           *drainS3Model `tfsdk:"s3"`
	Sources      types.List    `tfsdk:"sources"`
	Enabled      types.Bool    `tfsdk:"enabled"`
	Status       types.String  `tfsdk:"status"`
	StatusReason types.String  `tfsdk:"status_reason"`
}

func newLogDrainResource() resource.Resource {
	return &logDrainResource{}
}

func (r *logDrainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_log_drain"
}

func (r *logDrainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "Send logs to an HTTPS endpoint or an S3 bucket. A workspace has at most 2 drains. Header values and S3 keys are write-only: Brimble never returns them, so Terraform can't see them change outside Terraform.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name": schema.StringAttribute{Description: "Up to 64 characters.", Required: true},
			"type": schema.StringAttribute{
				Description:   "https or s3. Changing it replaces the drain.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString(drainHTTPS),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"url": schema.StringAttribute{Description: "HTTPS endpoint, for https drains.", Optional: true},
			"headers": schema.MapAttribute{
				Description: "Headers sent with each batch, at most 8.",
				ElementType: types.StringType,
				Optional:    true,
				Sensitive:   true,
			},
			"s3": schema.SingleNestedAttribute{
				Description: "Bucket for s3 drains. Set storage_bucket_id for a Brimble bucket, or bucket, region and both keys for any S3 bucket.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"storage_bucket_id": schema.StringAttribute{Description: "ID of a brimble_bucket. Brimble creates the credentials.", Optional: true},
					"bucket":            optionalComputedString("Bucket name."),
					"region":            optionalComputedString("Bucket region."),
					"endpoint":          optionalComputedString("HTTPS endpoint, for S3-compatible storage."),
					"key_prefix":        schema.StringAttribute{Description: "Folder for log files, without leading or trailing slashes.", Optional: true},
					"access_key_id":     schema.StringAttribute{Description: "Access key ID for the bucket. Write-only: Brimble doesn't return it.", Optional: true, Sensitive: true},
					"secret_access_key": schema.StringAttribute{Description: "Secret access key for the bucket. Write-only: Brimble doesn't return it.", Optional: true, Sensitive: true},
				},
			},
			"sources": schema.ListAttribute{
				Description:   "app, system and http. Defaults to app and system.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"enabled":       schema.BoolAttribute{Description: "Whether logs are sent. Default true.", Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"status":        schema.StringAttribute{Description: "provisioning, ok, failing, disabled_auto, disabled_user or disabled_plan.", Computed: true},
			"status_reason": schema.StringAttribute{Description: "Why Brimble flagged or turned off the drain.", Computed: true},
		},
	}
}

func (r *logDrainResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *logDrainResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config logDrainModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(config.Name.ValueString()) > maxDrainNameSize {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Name too long", fmt.Sprintf("name must be at most %d characters.", maxDrainNameSize))
	}
	if len(config.Headers.Elements()) > maxDrainHeaders {
		resp.Diagnostics.AddAttributeError(path.Root("headers"), "Too many headers", fmt.Sprintf("A drain sends at most %d headers.", maxDrainHeaders))
	}
	for _, source := range stringList(config.Sources) {
		if !slices.Contains(drainSources, source) {
			resp.Diagnostics.AddAttributeError(path.Root("sources"), "Unknown source", "sources must be among "+strings.Join(drainSources, ", ")+".")
		}
	}
	if config.Type.IsUnknown() {
		return
	}
	switch config.Type.ValueString() {
	case "", drainHTTPS:
		if config.URL.IsNull() || config.S3 != nil {
			resp.Diagnostics.AddAttributeError(path.Root("url"), "https drains need a url", "Set url, and leave out s3.")
		}
		if !config.URL.IsUnknown() && !config.URL.IsNull() && !strings.HasPrefix(config.URL.ValueString(), "https://") {
			resp.Diagnostics.AddAttributeError(path.Root("url"), "Invalid url", "url must start with https://.")
		}
	case drainS3:
		validateDrainS3(config, resp)
	default:
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Unknown drain type", "type must be https or s3.")
	}
}

func validateDrainS3(config logDrainModel, resp *resource.ValidateConfigResponse) {
	if config.S3 == nil || !config.URL.IsNull() || !config.Headers.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("s3"), "s3 drains need an s3 block", "Set s3, and leave out url and headers.")
		return
	}
	s3 := config.S3
	external := s3.StorageBucketID.IsNull()
	if external && (s3.Bucket.IsNull() || s3.Region.IsNull() || s3.AccessKeyID.IsNull() || s3.SecretAccessKey.IsNull()) {
		resp.Diagnostics.AddAttributeError(path.Root("s3"), "Incomplete bucket", "Set storage_bucket_id, or bucket, region, access_key_id and secret_access_key.")
	}
	if s3.AccessKeyID.IsNull() != s3.SecretAccessKey.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("s3").AtName("secret_access_key"), "Incomplete keys", "Set both access_key_id and secret_access_key, or neither.")
	}
	prefix := s3.KeyPrefix.ValueString()
	if strings.HasPrefix(prefix, "/") || strings.HasSuffix(prefix, "/") || strings.Contains(prefix, "..") || strings.TrimSpace(prefix) != prefix {
		resp.Diagnostics.AddAttributeError(path.Root("s3").AtName("key_prefix"), "Invalid key prefix", "key_prefix can't start or end with / or spaces, or contain '..'.")
	}
}

func (r *logDrainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan logDrainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := drainRequest(plan)
	body.Headers = stringMap(plan.Headers)
	body.S3 = drainS3Request(plan.S3, true)
	drain, err := r.client.CreateDrain(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create log drain", err.Error())
		return
	}
	applyDrain(&plan, drain)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *logDrainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state logDrainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	drain, err := r.client.GetDrain(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read log drain", err.Error())
		return
	}
	applyDrain(&state, drain)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *logDrainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state logDrainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := drainRequest(plan)
	if !plan.Headers.Equal(state.Headers) {
		body.Headers = stringMap(plan.Headers)
		if body.Headers == nil {
			body.Headers = map[string]string{}
		}
	}
	if plan.S3 != nil && (state.S3 == nil || *plan.S3 != *state.S3) {
		keysChanged := state.S3 == nil || !plan.S3.AccessKeyID.Equal(state.S3.AccessKeyID) || !plan.S3.SecretAccessKey.Equal(state.S3.SecretAccessKey)
		body.S3 = drainS3Request(plan.S3, keysChanged)
	}
	drain, err := r.client.UpdateDrain(ctx, state.ID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update log drain", err.Error())
		return
	}
	applyDrain(&plan, drain)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *logDrainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state logDrainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteDrain(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete log drain", err.Error())
	}
}

func (r *logDrainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	items, err := r.client.ListDrains(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list log drains", err.Error())
		return
	}
	item, err := pickOne("log drain", req.ID, items, func(i client.LogDrain) string { return i.ID }, func(i client.LogDrain) string { return i.Name })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the log drain", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), item.ID)...)
}

func stringMap(value types.Map) map[string]string {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	items := make(map[string]string, len(value.Elements()))
	for key, element := range value.Elements() {
		items[key] = element.(types.String).ValueString()
	}
	return items
}

func drainRequest(plan logDrainModel) client.LogDrainRequest {
	return client.LogDrainRequest{
		Name:    plan.Name.ValueString(),
		Type:    plan.Type.ValueString(),
		URL:     plan.URL.ValueString(),
		Enabled: plan.Enabled.ValueBool(),
		Sources: stringList(plan.Sources),
	}
}

func drainS3Request(s3 *drainS3Model, withKeys bool) *client.DrainS3Request {
	if s3 == nil {
		return nil
	}
	req := &client.DrainS3Request{
		StorageBucketID: s3.StorageBucketID.ValueString(),
		Bucket:          s3.Bucket.ValueString(),
		Region:          s3.Region.ValueString(),
		Endpoint:        s3.Endpoint.ValueString(),
		KeyPrefix:       s3.KeyPrefix.ValueString(),
	}
	if withKeys {
		req.AccessKeyID = s3.AccessKeyID.ValueString()
		req.SecretAccessKey = s3.SecretAccessKey.ValueString()
	}
	return req
}

func applyDrain(model *logDrainModel, drain client.LogDrain) {
	model.ID = types.StringValue(drain.ID)
	model.Name = types.StringValue(drain.Name)
	model.Type = types.StringValue(drain.Type)
	model.Sources = stringListValue(drain.Sources)
	model.Enabled = types.BoolValue(drain.Status != drainUserOff)
	model.Status = types.StringValue(drain.Status)
	model.StatusReason = optionalString(drain.StatusReason)
	if strings.TrimSuffix(drain.URL, "/") != strings.TrimSuffix(model.URL.ValueString(), "/") {
		model.URL = optionalString(withoutRootSlash(drain.URL))
	}
	applyHeaderKeys(model, drain.HeaderKeys)
	applyDrainS3(model, drain)
}

func withoutRootSlash(url string) string {
	host := strings.TrimPrefix(url, "https://")
	if strings.Index(host, "/") != len(host)-1 {
		return url
	}
	return strings.TrimSuffix(url, "/")
}

func applyHeaderKeys(model *logDrainModel, keys []string) {
	known := stringMap(model.Headers)
	if slices.Equal(slices.Sorted(maps.Keys(known)), slices.Sorted(slices.Values(keys))) {
		return
	}
	if len(keys) == 0 {
		model.Headers = types.MapNull(types.StringType)
		return
	}
	values := make(map[string]attr.Value, len(keys))
	for _, key := range keys {
		values[key] = types.StringValue(known[key])
	}
	model.Headers = types.MapValueMust(types.StringType, values)
}

func applyDrainS3(model *logDrainModel, drain client.LogDrain) {
	s3 := drain.S3
	if drain.Type != drainS3 || s3 == nil {
		model.S3 = nil
		return
	}
	var current drainS3Model
	if model.S3 != nil {
		current = *model.S3
	}
	model.S3 = &drainS3Model{
		StorageBucketID: optionalString(s3.StorageBucketID),
		Bucket:          types.StringValue(s3.Bucket),
		Region:          types.StringValue(s3.Region),
		Endpoint:        types.StringValue(s3.Endpoint),
		KeyPrefix:       optionalString(s3.KeyPrefix),
		AccessKeyID:     current.AccessKeyID,
		SecretAccessKey: current.SecretAccessKey,
	}
}
