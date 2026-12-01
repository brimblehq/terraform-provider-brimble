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

type bucketCredentialResource struct {
	client *client.Client
}

type bucketCredentialModel struct {
	ID              types.String `tfsdk:"id"`
	BucketID        types.String `tfsdk:"bucket_id"`
	Role            types.String `tfsdk:"role"`
	AccessKeyID     types.String `tfsdk:"access_key_id"`
	SecretAccessKey types.String `tfsdk:"secret_access_key"`
	Region          types.String `tfsdk:"region"`
	Endpoint        types.String `tfsdk:"endpoint"`
}

func newBucketCredentialResource() resource.Resource {
	return &bucketCredentialResource{}
}

func (r *bucketCredentialResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bucket_credential"
}

func (r *bucketCredentialResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "An S3 access key for a bucket. The secret is only available when the credential is created, so it can't be imported.",
		Attributes: map[string]schema.Attribute{
			"id":                schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"bucket_id":         schema.StringAttribute{Description: "ID of the bucket. Changing it replaces the credential.", Required: true, PlanModifiers: replace},
			"role":              schema.StringAttribute{Description: "ReadOnly or Editor. Changing it replaces the credential.", Required: true, PlanModifiers: replace},
			"access_key_id":     schema.StringAttribute{Description: "S3 access key ID.", Computed: true, PlanModifiers: keep},
			"secret_access_key": schema.StringAttribute{Description: "S3 secret access key. Only available when the credential is created.", Computed: true, Sensitive: true, PlanModifiers: keep},
			"region":            schema.StringAttribute{Description: "Region to sign S3 requests with.", Computed: true, PlanModifiers: keep},
			"endpoint":          schema.StringAttribute{Description: "S3 endpoint.", Computed: true, PlanModifiers: keep},
		},
	}
}

func (r *bucketCredentialResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *bucketCredentialResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config bucketCredentialModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Role.IsUnknown() {
		return
	}
	if role := config.Role.ValueString(); role != "ReadOnly" && role != "Editor" {
		resp.Diagnostics.AddAttributeError(path.Root("role"), "Unknown role", "role must be ReadOnly or Editor.")
	}
}

func (r *bucketCredentialResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan bucketCredentialModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	credential, err := r.client.CreateCredential(ctx, plan.BucketID.ValueString(), plan.Role.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to create bucket credential", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), credential.ID)...)
	secret, err := r.client.Decrypt(ctx, credential.SecretAccessKey)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the credential secret", err.Error())
		return
	}

	plan.ID = types.StringValue(credential.ID)
	plan.AccessKeyID = types.StringValue(credential.AccessKeyID)
	plan.SecretAccessKey = types.StringValue(secret)
	plan.Region = types.StringValue(credential.Region)
	plan.Endpoint = types.StringValue(credential.Endpoint)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *bucketCredentialResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state bucketCredentialModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	credentials, err := r.client.ListCredentials(ctx, state.BucketID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read bucket credentials", err.Error())
		return
	}
	for _, credential := range credentials {
		if credential.ID == state.ID.ValueString() {
			state.Role = types.StringValue(credential.Role)
			state.AccessKeyID = types.StringValue(credential.AccessKeyID)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *bucketCredentialResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Bucket credentials can't be changed", "Every attribute of a bucket credential replaces it.")
}

func (r *bucketCredentialResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bucketCredentialModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteCredential(ctx, state.BucketID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete bucket credential", err.Error())
	}
}
