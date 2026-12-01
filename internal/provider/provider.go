package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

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
	_, err := c.Access(ctx)
	if client.IsUnauthorized(err) {
		resp.Diagnostics.AddError("API key can't run infrastructure as code", "Brimble refused the key: "+err.Error()+". The key needs the iac.manage scope.")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to reach Brimble", err.Error())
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

var objectIDPattern = regexp.MustCompile(`^[0-9a-f]{24}$`)

func resolveProject(ctx context.Context, c *client.Client, ref string) (client.Project, error) {
	environmentRef, name, scoped := strings.Cut(ref, "/")
	if !scoped {
		name = ref
		if objectIDPattern.MatchString(ref) {
			return c.GetProject(ctx, ref)
		}
	}
	environments, err := c.ListEnvironments(ctx)
	if err != nil {
		return client.Project{}, err
	}
	var found client.Project
	var where []string
	for _, environment := range environments {
		if scoped && environment.Name != environmentRef && environment.Slug != environmentRef {
			continue
		}
		project, err := c.FindProject(ctx, name, environment.ID)
		if client.IsNotFound(err) {
			continue
		}
		if err != nil {
			return client.Project{}, err
		}
		found = project
		where = append(where, environment.Slug)
	}
	switch {
	case len(where) == 0 && scoped:
		return client.Project{}, fmt.Errorf("no service or database named %q in environment %q", name, environmentRef)
	case len(where) == 0:
		return client.Project{}, fmt.Errorf("no service or database named %q in this workspace", name)
	case len(where) == 1:
		return found, nil
	default:
		slices.Sort(where)
		return client.Project{}, fmt.Errorf("%q exists in %s; import it as <environment>/%s", name, strings.Join(where, ", "), name)
	}
}

func pickOne[T any](kind, ref string, items []T, id, name func(T) string) (T, error) {
	var found T
	matches := 0
	for _, item := range items {
		if id(item) == ref || name(item) == ref {
			found = item
			matches++
		}
	}
	switch matches {
	case 0:
		return found, fmt.Errorf("no %s named %q", kind, ref)
	case 1:
		return found, nil
	default:
		return found, fmt.Errorf("%d %ss are named %q; import it by ID instead", matches, kind, ref)
	}
}

func splitLast(ref string) (string, string, bool) {
	index := strings.LastIndex(ref, "/")
	if index <= 0 || index == len(ref)-1 {
		return "", "", false
	}
	return ref[:index], ref[index+1:], true
}
