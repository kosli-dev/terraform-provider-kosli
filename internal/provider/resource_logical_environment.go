package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &logicalEnvironmentResource{}
var _ resource.ResourceWithIdentity = &logicalEnvironmentResource{}
var _ resource.ResourceWithImportState = &logicalEnvironmentResource{}

// NewLogicalEnvironmentResource creates a new logical environment resource.
func NewLogicalEnvironmentResource() resource.Resource {
	return &logicalEnvironmentResource{}
}

// logicalEnvironmentResource defines the resource implementation.
type logicalEnvironmentResource struct {
	client *client.Client
}

// logicalEnvironmentResourceModel describes the resource data model.
type logicalEnvironmentResourceModel struct {
	Name                 types.String `tfsdk:"name"`
	Type                 types.String `tfsdk:"type"`
	Description          types.String `tfsdk:"description"`
	IncludedEnvironments types.List   `tfsdk:"included_environments"`
	Tags                 types.Map    `tfsdk:"tags"`
}

// Metadata returns the resource type name.
func (r *logicalEnvironmentResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_logical_environment"
	// A rename happens in place, so the name the identity holds can change.
	resp.ResourceBehavior.MutableIdentity = true
}

// IdentitySchema defines the resource identity: `name`, the same
// values the resource is imported by.
func (r *logicalEnvironmentResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = stringIdentitySchema(
		identityAttribute{Name: "name", Description: "Name of the logical environment, unique within the organization."},
	)
}

// Schema defines the schema for the resource.
func (r *logicalEnvironmentResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Kosli logical environment. Logical environments aggregate multiple physical environments for organizational purposes.\n\n" +
			"~> **Important:** Logical environments can ONLY contain physical environments (K8S, ECS, S3, docker, server, lambda, azure-apps, cloud-run), not other logical environments. " +
			"Attempting to include a logical environment will result in an error from the Kosli API. See [ADR-004](https://github.com/kosli-dev/terraform-provider-kosli/blob/main/adrs/004-logical-environment-validation.md) for validation strategy.\n\n" +
			"~> **Note:** This resource manages logical environment configuration only. For querying environment metadata such as `last_modified_at` and `archived` status, use the `kosli_logical_environment` data source.\n\n" +
			"~> **Note:** Destroying this resource archives the logical environment in Kosli. Archiving requires an API token with the **Admin** role; a Member token can create and update logical environments but `terraform destroy` fails with `403 Forbidden`.\n\n" +
			"~> **Note:** Changing `name` renames the logical environment in place (see `kosli rename environment`): it keeps its identity and history, and the old name keeps resolving to the renamed environment until another environment is created with, or renamed to, that name.",

		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the logical environment. Must be unique within the organization. " +
					"Changing this renames the logical environment in place, keeping its snapshot history; " +
					"the old name keeps resolving to the renamed environment until another environment is created with, or renamed to, that name.",
				Required: true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the environment. Always set to `logical` (computed by provider, not user-configurable).",
				Computed:            true,
				Default:             stringdefault.StaticString("logical"),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the logical environment. Explains the purpose and aggregation strategy.",
				Optional:            true,
			},
			"included_environments": schema.ListAttribute{
				ElementType:         types.StringType,
				MarkdownDescription: "List of physical environment names to aggregate. Only physical environments are allowed (K8S, ECS, S3, docker, server, lambda, azure-apps, cloud-run). Can be empty.",
				Required:            true,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Key-value pairs to tag the logical environment.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *logicalEnvironmentResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = client
}

