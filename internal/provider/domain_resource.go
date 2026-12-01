package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

var dnsRecordType = types.ObjectType{AttrTypes: map[string]attr.Type{"type": types.StringType, "name": types.StringType, "value": types.StringType}}

type domainResource struct {
	client *client.Client
}

type domainModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Name       types.String `tfsdk:"name"`
	DNSRecords types.List   `tfsdk:"dns_records"`
}

func newDomainResource() resource.Resource {
	return &domainResource{}
}

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A custom domain on a service. Adding an apex domain also adds its www name, which this resource leaves alone.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"project_id": schema.StringAttribute{Description: "ID of the service. Changing it replaces the domain.", Required: true, PlanModifiers: replace},
			"name":       schema.StringAttribute{Description: "Domain name, such as app.example.com. Changing it replaces the domain.", Required: true, PlanModifiers: replace},
			"dns_records": schema.ListAttribute{
				Description: "DNS records to create at your DNS provider.",
				ElementType: dnsRecordType,
				Computed:    true,
			},
		},
	}
}

func (r *domainResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateDomain(ctx, plan.ProjectID.ValueString(), plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to add domain", err.Error())
		return
	}
	for _, domain := range created {
		if strings.EqualFold(domain.Name, plan.Name.ValueString()) {
			plan.ID = types.StringValue(domain.ID)
		}
	}
	if plan.ID.IsUnknown() {
		resp.Diagnostics.AddError("Unable to add domain", fmt.Sprintf("Brimble didn't return %s.", plan.Name.ValueString()))
		return
	}
	plan.DNSRecords = types.ListNull(dnsRecordType)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)

	domain, err := r.client.GetDomain(ctx, plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read domain", err.Error())
		return
	}
	records, diags := dnsRecords(ctx, domain.Settings.Records)
	resp.Diagnostics.Append(diags...)
	plan.DNSRecords = records
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	domain, err := r.client.GetDomain(ctx, state.Name.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read domain", err.Error())
		return
	}
	state.ID = types.StringValue(domain.ID)
	if domain.Project != nil {
		state.ProjectID = types.StringValue(domain.Project.ID)
	}
	records, diags := dnsRecords(ctx, domain.Settings.Records)
	resp.Diagnostics.Append(diags...)
	state.DNSRecords = records
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *domainResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Domains can't be changed", "Every attribute of a domain replaces it.")
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteDomain(ctx, state.ID.ValueString(), state.ProjectID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete domain", err.Error())
	}
}

func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

type dnsRecordModel struct {
	Type  string `tfsdk:"type"`
	Name  string `tfsdk:"name"`
	Value string `tfsdk:"value"`
}

func dnsRecords(ctx context.Context, records []client.DNSRecord) (types.List, diag.Diagnostics) {
	models := make([]dnsRecordModel, 0, len(records))
	for _, record := range records {
		models = append(models, dnsRecordModel{Type: record.Type, Name: record.Name, Value: record.Value})
	}
	return types.ListValueFrom(ctx, dnsRecordType, models)
}
