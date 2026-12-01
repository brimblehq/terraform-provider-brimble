package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

type catalogBase struct {
	client *client.Client
	name   string
}

type regionsDataSource struct {
	catalogBase
}

type storageRegionsDataSource struct {
	catalogBase
}

type databaseEnginesDataSource struct {
	catalogBase
}

type regionItem struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Type      types.String `tfsdk:"type"`
	Country   types.String `tfsdk:"country"`
	Available types.Bool   `tfsdk:"available"`
}

type storageRegionItem struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	PublicAccess types.Bool   `tfsdk:"public_access"`
}

type databaseEngineItem struct {
	ID      types.String `tfsdk:"id"`
	Engine  types.String `tfsdk:"engine"`
	Version types.String `tfsdk:"version"`
}

type regionsModel struct {
	Items []regionItem `tfsdk:"items"`
}

type storageRegionsModel struct {
	Items []storageRegionItem `tfsdk:"items"`
}

type databaseEnginesModel struct {
	Items []databaseEngineItem `tfsdk:"items"`
}

func newRegionsDataSource() datasource.DataSource {
	return &regionsDataSource{catalogBase{name: "regions"}}
}

func newStorageRegionsDataSource() datasource.DataSource {
	return &storageRegionsDataSource{catalogBase{name: "storage_regions"}}
}

func newDatabaseEnginesDataSource() datasource.DataSource {
	return &databaseEnginesDataSource{catalogBase{name: "database_engines"}}
}

func (d *catalogBase) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.name
}

func (d *catalogBase) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		d.client = c
	}
}

func itemsSchema(description string, attributes map[string]schema.Attribute) schema.Schema {
	return schema.Schema{
		Description: description,
		Attributes: map[string]schema.Attribute{
			"items": schema.ListNestedAttribute{Description: "One entry per item.", Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: attributes}},
		},
	}
}

func (d *regionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = itemsSchema("Regions services and databases can run in.", map[string]schema.Attribute{
		"id":        schema.StringAttribute{Description: "ID to use as a region attribute.", Computed: true},
		"name":      schema.StringAttribute{Description: "Name of the region.", Computed: true},
		"type":      schema.StringAttribute{Description: "What the region hosts: web, database or sandbox.", Computed: true},
		"country":   schema.StringAttribute{Description: "Country the region is in.", Computed: true},
		"available": schema.BoolAttribute{Description: "Whether new services can be created in the region.", Computed: true},
	})
}

func (d *regionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	regions, err := d.client.Regions(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read regions", err.Error())
		return
	}
	model := regionsModel{Items: []regionItem{}}
	for _, region := range regions {
		model.Items = append(model.Items, regionItem{
			ID:        types.StringValue(region.ID),
			Name:      types.StringValue(region.Name),
			Type:      types.StringValue(region.Type),
			Country:   types.StringValue(region.Country),
			Available: types.BoolValue(region.Available),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}

func (d *storageRegionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = itemsSchema("Regions buckets can be created in.", map[string]schema.Attribute{
		"id":            schema.StringAttribute{Description: "ID to use as brimble_bucket.region.", Computed: true},
		"name":          schema.StringAttribute{Description: "Name of the region.", Computed: true},
		"public_access": schema.BoolAttribute{Description: "Whether buckets in the region can be public.", Computed: true},
	})
}

func (d *storageRegionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	regions, err := d.client.StorageRegions(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read storage_regions", err.Error())
		return
	}
	model := storageRegionsModel{Items: []storageRegionItem{}}
	for _, region := range regions {
		model.Items = append(model.Items, storageRegionItem{
			ID:           types.StringValue(region.ID),
			Name:         types.StringValue(region.Name),
			PublicAccess: types.BoolValue(region.PublicAccess),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}

func (d *databaseEnginesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = itemsSchema("Database engines and versions brimble_database accepts.", map[string]schema.Attribute{
		"id":      schema.StringAttribute{Description: "ID of the engine image.", Computed: true},
		"engine":  schema.StringAttribute{Description: "Value for brimble_database.engine, such as postgresql.", Computed: true},
		"version": schema.StringAttribute{Description: "Value for brimble_database.version.", Computed: true},
	})
}

func (d *databaseEnginesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	images, err := d.client.AvailableDatabases(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read database_engines", err.Error())
		return
	}
	model := databaseEnginesModel{Items: []databaseEngineItem{}}
	for _, image := range images {
		model.Items = append(model.Items, databaseEngineItem{
			ID:      types.StringValue(image.ID),
			Engine:  types.StringValue(image.Name),
			Version: types.StringValue(image.Version),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}
