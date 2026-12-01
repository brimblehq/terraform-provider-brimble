package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

type bucketResource struct {
	client *client.Client
}

type corsRuleModel struct {
	AllowedOrigins types.List  `tfsdk:"allowed_origins"`
	AllowedMethods types.List  `tfsdk:"allowed_methods"`
	AllowedHeaders types.List  `tfsdk:"allowed_headers"`
	ExposeHeaders  types.List  `tfsdk:"expose_headers"`
	MaxAgeSeconds  types.Int64 `tfsdk:"max_age_seconds"`
}

type lifecycleRuleModel struct {
	Prefix         types.String `tfsdk:"prefix"`
	ExpirationDays types.Int64  `tfsdk:"expiration_days"`
}

type bucketModel struct {
	ID             types.String         `tfsdk:"id"`
	Name           types.String         `tfsdk:"name"`
	Region         types.String         `tfsdk:"region"`
	EnvironmentID  types.String         `tfsdk:"environment_id"`
	ProjectID      types.String         `tfsdk:"project_id"`
	Public         types.Bool           `tfsdk:"public"`
	CorsRules      []corsRuleModel      `tfsdk:"cors_rule"`
	LifecycleRules []lifecycleRuleModel `tfsdk:"lifecycle_rule"`
	ForceDestroy   types.Bool           `tfsdk:"force_destroy"`
	BucketName     types.String         `tfsdk:"bucket_name"`
	URL            types.String         `tfsdk:"url"`
}

func newBucketResource() resource.Resource {
	return &bucketResource{}
}

func (r *bucketResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bucket"
}

func optionalStringList(description string) schema.ListAttribute {
	return schema.ListAttribute{Description: description, ElementType: types.StringType, Optional: true}
}

func (r *bucketResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "An S3-compatible object storage bucket.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name":           schema.StringAttribute{Description: "Name of the bucket. Changing it replaces the bucket.", Required: true, PlanModifiers: replace},
			"region":         schema.StringAttribute{Description: "Storage region, such as abj. See the brimble_storage_regions data source. Changing it replaces the bucket.", Required: true, PlanModifiers: replace},
			"environment_id": schema.StringAttribute{Description: "ID of the environment. Changing it replaces the bucket.", Required: true, PlanModifiers: replace},
			"project_id":     schema.StringAttribute{Description: "ID of a service to link the bucket to. Changing it replaces the bucket.", Optional: true, PlanModifiers: replace},
			"public":         schema.BoolAttribute{Description: "Let anyone read objects by URL. Not every region allows it.", Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"cors_rule": schema.ListNestedAttribute{
				Description: "CORS rules. Brimble's own dashboard origins are always allowed and aren't listed here.",
				Optional:    true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"allowed_origins": schema.ListAttribute{Description: "Origins allowed to call the bucket from a browser, such as https://example.com.", ElementType: types.StringType, Required: true},
					"allowed_methods": schema.ListAttribute{Description: "GET, HEAD, PUT, POST or DELETE.", ElementType: types.StringType, Required: true},
					"allowed_headers": optionalStringList("Request headers browsers may send."),
					"expose_headers":  optionalStringList("Response headers browsers may read."),
					"max_age_seconds": schema.Int64Attribute{Description: "How long browsers may cache the preflight answer.", Optional: true},
				}},
			},
			"lifecycle_rule": schema.ListNestedAttribute{
				Description: "Delete objects after a number of days.",
				Optional:    true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"prefix":          schema.StringAttribute{Description: "Only objects under this prefix.", Optional: true},
					"expiration_days": schema.Int64Attribute{Description: "Days after which matching objects are deleted.", Required: true},
				}},
			},
			"force_destroy": schema.BoolAttribute{Description: "Delete the bucket even when it still holds objects.", Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"bucket_name":   schema.StringAttribute{Description: "Name of the bucket in S3 requests.", Computed: true, PlanModifiers: keep},
			"url":           schema.StringAttribute{Description: "Base URL of the bucket.", Computed: true, PlanModifiers: keep},
		},
	}
}

