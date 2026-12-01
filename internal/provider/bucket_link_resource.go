package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

type bucketLinkResource struct {
	client *client.Client
}

type bucketLinkModel struct {
	ID           types.String `tfsdk:"id"`
	BucketID     types.String `tfsdk:"bucket_id"`
	ProjectID    types.String `tfsdk:"project_id"`
	CredentialID types.String `tfsdk:"credential_id"`
}

func newBucketLinkResource() resource.Resource {
	return &bucketLinkResource{}
}

func (r *bucketLinkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bucket_link"
}

func (r *bucketLinkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Give a service a bucket's S3 settings. Brimble writes AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, AWS_REGION, AWS_ENDPOINT_URL and AWS_S3_BUCKET into the service's production variables, so don't also manage those with brimble_env_var. Import ID: bucket/service, such as uploads/web.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"bucket_id":  schema.StringAttribute{Description: "ID of the bucket.", Required: true, PlanModifiers: replace},
			"project_id": schema.StringAttribute{Description: "ID of the service, in the bucket's environment.", Required: true, PlanModifiers: replace},
			"credential_id": schema.StringAttribute{
				Description:   "Credential to use. Some storage regions need one and others create their own; Brimble says which when it's wrong.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *bucketLinkResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *bucketLinkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan bucketLinkModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.LinkBucket(ctx, plan.BucketID.ValueString(), client.BucketLink{ProjectID: plan.ProjectID.ValueString(), CredentialID: plan.CredentialID.ValueString()})
	if err != nil {
		resp.Diagnostics.AddError("Unable to link the bucket", err.Error())
		return
	}
	for _, skipped := range result.Skipped {
		resp.Diagnostics.AddWarning("Variable left unchanged", fmt.Sprintf("Brimble didn't set %s: %s.", skipped.Key, skipped.Reason))
	}
	plan.ID = types.StringValue(plan.BucketID.ValueString() + "/" + plan.ProjectID.ValueString())
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("bucket_id"), plan.BucketID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)
	found, err := r.refresh(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the bucket link", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("Unable to read the bucket link", "Brimble didn't list the link after creating it.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *bucketLinkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state bucketLinkModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, err := r.refresh(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the bucket link", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *bucketLinkResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Bucket links can't be changed", "Every attribute of a bucket link replaces it.")
}

func (r *bucketLinkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bucketLinkModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.UnlinkBucket(ctx, state.BucketID.ValueString(), state.ProjectID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to unlink the bucket", err.Error())
	}
}

func (r *bucketLinkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	bucketRef, serviceRef, ok := strings.Cut(req.ID, "/")
	if !ok || bucketRef == "" || serviceRef == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Use bucket/service, such as uploads/web.")
		return
	}
	buckets, err := r.client.ListBuckets(ctx, "")
	if err != nil {
		resp.Diagnostics.AddError("Unable to list buckets", err.Error())
		return
	}
	bucket, err := pickOne("bucket", bucketRef, buckets, func(b client.Bucket) string { return b.ID }, func(b client.Bucket) string { return b.Name })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the bucket", err.Error())
		return
	}
	project, err := resolveProject(ctx, r.client, serviceRef)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the service", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), bucket.ID+"/"+project.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("bucket_id"), bucket.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project.ID)...)
}

func (r *bucketLinkResource) refresh(ctx context.Context, model *bucketLinkModel) (bool, error) {
	projects, err := r.client.LinkedProjects(ctx, model.BucketID.ValueString())
	if client.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, project := range projects {
		if project.ProjectID == model.ProjectID.ValueString() {
			model.CredentialID = types.StringValue(project.CredentialID)
			return true, nil
		}
	}
	return false, nil
}
