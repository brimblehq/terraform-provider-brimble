package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/brimblehq/terraform-provider-brimble/internal/client"
)

const (
	minUserPassword  = 8
	maxUserPassword  = 128
	maxUserDatabases = 50
)

var databaseUsernamePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,62}$`)

type databaseUserResource struct {
	client *client.Client
}

type databaseUserModel struct {
	ID         types.String `tfsdk:"id"`
	DatabaseID types.String `tfsdk:"database_id"`
	Username   types.String `tfsdk:"username"`
	Permission types.String `tfsdk:"permission"`
	Databases  types.List   `tfsdk:"databases"`
	Password   types.String `tfsdk:"password"`
	Status     types.String `tfsdk:"status"`
}

func newDatabaseUserResource() resource.Resource {
	return &databaseUserResource{}
}

func (r *databaseUserResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database_user"
}

func (r *databaseUserResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "An extra user on a PostgreSQL, MySQL, MariaDB, MongoDB or ClickHouse database. Import ID: database/username, such as app-db/reporting; the password can't be imported.",
		Attributes: map[string]schema.Attribute{
			"id":          schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"database_id": schema.StringAttribute{Description: "ID of the brimble_database. Changing it replaces the user.", Required: true, PlanModifiers: replace},
			"username":    schema.StringAttribute{Description: "Starts with a letter; letters, digits and _ up to 63. Changing it replaces the user.", Required: true, PlanModifiers: replace},
			"permission":  schema.StringAttribute{Description: "readonly or readwrite.", Required: true},
			"databases": schema.ListAttribute{
				Description: "Databases the user can reach, 1 to 50.",
				ElementType: types.StringType,
				Required:    true,
			},
			"password": schema.StringAttribute{
				Description:   "8 to 128 characters. Brimble generates one when it's left out. Changing it replaces the user.",
				Optional:      true,
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
			"status": schema.StringAttribute{Description: "active or failed.", Computed: true},
		},
	}
}

func (r *databaseUserResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *databaseUserResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config databaseUserModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !config.Username.IsUnknown() && !databaseUsernamePattern.MatchString(config.Username.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("username"), "Invalid username", "Start with a letter and use letters, digits and _, up to 63 characters.")
	}
	if permission := config.Permission.ValueString(); !config.Permission.IsUnknown() && permission != "readonly" && permission != "readwrite" {
		resp.Diagnostics.AddAttributeError(path.Root("permission"), "Unknown permission", "permission must be readonly or readwrite.")
	}
	if count := len(config.Databases.Elements()); !config.Databases.IsUnknown() && (count == 0 || count > maxUserDatabases) {
		resp.Diagnostics.AddAttributeError(path.Root("databases"), "Invalid databases", fmt.Sprintf("List 1 to %d databases.", maxUserDatabases))
	}
	if size := len(config.Password.ValueString()); !config.Password.IsNull() && !config.Password.IsUnknown() && (size < minUserPassword || size > maxUserPassword) {
		resp.Diagnostics.AddAttributeError(path.Root("password"), "Invalid password", fmt.Sprintf("password must be %d to %d characters.", minUserPassword, maxUserPassword))
	}
}

func (r *databaseUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan databaseUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	user, err := r.client.CreateDatabaseUser(ctx, plan.DatabaseID.ValueString(), client.CreateDatabaseUserRequest{
		Username:   plan.Username.ValueString(),
		Permission: plan.Permission.ValueString(),
		Databases:  stringList(plan.Databases),
		Password:   plan.Password.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create database user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), user.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("database_id"), plan.DatabaseID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("username"), user.Username)...)
	password, err := r.client.Decrypt(ctx, user.Password)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the user's password", err.Error())
		return
	}
	applyDatabaseUser(&plan, user)
	plan.Password = types.StringValue(password)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *databaseUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	user, err := r.client.GetDatabaseUser(ctx, state.DatabaseID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read database user", err.Error())
		return
	}
	applyDatabaseUser(&state, user)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *databaseUserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state databaseUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	user, err := r.client.UpdateDatabaseUser(ctx, state.DatabaseID.ValueString(), state.ID.ValueString(), client.UpdateDatabaseUserRequest{
		Permission: plan.Permission.ValueString(),
		Databases:  stringList(plan.Databases),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to update database user", err.Error())
		return
	}
	applyDatabaseUser(&plan, user)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *databaseUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteDatabaseUser(ctx, state.DatabaseID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete database user", err.Error())
	}
}

func (r *databaseUserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	databaseRef, userRef, ok := splitLast(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use database/username, such as app-db/reporting.")
		return
	}
	database, err := resolveProject(ctx, r.client, databaseRef)
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the database", err.Error())
		return
	}
	users, err := r.client.ListDatabaseUsers(ctx, database.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to list database users", err.Error())
		return
	}
	user, err := pickOne("database user", userRef, users, func(u client.DatabaseUser) string { return u.ID }, func(u client.DatabaseUser) string { return u.Username })
	if err != nil {
		resp.Diagnostics.AddError("Unable to find the database user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("database_id"), database.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), user.ID)...)
}

func applyDatabaseUser(model *databaseUserModel, user client.DatabaseUser) {
	model.ID = types.StringValue(user.ID)
	model.Username = types.StringValue(user.Username)
	model.Permission = types.StringValue(user.Permission)
	model.Databases = stringListValue(user.Databases)
	model.Status = types.StringValue(user.Status)
}
