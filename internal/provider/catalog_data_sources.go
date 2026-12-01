package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

type catalogDataSource struct {
	client      *client.Client
	name        string
	description string
	element     types.ObjectType
	list        func(context.Context, *client.Client) ([]map[string]attr.Value, error)
}

type catalogModel struct {
	Items types.List `tfsdk:"items"`
}

func newRegionsDataSource() datasource.DataSource {
	return &catalogDataSource{
		name:        "regions",
		description: "Regions services and databases can run in.",
		element:     types.ObjectType{AttrTypes: map[string]attr.Type{"id": types.StringType, "name": types.StringType, "type": types.StringType, "country": types.StringType, "available": types.BoolType}},
		list: func(ctx context.Context, c *client.Client) ([]map[string]attr.Value, error) {
			regions, err := c.Regions(ctx)
			items := make([]map[string]attr.Value, 0, len(regions))
			for _, region := range regions {
				items = append(items, map[string]attr.Value{"id": types.StringValue(region.ID), "name": types.StringValue(region.Name), "type": types.StringValue(region.Type), "country": types.StringValue(region.Country), "available": types.BoolValue(region.Available)})
			}
			return items, err
		},
	}
}

func newStorageRegionsDataSource() datasource.DataSource {
	return &catalogDataSource{
		name:        "storage_regions",
		description: "Regions buckets can be created in.",
		element:     types.ObjectType{AttrTypes: map[string]attr.Type{"id": types.StringType, "name": types.StringType, "public_access": types.BoolType}},
		list: func(ctx context.Context, c *client.Client) ([]map[string]attr.Value, error) {
			regions, err := c.StorageRegions(ctx)
			items := make([]map[string]attr.Value, 0, len(regions))
			for _, region := range regions {
				items = append(items, map[string]attr.Value{"id": types.StringValue(region.ID), "name": types.StringValue(region.Name), "public_access": types.BoolValue(region.PublicAccess)})
			}
			return items, err
		},
	}
}

func newDatabaseEnginesDataSource() datasource.DataSource {
	return &catalogDataSource{
		name:        "database_engines",
		description: "Database engines and versions brimble_database accepts.",
		element:     types.ObjectType{AttrTypes: map[string]attr.Type{"id": types.StringType, "engine": types.StringType, "version": types.StringType}},
		list: func(ctx context.Context, c *client.Client) ([]map[string]attr.Value, error) {
			images, err := c.AvailableDatabases(ctx)
			items := make([]map[string]attr.Value, 0, len(images))
			for _, image := range images {
				items = append(items, map[string]attr.Value{"id": types.StringValue(image.ID), "engine": types.StringValue(image.Name), "version": types.StringValue(image.Version)})
			}
			return items, err
		},
	}
}

func (d *catalogDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.name
}

func (d *catalogDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: d.description,
		Attributes: map[string]schema.Attribute{
			"items": schema.ListAttribute{ElementType: d.element, Computed: true},
		},
	}
}

func (d *catalogDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		d.client = c
	}
}

func (d *catalogDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	items, err := d.list(ctx, d.client)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read "+d.name, err.Error())
		return
	}
	values := make([]attr.Value, 0, len(items))
	for _, item := range items {
		values = append(values, types.ObjectValueMust(d.element.AttrTypes, item))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, catalogModel{Items: types.ListValueMust(d.element, values)})...)
}
