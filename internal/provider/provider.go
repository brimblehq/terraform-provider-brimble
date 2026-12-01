package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const defaultAPIURL = "https://api.brimble.io/core"

type brimbleProvider struct {
	version string
}

type providerModel struct {
	APIKey types.String `tfsdk:"api_key"`
	APIURL types.String `tfsdk:"api_url"`
	TeamID types.String `tfsdk:"team_id"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &brimbleProvider{version: version}
	}
}

func (p *brimbleProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "brimble"
	resp.Version = p.version
}

func (p *brimbleProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage Brimble services, databases, storage, domains, environments and their settings.",
		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				Description: "Brimble API key with the iac.manage scope. Defaults to BRIMBLE_API_KEY.",
				Optional:    true,
				Sensitive:   true,
			},
			"api_url": schema.StringAttribute{
				Description: "Brimble Core API URL. Defaults to BRIMBLE_API_URL, then " + defaultAPIURL + ".",
				Optional:    true,
			},
			"team_id": schema.StringAttribute{
				Description: "Workspace (team) to manage. Defaults to BRIMBLE_TEAM_ID, then the API key's own workspace.",
				Optional:    true,
			},
		},
	}
}

func (p *brimbleProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiKey := configOrEnv(config.APIKey, "BRIMBLE_API_KEY", "")
	if apiKey == "" {
		resp.Diagnostics.AddError("Missing API key", "Set api_key in the provider block or BRIMBLE_API_KEY.")
		return
	}
	apiURL := configOrEnv(config.APIURL, "BRIMBLE_API_URL", defaultAPIURL)
	teamID := configOrEnv(config.TeamID, "BRIMBLE_TEAM_ID", "")

	c := client.New(apiURL, apiKey, teamID, p.version)
	if _, err := c.Access(ctx); err != nil {
		resp.Diagnostics.AddError("API key can't run infrastructure as code", "Brimble refused the key: "+err.Error()+". The key needs the iac.manage scope.")
		return
	}
	resp.ResourceData = c
	resp.DataSourceData = c
}

func configOrEnv(value types.String, env, fallback string) string {
	if configured := value.ValueString(); configured != "" {
		return configured
	}
	if fromEnv := os.Getenv(env); fromEnv != "" {
		return fromEnv
	}
	return fallback
}

func (p *brimbleProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newEnvironmentResource,
		newServiceResource,
		newDatabaseResource,
		newBucketResource,
		newBucketCredentialResource,
		newEnvVarResource,
		newDomainResource,
		newVolumeResource,
		newAutoscalingGroupResource,
		newAlertRuleResource,
		newLogDrainResource,
		newLogDrainSubscriptionResource,
		newDatabaseUserResource,
		newBucketLinkResource,
		newNetworkingResource,
		newRateLimitsResource,
		newConfigFileResource,
	}
}

func (p *brimbleProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newRegionsDataSource,
		newStorageRegionsDataSource,
		newDatabaseEnginesDataSource,
		newEnvironmentDataSource,
		newServiceDataSource,
	}
}