func (r *bucketResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *bucketResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan bucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	bucket, err := r.client.CreateBucket(ctx, client.CreateBucketRequest{
		Name:           plan.Name.ValueString(),
		Region:         plan.Region.ValueString(),
		EnvironmentID:  plan.EnvironmentID.ValueString(),
		ProjectID:      plan.ProjectID.ValueString(),
		IsPublic:       plan.Public.ValueBool(),
		CorsRules:      corsRules(plan.CorsRules),
		LifecycleRules: lifecycleRules(plan.LifecycleRules),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create bucket", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), bucket.ID)...)
	if err := r.client.ClaimBucket(ctx, bucket.ID); err != nil {
		resp.Diagnostics.AddError("Unable to hand the bucket to IaC", err.Error())
		return
	}
	applyBucket(&plan, bucket)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *bucketResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state bucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	bucket, err := r.client.GetBucket(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read bucket", err.Error())
		return
	}
	applyBucket(&state, bucket)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *bucketResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state bucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	bucket, err := r.client.UpdateBucket(ctx, state.ID.ValueString(), client.UpdateBucketRequest{
		IsPublic:       plan.Public.ValueBool(),
		CorsRules:      corsRules(plan.CorsRules),
		LifecycleRules: lifecycleRules(plan.LifecycleRules),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to update bucket", err.Error())
		return
	}
	plan.ID = state.ID
	applyBucket(&plan, bucket)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *bucketResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteBucket(ctx, state.ID.ValueString(), state.ForceDestroy.ValueBool())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete bucket", err.Error())
	}
}

func (r *bucketResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	buckets, err := r.client.ListBuckets(ctx, "")
	if err != nil {
		resp.Diagnostics.AddError("Unable to list buckets", err.Error())
		return
	}
	bucket, err := pickOne("bucket", req.ID, buckets, func(b client.Bucket) string { return b.ID }, func(b client.Bucket) string { return b.Name })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the bucket", err.Error())
		return
	}
	if err := r.client.ClaimBucket(ctx, bucket.ID); err != nil {
		resp.Diagnostics.AddError("Unable to hand the bucket to IaC", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), bucket.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("force_destroy"), false)...)
}

func applyBucket(model *bucketModel, bucket client.Bucket) {
	model.ID = types.StringValue(bucket.ID)
	model.Name = types.StringValue(bucket.Name)
	model.Region = types.StringValue(bucket.Region)
	model.Public = types.BoolValue(bucket.IsPublic)
	model.BucketName = types.StringValue(bucket.BucketName)
	model.URL = types.StringValue(bucket.URL)
	if bucket.ProjectID != "" {
		model.ProjectID = types.StringValue(bucket.ProjectID)
	}
	if bucket.EnvironmentID != "" {
		model.EnvironmentID = types.StringValue(bucket.EnvironmentID)
	}

	model.CorsRules = nil
	for _, rule := range bucket.CorsRules {
		model.CorsRules = append(model.CorsRules, corsRuleModel{
			AllowedOrigins: stringListValue(rule.AllowedOrigins),
			AllowedMethods: stringListValue(rule.AllowedMethods),
			AllowedHeaders: optionalStringListValue(rule.AllowedHeaders),
			ExposeHeaders:  optionalStringListValue(rule.ExposeHeaders),
			MaxAgeSeconds:  types.Int64PointerValue(rule.MaxAgeSeconds),
		})
	}
	model.LifecycleRules = nil
	for _, rule := range bucket.LifecycleRules {
		model.LifecycleRules = append(model.LifecycleRules, lifecycleRuleModel{
			Prefix:         optionalString(rule.Prefix),
			ExpirationDays: types.Int64Value(rule.ExpirationDays),
		})
	}
}

func corsRules(rules []corsRuleModel) []client.StorageCorsRule {
	converted := make([]client.StorageCorsRule, 0, len(rules))
	for _, rule := range rules {
		converted = append(converted, client.StorageCorsRule{
			AllowedOrigins: stringList(rule.AllowedOrigins),
			AllowedMethods: stringList(rule.AllowedMethods),
			AllowedHeaders: stringList(rule.AllowedHeaders),
			ExposeHeaders:  stringList(rule.ExposeHeaders),
			MaxAgeSeconds:  rule.MaxAgeSeconds.ValueInt64Pointer(),
		})
	}
	return converted
}

func lifecycleRules(rules []lifecycleRuleModel) []client.StorageLifecycleRule {
	converted := make([]client.StorageLifecycleRule, 0, len(rules))
	for _, rule := range rules {
		converted = append(converted, client.StorageLifecycleRule{Prefix: rule.Prefix.ValueString(), ExpirationDays: rule.ExpirationDays.ValueInt64()})
	}
	return converted
}

func stringListValue(items []string) types.List {
	values := make([]attr.Value, 0, len(items))
	for _, item := range items {
		values = append(values, types.StringValue(item))
	}
	return types.ListValueMust(types.StringType, values)
}

func optionalStringListValue(items []string) types.List {
	if len(items) == 0 {
		return types.ListNull(types.StringType)
	}
	return stringListValue(items)
}