// Create creates the resource and sets the initial Terraform state.
func (r *logicalEnvironmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx = resourceOperation(ctx, r, opCreate)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data logicalEnvironmentResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Extract included_environments from types.List to []string
	var includedEnvironments []string
	resp.Diagnostics.Append(data.IncludedEnvironments.ElementsAs(ctx, &includedEnvironments, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create API request
	createReq := &client.CreateEnvironmentRequest{
		Name:                 data.Name.ValueString(),
		Type:                 "logical",
		Description:          data.Description.ValueString(),
		IncludedEnvironments: includedEnvironments,
	}

	// Call API to create the environment
	// Per ADR-004, validation is performed by the API, not client-side
	if err := r.client.CreateEnvironment(ctx, createReq); err != nil {
		resp.Diagnostics.AddError(
			"Error Creating Logical Environment",
			fmt.Sprintf("Could not create logical environment %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Apply tags via the dedicated PATCH endpoint (no prior tags on a new environment).
	// Collect separately so errors can be surfaced with the correct resource label.
	var createTagDiags diag.Diagnostics
	applyTags(ctx, r.client, data.Name.ValueString(), "environment", types.MapNull(types.StringType), data.Tags, &createTagDiags)
	for _, d := range createTagDiags {
		if d.Severity() == diag.SeverityError {
			resp.Diagnostics.AddError("Error Updating Logical Environment Tags", d.Detail())
		} else {
			resp.Diagnostics.Append(d)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// Per ADR 002: PUT returns "OK", so we must GET to populate state.
	// On 404, re-assert both the create PUT and the tags PATCH so a parallel
	// destroy of a sibling resource sharing this name (label rename, see
	// issue #121) can be recovered from in-place.
	env, err := retryReadAfterCreate(ctx,
		func(ctx context.Context) error {
			if err := r.client.CreateEnvironment(ctx, createReq); err != nil {
				return err
			}
			return applyTagsAsError(ctx, r.client, createReq.Name, "environment", types.MapNull(types.StringType), data.Tags)
		},
		func(ctx context.Context) (*client.Environment, error) {
			return r.client.GetEnvironment(ctx, createReq.Name)
		},
	)
	if err != nil {
		resp.Diagnostics.AddError(
			afterCreateSummary("Logical Environment", err),
			renameRaceDetail("logical environment", createReq.Name, err),
		)
		return
	}

	// Map API response to Terraform state
	mapLogicalEnvToState(ctx, env, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *logicalEnvironmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx = resourceOperation(ctx, r, opRead)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data logicalEnvironmentResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Get current state from API
	env, err := r.client.GetEnvironment(ctx, data.Name.ValueString())
	if err != nil {
		// Kosli answers 404 for an archived environment as well as a missing one.
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Logical Environment",
			fmt.Sprintf("Could not read logical environment %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Map API response to Terraform state
	mapLogicalEnvToState(ctx, env, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
// A changed name is applied first as an in-place rename (see ADR 005), then
// the remaining attributes are updated against the new name.
// Uses PATCH /environments/{org}/{env_name} so that fields like description
// can be cleared by sending empty values (see issue #122).
func (r *logicalEnvironmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx = resourceOperation(ctx, r, opUpdate)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data logicalEnvironmentResourceModel
	var oldData logicalEnvironmentResourceModel

	// Read Terraform plan data (desired state) into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read prior state to compute tag diff
	resp.Diagnostics.Append(req.State.Get(ctx, &oldData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Rename first, using the prior-state name: the API requires the current
	// name for a rename, and the remaining calls then target the new name.
	if !renameInPlace(ctx, "Logical Environment", oldData.Name, data.Name, r.client.RenameEnvironment,
		func(ctx context.Context) diag.Diagnostics {
			oldData.Name = data.Name
			return resp.State.Set(ctx, &oldData)
		}, &resp.Diagnostics) {
		return
	}

	// Extract included_environments from types.List to []string. Always send a
	// non-nil slice for logical environments so the field is included in the
	// PATCH body (an empty list is still a valid logical-environment update).
	includedEnvironments := []string{}
	resp.Diagnostics.Append(data.IncludedEnvironments.ElementsAs(ctx, &includedEnvironments, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	description := data.Description.ValueString()
	updateReq := &client.UpdateEnvironmentRequest{
		Description:          &description,
		IncludedEnvironments: includedEnvironments,
	}

	// Call API to update the environment
	if err := r.client.UpdateEnvironment(ctx, data.Name.ValueString(), updateReq); err != nil {
		resp.Diagnostics.AddError(
			"Error Updating Logical Environment",
			fmt.Sprintf("Could not update logical environment %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Apply tag diff via the dedicated PATCH endpoint.
	// Collect separately so errors can be surfaced with the correct resource label.
	var updateTagDiags diag.Diagnostics
	applyTags(ctx, r.client, data.Name.ValueString(), "environment", oldData.Tags, data.Tags, &updateTagDiags)
	for _, d := range updateTagDiags {
		if d.Severity() == diag.SeverityError {
			resp.Diagnostics.AddError("Error Updating Logical Environment Tags", d.Detail())
		} else {
			resp.Diagnostics.Append(d)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// GET to populate state
	env, err := r.client.GetEnvironment(ctx, data.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Logical Environment After Update",
			fmt.Sprintf("Could not read logical environment %q after update: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Map API response to Terraform state
	mapLogicalEnvToState(ctx, env, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
// Per the API behavior, this archives the environment (soft delete).
func (r *logicalEnvironmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx = resourceOperation(ctx, r, opDelete)
	var data logicalEnvironmentResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Archive the environment
	if err := r.client.ArchiveEnvironment(ctx, data.Name.ValueString()); err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError(
			"Error Deleting Logical Environment",
			fmt.Sprintf("Could not archive logical environment %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// State is automatically removed by the framework
}

// ImportState imports an existing resource into Terraform state.
func (r *logicalEnvironmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughWithIdentity(ctx, path.Root("name"), path.Root("name"), req, resp)
}

// mapLogicalEnvToState maps an API Environment response to the logical environment resource model.
func mapLogicalEnvToState(ctx context.Context, env *client.Environment, data *logicalEnvironmentResourceModel, diags *diag.Diagnostics) {
	data.Type = types.StringValue(env.Type)
	data.Description = apiTextToState(data.Description, env.Description)
	data.IncludedEnvironments = logicalEnvIncludedList(ctx, env.IncludedEnvironments, diags)
	if diags.HasError() {
		return
	}
	data.Tags = logicalEnvTags(ctx, env.Tags, diags)
}

// logicalEnvDescription converts the API description string to types.String,
// returning null when the description is empty to match Optional schema behaviour.
func logicalEnvDescription(desc string) types.String {
	if desc == "" {
		return types.StringNull()
	}
	return types.StringValue(desc)
}

// logicalEnvIncludedList converts the API included_environments slice to types.List,
// normalising nil to an empty slice so state never holds a null list.
func logicalEnvIncludedList(ctx context.Context, envs []string, diags *diag.Diagnostics) types.List {
	if envs == nil {
		envs = []string{}
	}
	list, d := types.ListValueFrom(ctx, types.StringType, envs)
	diags.Append(d...)
	return list
}

// logicalEnvTags converts the API tags map to types.Map,
// normalising nil to an empty map so state never holds a null map.
func logicalEnvTags(ctx context.Context, tags map[string]string, diags *diag.Diagnostics) types.Map {
	if tags == nil {
		tags = map[string]string{}
	}
	m, d := types.MapValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)
	return m
}
