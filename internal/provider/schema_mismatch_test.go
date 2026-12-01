package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	providerschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var unexpectedObject = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"unexpected": tftypes.String}}

var unexpectedValue = tftypes.NewValue(unexpectedObject, map[string]tftypes.Value{"unexpected": tftypes.NewValue(tftypes.String, "x")})

var unexpectedSchema = schema.Schema{Attributes: map[string]schema.Attribute{"unexpected": schema.StringAttribute{Optional: true}}}

func mismatchedPlan() tfsdk.Plan {
	return tfsdk.Plan{Schema: unexpectedSchema, Raw: unexpectedValue}
}

func mismatchedState() tfsdk.State {
	return tfsdk.State{Schema: unexpectedSchema, Raw: unexpectedValue}
}

func requireError(t *testing.T, name string, diagnostics diag.Diagnostics) {
	t.Helper()
	if !diagnostics.HasError() {
		t.Fatalf("%s: expected a diagnostic for a plan or state that doesn't match the model", name)
	}
}

func checkResourceRejectsMismatchedData(t *testing.T, r resource.Resource) {
	t.Helper()
	ctx := context.Background()

	create := &resource.CreateResponse{State: mismatchedState()}
	r.Create(ctx, resource.CreateRequest{Plan: mismatchedPlan()}, create)
	requireError(t, "create", create.Diagnostics)

	read := &resource.ReadResponse{State: mismatchedState()}
	r.Read(ctx, resource.ReadRequest{State: mismatchedState()}, read)
	requireError(t, "read", read.Diagnostics)

	update := &resource.UpdateResponse{State: mismatchedState()}
	r.Update(ctx, resource.UpdateRequest{Plan: mismatchedPlan(), State: mismatchedState()}, update)
	requireError(t, "update", update.Diagnostics)

	remove := &resource.DeleteResponse{State: mismatchedState()}
	r.Delete(ctx, resource.DeleteRequest{State: mismatchedState()}, remove)
	requireError(t, "delete", remove.Diagnostics)
}

func TestResourcesRejectMismatchedData(t *testing.T) {
	checkResourceRejectsMismatchedData(t, newEnvironmentResource())
	checkResourceRejectsMismatchedData(t, newServiceResource())
	checkResourceRejectsMismatchedData(t, newDatabaseResource())
	checkResourceRejectsMismatchedData(t, newBucketResource())
	checkResourceRejectsMismatchedData(t, newBucketCredentialResource())
	checkResourceRejectsMismatchedData(t, newEnvVarResource())
	checkResourceRejectsMismatchedData(t, newDomainResource())
	checkResourceRejectsMismatchedData(t, newVolumeResource())
	checkResourceRejectsMismatchedData(t, newAutoscalingGroupResource())
	checkResourceRejectsMismatchedData(t, newAlertRuleResource())
	checkResourceRejectsMismatchedData(t, newLogDrainResource())
	checkResourceRejectsMismatchedData(t, newLogDrainSubscriptionResource())
	checkResourceRejectsMismatchedData(t, newDatabaseUserResource())
	checkResourceRejectsMismatchedData(t, newBucketLinkResource())
	checkResourceRejectsMismatchedData(t, newNetworkingResource())
	checkResourceRejectsMismatchedData(t, newRateLimitsResource())
	checkResourceRejectsMismatchedData(t, newConfigFileResource())

	for _, r := range []resource.Resource{newDatabaseResource(), newServiceResource()} {
		modify := &resource.ModifyPlanResponse{}
		r.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: mismatchedPlan(), State: mismatchedState()}, modify)
		requireError(t, "modify plan", modify.Diagnostics)
	}

	for _, r := range []resource.Resource{newServiceResource(), newBucketCredentialResource(), newEnvVarResource(), newVolumeResource(), newAutoscalingGroupResource(), newAlertRuleResource(), newLogDrainResource(), newDatabaseUserResource(), newNetworkingResource(), newRateLimitsResource(), newConfigFileResource()} {
		validate := &resource.ValidateConfigResponse{}
		r.(resource.ResourceWithValidateConfig).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: unexpectedSchema, Raw: unexpectedValue}}, validate)
		requireError(t, "validate", validate.Diagnostics)
	}
}

func TestProviderRejectsMismatchedConfig(t *testing.T) {
	configure := &provider.ConfigureResponse{}
	config := tfsdk.Config{
		Schema: providerschema.Schema{Attributes: map[string]providerschema.Attribute{"unexpected": providerschema.StringAttribute{Optional: true}}},
		Raw:    unexpectedValue,
	}
	New("test")().Configure(context.Background(), provider.ConfigureRequest{Config: config}, configure)
	requireError(t, "configure", configure.Diagnostics)
}
