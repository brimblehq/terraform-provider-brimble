package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func undescribedResourceAttributes(prefix string, attributes map[string]resourceschema.Attribute) []string {
	var missing []string
	for name, attribute := range attributes {
		if attribute.GetDescription() == "" && name != "id" {
			missing = append(missing, prefix+name)
		}
		switch nested := attribute.(type) {
		case resourceschema.SingleNestedAttribute:
			missing = append(missing, undescribedResourceAttributes(prefix+name+".", nested.Attributes)...)
		case resourceschema.ListNestedAttribute:
			missing = append(missing, undescribedResourceAttributes(prefix+name+".", nested.NestedObject.Attributes)...)
		}
	}
	return missing
}

func undescribedDataSourceAttributes(prefix string, attributes map[string]datasourceschema.Attribute) []string {
	var missing []string
	for name, attribute := range attributes {
		if attribute.GetDescription() == "" && name != "id" {
			missing = append(missing, prefix+name)
		}
		if nested, ok := attribute.(datasourceschema.ListNestedAttribute); ok {
			missing = append(missing, undescribedDataSourceAttributes(prefix+name+".", nested.NestedObject.Attributes)...)
		}
	}
	return missing
}

func TestEverySchemaIsDescribed(t *testing.T) {
	ctx := context.Background()
	brimble := &brimbleProvider{}

	for _, newResource := range brimble.Resources(ctx) {
		r := newResource()
		metadata := &resource.MetadataResponse{}
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "brimble"}, metadata)
		schema := &resource.SchemaResponse{}
		r.Schema(ctx, resource.SchemaRequest{}, schema)
		if schema.Schema.Description == "" {
			t.Errorf("%s has no description", metadata.TypeName)
		}
		for _, name := range undescribedResourceAttributes("", schema.Schema.Attributes) {
			t.Errorf("%s.%s has no description", metadata.TypeName, name)
		}
	}

	for _, newDataSource := range brimble.DataSources(ctx) {
		d := newDataSource()
		metadata := &datasource.MetadataResponse{}
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "brimble"}, metadata)
		schema := &datasource.SchemaResponse{}
		d.Schema(ctx, datasource.SchemaRequest{}, schema)
		if schema.Schema.Description == "" {
			t.Errorf("%s has no description", metadata.TypeName)
		}
		for _, name := range undescribedDataSourceAttributes("", schema.Schema.Attributes) {
			t.Errorf("%s.%s has no description", metadata.TypeName, name)
		}
	}
}
